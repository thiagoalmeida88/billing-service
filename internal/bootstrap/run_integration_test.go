//go:build integration

package bootstrap_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thiagoalmeida88/billing-service/db"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/bootstrap"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

func TestRunWithDatabase(t *testing.T) {
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	databaseURL, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)

	// Com folga no prazo, para a primeira conexão não falhar numa máquina de CI lenta.
	addr, stop, result := startRun(t, map[string]string{"DATABASE_URL": databaseURL, "READINESS_TIMEOUT": "5s"})

	assert.Equal(t, http.StatusOK, getStatus(t, addr, "/v1/ready"), "RF-02 the database is up")

	require.NoError(t, container.Stop(t.Context(), nil))

	assert.Equal(t, http.StatusServiceUnavailable, getStatus(t, addr, "/v1/ready"), "RF-02 the database went down")
	assert.Equal(t, http.StatusOK, getStatus(t, addr, "/v1/health"), "RF-01 health does not depend on the database")

	stop()
	requireStopped(t, result)
}

// Com as migrações de verdade do projeto, que têm de aplicar e desfazer.
func TestRunMigrate(t *testing.T) {
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	databaseURL, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("JWT_SECRET", "")

	m, err := database.NewMigrator(db.Migrations, databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, m.Close()) })

	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "up"}), "RF-07 applies the schema without the JWT secret")
	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "up"}), "RF-07 nothing to apply is not an error")
	version, dirty, err := m.Version()
	require.NoError(t, err)
	assert.Equal(t, uint(3), version)
	assert.False(t, dirty)
	assert.True(t, tableExists(t, databaseURL, "payments"), "spec 003 RF-01 creates payments")
	budgetTables := []string{"budgets", "budget_items", "canceled_service_orders"}
	for _, table := range budgetTables {
		assert.True(t, tableExists(t, databaseURL, table), "spec 002 RF-02 creates %s", table)
	}

	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "down"}), "RF-07 undoes the last version")
	version, _, err = m.Version()
	require.NoError(t, err)
	assert.Equal(t, uint(2), version)
	assert.False(t, tableExists(t, databaseURL, "payments"), "spec 003 RF-01 the down drops payments")

	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "down"}))
	version, _, err = m.Version()
	require.NoError(t, err)
	assert.Equal(t, uint(1), version)
	for _, table := range budgetTables {
		assert.False(t, tableExists(t, databaseURL, table), "spec 002 RF-02 the down drops %s", table)
	}

	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "down"}))
	_, _, err = m.Version()
	require.ErrorIs(t, err, database.ErrNoVersion)

	// Uma migração quebrada deixa o banco dirty, e o comando tem de falhar.
	broken, err := database.NewMigrator(fstest.MapFS{
		"migrations/000001_broken.up.sql": {Data: []byte("SELECT broken;")},
	}, databaseURL)
	require.NoError(t, err)
	require.Error(t, broken.Up())
	require.NoError(t, broken.Close())

	for _, direction := range []string{"up", "down"} {
		err := bootstrap.Run(t.Context(), []string{"migrate", direction})
		require.ErrorContains(t, err, "Dirty database version 1", "RF-07 migrate %s must report the failure", direction)
	}
}

func tableExists(t *testing.T, url, table string) bool {
	t.Helper()

	conn, err := pgx.Connect(t.Context(), url)
	require.NoError(t, err)
	defer func() { assert.NoError(t, conn.Close(t.Context())) }()

	var exists bool
	require.NoError(t, conn.QueryRow(t.Context(), "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))

	return exists
}

const (
	owner           = "customer-owner-77"
	itemDescription = "Troca de óleo sintético"
)

// safeBuffer deixa o log ser escrito por várias requisições ao mesmo tempo.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// budgetAPI é a API montada como em produção, sobre um Postgres só do teste.
type budgetAPI struct {
	url         string
	databaseURL string
	store       *postgres.BudgetStore
	logs        *safeBuffer
	// ahead é quanto o relógio dos casos de uso está adiantado. Atômico porque o servidor o
	// lê em outra goroutine.
	ahead atomic.Int64
}

// advance adianta o relógio dos casos de uso até o fim do teste t.
func (api *budgetAPI) advance(t *testing.T, d time.Duration) {
	t.Helper()

	api.ahead.Store(int64(d))
	t.Cleanup(func() { api.ahead.Store(0) })
}

func newBudgetAPI(t *testing.T, devRoutes bool) *budgetAPI {
	t.Helper()

	return newAPI(t, func(cfg *config.Config) { cfg.DevRoutesEnabled = devRoutes }, nil)
}

// newAPI sobe a API e a rotina de conferência. mercadoPago atende as chamadas do SDK.
func newAPI(t *testing.T, change func(*config.Config), mercadoPago http.RoundTripper) *budgetAPI {
	t.Helper()

	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	databaseURL, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)

	m, err := database.NewMigrator(db.Migrations, databaseURL)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	require.NoError(t, m.Close())

	pool, err := database.NewPool(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	logs := &safeBuffer{}
	cfg := config.Config{
		JWTSecret:         testKey(),
		JWTIssuers:        []string{testIssuer},
		ReadinessTimeout:  5 * time.Second,
		BudgetValidity:    48 * time.Hour,
		PaymentGateway:    config.GatewayFake,
		PixExpiration:     30 * time.Minute,
		RefundMaxAttempts: 10,
	}
	change(&cfg)
	api := &budgetAPI{databaseURL: databaseURL, store: postgres.NewBudgetStore(pool), logs: logs}
	now := func() time.Time { return time.Now().Add(time.Duration(api.ahead.Load())) }
	handler, reconcile, err := bootstrap.NewApp(cfg, pool, slog.New(slog.NewJSONHandler(logs, nil)), now, mercadoPago)
	require.NoError(t, err)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		reconcile(ctx)
	}()
	t.Cleanup(func() {
		stop()
		<-stopped
	})
	api.url = srv.URL

	return api
}

// insert grava um orçamento direto pelo repositório, para o teste escolher a data de criação:
// a rota de dev usa sempre o relógio do serviço.
func (api *budgetAPI) insert(t *testing.T, serviceOrderID string, created time.Time) *budget.Budget {
	t.Helper()

	b, err := budget.New(budget.NewParams{
		ID:             uuid.NewV7(),
		ServiceOrderID: serviceOrderID,
		CustomerID:     owner,
		Revision:       1,
		Items: []budget.ItemParams{
			{Type: budget.ItemService, ReferenceID: "svc-oil", Description: itemDescription, Quantity: 1, UnitPriceCents: 15000},
		},
		Now:      created,
		Validity: 48 * time.Hour,
	})
	require.NoError(t, err)
	err = api.store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
		return tx.Insert(t.Context(), b)
	})
	require.NoError(t, err)

	return b
}

type reply struct {
	status int
	body   map[string]any
	header http.Header
}

func (api *budgetAPI) call(t *testing.T, method, path, token, body string) reply {
	t.Helper()

	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, api.url+path, reader)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { assert.NoError(t, resp.Body.Close()) }()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var decoded map[string]any
	if len(raw) > 0 {
		require.NoError(t, json.Unmarshal(raw, &decoded))
	}

	return reply{status: resp.StatusCode, body: decoded, header: resp.Header}
}

func customerToken(t *testing.T, subject string) string {
	t.Helper()

	return signToken(t, jwt.MapClaims{"sub": subject, "type": "customer"})
}

func employeeToken(t *testing.T, role string) string {
	t.Helper()

	return signToken(t, jwt.MapClaims{"sub": "employee-1", "role": role})
}

func signToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()

	claims["iss"] = testIssuer
	claims["exp"] = time.Now().Add(time.Hour).Unix()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(testKey()))
	require.NoError(t, err)

	return token
}

func TestBudgetAPI(t *testing.T) {
	api := newBudgetAPI(t, false)
	now := time.Now().UTC()

	t.Run("RF-08 with the default configuration, the dev routes are 404 even for an attendant", func(t *testing.T) {
		create := api.call(t, http.MethodPost, "/v1/dev/budgets", employeeToken(t, port.RoleAttendant), devBudget(t, "os-off", 1))
		cancel := api.call(t, http.MethodPost, "/v1/dev/service-orders/os-off/cancel", employeeToken(t, port.RoleAttendant), "")

		assert.Equal(t, http.StatusNotFound, create.status)
		assert.Equal(t, http.StatusNotFound, cancel.status)
		assert.Equal(t, "application/problem+json", create.header.Get("Content-Type"), "RNF-03")
	})

	t.Run("RF-03 who can read a budget", func(t *testing.T) {
		b := api.insert(t, "os-read", now)
		path := "/v1/budgets/" + b.ID().String()

		for name, tc := range map[string]struct {
			token string
			want  int
		}{
			"RF-03 the owner":        {customerToken(t, owner), http.StatusOK},
			"RF-03 an attendant":     {employeeToken(t, port.RoleAttendant), http.StatusOK},
			"RF-03 an admin":         {employeeToken(t, port.RoleAdmin), http.StatusOK},
			"RF-03 another customer": {customerToken(t, "customer-other"), http.StatusNotFound},
			"RF-03 a mechanic":       {employeeToken(t, port.RoleMechanic), http.StatusForbidden},
		} {
			t.Run(name, func(t *testing.T) {
				got := api.call(t, http.MethodGet, path, tc.token, "")

				assert.Equal(t, tc.want, got.status)
			})
		}

		got := api.call(t, http.MethodGet, path, customerToken(t, owner), "")
		assert.Equal(t, "PENDING_APPROVAL", got.body["status"])
		assert.Equal(t, true, got.body["current"])
		assert.InDelta(t, 15000, got.body["totalCents"], 0)
		assert.NotContains(t, got.body, "customerId", "RF-03 the customer ID is not in the response")
	})

	t.Run("RF-03 gets the current budget of a service order", func(t *testing.T) {
		b := api.insert(t, "os-current", now)

		got := api.call(t, http.MethodGet, "/v1/budgets?serviceOrderId=os-current", customerToken(t, owner), "")

		assert.Equal(t, http.StatusOK, got.status)
		assert.Equal(t, b.ID().String(), got.body["id"])
	})

	t.Run("RF-04 approves, and a later read shows the same instant", func(t *testing.T) {
		b := api.insert(t, "os-approve", now)
		path := "/v1/budgets/" + b.ID().String()

		approved := api.call(t, http.MethodPost, path+"/approve", customerToken(t, owner), "")
		again := api.call(t, http.MethodPost, path+"/approve", customerToken(t, owner), "")
		read := api.call(t, http.MethodGet, path, customerToken(t, owner), "")

		require.Equal(t, http.StatusOK, approved.status)
		assert.Equal(t, "APPROVED", approved.body["status"])
		assert.Equal(t, http.StatusOK, again.status, "RF-04 approving again changes nothing")
		assert.Equal(t, approved.body["approvedAt"], again.body["approvedAt"])
		assert.Equal(t, approved.body["approvedAt"], read.body["approvedAt"], "RF-04 the clock has the database precision")
	})

	t.Run("RF-05 rejects with a reason, and a reason outside the list is 400", func(t *testing.T) {
		b := api.insert(t, "os-reject", now)
		path := "/v1/budgets/" + b.ID().String() + "/reject"

		invalid := api.call(t, http.MethodPost, path, customerToken(t, owner), `{"reason":"TOO_SLOW"}`)
		rejected := api.call(t, http.MethodPost, path, customerToken(t, owner), `{"reason":"PRICE_TOO_HIGH"}`)
		approve := api.call(t, http.MethodPost, "/v1/budgets/"+b.ID().String()+"/approve", customerToken(t, owner), "")

		assert.Equal(t, http.StatusBadRequest, invalid.status)
		assert.Equal(t, "application/problem+json", invalid.header.Get("Content-Type"), "RNF-03")
		assert.Equal(t, "reason: must be PRICE_TOO_HIGH, NOT_NOW, ELSEWHERE or OTHER", invalid.body["detail"])
		assert.NotContains(t, invalid.body["detail"], "TOO_SLOW", "RNF-03 the value sent is not echoed")
		assert.Equal(t, http.StatusOK, rejected.status)
		assert.Equal(t, "REJECTED", rejected.body["status"])
		assert.Equal(t, "PRICE_TOO_HIGH", rejected.body["rejectionReason"])
		assert.Equal(t, http.StatusConflict, approve.status)
		assert.Equal(t, "/problems/budget-invalid-transition", approve.body["type"])
	})

	t.Run("RF-04 RF-05 an employee cannot decide", func(t *testing.T) {
		b := api.insert(t, "os-employee", now)

		got := api.call(t, http.MethodPost, "/v1/budgets/"+b.ID().String()+"/approve", employeeToken(t, port.RoleAdmin), "")

		assert.Equal(t, http.StatusForbidden, got.status)
		assert.Equal(t, "application/problem+json", got.header.Get("Content-Type"), "RNF-03")
	})

	t.Run("RF-06 an expired budget shows EXPIRED and does not accept approval", func(t *testing.T) {
		b := api.insert(t, "os-expired", now)
		path := "/v1/budgets/" + b.ID().String()
		api.advance(t, 49*time.Hour)

		read := api.call(t, http.MethodGet, path, customerToken(t, owner), "")
		approve := api.call(t, http.MethodPost, path+"/approve", customerToken(t, owner), "")

		assert.Equal(t, "EXPIRED", read.body["status"])
		assert.Equal(t, http.StatusConflict, approve.status)
		assert.Equal(t, "/problems/budget-expired", approve.body["type"])
		stored, err := api.store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, budget.StatusPendingApproval, stored.StoredStatus(), "RF-06 the read does not write")
	})

	t.Run("RNF-02 approval and rejection at the same time: one 200 and one 409", func(t *testing.T) {
		b := api.insert(t, "os-race", now)
		path := "/v1/budgets/" + b.ID().String()
		token := customerToken(t, owner)
		ops := []struct{ suffix, body string }{{"/approve", ""}, {"/reject", `{"reason":"NOT_NOW"}`}}
		// As requisições ficam prontas antes: nas goroutines, só o envio, sem require.
		requests := make([]*http.Request, 0, len(ops))
		for _, op := range ops {
			var body io.Reader = http.NoBody
			if op.body != "" {
				body = strings.NewReader(op.body)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+path+op.suffix, body)
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			requests = append(requests, req)
		}
		start := make(chan struct{})
		statuses := make([]int, len(requests))
		errs := make([]error, len(requests))
		var wg sync.WaitGroup
		for i, req := range requests {
			wg.Go(func() {
				<-start
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					errs[i] = err
					return
				}
				statuses[i] = resp.StatusCode
				errs[i] = resp.Body.Close()
			})
		}

		close(start)
		wg.Wait()

		for _, err := range errs {
			require.NoError(t, err)
		}
		assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, statuses)
	})

	t.Run("RNF-05 the log has no token, customer ID nor item description, and has the request ID", func(t *testing.T) {
		b := api.insert(t, "os-log", now)
		token := customerToken(t, owner)

		api.call(t, http.MethodPost, "/v1/budgets/"+b.ID().String()+"/approve", token, "")

		logs := api.logs.String()
		assert.NotContains(t, logs, token)
		assert.NotContains(t, logs, owner)
		assert.NotContains(t, logs, itemDescription)
		var approvedLine map[string]any
		for line := range strings.Lines(logs) {
			var entry map[string]any
			require.NoError(t, json.Unmarshal([]byte(line), &entry))
			if entry["msg"] == "budget_approved" && entry["budget_id"] == b.ID().String() {
				approvedLine = entry
			}
		}
		require.NotNil(t, approvedLine, "the use case logs the approval")
		assert.NotEmpty(t, approvedLine["request_id"], "the use case log carries the request ID")
	})
}

// devBudget é o corpo de POST /v1/dev/budgets: 15000 + 2 × 5000 = 25000 de total.
func devBudget(t *testing.T, serviceOrderID string, revision int) string {
	t.Helper()

	body, err := json.Marshal(map[string]any{
		"serviceOrderId": serviceOrderID,
		"customerId":     owner,
		"revision":       revision,
		"items": []map[string]any{
			{"type": "SERVICE", "referenceId": "svc-oil", "description": itemDescription, "quantity": 1, "unitPriceCents": 15000},
			{"type": "PART", "referenceId": "part-filter", "description": "Filtro de óleo", "quantity": 2, "unitPriceCents": 5000},
		},
	})
	require.NoError(t, err)

	return string(body)
}

func TestDevRoutesAPI(t *testing.T) {
	api := newBudgetAPI(t, true)
	attendant := employeeToken(t, port.RoleAttendant)

	t.Run("RF-01 RF-02 creates, ignores a repeated revision and replaces with the next one", func(t *testing.T) {
		first := api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-rev", 1))
		repeated := api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-rev", 1))
		second := api.call(t, http.MethodPost, "/v1/dev/budgets", employeeToken(t, port.RoleAdmin), devBudget(t, "os-rev", 2))
		older := api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-rev", 1))
		old := api.call(t, http.MethodGet, "/v1/budgets/"+first.body["id"].(string), attendant, "")

		assert.Equal(t, http.StatusCreated, first.status)
		assert.InDelta(t, 25000, first.body["totalCents"], 0, "RF-01 the total is the sum of the items")
		assert.Equal(t, "PENDING_APPROVAL", first.body["status"])
		assert.NotContains(t, first.body, "customerId")
		assert.Equal(t, http.StatusOK, repeated.status, "RF-02 a repeated revision creates nothing")
		assert.Equal(t, first.body["id"], repeated.body["id"])
		assert.Equal(t, http.StatusCreated, second.status)
		assert.NotEqual(t, first.body["id"], second.body["id"], "RF-02 each revision has its own ID")
		assert.Equal(t, http.StatusOK, older.status, "RF-02 an older revision returns the current one")
		assert.Equal(t, second.body["id"], older.body["id"])
		assert.Equal(t, false, old.body["current"], "RF-02 the previous revision stays in the history")
	})

	t.Run("RF-01 invalid data is 400 with the field", func(t *testing.T) {
		body := strings.Replace(devBudget(t, "os-invalid", 1), `"quantity":1`, `"quantity":0`, 1)

		got := api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, body)

		assert.Equal(t, http.StatusBadRequest, got.status)
		assert.Equal(t, "items[0].quantity: must be between 1 and 9999", got.body["detail"])
	})

	t.Run("RF-02 RN-02 a newer revision over an approved budget is 409", func(t *testing.T) {
		created := api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-approved", 1))
		approve := api.call(t, http.MethodPost, "/v1/budgets/"+created.body["id"].(string)+"/approve", customerToken(t, owner), "")

		got := api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-approved", 2))

		require.Equal(t, http.StatusOK, approve.status)
		assert.Equal(t, http.StatusConflict, got.status)
		assert.Equal(t, "/problems/budget-already-approved", got.body["type"])
	})

	t.Run("RF-07 cancels with a budget, and repeating changes nothing", func(t *testing.T) {
		api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-cancel", 1))

		first := api.call(t, http.MethodPost, "/v1/dev/service-orders/os-cancel/cancel", attendant, "")
		again := api.call(t, http.MethodPost, "/v1/dev/service-orders/os-cancel/cancel", attendant, "")
		current := api.call(t, http.MethodGet, "/v1/budgets?serviceOrderId=os-cancel", attendant, "")

		assert.Equal(t, http.StatusNoContent, first.status)
		assert.Equal(t, http.StatusNoContent, again.status)
		assert.Equal(t, "CANCELED", current.body["status"])
	})

	t.Run("RF-07 cancels without a budget, and then the service order takes no budget", func(t *testing.T) {
		cancel := api.call(t, http.MethodPost, "/v1/dev/service-orders/os-early/cancel", attendant, "")
		create := api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-early", 1))

		assert.Equal(t, http.StatusNoContent, cancel.status)
		assert.Equal(t, http.StatusConflict, create.status)
		assert.Equal(t, "/problems/service-order-canceled", create.body["type"])
	})

	t.Run("RF-08 a mechanic and a customer are forbidden", func(t *testing.T) {
		mechanic := api.call(t, http.MethodPost, "/v1/dev/budgets", employeeToken(t, port.RoleMechanic), devBudget(t, "os-forbidden", 1))
		customer := api.call(t, http.MethodPost, "/v1/dev/service-orders/os-forbidden/cancel", customerToken(t, owner), "")
		after := api.call(t, http.MethodGet, "/v1/budgets?serviceOrderId=os-forbidden", attendant, "")

		assert.Equal(t, http.StatusForbidden, mechanic.status)
		assert.Equal(t, http.StatusForbidden, customer.status)
		assert.Equal(t, http.StatusNotFound, after.status, "RF-08 nothing was created")
	})

	t.Run("RF-07 creating and canceling at the same time ends canceled or not created", func(t *testing.T) {
		for i := range 5 {
			serviceOrderID := "os-race-" + strconv.Itoa(i)
			create, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+"/v1/dev/budgets",
				strings.NewReader(devBudget(t, serviceOrderID, 1)))
			require.NoError(t, err)
			cancel, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
				api.url+"/v1/dev/service-orders/"+serviceOrderID+"/cancel", http.NoBody)
			require.NoError(t, err)
			requests := []*http.Request{create, cancel}
			for _, req := range requests {
				req.Header.Set("Authorization", "Bearer "+attendant)
				req.Header.Set("Content-Type", "application/json")
			}

			start := make(chan struct{})
			statuses := make([]int, len(requests))
			errs := make([]error, len(requests))
			var wg sync.WaitGroup
			for j, req := range requests {
				wg.Go(func() {
					<-start
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						errs[j] = err
						return
					}
					statuses[j] = resp.StatusCode
					errs[j] = resp.Body.Close()
				})
			}
			close(start)
			wg.Wait()

			for _, err := range errs {
				require.NoError(t, err)
			}
			assert.Equal(t, http.StatusNoContent, statuses[1])
			current := api.call(t, http.MethodGet, "/v1/budgets?serviceOrderId="+serviceOrderID, attendant, "")
			switch statuses[0] {
			case http.StatusCreated:
				assert.Equal(t, "CANCELED", current.body["status"], "RF-07 created first, then canceled")
			case http.StatusConflict:
				assert.Equal(t, http.StatusNotFound, current.status, "RF-07 canceled first, never created")
			default:
				assert.Failf(t, "unexpected status", "create returned %d", statuses[0])
			}
		}
	})

	t.Run("RNF-05 the log has no customer ID nor item description", func(t *testing.T) {
		api.call(t, http.MethodPost, "/v1/dev/budgets", attendant, devBudget(t, "os-privacy", 1))
		api.call(t, http.MethodPost, "/v1/dev/service-orders/os-privacy/cancel", attendant, "")

		logs := api.logs.String()
		assert.Contains(t, logs, "budget_created")
		assert.Contains(t, logs, "budget_canceled")
		assert.NotContains(t, logs, owner)
		assert.NotContains(t, logs, itemDescription)
		assert.NotContains(t, logs, "Filtro de óleo")
	})
}
