package payment_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
)

func TestValidationErrorIsErrInvalidForRF01(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("create payment: %w", &payment.ValidationError{Field: "payerEmail", Reason: "must be valid"})

	assert.ErrorIs(t, err, payment.ErrInvalid)
	assert.NotErrorIs(t, err, payment.ErrConflict)
	assert.EqualError(t, err, "create payment: invalid payerEmail: must be valid")
}

func TestErrorsAreDistinctForRN01(t *testing.T) {
	t.Parallel()

	all := []error{payment.ErrNotFound, payment.ErrInvalid, payment.ErrConflict, payment.ErrBudgetNotApproved}

	for i, a := range all {
		for j, b := range all {
			assert.Equal(t, i == j, errors.Is(a, b), "RN-01 %v vs %v", a, b)
		}
	}
}
