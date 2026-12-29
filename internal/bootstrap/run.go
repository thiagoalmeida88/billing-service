// Package bootstrap monta as dependências do serviço e o executa.
package bootstrap

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thiagoalmeida88/billing-service/db"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/reconciler"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/fakegateway"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/mercadopago"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
	"github.com/thiagoalmeida88/billing-service/internal/platform/httpserver"
	"github.com/thiagoalmeida88/billing-service/internal/platform/logger"
	"github.com/thiagoalmeida88/billing-service/internal/port"
	"github.com/thiagoalmeida88/billing-service/internal/service"
)

// ErrUsage indica argumentos de linha de comando desconhecidos.
var ErrUsage = errors.New("usage: billing-api [serve | migrate up | migrate down | seed]")

// Run executa o modo pedido em args, os argumentos da linha de comando. Sem argumentos,
// sobe a API.
func Run(ctx context.Context, args []string) error {
	switch {
	case len(args) == 0, slices.Equal(args, []string{"serve"}):
		return serve(ctx)
	case slices.Equal(args, []string{"migrate", "up"}):
		return migrate("up", (*database.Migrator).Up)
	case slices.Equal(args, []string{"migrate", "down"}):
		return migrate("down", (*database.Migrator).Down)
	case slices.Equal(args, []string{"seed"}):
		return seed(ctx)
	default:
		return ErrUsage
	}
}

func migrate(direction string, apply func(*database.Migrator) error) (err error) {
	databaseURL, err := config.LoadDatabaseURL()
	if err != nil {
		return err
	}

	m, err := database.NewMigrator(db.Migrations, databaseURL)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, m.Close()) }()

	// As duas versões iguais no log mostram que não havia nada a fazer.
	before, err := schemaVersion(m)
	if err != nil {
		return err
	}
	if err := apply(m); err != nil {
		return err
	}
	after, err := schemaVersion(m)
	if err != nil {
		return err
	}
	logger.New(os.Stdout, slog.LevelInfo).Info("migrated", slog.String("direction", direction),
		slog.Uint64("from_version", before), slog.Uint64("to_version", after))

	return nil
}

// schemaVersion devolve zero quando nenhuma versão está aplicada.
func schemaVersion(m *database.Migrator) (uint64, error) {
	version, _, err := m.Version()
	if errors.Is(err, database.ErrNoVersion) {
		return 0, nil
	}

	return uint64(version), err
}

// serve carrega a configuração e atende requisições até receber SIGTERM ou SIGINT.
func serve(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logger.New(os.Stdout, cfg.LogLevel)

	ctx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	app, err := newApp(appDeps{cfg: cfg, pool: pool, log: log, now: clock})
	if err != nil {
		closeDatabase(pool, cfg.ShutdownTimeout, log)

		return err
	}
	srv := httpserver.New(cfg.HTTPAddr, app.handler)
	// Sem isto, os erros internos do net/http sairiam em texto, fora do padrão JSON.
	srv.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelError)

	log.InfoContext(ctx, "starting", slog.String("addr", cfg.HTTPAddr))
	if cfg.DevRoutesEnabled {
		// Em warn, para não passar despercebido se for ligado fora do desenvolvimento.
		log.WarnContext(ctx, "dev_routes_enabled")
	}
	if cfg.PaymentGateway == config.GatewayFake {
		log.WarnContext(ctx, "payment_gateway_fake")
	}
	if cfg.MPSandboxAutoApprove {
		log.WarnContext(ctx, "mercadopago_sandbox_auto_approve")
	}

	return process{
		srv: srv, reconcile: app.reconcile, stopSignals: stopSignals, timeout: cfg.ShutdownTimeout, log: log,
		closeDatabase: func(limit time.Duration) { closeDatabase(pool, limit, log) },
	}.run(ctx)
}

// process é o que roda junto e precisa parar em ordem: o servidor, a rotina e o banco.
type process struct {
	srv           *http.Server
	reconcile     func(context.Context)
	closeDatabase func(limit time.Duration)
	stopSignals   func()
	timeout       time.Duration
	log           *slog.Logger
}

// run atende até ctx terminar ou o servidor falhar. O encerramento inteiro cabe em timeout.
func (p process) run(ctx context.Context) error {
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		p.reconcile(workerCtx)
	}()

	var stopBy time.Time
	logged := make(chan struct{})
	cancelLog := context.AfterFunc(ctx, func() {
		defer close(logged)
		// Devolve o comportamento padrão dos sinais: um segundo Ctrl+C encerra na hora.
		p.stopSignals()
		stopBy = time.Now().Add(p.timeout)
		p.log.Info("shutting_down", slog.Int64("timeout_ms", p.timeout.Milliseconds()))
	})

	// Guarda um décimo do prazo para a rotina e o banco, mesmo que o servidor gaste todo o resto.
	err := httpserver.Run(ctx, p.srv, p.timeout-p.timeout/10)

	// Se o encerramento começou, espera o registro dele, para a ordem do log não variar.
	if cancelLog() {
		stopBy = time.Now().Add(p.timeout)
	} else {
		<-logged
	}

	// A conferência em andamento para com o sinal, mas ainda pode estar soltando a conexão.
	stopWorker()
	select {
	case <-workerDone:
	case <-time.After(time.Until(stopBy)):
		p.log.Warn("reconciler_stop_timeout")
	}

	// Só depois do servidor e da rotina, que ainda usam o banco. O prazo é o que sobrou do
	// encerramento, para o total não passar de SHUTDOWN_TIMEOUT (RNF-06).
	p.closeDatabase(time.Until(stopBy))
	if err != nil {
		return err
	}
	p.log.Info("stopped")

	return nil
}

func closeDatabase(pool *pgxpool.Pool, limit time.Duration, log *slog.Logger) {
	if !database.Close(pool, limit) {
		log.Warn("database_close_timeout", slog.Int64("limit_ms", limit.Milliseconds()))
	}
}

// reconcileInterval é o tempo entre duas conferências, se ninguém acordar a rotina (RF-04).
const reconcileInterval = 5 * time.Second

// app é o serviço montado: a API e a rotina de conferência.
type app struct {
	handler http.Handler
	// reconcile roda até o contexto terminar.
	reconcile func(context.Context)
}

type appDeps struct {
	cfg  config.Config
	pool *pgxpool.Pool
	log  *slog.Logger
	// now é o relógio dos casos de uso, que os testes adiantam; o dos tokens é sempre o de
	// verdade.
	now func() time.Time
	// mercadoPago troca o transporte HTTP nos testes. Nil usa o padrão.
	mercadoPago http.RoundTripper
}

// newApp monta o serviço sobre o banco: repositórios, casos de uso, rotas e rotina.
func newApp(d appDeps) (app, error) {
	cfg, pool, log := d.cfg, d.pool, d.log
	readiness := service.NewReadiness(cfg.ReadinessTimeout, postgres.NewPinger(pool))
	store := postgres.NewBudgetStore(pool)
	// Os casos de uso não conhecem HTTP: o decorador põe o request_id nos logs deles.
	caseLog := slog.New(httpapi.WithRequestID(log.Handler()))
	now := truncated(d.now)
	worker := reconciler.New(reconcileInterval, log)
	budgets := service.NewBudgets(store, store, now, uuid.NewV7, cfg.BudgetValidity, worker.Wake, caseLog)
	paymentStore := postgres.NewPaymentStore(pool)
	newPayments := func(gateway port.PaymentGateway) *service.Payments {
		return service.NewPayments(service.PaymentsDeps{
			Budgets: store, Payments: paymentStore, UoW: store, Gateway: gateway,
			Now: now, NewID: uuid.NewV7, Log: caseLog, Wake: worker.Wake, MaxRefundAttempts: cfg.RefundMaxAttempts,
		})
	}

	deps := httpapi.ServerDeps{Readiness: readiness, Budgets: budgets, Decisions: budgets, Events: budgets, Log: log}
	var payments *service.Payments
	// As duas rotas opcionais só recebem valor no próprio ramo: um ponteiro nulo guardado na
	// interface não seria igual a nil.
	if cfg.PaymentGateway == config.GatewayFake {
		gateway := fakegateway.New(now, cfg.PixExpiration)
		payments = newPayments(gateway)
		deps.Simulator = simulator{gateway: gateway, payments: paymentStore, reconciler: payments}
	} else {
		gateway, err := mercadopago.New(mercadopago.Options{
			AccessToken: cfg.MPAccessToken, Expiration: cfg.PixExpiration, AutoApprove: cfg.MPSandboxAutoApprove,
			Now: now, Log: log, Transport: d.mercadoPago,
		})
		if err != nil {
			return app{}, err
		}
		payments = newPayments(gateway)
		deps.Webhook = mercadopago.NewVerifier(cfg.MPWebhookSecret)
	}
	deps.Payments, deps.Notifications = payments, payments

	return app{
		handler: httpapi.NewHandler(httpapi.NewServer(deps), httpapi.AuthConfig{
			Secret:  cfg.JWTSecret,
			Issuers: cfg.JWTIssuers,
			Now:     time.Now,
		}, cfg.DevRoutesEnabled, log),
		reconcile: func(ctx context.Context) { worker.Run(ctx, payments) },
	}, nil
}

// clock é o relógio dos casos de uso.
var clock = truncated(time.Now)

// truncated devolve o relógio now em UTC, truncado em microssegundos. O Postgres guarda
// microssegundos: sem truncar, a resposta logo depois de aprovar mostraria uma data que um
// GET posterior não repete.
func truncated(now func() time.Time) func() time.Time {
	return func() time.Time { return now().UTC().Truncate(time.Microsecond) }
}
