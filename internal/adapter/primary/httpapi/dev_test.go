package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

func (f *fakeBudgets) Price(_ context.Context, in port.PricedServiceOrder) (port.BudgetView, bool, error) {
	f.calls, f.priced = append(f.calls, "Price"), in
	return f.view, f.created, f.err
}

func (f *fakeBudgets) Cancel(_ context.Context, soID string) error {
	f.calls, f.soID = append(f.calls, "Cancel"), soID
	return f.err
}

// devHandler monta a API com as rotas de dev ligadas.
func devHandler(t *testing.T, fake *fakeBudgets) http.Handler {
	t.Helper()

	log, _ := jsonLogger()

	return httpapi.NewHandler(httpapi.NewServer(fakeReadinessChecker{}, fake, fake, fake, log), testAuth(), true, log)
}

const createBody = `{
	"serviceOrderId": "os-1001",
	"customerId": "customer-9",
	"revision": 2,
	"items": [
		{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de óleo", "quantity": 1, "unitPriceCents": 15000},
		{"type": "PART", "referenceId": "part-filter", "description": "Filtro", "quantity": 2, "unitPriceCents": 5000}
	]
}`

const (
	devCreate = "/v1/dev/budgets"
	devCancel = "/v1/dev/service-orders/os-1001/cancel"
)

func TestDevRoutesCreate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		fake       *fakeBudgets
		body       string
		wantStatus int
		wantType   string
		wantDetail string
		wantCalls  []string
	}{
		{
			name: "RF-01 creates a budget: 201 with the budget", fake: &fakeBudgets{view: pendingView(), created: true},
			body: createBody, wantStatus: http.StatusCreated, wantCalls: []string{"Price"},
		},
		{
			name: "RF-02 a revision that is not newer: 200 with the current budget", fake: &fakeBudgets{view: pendingView()},
			body: createBody, wantStatus: http.StatusOK, wantCalls: []string{"Price"},
		},
		{
			name:       "RF-01 invalid data: 400 with the field and the rule",
			fake:       &fakeBudgets{err: &budget.ValidationError{Field: "items[0].quantity", Reason: "must be between 1 and 9999"}},
			body:       createBody,
			wantStatus: http.StatusBadRequest, wantType: "about:blank",
			wantDetail: "items[0].quantity: must be between 1 and 9999", wantCalls: []string{"Price"},
		},
		{
			name: "RF-01 a malformed body: 400 without calling the port", fake: &fakeBudgets{},
			body: `{"revision":"two"}`, wantStatus: http.StatusBadRequest, wantType: "about:blank",
			wantDetail: "The request body or parameters are invalid.",
		},
		{
			name: "RF-02 RN-02 over an approved budget: 409", fake: &fakeBudgets{err: budget.ErrAlreadyApproved},
			body: createBody, wantStatus: http.StatusConflict, wantType: "/problems/budget-already-approved",
			wantDetail: "The budget was already approved.", wantCalls: []string{"Price"},
		},
		{
			name: "RF-07 a canceled service order: 409", fake: &fakeBudgets{err: budget.ErrServiceOrderCanceled},
			body: createBody, wantStatus: http.StatusConflict, wantType: "/problems/service-order-canceled",
			wantDetail: "The service order was canceled.", wantCalls: []string{"Price"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := request(t, devHandler(t, tc.fake), http.MethodPost, devCreate, bearer(t, employeeClaims()), tc.body)

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, tc.wantCalls, tc.fake.calls)
			if tc.wantType == "" {
				assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
				assert.JSONEq(t, pendingJSON, rec.Body.String())
				return
			}
			assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-03")
			var problem map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
			assert.Equal(t, tc.wantType, problem["type"])
			assert.Equal(t, tc.wantDetail, problem["detail"])
		})
	}

	t.Run("RF-01 passes the body to the port as it came", func(t *testing.T) {
		t.Parallel()

		fake := &fakeBudgets{view: pendingView(), created: true}

		request(t, devHandler(t, fake), http.MethodPost, devCreate, bearer(t, employeeClaims()), createBody)

		assert.Equal(t, port.PricedServiceOrder{
			ServiceOrderID: "os-1001",
			CustomerID:     "customer-9",
			Revision:       2,
			Items: []budget.ItemParams{
				{Type: budget.ItemService, ReferenceID: "svc-oil", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: money.Cents(15000)},
				{Type: budget.ItemPart, ReferenceID: "part-filter", Description: "Filtro", Quantity: 2, UnitPriceCents: money.Cents(5000)},
			},
		}, fake.priced)
	})
}

func TestDevRoutesCancel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		target     string
		err        error
		wantStatus int
		wantType   string
	}{
		{name: "RF-07 cancels a service order: 204 without a body", target: devCancel, wantStatus: http.StatusNoContent},
		{
			name: "RF-07 a malformed service order ID: 400", target: "/v1/dev/service-orders/os%20bad/cancel",
			err:        &budget.ValidationError{Field: "serviceOrderId", Reason: "must have 1 to 64 characters"},
			wantStatus: http.StatusBadRequest, wantType: "about:blank",
		},
		{
			name: "RF-07 RNF-02 a budget that keeps changing: 409 after the retries", target: devCancel,
			err: budget.ErrConflict, wantStatus: http.StatusConflict, wantType: "/problems/budget-conflict",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeBudgets{err: tc.err}

			rec := request(t, devHandler(t, fake), http.MethodPost, tc.target, bearer(t, employeeClaims()), "")

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, []string{"Cancel"}, fake.calls)
			if tc.wantType == "" {
				assert.Empty(t, rec.Body.String())
				assert.Equal(t, "os-1001", fake.soID)
				return
			}
			assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-03")
			assert.Contains(t, rec.Body.String(), tc.wantType)
		})
	}
}

func TestDevRoutesRoles(t *testing.T) {
	t.Parallel()

	attendant := func(t *testing.T) string { return bearer(t, employeeClaims()) }
	admin := func(t *testing.T) string { return bearer(t, with(employeeClaims(), "role", "ADMIN")) }
	mechanic := func(t *testing.T) string { return bearer(t, with(employeeClaims(), "role", "MECHANIC")) }
	unknown := func(t *testing.T) string { return bearer(t, with(employeeClaims(), "role", "INTERN")) }
	customer := func(t *testing.T) string { return bearer(t, customerClaims()) }
	none := func(*testing.T) string { return "" }

	tests := []struct {
		name   string
		token  func(t *testing.T) string
		target string
		want   int
	}{
		{name: "RF-08 an attendant creates", token: attendant, target: devCreate, want: http.StatusOK},
		{name: "RF-08 an attendant cancels", token: attendant, target: devCancel, want: http.StatusNoContent},
		{name: "RF-08 an admin creates", token: admin, target: devCreate, want: http.StatusOK},
		{name: "RF-08 an admin cancels", token: admin, target: devCancel, want: http.StatusNoContent},
		{name: "RF-08 a mechanic cannot create", token: mechanic, target: devCreate, want: http.StatusForbidden},
		{name: "RF-08 a mechanic cannot cancel", token: mechanic, target: devCancel, want: http.StatusForbidden},
		{name: "RF-08 an unknown role cannot create", token: unknown, target: devCreate, want: http.StatusForbidden},
		{name: "RF-08 an unknown role cannot cancel", token: unknown, target: devCancel, want: http.StatusForbidden},
		{name: "RF-08 a customer cannot create", token: customer, target: devCreate, want: http.StatusForbidden},
		{name: "RF-08 a customer cannot cancel", token: customer, target: devCancel, want: http.StatusForbidden},
		{name: "RF-08 without a token, create is 401", token: none, target: devCreate, want: http.StatusUnauthorized},
		{name: "RF-08 without a token, cancel is 401", token: none, target: devCancel, want: http.StatusUnauthorized},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeBudgets{view: pendingView()}

			rec := request(t, devHandler(t, fake), http.MethodPost, tc.target, tc.token(t), createBody)

			assert.Equal(t, tc.want, rec.Code)
			if tc.want == http.StatusForbidden || tc.want == http.StatusUnauthorized {
				assert.Empty(t, fake.calls, "RF-08 the port is not called")
				assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-03")
			}
		})
	}
}

func TestDevRoutesWithoutIdentity(t *testing.T) {
	t.Parallel()

	fake := &fakeBudgets{}
	srv := httpapi.NewServer(fakeReadinessChecker{}, fake, fake, fake, nil)

	_, createErr := srv.CreateDevBudget(t.Context(), httpapi.CreateDevBudgetRequestObject{Body: &httpapi.CreateBudgetRequest{}})
	_, cancelErr := srv.CancelDevServiceOrder(t.Context(), httpapi.CancelDevServiceOrderRequestObject{ServiceOrderId: "os-1"})

	require.Error(t, createErr, "RF-08 no identity, no access")
	require.Error(t, cancelErr, "RF-08 no identity, no access")
	assert.NotErrorIs(t, createErr, port.ErrForbidden, "a wiring defect is a 500")
	assert.NotErrorIs(t, cancelErr, port.ErrForbidden, "a wiring defect is a 500")
	assert.Empty(t, fake.calls)
}
