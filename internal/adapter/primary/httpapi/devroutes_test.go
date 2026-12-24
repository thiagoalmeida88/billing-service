package httpapi_test

import (
	"cmp"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
)

func TestDevRoutesMiddleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		enabled bool
		path    string
		want    int
	}{
		{name: "RF-08 disabled: a dev route is 404", path: "/v1/dev/budgets", want: http.StatusNotFound},
		{name: "RF-08 disabled: any path under /v1/dev is 404", path: "/v1/dev/service-orders/os-1/cancel", want: http.StatusNotFound},
		{name: "RF-08 disabled: /v1/dev itself is 404", path: "/v1/dev", want: http.StatusNotFound},
		{name: "RF-08 disabled: an encoded letter does not get around it", path: "/v1/%64ev/budgets", want: http.StatusNotFound},
		{name: "RF-08 disabled: other routes do not change", path: "/v1/budgets", want: http.StatusTeapot},
		{name: "RF-08 disabled: a similar prefix does not change", path: "/v1/devices", want: http.StatusTeapot},
		{name: "RF-08 enabled: a dev route passes", enabled: true, path: "/v1/dev/budgets", want: http.StatusTeapot},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
			rec := httptest.NewRecorder()

			httpapi.DevRoutes(tc.enabled)(next).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, tc.path, http.NoBody))

			assert.Equal(t, tc.want, rec.Code)
			if tc.want == http.StatusNotFound {
				assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-03")
			}
		})
	}

	t.Run("RF-08 disabled by default in the handler: 401 without a token, 404 with one", func(t *testing.T) {
		t.Parallel()

		log, _ := jsonLogger()
		h := httpapi.NewHandler(newServer(), testAuth(), false, log)

		assert.Equal(t, http.StatusUnauthorized, serveWith(t, h, http.MethodPost, "/v1/dev/budgets", "").Code)
		assert.Equal(t, http.StatusNotFound, serveWith(t, h, http.MethodPost, "/v1/dev/budgets", bearer(t, employeeClaims())).Code)
	})
}

// Com o mux de verdade: ele decodifica cada segmento antes de escolher a rota.
func TestDevRoutesDisabledWithEncodedPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		method string // POST, se vazio
		target string
		want   int // 404, se zero
	}{
		{name: "RF-08 create, plain", target: "/v1/dev/budgets"},
		{name: "RF-08 create, encoded letter", target: "/v1/%64ev/budgets"},
		{name: "RF-08 create, whole segment encoded", target: "/v1/%64%65%76/budgets"},
		{name: "RF-08 create, encoded version", target: "/%761/dev/budgets"},
		{name: "RF-08 create, encoded slash", target: "/v1/dev%2Fbudgets"},
		{name: "RF-08 cancel, plain", target: "/v1/dev/service-orders/os-1/cancel"},
		{name: "RF-08 cancel, encoded letter", target: "/v1/%64ev/service-orders/os-1/cancel"},
		{name: "RF-08 double encoding", target: "/v1/%2564ev/budgets"},
		{name: "RF-08 encoded dot segments", target: "/v1/x/%2e%2e/dev/budgets"},
		// O mux só redireciona para o caminho limpo, que responde 404.
		{name: "RF-08 double slash", target: "http://example.com//v1/dev/budgets", want: http.StatusTemporaryRedirect},
		{name: "RF-08 dot segments", target: "/v1/x/../dev/budgets", want: http.StatusTemporaryRedirect},
		{name: "RF-08 CONNECT", method: http.MethodConnect, target: "/v1/dev/budgets"},
		{name: "RF-08 CONNECT with a double slash", method: http.MethodConnect, target: "http://example.com//v1/dev/budgets"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeBudgets{view: pendingView(), created: true}
			h, _ := budgetHandler(t, fake)

			// CONNECT com caminho não passa pelo httptest.NewRequest, que espera host:porta.
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, tc.target, strings.NewReader(createBody))
			req.Method = cmp.Or(tc.method, http.MethodPost)
			req.Header.Set("Authorization", bearer(t, employeeClaims()))
			rec := httptest.NewRecorder()

			h.ServeHTTP(rec, req)

			assert.Empty(t, fake.calls, "RF-08 the port is not called")
			assert.Equal(t, cmp.Or(tc.want, http.StatusNotFound), rec.Code)
			if tc.want == 0 {
				assert.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"), "RNF-03")
			}
		})
	}
}
