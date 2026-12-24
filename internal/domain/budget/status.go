package budget

import "slices"

// Status é o estado do orçamento (RN-01).
type Status string

// Estados do orçamento. Só PENDING_APPROVAL aceita aprovação ou recusa.
const (
	StatusPendingApproval Status = "PENDING_APPROVAL"
	StatusApproved        Status = "APPROVED"
	StatusRejected        Status = "REJECTED"
	StatusExpired         Status = "EXPIRED"
	StatusCanceled        Status = "CANCELED"
)

// Valid diz se o estado é um dos conhecidos.
func (s Status) Valid() bool {
	return slices.Contains([]Status{
		StatusPendingApproval, StatusApproved, StatusRejected, StatusExpired, StatusCanceled,
	}, s)
}

// RejectionReason é o motivo da recusa, de uma lista fixa (RF-05). Não há texto livre,
// para que nenhum dado pessoal chegue ao Billing por esse campo.
type RejectionReason string

// Motivos de recusa aceitos.
const (
	ReasonPriceTooHigh RejectionReason = "PRICE_TOO_HIGH"
	ReasonNotNow       RejectionReason = "NOT_NOW"
	ReasonElsewhere    RejectionReason = "ELSEWHERE"
	ReasonOther        RejectionReason = "OTHER"
)

// Valid diz se o motivo é um dos da lista.
func (r RejectionReason) Valid() bool {
	return slices.Contains([]RejectionReason{ReasonPriceTooHigh, ReasonNotNow, ReasonElsewhere, ReasonOther}, r)
}

// ItemType diz se o item é um serviço ou uma peça.
type ItemType string

// Tipos de item, os mesmos do evento os.service-order.priced.
const (
	ItemService ItemType = "SERVICE"
	ItemPart    ItemType = "PART"
)

// Valid diz se o tipo é um dos conhecidos.
func (t ItemType) Valid() bool {
	return t == ItemService || t == ItemPart
}
