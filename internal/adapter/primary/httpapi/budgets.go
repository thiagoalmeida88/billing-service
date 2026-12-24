package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// errNoIdentity indica uma rota protegida que não passou pelo Authenticate. É defeito de
// montagem, e não do cliente: vira 500.
var errNoIdentity = errors.New("request without identity")

// Os handlers de orçamento devolvem os erros da porta sem tratá-los: quem os converte em
// problem+json é o handleResponseError, pelo budgetProblem. Assim o mapa fica num lugar só.

// GetBudget devolve o orçamento pelo ID (RF-03).
func (s *Server) GetBudget(ctx context.Context, request GetBudgetRequestObject) (GetBudgetResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.budgets.Get(ctx, actor, request.BudgetId)
	if err != nil {
		return nil, err
	}

	return GetBudget200JSONResponse(toBudget(view)), nil
}

// GetCurrentBudget devolve o orçamento atual da OS (RF-03).
func (s *Server) GetCurrentBudget(ctx context.Context, request GetCurrentBudgetRequestObject) (GetCurrentBudgetResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.budgets.GetCurrent(ctx, actor, request.Params.ServiceOrderId)
	if err != nil {
		return nil, err
	}

	return GetCurrentBudget200JSONResponse(toBudget(view)), nil
}

// ApproveBudget registra a aprovação do cliente (RF-04).
func (s *Server) ApproveBudget(ctx context.Context, request ApproveBudgetRequestObject) (ApproveBudgetResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.decisions.Approve(ctx, actor, request.BudgetId)
	if err != nil {
		return nil, err
	}

	return ApproveBudget200JSONResponse(toBudget(view)), nil
}

// RejectBudget registra a recusa do cliente, com o motivo (RF-05). O motivo fora da lista
// é recusado pelo domínio, que diz qual é a regra.
func (s *Server) RejectBudget(ctx context.Context, request RejectBudgetRequestObject) (RejectBudgetResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, err
	}
	view, err := s.decisions.Reject(ctx, actor, request.BudgetId, budget.RejectionReason(request.Body.Reason))
	if err != nil {
		return nil, err
	}

	return RejectBudget200JSONResponse(toBudget(view)), nil
}

// actorFrom converte a identidade do token em quem chama, para a porta. O papel passa
// como veio: o serviço recusa o que não conhece.
func actorFrom(ctx context.Context) (port.Actor, error) {
	identity, ok := IdentityFrom(ctx)
	if !ok {
		return port.Actor{}, errNoIdentity
	}

	switch identity.Kind {
	case KindCustomer:
		return port.Actor{Subject: identity.Subject, Kind: port.ActorCustomer}, nil
	case KindEmployee:
		return port.Actor{Subject: identity.Subject, Kind: port.ActorEmployee, Role: identity.Role}, nil
	default:
		return port.Actor{}, errNoIdentity
	}
}

func toBudget(view port.BudgetView) Budget {
	items := make([]BudgetItem, 0, len(view.Items))
	for _, item := range view.Items {
		items = append(items, BudgetItem{
			Type:           BudgetItemType(item.Type),
			ReferenceId:    item.ReferenceID,
			Description:    item.Description,
			Quantity:       item.Quantity,
			UnitPriceCents: item.UnitPriceCents.Int64(),
		})
	}

	var reason *RejectionReason
	if view.RejectionReason != nil {
		r := RejectionReason(*view.RejectionReason)
		reason = &r
	}

	return Budget{
		Id:              view.ID,
		ServiceOrderId:  view.ServiceOrderID,
		Revision:        view.Revision,
		Status:          BudgetStatus(view.Status),
		Current:         view.Current,
		Items:           items,
		TotalCents:      view.TotalCents.Int64(),
		CreatedAt:       view.CreatedAt.UTC(),
		ValidUntil:      view.ValidUntil.UTC(),
		ApprovedAt:      utc(view.ApprovedAt),
		RejectedAt:      utc(view.RejectedAt),
		RejectionReason: reason,
		CanceledAt:      utc(view.CanceledAt),
	}
}

// utc garante as datas em UTC na resposta, como pede o contrato.
func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()

	return &u
}
