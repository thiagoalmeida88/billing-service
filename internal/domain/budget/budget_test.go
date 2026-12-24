package budget_test

import (
	"math"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

var (
	created  = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	validity = 48 * time.Hour
	// beforeDeadline é um instante antes do fim da validade.
	beforeDeadline = created.Add(validity - time.Nanosecond)
	deadline       = created.Add(validity)
	budgetID       = uuid.MustParse("019b2f3a-0000-7000-8000-000000000001")
)

// validParams é o cenário de criação do RF-01: 1 × 15000 e 2 × 5000 centavos.
func validParams() budget.NewParams {
	return budget.NewParams{
		ID:             budgetID,
		ServiceOrderID: "os-1",
		CustomerID:     "customer-a",
		Revision:       1,
		Items: []budget.ItemParams{
			{Type: budget.ItemService, ReferenceID: "svc-1", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: 15000},
			{Type: budget.ItemPart, ReferenceID: "part-1", Description: "Filtro de óleo", Quantity: 2, UnitPriceCents: 5000},
		},
		Now:      created,
		Validity: validity,
	}
}

func newBudget(t *testing.T) *budget.Budget {
	t.Helper()

	b, err := budget.New(validParams())
	require.NoError(t, err)

	return b
}

func TestNew(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 creates a pending budget with the total and 48 hours of validity", func(t *testing.T) {
		t.Parallel()

		b, err := budget.New(validParams())

		require.NoError(t, err)
		assert.Equal(t, budgetID, b.ID())
		assert.Equal(t, "os-1", b.ServiceOrderID())
		assert.Equal(t, "customer-a", b.CustomerID())
		assert.Equal(t, 1, b.Revision())
		assert.Equal(t, money.Cents(25000), b.Total())
		assert.Equal(t, budget.StatusPendingApproval, b.Status(created))
		assert.Equal(t, created, b.CreatedAt())
		assert.Equal(t, created.Add(48*time.Hour), b.ValidUntil())
		assert.Equal(t, 1, b.Version())
		assert.False(t, b.IsSuperseded())
		assert.Empty(t, b.RejectionReason())
		assert.True(t, b.ApprovedAt().IsZero())
		assert.True(t, b.RejectedAt().IsZero())
		assert.True(t, b.CanceledAt().IsZero())
		assert.True(t, b.SupersededAt().IsZero())
	})

	t.Run("RF-01 keeps the items in order", func(t *testing.T) {
		t.Parallel()

		items := newBudget(t).Items()

		require.Len(t, items, 2)
		assert.Equal(t, budget.ItemService, items[0].Type())
		assert.Equal(t, "svc-1", items[0].ReferenceID())
		assert.Equal(t, "Troca de óleo", items[0].Description())
		assert.Equal(t, 1, items[0].Quantity())
		assert.Equal(t, money.Cents(15000), items[0].UnitPrice())
		assert.Equal(t, budget.ItemPart, items[1].Type())
		assert.Equal(t, 2, items[1].Quantity())
	})

	t.Run("RN-04 accepts a free item when the total is positive", func(t *testing.T) {
		t.Parallel()

		p := validParams()
		p.Items[1].UnitPriceCents = 0

		b, err := budget.New(p)

		require.NoError(t, err)
		assert.Equal(t, money.Cents(15000), b.Total())
	})
}

func TestNewInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(*budget.NewParams)
		field  string
	}{
		{name: "RF-01 rejects an empty ID", change: func(p *budget.NewParams) { p.ID = uuid.Nil() }, field: "id"},
		{name: "RF-01 rejects an empty service order ID", change: func(p *budget.NewParams) { p.ServiceOrderID = "" }, field: "serviceOrderId"},
		{name: "RF-01 rejects a service order ID with invalid characters", change: func(p *budget.NewParams) { p.ServiceOrderID = "os 1" }, field: "serviceOrderId"},
		{name: "RF-01 rejects a service order ID longer than 64 characters", change: func(p *budget.NewParams) { p.ServiceOrderID = strings.Repeat("a", 65) }, field: "serviceOrderId"},
		{name: "RF-01 rejects an empty customer ID", change: func(p *budget.NewParams) { p.CustomerID = "" }, field: "customerId"},
		{name: "RF-01 rejects revision 0", change: func(p *budget.NewParams) { p.Revision = 0 }, field: "revision"},
		{name: "RF-01 rejects a budget without items", change: func(p *budget.NewParams) { p.Items = nil }, field: "items"},
		{name: "RF-01 rejects more than 100 items", change: func(p *budget.NewParams) { p.Items = manyItems(101) }, field: "items"},
		{name: "RF-01 rejects an empty creation time", change: func(p *budget.NewParams) { p.Now = time.Time{} }, field: "now"},
		{name: "RF-06 rejects a validity of zero", change: func(p *budget.NewParams) { p.Validity = 0 }, field: "validity"},
		{name: "RF-01 rejects an unknown item type", change: func(p *budget.NewParams) { p.Items[1].Type = "TOOL" }, field: "items[1].type"},
		{name: "RF-01 rejects an empty reference ID", change: func(p *budget.NewParams) { p.Items[0].ReferenceID = "" }, field: "items[0].referenceId"},
		{name: "RF-01 rejects a blank description", change: func(p *budget.NewParams) { p.Items[0].Description = "   " }, field: "items[0].description"},
		{name: "RF-01 rejects a description longer than 200 characters", change: func(p *budget.NewParams) { p.Items[0].Description = strings.Repeat("é", 201) }, field: "items[0].description"},
		{name: "RF-01 rejects a description that is not UTF-8", change: func(p *budget.NewParams) { p.Items[0].Description = "\xff" }, field: "items[0].description"},
		{name: "RF-01 RNF-03 rejects a description with the NUL character", change: func(p *budget.NewParams) { p.Items[0].Description = "a\x00b" }, field: "items[0].description"},
		{name: "RF-01 rejects quantity 0", change: func(p *budget.NewParams) { p.Items[0].Quantity = 0 }, field: "items[0].quantity"},
		{name: "RF-01 rejects quantity above 9999", change: func(p *budget.NewParams) { p.Items[0].Quantity = 10000 }, field: "items[0].quantity"},
		{name: "RF-01 rejects a negative unit price", change: func(p *budget.NewParams) { p.Items[0].UnitPriceCents = -1 }, field: "items[0].unitPriceCents"},
		{name: "RF-01 rejects a total of zero", change: func(p *budget.NewParams) {
			p.Items[0].UnitPriceCents = 0
			p.Items[1].UnitPriceCents = 0
		}, field: "items"},
		{name: "RNF-01 rejects a subtotal that overflows", change: func(p *budget.NewParams) {
			p.Items[0].UnitPriceCents = math.MaxInt64
			p.Items[0].Quantity = 2
		}, field: "items"},
		{name: "RNF-01 rejects a total that overflows", change: func(p *budget.NewParams) {
			p.Items[0].UnitPriceCents = math.MaxInt64
		}, field: "items"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			tc.change(&p)

			b, err := budget.New(p)

			require.Error(t, err)
			assert.Nil(t, b)
			require.ErrorIs(t, err, budget.ErrInvalid)
			var verr *budget.ValidationError
			require.ErrorAs(t, err, &verr)
			assert.Equal(t, tc.field, verr.Field)
			assert.NotEmpty(t, verr.Reason)
		})
	}
}

func TestNewAcceptsLimits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(*budget.NewParams)
	}{
		{name: "RF-01 accepts 100 items", change: func(p *budget.NewParams) { p.Items = manyItems(100) }},
		{name: "RF-01 accepts quantity 9999", change: func(p *budget.NewParams) { p.Items[0].Quantity = 9999 }},
		{name: "RF-01 accepts a description of 200 characters", change: func(p *budget.NewParams) { p.Items[0].Description = strings.Repeat("é", 200) }},
		{name: "RF-01 accepts IDs of 64 characters", change: func(p *budget.NewParams) {
			p.ServiceOrderID = strings.Repeat("a", 64)
			p.CustomerID = "A.b_c-9"
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			p := validParams()
			tc.change(&p)

			_, err := budget.New(p)

			assert.NoError(t, err)
		})
	}
}

func TestItemsReturnsACopy(t *testing.T) {
	t.Parallel()

	b := newBudget(t)
	items := b.Items()
	items[0] = budget.RehydrateItem(budget.ItemParams{Type: budget.ItemPart, Quantity: 99})

	assert.Equal(t, 1, b.Items()[0].Quantity(), "RN-04 changing the returned slice does not change the budget")
}

func TestStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(*testing.T, *budget.Budget)
		now   time.Time
		want  budget.Status
	}{
		{name: "RF-06 pending just before the deadline", now: beforeDeadline, want: budget.StatusPendingApproval},
		{name: "RF-06 expired at the deadline", now: deadline, want: budget.StatusExpired},
		{name: "RF-06 expired after the deadline", now: deadline.Add(time.Hour), want: budget.StatusExpired},
		{name: "RF-06 an approved budget does not expire", setup: approve, now: deadline, want: budget.StatusApproved},
		{name: "RF-06 a rejected budget does not expire", setup: reject, now: deadline, want: budget.StatusRejected},
		{name: "RF-06 a canceled budget does not expire", setup: cancel, now: deadline, want: budget.StatusCanceled},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			b := newBudget(t)
			if tc.setup != nil {
				tc.setup(t, b)
			}

			assert.Equal(t, tc.want, b.Status(tc.now))
		})
	}
}

func TestApprove(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		setup       func(*testing.T, *budget.Budget)
		now         time.Time
		wantErr     error
		wantChanged bool
		wantStatus  budget.Status
	}{
		{name: "RF-04 approves a pending budget within the validity", now: beforeDeadline, wantChanged: true, wantStatus: budget.StatusApproved},
		{name: "RF-04 approving again changes nothing", setup: approve, now: deadline, wantStatus: budget.StatusApproved},
		{name: "RF-06 rejects approval at the deadline", now: deadline, wantErr: budget.ErrExpired, wantStatus: budget.StatusExpired},
		{name: "RF-04 rejects approval of a rejected budget", setup: reject, now: beforeDeadline, wantErr: budget.ErrInvalidTransition, wantStatus: budget.StatusRejected},
		{name: "RF-04 rejects approval of a canceled budget", setup: cancel, now: beforeDeadline, wantErr: budget.ErrInvalidTransition, wantStatus: budget.StatusCanceled},
		{name: "RF-02 rejects approval of a superseded budget", setup: supersede, now: beforeDeadline, wantErr: budget.ErrSuperseded, wantStatus: budget.StatusPendingApproval},
		{name: "RF-02 a superseded budget answers as superseded even after the deadline", setup: supersede, now: deadline, wantErr: budget.ErrSuperseded, wantStatus: budget.StatusExpired},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			b := newBudget(t)
			if tc.setup != nil {
				tc.setup(t, b)
			}
			approvedBefore := b.ApprovedAt()

			changed, err := b.Approve(tc.now)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantChanged, changed)
			assert.Equal(t, tc.wantStatus, b.Status(tc.now))
			if tc.wantChanged {
				assert.Equal(t, tc.now, b.ApprovedAt())
			} else {
				assert.Equal(t, approvedBefore, b.ApprovedAt())
			}
		})
	}
}

func TestReject(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		setup       func(*testing.T, *budget.Budget)
		reason      budget.RejectionReason
		now         time.Time
		wantErr     error
		wantChanged bool
		wantStatus  budget.Status
		wantReason  budget.RejectionReason
	}{
		{name: "RF-05 rejects a pending budget with the reason", reason: budget.ReasonPriceTooHigh, now: beforeDeadline,
			wantChanged: true, wantStatus: budget.StatusRejected, wantReason: budget.ReasonPriceTooHigh},
		{name: "RF-05 rejecting again with the same reason changes nothing", setup: reject, reason: budget.ReasonPriceTooHigh,
			now: deadline, wantStatus: budget.StatusRejected, wantReason: budget.ReasonPriceTooHigh},
		{name: "RF-05 rejecting again with another reason is an invalid transition", setup: reject, reason: budget.ReasonOther,
			now: beforeDeadline, wantErr: budget.ErrInvalidTransition, wantStatus: budget.StatusRejected, wantReason: budget.ReasonPriceTooHigh},
		{name: "RF-05 rejects a reason outside the list", reason: "TOO_EXPENSIVE", now: beforeDeadline,
			wantErr: budget.ErrInvalid, wantStatus: budget.StatusPendingApproval},
		{name: "RF-05 rejects an empty reason", reason: "", now: beforeDeadline,
			wantErr: budget.ErrInvalid, wantStatus: budget.StatusPendingApproval},
		{name: "RF-06 rejects a rejection at the deadline", reason: budget.ReasonNotNow, now: deadline,
			wantErr: budget.ErrExpired, wantStatus: budget.StatusExpired},
		{name: "RF-05 rejects the rejection of an approved budget", setup: approve, reason: budget.ReasonNotNow, now: beforeDeadline,
			wantErr: budget.ErrInvalidTransition, wantStatus: budget.StatusApproved},
		{name: "RF-05 rejects the rejection of a canceled budget", setup: cancel, reason: budget.ReasonNotNow, now: beforeDeadline,
			wantErr: budget.ErrInvalidTransition, wantStatus: budget.StatusCanceled},
		{name: "RF-02 rejects the rejection of a superseded budget", setup: supersede, reason: budget.ReasonElsewhere, now: beforeDeadline,
			wantErr: budget.ErrSuperseded, wantStatus: budget.StatusPendingApproval},
		{name: "RF-02 rejecting a superseded rejected budget again with the same reason changes nothing",
			setup: func(t *testing.T, b *budget.Budget) { reject(t, b); supersede(t, b) }, reason: budget.ReasonPriceTooHigh,
			now: beforeDeadline, wantStatus: budget.StatusRejected, wantReason: budget.ReasonPriceTooHigh},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			b := newBudget(t)
			if tc.setup != nil {
				tc.setup(t, b)
			}

			changed, err := b.Reject(tc.reason, tc.now)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, tc.wantChanged, changed)
			assert.Equal(t, tc.wantStatus, b.Status(tc.now))
			assert.Equal(t, tc.wantReason, b.RejectionReason())
			if tc.wantChanged {
				assert.Equal(t, tc.now, b.RejectedAt())
			}
		})
	}
}

func TestRejectWithInvalidReasonNamesTheField(t *testing.T) {
	t.Parallel()

	_, err := newBudget(t).Reject("FREE TEXT", beforeDeadline)

	var verr *budget.ValidationError
	require.ErrorAs(t, err, &verr)
	assert.Equal(t, "reason", verr.Field, "RF-05 the error names the field")
}

func TestCancel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(*testing.T, *budget.Budget)
		now   time.Time
	}{
		{name: "RF-07 cancels a pending budget", now: beforeDeadline},
		{name: "RF-07 cancels an expired budget", now: deadline},
		{name: "RF-07 cancels an approved budget", setup: approve, now: beforeDeadline},
		{name: "RF-07 cancels a superseded budget", setup: supersede, now: beforeDeadline},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			b := newBudget(t)
			if tc.setup != nil {
				tc.setup(t, b)
			}

			changed := b.Cancel(tc.now)

			assert.True(t, changed)
			assert.Equal(t, budget.StatusCanceled, b.Status(tc.now))
			assert.Equal(t, tc.now, b.CanceledAt())
			_, err := b.Approve(tc.now)
			assert.Error(t, err, "RF-07 a canceled budget cannot be approved")
		})
	}

	t.Run("RF-07 a rejected budget is not canceled and stays in the history", func(t *testing.T) {
		t.Parallel()

		b := newBudget(t)
		reject(t, b)

		changed := b.Cancel(beforeDeadline)

		assert.False(t, changed)
		assert.Equal(t, budget.StatusRejected, b.Status(beforeDeadline))
		assert.Equal(t, budget.ReasonPriceTooHigh, b.RejectionReason())
		assert.True(t, b.CanceledAt().IsZero())
	})

	t.Run("RF-07 canceling again changes nothing", func(t *testing.T) {
		t.Parallel()

		b := newBudget(t)
		b.Cancel(created)

		changed := b.Cancel(deadline)

		assert.False(t, changed)
		assert.Equal(t, created, b.CanceledAt())
	})
}

func TestSupersede(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		setup   func(*testing.T, *budget.Budget)
		now     time.Time
		wantErr error
	}{
		{name: "RN-03 supersedes a pending budget", now: beforeDeadline},
		{name: "RF-02 supersedes a rejected budget", setup: reject, now: beforeDeadline},
		{name: "RF-02 supersedes an expired budget", now: deadline},
		{name: "RF-02 supersedes a canceled budget", setup: cancel, now: beforeDeadline},
		{name: "RN-02 does not supersede an approved budget", setup: approve, now: beforeDeadline, wantErr: budget.ErrAlreadyApproved},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			b := newBudget(t)
			if tc.setup != nil {
				tc.setup(t, b)
			}
			statusBefore := b.Status(tc.now)

			err := b.Supersede(tc.now)

			require.ErrorIs(t, err, tc.wantErr)
			assert.Equal(t, statusBefore, b.Status(tc.now), "the stored status does not change")
			assert.Equal(t, tc.wantErr == nil, b.IsSuperseded())
			if tc.wantErr == nil {
				assert.Equal(t, tc.now, b.SupersededAt())
			}
		})
	}

	t.Run("RN-03 superseding again keeps the first instant", func(t *testing.T) {
		t.Parallel()

		b := newBudget(t)
		require.NoError(t, b.Supersede(created))

		require.NoError(t, b.Supersede(deadline))

		assert.Equal(t, created, b.SupersededAt())
	})
}

func TestCanBeReplaced(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		setup   func(*testing.T, *budget.Budget)
		wantErr error
	}{
		{name: "RF-02 a pending budget can be replaced"},
		{name: "RF-02 a rejected budget can be replaced", setup: reject},
		{name: "RF-02 a canceled budget can be replaced", setup: cancel},
		{name: "RN-02 an approved budget cannot be replaced", setup: approve, wantErr: budget.ErrAlreadyApproved},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			b := newBudget(t)
			if tc.setup != nil {
				tc.setup(t, b)
			}

			assert.ErrorIs(t, b.CanBeReplaced(), tc.wantErr)
		})
	}
}

func TestOwnedBy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		customerID string
		want       bool
	}{
		{name: "RF-03 the owner owns the budget", customerID: "customer-a", want: true},
		{name: "RF-03 another customer does not own the budget", customerID: "customer-b"},
		{name: "RF-03 an empty customer ID does not own the budget", customerID: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, newBudget(t).OwnedBy(tc.customerID))
		})
	}
}

func TestTransitionsRejectAZeroInstant(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func(*budget.Budget) error
	}{
		{name: "RF-04 approve rejects a zero instant", call: func(b *budget.Budget) error {
			_, err := b.Approve(time.Time{})
			return err
		}},
		{name: "RF-05 reject rejects a zero instant", call: func(b *budget.Budget) error {
			_, err := b.Reject(budget.ReasonNotNow, time.Time{})
			return err
		}},
		{name: "RF-02 supersede rejects a zero instant", call: func(b *budget.Budget) error { return b.Supersede(time.Time{}) }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			b := newBudget(t)

			err := tc.call(b)

			var verr *budget.ValidationError
			require.ErrorAs(t, err, &verr)
			assert.Equal(t, "now", verr.Field)
			assert.Equal(t, budget.StatusPendingApproval, b.Status(created))
			assert.False(t, b.IsSuperseded())
		})
	}
}

func TestRehydrate(t *testing.T) {
	t.Parallel()

	items := []budget.Item{budget.RehydrateItem(budget.ItemParams{
		Type: budget.ItemPart, ReferenceID: "part-1", Description: "Filtro", Quantity: 3, UnitPriceCents: 5000,
	})}
	approvedAt := created.Add(time.Hour)
	supersededAt := created.Add(2 * time.Hour)

	b := budget.Rehydrate(budget.RehydrateParams{
		ID:              budgetID,
		ServiceOrderID:  "os-1",
		CustomerID:      "customer-a",
		Revision:        2,
		Items:           items,
		Total:           15000,
		Status:          budget.StatusRejected,
		RejectionReason: budget.ReasonElsewhere,
		CreatedAt:       created,
		ValidUntil:      deadline,
		ApprovedAt:      approvedAt,
		RejectedAt:      approvedAt,
		CanceledAt:      approvedAt,
		SupersededAt:    supersededAt,
		Version:         7,
	})
	items[0] = budget.Item{}

	assert.Equal(t, budgetID, b.ID())
	assert.Equal(t, 2, b.Revision())
	assert.Equal(t, money.Cents(15000), b.Total())
	assert.Equal(t, budget.StatusRejected, b.Status(deadline))
	assert.Equal(t, budget.ReasonElsewhere, b.RejectionReason())
	assert.Equal(t, approvedAt, b.ApprovedAt())
	assert.Equal(t, approvedAt, b.RejectedAt())
	assert.Equal(t, approvedAt, b.CanceledAt())
	assert.Equal(t, supersededAt, b.SupersededAt())
	assert.True(t, b.IsSuperseded())
	assert.Equal(t, 7, b.Version())
	require.Len(t, b.Items(), 1)
	assert.Equal(t, 3, b.Items()[0].Quantity(), "changing the input slice does not change the budget")
}

func TestStoredStatusIgnoresTheValidity(t *testing.T) {
	t.Parallel()

	b := newBudget(t)

	assert.Equal(t, budget.StatusExpired, b.Status(deadline))
	assert.Equal(t, budget.StatusPendingApproval, b.StoredStatus(), "RF-06 the expiration is not stored")
}

func TestRehydrateKeepsTheStoredStatusUntilTheDeadline(t *testing.T) {
	t.Parallel()

	b := budget.Rehydrate(budget.RehydrateParams{
		ID: budgetID, Status: budget.StatusPendingApproval, CreatedAt: created, ValidUntil: deadline, Version: 1,
	})

	assert.Equal(t, budget.StatusPendingApproval, b.Status(beforeDeadline))
	assert.Equal(t, budget.StatusExpired, b.Status(deadline), "RF-06 a stored pending budget is read as expired")
	_, err := b.Approve(deadline)
	assert.ErrorIs(t, err, budget.ErrExpired)
}

func approve(t *testing.T, b *budget.Budget) {
	t.Helper()
	_, err := b.Approve(created)
	require.NoError(t, err)
}

func reject(t *testing.T, b *budget.Budget) {
	t.Helper()
	_, err := b.Reject(budget.ReasonPriceTooHigh, created)
	require.NoError(t, err)
}

func cancel(t *testing.T, b *budget.Budget) {
	t.Helper()
	b.Cancel(created)
}

func supersede(t *testing.T, b *budget.Budget) {
	t.Helper()
	require.NoError(t, b.Supersede(created))
}

func manyItems(n int) []budget.ItemParams {
	items := make([]budget.ItemParams, n)
	for i := range n {
		items[i] = budget.ItemParams{Type: budget.ItemPart, ReferenceID: "part-1", Description: "Peça", Quantity: 1, UnitPriceCents: 100}
	}

	return items
}

func TestCheckServiceOrderID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		id      string
		wantErr bool
	}{
		{name: "RF-07 accepts a valid service order ID", id: "os-1"},
		{name: "RF-07 accepts 64 characters", id: strings.Repeat("a", 64)},
		{name: "RF-07 rejects an empty ID", id: "", wantErr: true},
		{name: "RF-07 rejects invalid characters", id: "os/1", wantErr: true},
		{name: "RF-07 rejects 65 characters", id: strings.Repeat("a", 65), wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := budget.CheckServiceOrderID(tc.id)

			if !tc.wantErr {
				assert.NoError(t, err)
				return
			}
			var verr *budget.ValidationError
			require.ErrorAs(t, err, &verr)
			assert.Equal(t, "serviceOrderId", verr.Field)
		})
	}
}
