// Package budget é o orçamento da OS: os itens precificados, o total, a validade e as
// decisões do cliente.
package budget

import (
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

const maxItems = 100

// zeroNow protege a convenção de que um instante zerado significa "não ocorreu": gravar
// um instante zerado apagaria a mudança. Só um relógio mal configurado chega aqui. É uma
// função, e não uma variável, para que quem recebe o erro não altere um valor compartilhado.
func zeroNow() error { return invalid("now", "must not be empty") }

// NewParams são os dados para criar o orçamento de uma revisão da OS.
type NewParams struct {
	ID             uuid.UUID
	ServiceOrderID string
	CustomerID     string
	Revision       int
	Items          []ItemParams
	Now            time.Time
	Validity       time.Duration
}

// RehydrateParams são os dados de um orçamento gravado.
type RehydrateParams struct {
	ID              uuid.UUID
	ServiceOrderID  string
	CustomerID      string
	Revision        int
	Items           []Item
	Total           money.Cents
	Status          Status
	RejectionReason RejectionReason
	CreatedAt       time.Time
	ValidUntil      time.Time
	ApprovedAt      time.Time
	RejectedAt      time.Time
	CanceledAt      time.Time
	SupersededAt    time.Time
	Version         int
}

// Budget é o orçamento de uma revisão da OS. Cada revisão tem um ID próprio; a mais nova
// substitui a anterior, que fica no histórico (RN-03). Os instantes zerados não ocorreram.
type Budget struct {
	id              uuid.UUID
	serviceOrderID  string
	customerID      string
	revision        int
	items           []Item
	total           money.Cents
	status          Status
	rejectionReason RejectionReason
	createdAt       time.Time
	validUntil      time.Time
	approvedAt      time.Time
	rejectedAt      time.Time
	canceledAt      time.Time
	supersededAt    time.Time
	version         int
}

// New cria o orçamento aguardando aprovação, com o total calculado e a validade a partir
// de now (RF-01, RF-06). Devolve um *ValidationError, que satisfaz errors.Is(err,
// ErrInvalid), se algum dado for inválido.
func New(p NewParams) (*Budget, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}

	items := make([]Item, 0, len(p.Items))
	var total money.Cents
	for i, params := range p.Items {
		item, verr := newItem(params)
		if verr != nil {
			verr.Field = "items[" + strconv.Itoa(i) + "]." + verr.Field
			return nil, verr
		}

		subtotal, err := item.unitPrice.Mul(int64(item.quantity))
		if err == nil {
			total, err = total.Add(subtotal)
		}
		if err != nil {
			return nil, invalid("items", "total is too large")
		}
		items = append(items, item)
	}
	if total <= 0 {
		return nil, invalid("items", "total must be greater than zero")
	}

	return &Budget{
		id:             p.ID,
		serviceOrderID: p.ServiceOrderID,
		customerID:     p.CustomerID,
		revision:       p.Revision,
		items:          items,
		total:          total,
		status:         StatusPendingApproval,
		createdAt:      p.Now,
		validUntil:     p.Now.Add(p.Validity),
		version:        1,
	}, nil
}

func (p NewParams) validate() *ValidationError {
	switch {
	case p.ID == uuid.Nil():
		return invalid("id", "must not be empty")
	case !externalID.MatchString(p.ServiceOrderID):
		return invalid("serviceOrderId", externalIDRule)
	case !externalID.MatchString(p.CustomerID):
		return invalid("customerId", externalIDRule)
	case p.Revision < 1:
		return invalid("revision", "must be at least 1")
	case len(p.Items) == 0 || len(p.Items) > maxItems:
		return invalid("items", "must have 1 to 100 items")
	case p.Now.IsZero():
		return invalid("now", "must not be empty")
	case p.Validity <= 0:
		return invalid("validity", "must be greater than zero")
	}

	return nil
}

// CheckServiceOrderID confere o formato do ID da OS, para quem recebe só o ID, como o
// cancelamento. Devolve um *ValidationError.
func CheckServiceOrderID(id string) error {
	if !externalID.MatchString(id) {
		return invalid("serviceOrderId", externalIDRule)
	}

	return nil
}

// Rehydrate reconstrói um orçamento gravado, sem reaplicar as regras de criação.
func Rehydrate(p RehydrateParams) *Budget {
	return &Budget{
		id:              p.ID,
		serviceOrderID:  p.ServiceOrderID,
		customerID:      p.CustomerID,
		revision:        p.Revision,
		items:           slices.Clone(p.Items),
		total:           p.Total,
		status:          p.Status,
		rejectionReason: p.RejectionReason,
		createdAt:       p.CreatedAt,
		validUntil:      p.ValidUntil,
		approvedAt:      p.ApprovedAt,
		rejectedAt:      p.RejectedAt,
		canceledAt:      p.CanceledAt,
		supersededAt:    p.SupersededAt,
		version:         p.Version,
	}
}

// Status devolve o estado em now. Um orçamento aguardando aprovação depois da validade
// está expirado, mesmo que o estado gravado ainda não tenha mudado (RF-06).
func (b *Budget) Status(now time.Time) Status {
	if b.status == StatusPendingApproval && !now.Before(b.validUntil) {
		return StatusExpired
	}

	return b.status
}

// StoredStatus devolve o estado como deve ser gravado, sem aplicar a validade. Serve para a
// persistência; para mostrar o orçamento, use Status(now).
func (b *Budget) StoredStatus() Status { return b.status }

// Approve aprova o orçamento (RF-04). Aprovar de novo não muda nada e devolve changed
// false. Devolve ErrSuperseded, ErrExpired ou ErrInvalidTransition se o orçamento não
// puder mais ser aprovado.
func (b *Budget) Approve(now time.Time) (changed bool, err error) {
	if now.IsZero() {
		return false, zeroNow()
	}
	if b.status == StatusApproved {
		return false, nil
	}
	if err := b.checkDecidable(now); err != nil {
		return false, err
	}

	b.status = StatusApproved
	b.approvedAt = now

	return true, nil
}

// Reject recusa o orçamento com um motivo da lista (RF-05). Recusar de novo com o mesmo
// motivo não muda nada e devolve changed false; com outro motivo, devolve
// ErrInvalidTransition.
func (b *Budget) Reject(reason RejectionReason, now time.Time) (changed bool, err error) {
	if now.IsZero() {
		return false, zeroNow()
	}
	if !reason.Valid() {
		return false, invalid("reason", "must be PRICE_TOO_HIGH, NOT_NOW, ELSEWHERE or OTHER")
	}
	if b.status == StatusRejected && b.rejectionReason == reason {
		return false, nil
	}
	if err := b.checkDecidable(now); err != nil {
		return false, err
	}

	b.status = StatusRejected
	b.rejectionReason = reason
	b.rejectedAt = now

	return true, nil
}

// checkDecidable confere se o cliente ainda pode aprovar ou recusar. A ordem importa: uma
// revisão substituída responde como substituída, mesmo que também esteja vencida.
func (b *Budget) checkDecidable(now time.Time) error {
	if b.IsSuperseded() {
		return ErrSuperseded
	}

	switch b.Status(now) {
	case StatusPendingApproval:
		return nil
	case StatusExpired:
		return ErrExpired
	default:
		return ErrInvalidTransition
	}
}

// Cancel cancela o orçamento porque a OS foi cancelada (RF-07). Um orçamento recusado não
// muda: a recusa já encerrou a revisão, e ela fica no histórico como recusada. Cancelar de
// novo também não muda nada. Nos dois casos, devolve false. O now não pode ser zero: o
// instante zerado significa "não ocorreu".
func (b *Budget) Cancel(now time.Time) (changed bool) {
	if b.status == StatusCanceled || b.status == StatusRejected {
		return false
	}

	b.status = StatusCanceled
	b.canceledAt = now

	return true
}

// CanBeReplaced devolve ErrAlreadyApproved se o orçamento estiver aprovado: uma revisão
// nova não substitui um aprovado (RF-02, RN-02).
func (b *Budget) CanBeReplaced() error {
	if b.status == StatusApproved {
		return ErrAlreadyApproved
	}

	return nil
}

// Supersede marca o orçamento como substituído por uma revisão mais nova. O estado gravado
// não muda, mas ele deixa de aceitar aprovação e recusa. Substituir de novo não muda nada.
func (b *Budget) Supersede(now time.Time) error {
	if now.IsZero() {
		return zeroNow()
	}
	if err := b.CanBeReplaced(); err != nil {
		return err
	}
	if !b.IsSuperseded() {
		b.supersededAt = now
	}

	return nil
}

// OwnedBy diz se o orçamento é do cliente informado.
func (b *Budget) OwnedBy(customerID string) bool { return b.customerID == customerID }

// IsSuperseded diz se uma revisão mais nova substituiu este orçamento.
func (b *Budget) IsSuperseded() bool { return !b.supersededAt.IsZero() }

// ID devolve o ID do orçamento.
func (b *Budget) ID() uuid.UUID { return b.id }

// ServiceOrderID devolve o ID da OS.
func (b *Budget) ServiceOrderID() string { return b.serviceOrderID }

// CustomerID devolve o ID do cliente dono do orçamento.
func (b *Budget) CustomerID() string { return b.customerID }

// Revision devolve o número da revisão da OS.
func (b *Budget) Revision() int { return b.revision }

// Items devolve uma cópia dos itens.
func (b *Budget) Items() []Item { return slices.Clone(b.items) }

// Total devolve a soma de quantidade × preço unitário dos itens (RN-04).
func (b *Budget) Total() money.Cents { return b.total }

// RejectionReason devolve o motivo da recusa, vazio se o orçamento não foi recusado.
func (b *Budget) RejectionReason() RejectionReason { return b.rejectionReason }

// CreatedAt devolve o instante da criação da revisão.
func (b *Budget) CreatedAt() time.Time { return b.createdAt }

// ValidUntil devolve o fim da validade.
func (b *Budget) ValidUntil() time.Time { return b.validUntil }

// ApprovedAt devolve o instante da aprovação, zerado se não houve.
func (b *Budget) ApprovedAt() time.Time { return b.approvedAt }

// RejectedAt devolve o instante da recusa, zerado se não houve.
func (b *Budget) RejectedAt() time.Time { return b.rejectedAt }

// CanceledAt devolve o instante do cancelamento, zerado se não houve.
func (b *Budget) CanceledAt() time.Time { return b.canceledAt }

// SupersededAt devolve o instante da substituição, zerado se não houve.
func (b *Budget) SupersededAt() time.Time { return b.supersededAt }

// Version devolve a versão gravada, usada no lock otimista. Ela é a da leitura: depois de
// gravar, quem quiser mudar o orçamento de novo precisa lê-lo outra vez.
func (b *Budget) Version() int { return b.version }
