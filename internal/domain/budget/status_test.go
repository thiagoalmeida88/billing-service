package budget_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
)

func TestStatusValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status budget.Status
		want   bool
	}{
		{name: "RN-01 PENDING_APPROVAL is known", status: budget.StatusPendingApproval, want: true},
		{name: "RN-01 APPROVED is known", status: budget.StatusApproved, want: true},
		{name: "RN-01 REJECTED is known", status: budget.StatusRejected, want: true},
		{name: "RN-01 EXPIRED is known", status: budget.StatusExpired, want: true},
		{name: "RN-01 CANCELED is known", status: budget.StatusCanceled, want: true},
		{name: "RN-01 an unknown status is not valid", status: "DRAFT"},
		{name: "RN-01 an empty status is not valid", status: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, tc.status.Valid())
		})
	}
}

func TestRejectionReasonValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		reason budget.RejectionReason
		want   bool
	}{
		{name: "RF-05 PRICE_TOO_HIGH is in the list", reason: budget.ReasonPriceTooHigh, want: true},
		{name: "RF-05 NOT_NOW is in the list", reason: budget.ReasonNotNow, want: true},
		{name: "RF-05 ELSEWHERE is in the list", reason: budget.ReasonElsewhere, want: true},
		{name: "RF-05 OTHER is in the list", reason: budget.ReasonOther, want: true},
		{name: "RF-05 the comparison is case sensitive", reason: "price_too_high"},
		{name: "RF-05 an empty reason is not valid", reason: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, tc.reason.Valid())
		})
	}
}

func TestItemTypeValid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		itemType budget.ItemType
		want     bool
	}{
		{name: "RF-01 SERVICE is known", itemType: budget.ItemService, want: true},
		{name: "RF-01 PART is known", itemType: budget.ItemPart, want: true},
		{name: "RF-01 an unknown type is not valid", itemType: "TOOL"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, tc.itemType.Valid())
		})
	}
}
