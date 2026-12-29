//go:build integration

package bootstrap_test

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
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
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
	"github.com/thiagoalmeida88/billing-service/internal/port"
	"github.com/thiagoalmeida88/billing-service/internal/service"
)

// countingGateway guarda o estado de cada cobrança e conta os estornos que saíram de verdade.
type countingGateway struct {
	port.PaymentGateway // FindCharge não é usado aqui

	mu      sync.Mutex
	charges map[string]*payment.Charge
	refunds map[string]int
	keys    map[string]bool // chaves de todo pedido de estorno, aceito ou não
}

func (g *countingGateway) CreateCharge(_ context.Context, in port.NewCharge) (payment.Charge, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := &payment.Charge{
		ID: "ORD-" + in.Reference, Status: payment.ChargeWaiting, ExpiresAt: time.Now().Add(30 * time.Minute),
	}
	g.charges[c.ID] = c

	return *c, nil
}

func (g *countingGateway) GetCharge(_ context.Context, id string) (payment.Charge, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return *g.charges[id], nil
}

func (g *countingGateway) CancelCharge(_ context.Context, id, _ string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.charges[id].Status != payment.ChargeWaiting {
		return port.ErrChargeConflict
	}
	g.charges[id].Status = payment.ChargeCanceled

	return nil
}

func (g *countingGateway) RefundCharge(_ context.Context, id, key string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.keys[key] {
		return nil
	}
	g.keys[key] = true
	if g.charges[id].Status != payment.ChargePaid {
		return port.ErrChargeConflict
	}
	g.charges[id].Status = payment.ChargeRefunded
	g.refunds[id]++

	return nil
}

// O cliente paga no mesmo instante em que a OS é cancelada, com duas rotinas conferindo. O
// lock da OS e a versão têm de levar todos os casos a um estorno só.
func TestCancelWhileConfirming(t *testing.T) {
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	databaseURL, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)
	m, err := database.NewMigrator(db.Migrations, databaseURL)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	require.NoError(t, m.Close())
	pool, err := pgxpool.New(t.Context(), databaseURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	gateway := &countingGateway{charges: map[string]*payment.Charge{}, refunds: map[string]int{}, keys: map[string]bool{}}
	budgetStore, paymentStore := postgres.NewBudgetStore(pool), postgres.NewPaymentStore(pool)
	log := slog.New(slog.DiscardHandler)
	var ahead atomic.Int64
	now := func() time.Time { return time.Now().Add(time.Duration(ahead.Load())).UTC().Truncate(time.Microsecond) }
	budgets := service.NewBudgets(budgetStore, budgetStore, now, uuid.NewV7, time.Hour, func() {}, log)
	payments := service.NewPayments(service.PaymentsDeps{
		Budgets: budgetStore, Payments: paymentStore, UoW: budgetStore, Gateway: gateway, Now: now, NewID: uuid.NewV7,
		Log: log, Wake: func() {}, MaxRefundAttempts: 10,
	})
	customer := port.Actor{Subject: "customer-1", Kind: port.ActorCustomer}
	email, err := payment.NewEmail("pagador@example.com")
	require.NoError(t, err)

	for i := range 20 {
		t.Run(fmt.Sprintf("RF-06 RNF-04 one refund, round %d", i+1), func(t *testing.T) {
			serviceOrderID := fmt.Sprintf("os-%d", i)
			b, _, err := budgets.Price(t.Context(), port.PricedServiceOrder{
				ServiceOrderID: serviceOrderID, CustomerID: customer.Subject, Revision: 1,
				Items: []budget.ItemParams{
					{Type: budget.ItemService, ReferenceID: "svc-1", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: 15000},
				},
			})
			require.NoError(t, err)
			_, err = budgets.Approve(t.Context(), customer, b.ID)
			require.NoError(t, err)
			view, _, err := payments.Create(t.Context(), customer, b.ID, email)
			require.NoError(t, err)
			chargeID := "ORD-" + view.ID.String() + "-1"

			gateway.mu.Lock()
			gateway.charges[chargeID].Status, gateway.charges[chargeID].PaidCents = payment.ChargePaid, view.AmountCents
			gateway.mu.Unlock()
			require.NoError(t, payments.Notify(t.Context(), chargeID))

			var group sync.WaitGroup
			group.Go(func() { assert.NoError(t, budgets.Cancel(t.Context(), serviceOrderID)) })
			for range 2 {
				group.Go(func() {
					_, err := payments.ReconcileDue(t.Context())
					assert.NoError(t, err)
				})
			}
			group.Wait()

			// O que a disputa descartou volta pela agenda. O relógio adianta para não esperar.
			for range 3 {
				ahead.Add(int64(2 * time.Minute))
				_, err := payments.ReconcileDue(t.Context())
				require.NoError(t, err)
			}

			got, err := paymentStore.FindByID(t.Context(), view.ID)
			require.NoError(t, err)
			assert.Equal(t, payment.StatusRefunded, got.Status())
			assert.Equal(t, 1, gateway.refunds[chargeID])
			assert.Len(t, gateway.keys, i+1, "only one refund was requested in this round")
		})
	}
}
