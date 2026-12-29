//go:build integration

package bootstrap_test

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const payerEmail = "pagador-sigiloso@example.com"

// approvedBudget cria e aprova um orçamento de 25000 centavos pela API.
func (api *budgetAPI) approvedBudget(t *testing.T, serviceOrderID string) string {
	t.Helper()

	created := api.call(t, http.MethodPost, "/v1/dev/budgets", employeeToken(t, port.RoleAttendant), devBudget(t, serviceOrderID, 1))
	require.Equal(t, http.StatusCreated, created.status)
	id := created.body["id"].(string)
	approved := api.call(t, http.MethodPost, "/v1/budgets/"+id+"/approve", customerToken(t, owner), "")
	require.Equal(t, http.StatusOK, approved.status)

	return id
}

func chargeBody(budgetID string) string {
	return fmt.Sprintf(`{"budgetId":%q,"payerEmail":%q}`, budgetID, payerEmail)
}

func TestPaymentAPI(t *testing.T) {
	api := newBudgetAPI(t, true)
	customer := customerToken(t, owner)

	t.Run("RF-01 RF-02 charges, repeats and reads", func(t *testing.T) {
		budgetID := api.approvedBudget(t, "os-pay")
		before := api.call(t, http.MethodGet, "/v1/payments?budgetId="+budgetID, customer, "")

		first := api.call(t, http.MethodPost, "/v1/payments", customer, chargeBody(budgetID))
		again := api.call(t, http.MethodPost, "/v1/payments", customer, chargeBody(budgetID))
		byID := api.call(t, http.MethodGet, "/v1/payments/"+first.body["id"].(string), employeeToken(t, port.RoleAttendant), "")
		byBudget := api.call(t, http.MethodGet, "/v1/payments?budgetId="+budgetID, customer, "")

		assert.Equal(t, http.StatusNotFound, before.status, "RF-02 there is no charge yet")
		assert.Equal(t, http.StatusCreated, first.status)
		assert.Equal(t, "PENDING", first.body["status"])
		assert.InDelta(t, 25000, first.body["amountCents"], 0)
		assert.NotEmpty(t, first.body["qrCode"])
		assert.Equal(t, http.StatusOK, again.status, "RN-02")
		for _, got := range []reply{again, byID, byBudget} {
			assert.Equal(t, first.body, got.body)
		}
	})

	t.Run("RF-01 RF-02 who can charge and read", func(t *testing.T) {
		budgetID := api.approvedBudget(t, "os-pay-auth")
		other, mechanic := customerToken(t, "customer-other"), employeeToken(t, port.RoleMechanic)
		assert.Equal(t, http.StatusNotFound, api.call(t, http.MethodPost, "/v1/payments", other, chargeBody(budgetID)).status)
		assert.Equal(t, http.StatusForbidden, api.call(t, http.MethodPost, "/v1/payments", mechanic, chargeBody(budgetID)).status)
		path := "/v1/payments?budgetId=" + budgetID
		require.Equal(t, http.StatusCreated, api.call(t, http.MethodPost, "/v1/payments", customer, chargeBody(budgetID)).status)

		assert.Equal(t, http.StatusNotFound, api.call(t, http.MethodGet, path, other, "").status)
		assert.Equal(t, http.StatusForbidden, api.call(t, http.MethodGet, path, mechanic, "").status)
	})

	t.Run("RF-01 a budget not approved is 409", func(t *testing.T) {
		created := api.call(t, http.MethodPost, "/v1/dev/budgets", employeeToken(t, port.RoleAttendant), devBudget(t, "os-pay-pending", 1))

		got := api.call(t, http.MethodPost, "/v1/payments", customer, chargeBody(created.body["id"].(string)))

		assert.Equal(t, http.StatusConflict, got.status)
		assert.Equal(t, "/problems/budget-not-approved", got.body["type"])
	})

	t.Run("RF-01 RNF-04 requests at the same time end with one charge", func(t *testing.T) {
		budgetID := api.approvedBudget(t, "os-pay-race")
		const total = 8
		requests := make([]*http.Request, total)
		for i := range requests {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+"/v1/payments", strings.NewReader(chargeBody(budgetID)))
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+customer)
			req.Header.Set("Content-Type", "application/json")
			requests[i] = req
		}
		start := make(chan struct{})
		bodies, errs, statuses := make([]string, total), make([]error, total), make([]int, total)
		var group sync.WaitGroup
		for i, req := range requests {
			group.Go(func() {
				<-start
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					errs[i] = err
					return
				}
				raw, err := io.ReadAll(resp.Body)
				bodies[i], errs[i], statuses[i] = string(raw), err, resp.StatusCode
				_ = resp.Body.Close()
			})
		}
		close(start)
		group.Wait()

		for i := range total {
			require.NoError(t, errs[i])
			assert.JSONEq(t, bodies[0], bodies[i], "everyone gets the same QR")
			assert.Contains(t, bodies[i], "FAKE-")
		}
		slices.Sort(statuses)
		assert.Equal(t, append(slices.Repeat([]int{http.StatusOK}, total-1), http.StatusCreated), statuses, "only one created it")
		assert.NotContains(t, api.logs.String(), "payment_charge_discarded", "no other charge was created")
	})

	t.Run("RNF-02 neither the database nor the log has the email", func(t *testing.T) {
		budgetID := api.approvedBudget(t, "os-pay-email")
		require.Equal(t, http.StatusCreated, api.call(t, http.MethodPost, "/v1/payments", customer, chargeBody(budgetID)).status)
		invalid := strings.Replace(chargeBody(budgetID), "@example.com", "@invalido", 1)
		require.Equal(t, http.StatusBadRequest, api.call(t, http.MethodPost, "/v1/payments", customer, invalid).status)

		conn, err := pgx.Connect(t.Context(), api.databaseURL)
		require.NoError(t, err)
		defer func() { assert.NoError(t, conn.Close(t.Context())) }()
		var found int
		require.NoError(t, conn.QueryRow(t.Context(),
			`SELECT count(*) FROM payments p WHERE to_jsonb(p)::text LIKE '%sigiloso%'`).Scan(&found))

		assert.Zero(t, found)
		assert.NotContains(t, api.logs.String(), "sigiloso")
	})
}

// charged cria, aprova e cobra um orçamento, e devolve o ID do orçamento e o do pagamento.
func (api *budgetAPI) charged(t *testing.T, serviceOrderID string) (budgetID, paymentID string) {
	t.Helper()

	budgetID = api.approvedBudget(t, serviceOrderID)
	created := api.call(t, http.MethodPost, "/v1/payments", customerToken(t, owner), chargeBody(budgetID))
	require.Equal(t, http.StatusCreated, created.status)

	return budgetID, created.body["id"].(string)
}

// waitStatus espera a rotina levar o pagamento ao estado.
func (api *budgetAPI) waitStatus(t *testing.T, paymentID, want string) reply {
	t.Helper()

	var got reply
	require.Eventually(t, func() bool {
		got = api.call(t, http.MethodGet, "/v1/payments/"+paymentID, customerToken(t, owner), "")
		return got.body["status"] == want
	}, safetyLimit, 20*time.Millisecond, "the payment never became %s", want)

	return got
}

func TestSimulatedPayments(t *testing.T) {
	api := newBudgetAPI(t, true)
	attendant := employeeToken(t, port.RoleAttendant)
	simulate := func(t *testing.T, id, outcome string) reply {
		t.Helper()
		return api.call(t, http.MethodPost, "/v1/dev/payments/"+id+"/simulate", attendant, `{"outcome":"`+outcome+`"}`)
	}
	cancel := func(t *testing.T, serviceOrderID string) {
		t.Helper()
		got := api.call(t, http.MethodPost, "/v1/dev/service-orders/"+serviceOrderID+"/cancel", attendant, "")
		require.Equal(t, http.StatusNoContent, got.status)
	}
	budgetStatus := func(t *testing.T, id string) any {
		t.Helper()
		return api.call(t, http.MethodGet, "/v1/budgets/"+id, attendant, "").body["status"]
	}

	t.Run("RF-04 RF-06 RF-08 paid, and refunded when the service order is canceled", func(t *testing.T) {
		budgetID, id := api.charged(t, "os-sim-paid")

		paid := simulate(t, id, "PAID")
		assert.Equal(t, http.StatusOK, paid.status)
		assert.Equal(t, "APPROVED", paid.body["status"])
		assert.NotContains(t, paid.body, "qrCode")
		assert.Equal(t, "APPROVED", budgetStatus(t, budgetID))

		cancel(t, "os-sim-paid")
		cancel(t, "os-sim-paid")

		refunded := api.waitStatus(t, id, "REFUNDED")
		assert.NotEmpty(t, refunded.body["refundedAt"])
		assert.Equal(t, "CANCELED", budgetStatus(t, budgetID))
	})

	for outcome := range map[string]bool{"EXPIRED": true, "CANCELED": true} {
		t.Run("RF-05 RF-08 "+outcome+" cancels the budget", func(t *testing.T) {
			budgetID, id := api.charged(t, "os-sim-"+outcome)

			got := simulate(t, id, outcome)

			assert.Equal(t, "FAILED", got.body["status"])
			assert.Equal(t, outcome, got.body["failureReason"])
			assert.Equal(t, "CANCELED", budgetStatus(t, budgetID))
			assert.Equal(t, got.body, simulate(t, id, "PAID").body, "a settled charge does not change")
		})
	}

	t.Run("RF-06 canceling the service order cancels the open charge", func(t *testing.T) {
		_, id := api.charged(t, "os-sim-open")

		cancel(t, "os-sim-open")

		assert.Equal(t, "CANCELED", api.waitStatus(t, id, "FAILED").body["failureReason"])
	})

	t.Run("RF-08 an unknown payment is 404", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, simulate(t, "01937a70-1b2c-7d3e-8f40-5a6b7c8d9e0f", "PAID").status)
	})
}
