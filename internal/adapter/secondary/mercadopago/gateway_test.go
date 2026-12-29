package mercadopago_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/mercadopago"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const (
	payer     = "pagador@example.com"
	reference = "01937a70-1b2c-7d3e-8f40-5a6b7c8d9e0f-1"
)

var (
	// Montado aqui para o gosec não confundi-lo com uma credencial.
	fakeToken = strings.Repeat("t", 20)
	now       = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
)

// waitingOrder é a resposta do sandbox à criação, só com os campos que o adapter lê.
const waitingOrder = `{
	"id": "ORD01ABC", "status": "action_required", "status_detail": "waiting_transfer",
	"external_reference": "` + reference + `", "created_date": "2026-12-24T12:00:01.000Z", "total_amount": "250.00",
	"transactions": {"payments": [{
		"id": "PAY01", "amount": "250.00", "status": "action_required", "status_detail": "waiting_transfer",
		"date_of_expiration": "2026-12-24T08:30:01.000-04:00",
		"payment_method": {"id": "pix", "type": "bank_transfer", "qr_code": "copia-e-cola", "qr_code_base64": "aW1n", "ticket_url": "https://mp.example/t"}
	}]}
}`

// redirect manda as chamadas do SDK, que tem o endereço fixo, para o servidor do teste.
type redirect struct{ target *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.target.Scheme, r.target.Host

	return http.DefaultTransport.RoundTrip(req)
}

type server struct {
	gateway  *mercadopago.Gateway
	logs     *bytes.Buffer
	requests []*http.Request
	bodies   []string
}

func newServer(t *testing.T, handler http.HandlerFunc, change ...func(*mercadopago.Options)) *server {
	t.Helper()

	s := &server{logs: &bytes.Buffer{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.requests, s.bodies = append(s.requests, r), append(s.bodies, string(body))
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	require.NoError(t, err)
	s.gateway = newGateway(t, s.logs, redirect{target}, change...)

	return s
}

func newGateway(t *testing.T, logs io.Writer, transport http.RoundTripper, change ...func(*mercadopago.Options)) *mercadopago.Gateway {
	t.Helper()

	options := mercadopago.Options{
		AccessToken: fakeToken, Expiration: 30 * time.Minute, Now: func() time.Time { return now },
		Log: slog.New(slog.NewJSONHandler(logs, nil)), Transport: transport,
	}
	for _, c := range change {
		c(&options)
	}
	g, err := mercadopago.New(options)
	require.NoError(t, err)

	return g
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func newCharge(t *testing.T) port.NewCharge {
	t.Helper()

	email, err := payment.NewEmail(payer)
	require.NoError(t, err)

	return port.NewCharge{Reference: reference, Amount: 25000, Email: email, Key: "pay-" + reference}
}

func TestCreateCharge(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 RNF-01 sends the Pix with the key and only the email of the payer", func(t *testing.T) {
		t.Parallel()

		s := newServer(t, reply(http.StatusCreated, waitingOrder))

		got, err := s.gateway.CreateCharge(t.Context(), newCharge(t))

		require.NoError(t, err)
		assert.Equal(t, payment.Charge{
			ID: "ORD01ABC", Status: payment.ChargeWaiting, ExpiresAt: time.Date(2026, 12, 24, 12, 30, 1, 0, time.UTC),
			QRCode: "copia-e-cola", QRCodeBase64: "aW1n", TicketURL: "https://mp.example/t",
		}, got)
		require.Len(t, s.requests, 1)
		r := s.requests[0]
		assert.Equal(t, "POST /v1/orders", r.Method+" "+r.URL.Path)
		assert.Equal(t, "pay-"+reference, r.Header.Get("X-Idempotency-Key"))
		assert.Equal(t, "Bearer "+fakeToken, r.Header.Get("Authorization"))
		assert.JSONEq(t, `{
			"type": "online", "processing_mode": "automatic", "external_reference": "`+reference+`", "total_amount": "250.00",
			"payer": {"email": "`+payer+`"},
			"transactions": {"payments": [{
				"amount": "250.00", "expiration_time": "PT30M", "payment_method": {"id": "pix", "type": "bank_transfer"}
			}]}
		}`, s.bodies[0])
	})

	t.Run("RNF-09 asks the sandbox to approve only when configured", func(t *testing.T) {
		t.Parallel()

		s := newServer(t, reply(http.StatusCreated, waitingOrder), func(o *mercadopago.Options) { o.AutoApprove = true })

		_, err := s.gateway.CreateCharge(t.Context(), newCharge(t))

		require.NoError(t, err)
		assert.Contains(t, s.bodies[0], `"first_name":"APRO"`)
	})

	for name, tc := range map[string]struct {
		body string
		want time.Time
	}{
		"the creation date":   {body: `{"id":"ORD01","status":"action_required","created_date":"2026-12-24T11:59:00Z"}`, want: now.Add(29 * time.Minute)},
		"the current instant": {body: `{"id":"ORD01","status":"action_required"}`, want: now.Add(30 * time.Minute)},
	} {
		t.Run("RF-01 without a due date, counts from "+name, func(t *testing.T) {
			t.Parallel()

			s := newServer(t, reply(http.StatusCreated, tc.body))

			got, err := s.gateway.CreateCharge(t.Context(), newCharge(t))

			require.NoError(t, err)
			assert.Equal(t, tc.want, got.ExpiresAt)
		})
	}
}

func TestGetCharge(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		body string
		want payment.Charge
	}{
		"RF-03 RNF-01 paid, with the amount of the Pix": {
			body: `{"id":"ORD01","status":"processed","status_detail":"accredited","total_paid_amount":"9.99",
				"transactions":{"payments":[{"paid_amount":"250.00"}]}}`,
			want: payment.Charge{ID: "ORD01", Status: payment.ChargePaid, PaidCents: 25000},
		},
		"RF-03 paid, with the amount of the order": {
			body: `{"id":"ORD01","status":"processed","status_detail":"accredited","total_paid_amount":"250.00"}`,
			want: payment.Charge{ID: "ORD01", Status: payment.ChargePaid, PaidCents: 25000},
		},
		"RN-04 an unreadable amount is never the right one": {
			body: `{"id":"ORD01","status":"processed","status_detail":"accredited","total_paid_amount":"???"}`,
			want: payment.Charge{ID: "ORD01", Status: payment.ChargePaid},
		},
		"RN-04 a paid order without the amount": {
			body: `{"id":"ORD01","status":"processed","status_detail":"accredited"}`,
			want: payment.Charge{ID: "ORD01", Status: payment.ChargePaid},
		},
		"RN-03 an unknown state": {
			body: `{"id":"ORD01","status":"brand_new","status_detail":"thing"}`,
			want: payment.Charge{ID: "ORD01", Status: payment.ChargeUnknown},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := newServer(t, reply(http.StatusOK, tc.body))

			got, err := s.gateway.GetCharge(t.Context(), "ORD01")

			require.NoError(t, err)
			tc.want.ExpiresAt = now.Add(30 * time.Minute)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, "GET /v1/orders/ORD01", s.requests[0].Method+" "+s.requests[0].URL.Path)
			unknown := tc.want.Status == payment.ChargeUnknown
			assert.Equal(t, unknown, strings.Contains(s.logs.String(), `"msg":"mercadopago_unknown_status"`))
		})
	}
}

func TestFindCharge(t *testing.T) {
	t.Parallel()

	find := func(results string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/orders" {
				_, _ = io.WriteString(w, `{"data":[`+results+`],"paging":{"total":"1"}}`)
				return
			}
			for _, id := range []string{"PAID", "WAITING", "EXPIRED"} {
				if r.URL.Path == "/v1/orders/"+id {
					_, _ = io.WriteString(w, strings.Replace(waitingOrder, "ORD01ABC", id, 1))
				}
			}
		}
	}
	result := func(id, status, detail, created string) string {
		return `{"id":"` + id + `","external_reference":"` + reference + `","status":"` + status +
			`","status_detail":"` + detail + `","created_date":"` + created + `"}`
	}
	expired := result("EXPIRED", "canceled", "expired", "2026-12-24T11:50:00Z")
	expiredOld := result("OLD", "canceled", "expired", "2026-12-24T11:40:00Z")
	waiting := result("WAITING", "action_required", "waiting_transfer", "2026-12-24T11:30:00Z")
	paid := result("PAID", "processed", "accredited", "2026-12-24T11:20:00Z")

	for name, tc := range map[string]struct{ results, want string }{
		"RF-01 prefers the paid":          {results: strings.Join([]string{expired, waiting, paid}, ","), want: "PAID"},
		"RF-01 then the open":             {results: strings.Join([]string{expired, waiting}, ","), want: "WAITING"},
		"RF-01 then the newest":           {results: strings.Join([]string{expiredOld, expired}, ","), want: "EXPIRED"},
		"RF-01 ignores another reference": {results: `{"id":"OTHER","external_reference":"x","status":"processed","status_detail":"accredited"},` + waiting, want: "WAITING"},
	} {
		t.Run(name+" and reads it with the QR", func(t *testing.T) {
			t.Parallel()

			s := newServer(t, find(tc.results))

			got, err := s.gateway.FindCharge(t.Context(), reference, now.Add(-time.Hour))

			require.NoError(t, err)
			assert.Equal(t, tc.want, got.ID)
			assert.NotEmpty(t, got.QRCode)
			query := s.requests[0].URL.Query()
			assert.Equal(t, reference, query.Get("external_reference"))
			assert.Equal(t, "2026-12-24T11:00:00Z", query.Get("begin_date"))
			assert.Equal(t, "2026-12-24T12:05:00Z", query.Get("end_date"))
		})
	}

	t.Run("RF-06 found but not readable is not the same as nonexistent", func(t *testing.T) {
		t.Parallel()

		s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/orders" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, `{"data":[`+waiting+`]}`)
		})

		_, err := s.gateway.FindCharge(t.Context(), reference, now)

		require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		require.NotErrorIs(t, err, port.ErrChargeNotFound)
	})

	t.Run("RF-01 nothing found, within the 30 days that the search accepts", func(t *testing.T) {
		t.Parallel()

		s := newServer(t, find(""))

		_, err := s.gateway.FindCharge(t.Context(), reference, now.Add(-90*24*time.Hour))

		require.ErrorIs(t, err, port.ErrChargeNotFound)
		assert.Equal(t, "2026-11-24T12:05:00Z", s.requests[0].URL.Query().Get("begin_date"))
	})
}

func TestCancelAndRefund(t *testing.T) {
	t.Parallel()

	s := newServer(t, reply(http.StatusOK, waitingOrder))

	require.NoError(t, s.gateway.CancelCharge(t.Context(), "ORD01", "cancel-1"))
	require.NoError(t, s.gateway.RefundCharge(t.Context(), "ORD01", "refund-1"))

	for i, want := range []struct{ path, key string }{
		{path: "/v1/orders/ORD01/cancel", key: "cancel-1"}, {path: "/v1/orders/ORD01/refund", key: "refund-1"},
	} {
		assert.Equal(t, "POST "+want.path, s.requests[i].Method+" "+s.requests[i].URL.Path, "RF-06")
		assert.Equal(t, want.key, s.requests[i].Header.Get("X-Idempotency-Key"), "RF-06 RNF-04")
		assert.Empty(t, s.bodies[i], "RF-06 without a body, the refund is of the whole order")
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()

	// O corpo de erro do Mercado Pago pode repetir o que foi enviado.
	const body = `{"errors":[{"code":"x","message":"invalid payer ` + payer + `"}]}`
	for status, want := range map[int]error{
		http.StatusBadRequest: port.ErrChargeRejected, http.StatusPaymentRequired: port.ErrChargeRejected,
		http.StatusUnprocessableEntity: port.ErrChargeRejected,
		http.StatusConflict:            port.ErrChargeConflict, http.StatusLocked: port.ErrChargeConflict,
		http.StatusUnauthorized: port.ErrGatewayUnavailable, http.StatusForbidden: port.ErrGatewayUnavailable,
		http.StatusTooManyRequests: port.ErrGatewayUnavailable, http.StatusInternalServerError: port.ErrGatewayUnavailable,
	} {
		t.Run("RF-01 RNF-02 RNF-03 "+http.StatusText(status), func(t *testing.T) {
			t.Parallel()

			s := newServer(t, reply(status, body))

			_, err := s.gateway.CreateCharge(t.Context(), newCharge(t))

			require.ErrorIs(t, err, want)
			for _, secret := range []string{payer, fakeToken, "invalid payer"} {
				assert.NotContains(t, err.Error()+s.logs.String(), secret)
			}
			assert.Len(t, s.requests, 1, "RNF-05 the SDK does not retry")
		})
	}

	t.Run("RF-04 a 404 is about the charge, except when creating", func(t *testing.T) {
		t.Parallel()

		s := newServer(t, reply(http.StatusNotFound, body))

		_, getErr := s.gateway.GetCharge(t.Context(), "ORD01")
		_, createErr := s.gateway.CreateCharge(t.Context(), newCharge(t))

		require.ErrorIs(t, getErr, port.ErrChargeNotFound)
		require.ErrorIs(t, createErr, port.ErrGatewayUnavailable)
		_, findErr := s.gateway.FindCharge(t.Context(), reference, now)
		require.ErrorIs(t, findErr, port.ErrGatewayUnavailable, "only an empty list says that the charge does not exist")
	})

	for name, body := range map[string]string{"empty": "", "not JSON": "<html>", "without ID": "{}"} {
		t.Run("RF-01 a response "+name+" is not a charge", func(t *testing.T) {
			t.Parallel()

			s := newServer(t, reply(http.StatusCreated, body))

			_, err := s.gateway.CreateCharge(t.Context(), newCharge(t))

			require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		})
	}
}

// brokenBody falha no meio da leitura.
type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, errors.New("connection closed") }

// roundTripper responde sem rede, para os testes com o relógio falso do synctest.
type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestTimeoutAndCircuit(t *testing.T) {
	t.Parallel()

	t.Run("RNF-05 a slow Mercado Pago fails in 5 s", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			g := newGateway(t, io.Discard, roundTripper(func(r *http.Request) (*http.Response, error) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}))
			began := time.Now()

			_, err := g.GetCharge(t.Context(), "ORD01")

			require.ErrorIs(t, err, port.ErrGatewayUnavailable)
			assert.ErrorContains(t, err, "timeout")
			assert.Equal(t, 5*time.Second, time.Since(began))
		})
	})

	t.Run("RNF-05 opens after 5 failures and closes after 30 s", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var calls atomic.Int32
			down := true
			logs := &bytes.Buffer{}
			g := newGateway(t, logs, roundTripper(func(*http.Request) (*http.Response, error) {
				calls.Add(1)
				if down {
					return respond(http.StatusInternalServerError, "{}"), nil
				}
				return respond(http.StatusOK, waitingOrder), nil
			}))

			for range 6 {
				_, err := g.GetCharge(t.Context(), "ORD01")
				require.ErrorIs(t, err, port.ErrGatewayUnavailable)
			}
			assert.Equal(t, int32(5), calls.Load(), "the sixth call does not leave")
			assert.Contains(t, logs.String(), `"msg":"payment_gateway_circuit","state":"open"`)

			down = false
			time.Sleep(31 * time.Second)
			for range 2 {
				_, err := g.GetCharge(t.Context(), "ORD01")
				require.NoError(t, err)
			}
			assert.Contains(t, logs.String(), `"state":"closed"`)
		})
	})

	t.Run("RNF-05 a cancellation while reading the answer does not open the circuit", func(t *testing.T) {
		t.Parallel()

		logs := &bytes.Buffer{}
		ctx, cancel := context.WithCancel(t.Context())
		g := newGateway(t, logs, roundTripper(func(*http.Request) (*http.Response, error) {
			cancel()
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(brokenBody{})}, nil
		}))

		for range 6 {
			_, err := g.GetCharge(ctx, "ORD01")
			require.ErrorIs(t, err, context.Canceled)
		}

		assert.Empty(t, logs.String())
	})

	t.Run("RNF-05 refusals and cancellations do not open the circuit", func(t *testing.T) {
		t.Parallel()

		logs := &bytes.Buffer{}
		g := newGateway(t, logs, roundTripper(func(r *http.Request) (*http.Response, error) {
			if err := r.Context().Err(); err != nil {
				return nil, err
			}
			return respond(http.StatusConflict, "{}"), nil
		}))
		canceled, cancel := context.WithCancel(t.Context())
		cancel()

		for range 6 {
			require.ErrorIs(t, g.CancelCharge(t.Context(), "ORD01", "k"), port.ErrChargeConflict)
		}
		for range 6 {
			err := g.CancelCharge(canceled, "ORD01", "k")
			require.ErrorIs(t, err, context.Canceled)
			require.ErrorIs(t, err, port.ErrGatewayUnavailable)
		}

		assert.Empty(t, logs.String())
	})
}
