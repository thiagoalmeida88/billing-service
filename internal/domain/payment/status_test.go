package payment_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
)

func TestStatusValidForRN01(t *testing.T) {
	t.Parallel()

	for _, s := range allStatuses {
		assert.True(t, s.Valid(), "RN-01 %s", s)
	}
	for _, s := range []payment.Status{"", "PAID", "pending"} {
		assert.False(t, s.Valid(), "RN-01 %q", s)
	}
}

func TestFailureReasonValidForRF05(t *testing.T) {
	t.Parallel()

	assert.True(t, payment.ReasonExpired.Valid(), "RF-05")
	assert.True(t, payment.ReasonCanceled.Valid(), "RF-05")
	assert.False(t, payment.FailureReason("").Valid(), "RF-05")
}
