package service_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
	"github.com/thiagoalmeida88/billing-service/internal/service"
)

const (
	payerEmail = "pagador@example.com"
	pixTTL     = 30 * time.Minute

	maxRefundAttempts = 3
)

// fakePaymentRepository imita a tabela de pagamentos: guarda cópias, confere e avança a versão
// e aceita um pagamento por orçamento.
type fakePaymentRepository struct {
	mu       sync.Mutex
	payments map[uuid.UUID]*payment.Payment

	findErr, insertErr, updateErr, listErr, claimErr, scheduleErr error
	// beforeUpdate roda antes de cada UpdatePayment, para simular uma gravação concorrente.
	beforeUpdate func()
}

func newFakePaymentRepository() *fakePaymentRepository {
	return &fakePaymentRepository{payments: map[uuid.UUID]*payment.Payment{}}
}

func (r *fakePaymentRepository) snapshot() (restore func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	saved := maps.Clone(r.payments)

	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.payments = saved
	}
}

func (r *fakePaymentRepository) FindByID(_ context.Context, id uuid.UUID) (*payment.Payment, error) {
	return r.find(func(p *payment.Payment) bool { return p.ID() == id })
}

func (r *fakePaymentRepository) FindByBudget(_ context.Context, budgetID uuid.UUID) (*payment.Payment, error) {
	return r.find(func(p *payment.Payment) bool { return p.BudgetID() == budgetID })
}

func (r *fakePaymentRepository) find(match func(*payment.Payment) bool) (*payment.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.findErr != nil {
		return nil, r.findErr
	}
	for _, p := range r.payments {
		if match(p) {
			return clonePayment(p, nil), nil
		}
	}

	return nil, payment.ErrNotFound
}

func (r *fakePaymentRepository) Schedule(_ context.Context, chargeID string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.scheduleErr != nil {
		return r.scheduleErr
	}
	for id, p := range r.payments {
		if p.ChargeID() == chargeID {
			if p.Status() == payment.StatusRefundPending {
				return nil
			}
			r.payments[id] = clonePayment(p, func(c *payment.RehydrateParams) { c.NextCheckAt, c.Version = at, c.Version+1 })
			return nil
		}
	}

	return payment.ErrNotFound
}

func (r *fakePaymentRepository) ClaimDue(_ context.Context, now, leaseUntil time.Time) (uuid.UUID, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.claimErr != nil {
		return uuid.Nil(), false, r.claimErr
	}
	due := slices.DeleteFunc(slices.Collect(maps.Values(r.payments)), func(p *payment.Payment) bool {
		return p.NextCheckAt().IsZero() || p.NextCheckAt().After(now)
	})
	if len(due) == 0 {
		return uuid.Nil(), false, nil
	}
	first := slices.MinFunc(due, func(a, b *payment.Payment) int { return a.NextCheckAt().Compare(b.NextCheckAt()) })
	r.payments[first.ID()] = clonePayment(first, func(c *payment.RehydrateParams) { c.NextCheckAt = leaseUntil })

	return first.ID(), true, nil
}

func (r *fakePaymentRepository) insert(p *payment.Payment) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.insertErr != nil {
		return r.insertErr
	}
	for _, stored := range r.payments {
		if stored.BudgetID() == p.BudgetID() {
			return payment.ErrConflict
		}
	}
	r.payments[p.ID()] = clonePayment(p, nil)

	return nil
}

func (r *fakePaymentRepository) update(p *payment.Payment) error {
	if r.beforeUpdate != nil {
		r.beforeUpdate()
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.updateErr != nil {
		return r.updateErr
	}
	if stored, ok := r.payments[p.ID()]; !ok || stored.Version() != p.Version() {
		return payment.ErrConflict
	}
	r.payments[p.ID()] = clonePayment(p, func(c *payment.RehydrateParams) { c.Version++ })

	return nil
}

func (r *fakePaymentRepository) list(serviceOrderID string) ([]*payment.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.listErr != nil {
		return nil, r.listErr
	}
	var found []*payment.Payment
	for _, p := range r.payments {
		if p.ServiceOrderID() == serviceOrderID {
			found = append(found, clonePayment(p, nil))
		}
	}

	return found, nil
}

func (tx *fakeTx) FindBudget(_ context.Context, id uuid.UUID) (*budget.Budget, error) {
	b, ok := tx.repo.budgets[id]
	if !ok || b.ServiceOrderID() != tx.serviceOrderID {
		return nil, budget.ErrNotFound
	}

	return clone(b, b.Version()), nil
}

func (tx *fakeTx) FindPayment(ctx context.Context, budgetID uuid.UUID) (*payment.Payment, error) {
	return tx.repo.payments.FindByBudget(ctx, budgetID)
}

func (tx *fakeTx) ListPayments(context.Context) ([]*payment.Payment, error) {
	return tx.repo.payments.list(tx.serviceOrderID)
}

func (tx *fakeTx) InsertPayment(_ context.Context, p *payment.Payment) error {
	return tx.repo.payments.insert(p)
}

func (tx *fakeTx) UpdatePayment(_ context.Context, p *payment.Payment) error {
	return tx.repo.payments.update(p)
}

func clonePayment(p *payment.Payment, change func(*payment.RehydrateParams)) *payment.Payment {
	params := payment.RehydrateParams{
		ID: p.ID(), BudgetID: p.BudgetID(), ServiceOrderID: p.ServiceOrderID(), CustomerID: p.CustomerID(), Amount: p.Amount(),
		Status: p.Status(), FailureReason: p.FailureReason(), ChargeID: p.ChargeID(), ChargeAttempt: p.ChargeAttempt(),
		QRCode: p.QRCode(), QRCodeBase64: p.QRCodeBase64(), TicketURL: p.TicketURL(), ExpiresAt: p.ExpiresAt(),
		RefundAttempts: p.RefundAttempts(), NextCheckAt: p.NextCheckAt(), UndoRequestedAt: p.UndoRequestedAt(),
		CreatedAt: p.CreatedAt(), ApprovedAt: p.ApprovedAt(), FailedAt: p.FailedAt(), RefundedAt: p.RefundedAt(), Version: p.Version(),
	}
	if change != nil {
		change(&params)
	}

	return payment.Rehydrate(params)
}

// fakePaymentGateway imita o que o sandbox do Mercado Pago mostrou: a mesma chave devolve a
// mesma cobrança, a mesma chave com outro e-mail dá conflito, e a busca pode demorar.
type fakePaymentGateway struct {
	mu      sync.Mutex
	now     func() time.Time
	charges []*fakeCharge
	calls   []string // operação e chave, na ordem

	createErr, findErr, getErr, cancelErr, refundErr error
	loseResponse                                     bool   // cria, mas a resposta se perde
	failGetOf                                        string // cobrança cuja consulta falha
	hideFromSearch                                   bool   // a busca ainda não mostra a mais nova
	timeLeft                                         time.Duration
	since                                            time.Time
	beforeCreate, beforeGet                          func()
	afterFind                                        func()

	inTransaction func() bool
	misused       bool // foi chamado com uma transação aberta
}

type fakeCharge struct {
	payment.Charge
	reference string
	key       string
	email     string
	amount    money.Cents
	refunds   int
	refundKey string
}

func (g *fakePaymentGateway) record(call string) {
	g.calls = append(g.calls, call)
	if g.inTransaction() {
		g.misused = true
	}
}

func (g *fakePaymentGateway) CreateCharge(ctx context.Context, in port.NewCharge) (payment.Charge, error) {
	if g.beforeCreate != nil {
		g.beforeCreate()
	}
	if err := ctx.Err(); err != nil {
		return payment.Charge{}, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	g.record("create " + in.Key)
	if deadline, ok := ctx.Deadline(); ok {
		g.timeLeft = time.Until(deadline)
	}
	if g.createErr != nil {
		return payment.Charge{}, g.createErr
	}
	for _, c := range g.charges {
		if c.key == in.Key {
			if c.email != in.Email.Reveal() || c.amount != in.Amount {
				return payment.Charge{}, port.ErrChargeConflict
			}
			return c.Charge, nil
		}
	}
	c := &fakeCharge{
		Charge: payment.Charge{
			ID: fmt.Sprintf("ORD-%d", len(g.charges)+1), Status: payment.ChargeWaiting, ExpiresAt: g.now().Add(pixTTL),
			QRCode: "copia-e-cola", QRCodeBase64: "aW1hZ2Vt", TicketURL: "https://mp.example/t",
		},
		reference: in.Reference, key: in.Key, email: in.Email.Reveal(), amount: in.Amount,
	}
	g.charges = append(g.charges, c)
	if g.loseResponse {
		return payment.Charge{}, port.ErrGatewayUnavailable
	}

	return c.Charge, nil
}

func (g *fakePaymentGateway) FindCharge(_ context.Context, reference string, since time.Time) (payment.Charge, error) {
	if g.afterFind != nil {
		defer g.afterFind()
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	g.record("find")
	g.since = since
	if g.findErr != nil {
		return payment.Charge{}, g.findErr
	}
	for i, c := range slices.Backward(g.charges) {
		if c.reference == reference && (!g.hideFromSearch || i < len(g.charges)-1) {
			return c.Charge, nil
		}
	}

	return payment.Charge{}, port.ErrChargeNotFound
}

func (g *fakePaymentGateway) GetCharge(_ context.Context, chargeID string) (payment.Charge, error) {
	if g.beforeGet != nil {
		g.beforeGet()
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	g.record("get")
	if g.getErr != nil {
		return payment.Charge{}, g.getErr
	}
	if g.failGetOf == chargeID {
		return payment.Charge{}, port.ErrGatewayUnavailable
	}
	if c := g.byID(chargeID); c != nil {
		return c.Charge, nil
	}

	return payment.Charge{}, port.ErrChargeNotFound
}

func (g *fakePaymentGateway) CancelCharge(_ context.Context, chargeID, _ string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.record("cancel")
	if g.cancelErr != nil {
		return g.cancelErr
	}
	c := g.byID(chargeID)
	if c == nil {
		return port.ErrChargeNotFound
	}
	if c.Status != payment.ChargeWaiting {
		return port.ErrChargeConflict
	}
	c.Status = payment.ChargeCanceled

	return nil
}

func (g *fakePaymentGateway) RefundCharge(_ context.Context, chargeID, key string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.record("refund " + key)
	if g.refundErr != nil {
		return g.refundErr
	}
	c := g.byID(chargeID)
	if c == nil {
		return port.ErrChargeNotFound
	}
	if c.refundKey == key {
		return nil
	}
	if c.Status != payment.ChargePaid {
		return port.ErrChargeConflict
	}
	c.Status, c.refundKey = payment.ChargeRefunded, key
	c.refunds++

	return nil
}

func (g *fakePaymentGateway) byID(id string) *fakeCharge {
	for _, c := range g.charges {
		if c.ID == id {
			return c
		}
	}

	return nil
}

// becomes muda o estado da última cobrança; paga, com o valor inteiro.
func (g *fakePaymentGateway) becomes(status payment.ChargeStatus) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.charges[len(g.charges)-1]
	c.Status = status
	if status == payment.ChargePaid {
		c.PaidCents = c.amount
	}
}

type paymentFixture struct {
	*fixture
	payments *service.Payments
	store    *fakePaymentRepository
	gateway  *fakePaymentGateway
	email    payment.Email
}

func newPaymentFixture(t *testing.T) *paymentFixture {
	t.Helper()

	f := &paymentFixture{fixture: newFixture(t)}
	f.store = f.repo.payments
	f.gateway = &fakePaymentGateway{
		now: func() time.Time { return f.now }, inTransaction: func() bool { return f.uow.open.Load() > 0 },
	}
	f.payments = service.NewPayments(service.PaymentsDeps{
		Budgets: f.repo, Payments: f.store, UoW: f.uow, Gateway: f.gateway,
		Now: func() time.Time { return f.now }, NewID: f.nextID,
		Log:  slog.New(slog.NewJSONHandler(f.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Wake: func() { f.wakes++ }, MaxRefundAttempts: maxRefundAttempts,
	})
	f.email = mustEmail(t, payerEmail)
	t.Cleanup(func() {
		assert.False(t, f.gateway.misused, "RNF-04 the gateway is never called inside a transaction")
		assert.NotContains(t, f.log.String(), "pagador", "RNF-02 the log never has the email")
		assert.NotContains(t, f.log.String(), "copia-e-cola", "the log never has the QR")
	})

	return f
}

func mustEmail(t *testing.T, value string) payment.Email {
	t.Helper()

	email, err := payment.NewEmail(value)
	require.NoError(t, err)

	return email
}

func (f *paymentFixture) approved(t *testing.T, serviceOrderID string) *budget.Budget {
	t.Helper()

	b := f.pending(t, serviceOrderID, 1)
	_, err := b.Approve(f.now)
	require.NoError(t, err)
	f.repo.put(t, b)

	return b
}

// charged devolve a cobrança criada de um orçamento aprovado.
func (f *paymentFixture) charged(t *testing.T, serviceOrderID string) port.PaymentView {
	t.Helper()

	view, created, err := f.payments.Create(t.Context(), owner, f.approved(t, serviceOrderID).ID(), f.email)
	require.NoError(t, err)
	require.True(t, created)

	return view
}

// saveCharge grava uma cobrança em todo pagamento, como se outro pedido tivesse terminado antes.
func (f *paymentFixture) saveCharge(chargeID string) {
	f.changePayments(func(c *payment.RehydrateParams) {
		c.ChargeID, c.ExpiresAt, c.NextCheckAt = chargeID, start.Add(pixTTL), start.Add(time.Minute)
	})
}

// changePayments muda todo pagamento, como se outro pedido o tivesse gravado.
func (f *paymentFixture) changePayments(change func(*payment.RehydrateParams)) {
	f.store.mu.Lock()
	defer f.store.mu.Unlock()

	for id, p := range f.store.payments {
		f.store.payments[id] = clonePayment(p, change)
	}
}

func (f *paymentFixture) storedPayment(t *testing.T, id uuid.UUID) *payment.Payment {
	t.Helper()

	p, err := f.store.FindByID(t.Context(), id)
	require.NoError(t, err)

	return p
}

func TestCreatePayment(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 the owner gets the QR of the budget total, due in 30 minutes", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")

		view, created, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.True(t, created)
		assert.Equal(t, port.PaymentView{
			ID: view.ID, BudgetID: b.ID(), Status: payment.StatusPending, AmountCents: 25000, CreatedAt: start,
			ExpiresAt: start.Add(pixTTL), QRCode: "copia-e-cola", QRCodeBase64: "aW1hZ2Vt", TicketURL: "https://mp.example/t",
		}, view)
		require.Len(t, f.gateway.charges, 1)
		assert.Equal(t, payerEmail, f.gateway.charges[0].email)
		assert.Equal(t, []string{"create pay-" + view.ID.String() + "-1"}, f.gateway.calls)
		assert.Contains(t, f.log.String(), `"msg":"payment_created"`)
	})

	t.Run("RF-01 RN-02 asking again returns the same charge without calling the gateway", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		first := f.charged(t, "os-1")

		again, created, err := f.payments.Create(t.Context(), owner, first.BudgetID, mustEmail(t, "outro@example.com"))

		require.NoError(t, err)
		assert.False(t, created)
		assert.Equal(t, first, again)
		assert.Len(t, f.gateway.calls, 1)
	})

	t.Run("RF-01 RN-02 RNF-04 concurrent requests end with one charge", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		ids := map[uuid.UUID]bool{}
		var (
			mu    sync.Mutex
			group sync.WaitGroup
			newID int
		)
		// O contador da fixture não aceita chamadas simultâneas.
		f.payments = service.NewPayments(service.PaymentsDeps{
			Budgets: f.repo, Payments: f.store, UoW: f.uow, Gateway: f.gateway, Now: func() time.Time { return start },
			NewID: func() uuid.UUID {
				mu.Lock()
				defer mu.Unlock()
				newID++
				return uuid.MustParse(fmt.Sprintf("019b2f3a-0000-7000-9000-%012d", newID))
			},
			Log: slog.New(slog.DiscardHandler),
		})
		f.gateway.inTransaction = func() bool { return false } // outra requisição pode ter a dela aberta

		for range 8 {
			group.Go(func() {
				view, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
				mu.Lock()
				defer mu.Unlock()
				assert.NoError(t, err)
				ids[view.ID] = true
			})
		}
		group.Wait()

		assert.Len(t, ids, 1)
		assert.Len(t, f.gateway.charges, 1)
	})

	t.Run("RF-01 the client giving up does not lose the charge", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		ctx, cancel := context.WithCancel(t.Context())
		f.gateway.beforeCreate = cancel

		view, _, err := f.payments.Create(ctx, owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.True(t, f.storedPayment(t, view.ID).HasCharge())
		assert.InDelta(t, 10, f.gateway.timeLeft.Seconds(), 1, "RNF-05 the call still has a deadline")
	})
}

func TestCreatePaymentRefusals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		actor   port.Actor
		arrange func(*testing.T, *paymentFixture) uuid.UUID
		wantErr error
	}{
		{name: "RF-01 another customer gets not found", actor: other, wantErr: budget.ErrNotFound},
		{name: "RF-01 an attendant is forbidden", actor: attendant, wantErr: port.ErrForbidden},
		{name: "RF-01 an admin is forbidden", actor: admin, wantErr: port.ErrForbidden},
		{name: "RF-01 a mechanic is forbidden", actor: mechanic, wantErr: port.ErrForbidden},
		{name: "RF-01 an actor without kind is forbidden", actor: noKind, wantErr: port.ErrForbidden},
		{name: "RF-01 an unknown budget is not found", actor: owner, wantErr: budget.ErrNotFound,
			arrange: func(_ *testing.T, f *paymentFixture) uuid.UUID { return f.nextID() }},
		{name: "RF-01 a budget waiting for approval is a conflict", actor: owner, wantErr: payment.ErrBudgetNotApproved,
			arrange: func(t *testing.T, f *paymentFixture) uuid.UUID { return f.pending(t, "os-2", 1).ID() }},
		{name: "RF-01 a canceled service order is a conflict", actor: owner, wantErr: budget.ErrServiceOrderCanceled,
			arrange: func(t *testing.T, f *paymentFixture) uuid.UUID {
				b := f.approved(t, "os-3")
				f.repo.canceled["os-3"] = start
				return b.ID()
			}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newPaymentFixture(t)
			id := f.approved(t, "os-1").ID()
			if tc.arrange != nil {
				id = tc.arrange(t, f)
			}

			view, created, err := f.payments.Create(t.Context(), tc.actor, id, f.email)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Zero(t, view)
			assert.False(t, created)
			assert.Empty(t, f.gateway.calls)
			assert.Empty(t, f.store.payments)
		})
	}

	t.Run("RF-01 the email is required", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)

		_, _, err := f.payments.Create(t.Context(), owner, f.approved(t, "os-1").ID(), payment.Email{})

		require.ErrorIs(t, err, payment.ErrInvalid)
	})
}

func TestCreatePaymentRecovery(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 with the gateway down nothing is charged, and trying again works", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.createErr = port.ErrGatewayUnavailable

		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		_, err = f.payments.GetByBudget(t.Context(), owner, b.ID())
		require.ErrorIs(t, err, payment.ErrNotFound, "RF-02 there is no charge to show yet")
		assert.Contains(t, f.log.String(), `"msg":"payment_gateway_unavailable"`)

		f.gateway.createErr = nil
		view, created, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.True(t, created)
		assert.Equal(t, "create pay-"+view.ID.String()+"-1", f.gateway.calls[len(f.gateway.calls)-1], "the same key")
	})

	t.Run("RF-01 RN-02 a lost response is recovered by the search", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.loseResponse = true
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)

		view, _, err := f.payments.Create(t.Context(), owner, b.ID(), mustEmail(t, "outro@example.com"))

		require.NoError(t, err)
		assert.Equal(t, "ORD-1", f.storedPayment(t, view.ID).ChargeID())
		assert.Len(t, f.gateway.charges, 1)
		assert.Equal(t, start.Add(-5*time.Minute), f.gateway.since, "tolerates a clock difference")
	})

	t.Run("RF-01 RN-02 a lost response not yet in the search is recovered by the key", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.loseResponse, f.gateway.hideFromSearch = true, true
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)

		f.gateway.loseResponse = false
		_, _, err = f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.Len(t, f.gateway.charges, 1)
	})

	t.Run("RF-01 RN-02 another email with the same key never changes the key", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			f := newPaymentFixture(t)
			b := f.approved(t, "os-1")
			f.gateway.loseResponse, f.gateway.hideFromSearch = true, true
			_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
			require.ErrorIs(t, err, port.ErrGatewayUnavailable)
			f.gateway.loseResponse = false
			corrected := mustEmail(t, "corrigido@example.com")

			_, _, err = f.payments.Create(t.Context(), owner, b.ID(), corrected)
			require.ErrorIs(t, err, port.ErrGatewayUnavailable, "the 409 asks to try again, not to charge twice")

			f.gateway.hideFromSearch = false
			view, _, err := f.payments.Create(t.Context(), owner, b.ID(), corrected)
			require.NoError(t, err)
			assert.Len(t, f.gateway.charges, 1)
			assert.Equal(t, 1, f.storedPayment(t, view.ID).ChargeAttempt())
		})
	})

	t.Run("RF-01 a conflict finds the charge that just appeared in the search", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.loseResponse, f.gateway.hideFromSearch = true, true
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		f.gateway.loseResponse = false
		f.gateway.afterFind = func() { f.gateway.hideFromSearch = false }

		_, created, err := f.payments.Create(t.Context(), owner, b.ID(), mustEmail(t, "corrigido@example.com"))

		require.NoError(t, err)
		assert.True(t, created)
		assert.Len(t, f.gateway.charges, 1)
	})

	t.Run("RF-01 a conflict returns the charge that another request saved", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.createErr = port.ErrChargeConflict
		f.gateway.beforeCreate = func() { f.saveCharge("ORD-9") }

		view, created, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.False(t, created)
		assert.Equal(t, "ORD-9", f.storedPayment(t, view.ID).ChargeID())
	})

	t.Run("RF-01 a definitive refusal uses another key next time", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.createErr = port.ErrChargeRejected
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrChargeRejected)

		f.gateway.createErr = nil
		view, _, err := f.payments.Create(t.Context(), owner, b.ID(), mustEmail(t, "corrigido@example.com"))

		require.NoError(t, err)
		assert.Equal(t, "pay-"+view.ID.String()+"-2", f.gateway.charges[0].key)
	})

	t.Run("RF-01 a charge that died before the customer saw it is replaced", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.loseResponse = true
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		f.gateway.loseResponse = false
		f.gateway.becomes(payment.ChargeExpired)

		view, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.Equal(t, "ORD-2", f.storedPayment(t, view.ID).ChargeID())
		assert.Equal(t, "pay-"+view.ID.String()+"-2", f.gateway.charges[1].key)
	})

	t.Run("RF-01 RN-02 a dead charge of an older attempt does not close the current one", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.loseResponse = true
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		f.gateway.becomes(payment.ChargeExpired)
		_, _, err = f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable, "the response of the second attempt is lost too")
		f.gateway.loseResponse, f.gateway.hideFromSearch = false, true // a busca só mostra a vencida

		view, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.Len(t, f.gateway.charges, 2, "the expired one and the current one")
		assert.Equal(t, "ORD-2", f.storedPayment(t, view.ID).ChargeID())
	})

	t.Run("RF-01 RN-02 a charge left over by another request is canceled", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.beforeCreate = func() { f.saveCharge("ORD-9") }

		view, created, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.False(t, created)
		assert.Equal(t, "ORD-9", f.storedPayment(t, view.ID).ChargeID())
		assert.Equal(t, payment.ChargeCanceled, f.gateway.charges[0].Status)
		assert.Contains(t, f.log.String(), `"msg":"payment_charge_discarded"`)
	})

	t.Run("RF-01 a failure to cancel the charge left over only goes to the log", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.beforeCreate = func() { f.saveCharge("ORD-9") }
		f.gateway.cancelErr = port.ErrGatewayUnavailable

		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.NoError(t, err)
		assert.Contains(t, f.log.String(), `"error":"payment gateway unavailable"`)
	})

	t.Run("RF-01 a refusal of the search is not a refusal of the email", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.createErr = port.ErrChargeConflict
		f.gateway.findErr = port.ErrChargeRejected

		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		require.NotErrorIs(t, err, port.ErrChargeRejected)
	})

	t.Run("RF-01 a failed search does not risk a second charge", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.loseResponse = true
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		f.gateway.findErr = port.ErrGatewayUnavailable

		_, _, err = f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		assert.Equal(t, "find", f.gateway.calls[len(f.gateway.calls)-1], "it did not try to create")
	})
}

func TestCreatePaymentWithTheServiceOrderCanceledMeanwhile(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 RF-06 saves the charge, schedules the undo and answers conflict", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.beforeCreate = func() { f.repo.canceled["os-1"] = start }

		_, created, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.ErrorIs(t, err, budget.ErrServiceOrderCanceled)
		assert.False(t, created)
		p, err := f.store.FindByBudget(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, "ORD-1", p.ChargeID())
		assert.True(t, p.UndoRequested())
		assert.Equal(t, start, p.NextCheckAt())
	})
}

func TestCreatePaymentAfterTheUndoFinished(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 RF-06 the charge that arrives late is canceled", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.beforeCreate = func() {
			f.repo.canceled["os-1"] = start
			for id, p := range f.store.payments {
				f.store.payments[id] = clonePayment(p, func(c *payment.RehydrateParams) {
					c.Status, c.FailureReason, c.FailedAt = payment.StatusFailed, payment.ReasonCanceled, start
					c.UndoRequestedAt, c.NextCheckAt = start, time.Time{}
				})
			}
		}

		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

		require.ErrorIs(t, err, budget.ErrServiceOrderCanceled)
		assert.Equal(t, payment.ChargeCanceled, f.gateway.charges[0].Status)
	})
}

func TestCreatePaymentDatabaseErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		breaks func(*paymentFixture)
	}{
		{name: "RF-01 finding the budget", breaks: func(f *paymentFixture) { f.repo.findErr = errDatabase }},
		{name: "RF-01 checking the cancellation", breaks: func(f *paymentFixture) { f.repo.isCanceledErr = errDatabase }},
		{name: "RF-01 finding the payment", breaks: func(f *paymentFixture) { f.store.findErr = errDatabase }},
		{name: "RF-01 inserting the payment", breaks: func(f *paymentFixture) { f.store.insertErr = errDatabase }},
		{name: "RF-01 saving the charge", breaks: func(f *paymentFixture) { f.store.updateErr = errDatabase }},
		{name: "RF-01 reading it back after a conflict", breaks: func(f *paymentFixture) {
			f.gateway.createErr = port.ErrChargeConflict
			f.gateway.afterFind = func() { f.store.findErr = errDatabase }
		}},
		{name: "RF-01 closing a refused attempt", breaks: func(f *paymentFixture) {
			f.gateway.createErr = port.ErrChargeRejected
			f.store.updateErr = errDatabase
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newPaymentFixture(t)
			b := f.approved(t, "os-1")
			tc.breaks(f)

			_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

			require.ErrorIs(t, err, errDatabase)
			assert.NotContains(t, err.Error(), payerEmail, "RNF-02")
		})
	}
}

func TestGetPayment(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		actor   port.Actor
		wantErr error
	}{
		{name: "RF-02 the owner reads the payment", actor: owner},
		{name: "RF-02 an attendant reads the payment", actor: attendant},
		{name: "RF-02 an admin reads the payment", actor: admin},
		{name: "RF-02 another customer gets not found", actor: other, wantErr: payment.ErrNotFound},
		{name: "RF-02 a mechanic is forbidden", actor: mechanic, wantErr: port.ErrForbidden},
		{name: "RF-02 an unknown role is forbidden", actor: unknown, wantErr: port.ErrForbidden},
		{name: "RF-02 an actor without kind is forbidden", actor: noKind, wantErr: port.ErrForbidden},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newPaymentFixture(t)
			want := f.charged(t, "os-1")

			byID, errByID := f.payments.Get(t.Context(), tc.actor, want.ID)
			byBudget, errByBudget := f.payments.GetByBudget(t.Context(), tc.actor, want.BudgetID)

			if tc.wantErr != nil {
				require.ErrorIs(t, errByID, tc.wantErr)
				require.ErrorIs(t, errByBudget, tc.wantErr)
				assert.Zero(t, byID)
				assert.Zero(t, byBudget)
				return
			}
			require.NoError(t, errors.Join(errByID, errByBudget))
			assert.Equal(t, want, byID)
			assert.Equal(t, want, byBudget)
		})
	}

	t.Run("RF-02 the QR disappears when there is nothing left to pay", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		failedAt := start.Add(time.Hour)
		f.store.payments[view.ID] = clonePayment(f.storedPayment(t, view.ID), func(p *payment.RehydrateParams) {
			p.Status, p.FailureReason, p.FailedAt = payment.StatusFailed, payment.ReasonExpired, failedAt
		})

		got, err := f.payments.Get(t.Context(), owner, view.ID)

		require.NoError(t, err)
		reason := payment.ReasonExpired
		assert.Equal(t, port.PaymentView{
			ID: view.ID, BudgetID: view.BudgetID, Status: payment.StatusFailed, FailureReason: &reason,
			AmountCents: 25000, CreatedAt: start, ExpiresAt: start.Add(pixTTL), FailedAt: &failedAt,
		}, got)
	})
}

// O Mercado Pago recusa a chave enquanto o primeiro pedido ainda cria a cobrança (BUG-01 do QA).
func TestCreatePaymentWhileAnotherRequestCharges(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		// other é o que o outro pedido faz, 2 segundos depois.
		other    func(*paymentFixture)
		wantErr  error
		wantID   string
		wantTime time.Duration
	}{
		"RF-01 RN-02 RNF-04 waits and returns the charge of the other request": {
			other: func(f *paymentFixture) { f.saveCharge("ORD-9") }, wantID: "ORD-9", wantTime: 2 * time.Second,
		},
		"RF-01 stops waiting when the other request is refused": {
			other: func(f *paymentFixture) {
				f.changePayments(func(c *payment.RehydrateParams) { c.ChargeAttempt++ })
			},
			wantErr: port.ErrGatewayUnavailable, wantTime: 2 * time.Second,
		},
		"RF-06 stops waiting when the service order is canceled": {
			other: func(f *paymentFixture) {
				f.changePayments(func(c *payment.RehydrateParams) { c.UndoRequestedAt = start })
			},
			wantErr: budget.ErrServiceOrderCanceled, wantTime: 2 * time.Second,
		},
		"RF-06 does not return the charge of a canceled service order": {
			other: func(f *paymentFixture) {
				f.changePayments(func(c *payment.RehydrateParams) {
					c.ChargeID, c.ExpiresAt, c.UndoRequestedAt = "ORD-9", start.Add(pixTTL), start
				})
			},
			wantErr: budget.ErrServiceOrderCanceled, wantTime: 2 * time.Second,
		},
		"RF-06 stops waiting when the payment is over": {
			other: func(f *paymentFixture) {
				f.changePayments(func(c *payment.RehydrateParams) {
					c.Status, c.FailureReason, c.FailedAt = payment.StatusFailed, payment.ReasonCanceled, start
				})
			},
			wantErr: port.ErrGatewayUnavailable, wantTime: 2 * time.Second,
		},
		"RNF-05 gives up after 6 s": {
			other: func(*paymentFixture) {}, wantErr: port.ErrGatewayUnavailable, wantTime: 6 * time.Second,
		},
		"RF-01 a database failure is not a gateway failure": {
			other: func(f *paymentFixture) {
				f.store.mu.Lock()
				defer f.store.mu.Unlock()
				f.store.findErr = errDatabase
			},
			wantErr: errDatabase, wantTime: 2 * time.Second,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				f := newPaymentFixture(t)
				b := f.approved(t, "os-1")
				f.gateway.createErr = port.ErrChargeConflict
				f.gateway.beforeCreate = func() { time.AfterFunc(2*time.Second, func() { tt.other(f) }) }
				began := time.Now()

				view, created, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

				assert.InDelta(t, tt.wantTime.Seconds(), time.Since(began).Seconds(), 0.3)
				assert.False(t, created)
				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
					return
				}
				require.NoError(t, err)
				assert.Equal(t, tt.wantID, f.storedPayment(t, view.ID).ChargeID())
			})
		})
	}

	t.Run("RF-01 RN-02 a lost response shows up in the search after the wait", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			f := newPaymentFixture(t)
			b := f.approved(t, "os-1")
			f.gateway.loseResponse, f.gateway.hideFromSearch = true, true
			_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
			require.ErrorIs(t, err, port.ErrGatewayUnavailable)
			f.gateway.loseResponse = false
			time.AfterFunc(3*time.Second, func() {
				f.gateway.mu.Lock()
				defer f.gateway.mu.Unlock()
				f.gateway.hideFromSearch = false
			})

			_, created, err := f.payments.Create(t.Context(), owner, b.ID(), mustEmail(t, "corrigido@example.com"))

			require.NoError(t, err)
			assert.True(t, created)
			assert.Len(t, f.gateway.charges, 1)
		})
	})
	t.Run("RNF-05 does not search again after the deadline", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			f := newPaymentFixture(t)
			b := f.approved(t, "os-1")
			f.gateway.createErr = port.ErrChargeConflict
			f.gateway.beforeCreate = func() { <-time.After(5 * time.Second) } // sobram 5 dos 10 s

			_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)

			require.ErrorIs(t, err, port.ErrGatewayUnavailable)
			assert.Equal(t, "find", f.gateway.calls[len(f.gateway.calls)-1])
			assert.Len(t, f.gateway.calls, 2, "create and the search before the wait")
		})
	})
}
