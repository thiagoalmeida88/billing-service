package httpapi

import (
	"context"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// CreateDevBudget cria o orçamento de uma revisão da OS, no lugar do evento
// os.service-order.priced (RF-01, RF-02).
func (s *Server) CreateDevBudget(ctx context.Context, request CreateDevBudgetRequestObject) (CreateDevBudgetResponseObject, error) {
	if err := requireDevRole(ctx); err != nil {
		return nil, err
	}

	body := request.Body
	items := make([]budget.ItemParams, 0, len(body.Items))
	for _, item := range body.Items {
		items = append(items, budget.ItemParams{
			Type:           budget.ItemType(item.Type),
			ReferenceID:    item.ReferenceId,
			Description:    item.Description,
			Quantity:       item.Quantity,
			UnitPriceCents: money.Cents(item.UnitPriceCents),
		})
	}

	view, created, err := s.events.Price(ctx, port.PricedServiceOrder{
		ServiceOrderID: body.ServiceOrderId,
		CustomerID:     body.CustomerId,
		Revision:       body.Revision,
		Items:          items,
	})
	if err != nil {
		return nil, err
	}
	if !created {
		return CreateDevBudget200JSONResponse(toBudget(view)), nil
	}

	return CreateDevBudget201JSONResponse(toBudget(view)), nil
}

// CancelDevServiceOrder cancela a OS, no lugar do evento os.service-order.canceled (RF-07).
func (s *Server) CancelDevServiceOrder(ctx context.Context, request CancelDevServiceOrderRequestObject) (CancelDevServiceOrderResponseObject, error) {
	if err := requireDevRole(ctx); err != nil {
		return nil, err
	}
	if err := s.events.Cancel(ctx, request.ServiceOrderId); err != nil {
		return nil, err
	}

	return CancelDevServiceOrder204Response{}, nil
}

// requireDevRole aceita só atendente e administrador (RF-08). É acesso à ferramenta, e não
// regra do orçamento: o consumidor de fila, que chama os mesmos casos de uso, não tem token.
func requireDevRole(ctx context.Context) error {
	actor, err := actorFrom(ctx)
	if err != nil {
		return err
	}
	if actor.Kind != port.ActorEmployee {
		return port.ErrForbidden
	}

	switch actor.Role {
	case port.RoleAttendant, port.RoleAdmin:
		return nil
	default:
		return port.ErrForbidden
	}
}
