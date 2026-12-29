package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// maxCancelAttempts limita as tentativas do cancelamento quando uma aprovação ou recusa
// grava o mesmo orçamento ao mesmo tempo. Na nova tentativa, o orçamento é relido: se tiver
// sido aprovado, é cancelado; se tiver sido recusado, fica como está.
const maxCancelAttempts = 3

// Budgets implementa os casos de uso do orçamento.
type Budgets struct {
	repo     port.BudgetRepository
	uow      port.ServiceOrderUnitOfWork
	now      func() time.Time
	newID    func() uuid.UUID
	validity time.Duration
	wake     func()
	log      *slog.Logger
}

var (
	_ port.BudgetQueries      = (*Budgets)(nil)
	_ port.BudgetDecisions    = (*Budgets)(nil)
	_ port.ServiceOrderEvents = (*Budgets)(nil)
)

// NewBudgets cria os casos de uso. now e newID vêm de fora para que os testes controlem o
// relógio e os IDs; validity é o prazo de cada revisão (RF-06);
// wake acorda a rotina que desfaz os pagamentos e não pode bloquear.
func NewBudgets(
	repo port.BudgetRepository,
	uow port.ServiceOrderUnitOfWork,
	now func() time.Time,
	newID func() uuid.UUID,
	validity time.Duration,
	wake func(),
	log *slog.Logger,
) *Budgets {
	return &Budgets{repo: repo, uow: uow, now: now, newID: newID, validity: validity, wake: wake, log: log}
}

// Get devolve o orçamento pelo ID (RF-03).
func (s *Budgets) Get(ctx context.Context, actor port.Actor, id uuid.UUID) (port.BudgetView, error) {
	view, err := s.view(actor, func() (*budget.Budget, error) { return s.repo.FindByID(ctx, id) })
	if err != nil {
		return port.BudgetView{}, fmt.Errorf("get budget %s: %w", id, err)
	}

	return view, nil
}

// GetCurrent devolve o orçamento da revisão atual da OS (RF-03).
func (s *Budgets) GetCurrent(ctx context.Context, actor port.Actor, serviceOrderID string) (port.BudgetView, error) {
	view, err := s.view(actor, func() (*budget.Budget, error) {
		// Depois da autorização, para que um mecânico receba 403 mesmo com um ID malformado.
		if err := budget.CheckServiceOrderID(serviceOrderID); err != nil {
			return nil, err
		}

		return s.repo.FindCurrent(ctx, serviceOrderID)
	})
	if err != nil {
		return port.BudgetView{}, fmt.Errorf("get current budget of service order %s: %w", serviceOrderID, err)
	}

	return view, nil
}

// view aplica a regra de quem pode consultar: o cliente dono, o atendente e o admin. Para
// outro cliente, o orçamento não existe, para não revelar que ele existe.
func (s *Budgets) view(actor port.Actor, find func() (*budget.Budget, error)) (port.BudgetView, error) {
	if !canRead(actor) {
		return port.BudgetView{}, port.ErrForbidden
	}

	b, err := find()
	if err != nil {
		return port.BudgetView{}, err
	}
	if actor.Kind == port.ActorCustomer && !b.OwnedBy(actor.Subject) {
		return port.BudgetView{}, budget.ErrNotFound
	}

	return toView(b, s.now()), nil
}

// canRead diz se quem chama pode consultar orçamentos e pagamentos: cliente, atendente e
// admin. Que o cliente seja o dono é conferido depois da leitura.
func canRead(actor port.Actor) bool {
	if actor.Kind == port.ActorEmployee {
		return actor.Role == port.RoleAttendant || actor.Role == port.RoleAdmin
	}

	return actor.Kind == port.ActorCustomer
}

// Approve registra a aprovação do cliente dono (RF-04).
func (s *Budgets) Approve(ctx context.Context, actor port.Actor, id uuid.UUID) (port.BudgetView, error) {
	return s.decide(ctx, actor, id, "budget_approved", func(b *budget.Budget, now time.Time) (bool, error) {
		return b.Approve(now)
	})
}

// Reject registra a recusa do cliente dono, com o motivo da lista (RF-05).
func (s *Budgets) Reject(ctx context.Context, actor port.Actor, id uuid.UUID, reason budget.RejectionReason) (port.BudgetView, error) {
	return s.decide(ctx, actor, id, "budget_rejected", func(b *budget.Budget, now time.Time) (bool, error) {
		return b.Reject(reason, now)
	})
}

// decide aplica a regra de quem pode responder: só o cliente dono. Para outro cliente, o
// orçamento não existe; para funcionário, é proibido.
func (s *Budgets) decide(
	ctx context.Context,
	actor port.Actor,
	id uuid.UUID,
	event string,
	apply func(*budget.Budget, time.Time) (bool, error),
) (port.BudgetView, error) {
	if actor.Kind != port.ActorCustomer {
		return port.BudgetView{}, port.ErrForbidden
	}

	b, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return port.BudgetView{}, fmt.Errorf("find budget %s: %w", id, err)
	}
	if !b.OwnedBy(actor.Subject) {
		return port.BudgetView{}, fmt.Errorf("find budget %s: %w", id, budget.ErrNotFound)
	}

	now := s.now()
	changed, err := apply(b, now)
	if err != nil {
		return port.BudgetView{}, fmt.Errorf("decide budget %s: %w", id, err)
	}
	if changed {
		if err := s.repo.Update(ctx, b); err != nil {
			if errors.Is(err, budget.ErrConflict) {
				s.logBudget(ctx, slog.LevelWarn, "budget_conflict", b, now)
			}
			return port.BudgetView{}, fmt.Errorf("update budget %s: %w", id, err)
		}
		s.logBudget(ctx, slog.LevelInfo, event, b, now)
	}

	return toView(b, now), nil
}

// Price cria o orçamento da revisão da OS (RF-01). Uma revisão maior substitui a atual,
// exceto se ela estiver aprovada; uma igual ou menor é ignorada (RF-02). Com a OS
// cancelada, nada é criado (RF-07).
func (s *Budgets) Price(ctx context.Context, in port.PricedServiceOrder) (port.BudgetView, bool, error) {
	now := s.now()
	// Os dados são validados antes da transação, para que um pedido inválido não segure o
	// lock da OS.
	next, err := budget.New(budget.NewParams{
		ID:             s.newID(),
		ServiceOrderID: in.ServiceOrderID,
		CustomerID:     in.CustomerID,
		Revision:       in.Revision,
		Items:          in.Items,
		Now:            now,
		Validity:       s.validity,
	})
	if err != nil {
		return port.BudgetView{}, false, fmt.Errorf("create budget: %w", err)
	}

	var result *budget.Budget
	created := false
	err = s.uow.WithServiceOrder(ctx, in.ServiceOrderID, func(tx port.ServiceOrderTx) error {
		result, created = nil, false

		canceled, err := tx.IsCanceled(ctx)
		if err != nil {
			return fmt.Errorf("check cancellation: %w", err)
		}
		if canceled {
			return budget.ErrServiceOrderCanceled
		}

		current, err := tx.FindCurrent(ctx)
		switch {
		case errors.Is(err, budget.ErrNotFound):
		case err != nil:
			return fmt.Errorf("find current budget: %w", err)
		case in.Revision <= current.Revision():
			result = current
			return nil
		default:
			if err := current.Supersede(now); err != nil {
				return err
			}
			if err := tx.Update(ctx, current); err != nil {
				return fmt.Errorf("supersede budget %s: %w", current.ID(), err)
			}
		}

		if err := tx.Insert(ctx, next); err != nil {
			return fmt.Errorf("insert budget: %w", err)
		}
		result, created = next, true

		return nil
	})
	if err != nil {
		if errors.Is(err, budget.ErrConflict) {
			s.log.WarnContext(ctx, "budget_conflict", slog.String("service_order_id", in.ServiceOrderID),
				slog.String("operation", "price"))
		}
		return port.BudgetView{}, false, fmt.Errorf("price service order %s: %w", in.ServiceOrderID, err)
	}

	if created {
		s.logBudget(ctx, slog.LevelInfo, "budget_created", result, now)
	} else {
		s.logBudget(ctx, slog.LevelInfo, "budget_revision_ignored", result, now,
			slog.Int("received_revision", in.Revision))
	}

	return toView(result, now), created, nil
}

// Cancel guarda o cancelamento da OS e cancela o orçamento atual, exceto se ele estiver
// recusado, porque a recusa fica no histórico (RF-07). Se uma aprovação gravar o orçamento
// ao mesmo tempo, a transação inteira roda de novo, relendo o orçamento.
//
// Os pagamentos da OS só recebem o pedido de desfazer: quem fala com o gateway é a rotina de
// conferência, para o cancelamento funcionar mesmo com ele fora do ar.
func (s *Budgets) Cancel(ctx context.Context, serviceOrderID string) error {
	if err := budget.CheckServiceOrderID(serviceOrderID); err != nil {
		return fmt.Errorf("cancel service order: %w", err)
	}

	var err error
	for range maxCancelAttempts {
		var (
			canceled  *budget.Budget
			refunding []*payment.Payment
			undo      bool
		)
		now := s.now()
		err = s.uow.WithServiceOrder(ctx, serviceOrderID, func(tx port.ServiceOrderTx) error {
			canceled = nil
			if err := tx.MarkCanceled(ctx, now); err != nil {
				return fmt.Errorf("mark canceled: %w", err)
			}

			var err error
			if refunding, undo, err = undoPayments(ctx, tx, now); err != nil {
				return err
			}

			current, err := tx.FindCurrent(ctx)
			if errors.Is(err, budget.ErrNotFound) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("find current budget: %w", err)
			}
			if !current.Cancel(now) {
				return nil
			}
			if err := tx.Update(ctx, current); err != nil {
				return fmt.Errorf("cancel budget %s: %w", current.ID(), err)
			}
			canceled = current

			return nil
		})
		if err == nil {
			if canceled != nil {
				s.logBudget(ctx, slog.LevelInfo, "budget_canceled", canceled, now)
			}
			for _, p := range refunding {
				logPayment(ctx, s.log, slog.LevelInfo, "payment_refund_requested", p)
			}
			if undo {
				s.wake()
			}
			return nil
		}
		if !errors.Is(err, budget.ErrConflict) && !errors.Is(err, payment.ErrConflict) {
			break
		}
		event := "budget_conflict"
		if errors.Is(err, payment.ErrConflict) {
			event = "payment_conflict"
		}
		s.log.WarnContext(ctx, event, slog.String("service_order_id", serviceOrderID),
			slog.String("operation", "cancel"))
	}

	return fmt.Errorf("cancel service order %s: %w", serviceOrderID, err)
}

// undoPayments pede o desfazimento de todos os pagamentos da OS, inclusive os de revisões
// substituídas. Devolve os que passaram a aguardar estorno e se há algo a desfazer.
func undoPayments(ctx context.Context, tx port.ServiceOrderTx, now time.Time) (refunding []*payment.Payment, undo bool, err error) {
	payments, err := tx.ListPayments(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("list payments: %w", err)
	}

	for _, p := range payments {
		if !p.RequestUndo(now) {
			continue
		}
		if err := tx.UpdatePayment(ctx, p); err != nil {
			return nil, false, fmt.Errorf("undo payment %s: %w", p.ID(), err)
		}
		undo = true
		if p.Status() == payment.StatusRefundPending {
			refunding = append(refunding, p)
		}
	}

	return refunding, undo, nil
}

// logBudget registra uma mudança do orçamento só com IDs: nunca o cliente nem as
// descrições dos itens (RNF-05).
func (s *Budgets) logBudget(ctx context.Context, level slog.Level, msg string, b *budget.Budget, now time.Time, extra ...slog.Attr) {
	attrs := append([]slog.Attr{
		slog.String("budget_id", b.ID().String()),
		slog.String("service_order_id", b.ServiceOrderID()),
		slog.Int("revision", b.Revision()),
		slog.String("status", string(b.Status(now))),
	}, extra...)
	s.log.LogAttrs(ctx, level, msg, attrs...)
}

func toView(b *budget.Budget, now time.Time) port.BudgetView {
	items := b.Items()
	views := make([]port.BudgetItemView, 0, len(items))
	for _, item := range items {
		views = append(views, port.BudgetItemView{
			Type:           item.Type(),
			ReferenceID:    item.ReferenceID(),
			Description:    item.Description(),
			Quantity:       item.Quantity(),
			UnitPriceCents: item.UnitPrice(),
		})
	}

	view := port.BudgetView{
		ID:             b.ID(),
		ServiceOrderID: b.ServiceOrderID(),
		Revision:       b.Revision(),
		Status:         b.Status(now),
		Current:        !b.IsSuperseded(),
		Items:          views,
		TotalCents:     b.Total(),
		CreatedAt:      b.CreatedAt(),
		ValidUntil:     b.ValidUntil(),
		ApprovedAt:     optionalTime(b.ApprovedAt()),
		RejectedAt:     optionalTime(b.RejectedAt()),
		CanceledAt:     optionalTime(b.CanceledAt()),
	}
	if reason := b.RejectionReason(); reason != "" {
		view.RejectionReason = &reason
	}

	return view
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	return &t
}
