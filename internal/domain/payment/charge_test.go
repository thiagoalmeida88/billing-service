package payment_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
)

func TestChargeDeadForRF01(t *testing.T) {
	t.Parallel()

	want := map[payment.ChargeStatus]bool{
		payment.ChargeWaiting: false, payment.ChargePaid: false, payment.ChargeExpired: true,
		payment.ChargeCanceled: true, payment.ChargeRefunded: false, payment.ChargeUnknown: false,
	}
	for status, dead := range want {
		assert.Equal(t, dead, payment.Charge{Status: status}.Dead(), "RF-01 %s", status)
	}
}
