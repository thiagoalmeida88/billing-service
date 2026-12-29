package mercadopago

import (
	"github.com/mercadopago/sdk-go/pkg/order"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
)

// chargeStatus traduz o estado da order (TechSpec §4). O que não está na tabela é
// desconhecido: na dúvida, o Billing não aprova nem falha o pagamento.
func chargeStatus(o *order.Response) payment.ChargeStatus {
	if o.Status == "refunded" || o.StatusDetail == "refunded" {
		return payment.ChargeRefunded
	}

	switch o.Status {
	case "action_required", "created", "processing":
		return payment.ChargeWaiting
	case "processed":
		if o.StatusDetail == "accredited" {
			return payment.ChargePaid
		}
	case "expired":
		return payment.ChargeExpired
	case "canceled", "failed":
		if o.StatusDetail == "expired" || firstPayment(o).StatusDetail == "expired" {
			return payment.ChargeExpired
		}

		return payment.ChargeCanceled
	}

	return payment.ChargeUnknown
}

// firstPayment devolve o Pix da order: o Billing só cria orders com um pagamento.
func firstPayment(o *order.Response) order.PaymentResponse {
	if len(o.Transactions.Payments) == 0 {
		return order.PaymentResponse{}
	}

	return o.Transactions.Payments[0]
}
