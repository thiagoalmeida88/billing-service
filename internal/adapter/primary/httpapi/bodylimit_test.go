package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const bodyLimit = 64 << 10

// padded completa o JSON com espaços até o tamanho pedido: continua válido.
func padded(body string, size int) string {
	return strings.Repeat(" ", size-len(body)) + body
}

func TestBodyLimit(t *testing.T) {
	t.Parallel()

	const rejectBody = `{"reason":"PRICE_TOO_HIGH"}`
	reject := "/v1/budgets/" + budgetID.String() + "/reject"

	tests := []struct {
		name      string
		target    string
		employee  bool
		body      string
		want      int
		wantCalls []string
	}{
		{name: "RF-05 reject at the limit", target: reject, body: padded(rejectBody, bodyLimit), want: http.StatusOK, wantCalls: []string{"Reject"}},
		{name: "RF-05 RNF-03 reject over the limit", target: reject, body: padded(rejectBody, bodyLimit+1), want: http.StatusRequestEntityTooLarge},
		{name: "RF-05 what comes after the JSON is not read", target: reject, body: rejectBody + strings.Repeat(" ", bodyLimit), want: http.StatusOK, wantCalls: []string{"Reject"}},
		{name: "RF-01 create at the limit", target: devCreate, employee: true, body: padded(createBody, bodyLimit), want: http.StatusCreated, wantCalls: []string{"Price"}},
		{name: "RF-01 RNF-03 create over the limit", target: devCreate, employee: true, body: padded(createBody, bodyLimit+1), want: http.StatusRequestEntityTooLarge},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			claims := customerClaims()
			if tc.employee {
				claims = employeeClaims()
			}
			fake := &fakeBudgets{view: pendingView(), created: true}

			rec := request(t, devHandler(t, fake), http.MethodPost, tc.target, bearer(t, claims), tc.body)

			assert.Equal(t, tc.want, rec.Code)
			assert.Equal(t, tc.wantCalls, fake.calls)
			if tc.want != http.StatusRequestEntityTooLarge {
				return
			}
			assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
			var problem map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
			assert.Equal(t, "about:blank", problem["type"])
			assert.Equal(t, "The request body must have at most 65536 bytes.", problem["detail"])
		})
	}

	// Em HTTP de verdade: sem fechar a conexão, o servidor leria o resto do corpo para reaproveitá-la.
	t.Run("RNF-03 over the limit closes the connection", func(t *testing.T) {
		t.Parallel()

		srv := httptest.NewServer(devHandler(t, &fakeBudgets{}))
		t.Cleanup(srv.Close)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+reject, strings.NewReader(padded(rejectBody, bodyLimit+1)))
		require.NoError(t, err)
		req.Header.Set("Authorization", bearer(t, customerClaims()))
		req.Header.Set("Content-Type", "application/json")

		res, err := srv.Client().Do(req)
		require.NoError(t, err)
		t.Cleanup(func() { _ = res.Body.Close() })
		_, err = io.Copy(io.Discard, res.Body)
		require.NoError(t, err)

		assert.Equal(t, http.StatusRequestEntityTooLarge, res.StatusCode)
		assert.True(t, res.Close)
	})
}
