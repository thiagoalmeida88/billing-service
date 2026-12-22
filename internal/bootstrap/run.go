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
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
	"github.com/thiagoalmeida88/billing-service/internal/platform/httpserver"
	"github.com/thiagoalmeida88/billing-service/internal/platform/logger"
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
	srv := httpserver.New(cfg.HTTPAddr, newHandler(cfg, pool, log, clock))
	// Sem isto, os erros internos do net/http sairiam em texto, fora do padrão JSON.
	srv.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelError)

	log.InfoContext(ctx, "starting", slog.String("addr", cfg.HTTPAddr))
	if cfg.DevRoutesEnabled {
		// Em warn, para não passar despercebido se for ligado fora do desenvolvimento.
		log.WarnContext(ctx, "dev_routes_enabled")
	}

	closeLimit := cfg.ShutdownTimeout
	var stopBy time.Time
	logged := make(chan struct{})
	cancelLog := context.AfterFunc(ctx, func() {
		defer close(logged)
		// Devolve o comportamento padrão dos sinais: um segundo Ctrl+C encerra na hora.
		stopSignals()
		stopBy = time.Now().Add(cfg.ShutdownTimeout)
		log.Info("shutting_down", slog.Int64("timeout_ms", cfg.ShutdownTimeout.Milliseconds()))
	})

	// Guarda um décimo do prazo para fechar o banco, mesmo que o servidor gaste todo o resto.
	err = httpserver.Run(ctx, srv, cfg.ShutdownTimeout-cfg.ShutdownTimeout/10)

	// Se o encerramento começou, espera o registro dele, para a ordem do log não variar.
	if !cancelLog() {
		<-logged
		closeLimit = time.Until(stopBy)
	}

	// Só depois do servidor, porque as requisições em andamento ainda usam o banco. O prazo
	// é o que sobrou do encerramento, para o total não passar de SHUTDOWN_TIMEOUT (RNF-06).
	if !database.Close(pool, closeLimit) {
		log.Warn("database_close_timeout", slog.Int64("limit_ms", closeLimit.Milliseconds()))
	}
	if err != nil {
		return err
	}
	log.Info("stopped")

	return nil
}

// newHandler monta a API sobre o banco: repositório, casos de uso e rotas. now é o relógio
// dos casos de uso, que os testes adiantam; o dos tokens é sempre o de verdade.
func newHandler(cfg config.Config, pool *pgxpool.Pool, log *slog.Logger, now func() time.Time) http.Handler {
	readiness := service.NewReadiness(cfg.ReadinessTimeout, postgres.NewPinger(pool))
	store := postgres.NewBudgetStore(pool)
	// Os casos de uso não conhecem HTTP: o decorador põe o request_id nos logs deles.
	budgets := service.NewBudgets(store, store, truncated(now), uuid.NewV7, cfg.BudgetValidity,
		slog.New(httpapi.WithRequestID(log.Handler())))

	return httpapi.NewHandler(httpapi.NewServer(readiness, budgets, budgets, budgets, log), httpapi.AuthConfig{
		Secret:  cfg.JWTSecret,
		Issuers: cfg.JWTIssuers,
		Now:     time.Now,
	}, cfg.DevRoutesEnabled, log)
}

// clock é o relógio dos casos de uso.
var clock = truncated(time.Now)

// truncated devolve o relógio now em UTC, truncado em microssegundos. O Postgres guarda
// microssegundos: sem truncar, a resposta logo depois de aprovar mostraria uma data que um
// GET posterior não repete.
func truncated(now func() time.Time) func() time.Time {
	return func() time.Time { return now().UTC().Truncate(time.Microsecond) }
}
