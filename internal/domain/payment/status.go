package payment

import "slices"

// Status é o estado do pagamento (RN-01).
type Status string

// Estados do pagamento. FAILED e REFUND_FAILED ainda podem mudar, pelo que o Mercado Pago
// mostrar depois; só REFUNDED é definitivo.
const (
	StatusPending       Status = "PENDING"
	StatusApproved      Status = "APPROVED"
	StatusFailed        Status = "FAILED"
	StatusRefundPending Status = "REFUND_PENDING"
	StatusRefunded      Status = "REFUNDED"
	StatusRefundFailed  Status = "REFUND_FAILED"
)

// Valid diz se o estado é um dos conhecidos.
func (s Status) Valid() bool {
	return slices.Contains([]Status{
		StatusPending, StatusApproved, StatusFailed, StatusRefundPending, StatusRefunded, StatusRefundFailed,
	}, s)
}

// FailureReason é o motivo de o pagamento ter falhado (RF-05).
type FailureReason string

// Motivos de falha.
const (
	ReasonExpired  FailureReason = "EXPIRED"
	ReasonCanceled FailureReason = "CANCELED"
)

// Valid diz se o motivo é um dos conhecidos.
func (r FailureReason) Valid() bool {
	return r == ReasonExpired || r == ReasonCanceled
}
