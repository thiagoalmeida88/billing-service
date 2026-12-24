//go:build integration

package bootstrap_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thiagoalmeida88/billing-service/db"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/bootstrap"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
)

// seeded é uma linha "seeded" do log do seed.
type seeded struct {
	BudgetID       string `json:"budget_id"`
	ServiceOrderID string `json:"service_order_id"`
	Revision       int    `json:"revision"`
	Status         string `json:"status"`
	Current        bool   `json:"current"`
}

// runSeed roda o seed e devolve o log inteiro e as linhas "seeded".
func runSeed(t *testing.T) (string, []seeded) {
	t.Helper()

	logs := captureStdout(t)
	err := bootstrap.Run(t.Context(), []string{"seed"})
	out := logs()
	require.NoError(t, err, "log: %s", out)

	var entries []seeded
	for line := range strings.Lines(out) {
		var entry struct {
			Msg string `json:"msg"`
			seeded
		}
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		if entry.Msg == "seeded" {
			entries = append(entries, entry.seeded)
		}
	}

	return out, entries
}

func countBudgets(t *testing.T, url string) int {
	t.Helper()

	conn, err := pgx.Connect(t.Context(), url)
	require.NoError(t, err)
	defer func() { assert.NoError(t, conn.Close(t.Context())) }()

	var count int
	require.NoError(t, conn.QueryRow(t.Context(), "SELECT count(*) FROM budgets").Scan(&count))

	return count
}

func TestRunSeed(t *testing.T) {
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	databaseURL, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)

	m, err := database.NewMigrator(db.Migrations, databaseURL)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	require.NoError(t, m.Close())

	t.Setenv("DATABASE_URL", databaseURL)
	// O seed não precisa do segredo do JWT nem das rotas de dev.
	t.Setenv("JWT_SECRET", "")
	for _, name := range []string{"DEV_ROUTES_ENABLED", "BUDGET_VALIDITY"} {
		t.Setenv(name, "")
		require.NoError(t, os.Unsetenv(name))
	}

	pool, err := database.NewPool(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	store := postgres.NewBudgetStore(pool)

	firstLog, first := runSeed(t)
	secondLog, second := runSeed(t)
	now := time.Now()

	t.Run("RF-08 one budget in each state, read by the repository", func(t *testing.T) {
		want := map[string]budget.Status{
			"seed-os-pending":  budget.StatusPendingApproval,
			"seed-os-approved": budget.StatusApproved,
			"seed-os-rejected": budget.StatusRejected,
			"seed-os-expired":  budget.StatusExpired,
			"seed-os-canceled": budget.StatusCanceled,
			"seed-os-revised":  budget.StatusPendingApproval,
		}
		for serviceOrderID, status := range want {
			current, err := store.FindCurrent(t.Context(), serviceOrderID)
			require.NoError(t, err, serviceOrderID)

			assert.Equal(t, status, current.Status(now), serviceOrderID)
			assert.True(t, current.OwnedBy("seed-customer-1"), serviceOrderID)
		}

		expired, err := store.FindCurrent(t.Context(), "seed-os-expired")
		require.NoError(t, err)
		assert.Equal(t, budget.StatusPendingApproval, expired.StoredStatus(),
			"RF-06 the expiry comes from the clock, not from a write")
		assert.True(t, expired.ValidUntil().Before(now))
	})

	t.Run("RF-08 RF-02 a service order with two revisions", func(t *testing.T) {
		var revisions []seeded
		for _, entry := range first {
			if entry.ServiceOrderID == "seed-os-revised" {
				revisions = append(revisions, entry)
			}
		}

		require.Len(t, revisions, 2)
		assert.Equal(t, seeded{BudgetID: revisions[0].BudgetID, ServiceOrderID: "seed-os-revised",
			Revision: 1, Status: "REJECTED", Current: false}, revisions[0])
		assert.Equal(t, seeded{BudgetID: revisions[1].BudgetID, ServiceOrderID: "seed-os-revised",
			Revision: 2, Status: "PENDING_APPROVAL", Current: true}, revisions[1])
		previous, err := store.FindByID(t.Context(), uuid.MustParse(revisions[0].BudgetID))
		require.NoError(t, err)
		assert.True(t, previous.IsSuperseded())
		assert.Equal(t, 20000, int(mustFindCurrent(t, store, "seed-os-revised").Total()), "RF-02 the new revision has its own items")
	})

	t.Run("RF-08 logs the ID and the state of each budget, without the customer", func(t *testing.T) {
		assert.Len(t, first, 7)
		for _, entry := range first {
			b, err := store.FindByID(t.Context(), uuid.MustParse(entry.BudgetID))
			require.NoError(t, err, entry.BudgetID)
			assert.Equal(t, string(b.Status(now)), entry.Status, entry.ServiceOrderID)
		}
		assert.NotContains(t, firstLog, "seed-customer-1", "RNF-05")
		assert.NotContains(t, firstLog, "Troca de óleo", "RNF-05")
	})

	t.Run("RF-08 running again creates nothing and does not fail", func(t *testing.T) {
		assert.Equal(t, 7, countBudgets(t, databaseURL))
		assert.NotContains(t, secondLog, "budget_created")
		assert.NotContains(t, secondLog, `"msg":"budget_approved"`)
		assert.NotContains(t, secondLog, `"msg":"budget_rejected"`)
		assert.NotContains(t, secondLog, `"msg":"budget_canceled"`)

		currentOf := func(entries []seeded) map[string]seeded {
			byOrder := map[string]seeded{}
			for _, entry := range entries {
				if entry.Current {
					byOrder[entry.ServiceOrderID] = entry
				}
			}
			return byOrder
		}
		assert.Equal(t, currentOf(first), currentOf(second), "the same budgets, in the same states")
	})
}

func mustFindCurrent(t *testing.T, store *postgres.BudgetStore, serviceOrderID string) *budget.Budget {
	t.Helper()

	b, err := store.FindCurrent(t.Context(), serviceOrderID)
	require.NoError(t, err)

	return b
}
