package payment

import (
	"time"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

// ChargeStatus é o estado da cobrança no Mercado Pago, já traduzido.
type ChargeStatus string

// Estados da cobrança. UNKNOWN é um estado que o Billing não conhece: nada muda por causa
// dele, e a conferência continua.
const (
	ChargeWaiting  ChargeStatus = "WAITING"
	ChargePaid     ChargeStatus = "PAID"
	ChargeExpired  ChargeStatus = "EXPIRED"
	ChargeCanceled ChargeStatus = "CANCELED"
	ChargeRefunded ChargeStatus = "REFUNDED"
	ChargeUnknown  ChargeStatus = "UNKNOWN"
)

// Charge é o retrato da cobrança no instante em que foi consultada.
type Charge struct {
	ID           string
	Status       ChargeStatus
	PaidCents    money.Cents // só vale com a cobrança paga
	ExpiresAt    time.Time
	QRCode       string // o "copia e cola"
	QRCodeBase64 string // a imagem
	TicketURL    string
}

// Dead diz se a cobrança acabou sem ser paga.
func (c Charge) Dead() bool { return c.Status == ChargeExpired || c.Status == ChargeCanceled }
