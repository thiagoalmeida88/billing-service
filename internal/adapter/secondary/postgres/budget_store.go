package postgres

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres/sqlcgen"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// uniqueViolation é o código do Postgres para violação de UNIQUE.
const uniqueViolation = "23505"

// database é o que o BudgetStore usa do pool: as consultas e o início de transação.
type database interface {
	sqlcgen.DBTX
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// BudgetStore grava os orçamentos no Postgres.
type BudgetStore struct {
	db      database
	queries *sqlcgen.Queries
}

var (
	_ port.BudgetRepository       = (*BudgetStore)(nil)
	_ port.ServiceOrderUnitOfWork = (*BudgetStore)(nil)
)

// NewBudgetStore cria o repositório; em produção, db é um *pgxpool.Pool.
func NewBudgetStore(db database) *BudgetStore {
	return &BudgetStore{db: db, queries: sqlcgen.New(db)}
}

// FindByID devolve budget.ErrNotFound se o orçamento não existir.
func (s *BudgetStore) FindByID(ctx context.Context, id uuid.UUID) (*budget.Budget, error) {
	row, err := s.queries.GetBudget(ctx, sqlcgen.GetBudgetParams{ID: id})
	if err != nil {
		return nil, fmt.Errorf("get budget %s: %w", id, translate(err))
	}

	return load(ctx, s.queries, row)
}

// FindCurrent devolve o orçamento não substituído da OS, ou budget.ErrNotFound.
func (s *BudgetStore) FindCurrent(ctx context.Context, serviceOrderID string) (*budget.Budget, error) {
	return findCurrent(ctx, s.queries, serviceOrderID)
}

// Update grava a mudança de estado com lock otimista. O agregado continua com a versão
// lida: para mudá-lo de novo, é preciso relê-lo.
func (s *BudgetStore) Update(ctx context.Context, b *budget.Budget) error {
	return update(ctx, s.queries, b)
}

// WithServiceOrder roda fn numa transação que segura o lock consultivo da OS. Outra
// chamada para a mesma OS espera o COMMIT ou o ROLLBACK desta.
func (s *BudgetStore) WithServiceOrder(ctx context.Context, serviceOrderID string, fn func(port.ServiceOrderTx) error) error {
	return pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		queries := s.queries.WithTx(tx)
		if err := queries.LockServiceOrder(ctx, sqlcgen.LockServiceOrderParams{ServiceOrderID: serviceOrderID}); err != nil {
			return fmt.Errorf("lock service order %s: %w", serviceOrderID, err)
		}

		return fn(&serviceOrderTx{queries: queries, serviceOrderID: serviceOrderID})
	})
}

// serviceOrderTx são as operações sobre uma OS dentro da transação de WithServiceOrder.
type serviceOrderTx struct {
	queries        *sqlcgen.Queries
	serviceOrderID string
}

func (tx *serviceOrderTx) IsCanceled(ctx context.Context) (bool, error) {
	canceled, err := tx.queries.IsServiceOrderCanceled(ctx, sqlcgen.IsServiceOrderCanceledParams{ServiceOrderID: tx.serviceOrderID})
	if err != nil {
		return false, fmt.Errorf("check cancellation of service order %s: %w", tx.serviceOrderID, err)
	}

	return canceled, nil
}

func (tx *serviceOrderTx) MarkCanceled(ctx context.Context, at time.Time) error {
	err := tx.queries.MarkServiceOrderCanceled(ctx, sqlcgen.MarkServiceOrderCanceledParams{
		ServiceOrderID: tx.serviceOrderID,
		CanceledAt:     at,
	})
	if err != nil {
		return fmt.Errorf("mark service order %s canceled: %w", tx.serviceOrderID, err)
	}

	return nil
}

func (tx *serviceOrderTx) FindCurrent(ctx context.Context) (*budget.Budget, error) {
	return findCurrent(ctx, tx.queries, tx.serviceOrderID)
}

// Insert grava o orçamento e os itens. Corre sempre dentro da transação de
// WithServiceOrder, que desfaz tudo se um item falhar.
func (tx *serviceOrderTx) Insert(ctx context.Context, b *budget.Budget) error {
	if err := tx.checkServiceOrder(b); err != nil {
		return err
	}
	params, err := insertParams(b)
	if err != nil {
		return err
	}
	if err := tx.queries.InsertBudget(ctx, params); err != nil {
		return fmt.Errorf("insert budget %s: %w", b.ID(), translate(err))
	}

	for i, item := range b.Items() {
		// Os limites do domínio (até 100 itens e 9.999 unidades) cabem nos tipos do banco;
		// a conferência só protege contra uma mudança futura nesses limites.
		position, err := toInt16("items", i)
		if err != nil {
			return err
		}
		quantity, err := toInt32("items.quantity", item.Quantity())
		if err != nil {
			return err
		}
		err = tx.queries.InsertBudgetItem(ctx, sqlcgen.InsertBudgetItemParams{
			BudgetID:       b.ID(),
			Position:       position,
			Type:           string(item.Type()),
			ReferenceID:    item.ReferenceID(),
			Description:    item.Description(),
			Quantity:       quantity,
			UnitPriceCents: item.UnitPrice().Int64(),
		})
		if err != nil {
			return fmt.Errorf("insert item %d of budget %s: %w", i, b.ID(), translate(err))
		}
	}

	return nil
}

func (tx *serviceOrderTx) Update(ctx context.Context, b *budget.Budget) error {
	if err := tx.checkServiceOrder(b); err != nil {
		return err
	}

	return update(ctx, tx.queries, b)
}

// checkServiceOrder impede gravar o orçamento de outra OS, que ficaria fora do lock
// desta transação. É erro de quem chama, não do cliente.
func (tx *serviceOrderTx) checkServiceOrder(b *budget.Budget) error {
	if b.ServiceOrderID() != tx.serviceOrderID {
		return fmt.Errorf("budget %s belongs to service order %s, not to the locked %s",
			b.ID(), b.ServiceOrderID(), tx.serviceOrderID)
	}

	return nil
}

func findCurrent(ctx context.Context, queries *sqlcgen.Queries, serviceOrderID string) (*budget.Budget, error) {
	row, err := queries.GetCurrentBudget(ctx, sqlcgen.GetCurrentBudgetParams{ServiceOrderID: serviceOrderID})
	if err != nil {
		return nil, fmt.Errorf("get current budget of service order %s: %w", serviceOrderID, translate(err))
	}

	return load(ctx, queries, row)
}

func update(ctx context.Context, queries *sqlcgen.Queries, b *budget.Budget) error {
	version, err := toInt32("version", b.Version())
	if err != nil {
		return err
	}

	rows, err := queries.UpdateBudget(ctx, sqlcgen.UpdateBudgetParams{
		ID:              b.ID(),
		Version:         version,
		Status:          string(b.StoredStatus()),
		RejectionReason: optionalReason(b.RejectionReason()),
		ApprovedAt:      optionalTime(b.ApprovedAt()),
		RejectedAt:      optionalTime(b.RejectedAt()),
		CanceledAt:      optionalTime(b.CanceledAt()),
		SupersededAt:    optionalTime(b.SupersededAt()),
	})
	if err != nil {
		return fmt.Errorf("update budget %s: %w", b.ID(), translate(err))
	}
	// Zero linhas: outra gravação mudou a versão, ou o orçamento sumiu. Nos dois casos, o
	// que foi lido não vale mais.
	if rows == 0 {
		return fmt.Errorf("update budget %s version %d: %w", b.ID(), b.Version(), budget.ErrConflict)
	}

	return nil
}

// load junta a linha do orçamento com os itens dele.
func load(ctx context.Context, queries *sqlcgen.Queries, row sqlcgen.Budget) (*budget.Budget, error) {
	rows, err := queries.ListBudgetItems(ctx, sqlcgen.ListBudgetItemsParams{BudgetID: row.ID})
	if err != nil {
		return nil, fmt.Errorf("list items of budget %s: %w", row.ID, err)
	}

	items := make([]budget.Item, 0, len(rows))
	for _, item := range rows {
		items = append(items, budget.RehydrateItem(budget.ItemParams{
			Type:           budget.ItemType(item.Type),
			ReferenceID:    item.ReferenceID,
			Description:    item.Description,
			Quantity:       int(item.Quantity),
			UnitPriceCents: money.Cents(item.UnitPriceCents),
		}))
	}

	var reason budget.RejectionReason
	if row.RejectionReason != nil {
		reason = budget.RejectionReason(*row.RejectionReason)
	}

	return budget.Rehydrate(budget.RehydrateParams{
		ID:              row.ID,
		ServiceOrderID:  row.ServiceOrderID,
		CustomerID:      row.CustomerID,
		Revision:        int(row.Revision),
		Items:           items,
		Total:           money.Cents(row.TotalCents),
		Status:          budget.Status(row.Status),
		RejectionReason: reason,
		CreatedAt:       row.CreatedAt.UTC(),
		ValidUntil:      row.ValidUntil.UTC(),
		ApprovedAt:      fromOptionalTime(row.ApprovedAt),
		RejectedAt:      fromOptionalTime(row.RejectedAt),
		CanceledAt:      fromOptionalTime(row.CanceledAt),
		SupersededAt:    fromOptionalTime(row.SupersededAt),
		Version:         int(row.Version),
	}), nil
}

func insertParams(b *budget.Budget) (sqlcgen.InsertBudgetParams, error) {
	revision, err := toInt32("revision", b.Revision())
	if err != nil {
		return sqlcgen.InsertBudgetParams{}, err
	}
	version, err := toInt32("version", b.Version())
	if err != nil {
		return sqlcgen.InsertBudgetParams{}, err
	}

	return sqlcgen.InsertBudgetParams{
		ID:              b.ID(),
		ServiceOrderID:  b.ServiceOrderID(),
		CustomerID:      b.CustomerID(),
		Revision:        revision,
		Status:          string(b.StoredStatus()),
		TotalCents:      b.Total().Int64(),
		RejectionReason: optionalReason(b.RejectionReason()),
		CreatedAt:       b.CreatedAt(),
		ValidUntil:      b.ValidUntil(),
		ApprovedAt:      optionalTime(b.ApprovedAt()),
		RejectedAt:      optionalTime(b.RejectedAt()),
		CanceledAt:      optionalTime(b.CanceledAt()),
		SupersededAt:    optionalTime(b.SupersededAt()),
		Version:         version,
	}, nil
}

// translate troca os erros do pgx pelos do domínio: o serviço não conhece o pgx.
func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return budget.ErrNotFound
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		// Outra revisão atual da mesma OS, ou a mesma revisão repetida (RN-03).
		return fmt.Errorf("%w: %s", budget.ErrConflict, pgErr.ConstraintName)
	}

	return err
}

// optionalTime converte a convenção do domínio (zero = não ocorreu) em NULL. Gravar o
// instante zerado no lugar de NULL quebraria o índice parcial da RN-03.
func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}

	return &t
}

func fromOptionalTime(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}

	return t.UTC()
}

func optionalReason(r budget.RejectionReason) *string {
	if r == "" {
		return nil
	}
	s := string(r)

	return &s
}

func toInt32(field string, v int) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, &budget.ValidationError{Field: field, Reason: "is out of range"}
	}

	return int32(v), nil
}

func toInt16(field string, v int) (int16, error) {
	if v < math.MinInt16 || v > math.MaxInt16 {
		return 0, &budget.ValidationError{Field: field, Reason: "is out of range"}
	}

	return int16(v), nil
}
