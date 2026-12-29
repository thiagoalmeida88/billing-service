//go:build integration

package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const checkViolation = "23514"

// insertedBudget grava um orçamento novo numa OS própria.
func insertedBudget(t *testing.T) *budget.Budget {
	t.Helper()

	b := newBudget(t, newServiceOrderID(t), 1)
	insert(t, postgres.NewBudgetStore(sharedPool), b)

	return b
}

// paymentParams são os dados de um pagamento de b que acabou de receber a cobrança.
func paymentParams(b *budget.Budget) payment.RehydrateParams {
	return payment.RehydrateParams{
		ID: uuid.NewV7(), BudgetID: b.ID(), ServiceOrderID: b.ServiceOrderID(), CustomerID: b.CustomerID(),
		Amount: b.Total(), Status: payment.StatusPending, ChargeID: "ORD-" + uuid.NewV7().String(), ChargeAttempt: 1,
		QRCode: "copia-e-cola", QRCodeBase64: "aW1hZ2Vt", TicketURL: "https://mp.example/t",
		ExpiresAt: created.Add(30 * time.Minute), CreatedAt: created, Version: 1,
	}
}

func inTx(t *testing.T, serviceOrderID string, fn func(port.ServiceOrderTx) error) error {
	t.Helper()

	return postgres.NewBudgetStore(sharedPool).WithServiceOrder(t.Context(), serviceOrderID, fn)
}

func insertPayment(t *testing.T, params payment.RehydrateParams) (*payment.Payment, error) {
	t.Helper()

	p := payment.Rehydrate(params)
	err := inTx(t, params.ServiceOrderID, func(tx port.ServiceOrderTx) error { return tx.InsertPayment(t.Context(), p) })

	return p, err
}

func TestPaymentStoreRoundTrip(t *testing.T) {
	t.Parallel()

	at := func(minutes int) time.Time { return created.Add(time.Duration(minutes) * time.Minute) }
	tests := []struct {
		name   string
		change func(*payment.RehydrateParams)
	}{
		{name: "RF-01 waiting without a charge", change: func(p *payment.RehydrateParams) {
			p.ChargeID, p.QRCode, p.QRCodeBase64, p.TicketURL, p.ExpiresAt, p.ChargeAttempt = "", "", "", "", time.Time{}, 3
		}},
		{name: "RF-01 waiting with a charge", change: func(p *payment.RehydrateParams) { p.NextCheckAt = at(60 * 24 * 365) }},
		{name: "RF-03 approved", change: func(p *payment.RehydrateParams) { p.Status, p.ApprovedAt = payment.StatusApproved, at(1) }},
		{name: "RF-05 failed", change: func(p *payment.RehydrateParams) {
			p.Status, p.FailureReason, p.FailedAt = payment.StatusFailed, payment.ReasonExpired, at(2)
		}},
		{name: "RF-06 refund pending after failing", change: func(p *payment.RehydrateParams) {
			p.Status, p.FailureReason, p.FailedAt = payment.StatusRefundPending, payment.ReasonCanceled, at(2)
			p.ApprovedAt, p.UndoRequestedAt, p.RefundAttempts = at(3), at(1), 4
		}},
		{name: "RF-07 refund failed", change: func(p *payment.RehydrateParams) {
			p.Status, p.ApprovedAt, p.RefundAttempts = payment.StatusRefundFailed, at(1), 10
		}},
		{name: "RF-07 refunded", change: func(p *payment.RehydrateParams) {
			p.Status, p.ApprovedAt, p.RefundedAt = payment.StatusRefunded, at(1), at(2)
		}},
		{name: "RN-05 refunded after failing", change: func(p *payment.RehydrateParams) {
			p.Status, p.FailureReason, p.FailedAt = payment.StatusRefunded, payment.ReasonExpired, at(2)
			p.ApprovedAt, p.RefundedAt = at(3), at(4)
		}},
		{name: "RNF-01 the largest amount in cents", change: func(p *payment.RehydrateParams) { p.Amount = money.Cents(1<<63 - 1) }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			store := postgres.NewPaymentStore(sharedPool)
			params := paymentParams(insertedBudget(t))
			tc.change(&params)
			want, err := insertPayment(t, params)
			require.NoError(t, err)

			byID, err := store.FindByID(t.Context(), params.ID)
			require.NoError(t, err)
			byBudget, err := store.FindByBudget(t.Context(), params.BudgetID)
			require.NoError(t, err)

			assert.Equal(t, want, byID)
			assert.Equal(t, want, byBudget)
		})
	}
}

func TestPaymentStoreNotFound(t *testing.T) {
	t.Parallel()

	store := postgres.NewPaymentStore(sharedPool)

	_, err := store.FindByID(t.Context(), uuid.NewV7())
	require.ErrorIs(t, err, payment.ErrNotFound, "RF-02")
	_, err = store.FindByBudget(t.Context(), uuid.NewV7())
	require.ErrorIs(t, err, payment.ErrNotFound, "RF-02")
	require.ErrorIs(t, store.Schedule(t.Context(), "ORD-unknown", created), payment.ErrNotFound, "RF-03")
}

func TestPaymentStoreConstraints(t *testing.T) {
	t.Parallel()

	t.Run("RN-02 a budget has only one payment", func(t *testing.T) {
		t.Parallel()

		b := insertedBudget(t)
		_, err := insertPayment(t, paymentParams(b))
		require.NoError(t, err)

		_, err = insertPayment(t, paymentParams(b))

		require.ErrorIs(t, err, payment.ErrConflict)
	})

	t.Run("RN-02 a charge belongs to only one payment", func(t *testing.T) {
		t.Parallel()

		first, second := paymentParams(insertedBudget(t)), paymentParams(insertedBudget(t))
		second.ChargeID = first.ChargeID
		_, err := insertPayment(t, first)
		require.NoError(t, err)

		_, err = insertPayment(t, second)

		require.ErrorIs(t, err, payment.ErrConflict)
	})

	tests := []struct {
		name   string
		change func(*payment.RehydrateParams)
	}{
		{name: "RNF-01 amount 0", change: func(p *payment.RehydrateParams) { p.Amount = 0 }},
		{name: "RN-01 unknown status", change: func(p *payment.RehydrateParams) { p.Status = "PAID" }},
		{name: "RF-05 failed without a date", change: func(p *payment.RehydrateParams) { p.Status = payment.StatusFailed }},
		{name: "RF-05 a reason without a date", change: func(p *payment.RehydrateParams) { p.FailureReason = payment.ReasonExpired }},
		{name: "RF-05 unknown reason", change: func(p *payment.RehydrateParams) {
			p.Status, p.FailedAt, p.FailureReason = payment.StatusFailed, created, "OTHER"
		}},
		{name: "RF-03 approved without a date", change: func(p *payment.RehydrateParams) { p.Status = payment.StatusApproved }},
		{name: "RF-07 refunded without a date", change: func(p *payment.RehydrateParams) {
			p.Status, p.ApprovedAt = payment.StatusRefunded, created
		}},
		{name: "RF-01 a charge without a due date", change: func(p *payment.RehydrateParams) { p.ExpiresAt = time.Time{} }},
		{name: "RF-03 approved without a charge", change: func(p *payment.RehydrateParams) {
			p.Status, p.ApprovedAt, p.ChargeID, p.ExpiresAt = payment.StatusApproved, created, "", time.Time{}
		}},
		{name: "RF-06 refund pending without a payment date", change: func(p *payment.RehydrateParams) {
			p.Status = payment.StatusRefundPending
		}},
		{name: "RF-07 refund failed without a payment date", change: func(p *payment.RehydrateParams) {
			p.Status = payment.StatusRefundFailed
		}},
		{name: "RF-07 negative refund attempts", change: func(p *payment.RehydrateParams) { p.RefundAttempts = -1 }},
		{name: "RF-01 attempt 0", change: func(p *payment.RehydrateParams) { p.ChargeAttempt = 0 }},
	}
	for _, tc := range tests {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			t.Parallel()

			params := paymentParams(insertedBudget(t))
			tc.change(&params)

			_, err := insertPayment(t, params)

			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, checkViolation, pgErr.Code)
		})
	}

	t.Run("RNF-02 there is no column for the payer email", func(t *testing.T) {
		t.Parallel()

		var columns int
		require.NoError(t, sharedPool.QueryRow(t.Context(),
			`SELECT count(*) FROM information_schema.columns
			 WHERE table_name = 'payments' AND (column_name LIKE '%mail%' OR column_name LIKE '%payer%')`).Scan(&columns))
		assert.Zero(t, columns)
	})
}

func TestPaymentStoreUpdate(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 RNF-04 saves the change and advances the version", func(t *testing.T) {
		t.Parallel()

		params := paymentParams(insertedBudget(t))
		p, err := insertPayment(t, params)
		require.NoError(t, err)
		now := created.Add(time.Minute)
		charge := payment.Charge{ID: params.ChargeID, Status: payment.ChargePaid, PaidCents: params.Amount}
		require.Equal(t, payment.Approved, p.Observe(charge, now))

		update := func(tx port.ServiceOrderTx) error { return tx.UpdatePayment(t.Context(), p) }
		require.NoError(t, inTx(t, params.ServiceOrderID, update))

		got, err := postgres.NewPaymentStore(sharedPool).FindByID(t.Context(), params.ID)
		require.NoError(t, err)
		assert.Equal(t, payment.StatusApproved, got.Status())
		assert.Equal(t, now, got.ApprovedAt())
		assert.Equal(t, 2, got.Version())
		require.ErrorIs(t, inTx(t, params.ServiceOrderID, update), payment.ErrConflict, "the version read is gone")
	})

	t.Run("RF-01 RF-07 saves every field that changes, and clears the schedule", func(t *testing.T) {
		t.Parallel()

		at := func(minutes int) time.Time { return created.Add(time.Duration(minutes) * time.Minute) }
		inserted := paymentParams(insertedBudget(t))
		full := inserted
		inserted.ChargeID, inserted.QRCode, inserted.QRCodeBase64, inserted.TicketURL = "", "", "", ""
		inserted.ExpiresAt, inserted.NextCheckAt = time.Time{}, at(1)
		_, err := insertPayment(t, inserted)
		require.NoError(t, err)

		full.Status, full.FailureReason = payment.StatusRefunded, payment.ReasonExpired
		full.ChargeAttempt, full.RefundAttempts, full.ExpiresAt = 2, 3, at(30)
		full.UndoRequestedAt, full.FailedAt, full.ApprovedAt, full.RefundedAt = at(4), at(5), at(6), at(7)
		full.NextCheckAt = time.Time{}
		require.NoError(t, inTx(t, full.ServiceOrderID, func(tx port.ServiceOrderTx) error {
			return tx.UpdatePayment(t.Context(), payment.Rehydrate(full))
		}))

		got, err := postgres.NewPaymentStore(sharedPool).FindByID(t.Context(), full.ID)
		require.NoError(t, err)
		full.Version = 2
		assert.Equal(t, payment.Rehydrate(full), got)
	})

	t.Run("RF-05 RF-06 the payment and the budget are saved together or not at all", func(t *testing.T) {
		t.Parallel()

		b := insertedBudget(t)
		params := paymentParams(b)
		p, err := insertPayment(t, params)
		require.NoError(t, err)
		failure := errors.New("stop")

		err = inTx(t, b.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
			require.True(t, p.RequestUndo(created))
			require.NoError(t, tx.UpdatePayment(t.Context(), p))
			require.True(t, b.Cancel(created))
			require.NoError(t, tx.Update(t.Context(), b))

			return failure
		})

		require.ErrorIs(t, err, failure)
		storedPayment, err := postgres.NewPaymentStore(sharedPool).FindByID(t.Context(), params.ID)
		require.NoError(t, err)
		storedBudget, err := postgres.NewBudgetStore(sharedPool).FindByID(t.Context(), b.ID())
		require.NoError(t, err)
		assert.False(t, storedPayment.UndoRequested())
		assert.Equal(t, budget.StatusPendingApproval, storedBudget.StoredStatus())
	})
}

func TestPaymentStoreScheduleOfAPendingRefund(t *testing.T) {
	t.Parallel()

	params := paymentParams(insertedBudget(t))
	params.Status, params.ApprovedAt = payment.StatusRefundPending, created
	params.NextCheckAt = created.Add(365 * 24 * time.Hour)
	want, err := insertPayment(t, params)
	require.NoError(t, err)
	store := postgres.NewPaymentStore(sharedPool)

	require.NoError(t, store.Schedule(t.Context(), params.ChargeID, created))

	got, err := store.FindByID(t.Context(), params.ID)
	require.NoError(t, err)
	assert.Equal(t, want, got, "RF-07 a notice does not spend a refund attempt")
}

func TestServiceOrderTxPayments(t *testing.T) {
	t.Parallel()

	t.Run("RF-06 lists the payments of every revision of this service order only", func(t *testing.T) {
		t.Parallel()

		store := postgres.NewBudgetStore(sharedPool)
		first := insertedBudget(t)
		require.NoError(t, first.Supersede(created))
		require.NoError(t, store.Update(t.Context(), first))
		second := newBudget(t, first.ServiceOrderID(), 2)
		insert(t, store, second)
		firstParams, secondParams := paymentParams(first), paymentParams(second)
		secondParams.CreatedAt = created.Add(time.Minute)
		for _, params := range []payment.RehydrateParams{secondParams, firstParams, paymentParams(insertedBudget(t))} {
			_, err := insertPayment(t, params)
			require.NoError(t, err)
		}

		var ids []uuid.UUID
		require.NoError(t, inTx(t, first.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
			payments, err := tx.ListPayments(t.Context())
			for _, p := range payments {
				ids = append(ids, p.ID())
			}

			return err
		}))

		assert.Equal(t, []uuid.UUID{firstParams.ID, secondParams.ID}, ids)
	})

	t.Run("RF-01 finds the budget and the payment, even of a superseded revision", func(t *testing.T) {
		t.Parallel()

		b := insertedBudget(t)
		require.NoError(t, b.Supersede(created))
		require.NoError(t, postgres.NewBudgetStore(sharedPool).Update(t.Context(), b))
		params := paymentParams(b)
		_, err := insertPayment(t, params)
		require.NoError(t, err)

		require.NoError(t, inTx(t, b.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
			gotBudget, err := tx.FindBudget(t.Context(), b.ID())
			require.NoError(t, err)
			assert.Equal(t, b.ID(), gotBudget.ID())
			assert.Len(t, gotBudget.Items(), 2)
			gotPayment, err := tx.FindPayment(t.Context(), b.ID())
			require.NoError(t, err)
			assert.Equal(t, params.ID, gotPayment.ID())

			return nil
		}))
	})

	t.Run("RNF-04 refuses the data of another service order", func(t *testing.T) {
		t.Parallel()

		mine, foreign := insertedBudget(t), insertedBudget(t)
		params := paymentParams(foreign)
		p, err := insertPayment(t, params)
		require.NoError(t, err)

		require.NoError(t, inTx(t, mine.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
			_, err := tx.FindBudget(t.Context(), foreign.ID())
			require.ErrorIs(t, err, budget.ErrNotFound)
			_, err = tx.FindBudget(t.Context(), uuid.NewV7())
			require.ErrorIs(t, err, budget.ErrNotFound)
			_, err = tx.FindPayment(t.Context(), mine.ID())
			require.ErrorIs(t, err, payment.ErrNotFound)
			_, err = tx.FindPayment(t.Context(), foreign.ID())
			require.ErrorContains(t, err, "not to the locked")
			require.ErrorContains(t, tx.InsertPayment(t.Context(), p), "not to the locked")
			require.ErrorContains(t, tx.UpdatePayment(t.Context(), p), "not to the locked")

			return nil
		}))
	})
}

// A agenda é global: ClaimDue enxerga os pagamentos de todos os testes. Por isso estes casos
// usam datas próprias, muito anteriores às dos outros, e não rodam em paralelo entre si.
func TestPaymentStoreClaimDue(t *testing.T) {
	past := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	store := postgres.NewPaymentStore(sharedPool)
	scheduled := func(t *testing.T, at time.Time) payment.RehydrateParams {
		t.Helper()
		params := paymentParams(insertedBudget(t))
		params.NextCheckAt = at
		_, err := insertPayment(t, params)
		require.NoError(t, err)

		return params
	}

	t.Run("RF-04 claims the oldest and leaves it out until the lease ends", func(t *testing.T) {
		newer, older := scheduled(t, past.Add(time.Second)), scheduled(t, past)
		lease := past.Add(time.Minute)

		id, ok, err := store.ClaimDue(t.Context(), past.Add(time.Second), lease)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, older.ID, id)
		id, ok, err = store.ClaimDue(t.Context(), past.Add(time.Second), lease.Add(time.Second))
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, newer.ID, id)
		_, ok, err = store.ClaimDue(t.Context(), past.Add(time.Second), lease)
		require.NoError(t, err)
		assert.False(t, ok, "both are reserved")

		id, ok, err = store.ClaimDue(t.Context(), lease, created.Add(time.Hour*24*365))
		require.NoError(t, err)
		require.True(t, ok, "the lease ended, as when the process dies")
		assert.Equal(t, older.ID, id)
		claimed, err := store.FindByID(t.Context(), older.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, claimed.Version(), "claiming does not change the version")
		_, _, err = store.ClaimDue(t.Context(), lease.Add(time.Second), created.Add(time.Hour*24*365))
		require.NoError(t, err)
	})

	t.Run("RNF-04 concurrent routines never claim the same payment", func(t *testing.T) {
		const total = 20
		want := make([]uuid.UUID, 0, total)
		for range total {
			want = append(want, scheduled(t, past).ID)
		}

		var (
			mu     sync.Mutex
			got    []uuid.UUID
			errs   []error
			group  sync.WaitGroup
			leased = created.Add(time.Hour * 24 * 365)
		)
		for range 4 {
			group.Go(func() {
				for {
					id, ok, err := store.ClaimDue(t.Context(), past, leased)
					mu.Lock()
					if err != nil {
						errs = append(errs, err)
					}
					if ok {
						got = append(got, id)
					}
					mu.Unlock()
					if err != nil || !ok {
						return
					}
				}
			})
		}
		group.Wait()

		require.Empty(t, errs)
		assert.ElementsMatch(t, want, got)
	})

	t.Run("RF-03 RNF-04 a notice during the check discards its result and is not lost", func(t *testing.T) {
		params := scheduled(t, past)
		_, ok, err := store.ClaimDue(t.Context(), past, past.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		checking, err := store.FindByID(t.Context(), params.ID)
		require.NoError(t, err)

		require.NoError(t, store.Schedule(t.Context(), params.ChargeID, past.Add(time.Second)))

		checking.Observe(payment.Charge{ID: params.ChargeID, Status: payment.ChargeWaiting}, past)
		err = inTx(t, params.ServiceOrderID, func(tx port.ServiceOrderTx) error { return tx.UpdatePayment(t.Context(), checking) })
		require.ErrorIs(t, err, payment.ErrConflict)
		id, ok, err := store.ClaimDue(t.Context(), past.Add(time.Second), created.Add(time.Hour*24*365))
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, params.ID, id)
	})
}
