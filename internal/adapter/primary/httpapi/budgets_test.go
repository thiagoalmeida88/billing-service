package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

var budgetID = uuid.MustParse("01937a6e-8f2a-7c3b-9d4e-5f6a7b8c9d0e")

// fakeBudgets faz as duas portas de orçamento e guarda o que recebeu.
type fakeBudgets struct {
	view port.BudgetView
	err  error

	created bool // o que o Price devolve

	calls  []string
	actor  port.Actor
	id     uuid.UUID
	soID   string
	reason budget.RejectionReason
	priced port.PricedServiceOrder
}

func (f *fakeBudgets) Get(_ context.Context, actor port.Actor, id uuid.UUID) (port.BudgetView, error) {
	f.calls, f.actor, f.id = append(f.calls, "Get"), actor, id
	return f.view, f.err
}

func (f *fakeBudgets) GetCurrent(_ context.Context, actor port.Actor, soID string) (port.BudgetView, error) {
	f.calls, f.actor, f.soID = append(f.calls, "GetCurrent"), actor, soID
	return f.view, f.err
}

func (f *fakeBudgets) Approve(_ context.Context, actor port.Actor, id uuid.UUID) (port.BudgetView, error) {
	f.calls, f.actor, f.id = append(f.calls, "Approve"), actor, id
	return f.view, f.err
}

func (f *fakeBudgets) Reject(_ context.Context, actor port.Actor, id uuid.UUID, reason budget.RejectionReason) (port.BudgetView, error) {
	f.calls, f.actor, f.id, f.reason = append(f.calls, "Reject"), actor, id, reason
	return f.view, f.err
}

func budgetHandler(t *testing.T, fake *fakeBudgets) (http.Handler, func() string) {
	t.Helper()

	log, logs := jsonLogger()
	h := httpapi.NewHandler(httpapi.NewServer(httpapi.ServerDeps{
		Readiness: fakeReadinessChecker{}, Budgets: fake, Decisions: fake, Events: fake, Log: log,
	}), testAuth(), false, log)

	return h, logs.String
}

func request(t *testing.T, h http.Handler, method, target, authorization, body string) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, target, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	return rec
}

func pendingView() port.BudgetView {
	created := time.Date(2026, 12, 18, 10, 0, 0, 0, time.FixedZone("BRT", -3*3600))

	return port.BudgetView{
		ID:             budgetID,
		ServiceOrderID: "os-1001",
		Revision:       1,
		Status:         budget.StatusPendingApproval,
		Current:        true,
		Items: []port.BudgetItemView{
			{Type: budget.ItemService, ReferenceID: "svc-oil", Description: "Troca de óleo", Quantity: 1, UnitPriceCents: money.Cents(15000)},
			{Type: budget.ItemPart, ReferenceID: "part-filter", Description: "Filtro", Quantity: 2, UnitPriceCents: money.Cents(5000)},
		},
		TotalCents: money.Cents(25000),
		CreatedAt:  created,
		ValidUntil: created.Add(48 * time.Hour),
	}
}

const pendingJSON = `{
	"id": "01937a6e-8f2a-7c3b-9d4e-5f6a7b8c9d0e",
	"serviceOrderId": "os-1001",
	"revision": 1,
	"status": "PENDING_APPROVAL",
	"current": true,
	"items": [
		{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de óleo", "quantity": 1, "unitPriceCents": 15000},
		{"type": "PART", "referenceId": "part-filter", "description": "Filtro", "quantity": 2, "unitPriceCents": 5000}
	],
	"totalCents": 25000,
	"createdAt": "2026-12-18T13:00:00Z",
	"validUntil": "2026-12-20T13:00:00Z"
}`

func TestBudgetRoutes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		method   string
		target   string
		body     string
		wantCall string
	}{
		{name: "RF-03 gets a budget by ID", method: http.MethodGet, target: "/v1/budgets/" + budgetID.String(), wantCall: "Get"},
		{name: "RF-03 gets the current budget of a service order", method: http.MethodGet, target: "/v1/budgets?serviceOrderId=os-1001", wantCall: "GetCurrent"},
		{name: "RF-04 approves a budget", method: http.MethodPost, target: "/v1/budgets/" + budgetID.String() + "/approve", wantCall: "Approve"},
		{name: "RF-05 rejects a budget with a reason", method: http.MethodPost, target: "/v1/budgets/" + budgetID.String() + "/reject", body: `{"reason":"NOT_NOW"}`, wantCall: "Reject"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeBudgets{view: pendingView()}
			h, _ := budgetHandler(t, fake)

			rec := request(t, h, tc.method, tc.target, bearer(t, customerClaims()), tc.body)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			assert.JSONEq(t, pendingJSON, rec.Body.String(), "RF-03 dates in UTC and no customer ID")
			assert.Equal(t, []string{tc.wantCall}, fake.calls)
			assert.Equal(t, port.Actor{Subject: "customer-1", Kind: port.ActorCustomer}, fake.actor)
		})
	}

	t.Run("RF-03 passes the IDs and the reason to the port", func(t *testing.T) {
		t.Parallel()

		fake := &fakeBudgets{view: pendingView()}
		h, _ := budgetHandler(t, fake)

		request(t, h, http.MethodPost, "/v1/budgets/"+budgetID.String()+"/reject", bearer(t, customerClaims()), `{"reason":"ELSEWHERE"}`)
		request(t, h, http.MethodGet, "/v1/budgets?serviceOrderId=os-77", bearer(t, customerClaims()), "")

		assert.Equal(t, budgetID, fake.id)
		assert.Equal(t, budget.ReasonElsewhere, fake.reason)
		assert.Equal(t, "os-77", fake.soID)
	})

	t.Run("RF-04 RF-05 shows the decision fields", func(t *testing.T) {
		t.Parallel()

		decided := time.Date(2026, 12, 18, 14, 30, 0, 123456000, time.UTC)
		reason := budget.ReasonPriceTooHigh
		view := pendingView()
		view.Status = budget.StatusCanceled
		view.ApprovedAt, view.RejectedAt, view.CanceledAt = &decided, &decided, &decided
		view.RejectionReason = &reason
		view.Current = false
		h, _ := budgetHandler(t, &fakeBudgets{view: view})

		rec := request(t, h, http.MethodGet, "/v1/budgets/"+budgetID.String(), bearer(t, customerClaims()), "")

		require.Equal(t, http.StatusOK, rec.Code)
		var got map[string]any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
		assert.Equal(t, "CANCELED", got["status"])
		assert.Equal(t, false, got["current"])
		assert.Equal(t, "2026-12-18T14:30:00.123456Z", got["approvedAt"])
		assert.Equal(t, "2026-12-18T14:30:00.123456Z", got["rejectedAt"])
		assert.Equal(t, "2026-12-18T14:30:00.123456Z", got["canceledAt"])
		assert.Equal(t, "PRICE_TOO_HIGH", got["rejectionReason"])
	})
}

func TestBudgetRoutesActor(t *testing.T) {
	t.Parallel()

	for _, role := range []string{port.RoleAttendant, port.RoleMechanic, port.RoleAdmin, "UNKNOWN"} {
		t.Run("RF-03 an employee goes to the port with the role "+role, func(t *testing.T) {
			t.Parallel()

			fake := &fakeBudgets{view: pendingView()}
			h, _ := budgetHandler(t, fake)

			request(t, h, http.MethodGet, "/v1/budgets/"+budgetID.String(), bearer(t, with(employeeClaims(), "role", role)), "")

			assert.Equal(t, port.Actor{Subject: "user-1", Kind: port.ActorEmployee, Role: role}, fake.actor)
		})
	}

	t.Run("RF-03 without a token, the port is not called", func(t *testing.T) {
		t.Parallel()

		fake := &fakeBudgets{view: pendingView()}
		h, _ := budgetHandler(t, fake)

		rec := request(t, h, http.MethodPost, "/v1/budgets/"+budgetID.String()+"/approve", "", "")

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Empty(t, fake.calls)
	})
}

func TestBudgetRoutesBadRequests(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{name: "RF-03 a malformed budget ID", method: http.MethodGet, target: "/v1/budgets/not-a-uuid"},
		{name: "RF-03 without serviceOrderId", method: http.MethodGet, target: "/v1/budgets"},
		{name: "RF-05 a reject without a body", method: http.MethodPost, target: "/v1/budgets/" + budgetID.String() + "/reject"},
		{name: "RF-05 a reject with malformed JSON", method: http.MethodPost, target: "/v1/budgets/" + budgetID.String() + "/reject", body: `{"reason":`},
		{name: "RF-04 an approve with a malformed ID", method: http.MethodPost, target: "/v1/budgets/123/approve"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeBudgets{view: pendingView()}
			h, _ := budgetHandler(t, fake)

			rec := request(t, h, tc.method, tc.target, bearer(t, customerClaims()), tc.body)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-03")
			var problem map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
			assert.Equal(t, "The request body or parameters are invalid.", problem["detail"], "RNF-03 the value sent is not echoed")
			assert.Empty(t, fake.calls)
		})
	}
}

func TestBudgetRoutesKeepTheTokenOutOfTheLog(t *testing.T) {
	t.Parallel()

	h, logs := budgetHandler(t, &fakeBudgets{err: errors.New("boom")})
	token := bearer(t, with(customerClaims(), "sub", "customer-secret-9"))

	request(t, h, http.MethodGet, "/v1/budgets/"+budgetID.String(), token, "")

	assert.NotContains(t, logs(), strings.TrimPrefix(token, "Bearer "), "RNF-05 no token in the log")
	assert.NotContains(t, logs(), "customer-secret-9", "RNF-05 no customer ID in the log")
}

func TestBudgetRoutesWithoutIdentity(t *testing.T) {
	t.Parallel()

	// Fora do Authenticate não há identidade: o Server falha fechado, sem chamar a porta.
	fake := &fakeBudgets{view: pendingView()}
	srv := httpapi.NewServer(httpapi.ServerDeps{
		Readiness: fakeReadinessChecker{}, Budgets: fake, Decisions: fake, Events: fake, Log: slog.New(slog.DiscardHandler),
	})
	body := &httpapi.RejectBudgetJSONRequestBody{Reason: httpapi.NOTNOW}

	_, getErr := srv.GetBudget(t.Context(), httpapi.GetBudgetRequestObject{BudgetId: budgetID})
	_, currentErr := srv.GetCurrentBudget(t.Context(), httpapi.GetCurrentBudgetRequestObject{})
	_, approveErr := srv.ApproveBudget(t.Context(), httpapi.ApproveBudgetRequestObject{BudgetId: budgetID})
	_, rejectErr := srv.RejectBudget(t.Context(), httpapi.RejectBudgetRequestObject{BudgetId: budgetID, Body: body})

	for _, err := range []error{getErr, currentErr, approveErr, rejectErr} {
		require.Error(t, err, "RF-03 no identity, no access")
		assert.NotErrorIs(t, err, port.ErrForbidden, "a wiring defect is a 500, not the caller's fault")
	}
	assert.Empty(t, fake.calls)
}

func TestBudgetRoutesGetCurrentErrors(t *testing.T) {
	t.Parallel()

	h, _ := budgetHandler(t, &fakeBudgets{err: &budget.ValidationError{Field: "serviceOrderId", Reason: "must have 1 to 64 characters"}})

	rec := request(t, h, http.MethodGet, "/v1/budgets?serviceOrderId=os%20bad", bearer(t, customerClaims()), "")

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	var problem map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
	assert.Equal(t, "serviceOrderId: must have 1 to 64 characters", problem["detail"], "RF-03 the rule, without the value")
}
