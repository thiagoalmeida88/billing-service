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
