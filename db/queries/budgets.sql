-- name: InsertBudget :exec
INSERT INTO budgets (
    id, service_order_id, customer_id, revision, status, total_cents, rejection_reason,
    created_at, valid_until, approved_at, rejected_at, canceled_at, superseded_at, version
) VALUES (
    @id, @service_order_id, @customer_id, @revision, @status, @total_cents, @rejection_reason,
    @created_at, @valid_until, @approved_at, @rejected_at, @canceled_at, @superseded_at, @version
);

-- name: InsertBudgetItem :exec
INSERT INTO budget_items (budget_id, position, type, reference_id, description, quantity, unit_price_cents)
VALUES (@budget_id, @position, @type, @reference_id, @description, @quantity, @unit_price_cents);

-- name: GetBudget :one
SELECT * FROM budgets WHERE id = @id;

-- name: GetCurrentBudget :one
SELECT * FROM budgets WHERE service_order_id = @service_order_id AND superseded_at IS NULL;

-- name: ListBudgetItems :many
SELECT * FROM budget_items WHERE budget_id = @budget_id ORDER BY position;

-- UpdateBudget só grava se a versão ainda for a lida (lock otimista). Zero linhas afetadas
-- quer dizer que outra gravação ganhou.
-- name: UpdateBudget :execrows
UPDATE budgets
SET status           = @status,
    rejection_reason = @rejection_reason,
    approved_at      = @approved_at,
    rejected_at      = @rejected_at,
    canceled_at      = @canceled_at,
    superseded_at    = @superseded_at,
    version          = version + 1
WHERE id = @id AND version = @version;

-- LockServiceOrder faz as operações sobre a mesma OS rodarem uma de cada vez. O lock é da
-- transação e é solto no COMMIT ou no ROLLBACK.
-- name: LockServiceOrder :exec
SELECT pg_advisory_xact_lock(hashtextextended(@service_order_id::text, 0));

-- name: MarkServiceOrderCanceled :exec
INSERT INTO canceled_service_orders (service_order_id, canceled_at)
VALUES (@service_order_id, @canceled_at)
ON CONFLICT (service_order_id) DO NOTHING;

-- name: IsServiceOrderCanceled :one
SELECT EXISTS (SELECT 1 FROM canceled_service_orders WHERE service_order_id = @service_order_id);
