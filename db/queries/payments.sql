-- name: InsertPayment :exec
INSERT INTO payments (
    id, budget_id, amount_cents, status, failure_reason, charge_id, charge_attempt, qr_code, qr_code_base64,
    ticket_url, expires_at, refund_attempts, next_check_at, undo_requested_at, created_at, approved_at,
    failed_at, refunded_at, version
) VALUES (
    @id, @budget_id, @amount_cents, @status, @failure_reason, @charge_id, @charge_attempt, @qr_code, @qr_code_base64,
    @ticket_url, @expires_at, @refund_attempts, @next_check_at, @undo_requested_at, @created_at, @approved_at,
    @failed_at, @refunded_at, @version
);

-- name: GetPayment :one
SELECT sqlc.embed(payments), budgets.service_order_id, budgets.customer_id
FROM payments JOIN budgets ON budgets.id = payments.budget_id
WHERE payments.id = @id;

-- name: GetPaymentByBudget :one
SELECT sqlc.embed(payments), budgets.service_order_id, budgets.customer_id
FROM payments JOIN budgets ON budgets.id = payments.budget_id
WHERE payments.budget_id = @budget_id;

-- name: ListPaymentsByServiceOrder :many
SELECT sqlc.embed(payments), budgets.service_order_id, budgets.customer_id
FROM payments JOIN budgets ON budgets.id = payments.budget_id
WHERE budgets.service_order_id = @service_order_id
ORDER BY payments.created_at, payments.id;

-- UpdatePayment só grava se a versão ainda for a lida (lock otimista). O orçamento, o valor e
-- a data de criação não mudam.
-- name: UpdatePayment :execrows
UPDATE payments
SET status            = @status,
    failure_reason    = @failure_reason,
    charge_id         = @charge_id,
    charge_attempt    = @charge_attempt,
    qr_code           = @qr_code,
    qr_code_base64    = @qr_code_base64,
    ticket_url        = @ticket_url,
    expires_at        = @expires_at,
    refund_attempts   = @refund_attempts,
    next_check_at     = @next_check_at,
    undo_requested_at = @undo_requested_at,
    approved_at       = @approved_at,
    failed_at         = @failed_at,
    refunded_at       = @refunded_at,
    version           = version + 1
WHERE id = @id AND version = @version;

-- SchedulePaymentCheck antecipa a conferência. Soma 1 na versão para que uma conferência em
-- andamento, que pode ter consultado antes do aviso, não apague a agenda ao gravar. Um estorno
-- pendente mantém a própria agenda: cada conferência dele é uma tentativa, e avisos em
-- sequência gastariam todas em minutos.
-- name: SchedulePaymentCheck :execrows
UPDATE payments
SET next_check_at = CASE WHEN status = 'REFUND_PENDING' THEN next_check_at ELSE @at END,
    version       = CASE WHEN status = 'REFUND_PENDING' THEN version ELSE version + 1 END
WHERE charge_id = @charge_id;

-- ClaimDuePayment reserva um pagamento, adiando a próxima conferência dele até lease_until. O
-- SKIP LOCKED faz cada rotina pegar um diferente. A versão não muda: quem reservou ainda vai
-- ler o pagamento.
-- name: ClaimDuePayment :one
UPDATE payments SET next_check_at = @lease_until
WHERE id = (
    SELECT due.id FROM payments AS due
    WHERE due.next_check_at <= @now
    ORDER BY due.next_check_at
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING id;
