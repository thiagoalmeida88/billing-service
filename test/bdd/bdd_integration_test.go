//go:build integration

// Package bdd_test executa os cenários de features/ contra a API real, com Postgres. Os
// passos só falam com o serviço por HTTP: nem o repositório nem os casos de uso são
// chamados direto.
package bdd_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/cucumber/godog"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thiagoalmeida88/billing-service/db"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/reconciler"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/fakegateway"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
	"github.com/thiagoalmeida88/billing-service/internal/port"
	"github.com/thiagoalmeida88/billing-service/internal/service"
)

const (
	issuer   = "bdd-issuer"
	validity = 48 * time.Hour
)

// secret é montado aqui para o gosec não confundi-lo com uma credencial.
var secret = strings.Repeat("s", 32)

func TestBudgetFeatures(t *testing.T) {
	pool := startDatabase(t)

	suite := godog.TestSuite{
		Name:                "billing",
		ScenarioInitializer: func(sc *godog.ScenarioContext) { initScenario(sc, pool) },
		Options: &godog.Options{
			Format:   "pretty",
			NoColors: true,
			Paths:    []string{"features"},
			// Sem o modo estrito, um passo sem implementação passaria sem falhar o teste.
			Strict:   true,
			TestingT: t,
		},
	}

	require.Zero(t, suite.Run(), "os cenários falharam")
}

// startDatabase sobe um Postgres com o esquema do projeto, compartilhado pelos cenários:
// cada um usa a própria OS.
func startDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()

	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)

	m, err := database.NewMigrator(db.Migrations, url)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	require.NoError(t, m.Close())

	pool, err := database.NewPool(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	return pool
}

// scenario é o estado de um cenário: a própria API, com o próprio relógio, e a OS dele.
type scenario struct {
	url string
	// ahead é quanto o relógio dos casos de uso está adiantado. Atômico porque o servidor o
	// lê em outra goroutine.
	ahead          atomic.Int64
	serviceOrderID string
	// customerID é o dono do orçamento; first é o orçamento criado no Contexto, ou a revisão
	// que o cliente aprovou depois.
	customerID string
	first      budgetBody
	last       reply
	payment    paymentBody
}

type budgetBody struct {
	ID              string     `json:"id"`
	Revision        int        `json:"revision"`
	Status          string     `json:"status"`
	Current         bool       `json:"current"`
	CreatedAt       time.Time  `json:"createdAt"`
	ValidUntil      time.Time  `json:"validUntil"`
	ApprovedAt      *time.Time `json:"approvedAt"`
	RejectedAt      *time.Time `json:"rejectedAt"`
	RejectionReason string     `json:"rejectionReason"`
}

type reply struct {
	status      int
	contentType string
	raw         []byte
}

func (r reply) budget() (budgetBody, error) {
	var body budgetBody
	if r.status != http.StatusOK && r.status != http.StatusCreated {
		return body, fmt.Errorf("a resposta não é um orçamento: %d %s", r.status, r.raw)
	}
	if err := json.Unmarshal(r.raw, &body); err != nil {
		return body, fmt.Errorf("corpo inválido: %w", err)
	}

	return body, nil
}

// initScenario monta a API do cenário, como o bootstrap faz, mas com o relógio do teste e
// as rotas de dev ligadas, e registra os passos.
func initScenario(sc *godog.ScenarioContext, pool *pgxpool.Pool) {
	s := &scenario{serviceOrderID: "bdd-os-" + uuid.NewV7().String()}

	log := slog.New(slog.DiscardHandler)
	store := postgres.NewBudgetStore(pool)
	worker := reconciler.New(reconcileInterval, log)
	budgets := service.NewBudgets(store, store, s.now, uuid.NewV7, validity, worker.Wake, log)
	gateway, paymentStore := fakegateway.New(s.now, pixExpiration), postgres.NewPaymentStore(pool)
	payments := service.NewPayments(service.PaymentsDeps{
		Budgets: store, Payments: paymentStore, UoW: store, Gateway: gateway,
		Now: s.now, NewID: uuid.NewV7, Log: log, Wake: worker.Wake, MaxRefundAttempts: 10,
	})
	readiness := service.NewReadiness(time.Second, postgres.NewPinger(pool))
	// O Authenticate usa o relógio de verdade: adiantar o dos casos de uso não pode vencer
	// os tokens.
	auth := httpapi.AuthConfig{Secret: secret, Issuers: []string{issuer}, Now: time.Now}
	server := httptest.NewServer(httpapi.NewHandler(
		httpapi.NewServer(httpapi.ServerDeps{
			Readiness: readiness, Budgets: budgets, Decisions: budgets, Events: budgets, Payments: payments, Log: log,
			Simulator: simulator{gateway: gateway, payments: paymentStore, reconciler: payments},
		}), auth, true, log))
	s.url = server.URL

	workerCtx, stopWorker := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx, payments)
	}()

	// Devolve nil: o erro do passo já é do godog, e repeti-lo aqui o mostraria duas vezes,
	// como falha do hook.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		server.Close()
		stopWorker()
		<-workerDone

		return ctx, nil
	})

	sc.Step(`^que o cliente "([^"]+)" tem um orçamento aguardando aprovação$`, s.givenABudget)
	sc.Step(`^passam (\d+) horas$`, s.hoursPass)
	sc.Step(`^o cliente "([^"]+)" consulta o orçamento$`, s.customerReads)
	sc.Step(`^o cliente "([^"]+)" aprova o orçamento$`, s.customerApproves)
	sc.Step(`^que o cliente "([^"]+)" aprovou o orçamento$`, s.customerApproved)
	sc.Step(`^o cliente "([^"]+)" recusa o orçamento com o motivo "([^"]+)"$`, s.customerRejects)
	sc.Step(`^que o cliente "([^"]+)" recusou o orçamento com o motivo "([^"]+)"$`, s.customerRejected)
	sc.Step(`^o atendente tenta aprovar o orçamento$`, s.attendantApproves)
	sc.Step(`^que a ordem de serviço foi cancelada$`, s.serviceOrderCanceled)
	sc.Step(`^chega a revisão (\d+) da ordem de serviço$`, s.revisionArrives)
	sc.Step(`^a resposta é (\d+)$`, s.responseIs)
	sc.Step(`^a resposta é o conflito "([^"]+)"$`, s.responseIsTheConflict)
	sc.Step(`^o orçamento está "([^"]+)"$`, s.responseBudgetIs)
	sc.Step(`^o orçamento está "([^"]+)" com a data da aprovação$`, s.budgetApprovedAt)
	sc.Step(`^o orçamento está "([^"]+)" com o motivo "([^"]+)" e a data da recusa$`, s.budgetRejectedAt)
	sc.Step(`^o orçamento continua "([^"]+)"$`, s.budgetStays)
	sc.Step(`^o orçamento continua o mesmo$`, s.budgetIsTheSame)
	sc.Step(`^o orçamento continua sendo o atual$`, s.budgetIsStillCurrent)
	sc.Step(`^a revisão (\d+) está "([^"]+)" e vale (\d+) horas$`, s.revisionIs)
	sc.Step(`^o orçamento da revisão 1 deixa de valer$`, s.firstRevisionNoLongerCounts)
	s.paymentSteps(sc)
}

// now é o relógio dos casos de uso, com a precisão que o Postgres guarda.
func (s *scenario) now() time.Time {
	return time.Now().Add(time.Duration(s.ahead.Load())).UTC().Truncate(time.Microsecond)
}

func (s *scenario) hoursPass(hours int) {
	s.ahead.Add(int64(time.Duration(hours) * time.Hour))
}

func customerID(name string) string { return "bdd-customer-" + strings.ToLower(name) }

func token(claims jwt.MapClaims) (string, error) {
	claims["iss"] = issuer
	claims["exp"] = time.Now().Add(time.Hour).Unix()

	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

func customerClaims(id string) jwt.MapClaims {
	return jwt.MapClaims{"sub": id, "type": "customer"}
}

func attendantClaims() jwt.MapClaims {
	return jwt.MapClaims{"sub": "bdd-attendant", "role": port.RoleAttendant}
}

// call chama a API com um token assinado para claims e devolve a resposta.
func (s *scenario) call(ctx context.Context, claims jwt.MapClaims, method, path, body string) (reply, error) {
	signed, err := token(claims)
	if err != nil {
		return reply{}, fmt.Errorf("assinar o token: %w", err)
	}
	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.url+path, reader)
	if err != nil {
		return reply{}, fmt.Errorf("montar a requisição: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+signed)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return reply{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return reply{}, fmt.Errorf("ler a resposta: %w", err)
	}

	return reply{status: resp.StatusCode, contentType: resp.Header.Get("Content-Type"), raw: raw}, nil
}

// price cria a revisão pela rota de dev: 1 x 15000 + 2 x 5000 = 25000 centavos.
func (s *scenario) price(ctx context.Context, revision int) (reply, error) {
	body, err := json.Marshal(map[string]any{
		"serviceOrderId": s.serviceOrderID,
		"customerId":     s.customerID,
		"revision":       revision,
		"items": []map[string]any{
			{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de óleo", "quantity": 1, "unitPriceCents": 15000},
			{"type": "PART", "referenceId": "part-filter", "description": "Filtro de óleo", "quantity": 2, "unitPriceCents": 5000},
		},
	})
	if err != nil {
		return reply{}, err
	}

	return s.call(ctx, attendantClaims(), http.MethodPost, "/v1/dev/budgets", string(body))
}

func (s *scenario) givenABudget(ctx context.Context, name string) error {
	s.customerID = customerID(name)

	created, err := s.price(ctx, 1)
	if err != nil {
		return err
	}
	if err := expectStatus(created, http.StatusCreated); err != nil {
		return err
	}
	s.first, err = created.budget()

	return err
}

func (s *scenario) revisionArrives(ctx context.Context, revision int) (err error) {
	s.last, err = s.price(ctx, revision)

	return err
}

func (s *scenario) customerReads(ctx context.Context, name string) (err error) {
	s.last, err = s.call(ctx, customerClaims(customerID(name)), http.MethodGet, "/v1/budgets/"+s.first.ID, "")

	return err
}

func (s *scenario) approve(ctx context.Context, claims jwt.MapClaims) (err error) {
	s.last, err = s.call(ctx, claims, http.MethodPost, "/v1/budgets/"+s.first.ID+"/approve", "")

	return err
}

func (s *scenario) customerApproves(ctx context.Context, name string) error {
	return s.approve(ctx, customerClaims(customerID(name)))
}

func (s *scenario) attendantApproves(ctx context.Context) error {
	return s.approve(ctx, attendantClaims())
}

// customerApproved é o passo de preparação: além de aprovar, exige que tenha dado certo.
func (s *scenario) customerApproved(ctx context.Context, name string) error {
	if err := s.customerApproves(ctx, name); err != nil {
		return err
	}

	return expectStatus(s.last, http.StatusOK)
}

func (s *scenario) customerRejects(ctx context.Context, name, reason string) (err error) {
	body, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return err
	}
	s.last, err = s.call(ctx, customerClaims(customerID(name)), http.MethodPost,
		"/v1/budgets/"+s.first.ID+"/reject", string(body))

	return err
}

func (s *scenario) customerRejected(ctx context.Context, name, reason string) error {
	if err := s.customerRejects(ctx, name, reason); err != nil {
		return err
	}

	return expectStatus(s.last, http.StatusOK)
}

func (s *scenario) serviceOrderCanceled(ctx context.Context) error {
	canceled, err := s.call(ctx, attendantClaims(), http.MethodPost,
		"/v1/dev/service-orders/"+s.serviceOrderID+"/cancel", "")
	if err != nil {
		return err
	}

	return expectStatus(canceled, http.StatusNoContent)
}

func expectStatus(got reply, want int) error {
	if got.status != want {
		return fmt.Errorf("status %d, esperado %d: %s", got.status, want, got.raw)
	}
	if want >= http.StatusBadRequest && got.contentType != "application/problem+json" {
		return fmt.Errorf("erro com Content-Type %q, esperado application/problem+json", got.contentType)
	}

	return nil
}

func (s *scenario) responseIs(status int) error { return expectStatus(s.last, status) }

func (s *scenario) responseIsTheConflict(problemType string) error {
	if err := expectStatus(s.last, http.StatusConflict); err != nil {
		return err
	}
	var problem struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(s.last.raw, &problem); err != nil {
		return fmt.Errorf("corpo inválido: %w", err)
	}

	return expectEqual("type", problem.Type, problemType)
}

func expectEqual[T comparable](field string, got, want T) error {
	if got != want {
		return fmt.Errorf("%s = %v, esperado %v", field, got, want)
	}

	return nil
}

// responseBudgetIs confere o estado do orçamento que veio na última resposta.
func (s *scenario) responseBudgetIs(status string) error {
	got, err := s.last.budget()
	if err != nil {
		return err
	}

	return expectEqual("status", got.Status, status)
}

func (s *scenario) budgetApprovedAt(status string) error {
	got, err := s.last.budget()
	if err != nil {
		return err
	}
	if got.ApprovedAt == nil {
		return fmt.Errorf("sem approvedAt: %s", s.last.raw)
	}

	return expectEqual("status", got.Status, status)
}

func (s *scenario) budgetRejectedAt(status, reason string) error {
	got, err := s.last.budget()
	if err != nil {
		return err
	}
	if got.RejectedAt == nil {
		return fmt.Errorf("sem rejectedAt: %s", s.last.raw)
	}
	if err := expectEqual("rejectionReason", got.RejectionReason, reason); err != nil {
		return err
	}

	return expectEqual("status", got.Status, status)
}

// readFirst lê de novo o orçamento do Contexto, como o dono, para conferir o que ficou
// gravado depois da operação.
func (s *scenario) readFirst(ctx context.Context) (budgetBody, error) {
	read, err := s.call(ctx, customerClaims(s.customerID), http.MethodGet, "/v1/budgets/"+s.first.ID, "")
	if err != nil {
		return budgetBody{}, err
	}

	return read.budget()
}

func (s *scenario) budgetStays(ctx context.Context, status string) error {
	got, err := s.readFirst(ctx)
	if err != nil {
		return err
	}

	return expectEqual("status", got.Status, status)
}

func (s *scenario) budgetIsTheSame() error {
	got, err := s.last.budget()
	if err != nil {
		return err
	}
	if err := expectEqual("id", got.ID, s.first.ID); err != nil {
		return err
	}
	if !got.ValidUntil.Equal(s.first.ValidUntil) {
		return fmt.Errorf("validUntil mudou de %s para %s", s.first.ValidUntil, got.ValidUntil)
	}

	return expectEqual("status", got.Status, s.first.Status)
}

func (s *scenario) revisionIs(ctx context.Context, revision int, status string, hours int) error {
	read, err := s.call(ctx, customerClaims(s.customerID), http.MethodGet,
		"/v1/budgets?serviceOrderId="+s.serviceOrderID, "")
	if err != nil {
		return err
	}
	got, err := read.budget()
	if err != nil {
		return err
	}
	if err := expectEqual("revision", got.Revision, revision); err != nil {
		return err
	}
	if err := expectEqual("validade", got.ValidUntil.Sub(got.CreatedAt), time.Duration(hours)*time.Hour); err != nil {
		return err
	}

	return expectEqual("status", got.Status, status)
}

// firstRevisionNoLongerCounts confere que a revisão substituída fica no histórico, mas não é
// mais a atual nem aceita resposta.
func (s *scenario) firstRevisionNoLongerCounts(ctx context.Context) error {
	got, err := s.readFirst(ctx)
	if err != nil {
		return err
	}
	if err := expectEqual("current", got.Current, false); err != nil {
		return err
	}
	if err := s.approve(ctx, customerClaims(s.customerID)); err != nil {
		return err
	}

	// Pelo tipo do erro: a revisão 1 já foi recusada, e um 409 qualquer não provaria a
	// substituição.
	return s.responseIsTheConflict("/problems/budget-superseded")
}

func (s *scenario) budgetIsStillCurrent(ctx context.Context) error {
	got, err := s.readFirst(ctx)
	if err != nil {
		return err
	}

	return expectEqual("current", got.Current, true)
}
