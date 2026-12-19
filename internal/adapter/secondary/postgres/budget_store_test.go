//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"io/fs"
	"math"
	"os"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thiagoalmeida88/billing-service/db"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// sharedPool aponta para um Postgres com as migrações aplicadas, criado uma vez para o
// pacote. Cada teste usa OS com IDs próprios, então não depende dos outros nem da ordem.
var sharedPool *pgxpool.Pool

func TestMain(m *testing.M) {
	os.Exit(runWithDatabase(m))
}

func runWithDatabase(m *testing.M) int {
	ctx := context.Background()

	container, err := tcpostgres.Run(ctx, "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	if container != nil {
		defer func() { _ = testcontainers.TerminateContainer(container) }()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "start postgres:", err)
		return 1
	}
	url, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintln(os.Stderr, "connection string:", err)
		return 1
	}
	sharedPool, err = pgxpool.New(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool:", err)
		return 1
	}
	defer sharedPool.Close()

	if err := applyMigrations(ctx, sharedPool); err != nil {
		fmt.Fprintln(os.Stderr, "migrations:", err)
		return 1
	}

	return m.Run()
}

// applyMigrations roda os .up.sql em ordem. O adapter não pode importar o migrador da
// plataforma (depguard); o teste das migrações em si fica em db/.
func applyMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	files, err := fs.Glob(db.Migrations, "migrations/*.up.sql")
	if err != nil {
		return err
	}
	slices.Sort(files)

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	for _, file := range files {
		sql, err := fs.ReadFile(db.Migrations, file)
		if err != nil {
			return err
		}
		// O protocolo simples aceita vários comandos num texto só.
		if _, err := conn.Conn().PgConn().Exec(ctx, string(sql)).ReadAll(); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}

	return nil
}

var created = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

// newServiceOrderID devolve um ID de OS que nenhum outro teste usa.
func newServiceOrderID(t *testing.T) string {
	t.Helper()

	return "os-" + uuid.NewV7().String()
}

func newBudget(t *testing.T, serviceOrderID string, revision int) *budget.Budget {
	t.Helper()

	b, err := budget.New(budget.NewParams{
		ID:             uuid.NewV7(),
		ServiceOrderID: serviceOrderID,
		CustomerID:     "customer-a",
		Revision:       revision,
		Items: []budget.ItemParams{
			{Type: budget.ItemService, ReferenceID: "svc-1", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: 15000},
			{Type: budget.ItemPart, ReferenceID: "part-1", Description: "Filtro de óleo", Quantity: 2, UnitPriceCents: 5000},
		},
		Now:      created,
		Validity: 48 * time.Hour,
	})
	require.NoError(t, err)

	return b
}

// insert grava o orçamento pela unidade de trabalho, o único caminho de criação.
func insert(t *testing.T, store *postgres.BudgetStore, b *budget.Budget) {
	t.Helper()

	err := store.WithServiceOrder(t.Context(), b.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
		return tx.Insert(t.Context(), b)
	})
	require.NoError(t, err)
}

func TestBudgetStoreRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("RF-02 RNF-01 reads back by ID and as the current revision, with the items in order", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		b := newBudget(t, newServiceOrderID(t), 1)
		insert(t, store, b)

		byID, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		current, err := store.FindCurrent(t.Context(), b.ServiceOrderID())
		require.NoError(t, err)

		for _, got := range []*budget.Budget{byID, current} {
			assert.Equal(t, b.ID(), got.ID())
			assert.Equal(t, b.ServiceOrderID(), got.ServiceOrderID())
			assert.Equal(t, "customer-a", got.CustomerID())
			assert.Equal(t, 1, got.Revision())
			assert.Equal(t, money.Cents(25000), got.Total())
			assert.Equal(t, budget.StatusPendingApproval, got.StoredStatus())
			assert.Equal(t, created, got.CreatedAt())
			assert.Equal(t, created.Add(48*time.Hour), got.ValidUntil())
			assert.Equal(t, 1, got.Version())
			assert.True(t, got.ApprovedAt().IsZero(), "NULL is read as the zero instant")
			assert.True(t, got.SupersededAt().IsZero())
			assert.Equal(t, b.Items(), got.Items())
		}
	})

	t.Run("RNF-01 keeps a total that does not fit in 32 bits", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		b, err := budget.New(budget.NewParams{
			ID: uuid.NewV7(), ServiceOrderID: newServiceOrderID(t), CustomerID: "customer-a", Revision: 1,
			Items: []budget.ItemParams{{
				Type: budget.ItemPart, ReferenceID: "part-9", Description: "Motor", Quantity: 9999, UnitPriceCents: 900_000_000_000,
			}},
			Now: created, Validity: time.Hour,
		})
		require.NoError(t, err)
		insert(t, store, b)

		got, err := store.FindByID(t.Context(), b.ID())

		require.NoError(t, err)
		assert.Equal(t, money.Cents(8_999_100_000_000_000), got.Total())
		assert.Equal(t, money.Cents(900_000_000_000), got.Items()[0].UnitPrice())
	})

	t.Run("RF-03 an unknown ID is not found", func(t *testing.T) {
		t.Parallel()

		_, err := postgres.NewBudgetStore(sharedPool).FindByID(t.Context(), uuid.NewV7())

		assert.ErrorIs(t, err, budget.ErrNotFound)
	})

	t.Run("RF-03 a service order without budget is not found", func(t *testing.T) {
		t.Parallel()

		_, err := postgres.NewBudgetStore(sharedPool).FindCurrent(t.Context(), newServiceOrderID(t))

		assert.ErrorIs(t, err, budget.ErrNotFound)
	})
}

func TestBudgetStoreUpdate(t *testing.T) {
	t.Parallel()

	t.Run("RF-04 RNF-02 writes with the version read and advances it", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		b := newBudget(t, newServiceOrderID(t), 1)
		insert(t, store, b)
		read, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		_, err = read.Approve(created.Add(time.Hour))
		require.NoError(t, err)

		require.NoError(t, store.Update(t.Context(), read))

		got, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, budget.StatusApproved, got.StoredStatus())
		assert.Equal(t, created.Add(time.Hour), got.ApprovedAt())
		assert.Equal(t, 2, got.Version())
	})

	t.Run("RNF-02 a write with a stale version is a conflict", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		b := newBudget(t, newServiceOrderID(t), 1)
		insert(t, store, b)
		first, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		second, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		_, err = first.Approve(created.Add(time.Hour))
		require.NoError(t, err)
		_, err = second.Reject(budget.ReasonNotNow, created.Add(time.Hour))
		require.NoError(t, err)
		require.NoError(t, store.Update(t.Context(), first))

		err = store.Update(t.Context(), second)

		require.ErrorIs(t, err, budget.ErrConflict)
		got, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, budget.StatusApproved, got.StoredStatus(), "RNF-02 only the first write counts")
		assert.Empty(t, got.RejectionReason())
	})

	t.Run("RF-05 keeps the reason and the date of the rejection", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		b := newBudget(t, newServiceOrderID(t), 1)
		insert(t, store, b)
		_, err := b.Reject(budget.ReasonElsewhere, created.Add(time.Minute))
		require.NoError(t, err)

		require.NoError(t, store.Update(t.Context(), b))

		got, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, budget.StatusRejected, got.StoredStatus())
		assert.Equal(t, budget.ReasonElsewhere, got.RejectionReason())
		assert.Equal(t, created.Add(time.Minute), got.RejectedAt())
	})

	t.Run("RNF-02 updating a budget that does not exist is a conflict", func(t *testing.T) {
		t.Parallel()

		err := postgres.NewBudgetStore(sharedPool).Update(t.Context(), newBudget(t, newServiceOrderID(t), 1))

		assert.ErrorIs(t, err, budget.ErrConflict)
	})
}

func TestBudgetStoreServiceOrder(t *testing.T) {
	t.Parallel()

	t.Run("RF-02 RN-03 a new revision supersedes the current one", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		serviceOrderID := newServiceOrderID(t)
		first := newBudget(t, serviceOrderID, 1)
		insert(t, store, first)
		second := newBudget(t, serviceOrderID, 2)

		err := store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
			current, err := tx.FindCurrent(t.Context())
			require.NoError(t, err)
			require.NoError(t, current.Supersede(created.Add(time.Hour)))
			require.NoError(t, tx.Update(t.Context(), current))
			return tx.Insert(t.Context(), second)
		})

		require.NoError(t, err)
		current, err := store.FindCurrent(t.Context(), serviceOrderID)
		require.NoError(t, err)
		assert.Equal(t, second.ID(), current.ID())
		old, err := store.FindByID(t.Context(), first.ID())
		require.NoError(t, err)
		assert.Equal(t, created.Add(time.Hour), old.SupersededAt())
	})

	t.Run("RN-03 a second current budget for the same service order is a conflict", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		serviceOrderID := newServiceOrderID(t)
		insert(t, store, newBudget(t, serviceOrderID, 1))

		err := store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
			return tx.Insert(t.Context(), newBudget(t, serviceOrderID, 2))
		})

		require.ErrorIs(t, err, budget.ErrConflict)
		assert.Contains(t, err.Error(), "budgets_one_current_per_service_order")
	})

	t.Run("RF-02 the same revision twice is a conflict", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		serviceOrderID := newServiceOrderID(t)
		first := newBudget(t, serviceOrderID, 1)
		insert(t, store, first)

		err := store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
			require.NoError(t, first.Supersede(created))
			require.NoError(t, tx.Update(t.Context(), first))
			return tx.Insert(t.Context(), newBudget(t, serviceOrderID, 1))
		})

		require.ErrorIs(t, err, budget.ErrConflict)
		assert.Contains(t, err.Error(), "budgets_service_order_revision_key")
		current, err := store.FindCurrent(t.Context(), serviceOrderID)
		require.NoError(t, err, "the rollback keeps the first revision current")
		assert.Equal(t, first.ID(), current.ID())
	})

	t.Run("RF-07 keeps the cancellation once, even repeated", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		serviceOrderID := newServiceOrderID(t)
		cancel := func(at time.Time) {
			err := store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
				return tx.MarkCanceled(t.Context(), at)
			})
			require.NoError(t, err)
		}

		cancel(created)
		cancel(created.Add(time.Hour))

		var canceledAt time.Time
		require.NoError(t, sharedPool.QueryRow(t.Context(),
			"SELECT canceled_at FROM canceled_service_orders WHERE service_order_id = $1", serviceOrderID).Scan(&canceledAt))
		assert.Equal(t, created, canceledAt.UTC(), "RF-07 the first cancellation is kept")
		err := store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
			canceled, err := tx.IsCanceled(t.Context())
			require.NoError(t, err)
			assert.True(t, canceled)
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("RF-07 a service order without cancellation is not canceled", func(t *testing.T) {
		t.Parallel()

		err := postgres.NewBudgetStore(sharedPool).WithServiceOrder(t.Context(), newServiceOrderID(t), func(tx port.ServiceOrderTx) error {
			canceled, err := tx.IsCanceled(t.Context())
			require.NoError(t, err)
			assert.False(t, canceled)
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("RF-07 a failure rolls back everything", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		serviceOrderID := newServiceOrderID(t)
		errStop := fmt.Errorf("stop")

		err := store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
			require.NoError(t, tx.MarkCanceled(t.Context(), created))
			require.NoError(t, tx.Insert(t.Context(), newBudget(t, serviceOrderID, 1)))
			return errStop
		})

		require.ErrorIs(t, err, errStop)
		_, err = store.FindCurrent(t.Context(), serviceOrderID)
		require.ErrorIs(t, err, budget.ErrNotFound)
		err = store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
			canceled, err := tx.IsCanceled(t.Context())
			require.NoError(t, err)
			assert.False(t, canceled, "the cancellation was rolled back")
			return nil
		})
		require.NoError(t, err)
	})

	t.Run("RF-07 a canceled budget keeps the date", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		b := newBudget(t, newServiceOrderID(t), 1)
		insert(t, store, b)
		require.True(t, b.Cancel(created.Add(time.Hour)))

		require.NoError(t, store.Update(t.Context(), b))

		got, err := store.FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, budget.StatusCanceled, got.StoredStatus())
		assert.Equal(t, created.Add(time.Hour), got.CanceledAt())
	})

	t.Run("RF-07 a budget of another service order is not written under this lock", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		other := newBudget(t, newServiceOrderID(t), 1)
		insert(t, store, other)
		locked := newServiceOrderID(t)

		err := store.WithServiceOrder(t.Context(), locked, func(tx port.ServiceOrderTx) error {
			insertErr := tx.Insert(t.Context(), newBudget(t, other.ServiceOrderID(), 2))
			assert.ErrorContains(t, insertErr, "not to the locked")
			assert.True(t, other.Cancel(created))
			updateErr := tx.Update(t.Context(), other)
			assert.ErrorContains(t, updateErr, "not to the locked")
			return nil
		})

		require.NoError(t, err)
		got, err := store.FindByID(t.Context(), other.ID())
		require.NoError(t, err)
		assert.Equal(t, budget.StatusPendingApproval, got.StoredStatus())
		_, err = store.FindCurrent(t.Context(), locked)
		assert.ErrorIs(t, err, budget.ErrNotFound)
	})

	t.Run("RF-02 a revision that does not fit the column is invalid", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		serviceOrderID := newServiceOrderID(t)

		err := store.WithServiceOrder(t.Context(), serviceOrderID, func(tx port.ServiceOrderTx) error {
			return tx.Insert(t.Context(), newBudget(t, serviceOrderID, math.MaxInt32+1))
		})

		require.ErrorIs(t, err, budget.ErrInvalid)
	})
}

// TestBudgetStoreSerializesTheServiceOrder confere que uma segunda transação na mesma OS
// espera a primeira terminar.
func TestBudgetStoreSerializesTheServiceOrder(t *testing.T) {
	t.Parallel()

	store := postgres.NewBudgetStore(sharedPool)
	serviceOrderID := newServiceOrderID(t)
	firstIn, release := make(chan struct{}), make(chan struct{})
	// O lock é do Postgres, e o detector de corrida do Go não o enxerga: daí o mutex.
	var mu sync.Mutex
	var order []string
	record := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, name)
	}
	firstDone := make(chan error, 1)

	go func() {
		firstDone <- store.WithServiceOrder(t.Context(), serviceOrderID, func(port.ServiceOrderTx) error {
			close(firstIn)
			<-release
			record("first")
			return nil
		})
	}()
	<-firstIn

	secondDone := make(chan error, 1)
	go func() {
		secondDone <- store.WithServiceOrder(t.Context(), serviceOrderID, func(port.ServiceOrderTx) error {
			record("second")
			return nil
		})
	}()

	// A segunda transação aparece no Postgres esperando o lock consultivo.
	require.Eventually(t, func() bool {
		var waiting int
		err := sharedPool.QueryRow(t.Context(),
			"SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted").Scan(&waiting)
		return err == nil && waiting > 0
	}, 10*time.Second, 20*time.Millisecond, "RF-07 the second transaction waits for the lock")

	close(release)
	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{"first", "second"}, order)
}

func TestBudgetStoreDatabaseErrors(t *testing.T) {
	t.Parallel()

	pool, err := pgxpool.New(t.Context(), sharedPool.Config().ConnString())
	require.NoError(t, err)
	pool.Close()
	store := postgres.NewBudgetStore(pool)
	b := newBudget(t, newServiceOrderID(t), 1)

	_, err = store.FindByID(t.Context(), b.ID())
	assertDatabaseError(t, err)
	_, err = store.FindCurrent(t.Context(), b.ServiceOrderID())
	assertDatabaseError(t, err)
	assertDatabaseError(t, store.Update(t.Context(), b))
	assertDatabaseError(t, store.WithServiceOrder(t.Context(), b.ServiceOrderID(), func(port.ServiceOrderTx) error { return nil }))
}

func assertDatabaseError(t *testing.T, err error) {
	t.Helper()

	require.Error(t, err)
	assert.NotErrorIs(t, err, budget.ErrNotFound, "a database failure is not a missing budget")
	assert.NotErrorIs(t, err, budget.ErrConflict, "a database failure is not a conflict")
}
