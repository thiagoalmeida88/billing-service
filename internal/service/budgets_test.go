package service_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/port"
	"github.com/thiagoalmeida88/billing-service/internal/service"
)

var (
	start    = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	validity = 48 * time.Hour

	owner     = port.Actor{Subject: "customer-a", Kind: port.ActorCustomer}
	other     = port.Actor{Subject: "customer-b", Kind: port.ActorCustomer}
	attendant = port.Actor{Subject: "user-1", Kind: port.ActorEmployee, Role: port.RoleAttendant}
	admin     = port.Actor{Subject: "user-2", Kind: port.ActorEmployee, Role: port.RoleAdmin}
	mechanic  = port.Actor{Subject: "user-3", Kind: port.ActorEmployee, Role: port.RoleMechanic}
	unknown   = port.Actor{Subject: "user-4", Kind: port.ActorEmployee, Role: "JANITOR"}
	noKind    = port.Actor{Subject: "user-5"}

	errDatabase = errors.New("database is down")
)

// fakeBudgetRepository imita o banco: guarda cópias, confere e avança a versão no Update e
// recusa um segundo orçamento atual na mesma OS. Assim, reusar um agregado já gravado dá
// conflito, como daria no Postgres.
type fakeBudgetRepository struct {
	mu       sync.Mutex
	budgets  map[uuid.UUID]*budget.Budget
	canceled map[string]time.Time

	findErr, updateErr, insertErr, isCanceledErr, markErr error
	// conflicts faz as próximas N chamadas de Update devolverem ErrConflict, como se outra
	// gravação tivesse ganhado a corrida.
	conflicts int
	updates   int

	payments *fakePaymentRepository
}

func newFakeRepository() *fakeBudgetRepository {
	return &fakeBudgetRepository{
		budgets: map[uuid.UUID]*budget.Budget{}, canceled: map[string]time.Time{}, payments: newFakePaymentRepository(),
	}
}

func (r *fakeBudgetRepository) FindByID(_ context.Context, id uuid.UUID) (*budget.Budget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.findErr != nil {
		return nil, r.findErr
	}
	b, ok := r.budgets[id]
	if !ok {
		return nil, budget.ErrNotFound
	}

	return clone(b, b.Version()), nil
}

func (r *fakeBudgetRepository) FindCurrent(_ context.Context, serviceOrderID string) (*budget.Budget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.findCurrent(serviceOrderID)
}

func (r *fakeBudgetRepository) findCurrent(serviceOrderID string) (*budget.Budget, error) {
	if r.findErr != nil {
		return nil, r.findErr
	}
	for _, b := range r.budgets {
		if b.ServiceOrderID() == serviceOrderID && !b.IsSuperseded() {
			return clone(b, b.Version()), nil
		}
	}

	return nil, budget.ErrNotFound
}

func (r *fakeBudgetRepository) Update(_ context.Context, b *budget.Budget) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.update(b)
}

func (r *fakeBudgetRepository) update(b *budget.Budget) error {
	r.updates++
	if r.updateErr != nil {
		return r.updateErr
	}
	stored, ok := r.budgets[b.ID()]
	if !ok {
		return budget.ErrNotFound
	}
	if r.conflicts > 0 {
		r.conflicts--
		return budget.ErrConflict
	}
	if stored.Version() != b.Version() {
		return budget.ErrConflict
	}
	r.budgets[b.ID()] = clone(b, b.Version()+1)

	return nil
}

func (r *fakeBudgetRepository) insert(b *budget.Budget) error {
	if r.insertErr != nil {
		return r.insertErr
	}
	for _, stored := range r.budgets {
		sameOS := stored.ServiceOrderID() == b.ServiceOrderID()
		if sameOS && (stored.Revision() == b.Revision() || !stored.IsSuperseded()) {
			return budget.ErrConflict
		}
	}
	r.budgets[b.ID()] = clone(b, b.Version())

	return nil
}

// put grava um orçamento direto, para montar o cenário do teste.
func (r *fakeBudgetRepository) put(t *testing.T, b *budget.Budget) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.budgets[b.ID()] = clone(b, b.Version())
}

func (r *fakeBudgetRepository) stored(t *testing.T, id uuid.UUID) *budget.Budget {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.budgets[id]
	require.True(t, ok, "budget %s is stored", id)

	return b
}

// fakeUnitOfWork roda a operação sobre a OS e, se ela falhar, devolve o repositório ao
// estado de antes, como o rollback da transação.
type fakeUnitOfWork struct {
	repo  *fakeBudgetRepository
	calls []string
	open  atomic.Int32 // transações abertas agora
}

func (u *fakeUnitOfWork) WithServiceOrder(ctx context.Context, serviceOrderID string, fn func(port.ServiceOrderTx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	u.repo.mu.Lock()
	defer u.repo.mu.Unlock()

	u.open.Add(1)
	defer u.open.Add(-1)
	u.calls = append(u.calls, serviceOrderID)
	budgets, canceled := maps.Clone(u.repo.budgets), maps.Clone(u.repo.canceled)
	restorePayments := u.repo.payments.snapshot()
	if err := fn(&fakeTx{repo: u.repo, serviceOrderID: serviceOrderID}); err != nil {
		u.repo.budgets, u.repo.canceled = budgets, canceled
		restorePayments()
		return err
	}

	return nil
}

// fakeTx roda com o lock do repositório já tomado pelo fakeUnitOfWork.
type fakeTx struct {
	repo           *fakeBudgetRepository
	serviceOrderID string
}

func (tx *fakeTx) IsCanceled(context.Context) (bool, error) {
	if tx.repo.isCanceledErr != nil {
		return false, tx.repo.isCanceledErr
	}
	_, ok := tx.repo.canceled[tx.serviceOrderID]

	return ok, nil
}

func (tx *fakeTx) MarkCanceled(_ context.Context, at time.Time) error {
	if tx.repo.markErr != nil {
		return tx.repo.markErr
	}
	if _, ok := tx.repo.canceled[tx.serviceOrderID]; !ok {
		tx.repo.canceled[tx.serviceOrderID] = at
	}

	return nil
}

func (tx *fakeTx) FindCurrent(context.Context) (*budget.Budget, error) {
	return tx.repo.findCurrent(tx.serviceOrderID)
}

func (tx *fakeTx) Insert(_ context.Context, b *budget.Budget) error { return tx.repo.insert(b) }

func (tx *fakeTx) Update(_ context.Context, b *budget.Budget) error { return tx.repo.update(b) }

func clone(b *budget.Budget, version int) *budget.Budget {
	return budget.Rehydrate(budget.RehydrateParams{
		ID:              b.ID(),
		ServiceOrderID:  b.ServiceOrderID(),
		CustomerID:      b.CustomerID(),
		Revision:        b.Revision(),
		Items:           b.Items(),
		Total:           b.Total(),
		Status:          b.StoredStatus(),
		RejectionReason: b.RejectionReason(),
		CreatedAt:       b.CreatedAt(),
		ValidUntil:      b.ValidUntil(),
		ApprovedAt:      b.ApprovedAt(),
		RejectedAt:      b.RejectedAt(),
		CanceledAt:      b.CanceledAt(),
		SupersededAt:    b.SupersededAt(),
		Version:         version,
	})
}

type fixture struct {
	svc  *service.Budgets
	repo *fakeBudgetRepository
	uow  *fakeUnitOfWork
	log  *bytes.Buffer
	now  time.Time
	ids  int

	wakes int // vezes em que a rotina de conferência foi acordada
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	f := &fixture{repo: newFakeRepository(), log: &bytes.Buffer{}, now: start}
	f.uow = &fakeUnitOfWork{repo: f.repo}
	log := slog.New(slog.NewJSONHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f.svc = service.NewBudgets(f.repo, f.uow, func() time.Time { return f.now }, f.nextID, validity, func() { f.wakes++ }, log)

	return f
}

func (f *fixture) nextID() uuid.UUID {
	f.ids++
	return uuid.MustParse(fmt.Sprintf("019b2f3a-0000-7000-8000-%012d", f.ids))
}

// pending grava um orçamento aguardando aprovação do cliente A, criado em start.
func (f *fixture) pending(t *testing.T, serviceOrderID string, revision int) *budget.Budget {
	t.Helper()

	b, err := budget.New(budget.NewParams{
		ID: f.nextID(), ServiceOrderID: serviceOrderID, CustomerID: owner.Subject, Revision: revision,
		Items: priced(serviceOrderID, revision).Items, Now: start, Validity: validity,
	})
	require.NoError(t, err)
	f.repo.put(t, b)

	return b
}

// priced é o cenário do RF-01: 1 × 15000 e 2 × 5000 centavos.
func priced(serviceOrderID string, revision int) port.PricedServiceOrder {
	return port.PricedServiceOrder{
		ServiceOrderID: serviceOrderID,
		CustomerID:     owner.Subject,
		Revision:       revision,
		Items: []budget.ItemParams{
			{Type: budget.ItemService, ReferenceID: "svc-1", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: 15000},
			{Type: budget.ItemPart, ReferenceID: "part-1", Description: "Filtro de óleo", Quantity: 2, UnitPriceCents: 5000},
		},
	}
}

func TestGet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		actor   port.Actor
		wantErr error
	}{
		{name: "RF-03 the owner customer reads the budget", actor: owner},
		{name: "RF-03 an attendant reads the budget", actor: attendant},
		{name: "RF-03 an admin reads the budget", actor: admin},
		{name: "RF-03 another customer gets not found", actor: other, wantErr: budget.ErrNotFound},
		{name: "RF-03 a mechanic is forbidden", actor: mechanic, wantErr: port.ErrForbidden},
		{name: "RF-03 an unknown role is forbidden", actor: unknown, wantErr: port.ErrForbidden},
		{name: "RF-03 an actor without kind is forbidden", actor: noKind, wantErr: port.ErrForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			b := f.pending(t, "os-1", 1)

			view, err := f.svc.Get(t.Context(), tc.actor, b.ID())

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Zero(t, view)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, b.ID(), view.ID)
		})
	}
}

func TestGetView(t *testing.T) {
	t.Parallel()

	t.Run("RF-03 returns the state, revision, items, total and validity", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)

		view, err := f.svc.Get(t.Context(), owner, b.ID())

		require.NoError(t, err)
		assert.Equal(t, port.BudgetView{
			ID:             b.ID(),
			ServiceOrderID: "os-1",
			Revision:       1,
			Status:         budget.StatusPendingApproval,
			Current:        true,
			Items: []port.BudgetItemView{
				{Type: budget.ItemService, ReferenceID: "svc-1", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: 15000},
				{Type: budget.ItemPart, ReferenceID: "part-1", Description: "Filtro de óleo", Quantity: 2, UnitPriceCents: 5000},
			},
			TotalCents: money.Cents(25000),
			CreatedAt:  start,
			ValidUntil: start.Add(validity),
		}, view)
	})

	t.Run("RF-06 a budget past its validity is read as expired", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.now = start.Add(validity)

		view, err := f.svc.Get(t.Context(), owner, b.ID())

		require.NoError(t, err)
		assert.Equal(t, budget.StatusExpired, view.Status)
		assert.Equal(t, budget.StatusPendingApproval, f.repo.stored(t, b.ID()).Status(start), "RF-06 the read does not write")
	})

	t.Run("RF-05 a rejected budget shows the reason and the date", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.now = start.Add(time.Hour)
		_, err := f.svc.Reject(t.Context(), owner, b.ID(), budget.ReasonNotNow)
		require.NoError(t, err)

		view, err := f.svc.Get(t.Context(), owner, b.ID())

		require.NoError(t, err)
		require.NotNil(t, view.RejectionReason)
		assert.Equal(t, budget.ReasonNotNow, *view.RejectionReason)
		require.NotNil(t, view.RejectedAt)
		assert.Equal(t, start.Add(time.Hour), *view.RejectedAt)
		assert.Nil(t, view.ApprovedAt)
		assert.Nil(t, view.CanceledAt)
	})

	t.Run("RF-03 returns not found when the budget does not exist", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		_, err := f.svc.Get(t.Context(), attendant, f.nextID())

		assert.ErrorIs(t, err, budget.ErrNotFound)
	})

	t.Run("RF-03 passes on the repository error", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		f.repo.findErr = errDatabase

		_, err := f.svc.Get(t.Context(), attendant, f.nextID())

		assert.ErrorIs(t, err, errDatabase)
	})
}

func TestGetCurrent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		actor   port.Actor
		wantErr error
	}{
		{name: "RF-03 the owner reads the current revision", actor: owner},
		{name: "RF-03 an attendant reads the current revision", actor: attendant},
		{name: "RF-03 an admin reads the current revision", actor: admin},
		{name: "RF-03 another customer gets not found", actor: other, wantErr: budget.ErrNotFound},
		{name: "RF-03 a mechanic is forbidden", actor: mechanic, wantErr: port.ErrForbidden},
		{name: "RF-03 an unknown role is forbidden", actor: unknown, wantErr: port.ErrForbidden},
		{name: "RF-03 an actor without kind is forbidden", actor: noKind, wantErr: port.ErrForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			_, _, err := f.svc.Price(t.Context(), priced("os-1", 1))
			require.NoError(t, err)
			second, _, err := f.svc.Price(t.Context(), priced("os-1", 2))
			require.NoError(t, err)

			view, err := f.svc.GetCurrent(t.Context(), tc.actor, "os-1")

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, second.ID, view.ID)
			assert.Equal(t, 2, view.Revision)
			assert.True(t, view.Current)
		})
	}

	t.Run("RF-03 returns not found when the service order has no budget", func(t *testing.T) {
		t.Parallel()

		_, err := newFixture(t).svc.GetCurrent(t.Context(), attendant, "os-9")

		assert.ErrorIs(t, err, budget.ErrNotFound)
	})

	t.Run("RF-03 a malformed service order ID is invalid", func(t *testing.T) {
		t.Parallel()

		_, err := newFixture(t).svc.GetCurrent(t.Context(), attendant, "os/1")

		var verr *budget.ValidationError
		require.ErrorAs(t, err, &verr)
		assert.Equal(t, "serviceOrderId", verr.Field)
	})

	t.Run("RF-03 a mechanic is forbidden even with a malformed ID", func(t *testing.T) {
		t.Parallel()

		_, err := newFixture(t).svc.GetCurrent(t.Context(), mechanic, "os/1")

		assert.ErrorIs(t, err, port.ErrForbidden)
	})
}

func TestApprove(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		actor   port.Actor
		wantErr error
	}{
		{name: "RF-04 the owner approves", actor: owner},
		{name: "RF-04 another customer gets not found", actor: other, wantErr: budget.ErrNotFound},
		{name: "RF-04 an attendant is forbidden", actor: attendant, wantErr: port.ErrForbidden},
		{name: "RF-04 an admin is forbidden", actor: admin, wantErr: port.ErrForbidden},
		{name: "RF-04 a mechanic is forbidden", actor: mechanic, wantErr: port.ErrForbidden},
		{name: "RF-04 an unknown role is forbidden", actor: unknown, wantErr: port.ErrForbidden},
		{name: "RF-04 an actor without kind is forbidden", actor: noKind, wantErr: port.ErrForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			b := f.pending(t, "os-1", 1)
			f.now = start.Add(time.Hour)

			view, err := f.svc.Approve(t.Context(), tc.actor, b.ID())

			stored := f.repo.stored(t, b.ID())
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Equal(t, budget.StatusPendingApproval, stored.Status(f.now), "the state does not change")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, budget.StatusApproved, view.Status)
			require.NotNil(t, view.ApprovedAt)
			assert.Equal(t, f.now, *view.ApprovedAt)
			assert.Equal(t, budget.StatusApproved, stored.Status(f.now))
			assert.Equal(t, 2, stored.Version(), "the update advanced the version")
		})
	}
}

func TestApproveOutcomes(t *testing.T) {
	t.Parallel()

	t.Run("RF-04 approving again changes nothing and does not write", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		_, err := f.svc.Approve(t.Context(), owner, b.ID())
		require.NoError(t, err)
		updates := f.repo.updates

		view, err := f.svc.Approve(t.Context(), owner, b.ID())

		require.NoError(t, err)
		assert.Equal(t, budget.StatusApproved, view.Status)
		assert.Equal(t, updates, f.repo.updates)
	})

	t.Run("RF-06 approving after the validity is refused as expired", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.now = start.Add(validity)

		_, err := f.svc.Approve(t.Context(), owner, b.ID())

		require.ErrorIs(t, err, budget.ErrExpired)
		assert.Zero(t, f.repo.updates)
	})

	t.Run("RF-02 approving a superseded revision is refused", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		first, _, err := f.svc.Price(t.Context(), priced("os-1", 1))
		require.NoError(t, err)
		_, _, err = f.svc.Price(t.Context(), priced("os-1", 2))
		require.NoError(t, err)

		_, err = f.svc.Approve(t.Context(), owner, first.ID)

		assert.ErrorIs(t, err, budget.ErrSuperseded)
	})

	t.Run("RNF-02 a concurrent write turns into a conflict", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.repo.conflicts = 1

		_, err := f.svc.Approve(t.Context(), owner, b.ID())

		require.ErrorIs(t, err, budget.ErrConflict)
		assert.Contains(t, f.log.String(), `"msg":"budget_conflict"`)
	})

	t.Run("RF-04 returns not found when the budget does not exist", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		_, err := f.svc.Approve(t.Context(), owner, f.nextID())

		assert.ErrorIs(t, err, budget.ErrNotFound)
	})

	t.Run("RF-04 passes on the update error", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.repo.updateErr = errDatabase

		_, err := f.svc.Approve(t.Context(), owner, b.ID())

		require.ErrorIs(t, err, errDatabase)
		assert.NotContains(t, f.log.String(), "budget_conflict")
	})
}

func TestReject(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		actor   port.Actor
		reason  budget.RejectionReason
		wantErr error
	}{
		{name: "RF-05 the owner rejects with a reason from the list", actor: owner, reason: budget.ReasonPriceTooHigh},
		{name: "RF-05 a reason outside the list is invalid", actor: owner, reason: "TOO_EXPENSIVE", wantErr: budget.ErrInvalid},
		{name: "RF-05 another customer gets not found", actor: other, reason: budget.ReasonOther, wantErr: budget.ErrNotFound},
		{name: "RF-05 an attendant is forbidden", actor: attendant, reason: budget.ReasonOther, wantErr: port.ErrForbidden},
		{name: "RF-05 an admin is forbidden", actor: admin, reason: budget.ReasonOther, wantErr: port.ErrForbidden},
		{name: "RF-05 a mechanic is forbidden", actor: mechanic, reason: budget.ReasonOther, wantErr: port.ErrForbidden},
		{name: "RF-05 an unknown role is forbidden", actor: unknown, reason: budget.ReasonOther, wantErr: port.ErrForbidden},
		{name: "RF-05 an actor without kind is forbidden", actor: noKind, reason: budget.ReasonOther, wantErr: port.ErrForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			b := f.pending(t, "os-1", 1)

			view, err := f.svc.Reject(t.Context(), tc.actor, b.ID(), tc.reason)

			stored := f.repo.stored(t, b.ID())
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Equal(t, budget.StatusPendingApproval, stored.Status(f.now))
				return
			}
			require.NoError(t, err)
			assert.Equal(t, budget.StatusRejected, view.Status)
			assert.Equal(t, tc.reason, stored.RejectionReason())
		})
	}

	t.Run("RF-05 rejecting an approved budget is an invalid transition", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		_, err := f.svc.Approve(t.Context(), owner, b.ID())
		require.NoError(t, err)

		_, err = f.svc.Reject(t.Context(), owner, b.ID(), budget.ReasonOther)

		assert.ErrorIs(t, err, budget.ErrInvalidTransition)
	})
}

func TestPrice(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 creates a pending budget with the total and validity", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		view, created, err := f.svc.Price(t.Context(), priced("os-1", 1))

		require.NoError(t, err)
		assert.True(t, created)
		assert.Equal(t, budget.StatusPendingApproval, view.Status)
		assert.Equal(t, money.Cents(25000), view.TotalCents)
		assert.Equal(t, start.Add(48*time.Hour), view.ValidUntil)
		assert.True(t, view.Current)
		assert.Equal(t, []string{"os-1"}, f.uow.calls, "RF-01 runs in the unit of work of the service order")
		assert.Equal(t, owner.Subject, f.repo.stored(t, view.ID).CustomerID())
	})

	t.Run("RF-01 invalid data is refused without opening the unit of work", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		in := priced("os-1", 1)
		in.Items[0].Quantity = 0

		_, created, err := f.svc.Price(t.Context(), in)

		require.ErrorIs(t, err, budget.ErrInvalid)
		var verr *budget.ValidationError
		require.ErrorAs(t, err, &verr)
		assert.Equal(t, "items[0].quantity", verr.Field)
		assert.False(t, created)
		assert.Empty(t, f.uow.calls)
	})

	t.Run("RF-02 a new revision supersedes the rejected one", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		first, _, err := f.svc.Price(t.Context(), priced("os-1", 1))
		require.NoError(t, err)
		_, err = f.svc.Reject(t.Context(), owner, first.ID, budget.ReasonPriceTooHigh)
		require.NoError(t, err)
		f.now = start.Add(time.Hour)

		second, created, err := f.svc.Price(t.Context(), priced("os-1", 2))

		require.NoError(t, err)
		assert.True(t, created)
		assert.NotEqual(t, first.ID, second.ID, "RF-02 each revision has its own ID")
		assert.Equal(t, budget.StatusPendingApproval, second.Status)
		assert.Equal(t, f.now.Add(validity), second.ValidUntil, "RF-02 the new revision has a new validity")
		old := f.repo.stored(t, first.ID)
		assert.True(t, old.IsSuperseded(), "RF-02 revision 1 is no longer valid")
		assert.Equal(t, budget.StatusRejected, old.Status(f.now), "the old revision keeps its state in the history")
	})

	t.Run("RF-02 a new revision supersedes a pending one", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		first, _, err := f.svc.Price(t.Context(), priced("os-1", 1))
		require.NoError(t, err)

		_, created, err := f.svc.Price(t.Context(), priced("os-1", 3))

		require.NoError(t, err)
		assert.True(t, created)
		assert.True(t, f.repo.stored(t, first.ID).IsSuperseded())
	})

	for _, revision := range []int{1, 2} {
		t.Run(fmt.Sprintf("RF-02 revision %d after revision 2 changes nothing", revision), func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			current, _, err := f.svc.Price(t.Context(), priced("os-1", 2))
			require.NoError(t, err)
			stored := len(f.repo.budgets)

			view, created, err := f.svc.Price(t.Context(), priced("os-1", revision))

			require.NoError(t, err)
			assert.False(t, created)
			assert.Equal(t, current.ID, view.ID)
			assert.Equal(t, 2, view.Revision)
			assert.Len(t, f.repo.budgets, stored)
			assert.Contains(t, f.log.String(), `"msg":"budget_revision_ignored"`)
		})
	}

	t.Run("RN-02 a greater revision over an approved budget is a conflict", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		first, _, err := f.svc.Price(t.Context(), priced("os-1", 1))
		require.NoError(t, err)
		_, err = f.svc.Approve(t.Context(), owner, first.ID)
		require.NoError(t, err)

		_, created, err := f.svc.Price(t.Context(), priced("os-1", 2))

		require.ErrorIs(t, err, budget.ErrAlreadyApproved)
		assert.False(t, created)
		approved := f.repo.stored(t, first.ID)
		assert.False(t, approved.IsSuperseded(), "RN-02 the approved budget stays valid")
		assert.Equal(t, budget.StatusApproved, approved.Status(f.now))
		assert.Len(t, f.repo.budgets, 1)
	})

	t.Run("RF-07 a canceled service order gets no budget", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		_, created, err := f.svc.Price(t.Context(), priced("os-1", 1))

		require.ErrorIs(t, err, budget.ErrServiceOrderCanceled)
		assert.False(t, created)
		assert.Empty(t, f.repo.budgets)
	})
}

func TestPriceFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		setup   func(*fixture)
		wantErr error
	}{
		{name: "RF-07 passes on the cancellation check error", setup: func(f *fixture) { f.repo.isCanceledErr = errDatabase }, wantErr: errDatabase},
		{name: "RF-02 passes on the find error", setup: func(f *fixture) { f.repo.findErr = errDatabase }, wantErr: errDatabase},
		{name: "RF-01 passes on the insert error", setup: func(f *fixture) { f.repo.insertErr = errDatabase }, wantErr: errDatabase},
		{name: "RF-02 a conflict on the superseded revision rolls back", setup: func(f *fixture) { f.repo.conflicts = 1 }, wantErr: budget.ErrConflict},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			first := f.pending(t, "os-1", 1)
			tc.setup(f)

			_, created, err := f.svc.Price(t.Context(), priced("os-1", 2))

			require.ErrorIs(t, err, tc.wantErr)
			assert.False(t, created)
			if errors.Is(tc.wantErr, budget.ErrConflict) {
				assert.Contains(t, f.log.String(), `"msg":"budget_conflict"`)
				assert.Contains(t, f.log.String(), `"operation":"price"`)
			}
			f.repo.findErr = nil
			assert.Len(t, f.repo.budgets, 1, "nothing is left from the failed unit of work")
			assert.False(t, f.repo.stored(t, first.ID()).IsSuperseded())
		})
	}
}

func TestCancel(t *testing.T) {
	t.Parallel()

	t.Run("RF-07 cancels the current budget and keeps the cancellation", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.now = start.Add(time.Hour)

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		stored := f.repo.stored(t, b.ID())
		assert.Equal(t, budget.StatusCanceled, stored.Status(f.now))
		assert.Equal(t, f.now, stored.CanceledAt())
		assert.Contains(t, f.repo.canceled, "os-1")
		_, err := f.svc.Approve(t.Context(), owner, b.ID())
		assert.ErrorIs(t, err, budget.ErrInvalidTransition, "RF-07 a canceled budget cannot be approved")
		assert.Contains(t, f.log.String(), `"msg":"budget_canceled"`)
	})

	t.Run("RF-07 cancels an approved budget", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		_, err := f.svc.Approve(t.Context(), owner, b.ID())
		require.NoError(t, err)

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		assert.Equal(t, budget.StatusCanceled, f.repo.stored(t, b.ID()).Status(f.now))
	})

	t.Run("RF-07 a rejected budget stays rejected, and the cancellation is kept", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		_, err := f.svc.Reject(t.Context(), owner, b.ID(), budget.ReasonNotNow)
		require.NoError(t, err)
		updates := f.repo.updates

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		stored := f.repo.stored(t, b.ID())
		assert.Equal(t, budget.StatusRejected, stored.Status(f.now))
		assert.Equal(t, updates, f.repo.updates, "RF-07 the rejected budget is not written")
		assert.Contains(t, f.repo.canceled, "os-1")
		assert.NotContains(t, f.log.String(), "budget_canceled")
		_, _, err = f.svc.Price(t.Context(), priced("os-1", 2))
		assert.ErrorIs(t, err, budget.ErrServiceOrderCanceled, "RF-07 no new revision after the cancellation")
	})

	t.Run("RF-07 keeps the cancellation of a service order without budget", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		assert.Equal(t, start, f.repo.canceled["os-1"])
		assert.NotContains(t, f.log.String(), "budget_canceled")
	})

	t.Run("RF-07 canceling again changes nothing", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		version := f.repo.stored(t, b.ID()).Version()
		f.now = start.Add(time.Hour)

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		stored := f.repo.stored(t, b.ID())
		assert.Equal(t, version, stored.Version(), "RF-07 no new write")
		assert.Equal(t, start, stored.CanceledAt())
		assert.Equal(t, start, f.repo.canceled["os-1"])
	})

	t.Run("RF-07 retries after a concurrent write", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.repo.conflicts = maxCancelAttempts - 1

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		assert.Len(t, f.uow.calls, maxCancelAttempts)
		assert.Equal(t, budget.StatusCanceled, f.repo.stored(t, b.ID()).Status(f.now))
		assert.Contains(t, f.log.String(), `"msg":"budget_conflict"`)
	})

	t.Run("RF-07 gives up after the last attempt", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		b := f.pending(t, "os-1", 1)
		f.repo.conflicts = maxCancelAttempts

		err := f.svc.Cancel(t.Context(), "os-1")

		require.ErrorIs(t, err, budget.ErrConflict)
		assert.Len(t, f.uow.calls, maxCancelAttempts)
		assert.Equal(t, budget.StatusPendingApproval, f.repo.stored(t, b.ID()).Status(f.now))
		assert.NotContains(t, f.repo.canceled, "os-1", "the failed unit of work is rolled back")
	})

	t.Run("RF-07 rejects an invalid service order ID", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		err := f.svc.Cancel(t.Context(), "os/1")

		require.ErrorIs(t, err, budget.ErrInvalid)
		assert.Empty(t, f.uow.calls)
	})
}

func TestCancelFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(*fixture)
	}{
		{name: "RF-07 passes on the mark error", setup: func(f *fixture) { f.repo.markErr = errDatabase }},
		{name: "RF-07 passes on the find error", setup: func(f *fixture) { f.repo.findErr = errDatabase }},
		{name: "RF-07 passes on the update error", setup: func(f *fixture) { f.repo.updateErr = errDatabase }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			f.pending(t, "os-1", 1)
			tc.setup(f)

			err := f.svc.Cancel(t.Context(), "os-1")

			require.ErrorIs(t, err, errDatabase)
			assert.Len(t, f.uow.calls, 1, "only conflicts are retried")
			assert.NotContains(t, f.repo.canceled, "os-1")
		})
	}
}

func TestBudgetLogPrivacy(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	first, _, err := f.svc.Price(t.Context(), priced("os-1", 1))
	require.NoError(t, err)
	_, err = f.svc.Reject(t.Context(), owner, first.ID, budget.ReasonOther)
	require.NoError(t, err)
	second, _, err := f.svc.Price(t.Context(), priced("os-1", 2))
	require.NoError(t, err)
	_, err = f.svc.Approve(t.Context(), owner, second.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

	logged := f.log.String()

	for _, msg := range []string{"budget_created", "budget_rejected", "budget_approved", "budget_canceled"} {
		assert.Contains(t, logged, `"msg":"`+msg+`"`)
	}
	assert.Contains(t, logged, `"budget_id":"`+second.ID.String()+`"`)
	assert.Contains(t, logged, `"service_order_id":"os-1"`)
	for _, secret := range []string{owner.Subject, "customer_id", "Troca de óleo", "Filtro de óleo"} {
		assert.NotContains(t, logged, secret, "RNF-05 the log has only IDs")
	}
}

// maxCancelAttempts repete a constante do serviço: o teste confere o comportamento
// combinado na TechSpec (§3.2), e não lê o valor do código.
const maxCancelAttempts = 3
