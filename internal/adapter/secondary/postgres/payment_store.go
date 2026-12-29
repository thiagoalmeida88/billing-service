package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres/sqlcgen"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// PaymentStore lê os pagamentos e cuida da agenda de conferência. A gravação do agregado fica
// na unidade de trabalho da OS, em BudgetStore.
type PaymentStore struct {
	queries *sqlcgen.Queries
}

var _ port.PaymentRepository = (*PaymentStore)(nil)

// NewPaymentStore cria o repositório; em produção, db é um *pgxpool.Pool.
func NewPaymentStore(db sqlcgen.DBTX) *PaymentStore {
	return &PaymentStore{queries: sqlcgen.New(db)}
}

// FindByID devolve payment.ErrNotFound se o pagamento não existir.
func (s *PaymentStore) FindByID(ctx context.Context, id uuid.UUID) (*payment.Payment, error) {
	row, err := s.queries.GetPayment(ctx, sqlcgen.GetPaymentParams{ID: id})
	if err != nil {
		return nil, fmt.Errorf("get payment %s: %w", id, translatePayment(err))
	}

	return toPayment(row.Payment, row.ServiceOrderID, row.CustomerID), nil
}

// FindByBudget devolve payment.ErrNotFound se o orçamento não tiver pagamento.
func (s *PaymentStore) FindByBudget(ctx context.Context, budgetID uuid.UUID) (*payment.Payment, error) {
	return findPayment(ctx, s.queries, budgetID)
}

// Schedule marca a conferência da cobrança, exceto a de um estorno pendente. Devolve payment.ErrNotFound se ela não for
// conhecida.
func (s *PaymentStore) Schedule(ctx context.Context, chargeID string, at time.Time) error {
	rows, err := s.queries.SchedulePaymentCheck(ctx, sqlcgen.SchedulePaymentCheckParams{ChargeID: &chargeID, At: &at})
	if err != nil {
		return fmt.Errorf("schedule check: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("schedule check: %w", payment.ErrNotFound)
	}

	return nil
}

// ClaimDue reserva até leaseUntil o pagamento há mais tempo à espera de conferência. Devolve
// false se não houver nenhum.
func (s *PaymentStore) ClaimDue(ctx context.Context, now, leaseUntil time.Time) (uuid.UUID, bool, error) {
	id, err := s.queries.ClaimDuePayment(ctx, sqlcgen.ClaimDuePaymentParams{Now: &now, LeaseUntil: &leaseUntil})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil(), false, nil
	}
	if err != nil {
		return uuid.Nil(), false, fmt.Errorf("claim due payment: %w", err)
	}

	return id, true, nil
}

// FindBudget devolve um orçamento da OS, substituído ou não.
func (tx *serviceOrderTx) FindBudget(ctx context.Context, id uuid.UUID) (*budget.Budget, error) {
	row, err := tx.queries.GetBudget(ctx, sqlcgen.GetBudgetParams{ID: id})
	if err != nil {
		return nil, fmt.Errorf("get budget %s: %w", id, translate(err))
	}
	if row.ServiceOrderID != tx.serviceOrderID {
		return nil, fmt.Errorf("get budget %s in service order %s: %w", id, tx.serviceOrderID, budget.ErrNotFound)
	}

	return load(ctx, tx.queries, row)
}

// FindPayment devolve o pagamento do orçamento.
func (tx *serviceOrderTx) FindPayment(ctx context.Context, budgetID uuid.UUID) (*payment.Payment, error) {
	p, err := findPayment(ctx, tx.queries, budgetID)
	if err != nil {
		return nil, err
	}
	if err := tx.checkPayment(p); err != nil {
		return nil, err
	}

	return p, nil
}

// ListPayments devolve os pagamentos de todas as revisões da OS.
func (tx *serviceOrderTx) ListPayments(ctx context.Context) ([]*payment.Payment, error) {
	rows, err := tx.queries.ListPaymentsByServiceOrder(ctx,
		sqlcgen.ListPaymentsByServiceOrderParams{ServiceOrderID: tx.serviceOrderID})
	if err != nil {
		return nil, fmt.Errorf("list payments of service order %s: %w", tx.serviceOrderID, err)
	}

	payments := make([]*payment.Payment, 0, len(rows))
	for _, row := range rows {
		payments = append(payments, toPayment(row.Payment, row.ServiceOrderID, row.CustomerID))
	}

	return payments, nil
}

// InsertPayment grava um pagamento novo.
func (tx *serviceOrderTx) InsertPayment(ctx context.Context, p *payment.Payment) error {
	if err := tx.checkPayment(p); err != nil {
		return err
	}
	attempt, attemptErr := toInt32("chargeAttempt", p.ChargeAttempt())
	refunds, refundsErr := toInt32("refundAttempts", p.RefundAttempts())
	version, versionErr := toInt32("version", p.Version())
	if err := errors.Join(attemptErr, refundsErr, versionErr); err != nil {
		return err
	}

	err := tx.queries.InsertPayment(ctx, sqlcgen.InsertPaymentParams{
		ID:              p.ID(),
		BudgetID:        p.BudgetID(),
		AmountCents:     p.Amount().Int64(),
		Status:          string(p.Status()),
		FailureReason:   optionalText(string(p.FailureReason())),
		ChargeID:        optionalText(p.ChargeID()),
		ChargeAttempt:   attempt,
		QrCode:          optionalText(p.QRCode()),
		QrCodeBase64:    optionalText(p.QRCodeBase64()),
		TicketUrl:       optionalText(p.TicketURL()),
		ExpiresAt:       optionalTime(p.ExpiresAt()),
		RefundAttempts:  refunds,
		NextCheckAt:     optionalTime(p.NextCheckAt()),
		UndoRequestedAt: optionalTime(p.UndoRequestedAt()),
		CreatedAt:       p.CreatedAt(),
		ApprovedAt:      optionalTime(p.ApprovedAt()),
		FailedAt:        optionalTime(p.FailedAt()),
		RefundedAt:      optionalTime(p.RefundedAt()),
		Version:         version,
	})
	if err != nil {
		return fmt.Errorf("insert payment %s: %w", p.ID(), translatePayment(err))
	}

	return nil
}

// UpdatePayment grava a mudança com lock otimista. O agregado continua com a versão lida:
// para mudá-lo de novo, é preciso relê-lo.
func (tx *serviceOrderTx) UpdatePayment(ctx context.Context, p *payment.Payment) error {
	if err := tx.checkPayment(p); err != nil {
		return err
	}
	attempt, attemptErr := toInt32("chargeAttempt", p.ChargeAttempt())
	refunds, refundsErr := toInt32("refundAttempts", p.RefundAttempts())
	version, versionErr := toInt32("version", p.Version())
	if err := errors.Join(attemptErr, refundsErr, versionErr); err != nil {
		return err
	}

	rows, err := tx.queries.UpdatePayment(ctx, sqlcgen.UpdatePaymentParams{
		ID:              p.ID(),
		Version:         version,
		Status:          string(p.Status()),
		FailureReason:   optionalText(string(p.FailureReason())),
		ChargeID:        optionalText(p.ChargeID()),
		ChargeAttempt:   attempt,
		QrCode:          optionalText(p.QRCode()),
		QrCodeBase64:    optionalText(p.QRCodeBase64()),
		TicketUrl:       optionalText(p.TicketURL()),
		ExpiresAt:       optionalTime(p.ExpiresAt()),
		RefundAttempts:  refunds,
		NextCheckAt:     optionalTime(p.NextCheckAt()),
		UndoRequestedAt: optionalTime(p.UndoRequestedAt()),
		ApprovedAt:      optionalTime(p.ApprovedAt()),
		FailedAt:        optionalTime(p.FailedAt()),
		RefundedAt:      optionalTime(p.RefundedAt()),
	})
	if err != nil {
		return fmt.Errorf("update payment %s: %w", p.ID(), translatePayment(err))
	}
	if rows == 0 {
		return fmt.Errorf("update payment %s version %d: %w", p.ID(), p.Version(), payment.ErrConflict)
	}

	return nil
}

// checkPayment impede ler ou gravar o pagamento de outra OS, que ficaria fora do lock desta
// transação. É erro de quem chama, não do cliente.
func (tx *serviceOrderTx) checkPayment(p *payment.Payment) error {
	if p.ServiceOrderID() != tx.serviceOrderID {
		return fmt.Errorf("payment %s belongs to service order %s, not to the locked %s",
			p.ID(), p.ServiceOrderID(), tx.serviceOrderID)
	}

	return nil
}

func findPayment(ctx context.Context, queries *sqlcgen.Queries, budgetID uuid.UUID) (*payment.Payment, error) {
	row, err := queries.GetPaymentByBudget(ctx, sqlcgen.GetPaymentByBudgetParams{BudgetID: budgetID})
	if err != nil {
		return nil, fmt.Errorf("get payment of budget %s: %w", budgetID, translatePayment(err))
	}

	return toPayment(row.Payment, row.ServiceOrderID, row.CustomerID), nil
}

func toPayment(row sqlcgen.Payment, serviceOrderID, customerID string) *payment.Payment {
	return payment.Rehydrate(payment.RehydrateParams{
		ID:              row.ID,
		BudgetID:        row.BudgetID,
		ServiceOrderID:  serviceOrderID,
		CustomerID:      customerID,
		Amount:          money.Cents(row.AmountCents),
		Status:          payment.Status(row.Status),
		FailureReason:   payment.FailureReason(fromOptionalText(row.FailureReason)),
		ChargeID:        fromOptionalText(row.ChargeID),
		ChargeAttempt:   int(row.ChargeAttempt),
		QRCode:          fromOptionalText(row.QrCode),
		QRCodeBase64:    fromOptionalText(row.QrCodeBase64),
		TicketURL:       fromOptionalText(row.TicketUrl),
		ExpiresAt:       fromOptionalTime(row.ExpiresAt),
		RefundAttempts:  int(row.RefundAttempts),
		NextCheckAt:     fromOptionalTime(row.NextCheckAt),
		UndoRequestedAt: fromOptionalTime(row.UndoRequestedAt),
		CreatedAt:       row.CreatedAt.UTC(),
		ApprovedAt:      fromOptionalTime(row.ApprovedAt),
		FailedAt:        fromOptionalTime(row.FailedAt),
		RefundedAt:      fromOptionalTime(row.RefundedAt),
		Version:         int(row.Version),
	})
}

// translatePayment troca os erros do pgx pelos do pagamento.
func translatePayment(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return payment.ErrNotFound
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		// Outro pagamento do mesmo orçamento, ou a mesma cobrança em dois pagamentos (RN-02).
		return fmt.Errorf("%w: %s", payment.ErrConflict, pgErr.ConstraintName)
	}

	return err
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}

	return &s
}

func fromOptionalText(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}
