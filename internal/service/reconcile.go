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

const (
	// claimLease é por quanto tempo o pagamento fica reservado para quem o confere. Se o
	// processo morrer no meio, a conferência volta depois disso.
	claimLease = time.Minute
	// maxReconcileAttempts limita as repetições de Reconcile quando o pagamento muda durante a
	// conferência.
	maxReconcileAttempts = 3
)

var (
	_ port.PaymentNotifications = (*Payments)(nil)
	_ port.PaymentReconciler    = (*Payments)(nil)
)

// Notify antecipa a conferência da cobrança (RF-03). O aviso não muda o estado. Uma cobrança
// desconhecida não é erro: pode ser de outro sistema da mesma conta, ou ainda não ter sido
// gravada, e então a conferência periódica a alcança.
func (s *Payments) Notify(ctx context.Context, chargeID string) error {
	err := s.repo.Schedule(ctx, chargeID, s.now())
	if errors.Is(err, payment.ErrNotFound) {
		s.log.WarnContext(ctx, "payment_notice_unknown_charge", slog.String("charge_id", chargeID))

		return nil
	}
	if err != nil {
		return fmt.Errorf("notify charge: %w", err)
	}
	s.wake()

	return nil
}

// ReconcileDue confere os pagamentos agendados até não haver mais nenhum vencido (RF-04). A
// falha de um não impede os outros: vai para o log, e a agenda o traz de volta. Só devolve erro
// se não conseguir ler a agenda.
func (s *Payments) ReconcileDue(ctx context.Context) (done int, err error) {
	for ctx.Err() == nil {
		now := s.now()
		id, ok, err := s.repo.ClaimDue(ctx, now, now.Add(claimLease))
		if err != nil {
			return done, fmt.Errorf("claim due payment: %w", err)
		}
		if !ok {
			return done, nil
		}

		applied, err := s.reconcileOnce(ctx, id)
		if err != nil {
			s.log.WarnContext(ctx, "payment_reconcile_failed",
				slog.String("payment_id", id.String()), slog.Any("error", err))
			continue
		}
		if applied {
			done++
		}
	}

	return done, nil
}

// Reconcile confere um pagamento agora e devolve como ele ficou.
func (s *Payments) Reconcile(ctx context.Context, id uuid.UUID) (port.PaymentView, error) {
	for range maxReconcileAttempts {
		applied, err := s.reconcileOnce(ctx, id)
		if err != nil {
			return port.PaymentView{}, fmt.Errorf("reconcile payment %s: %w", id, err)
		}
		if !applied {
			continue
		}

		p, err := s.repo.FindByID(ctx, id)
		if err != nil {
			return port.PaymentView{}, fmt.Errorf("read payment %s: %w", id, err)
		}

		return toPaymentView(p), nil
	}

	return port.PaymentView{}, fmt.Errorf("reconcile payment %s: %w", id, payment.ErrConflict)
}

// reconcileOnce age no gateway, consulta a cobrança e aplica o que viu. Devolve applied false
// se o pagamento mudou durante a consulta: o resultado é descartado, porque pode ser antigo.
func (s *Payments) reconcileOnce(ctx context.Context, id uuid.UUID) (applied bool, err error) {
	p, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return false, fmt.Errorf("find payment: %w", err)
	}

	if !p.HasCharge() {
		return s.reconcileWithoutCharge(ctx, p)
	}
	if p.Status() == payment.StatusRefundPending {
		return s.refund(ctx, p)
	}

	charge, err := s.observe(ctx, p)
	if errors.Is(err, port.ErrChargeNotFound) {
		s.logPayment(ctx, slog.LevelWarn, "payment_charge_not_found", p)

		return s.apply(ctx, p, func(p *payment.Payment, now time.Time) payment.Outcome {
			p.ChargeNotFound(now)

			return payment.Unchanged
		})
	}
	if err != nil {
		return false, err
	}

	if charge.Status == payment.ChargeUnknown {
		s.logPayment(ctx, slog.LevelWarn, "payment_charge_unknown_status", p)
	}

	return s.apply(ctx, p, func(p *payment.Payment, now time.Time) payment.Outcome { return p.Observe(charge, now) })
}

// reconcileWithoutCharge desfaz um pagamento cuja cobrança não chegou a ser gravada. Ela pode
// existir no gateway: se for achada, é gravada, e a conferência seguinte a cancela.
func (s *Payments) reconcileWithoutCharge(ctx context.Context, p *payment.Payment) (bool, error) {
	if !p.UndoRequested() {
		return false, payment.ErrNotFound
	}

	charge, err := s.findCharge(ctx, p)
	if errors.Is(err, port.ErrChargeNotFound) {
		return s.apply(ctx, p, func(p *payment.Payment, now time.Time) payment.Outcome { return p.ChargeMissing(now) })
	}
	if err != nil {
		return false, err
	}

	var attachErr error
	applied, err := s.apply(ctx, p, func(p *payment.Payment, now time.Time) payment.Outcome {
		attachErr = p.AttachCharge(charge, now)

		return payment.Unchanged
	})

	return applied, errors.Join(err, attachErr)
}

// observe devolve o retrato da cobrança, depois de cancelar a que precisa ser cancelada: a da
// OS cancelada (RF-06) e a vencida que continua aberta no gateway (RF-05).
func (s *Payments) observe(ctx context.Context, p *payment.Payment) (payment.Charge, error) {
	if p.Status() == payment.StatusPending && p.UndoRequested() {
		if err := s.cancelCharge(ctx, p); err != nil {
			return payment.Charge{}, err
		}
	}

	charge, err := s.getCharge(ctx, p)
	if err != nil || charge.Status != payment.ChargeWaiting || !p.Overdue(s.now()) || p.UndoRequested() {
		return charge, err
	}

	if err := s.cancelCharge(ctx, p); err != nil {
		return payment.Charge{}, err
	}

	return s.getCharge(ctx, p)
}

func (s *Payments) getCharge(ctx context.Context, p *payment.Payment) (payment.Charge, error) {
	charge, err := s.gateway.GetCharge(ctx, p.ChargeID())
	if errors.Is(err, port.ErrChargeNotFound) {
		return payment.Charge{}, err
	}
	if err != nil {
		return payment.Charge{}, s.gatewayFailed(ctx, p, "get", err)
	}

	return charge, nil
}

// cancelCharge pede o cancelamento. Conflito e recusa não são falha: a cobrança já pode estar
// paga ou cancelada, e vale o que a consulta seguinte mostrar. A versão entra na chave para que
// uma resposta antiga não se repita para sempre; cancelar duas vezes não tem efeito.
func (s *Payments) cancelCharge(ctx context.Context, p *payment.Payment) error {
	err := s.gateway.CancelCharge(ctx, p.ChargeID(), fmt.Sprintf("cancel-%s-%d", p.ID(), p.Version()))
	switch {
	case err == nil, errors.Is(err, port.ErrChargeNotFound):
		// A que o gateway não conhece é tratada na consulta seguinte.
		return nil
	case errors.Is(err, port.ErrChargeConflict), errors.Is(err, port.ErrChargeRejected):
		s.logPayment(ctx, slog.LevelWarn, "payment_cancel_refused", p, slog.Any("error", err))

		return nil
	default:
		return s.gatewayFailed(ctx, p, "cancel", err)
	}
}

// refund estorna a cobrança paga (RF-06, RF-07). Só a consulta a dá como estornada. Qualquer
// falha conta como tentativa, inclusive a da consulta, para nenhum estorno ficar pendente para
// sempre. Contar a mais não estorna duas vezes: a tentativa seguinte consulta antes de pedir.
func (s *Payments) refund(ctx context.Context, p *payment.Payment) (bool, error) {
	charge, failure := s.refundCharge(ctx, p)
	if failure == nil {
		return s.apply(ctx, p, func(p *payment.Payment, now time.Time) payment.Outcome { return p.Observe(charge, now) })
	}
	// O encerramento do serviço não é falha do gateway: a tentativa não conta.
	if ctx.Err() != nil {
		return false, fmt.Errorf("refund: %w", ctx.Err())
	}

	var (
		last     bool
		attempts int
		updated  *payment.Payment
	)
	applied, err := s.apply(ctx, p, func(p *payment.Payment, now time.Time) payment.Outcome {
		last = p.RefundAttemptFailed(now, s.maxRefundAttempts)
		attempts, updated = p.RefundAttempts(), p

		return payment.Unchanged
	})
	if err != nil || !applied {
		return applied, err
	}
	s.logPayment(ctx, slog.LevelWarn, "payment_refund_attempt_failed", updated,
		slog.Int("attempt", attempts), slog.Any("error", failure))
	if last {
		// Pede ação manual, no painel do Mercado Pago.
		s.logPayment(ctx, slog.LevelError, "payment_refund_failed", updated, slog.Int("attempts", attempts))
	}

	return true, nil
}

func (s *Payments) refundCharge(ctx context.Context, p *payment.Payment) (payment.Charge, error) {
	charge, err := s.gateway.GetCharge(ctx, p.ChargeID())
	if err != nil {
		return payment.Charge{}, fmt.Errorf("get charge: %w", err)
	}
	switch charge.Status {
	case payment.ChargeRefunded:
		return charge, nil
	case payment.ChargePaid:
	default:
		return payment.Charge{}, fmt.Errorf("charge is %s, not paid", charge.Status)
	}

	// A chave só muda com a tentativa: se o processo morrer depois do estorno, repetir com a
	// mesma chave não estorna de novo.
	key := fmt.Sprintf("refund-%s-%d", p.ID(), p.RefundAttempts()+1)
	if err := s.gateway.RefundCharge(ctx, p.ChargeID(), key); err != nil {
		return payment.Charge{}, fmt.Errorf("refund charge: %w", err)
	}

	refunded, err := s.gateway.GetCharge(ctx, p.ChargeID())
	if err != nil {
		return payment.Charge{}, fmt.Errorf("confirm refund: %w", err)
	}
	if refunded.Status != payment.ChargeRefunded {
		return payment.Charge{}, fmt.Errorf("refund accepted, but charge is %s", refunded.Status)
	}

	return refunded, nil
}

// apply relê o pagamento na transação da OS e aplica a mudança. Se ele falhar, cancela o
// orçamento junto (RF-05).
func (s *Payments) apply(
	ctx context.Context, read *payment.Payment, change func(*payment.Payment, time.Time) payment.Outcome,
) (applied bool, err error) {
	var (
		current *payment.Payment
		outcome payment.Outcome
	)
	now := s.now()
	err = s.uow.WithServiceOrder(ctx, read.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
		var err error
		if current, err = tx.FindPayment(ctx, read.BudgetID()); err != nil {
			return fmt.Errorf("find payment: %w", err)
		}
		if current.Version() != read.Version() {
			return payment.ErrConflict
		}

		// Grava mesmo sem mudança de estado: a agenda pode ter mudado.
		outcome = change(current, now)
		if err := tx.UpdatePayment(ctx, current); err != nil {
			return fmt.Errorf("update payment: %w", err)
		}
		if outcome != payment.Failed {
			return nil
		}

		return cancelBudget(ctx, tx, current.BudgetID(), now)
	})
	if errors.Is(err, payment.ErrConflict) || errors.Is(err, budget.ErrConflict) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("apply to payment %s: %w", read.ID(), err)
	}
	s.logOutcome(ctx, current, outcome)

	return true, nil
}

// cancelBudget cancela o orçamento cujo pagamento falhou: o atendente pode mandar outra
// revisão. Um orçamento já cancelado não muda.
func cancelBudget(ctx context.Context, tx port.ServiceOrderTx, id uuid.UUID, now time.Time) error {
	b, err := tx.FindBudget(ctx, id)
	if err != nil {
		return fmt.Errorf("find budget %s: %w", id, err)
	}
	if !b.Cancel(now) {
		return nil
	}
	if err := tx.Update(ctx, b); err != nil {
		return fmt.Errorf("cancel budget %s: %w", id, err)
	}

	return nil
}

func (s *Payments) logOutcome(ctx context.Context, p *payment.Payment, outcome payment.Outcome) {
	switch outcome {
	case payment.Approved:
		s.logPayment(ctx, slog.LevelInfo, "payment_approved", p)
	case payment.Failed:
		s.logPayment(ctx, slog.LevelInfo, "payment_failed", p, slog.String("reason", string(p.FailureReason())))
	case payment.RefundRequested:
		s.logPayment(ctx, slog.LevelInfo, "payment_refund_requested", p)
	case payment.Refunded:
		s.logPayment(ctx, slog.LevelInfo, "payment_refunded", p)
	case payment.AmountMismatch:
		s.logPayment(ctx, slog.LevelWarn, "payment_amount_mismatch", p)
	case payment.AmountUnknown:
		s.logPayment(ctx, slog.LevelWarn, "payment_amount_unknown", p)
	case payment.Unchanged:
	}
}
