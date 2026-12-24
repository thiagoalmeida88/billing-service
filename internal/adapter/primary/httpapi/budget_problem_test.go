package httpapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// O budgetProblem é testado pela API pública: um handler de orçamento devolve o erro, e a
// resposta mostra o status, o tipo e o detail escolhidos.

func TestBudgetRoutesErrors(t *testing.T) {
	t.Parallel()

	approve := "/v1/budgets/" + budgetID.String() + "/approve"
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantType   string
		wantDetail string
	}{
		{name: "RF-03 not found is 404", err: budget.ErrNotFound, wantStatus: http.StatusNotFound, wantType: "about:blank"},
		{name: "RF-04 forbidden is 403", err: port.ErrForbidden, wantStatus: http.StatusForbidden, wantType: "about:blank"},
		{
			name:       "RF-05 a validation error names the field and the rule",
			err:        &budget.ValidationError{Field: "reason", Reason: "must be PRICE_TOO_HIGH, NOT_NOW, ELSEWHERE or OTHER"},
			wantStatus: http.StatusBadRequest, wantType: "about:blank",
			wantDetail: "reason: must be PRICE_TOO_HIGH, NOT_NOW, ELSEWHERE or OTHER",
		},
		{
			name: "RF-06 expired is 409", err: budget.ErrExpired, wantStatus: http.StatusConflict,
			wantType: "/problems/budget-expired", wantDetail: "The budget expired without an answer.",
		},
		{
			name: "RF-04 superseded is 409", err: budget.ErrSuperseded, wantStatus: http.StatusConflict,
			wantType: "/problems/budget-superseded", wantDetail: "A newer revision replaced this budget.",
		},
		{
			name: "RF-04 an invalid transition is 409", err: budget.ErrInvalidTransition, wantStatus: http.StatusConflict,
			wantType: "/problems/budget-invalid-transition", wantDetail: "The budget state does not allow this operation.",
		},
		{
			name: "RN-02 already approved is 409", err: budget.ErrAlreadyApproved, wantStatus: http.StatusConflict,
			wantType: "/problems/budget-already-approved", wantDetail: "The budget was already approved.",
		},
		{
			name: "RF-07 a canceled service order is 409", err: budget.ErrServiceOrderCanceled, wantStatus: http.StatusConflict,
			wantType: "/problems/service-order-canceled", wantDetail: "The service order was canceled.",
		},
		{
			name: "RNF-02 a concurrent write is 409", err: budget.ErrConflict, wantStatus: http.StatusConflict,
			wantType: "/problems/budget-conflict", wantDetail: "The budget changed at the same time. Read it again before retrying.",
		},
		{
			name: "RNF-03 a wrapped domain error keeps its status", err: fmt.Errorf("approve budget %s: %w", budgetID, budget.ErrExpired),
			wantStatus: http.StatusConflict, wantType: "/problems/budget-expired", wantDetail: "The budget expired without an answer.",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h, logs := budgetHandler(t, &fakeBudgets{err: tc.err})

			rec := request(t, h, http.MethodPost, approve, bearer(t, customerClaims()), "")

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-03")
			var problem map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
			assert.Equal(t, tc.wantType, problem["type"])
			assert.Equal(t, http.StatusText(tc.wantStatus), problem["title"])
			assert.InDelta(t, tc.wantStatus, problem["status"], 0)
			assert.Equal(t, approve, problem["instance"])
			if tc.wantDetail == "" {
				assert.NotContains(t, problem, "detail")
			} else {
				assert.Equal(t, tc.wantDetail, problem["detail"])
			}
			assert.NotContains(t, rec.Body.String(), budgetID.String()+":", "RNF-03 no internal message")
			assert.NotContains(t, logs(), "request_failed", "RNF-03 an expected error is not an incident")
		})
	}

	for _, field := range []string{"now", "validity", "id"} {
		t.Run("RNF-03 an invalid "+field+" is a wiring defect: 500, not 400", func(t *testing.T) {
			t.Parallel()

			h, logs := budgetHandler(t, &fakeBudgets{err: &budget.ValidationError{Field: field, Reason: "must not be empty"}})

			rec := request(t, h, http.MethodPost, approve, bearer(t, customerClaims()), "")

			assert.Equal(t, http.StatusInternalServerError, rec.Code)
			assert.NotContains(t, rec.Body.String(), field+":", "the internal name does not reach the caller")
			assert.Contains(t, logs(), "request_failed")
		})
	}

	t.Run("RNF-03 an unknown error is 500 without the message, which goes to the log", func(t *testing.T) {
		t.Parallel()

		h, logs := budgetHandler(t, &fakeBudgets{err: errors.New("pool closed at 10.0.0.5")})

		rec := request(t, h, http.MethodGet, "/v1/budgets/"+budgetID.String(), bearer(t, customerClaims()), "")

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
		assert.NotContains(t, rec.Body.String(), "10.0.0.5")
		assert.Contains(t, logs(), "10.0.0.5")
		assert.Contains(t, logs(), "request_failed")
	})
}
