package port

import (
	"context"
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
)

// HealthProbe confere se uma dependência externa responde.
type HealthProbe interface {
	// Name identifica a dependência no log.
	Name() string
	// Check deve respeitar o prazo de ctx.
	Check(ctx context.Context) error
}

// BudgetRepository lê e atualiza orçamentos fora da unidade de trabalho da OS.
type BudgetRepository interface {
	// FindByID devolve budget.ErrNotFound se o orçamento não existir.
	FindByID(ctx context.Context, id uuid.UUID) (*budget.Budget, error)
	// FindCurrent devolve o orçamento não substituído da OS, ou budget.ErrNotFound.
	FindCurrent(ctx context.Context, serviceOrderID string) (*budget.Budget, error)
	// Update grava o orçamento se a versão gravada ainda for a da leitura, e a avança.
	// Senão, devolve budget.ErrConflict.
	Update(ctx context.Context, b *budget.Budget) error
}

// ServiceOrderUnitOfWork roda uma operação sobre a OS numa transação, uma de cada vez por
// OS. Criar e cancelar passam por ela, para que um não deixe de ver o que o outro gravou.
type ServiceOrderUnitOfWork interface {
	// WithServiceOrder confirma a transação se fn devolver nil e a desfaz se devolver erro.
	WithServiceOrder(ctx context.Context, serviceOrderID string, fn func(ServiceOrderTx) error) error
}

// ServiceOrderTx são as operações sobre uma OS dentro da unidade de trabalho.
type ServiceOrderTx interface {
	// IsCanceled diz se o cancelamento da OS já foi guardado.
	IsCanceled(ctx context.Context) (bool, error)
	// MarkCanceled guarda o cancelamento da OS. Repetir não muda nada.
	MarkCanceled(ctx context.Context, at time.Time) error
	// FindCurrent devolve o orçamento não substituído da OS, ou budget.ErrNotFound.
	FindCurrent(ctx context.Context) (*budget.Budget, error)
	// Insert grava um orçamento novo. Devolve budget.ErrConflict se a OS já tiver outro
	// orçamento atual ou a mesma revisão.
	Insert(ctx context.Context, b *budget.Budget) error
	// Update tem a mesma regra de versão de BudgetRepository.Update.
	Update(ctx context.Context, b *budget.Budget) error
}
