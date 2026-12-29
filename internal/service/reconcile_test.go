package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// reconcileAfter adianta o relógio e roda a conferência.
func (f *paymentFixture) reconcileAfter(t *testing.T, d time.Duration) int {
	t.Helper()

	f.now = f.now.Add(d)
	done, err := f.payments.ReconcileDue(t.Context())
	require.NoError(t, err)

	return done
}

func (f *paymentFixture) refunds() int { return f.gateway.charges[0].refunds }

func (f *paymentFixture) countCalls(prefix string) int {
	total := 0
	for _, call := range f.gateway.calls {
		if strings.HasPrefix(call, prefix) {
			total++
		}
	}

	return total
}

// paid devolve um pagamento já aprovado.
func (f *paymentFixture) paid(t *testing.T, serviceOrderID string) port.PaymentView {
	t.Helper()

	view := f.charged(t, serviceOrderID)
	f.gateway.becomes(payment.ChargePaid)
	require.Equal(t, 1, f.reconcileAfter(t, time.Minute))
	require.Equal(t, payment.StatusApproved, f.storedPayment(t, view.ID).Status())

	return view
}

func TestReconcileDue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		seen       payment.ChargeStatus
		after      time.Duration
		want       payment.Status
		reason     payment.FailureReason
		wantBudget budget.Status
		log        string
	}{
		{name: "RF-03 RF-04 a paid charge approves without a notice", seen: payment.ChargePaid, after: time.Minute,
			want: payment.StatusApproved, wantBudget: budget.StatusApproved, log: "payment_approved"},
		{name: "RF-05 an expired charge fails and cancels the budget", seen: payment.ChargeExpired, after: pixTTL,
			want: payment.StatusFailed, reason: payment.ReasonExpired, wantBudget: budget.StatusCanceled, log: "payment_failed"},
		{name: "RF-05 a charge canceled in Mercado Pago fails and cancels the budget", seen: payment.ChargeCanceled, after: time.Minute,
			want: payment.StatusFailed, reason: payment.ReasonCanceled, wantBudget: budget.StatusCanceled, log: "payment_failed"},
		{name: "RF-04 an open charge keeps waiting", seen: payment.ChargeWaiting, after: time.Minute,
			want: payment.StatusPending, wantBudget: budget.StatusApproved, log: "payment_created"},
		{name: "RF-04 an unknown state changes nothing", seen: payment.ChargeUnknown, after: time.Minute,
			want: payment.StatusPending, wantBudget: budget.StatusApproved, log: "payment_charge_unknown_status"},
		{name: "RF-07 a refund made in the panel is registered", seen: payment.ChargeRefunded, after: time.Minute,
			want: payment.StatusRefunded, wantBudget: budget.StatusApproved, log: "payment_refunded"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newPaymentFixture(t)
			view := f.charged(t, "os-1")
			f.gateway.becomes(tc.seen)

			require.Equal(t, 1, f.reconcileAfter(t, tc.after))

			got := f.storedPayment(t, view.ID)
			assert.Equal(t, tc.want, got.Status())
			assert.Equal(t, tc.reason, got.FailureReason())
			assert.Equal(t, tc.wantBudget, f.repo.stored(t, view.BudgetID).StoredStatus())
			assert.Contains(t, f.log.String(), `"msg":"`+tc.log+`"`)
			assert.Zero(t, f.countCalls("cancel"))
		})
	}

	t.Run("RF-04 checks nothing before the time", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		f.charged(t, "os-1")

		assert.Zero(t, f.reconcileAfter(t, time.Minute-1))
		assert.Zero(t, f.countCalls("get"))
	})

	t.Run("RF-04 one failure does not stop the others", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		lost, paid := f.charged(t, "os-1"), f.charged(t, "os-2")
		f.gateway.becomes(payment.ChargePaid)
		f.gateway.failGetOf = "ORD-1"

		assert.Equal(t, 1, f.reconcileAfter(t, time.Minute))

		assert.Equal(t, payment.StatusPending, f.storedPayment(t, lost.ID).Status())
		assert.Equal(t, payment.StatusApproved, f.storedPayment(t, paid.ID).Status())
		assert.Contains(t, f.log.String(), `"msg":"payment_reconcile_failed"`)
		assert.Zero(t, f.reconcileAfter(t, time.Minute), "it comes back when the lease ends")
		assert.Equal(t, 3, f.countCalls("get"))
	})

	t.Run("RF-04 a charge that the gateway does not know is checked less and less", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.charges = nil
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		assert.Equal(t, 1, f.reconcileAfter(t, 48*time.Hour))

		got := f.storedPayment(t, view.ID)
		assert.Equal(t, payment.StatusPending, got.Status(), "it may have been paid in another account")
		assert.Equal(t, f.now.Add(time.Hour), got.NextCheckAt())
		assert.Contains(t, f.log.String(), `"msg":"payment_charge_not_found"`)
		assert.NotContains(t, f.log.String(), "payment_gateway_unavailable")
	})

	t.Run("RN-04 RF-04 a paid charge without the amount is checked again until it comes", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.charges[0].Status, f.gateway.charges[0].PaidCents = payment.ChargePaid, 0

		f.reconcileAfter(t, time.Minute)
		assert.Equal(t, payment.StatusPending, f.storedPayment(t, view.ID).Status())
		assert.Contains(t, f.log.String(), `"msg":"payment_amount_unknown"`)

		f.gateway.charges[0].PaidCents = view.AmountCents
		assert.Equal(t, 1, f.reconcileAfter(t, time.Hour))
		assert.Equal(t, payment.StatusApproved, f.storedPayment(t, view.ID).Status())
	})

	t.Run("RF-05 an overdue charge still open is canceled by Billing as expired", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")

		f.reconcileAfter(t, pixTTL+5*time.Minute-1)
		require.Zero(t, f.countCalls("cancel"), "within the grace period")
		f.reconcileAfter(t, time.Minute)

		got := f.storedPayment(t, view.ID)
		assert.Equal(t, payment.StatusFailed, got.Status())
		assert.Equal(t, payment.ReasonExpired, got.FailureReason())
		assert.Equal(t, budget.StatusCanceled, f.repo.stored(t, view.BudgetID).StoredStatus())
	})

	t.Run("RF-05 a new revision can be charged after the Pix expired", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		f.charged(t, "os-1")
		f.gateway.becomes(payment.ChargeExpired)
		f.reconcileAfter(t, pixTTL)

		revision, created, err := f.svc.Price(t.Context(), priced("os-1", 2))
		require.NoError(t, err)
		require.True(t, created)
		_, err = f.svc.Approve(t.Context(), owner, revision.ID)
		require.NoError(t, err)
		_, created, err = f.payments.Create(t.Context(), owner, revision.ID, f.email)

		require.NoError(t, err)
		assert.True(t, created)
	})

	t.Run("RN-04 another amount does not approve and leaves the schedule until something happens", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.becomes(payment.ChargePaid)
		f.gateway.charges[0].PaidCents = money.Cents(24999)

		f.reconcileAfter(t, time.Minute)

		assert.Equal(t, payment.StatusPending, f.storedPayment(t, view.ID).Status())
		assert.Contains(t, f.log.String(), `"msg":"payment_amount_mismatch"`)
		assert.Zero(t, f.reconcileAfter(t, 24*time.Hour))

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		f.reconcileAfter(t, 0)
		assert.Equal(t, payment.StatusRefunded, f.storedPayment(t, view.ID).Status(), "RF-06 the money goes back")
	})

	t.Run("RN-05 money that arrives after the failure is refunded", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.becomes(payment.ChargeExpired)
		f.reconcileAfter(t, pixTTL)
		f.gateway.becomes(payment.ChargePaid)

		require.NoError(t, f.payments.Notify(t.Context(), "ORD-1"))
		f.reconcileAfter(t, 0)

		assert.Equal(t, payment.StatusRefunded, f.storedPayment(t, view.ID).Status())
		assert.Equal(t, 1, f.refunds())
	})

	t.Run("RF-04 a failure to read the schedule is returned", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		f.store.claimErr = errDatabase

		_, err := f.payments.ReconcileDue(t.Context())

		require.ErrorIs(t, err, errDatabase)
	})

	t.Run("RF-04 stops when the service is shutting down", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		f.charged(t, "os-1")
		f.now = f.now.Add(time.Minute)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		done, err := f.payments.ReconcileDue(ctx)

		require.NoError(t, err)
		assert.Zero(t, done)
		assert.Zero(t, f.countCalls("get"))
	})
}

func TestNotify(t *testing.T) {
	t.Parallel()

	t.Run("RF-03 the notice only brings the check forward and wakes the routine", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.becomes(payment.ChargePaid)

		require.NoError(t, f.payments.Notify(t.Context(), "ORD-1"))

		assert.Equal(t, payment.StatusPending, f.storedPayment(t, view.ID).Status(), "the notice does not approve")
		assert.Zero(t, f.countCalls("get"), "nor calls Mercado Pago")
		assert.Equal(t, 1, f.wakes)
		f.reconcileAfter(t, 0)
		assert.Equal(t, payment.StatusApproved, f.storedPayment(t, view.ID).Status())
	})

	t.Run("RF-03 a repeated notice changes nothing and leaves the schedule empty", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.paid(t, "os-1")
		approvedAt := f.storedPayment(t, view.ID).ApprovedAt()

		require.NoError(t, f.payments.Notify(t.Context(), "ORD-1"))
		f.reconcileAfter(t, time.Second)

		got := f.storedPayment(t, view.ID)
		assert.Equal(t, payment.StatusApproved, got.Status())
		assert.Equal(t, approvedAt, got.ApprovedAt())
		assert.True(t, got.NextCheckAt().IsZero())
	})

	t.Run("RF-03 a notice about an older state does not undo the approval", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.paid(t, "os-1")
		f.gateway.becomes(payment.ChargeWaiting)

		require.NoError(t, f.payments.Notify(t.Context(), "ORD-1"))
		f.reconcileAfter(t, 0)

		assert.Equal(t, payment.StatusApproved, f.storedPayment(t, view.ID).Status())
	})

	t.Run("RF-03 an unknown charge is accepted without waking the routine", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)

		require.NoError(t, f.payments.Notify(t.Context(), "ORD-unknown"))
		assert.Zero(t, f.wakes)
	})

	t.Run("RF-03 a database failure is returned, so Mercado Pago tries again", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		f.store.scheduleErr = errDatabase

		require.ErrorIs(t, f.payments.Notify(t.Context(), "ORD-1"), errDatabase)
	})
}

func TestUndo(t *testing.T) {
	t.Parallel()

	t.Run("RF-06 an open charge is canceled", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		assert.Zero(t, f.countCalls("cancel"), "RF-07 canceling the service order does not call the gateway")
		assert.Equal(t, 1, f.wakes)
		hidden, err := f.payments.Get(t.Context(), owner, view.ID)
		require.NoError(t, err)
		assert.Empty(t, hidden.QRCode, "RF-02 there is nothing left to pay")
		f.reconcileAfter(t, 0)

		got := f.storedPayment(t, view.ID)
		assert.Equal(t, payment.StatusFailed, got.Status())
		assert.Equal(t, payment.ReasonCanceled, got.FailureReason())
	})

	t.Run("RF-06 a paid charge is refunded only once, even canceling twice", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.paid(t, "os-1")

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		assert.Contains(t, f.log.String(), `"msg":"payment_refund_requested"`)
		f.reconcileAfter(t, 0)
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		f.reconcileAfter(t, time.Hour)

		assert.Equal(t, payment.StatusRefunded, f.storedPayment(t, view.ID).Status())
		assert.Equal(t, 1, f.refunds())
		assert.Equal(t, budget.StatusCanceled, f.repo.stored(t, view.BudgetID).StoredStatus())
	})

	t.Run("RF-06 a charge paid just before the cancellation is refunded", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.becomes(payment.ChargePaid)

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		f.reconcileAfter(t, 0)

		assert.Equal(t, payment.StatusRefunded, f.storedPayment(t, view.ID).Status())
		assert.Equal(t, 1, f.refunds())
	})

	t.Run("RF-06 a charge whose response was lost is found and canceled", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.loseResponse, f.gateway.hideFromSearch = true, true
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		f.reconcileAfter(t, 0)
		f.gateway.hideFromSearch = false
		f.reconcileAfter(t, time.Minute)

		got, err := f.store.FindByBudget(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, "ORD-1", got.ChargeID())
		assert.Equal(t, payment.StatusFailed, got.Status())
		assert.Equal(t, payment.ChargeCanceled, f.gateway.charges[0].Status)
	})

	t.Run("RF-06 a charge that was never created fails as canceled after five minutes", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.createErr = port.ErrGatewayUnavailable
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		for range 6 {
			f.reconcileAfter(t, time.Minute)
		}

		got, err := f.store.FindByBudget(t.Context(), b.ID())
		require.NoError(t, err)
		assert.Equal(t, payment.StatusFailed, got.Status())
		assert.Equal(t, payment.ReasonCanceled, got.FailureReason())
	})

	t.Run("RF-06 RF-07 the cancellation works with the gateway down and finishes later", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.cancelErr = port.ErrGatewayUnavailable

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))
		assert.Zero(t, f.reconcileAfter(t, 0))
		assert.Equal(t, payment.StatusPending, f.storedPayment(t, view.ID).Status())
		f.gateway.cancelErr = nil
		f.reconcileAfter(t, time.Minute)

		assert.Equal(t, payment.StatusFailed, f.storedPayment(t, view.ID).Status())
	})

	t.Run("RF-06 a notice during the cancellation makes it try again", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		calls := 0
		f.store.beforeUpdate = func() {
			if calls++; calls == 1 {
				require.NoError(t, f.store.Schedule(t.Context(), "ORD-1", f.now))
			}
		}

		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		assert.True(t, f.storedPayment(t, view.ID).UndoRequested())
		assert.Equal(t, budget.StatusCanceled, f.repo.stored(t, view.BudgetID).StoredStatus())
	})

	t.Run("RF-06 a database failure undoes the whole cancellation", func(t *testing.T) {
		t.Parallel()

		for name, breaks := range map[string]func(*paymentFixture){
			"list": func(f *paymentFixture) { f.store.listErr = errDatabase },
			"save": func(f *paymentFixture) { f.store.updateErr = errDatabase },
		} {
			f := newPaymentFixture(t)
			view := f.charged(t, "os-1")
			breaks(f)

			require.ErrorIs(t, f.svc.Cancel(t.Context(), "os-1"), errDatabase, name)
			assert.Equal(t, budget.StatusApproved, f.repo.stored(t, view.BudgetID).StoredStatus(), name)
			assert.Zero(t, f.wakes, name)
		}
	})
}

func TestRefund(t *testing.T) {
	t.Parallel()

	refunding := func(t *testing.T) (*paymentFixture, uuid.UUID) {
		t.Helper()
		f := newPaymentFixture(t)
		view := f.paid(t, "os-1")
		require.NoError(t, f.svc.Cancel(t.Context(), "os-1"))

		return f, view.ID
	}

	t.Run("RF-07 a temporary failure is tried again with another key", func(t *testing.T) {
		t.Parallel()

		f, id := refunding(t)
		f.gateway.refundErr = port.ErrGatewayUnavailable
		f.reconcileAfter(t, 0)
		require.Equal(t, payment.StatusRefundPending, f.storedPayment(t, id).Status())
		assert.Contains(t, f.log.String(), `"msg":"payment_refund_attempt_failed"`)
		f.gateway.refundErr = nil
		f.reconcileAfter(t, time.Minute)

		assert.Equal(t, payment.StatusRefunded, f.storedPayment(t, id).Status())
		assert.Equal(t, 1, f.countCalls(fmt.Sprintf("refund refund-%s-1", id)))
		assert.Equal(t, 1, f.countCalls(fmt.Sprintf("refund refund-%s-2", id)))
	})

	// Qualquer motivo conta: nenhum estorno fica pendente para sempre.
	for name, breaks := range map[string]func(*fakePaymentGateway){
		"the refund is unavailable": func(g *fakePaymentGateway) { g.refundErr = port.ErrGatewayUnavailable },
		"the refund is rejected":    func(g *fakePaymentGateway) { g.refundErr = port.ErrChargeRejected },
		"the refund conflicts":      func(g *fakePaymentGateway) { g.refundErr = port.ErrChargeConflict },
		"the charge cannot be read": func(g *fakePaymentGateway) { g.getErr = port.ErrGatewayUnavailable },
		"the charge is not paid":    func(g *fakePaymentGateway) { g.becomes(payment.ChargeUnknown) },
	} {
		t.Run("RF-07 stops at the limit when "+name, func(t *testing.T) {
			t.Parallel()

			f, id := refunding(t)
			breaks(f.gateway)

			for range maxRefundAttempts {
				require.Equal(t, payment.StatusRefundPending, f.storedPayment(t, id).Status())
				f.reconcileAfter(t, time.Hour)
			}

			got := f.storedPayment(t, id)
			assert.Equal(t, payment.StatusRefundFailed, got.Status())
			assert.Equal(t, maxRefundAttempts, got.RefundAttempts())
			assert.Equal(t, 1, strings.Count(f.log.String(), `"level":"ERROR","msg":"payment_refund_failed"`))
			assert.Contains(t, f.log.String(), `"status":"REFUND_FAILED","charge_id":"ORD-1"`, "who refunds by hand needs the order")
			calls := len(f.gateway.calls)
			assert.Zero(t, f.reconcileAfter(t, 24*time.Hour), "Billing stops trying")
			assert.Len(t, f.gateway.calls, calls)
		})
	}

	t.Run("RF-07 notices do not spend the attempts", func(t *testing.T) {
		t.Parallel()

		f, id := refunding(t)
		f.gateway.refundErr = port.ErrGatewayUnavailable
		f.reconcileAfter(t, 0)

		for range 2 * maxRefundAttempts {
			require.NoError(t, f.payments.Notify(t.Context(), "ORD-1"))
			assert.Zero(t, f.reconcileAfter(t, time.Second))
		}

		assert.Equal(t, 1, f.storedPayment(t, id).RefundAttempts())
	})

	t.Run("RF-07 the notice of a manual refund closes the failed one", func(t *testing.T) {
		t.Parallel()

		f, id := refunding(t)
		f.gateway.refundErr = port.ErrChargeRejected
		for range maxRefundAttempts {
			f.reconcileAfter(t, time.Hour)
		}
		f.gateway.becomes(payment.ChargeRefunded)

		require.NoError(t, f.payments.Notify(t.Context(), "ORD-1"))
		f.reconcileAfter(t, 0)

		assert.Equal(t, payment.StatusRefunded, f.storedPayment(t, id).Status())
	})

	t.Run("RF-07 an accepted refund that cannot be confirmed is confirmed later, with one refund", func(t *testing.T) {
		t.Parallel()

		f, id := refunding(t)
		gets := 0
		f.gateway.beforeGet = func() {
			gets++
			f.gateway.getErr = nil
			if gets == 2 {
				f.gateway.getErr = port.ErrGatewayUnavailable
			}
		}
		f.reconcileAfter(t, 0)
		require.Equal(t, payment.StatusRefundPending, f.storedPayment(t, id).Status())
		f.reconcileAfter(t, time.Minute)

		assert.Equal(t, payment.StatusRefunded, f.storedPayment(t, id).Status())
		assert.Equal(t, 1, f.refunds())
	})

	t.Run("RF-07 shutting down does not count as a failed attempt", func(t *testing.T) {
		t.Parallel()

		f, id := refunding(t)
		ctx, cancel := context.WithCancel(t.Context())
		f.gateway.beforeGet = cancel
		f.gateway.getErr = context.Canceled

		_, err := f.payments.ReconcileDue(ctx)

		require.NoError(t, err)
		assert.Zero(t, f.storedPayment(t, id).RefundAttempts())
	})
}

func TestReconcile(t *testing.T) {
	t.Parallel()

	t.Run("RF-08 checks now and returns the result", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.becomes(payment.ChargePaid)

		got, err := f.payments.Reconcile(t.Context(), view.ID)

		require.NoError(t, err)
		assert.Equal(t, payment.StatusApproved, got.Status)
	})

	t.Run("RNF-04 discards a result that may be old and checks again", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		gets := 0
		f.gateway.beforeGet = func() {
			if gets++; gets == 1 {
				require.NoError(t, f.store.Schedule(t.Context(), "ORD-1", f.now))
			}
		}

		_, err := f.payments.Reconcile(t.Context(), view.ID)

		require.NoError(t, err)
		assert.Equal(t, 2, gets)
	})

	t.Run("RNF-04 gives up when the payment changes every time", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.beforeGet = func() { require.NoError(t, f.store.Schedule(t.Context(), "ORD-1", f.now)) }

		_, err := f.payments.Reconcile(t.Context(), view.ID)

		require.ErrorIs(t, err, payment.ErrConflict)
	})

	t.Run("RF-08 an unknown payment or one without a charge is not found", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		b := f.approved(t, "os-1")
		f.gateway.createErr = port.ErrGatewayUnavailable
		_, _, err := f.payments.Create(t.Context(), owner, b.ID(), f.email)
		require.Error(t, err)
		p, err := f.store.FindByBudget(t.Context(), b.ID())
		require.NoError(t, err)

		_, err = f.payments.Reconcile(t.Context(), p.ID())
		require.ErrorIs(t, err, payment.ErrNotFound)
		_, err = f.payments.Reconcile(t.Context(), f.nextID())
		require.ErrorIs(t, err, payment.ErrNotFound)
	})

	t.Run("RF-05 a failure to cancel the budget undoes the payment change", func(t *testing.T) {
		t.Parallel()

		f := newPaymentFixture(t)
		view := f.charged(t, "os-1")
		f.gateway.becomes(payment.ChargeExpired)
		f.repo.updateErr = errDatabase

		_, err := f.payments.Reconcile(t.Context(), view.ID)

		require.ErrorIs(t, err, errDatabase)
		assert.Equal(t, payment.StatusPending, f.storedPayment(t, view.ID).Status())
	})
}
