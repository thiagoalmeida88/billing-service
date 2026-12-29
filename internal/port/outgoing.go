package port

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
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

	// FindBudget devolve um orçamento da OS, substituído ou não, ou budget.ErrNotFound.
	FindBudget(ctx context.Context, id uuid.UUID) (*budget.Budget, error)
	// FindPayment devolve o pagamento do orçamento, ou payment.ErrNotFound.
	FindPayment(ctx context.Context, budgetID uuid.UUID) (*payment.Payment, error)
	// ListPayments devolve os pagamentos de todas as revisões da OS.
	ListPayments(ctx context.Context) ([]*payment.Payment, error)
	// InsertPayment devolve payment.ErrConflict se o orçamento já tiver pagamento (RN-02).
	InsertPayment(ctx context.Context, p *payment.Payment) error
	// UpdatePayment grava se a versão gravada ainda for a da leitura, e a avança. Senão,
	// devolve payment.ErrConflict.
	UpdatePayment(ctx context.Context, p *payment.Payment) error
}

// PaymentRepository lê os pagamentos e cuida da agenda de conferência deles.
type PaymentRepository interface {
	// FindByID devolve payment.ErrNotFound se o pagamento não existir.
	FindByID(ctx context.Context, id uuid.UUID) (*payment.Payment, error)
	// FindByBudget devolve payment.ErrNotFound se o orçamento não tiver pagamento.
	FindByBudget(ctx context.Context, budgetID uuid.UUID) (*payment.Payment, error)
	// Schedule marca a conferência da cobrança e avança a versão, para que uma conferência em
	// andamento não apague o pedido. Um estorno pendente mantém a própria agenda, porque cada
	// conferência dele gasta uma tentativa. Devolve payment.ErrNotFound se a cobrança não for
	// conhecida.
	Schedule(ctx context.Context, chargeID string, at time.Time) error
	// ClaimDue reserva até leaseUntil um pagamento com a conferência vencida em now, ou
	// devolve false. Duas chamadas simultâneas nunca reservam o mesmo.
	ClaimDue(ctx context.Context, now, leaseUntil time.Time) (uuid.UUID, bool, error)
}

// Erros do gateway de pagamento. A mensagem de quem os envolve traz só a operação e o status:
// o corpo da resposta pode repetir o e-mail do pagador (RNF-02).
var (
	// ErrGatewayUnavailable indica que não se sabe se a operação aconteceu: rede, prazo, falha
	// do gateway ou circuito aberto. Repetir com a mesma chave é seguro.
	ErrGatewayUnavailable = errors.New("payment gateway unavailable")
	// ErrChargeRejected indica que o gateway recusou os dados: nada foi criado nem mudado.
	ErrChargeRejected = errors.New("payment gateway rejected the request")
	// ErrChargeConflict indica que o estado da cobrança, ou a chave já usada, impede a operação.
	ErrChargeConflict = errors.New("charge conflict")
	// ErrChargeNotFound indica que o gateway não conhece a cobrança, ou ainda não a mostra na
	// busca: uma recém-criada leva alguns segundos.
	ErrChargeNotFound = errors.New("charge not found")
)

// NewCharge são os dados para criar a cobrança.
type NewCharge struct {
	// Reference identifica a tentativa no gateway, para o FindCharge.
	Reference string
	Amount    money.Cents
	Email     payment.Email
	Key       string // chave de idempotência
}

// PaymentGateway é o Mercado Pago, ou o simulador. Nenhuma chamada pode acontecer dentro da
// unidade de trabalho da OS.
type PaymentGateway interface {
	// CreateCharge cria a cobrança. Repetir a mesma chave com os mesmos dados devolve a mesma
	// cobrança; com dados diferentes, ErrChargeConflict.
	CreateCharge(ctx context.Context, in NewCharge) (payment.Charge, error)
	// FindCharge busca pela referência a cobrança criada depois de since: recupera a que teve a
	// resposta perdida. Entre várias, prefere a paga e depois a aberta.
	FindCharge(ctx context.Context, reference string, since time.Time) (payment.Charge, error)
	// GetCharge devolve o estado atual da cobrança.
	GetCharge(ctx context.Context, chargeID string) (payment.Charge, error)
	// CancelCharge cancela a cobrança ainda não paga.
	CancelCharge(ctx context.Context, chargeID, key string) error
	// RefundCharge estorna a cobrança paga por inteiro.
	RefundCharge(ctx context.Context, chargeID, key string) error
}
