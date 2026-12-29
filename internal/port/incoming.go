// Package port define as interfaces entre o núcleo do serviço e o mundo externo: as de
// entrada, que o serviço oferece, e as de saída, de que ele precisa.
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

// ReadinessChecker diz se o serviço consegue atender requisições.
type ReadinessChecker interface {
	// Ready devolve nil se o serviço estiver pronto. Senão, devolve um ProbeError por
	// sonda que falhou, unidos com errors.Join.
	Ready(ctx context.Context) error
}

// ProbeError é a falha de uma sonda. O nome fica separado do erro para sair num campo
// próprio do log.
type ProbeError struct {
	Probe string
	Err   error
}

func (e *ProbeError) Error() string { return e.Probe + ": " + e.Err.Error() }

func (e *ProbeError) Unwrap() error { return e.Err }

// ErrForbidden indica que quem chamou é conhecido, mas o papel dele não permite a operação.
var ErrForbidden = errors.New("forbidden")

// ActorKind diz se quem chama é cliente ou funcionário.
type ActorKind string

// Tipos de quem chama.
const (
	ActorCustomer ActorKind = "customer"
	ActorEmployee ActorKind = "employee"
)

// Papéis de funcionário, os mesmos do JWT da Fase 3.
const (
	RoleAttendant = "ATTENDANT"
	RoleMechanic  = "MECHANIC"
	RoleAdmin     = "ADMIN"
)

// Actor é quem chama o caso de uso, segundo o token. O Subject do cliente é o ID dele.
type Actor struct {
	Subject string
	Kind    ActorKind
	Role    string // vazio para cliente
}

// BudgetQueries consulta orçamentos (RF-03).
type BudgetQueries interface {
	// Get devolve o orçamento pelo ID.
	Get(ctx context.Context, actor Actor, id uuid.UUID) (BudgetView, error)
	// GetCurrent devolve o orçamento da revisão atual da OS.
	GetCurrent(ctx context.Context, actor Actor, serviceOrderID string) (BudgetView, error)
}

// BudgetDecisions registra a resposta do cliente (RF-04, RF-05).
type BudgetDecisions interface {
	Approve(ctx context.Context, actor Actor, id uuid.UUID) (BudgetView, error)
	Reject(ctx context.Context, actor Actor, id uuid.UUID, reason budget.RejectionReason) (BudgetView, error)
}

// ServiceOrderEvents reage ao que acontece com a OS (RF-01, RF-02, RF-07). Nesta spec, quem
// chama são as rotas de desenvolvimento; na de eventos, os consumidores de
// os.service-order.priced e os.service-order.canceled.
type ServiceOrderEvents interface {
	// Price cria o orçamento da revisão. Com uma revisão igual ou menor que a atual, devolve
	// a atual e created false.
	Price(ctx context.Context, in PricedServiceOrder) (view BudgetView, created bool, err error)
	// Cancel guarda o cancelamento da OS e cancela o orçamento atual, se houver.
	Cancel(ctx context.Context, serviceOrderID string) error
}

// PricedServiceOrder são os dados da OS precificada.
type PricedServiceOrder struct {
	ServiceOrderID string
	CustomerID     string
	Revision       int
	Items          []budget.ItemParams
}

// BudgetView é o orçamento visto de fora. Não traz o ID do cliente nem a versão.
type BudgetView struct {
	ID              uuid.UUID
	ServiceOrderID  string
	Revision        int
	Status          budget.Status // já considera a validade
	Current         bool          // false quando uma revisão mais nova o substituiu
	Items           []BudgetItemView
	TotalCents      money.Cents
	CreatedAt       time.Time
	ValidUntil      time.Time
	ApprovedAt      *time.Time
	RejectedAt      *time.Time
	RejectionReason *budget.RejectionReason
	CanceledAt      *time.Time
}

// BudgetItemView é um item do orçamento visto de fora.
type BudgetItemView struct {
	Type           budget.ItemType
	ReferenceID    string
	Description    string
	Quantity       int
	UnitPriceCents money.Cents
}

// PaymentCases cobra o orçamento aprovado e consulta o pagamento (RF-01, RF-02).
type PaymentCases interface {
	// Create cobra o orçamento. Com a cobrança já criada, devolve a mesma e created false. O
	// e-mail só passa pela memória, a caminho do gateway.
	Create(ctx context.Context, actor Actor, budgetID uuid.UUID, email payment.Email) (view PaymentView, created bool, err error)
	// Get devolve o pagamento pelo ID.
	Get(ctx context.Context, actor Actor, id uuid.UUID) (PaymentView, error)
	// GetByBudget devolve o pagamento do orçamento.
	GetByBudget(ctx context.Context, actor Actor, budgetID uuid.UUID) (PaymentView, error)
}

// PaymentView é o pagamento visto de fora. Não traz o cliente nem a cobrança do gateway.
type PaymentView struct {
	ID            uuid.UUID
	BudgetID      uuid.UUID
	Status        payment.Status
	FailureReason *payment.FailureReason
	AmountCents   money.Cents
	CreatedAt     time.Time
	ExpiresAt     time.Time
	ApprovedAt    *time.Time // quando o Billing soube que o dinheiro entrou
	FailedAt      *time.Time
	RefundedAt    *time.Time
	// Só preenchidos enquanto o cliente ainda deve pagar.
	QRCode       string
	QRCodeBase64 string
	TicketURL    string
}

// PaymentNotifications recebe o aviso de que uma cobrança mudou (RF-03).
type PaymentNotifications interface {
	// Notify antecipa a conferência. Uma cobrança desconhecida não é erro.
	Notify(ctx context.Context, chargeID string) error
}

// PaymentReconciler confere os pagamentos no gateway (RF-04 a RF-07).
type PaymentReconciler interface {
	// ReconcileDue confere os pagamentos agendados até não haver mais nenhum vencido.
	ReconcileDue(ctx context.Context) (done int, err error)
	// Reconcile confere um pagamento agora e devolve como ele ficou.
	Reconcile(ctx context.Context, id uuid.UUID) (PaymentView, error)
}
