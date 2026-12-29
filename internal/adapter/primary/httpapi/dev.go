package httpapi

import (
	"context"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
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

// PaymentSimulator muda a cobrança no simulador do Mercado Pago (RF-08).
type PaymentSimulator interface {
	Simulate(ctx context.Context, paymentID uuid.UUID, status payment.ChargeStatus) (port.PaymentView, error)
}

// simulatedStatus traduz o resultado pedido na rota de simulação.
var simulatedStatus = map[string]payment.ChargeStatus{
	"PAID":     payment.ChargePaid,
	"EXPIRED":  payment.ChargeExpired,
	"CANCELED": payment.ChargeCanceled,
}

// SimulateDevPayment faz o papel do cliente e do Mercado Pago (RF-08).
func (s *Server) SimulateDevPayment(ctx context.Context, request SimulateDevPaymentRequestObject) (SimulateDevPaymentResponseObject, error) {
	if err := requireDevRole(ctx); err != nil {
		return nil, err
	}
	// Com o Mercado Pago de verdade não há o que simular.
	if s.simulator == nil {
		return nil, payment.ErrNotFound
	}
	status, ok := simulatedStatus[string(request.Body.Outcome)]
	if !ok {
		return nil, &payment.ValidationError{Field: outcomeField, Reason: "must be PAID, EXPIRED or CANCELED"}
	}
	view, err := s.simulator.Simulate(ctx, request.PaymentId, status)
	if err != nil {
		return nil, err
	}

	return SimulateDevPayment200JSONResponse(toPayment(view)), nil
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
