//go:build integration

package bootstrap_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// fakeMercadoPago responde no lugar da API de Orders, com uma order por vez.
type fakeMercadoPago struct {
	mu        sync.Mutex
	status    string // "status/detalhe" da order
	reference string
	refunds   int
	// refuseRefund faz o estorno responder 500.
	refuseRefund bool
	// hold, se houver, segura toda chamada até ser fechado; held avisa que uma está presa.
	hold chan struct{}
	held chan struct{}
	// creating, se houver, imita a API real com pedidos simultâneos: a primeira criação espera
	// por ele, as outras recebem 409, e a busca, que avisa em searches, ainda não acha nada.
	creating chan struct{}
	searches chan struct{}
	started  bool
}

func (m *fakeMercadoPago) set(change func(*fakeMercadoPago)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(m)
}

func (m *fakeMercadoPago) RoundTrip(r *http.Request) (*http.Response, error) {
	var body string
	if r.Body != nil {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		body = string(raw)
	}
	if resp := m.simultaneous(r); resp != nil {
		return resp, nil
	}
	m.mu.Lock()
	hold, held := m.hold, m.held
	m.mu.Unlock()
	if hold != nil {
		select {
		case held <- struct{}{}:
		default:
		}
		select {
		case <-hold:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	code := http.StatusOK
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/orders":
		_, after, _ := strings.Cut(body, `"external_reference":"`)
		m.reference, _, _ = strings.Cut(after, `"`)
		m.status, code = "action_required/waiting_transfer", http.StatusCreated
	case strings.HasSuffix(r.URL.Path, "/refund"):
		if m.refuseRefund {
			return m.respond(http.StatusInternalServerError, "{}"), nil
		}
		m.refunds++
		m.status = "refunded/refunded"
	}
	status, detail, _ := strings.Cut(m.status, "/")

	return m.respond(code, fmt.Sprintf(`{"id":"ORD01ABC","status":%q,"status_detail":%q,"external_reference":%q,
		"total_paid_amount":"250.00","transactions":{"payments":[{"payment_method":{"qr_code":"pix"}}]}}`,
		status, detail, m.reference)), nil
}

// simultaneous responde às chamadas feitas enquanto a primeira criação não termina. Devolve nil
// quando a resposta é a normal.
func (m *fakeMercadoPago) simultaneous(r *http.Request) *http.Response {
	m.mu.Lock()
	creating, first := m.creating, !m.started
	create := r.Method == http.MethodPost && r.URL.Path == "/v1/orders"
	m.started = m.started || (creating != nil && create)
	m.mu.Unlock()

	switch {
	case creating == nil:
		return nil
	case create && first:
		select {
		case <-creating:
		case <-r.Context().Done():
		}
		return nil
	case create:
		return m.respond(http.StatusConflict, `{"errors":[{"code":"idempotency_key_already_used"}]}`)
	default:
		m.searches <- struct{}{}
		return m.respond(http.StatusOK, `{"data":[]}`)
	}
}

func (m *fakeMercadoPago) respond(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

var webhookKey = strings.Repeat("w", 32)

func newMercadoPagoAPI(t *testing.T, change func(*config.Config)) (*budgetAPI, *fakeMercadoPago) {
	t.Helper()

	mp := &fakeMercadoPago{}
	api := newAPI(t, func(cfg *config.Config) {
		cfg.DevRoutesEnabled, cfg.PaymentGateway = true, config.GatewayMercadoPago
		cfg.MPAccessToken, cfg.MPWebhookSecret = strings.Repeat("t", 20), webhookKey
		change(cfg)
	}, mp)

	return api, mp
}

// notify manda o aviso como o Mercado Pago, sem token. signedID é o ID que a assinatura cobre.
func (api *budgetAPI) notify(t *testing.T, dataID, signedID string) int {
	t.Helper()

	mac := hmac.New(sha256.New, []byte(webhookKey))
	mac.Write([]byte("id:" + signedID + ";request-id:mp-1;ts:1735041600;"))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+"/v1/webhooks/mercadopago?type=order&data.id="+dataID,
		strings.NewReader(`{"action":"order.processed"}`))
	require.NoError(t, err)
	req.Header.Set("X-Signature", "ts=1735041600,v1="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Request-Id", "mp-1")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())

	return resp.StatusCode
}

func TestMercadoPagoWebhook(t *testing.T) {
	api, mp := newMercadoPagoAPI(t, func(cfg *config.Config) { cfg.RefundMaxAttempts = 1 })
	budgetID, id := api.charged(t, "os-mp")
	mp.set(func(m *fakeMercadoPago) { m.status = "processed/accredited" })

	// A conferência da cobrança nova é minutos depois: só o aviso explica a aprovação.
	assert.Equal(t, http.StatusUnauthorized, api.notify(t, "ORD01ABC", "ORD-OTHER"), "RF-03 the signature of another ID")
	assert.Equal(t, http.StatusOK, api.notify(t, "ORD-UNKNOWN", "ORD-UNKNOWN"), "RF-03 an unknown charge")
	got := api.call(t, http.MethodGet, "/v1/payments/"+id, customerToken(t, owner), "")
	assert.Equal(t, "PENDING", got.body["status"], "RF-03 nothing changed")

	assert.Equal(t, http.StatusOK, api.notify(t, "ORD01ABC", "ord01abc"), "RF-03 signed in lowercase")
	approved := api.waitStatus(t, id, "APPROVED")
	assert.Equal(t, http.StatusOK, api.notify(t, "ORD01ABC", "ORD01ABC"), "RF-03 a repeated notice")
	assert.Equal(t, approved.body, api.waitStatus(t, id, "APPROVED").body, "RF-03 changes nothing")
	assert.Equal(t, http.StatusNotFound, api.call(t, http.MethodPost, "/v1/dev/payments/"+id+"/simulate",
		employeeToken(t, port.RoleAttendant), `{"outcome":"PAID"}`).status, "RF-08 there is no simulator")

	// O estorno falha até o limite, alguém estorna no painel, e o aviso fecha o pagamento.
	mp.set(func(m *fakeMercadoPago) { m.refuseRefund = true })
	canceled := api.call(t, http.MethodPost, "/v1/dev/service-orders/os-mp/cancel", employeeToken(t, port.RoleAttendant), "")
	require.Equal(t, http.StatusNoContent, canceled.status)
	api.waitStatus(t, id, "REFUND_FAILED")
	mp.set(func(m *fakeMercadoPago) { m.status = "refunded/refunded" })
	assert.Equal(t, http.StatusOK, api.notify(t, "ORD01ABC", "ORD01ABC"))
	api.waitStatus(t, id, "REFUNDED")

	assert.Equal(t, "CANCELED", api.call(t, http.MethodGet, "/v1/budgets/"+budgetID, customerToken(t, owner), "").body["status"], "RF-07")
	logs := api.logs.String()
	assert.Contains(t, logs, `"msg":"webhook_signature_invalid"`)
	assert.Contains(t, logs, `"msg":"payment_refund_failed"`)
	for _, secret := range []string{webhookKey, strings.Repeat("t", 20), "v1=", payerEmail} {
		assert.NotContains(t, logs, secret, "RNF-02 RNF-03")
	}
}

func TestSlowMercadoPago(t *testing.T) {
	api, mp := newMercadoPagoAPI(t, func(*config.Config) {})
	budgetID := api.approvedBudget(t, "os-slow")
	hold := make(chan struct{})
	mp.set(func(m *fakeMercadoPago) { m.hold, m.held = hold, make(chan struct{}, 1) })

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+"/v1/payments", strings.NewReader(chargeBody(budgetID)))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+customerToken(t, owner))
	req.Header.Set("Content-Type", "application/json")
	status := make(chan int, 1)
	go func() {
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			status <- 0
			return
		}
		_ = resp.Body.Close()
		status <- resp.StatusCode
	}()
	<-mp.held

	start := time.Now()
	for range 20 {
		assert.Equal(t, http.StatusOK, api.call(t, http.MethodGet, "/v1/budgets/"+budgetID, customerToken(t, owner), "").status)
	}
	assert.Less(t, time.Since(start), 2*time.Second, "RNF-05 the other routes do not wait for Mercado Pago")
	assert.Empty(t, status, "the charge is still waiting")

	close(hold)
	assert.Equal(t, http.StatusCreated, <-status)
}

func TestSimultaneousChargesWithMercadoPago(t *testing.T) {
	api, mp := newMercadoPagoAPI(t, func(*config.Config) {})
	budgetID := api.approvedBudget(t, "os-double-click")
	creating, searches := make(chan struct{}), make(chan struct{}, 10)
	mp.set(func(m *fakeMercadoPago) { m.creating, m.searches = creating, searches })

	type answer struct {
		status int
		id     string
	}
	token, answers := customerToken(t, owner), make(chan answer, 3)
	for range 3 {
		go func() {
			var body struct{ ID string }
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, api.url+"/v1/payments", strings.NewReader(chargeBody(budgetID)))
			if err != nil {
				answers <- answer{}
				return
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				answers <- answer{}
				return
			}
			defer func() { _ = resp.Body.Close() }()
			_ = json.NewDecoder(resp.Body).Decode(&body)
			answers <- answer{status: resp.StatusCode, id: body.ID}
		}()
	}
	// Dois pedidos buscam antes de criar, porque o pagamento já existe, e dois buscam depois do
	// 409. Com as quatro buscas feitas, só resta esperar o primeiro.
	for range 4 {
		select {
		case <-searches:
		case <-time.After(5 * time.Second):
			assert.Fail(t, "a request did not reach Mercado Pago")
		}
	}
	close(creating)

	statuses, ids := map[int]int{}, map[string]bool{}
	for range 3 {
		got := <-answers
		statuses[got.status]++
		ids[got.id] = true
	}
	assert.Equal(t, map[int]int{http.StatusCreated: 1, http.StatusOK: 2}, statuses, "RF-01 RNF-04 nobody gets 503")
	assert.Len(t, ids, 1, "RF-01 RN-02 the same charge for all")
}
