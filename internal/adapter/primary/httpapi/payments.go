package httpapi

import (
	"context"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// Como nos de orçamento, os handlers devolvem os erros da porta sem tratá-los: quem os
// converte em problem+json é o domainProblem.

// CreatePayment cobra o orçamento aprovado (RF-01).
func (s *Server) CreatePayment(ctx context.Context, request CreatePaymentRequestObject) (CreatePaymentResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	email, err := payment.NewEmail(request.Body.PayerEmail)
	// Quem não pode cobrar recebe 403 do serviço, mesmo com o e-mail inválido.
	if err != nil && actor.Kind == port.ActorCustomer {
		return nil, err
	}
	// O código gerado não confere os campos obrigatórios.
	if request.Body.BudgetId == uuid.Nil() && actor.Kind == port.ActorCustomer {
		return nil, &payment.ValidationError{Field: budgetIDField, Reason: "must not be empty"}
	}
	view, created, err := s.payments.Create(ctx, actor, request.Body.BudgetId, email)
	if err != nil {
		return nil, err
	}
	if !created {
		return CreatePayment200JSONResponse(toPayment(view)), nil
	}

	return CreatePayment201JSONResponse(toPayment(view)), nil
}

// GetPayment devolve o pagamento pelo ID (RF-02).
func (s *Server) GetPayment(ctx context.Context, request GetPaymentRequestObject) (GetPaymentResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.payments.Get(ctx, actor, request.PaymentId)
	if err != nil {
		return nil, err
	}

	return GetPayment200JSONResponse(toPayment(view)), nil
}

// GetPaymentByBudget devolve o pagamento do orçamento (RF-02).
func (s *Server) GetPaymentByBudget(ctx context.Context, request GetPaymentByBudgetRequestObject) (GetPaymentByBudgetResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.payments.GetByBudget(ctx, actor, request.Params.BudgetId)
	if err != nil {
		return nil, err
	}

	return GetPaymentByBudget200JSONResponse(toPayment(view)), nil
}

func toPayment(view port.PaymentView) Payment {
	var reason *PaymentFailureReason
	if view.FailureReason != nil {
		r := PaymentFailureReason(*view.FailureReason)
		reason = &r
	}

	return Payment{
		Id:            view.ID,
		BudgetId:      view.BudgetID,
		Status:        PaymentStatus(view.Status),
		FailureReason: reason,
		AmountCents:   view.AmountCents.Int64(),
		CreatedAt:     view.CreatedAt.UTC(),
		ExpiresAt:     view.ExpiresAt.UTC(),
		ApprovedAt:    utc(view.ApprovedAt),
		FailedAt:      utc(view.FailedAt),
		RefundedAt:    utc(view.RefundedAt),
		QrCode:        optional(view.QRCode),
		QrCodeBase64:  optional(view.QRCodeBase64),
		TicketUrl:     optional(view.TicketURL),
	}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}
