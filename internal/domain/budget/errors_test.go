package budget_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
)

func TestValidationErrorIsErrInvalidForRF01(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("create budget: %w", &budget.ValidationError{Field: "items[0].quantity", Reason: "must be between 1 and 9999"})

	assert.ErrorIs(t, err, budget.ErrInvalid, "RF-01 every validation error is ErrInvalid")
	assert.NotErrorIs(t, err, budget.ErrConflict)
	assert.EqualError(t, err, "create budget: invalid items[0].quantity: must be between 1 and 9999")
}

func TestErrorsAreDistinctForRN01(t *testing.T) {
	t.Parallel()

	all := []error{
		budget.ErrNotFound, budget.ErrInvalid, budget.ErrInvalidTransition, budget.ErrExpired,
		budget.ErrSuperseded, budget.ErrAlreadyApproved, budget.ErrServiceOrderCanceled, budget.ErrConflict,
	}

	for i, a := range all {
		for j, b := range all {
			assert.Equal(t, i == j, errors.Is(a, b), "RN-01 %v vs %v", a, b)
		}
	}
}
