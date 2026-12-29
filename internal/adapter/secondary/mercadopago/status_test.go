package mercadopago

import (
	"testing"

	"github.com/mercadopago/sdk-go/pkg/order"
	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
)

func TestChargeStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status, detail, paymentDetail string
		want                          payment.ChargeStatus
	}{
		{status: "action_required", detail: "waiting_transfer", want: payment.ChargeWaiting},
		{status: "created", detail: "created", want: payment.ChargeWaiting},
		{status: "processing", detail: "in_process", want: payment.ChargeWaiting},
		{status: "processed", detail: "accredited", want: payment.ChargePaid},
		{status: "processed", detail: "partially_refunded", want: payment.ChargeUnknown},
		{status: "processed", detail: "refunded", want: payment.ChargeRefunded},
		{status: "refunded", detail: "refunded", want: payment.ChargeRefunded},
		{status: "canceled", detail: "canceled", paymentDetail: "canceled_transaction", want: payment.ChargeCanceled},
		{status: "canceled", detail: "expired", want: payment.ChargeExpired},
		{status: "canceled", detail: "canceled", paymentDetail: "expired", want: payment.ChargeExpired},
		{status: "failed", detail: "failed", want: payment.ChargeCanceled},
		{status: "failed", detail: "expired", want: payment.ChargeExpired},
		{status: "expired", detail: "expired", want: payment.ChargeExpired},
		{status: "charged_back", detail: "in_process", want: payment.ChargeUnknown},
		{want: payment.ChargeUnknown},
	}

	for _, tc := range tests {
		t.Run("RN-03 "+tc.status+"/"+tc.detail+"/"+tc.paymentDetail, func(t *testing.T) {
			t.Parallel()

			o := &order.Response{Status: tc.status, StatusDetail: tc.detail}
			if tc.paymentDetail != "" {
				o.Transactions.Payments = []order.PaymentResponse{{StatusDetail: tc.paymentDetail}}
			}

			assert.Equal(t, tc.want, chargeStatus(o))
		})
	}
}
