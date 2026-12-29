package payment_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
)

const (
	chargeID = "ORD-1"
	amount   = money.Cents(25000)
)

var (
	created   = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	expires   = created.Add(30 * time.Minute)
	later     = created.Add(10 * time.Minute)
	overdueAt = expires.Add(5 * time.Minute)
	paymentID = uuid.MustParse("019b2f3a-0000-7000-8000-000000000001")
	budgetID  = uuid.MustParse("019b2f3a-0000-7000-8000-000000000002")

	allStatuses = []payment.Status{
		payment.StatusPending, payment.StatusApproved, payment.StatusFailed,
		payment.StatusRefundPending, payment.StatusRefunded, payment.StatusRefundFailed,
	}
)

func validParams() payment.NewParams {
	return payment.NewParams{
		ID: paymentID, BudgetID: budgetID, ServiceOrderID: "os-1", CustomerID: "customer-a", Amount: amount, Now: created,
	}
}

func charge(status payment.ChargeStatus) payment.Charge {
	c := payment.Charge{
		ID: chargeID, Status: status, ExpiresAt: expires,
		QRCode: "copia-e-cola", QRCodeBase64: "aW1hZ2Vt", TicketURL: "https://mp.example/ticket",
	}
	if status == payment.ChargePaid {
		c.PaidCents = amount
	}

	return c
}

// stored é um pagamento gravado com cobrança, no estado pedido.
func stored(status payment.Status, change func(*payment.RehydrateParams)) *payment.Payment {
	p := payment.RehydrateParams{
		ID: paymentID, BudgetID: budgetID, ServiceOrderID: "os-1", CustomerID: "customer-a", Amount: amount,
		Status: status, ChargeID: chargeID, ChargeAttempt: 1, ExpiresAt: expires, CreatedAt: created, Version: 3,
	}
	if status == payment.StatusFailed {
		p.FailureReason, p.FailedAt = payment.ReasonCanceled, created.Add(3*time.Minute)
	}
	if change != nil {
		change(&p)
	}

	return payment.Rehydrate(p)
}

func undone(p *payment.RehydrateParams) { p.UndoRequestedAt = created.Add(time.Minute) }

func TestNewForRF01(t *testing.T) {
	t.Parallel()

	p, err := payment.New(validParams())

	require.NoError(t, err)
	assert.Equal(t, paymentID, p.ID(), "RF-01")
	assert.Equal(t, budgetID, p.BudgetID())
	assert.Equal(t, "os-1", p.ServiceOrderID())
	assert.Equal(t, "customer-a", p.CustomerID())
	assert.True(t, p.OwnedBy("customer-a"), "RF-02")
	assert.False(t, p.OwnedBy("customer-b"), "RF-02")
	assert.Equal(t, amount, p.Amount())
	assert.Equal(t, payment.StatusPending, p.Status())
	assert.Equal(t, created, p.CreatedAt())
	assert.Equal(t, 1, p.ChargeAttempt())
	assert.Equal(t, 1, p.Version())
	assert.False(t, p.HasCharge())
	assert.False(t, p.Payable(), "RF-02 there is no QR yet")
	assert.True(t, p.NextCheckAt().IsZero(), "there is nothing to check without a charge")
}

func TestNewInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(*payment.NewParams)
		field  string
	}{
		{name: "RF-01 rejects an empty ID", change: func(p *payment.NewParams) { p.ID = uuid.Nil() }, field: "id"},
		{name: "RF-01 rejects an empty budget ID", change: func(p *payment.NewParams) { p.BudgetID = uuid.Nil() }, field: "budgetId"},
		{name: "RF-01 rejects an empty service order ID", change: func(p *payment.NewParams) { p.ServiceOrderID = "" }, field: "serviceOrderId"},
		{name: "RF-01 rejects an empty customer ID", change: func(p *payment.NewParams) { p.CustomerID = "" }, field: "customerId"},
		{name: "RF-01 rejects amount 0", change: func(p *payment.NewParams) { p.Amount = 0 }, field: "amountCents"},
		{name: "RF-01 rejects a negative amount", change: func(p *payment.NewParams) { p.Amount = -1 }, field: "amountCents"},
		{name: "RF-01 rejects an empty instant", change: func(p *payment.NewParams) { p.Now = time.Time{} }, field: "now"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			params := validParams()
			tc.change(&params)

			p, err := payment.New(params)

			assert.Nil(t, p)
			var verr *payment.ValidationError
			require.ErrorAs(t, err, &verr)
			assert.Equal(t, tc.field, verr.Field)
		})
	}
}

func TestRehydrateKeepsEveryField(t *testing.T) {
	t.Parallel()

	params := payment.RehydrateParams{
		ID: paymentID, BudgetID: budgetID, ServiceOrderID: "os-1", CustomerID: "customer-a", Amount: amount,
		Status: payment.StatusRefundFailed, FailureReason: payment.ReasonExpired, ChargeID: chargeID, ChargeAttempt: 2,
		QRCode: "qr", QRCodeBase64: "cXI=", TicketURL: "https://mp.example", ExpiresAt: expires, RefundAttempts: 10,
		NextCheckAt: created.Add(1), UndoRequestedAt: created.Add(2), CreatedAt: created, ApprovedAt: created.Add(3),
		FailedAt: created.Add(4), RefundedAt: created.Add(5), Version: 7,
	}

	p := payment.Rehydrate(params)

	assert.Equal(t, params, payment.RehydrateParams{
		ID: p.ID(), BudgetID: p.BudgetID(), ServiceOrderID: p.ServiceOrderID(), CustomerID: p.CustomerID(), Amount: p.Amount(),
		Status: p.Status(), FailureReason: p.FailureReason(), ChargeID: p.ChargeID(), ChargeAttempt: p.ChargeAttempt(),
		QRCode: p.QRCode(), QRCodeBase64: p.QRCodeBase64(), TicketURL: p.TicketURL(), ExpiresAt: p.ExpiresAt(),
		RefundAttempts: p.RefundAttempts(), NextCheckAt: p.NextCheckAt(), UndoRequestedAt: p.UndoRequestedAt(),
		CreatedAt: p.CreatedAt(), ApprovedAt: p.ApprovedAt(), FailedAt: p.FailedAt(), RefundedAt: p.RefundedAt(), Version: p.Version(),
	})
}

func TestAttachCharge(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 keeps the charge and schedules the first check", func(t *testing.T) {
		t.Parallel()

		p, err := payment.New(validParams())
		require.NoError(t, err)

		require.NoError(t, p.AttachCharge(charge(payment.ChargeWaiting), later))

		assert.Equal(t, chargeID, p.ChargeID())
		assert.Equal(t, "copia-e-cola", p.QRCode())
		assert.Equal(t, "aW1hZ2Vt", p.QRCodeBase64())
		assert.Equal(t, "https://mp.example/ticket", p.TicketURL())
		assert.Equal(t, expires, p.ExpiresAt())
		assert.Equal(t, later.Add(time.Minute), p.NextCheckAt())
		assert.True(t, p.Payable(), "RF-02")
	})

	t.Run("RF-03 leaves a charge already paid to the next check", func(t *testing.T) {
		t.Parallel()

		p, err := payment.New(validParams())
		require.NoError(t, err)

		require.NoError(t, p.AttachCharge(charge(payment.ChargePaid), later))

		assert.Equal(t, payment.StatusPending, p.Status())
		assert.Equal(t, later, p.NextCheckAt())
	})

	t.Run("RF-06 checks at once when the service order was canceled meanwhile", func(t *testing.T) {
		t.Parallel()

		p, err := payment.New(validParams())
		require.NoError(t, err)
		require.True(t, p.RequestUndo(later))

		require.NoError(t, p.AttachCharge(charge(payment.ChargeWaiting), later.Add(time.Second)))

		assert.Equal(t, later.Add(time.Second), p.NextCheckAt())
		assert.False(t, p.Payable())
	})

	t.Run("RN-02 repeating the same charge changes nothing", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusApproved, nil)

		require.NoError(t, p.AttachCharge(charge(payment.ChargeWaiting), later))

		assert.Equal(t, stored(payment.StatusApproved, nil), p)
	})

	t.Run("RN-02 refuses another charge", func(t *testing.T) {
		t.Parallel()

		other := charge(payment.ChargeWaiting)
		other.ID = "ORD-2"
		p := stored(payment.StatusPending, nil)

		require.ErrorIs(t, p.AttachCharge(other, later), payment.ErrConflict)
		assert.Equal(t, chargeID, p.ChargeID())
	})

	t.Run("RN-02 refuses a charge for a finished payment", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusFailed, func(p *payment.RehydrateParams) { p.ChargeID = "" })

		require.ErrorIs(t, p.AttachCharge(charge(payment.ChargeWaiting), later), payment.ErrConflict)
	})

	t.Run("RF-01 refuses incomplete data", func(t *testing.T) {
		t.Parallel()

		withoutID, withoutExpiry := charge(payment.ChargeWaiting), charge(payment.ChargeWaiting)
		withoutID.ID, withoutExpiry.ExpiresAt = "", time.Time{}
		p, err := payment.New(validParams())
		require.NoError(t, err)

		require.ErrorIs(t, p.AttachCharge(withoutID, later), payment.ErrInvalid)
		require.ErrorIs(t, p.AttachCharge(withoutExpiry, later), payment.ErrInvalid)
		require.ErrorIs(t, p.AttachCharge(charge(payment.ChargeWaiting), time.Time{}), payment.ErrInvalid)
		assert.False(t, p.HasCharge())
	})
}

func TestRejectAttemptForRF01AndRN02(t *testing.T) {
	t.Parallel()

	p, err := payment.New(validParams())
	require.NoError(t, err)

	p.RejectAttempt(1)
	assert.Equal(t, 2, p.ChargeAttempt(), "RF-01 the next attempt uses another key")
	p.RejectAttempt(1)
	assert.Equal(t, 2, p.ChargeAttempt(), "RN-02 a late refusal does not end the attempt in progress")

	require.NoError(t, p.AttachCharge(charge(payment.ChargeWaiting), later))
	p.RejectAttempt(2)
	assert.Equal(t, 2, p.ChargeAttempt(), "RN-02 a new key after the charge would charge twice")
}

// TestObserve é a tabela de transições inteira: todo estado contra todo retrato da cobrança.
func TestObserve(t *testing.T) {
	t.Parallel()

	type result struct {
		status  payment.Status
		outcome payment.Outcome
	}
	const (
		waiting, paid, expired = payment.ChargeWaiting, payment.ChargePaid, payment.ChargeExpired
		canceled, refunded     = payment.ChargeCanceled, payment.ChargeRefunded
		unknown                = payment.ChargeUnknown
	)
	changes := map[payment.Status]map[payment.ChargeStatus]result{
		payment.StatusPending: {
			paid:     {payment.StatusApproved, payment.Approved},
			expired:  {payment.StatusFailed, payment.Failed},
			canceled: {payment.StatusFailed, payment.Failed},
			refunded: {payment.StatusRefunded, payment.Refunded},
		},
		payment.StatusApproved: {refunded: {payment.StatusRefunded, payment.Refunded}},
		payment.StatusFailed: {
			paid:     {payment.StatusRefundPending, payment.RefundRequested},
			refunded: {payment.StatusRefunded, payment.Refunded},
		},
		payment.StatusRefundPending: {refunded: {payment.StatusRefunded, payment.Refunded}},
		payment.StatusRefundFailed:  {refunded: {payment.StatusRefunded, payment.Refunded}},
	}

	for _, from := range allStatuses {
		for _, seen := range []payment.ChargeStatus{waiting, paid, expired, canceled, refunded, unknown} {
			t.Run("RF-03 RF-05 RF-07 RN-01 RN-05 "+string(from)+" sees "+string(seen), func(t *testing.T) {
				t.Parallel()

				want, ok := changes[from][seen]
				if !ok {
					want = result{from, payment.Unchanged}
				}
				// Agendado, como depois de um aviso: um estado final tem de sair da agenda.
				p := stored(from, func(p *payment.RehydrateParams) { p.NextCheckAt = created })
				before := *p

				outcome := p.Observe(charge(seen), later)

				assert.Equal(t, want.outcome, outcome)
				assert.Equal(t, want.status, p.Status())
				assert.Equal(t, scheduled(p.Status(), seen, outcome), p.NextCheckAt())
				if outcome == payment.Unchanged {
					assert.Equal(t, before.ApprovedAt(), p.ApprovedAt())
					assert.Equal(t, before.FailedAt(), p.FailedAt())
					assert.Equal(t, before.RefundedAt(), p.RefundedAt())
					assert.Equal(t, before.FailureReason(), p.FailureReason())
					assert.Equal(t, before.RefundAttempts(), p.RefundAttempts())
				}
			})
		}
	}
}

// scheduled é a conferência esperada depois de um retrato visto em later.
func scheduled(status payment.Status, seen payment.ChargeStatus, outcome payment.Outcome) time.Time {
	open := seen == payment.ChargeWaiting || seen == payment.ChargeUnknown
	switch {
	case outcome == payment.RefundRequested:
		return later
	case status == payment.StatusPending, status == payment.StatusRefundPending:
		return later.Add(time.Minute)
	case status == payment.StatusFailed && open:
		return later.Add(7 * time.Minute) // o tempo desde a falha
	default:
		return time.Time{}
	}
}

func TestObserveDatesAndReasons(t *testing.T) {
	t.Parallel()

	t.Run("RF-03 keeps the approval date", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, nil)
		p.Observe(charge(payment.ChargePaid), later)

		assert.Equal(t, later, p.ApprovedAt())
		assert.True(t, p.NextCheckAt().IsZero())
		assert.False(t, p.Payable(), "RF-02")
	})

	t.Run("RF-05 names an expired charge", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, nil)
		p.Observe(charge(payment.ChargeExpired), expires)

		assert.Equal(t, payment.ReasonExpired, p.FailureReason())
		assert.Equal(t, expires, p.FailedAt())
		assert.True(t, p.NextCheckAt().IsZero())
	})

	t.Run("RF-05 names a charge canceled before the due date", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, nil)
		p.Observe(charge(payment.ChargeCanceled), later)

		assert.Equal(t, payment.ReasonCanceled, p.FailureReason())
	})

	t.Run("RF-05 an overdue charge that Billing canceled is expired", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, nil)
		p.Observe(charge(payment.ChargeCanceled), overdueAt)

		assert.Equal(t, payment.ReasonExpired, p.FailureReason())
	})

	t.Run("RF-06 an overdue charge of a canceled service order is canceled", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, undone)
		p.Observe(charge(payment.ChargeCanceled), overdueAt)

		assert.Equal(t, payment.ReasonCanceled, p.FailureReason())
	})

	t.Run("RF-06 paid after the service order was canceled asks for a refund", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, undone)

		assert.Equal(t, payment.RefundRequested, p.Observe(charge(payment.ChargePaid), later))
		assert.Equal(t, payment.StatusRefundPending, p.Status())
		assert.Equal(t, later, p.ApprovedAt())
		assert.Equal(t, later, p.NextCheckAt(), "the refund does not wait")
	})

	t.Run("RN-05 paid after failing keeps the reason and asks for a refund", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusFailed, func(p *payment.RehydrateParams) {
			p.FailureReason, p.FailedAt = payment.ReasonExpired, expires
		})
		wrong := charge(payment.ChargePaid)
		wrong.PaidCents = 1

		assert.Equal(t, payment.RefundRequested, p.Observe(wrong, overdueAt), "any amount goes back")
		assert.Equal(t, payment.ReasonExpired, p.FailureReason())
		assert.Equal(t, expires, p.FailedAt())
		assert.Equal(t, overdueAt, p.ApprovedAt())
	})

	t.Run("RF-07 a manual refund closes the failed one and keeps the approval date", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusRefundFailed, func(p *payment.RehydrateParams) { p.ApprovedAt = created })
		p.Observe(charge(payment.ChargeRefunded), later)

		assert.Equal(t, later, p.RefundedAt())
		assert.Equal(t, created, p.ApprovedAt())
		assert.True(t, p.NextCheckAt().IsZero())
	})

	t.Run("RF-04 an open charge is checked again in one minute", func(t *testing.T) {
		t.Parallel()

		for _, seen := range []payment.ChargeStatus{payment.ChargeWaiting, payment.ChargeUnknown} {
			p := stored(payment.StatusPending, nil)
			p.Observe(charge(seen), later)

			assert.Equal(t, later.Add(time.Minute), p.NextCheckAt(), "%s", seen)
		}
	})

	t.Run("RF-05 an overdue charge without an outcome is checked less and less, up to one hour", func(t *testing.T) {
		t.Parallel()

		for elapsed, want := range map[time.Duration]time.Duration{
			5 * time.Minute: 5 * time.Minute, 40 * time.Minute: 40 * time.Minute, 72 * time.Hour: time.Hour,
		} {
			p, now := stored(payment.StatusPending, nil), expires.Add(elapsed)
			p.Observe(charge(payment.ChargeUnknown), now)

			assert.Equal(t, now.Add(want), p.NextCheckAt(), "%s", elapsed)
		}
	})

	t.Run("RN-05 a failed payment whose charge is still open is watched for one day", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusFailed, nil)
		p.Observe(charge(payment.ChargeWaiting), p.FailedAt().Add(24*time.Hour-1))
		assert.False(t, p.NextCheckAt().IsZero())

		p.Observe(charge(payment.ChargeWaiting), p.FailedAt().Add(24*time.Hour))
		assert.True(t, p.NextCheckAt().IsZero())
	})

	t.Run("RF-06 a charge that expired before the cancellation keeps its own reason", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, undone)
		p.Observe(charge(payment.ChargeExpired), expires)

		assert.Equal(t, payment.ReasonExpired, p.FailureReason(), "RN-03 Mercado Pago is the source of truth")
	})

	t.Run("RF-03 ignores another charge and an empty instant", func(t *testing.T) {
		t.Parallel()

		other := charge(payment.ChargePaid)
		other.ID = "ORD-2"
		p := stored(payment.StatusPending, nil)

		assert.Equal(t, payment.Unchanged, p.Observe(other, later))
		assert.Equal(t, payment.Unchanged, p.Observe(charge(payment.ChargePaid), time.Time{}))
		assert.Equal(t, stored(payment.StatusPending, nil), p)
	})
}

func TestObserveAmountMismatchForRN04(t *testing.T) {
	t.Parallel()

	for _, paidCents := range []money.Cents{amount - 1, amount + 1} {
		wrong := charge(payment.ChargePaid)
		wrong.PaidCents = paidCents
		p := stored(payment.StatusPending, func(p *payment.RehydrateParams) { p.NextCheckAt = created })

		assert.Equal(t, payment.AmountMismatch, p.Observe(wrong, later), "RN-04 %d", paidCents)
		assert.Equal(t, payment.StatusPending, p.Status(), "RN-04")
		assert.True(t, p.NextCheckAt().IsZero(), "RN-04 leaves the schedule")
		assert.False(t, p.Payable(), "RN-04 who already paid does not see the QR")

		require.True(t, p.RequestUndo(later), "RF-06 canceling the service order brings it back")
		assert.Equal(t, later, p.NextCheckAt())
		assert.Equal(t, payment.RefundRequested, p.Observe(wrong, later), "RF-06 and the money goes back")
	}
}

func TestObserveAmountUnknownForRN04(t *testing.T) {
	t.Parallel()

	incomplete := charge(payment.ChargePaid)
	incomplete.PaidCents = 0
	p := stored(payment.StatusPending, func(p *payment.RehydrateParams) { p.NextCheckAt = created })

	assert.Equal(t, payment.AmountUnknown, p.Observe(incomplete, later), "RN-04 it is not approved")
	assert.Equal(t, payment.StatusPending, p.Status(), "RN-04")
	assert.True(t, p.NextCheckAt().After(later), "RF-04 it is checked again")

	assert.Equal(t, payment.Approved, p.Observe(charge(payment.ChargePaid), later), "RF-04 the complete answer approves it")
}

func TestRequestUndo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		from    payment.Status
		to      payment.Status
		changed bool
	}{
		{name: "RF-06 an open charge keeps waiting for Mercado Pago", from: payment.StatusPending, to: payment.StatusPending, changed: true},
		{name: "RF-06 a paid charge asks for a refund", from: payment.StatusApproved, to: payment.StatusRefundPending, changed: true},
		{name: "RF-06 a failed payment has nothing to undo", from: payment.StatusFailed, to: payment.StatusFailed},
		{name: "RF-06 a refund in progress does not start again", from: payment.StatusRefundPending, to: payment.StatusRefundPending},
		{name: "RF-06 a refunded payment has nothing to undo", from: payment.StatusRefunded, to: payment.StatusRefunded},
		{name: "RF-07 a failed refund does not start again", from: payment.StatusRefundFailed, to: payment.StatusRefundFailed},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			p := stored(tc.from, nil)

			assert.Equal(t, tc.changed, p.RequestUndo(later))
			assert.Equal(t, tc.to, p.Status())
			assert.Equal(t, tc.changed, p.UndoRequested())
			if tc.changed {
				assert.Equal(t, later, p.UndoRequestedAt())
				assert.Equal(t, later, p.NextCheckAt())
			}
			assert.False(t, p.RequestUndo(later.Add(time.Hour)), "repeating changes nothing")
		})
	}

	assert.False(t, stored(payment.StatusApproved, nil).RequestUndo(time.Time{}), "an empty instant would erase the request")
}

func TestChargeMissing(t *testing.T) {
	t.Parallel()

	withoutCharge := func(p *payment.RehydrateParams) { p.ChargeID, p.UndoRequestedAt = "", created }

	t.Run("RF-06 searches again within the grace period", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, withoutCharge)
		now := created.Add(5*time.Minute - time.Nanosecond)

		assert.Equal(t, payment.Unchanged, p.ChargeMissing(now))
		assert.Equal(t, payment.StatusPending, p.Status())
		assert.Equal(t, now.Add(time.Minute), p.NextCheckAt())
	})

	t.Run("RF-06 fails as canceled after it", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusPending, withoutCharge)
		now := created.Add(5 * time.Minute)

		assert.Equal(t, payment.Failed, p.ChargeMissing(now))
		assert.Equal(t, payment.StatusFailed, p.Status())
		assert.Equal(t, payment.ReasonCanceled, p.FailureReason())
		assert.Equal(t, now, p.FailedAt())
		assert.True(t, p.NextCheckAt().IsZero())
	})

	t.Run("RF-06 does not apply to a payment with a charge or without a request", func(t *testing.T) {
		t.Parallel()

		withCharge := stored(payment.StatusPending, undone)
		noRequest := stored(payment.StatusPending, func(p *payment.RehydrateParams) { p.ChargeID = "" })

		assert.Equal(t, payment.Unchanged, withCharge.ChargeMissing(overdueAt))
		assert.Equal(t, payment.Unchanged, noRequest.ChargeMissing(overdueAt))
		assert.Equal(t, payment.StatusPending, withCharge.Status())
		assert.Equal(t, payment.StatusPending, noRequest.Status())
	})
}

func TestRefundAttemptFailed(t *testing.T) {
	t.Parallel()

	t.Run("RF-07 doubles the interval up to one hour and stops at the limit", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusRefundPending, nil)
		minutes := []int{1, 2, 4, 8, 16, 32, 60, 60, 60}

		for i, want := range minutes {
			require.False(t, p.RefundAttemptFailed(later, 10), "attempt %d", i+1)
			assert.Equal(t, later.Add(time.Duration(want)*time.Minute), p.NextCheckAt(), "attempt %d", i+1)
			assert.Equal(t, payment.StatusRefundPending, p.Status())
		}

		assert.True(t, p.RefundAttemptFailed(later, 10))
		assert.Equal(t, 10, p.RefundAttempts())
		assert.Equal(t, payment.StatusRefundFailed, p.Status())
		assert.True(t, p.NextCheckAt().IsZero(), "Billing stops trying")
	})

	t.Run("RF-07 a refund still in progress keeps the interval without counting", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusRefundPending, func(p *payment.RehydrateParams) { p.RefundAttempts = 3 })

		assert.Equal(t, payment.Unchanged, p.Observe(charge(payment.ChargePaid), later))
		assert.Equal(t, 3, p.RefundAttempts())
		assert.Equal(t, later.Add(4*time.Minute), p.NextCheckAt())
	})

	t.Run("RF-07 only counts while the refund is pending", func(t *testing.T) {
		t.Parallel()

		p := stored(payment.StatusRefunded, nil)

		assert.False(t, p.RefundAttemptFailed(later, 1))
		assert.Equal(t, payment.StatusRefunded, p.Status())
		assert.Zero(t, p.RefundAttempts())
	})
}

func TestOverdueForRF05(t *testing.T) {
	t.Parallel()

	assert.False(t, stored(payment.StatusPending, nil).Overdue(overdueAt.Add(-1)), "RF-05 within the grace period")
	assert.True(t, stored(payment.StatusPending, nil).Overdue(overdueAt), "RF-05")
	assert.False(t, stored(payment.StatusApproved, nil).Overdue(overdueAt), "RF-05 a paid charge is not overdue")
}

func TestChargeNotFound(t *testing.T) {
	t.Parallel()

	charge := payment.Charge{ID: "ORD-1", Status: payment.ChargeWaiting, ExpiresAt: scheduleStart.Add(30 * time.Minute)}
	newPayment := func(t *testing.T) *payment.Payment {
		t.Helper()
		p, err := payment.New(payment.NewParams{
			ID: uuid.NewV7(), BudgetID: uuid.NewV7(), ServiceOrderID: "os-1", CustomerID: "customer-1", Amount: 100, Now: scheduleStart,
		})
		require.NoError(t, err)

		return p
	}

	t.Run("RF-04 checks less and less, without failing the payment", func(t *testing.T) {
		t.Parallel()

		p := newPayment(t)
		require.NoError(t, p.AttachCharge(charge, scheduleStart))
		for after, interval := range map[time.Duration]time.Duration{
			time.Minute: time.Minute, 45 * time.Minute: 15 * time.Minute, 48 * time.Hour: time.Hour,
		} {
			now := scheduleStart.Add(after)
			p.ChargeNotFound(now)

			assert.Equal(t, now.Add(interval), p.NextCheckAt(), after)
			assert.Equal(t, payment.StatusPending, p.Status())
		}
	})

	t.Run("RF-04 changes nothing without a charge or an instant", func(t *testing.T) {
		t.Parallel()

		p := newPayment(t)
		p.ChargeNotFound(scheduleStart)
		assert.True(t, p.NextCheckAt().IsZero())

		require.NoError(t, p.AttachCharge(charge, scheduleStart))
		next := p.NextCheckAt()
		p.ChargeNotFound(time.Time{})
		assert.Equal(t, next, p.NextCheckAt())
	})
}

var scheduleStart = time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
