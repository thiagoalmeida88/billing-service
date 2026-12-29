package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
)

type fakeWebhook struct {
	verifyErr, notifyErr error
	// frozen segura o aviso até o prazo, como um banco travado.
	frozen bool

	verified []string
	notified []string
}

func (f *fakeWebhook) Verify(signature, requestID, dataID string) error {
	f.verified = []string{signature, requestID, dataID}
	return f.verifyErr
}

func (f *fakeWebhook) Notify(ctx context.Context, chargeID string) error {
	f.notified = append(f.notified, chargeID)
	if f.frozen {
		<-ctx.Done()
		return ctx.Err()
	}

	return f.notifyErr
}

const webhookTarget = "/v1/webhooks/mercadopago"

func TestWebhookRoute(t *testing.T) {
	t.Parallel()

	send := func(t *testing.T, fake *fakeWebhook, target string) (rec *httptest.ResponseRecorder, logs string) {
		t.Helper()

		log, buffer := jsonLogger()
		deps := httpapi.ServerDeps{Readiness: fakeReadinessChecker{}, Log: log}
		if fake != nil {
			deps.Webhook, deps.Notifications = fake, fake
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, target,
			strings.NewReader(`{"action":"order.refunded","data":{"id":"ORD-FROM-THE-BODY"}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Signature", "ts=1,v1=abcdef")
		req.Header.Set("X-Request-Id", "mp-request")
		rec = httptest.NewRecorder()
		httpapi.NewHandler(httpapi.NewServer(deps), testAuth(), false, log).ServeHTTP(rec, req)

		return rec, buffer.String()
	}

	t.Run("RF-03 a signed notice, without a token: 200, and only the signed ID counts", func(t *testing.T) {
		t.Parallel()

		fake := &fakeWebhook{}

		rec, logs := send(t, fake, webhookTarget+"?data.id=ORD01&type=order")

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Empty(t, rec.Body.String())
		assert.Equal(t, []string{"ts=1,v1=abcdef", "mp-request", "ORD01"}, fake.verified)
		assert.Equal(t, []string{"ORD01"}, fake.notified)
		assert.NotContains(t, logs, "ORD-FROM-THE-BODY", "the body does not go to the log")
	})

	t.Run("RF-03 RNF-03 RNF-06 an invalid signature: 401 without the reason", func(t *testing.T) {
		t.Parallel()

		fake := &fakeWebhook{verifyErr: errors.New("signature mismatch")}

		rec, logs := send(t, fake, webhookTarget+"?data.id=ORD01")

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-07")
		assert.NotContains(t, rec.Body.String(), "mismatch")
		assert.Empty(t, fake.notified)
		assert.Contains(t, logs, `"msg":"webhook_signature_invalid"`)
		assert.Contains(t, logs, "signature mismatch")
		assert.NotContains(t, logs, "abcdef")
	})

	t.Run("RF-03 a notice without the ID is verified as it came", func(t *testing.T) {
		t.Parallel()

		fake := &fakeWebhook{verifyErr: errors.New("signature mismatch")}

		rec, _ := send(t, fake, webhookTarget)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("RF-03 a failure to schedule: 500, and Mercado Pago sends it again", func(t *testing.T) {
		t.Parallel()

		rec, _ := send(t, &fakeWebhook{notifyErr: errors.New("database is down")}, webhookTarget+"?data.id=ORD01")

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), "database")
	})

	t.Run("RNF-06 answers in 5 s even with the database frozen", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			began := time.Now()

			rec, _ := send(t, &fakeWebhook{frozen: true}, webhookTarget+"?data.id=ORD01")

			assert.Equal(t, http.StatusInternalServerError, rec.Code)
			assert.Equal(t, 5*time.Second, time.Since(began))
		})
	})

	t.Run("RF-08 with the simulator there is no webhook: 404", func(t *testing.T) {
		t.Parallel()

		rec, _ := send(t, nil, webhookTarget+"?data.id=ORD01")

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})

	for _, target := range []string{webhookTarget + "/", "/v1/webhooks", "/v1/webhooks/%6dercadopago", "/v1//webhooks/mercadopago"} {
		t.Run("RF-03 only the exact path is public: "+target, func(t *testing.T) {
			t.Parallel()

			fake := &fakeWebhook{}

			rec, _ := send(t, fake, target)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.Empty(t, fake.verified)
		})
	}
}
