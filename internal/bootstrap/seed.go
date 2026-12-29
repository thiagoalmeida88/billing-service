package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
	"github.com/thiagoalmeida88/billing-service/internal/platform/logger"
	"github.com/thiagoalmeida88/billing-service/internal/port"
	"github.com/thiagoalmeida88/billing-service/internal/service"
)

// IDs fictícios e legíveis, para quem testa saber o que consultar. O cliente é o mesmo em
// todos os exemplos: o token dele tem sub = seed-customer-1.
const (
	seedCustomerID = "seed-customer-1"

	seedPending  = "seed-os-pending"
	seedApproved = "seed-os-approved"
	seedRejected = "seed-os-rejected"
	seedExpired  = "seed-os-expired"
	seedCanceled = "seed-os-canceled"
	// seedRevised tem duas revisões: a 1, recusada, e a 2, aguardando aprovação.
	seedRevised = "seed-os-revised"
)

// budgetCases são os casos de uso de que o seed precisa.
type budgetCases interface {
	port.ServiceOrderEvents
	port.BudgetDecisions
	port.BudgetQueries
}

// seed carrega um orçamento em cada estado pelos casos de uso, sem SQL por fora (RF-08).
// Rodar de novo não duplica nada: cada passo é idempotente.
func seed(ctx context.Context) error {
	cfg, err := config.LoadSeed()
	if err != nil {
		return err
	}

	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	log := logger.New(os.Stdout, slog.LevelInfo)
	store := postgres.NewBudgetStore(pool)
	current := service.NewBudgets(store, store, clock, uuid.NewV7, cfg.BudgetValidity, func() {}, log)
	// O expirado nasce com o relógio atrasado além da validade: é o mesmo que esperar o
	// prazo passar, sem gravar o estado no banco por fora.
	pastClock := func() time.Time { return clock().Add(-cfg.BudgetValidity - time.Minute) }
	past := service.NewBudgets(store, store, pastClock, uuid.NewV7, cfg.BudgetValidity, func() {}, log)

	return seedBudgets(ctx, current, past, log)
}

// seedBudgets cria os exemplos com cases e o expirado com past, cujo relógio está no
// passado. Ao final, registra o ID e o estado de cada orçamento.
func seedBudgets(ctx context.Context, cases, past budgetCases, log *slog.Logger) error {
	owner := port.Actor{Subject: seedCustomerID, Kind: port.ActorCustomer}

	pending, err := price(ctx, cases, seedPending, 1, oilChange())
	if err != nil {
		return err
	}

	approved, err := price(ctx, cases, seedApproved, 1, oilChange())
	if err != nil {
		return err
	}
	if _, err := cases.Approve(ctx, owner, approved.ID); err != nil {
		return fmt.Errorf("seed %s: %w", seedApproved, err)
	}

	rejected, err := price(ctx, cases, seedRejected, 1, oilChange())
	if err != nil {
		return err
	}
	if _, err := cases.Reject(ctx, owner, rejected.ID, budget.ReasonPriceTooHigh); err != nil {
		return fmt.Errorf("seed %s: %w", seedRejected, err)
	}

	expired, err := price(ctx, past, seedExpired, 1, oilChange())
	if err != nil {
		return err
	}

	canceled, err := seedCanceledBudget(ctx, cases, owner)
	if err != nil {
		return err
	}

	revised, err := seedRevisedBudgets(ctx, cases, owner)
	if err != nil {
		return err
	}

	ids := append([]uuid.UUID{pending.ID, approved.ID, rejected.ID, expired.ID, canceled.ID}, revised...)
	for _, id := range ids {
		view, err := cases.Get(ctx, owner, id)
		if err != nil {
			return fmt.Errorf("seed: read budget %s: %w", id, err)
		}
		log.InfoContext(ctx, "seeded",
			slog.String("budget_id", view.ID.String()),
			slog.String("service_order_id", view.ServiceOrderID),
			slog.Int("revision", view.Revision),
			slog.String("status", string(view.Status)),
			slog.Bool("current", view.Current))
	}

	return nil
}

// seedCanceledBudget cria o orçamento e cancela a OS. Numa segunda execução, a OS cancelada
// não aceita mais orçamento, e basta lê-lo.
func seedCanceledBudget(ctx context.Context, cases budgetCases, owner port.Actor) (port.BudgetView, error) {
	view, err := price(ctx, cases, seedCanceled, 1, oilChange())
	if errors.Is(err, budget.ErrServiceOrderCanceled) {
		view, err = cases.GetCurrent(ctx, owner, seedCanceled)
		if err != nil {
			return port.BudgetView{}, fmt.Errorf("seed %s: %w", seedCanceled, err)
		}

		return view, nil
	}
	if err != nil {
		return port.BudgetView{}, err
	}
	if err := cases.Cancel(ctx, seedCanceled); err != nil {
		return port.BudgetView{}, fmt.Errorf("seed %s: %w", seedCanceled, err)
	}

	return view, nil
}

// seedRevisedBudgets faz a renegociação: a revisão 1 é recusada e a 2 a substitui. Devolve
// os IDs que conhece: numa segunda execução, a revisão 1 pedida devolve a atual, a 2, e o ID
// da 1 não aparece mais.
func seedRevisedBudgets(ctx context.Context, cases budgetCases, owner port.Actor) ([]uuid.UUID, error) {
	var ids []uuid.UUID

	first, err := price(ctx, cases, seedRevised, 1, oilChange())
	if err != nil {
		return nil, err
	}
	// Só a revisão 1 é recusada: recusar o que voltou numa segunda execução recusaria a 2.
	if first.Revision == 1 {
		if _, err := cases.Reject(ctx, owner, first.ID, budget.ReasonPriceTooHigh); err != nil {
			return nil, fmt.Errorf("seed %s: %w", seedRevised, err)
		}
		ids = append(ids, first.ID)
	}

	second, err := price(ctx, cases, seedRevised, 2, oilChangeWithoutFilter())
	if err != nil {
		return nil, err
	}

	return append(ids, second.ID), nil
}

func price(ctx context.Context, events port.ServiceOrderEvents, serviceOrderID string, revision int, items []budget.ItemParams) (port.BudgetView, error) {
	view, _, err := events.Price(ctx, port.PricedServiceOrder{
		ServiceOrderID: serviceOrderID,
		CustomerID:     seedCustomerID,
		Revision:       revision,
		Items:          items,
	})
	if err != nil {
		return port.BudgetView{}, fmt.Errorf("seed %s revision %d: %w", serviceOrderID, revision, err)
	}

	return view, nil
}

// oilChange são os itens do exemplo do PRD: 1 × 15000 + 2 × 5000 = 25000 centavos.
func oilChange() []budget.ItemParams {
	return []budget.ItemParams{
		{Type: budget.ItemService, ReferenceID: "seed-svc-oil-change", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: 15000},
		{Type: budget.ItemPart, ReferenceID: "seed-part-oil-filter", Description: "Filtro de óleo", Quantity: 2, UnitPriceCents: 5000},
	}
}

// oilChangeWithoutFilter é a renegociação: um filtro a menos, 20000 centavos.
func oilChangeWithoutFilter() []budget.ItemParams {
	items := oilChange()
	items[1].Quantity = 1

	return items
}
