package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const payer = "pagador@example.com"

var paymentID = uuid.MustParse("01937a70-1b2c-7d3e-8f40-5a6b7c8d9e0f")

// fakePayments faz a porta de pagamento e guarda o que recebeu.
type fakePayments struct {
	view    port.PaymentView
	created bool
	err     error

	calls []string
	actor port.Actor
	id    uuid.UUID
	email payment.Email
}

func (f *fakePayments) Create(
	_ context.Context, actor port.Actor, id uuid.UUID, email payment.Email,
) (port.PaymentView, bool, error) {
	f.calls, f.actor, f.id, f.email = append(f.calls, "Create"), actor, id, email
	return f.view, f.created, f.err
}

func (f *fakePayments) Get(_ context.Context, actor port.Actor, id uuid.UUID) (port.PaymentView, error) {
	f.calls, f.actor, f.id = append(f.calls, "Get"), actor, id
	return f.view, f.err
}

func (f *fakePayments) GetByBudget(_ context.Context, actor port.Actor, id uuid.UUID) (port.PaymentView, error) {
	f.calls, f.actor, f.id = append(f.calls, "GetByBudget"), actor, id
	return f.view, f.err
}

func paymentHandler(t *testing.T, fake *fakePayments) (http.Handler, func() string) {
	t.Helper()

	log, logs := jsonLogger()
	h := httpapi.NewHandler(httpapi.NewServer(httpapi.ServerDeps{
		Readiness: fakeReadinessChecker{}, Payments: fake, Log: log,
	}), testAuth(), false, log)

	return h, logs.String
}

func pendingPayment() port.PaymentView {
	created := time.Date(2026, 12, 24, 10, 0, 0, 0, time.FixedZone("BRT", -3*3600))

	return port.PaymentView{
		ID: paymentID, BudgetID: budgetID, Status: payment.StatusPending, AmountCents: 25000,
		CreatedAt: created, ExpiresAt: created.Add(30 * time.Minute),
		QRCode: "copia-e-cola", QRCodeBase64: "aW1hZ2Vt", TicketURL: "https://mp.example/t",
	}
}

const pendingPaymentJSON = `{
	"id": "01937a70-1b2c-7d3e-8f40-5a6b7c8d9e0f",
	"budgetId": "01937a6e-8f2a-7c3b-9d4e-5f6a7b8c9d0e",
	"status": "PENDING",
	"amountCents": 25000,
	"createdAt": "2026-12-24T13:00:00Z",
	"expiresAt": "2026-12-24T13:30:00Z",
	"qrCode": "copia-e-cola",
	"qrCodeBase64": "aW1hZ2Vt",
	"ticketUrl": "https://mp.example/t"
}`

func paymentBody(email string) string {
	return fmt.Sprintf(`{"budgetId":%q,"payerEmail":%q}`, budgetID, email)
}

func TestCreatePaymentRoute(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		created bool
		want    int
	}{
		"RF-01 a new charge is 201":      {created: true, want: http.StatusCreated},
		"RF-01 RN-02 an existing is 200": {created: false, want: http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := &fakePayments{view: pendingPayment(), created: tc.created}
			h, _ := paymentHandler(t, fake)

			rec := request(t, h, http.MethodPost, "/v1/payments", bearer(t, customerClaims()), paymentBody(payer))

			assert.Equal(t, tc.want, rec.Code)
			assert.JSONEq(t, pendingPaymentJSON, rec.Body.String())
			assert.Equal(t, budgetID, fake.id)
			assert.Equal(t, port.ActorCustomer, fake.actor.Kind)
			assert.Equal(t, payer, fake.email.Reveal())
		})
	}

	t.Run("RF-01 RNF-02 an invalid email is 400 without the value", func(t *testing.T) {
		t.Parallel()

		fake := &fakePayments{}
		h, logs := paymentHandler(t, fake)

		rec := request(t, h, http.MethodPost, "/v1/payments", bearer(t, customerClaims()), paymentBody("pagador@invalido"))

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), "payerEmail: must be a valid email address")
		assert.NotContains(t, rec.Body.String()+logs(), "invalido")
		assert.Empty(t, fake.calls)
	})

	t.Run("RF-01 an employee is 403 even with an invalid email", func(t *testing.T) {
		t.Parallel()

		h, _ := paymentHandler(t, &fakePayments{err: port.ErrForbidden})

		rec := request(t, h, http.MethodPost, "/v1/payments", bearer(t, employeeClaims()), paymentBody("x"))

		assert.Equal(t, http.StatusForbidden, rec.Code)
	})

	for name, body := range map[string]string{
		"RNF-07 a malformed budget ID":   `{"budgetId":"abc","payerEmail":"pagador@example.com"}`,
		"RNF-07 a missing budget ID":     `{"payerEmail":"pagador@example.com"}`,
		"RNF-07 a body that is not JSON": `pagador@example.com`,
	} {
		t.Run(name+" is 400 without the value", func(t *testing.T) {
			t.Parallel()

			h, logs := paymentHandler(t, &fakePayments{})

			rec := request(t, h, http.MethodPost, "/v1/payments", bearer(t, customerClaims()), body)

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.NotContains(t, rec.Body.String()+logs(), payer)
		})
	}
}

func TestReadPaymentRoutes(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		path, call string
		id         uuid.UUID
	}{
		"RF-02 by ID":     {path: "/v1/payments/" + paymentID.String(), call: "Get", id: paymentID},
		"RF-02 by budget": {path: "/v1/payments?budgetId=" + budgetID.String(), call: "GetByBudget", id: budgetID},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			fake := &fakePayments{view: pendingPayment()}
			h, _ := paymentHandler(t, fake)

			rec := request(t, h, http.MethodGet, tc.path, bearer(t, customerClaims()), "")

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.JSONEq(t, pendingPaymentJSON, rec.Body.String())
			assert.Equal(t, []string{tc.call}, fake.calls)
			assert.Equal(t, tc.id, fake.id)

			fake.err = payment.ErrNotFound
			assert.Equal(t, http.StatusNotFound, request(t, h, http.MethodGet, tc.path, bearer(t, customerClaims()), "").Code)
			assert.Equal(t, http.StatusUnauthorized, request(t, h, http.MethodGet, tc.path, "", "").Code)
		})
	}

	t.Run("RF-02 a finished payment has the dates and the reason, and no QR", func(t *testing.T) {
		t.Parallel()

		view := pendingPayment()
		reason, at := payment.ReasonExpired, view.ExpiresAt
		view.Status, view.FailureReason = payment.StatusRefunded, &reason
		view.FailedAt, view.ApprovedAt, view.RefundedAt = &at, &at, &at
		view.QRCode, view.QRCodeBase64, view.TicketURL = "", "", ""
		h, _ := paymentHandler(t, &fakePayments{view: view})

		rec := request(t, h, http.MethodGet, "/v1/payments/"+paymentID.String(), bearer(t, customerClaims()), "")

		assert.JSONEq(t, `{
			"id": "01937a70-1b2c-7d3e-8f40-5a6b7c8d9e0f", "budgetId": "01937a6e-8f2a-7c3b-9d4e-5f6a7b8c9d0e",
			"status": "REFUNDED", "failureReason": "EXPIRED", "amountCents": 25000,
			"createdAt": "2026-12-24T13:00:00Z", "expiresAt": "2026-12-24T13:30:00Z",
			"approvedAt": "2026-12-24T13:30:00Z", "failedAt": "2026-12-24T13:30:00Z", "refundedAt": "2026-12-24T13:30:00Z"
		}`, rec.Body.String())
	})

	for _, path := range []string{"/v1/payments/abc", "/v1/payments?budgetId=abc", "/v1/payments"} {
		t.Run("RNF-07 GET "+path+" is 400", func(t *testing.T) {
			t.Parallel()

			fake := &fakePayments{}
			h, _ := paymentHandler(t, fake)

			rec := request(t, h, http.MethodGet, path, bearer(t, customerClaims()), "")

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Empty(t, fake.calls)
		})
	}
}

func TestPaymentRoutesErrors(t *testing.T) {
	t.Parallel()

	const unavailable = "The payment provider is unavailable. Try again."
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantType   string
		wantDetail string
		wantRetry  string
	}{
		{name: "RF-01 not approved is 409", err: payment.ErrBudgetNotApproved, wantStatus: http.StatusConflict,
			wantType: "/problems/budget-not-approved", wantDetail: "Only an approved budget can be charged."},
		{name: "RF-01 a canceled service order is 409", err: budget.ErrServiceOrderCanceled, wantStatus: http.StatusConflict,
			wantType: "/problems/service-order-canceled", wantDetail: "The service order was canceled."},
		{name: "RNF-04 a concurrent write is 409", err: payment.ErrConflict, wantStatus: http.StatusConflict,
			wantType: "/problems/payment-conflict", wantDetail: "The payment changed at the same time. Read it again before retrying."},
		{name: "RF-01 another customer's budget is 404", err: budget.ErrNotFound, wantStatus: http.StatusNotFound, wantType: "about:blank"},
		{name: "RF-01 a refusal by the provider is 400 about the email", err: port.ErrChargeRejected, wantStatus: http.StatusBadRequest,
			wantType: "about:blank", wantDetail: "payerEmail: was refused by the payment provider"},
		{name: "RF-01 RNF-05 the provider down is 503 with Retry-After", err: fmt.Errorf("charge: %w", port.ErrGatewayUnavailable),
			wantStatus: http.StatusServiceUnavailable, wantType: "about:blank", wantDetail: unavailable, wantRetry: "30"},
		{name: "RNF-07 an invalid charge is our defect: 500", err: &payment.ValidationError{Field: "charge.id", Reason: "must not be empty"},
			wantStatus: http.StatusInternalServerError, wantType: "about:blank"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h, _ := paymentHandler(t, &fakePayments{err: tc.err})

			rec := request(t, h, http.MethodPost, "/v1/payments", bearer(t, customerClaims()), paymentBody(payer))

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-07")
			assert.Equal(t, tc.wantRetry, rec.Header().Get("Retry-After"))
			var problem map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
			assert.Equal(t, tc.wantType, problem["type"])
			if tc.wantDetail != "" {
				assert.Equal(t, tc.wantDetail, problem["detail"])
			}
		})
	}
}

func TestPaymentHandlersWithoutIdentity(t *testing.T) {
	t.Parallel()

	fake := &fakePayments{}
	srv := httpapi.NewServer(httpapi.ServerDeps{Payments: fake, Log: slog.New(slog.DiscardHandler)})

	_, createErr := srv.CreatePayment(t.Context(), httpapi.CreatePaymentRequestObject{})
	_, getErr := srv.GetPayment(t.Context(), httpapi.GetPaymentRequestObject{})
	_, byBudgetErr := srv.GetPaymentByBudget(t.Context(), httpapi.GetPaymentByBudgetRequestObject{})

	for _, err := range []error{createErr, getErr, byBudgetErr} {
		require.Error(t, err, "RF-01 RF-02 a route without identity is a wiring defect")
	}
	assert.Empty(t, fake.calls)
}
