package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
)

func jsonLogger() (*slog.Logger, *bytes.Buffer) {
	var logs bytes.Buffer

	return slog.New(slog.NewJSONHandler(&logs, nil)), &logs
}

// entries devolve as linhas do log com a mensagem msg.
func entries(t *testing.T, logs *bytes.Buffer, msg string) []map[string]any {
	t.Helper()

	var found []map[string]any
	for line := range strings.Lines(logs.String()) {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry), "every log line must be JSON")
		if entry["msg"] == msg {
			found = append(found, entry)
		}
	}

	return found
}

func TestAccessLog(t *testing.T) {
	t.Parallel()

	status := func(code int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })
	}
	tests := []struct {
		name       string
		handler    http.Handler
		wantStatus int
		wantLevel  string
	}{
		{name: "RF-06 logs an implicit 200", handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), wantStatus: http.StatusOK, wantLevel: "INFO"},
		{name: "RF-06 logs 4xx as info", handler: status(http.StatusConflict), wantStatus: http.StatusConflict, wantLevel: "INFO"},
		{name: "RF-06 logs 500 as error", handler: status(http.StatusInternalServerError), wantStatus: http.StatusInternalServerError, wantLevel: "ERROR"},
		{name: "RF-06 logs 503 as error", handler: status(http.StatusServiceUnavailable), wantStatus: http.StatusServiceUnavailable, wantLevel: "ERROR"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			log, logs := jsonLogger()

			serve(t, httpapi.AccessLog(log)(tc.handler), http.MethodGet, "/")

			lines := entries(t, logs, "http_request")
			require.Len(t, lines, 1)
			assert.EqualValues(t, tc.wantStatus, lines[0]["status"])
			assert.Equal(t, tc.wantLevel, lines[0]["level"])
		})
	}

	t.Run("RF-06 gets the route through middlewares that copy the request", func(t *testing.T) {
		t.Parallel()

		log, logs := jsonLogger()
		mux := http.NewServeMux()
		mux.Handle("GET /v1/budgets/{id}", status(http.StatusOK))
		copyRequest := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(r.Context()))
			})
		}

		serve(t, httpapi.AccessLog(log)(copyRequest(httpapi.ProblemFallback(mux))), http.MethodGet, "/v1/budgets/42")

		lines := entries(t, logs, "http_request")
		require.Len(t, lines, 1)
		assert.Equal(t, "GET /v1/budgets/{id}", lines[0]["route"])
	})
}

func TestNewHandlerAccessLog(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		method     string
		target     string
		authorized bool
		wantRoute  string
		wantStatus int
	}{
		{name: "RF-06 logs a known route", method: http.MethodGet, target: "/v1/health", wantRoute: "GET /v1/health", wantStatus: http.StatusOK},
		{name: "RF-06 logs an unknown route with an empty route", method: http.MethodGet, target: "/v1/nao-existe", authorized: true, wantStatus: http.StatusNotFound},
		{name: "RF-06 logs a refused request with an empty route", method: http.MethodGet, target: "/v1/nao-existe", wantStatus: http.StatusUnauthorized},
		{name: "RF-06 logs a wrong method with an empty route", method: http.MethodDelete, target: "/v1/health", wantStatus: http.StatusMethodNotAllowed},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			log, logs := jsonLogger()
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.target, http.NoBody)
			req.Header.Set("X-Request-Id", "abc-123")
			if tc.authorized {
				req.Header.Set("Authorization", bearer(t, customerClaims()))
			}

			httpapi.NewHandler(httpapi.NewServer(), testAuth(), log).ServeHTTP(rec, req)

			assert.Equal(t, "abc-123", rec.Result().Header.Get("X-Request-Id"))

			lines := entries(t, logs, "http_request")
			require.Len(t, lines, 1)
			entry := lines[0]
			assert.Equal(t, "abc-123", entry["request_id"])
			assert.Equal(t, tc.method, entry["method"])
			assert.Equal(t, tc.wantRoute, entry["route"])
			assert.EqualValues(t, tc.wantStatus, entry["status"])
			assert.GreaterOrEqual(t, entry["duration_ms"], 0.0)

			fields := make([]string, 0, len(entry))
			for field := range entry {
				fields = append(fields, field)
			}
			assert.ElementsMatch(t,
				[]string{"time", "level", "msg", "request_id", "method", "route", "status", "duration_ms"},
				fields, "a new field must be checked against TechSpec §6")
		})
	}

	t.Run("RF-06 RNF-04 does not log a made-up method", func(t *testing.T) {
		t.Parallel()

		log, logs := jsonLogger()

		serve(t, httpapi.NewHandler(httpapi.NewServer(), testAuth(), log), "eyJhbGciOiJIUzI1NiJ9.secret", "/v1/health")

		lines := entries(t, logs, "http_request")
		require.Len(t, lines, 1)
		assert.Equal(t, "_OTHER", lines[0]["method"])
		assert.NotContains(t, logs.String(), "secret")
	})
}

func TestNewHandlerLogPrivacy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		server  httpapi.StrictServerInterface
		target  string
		wantMsg string
	}{
		{name: "RF-06 RNF-04 success logs no request data", server: httpapi.NewServer(), target: "/v1/health", wantMsg: "http_request"},
		{name: "RF-06 RNF-04 refused token logs no request data", server: httpapi.NewServer(), target: "/v1/secret-path", wantMsg: "http_request"},
		{name: "RF-06 RNF-04 handler error logs no request data", server: failingServer{err: errors.New("boom")}, target: "/v1/health", wantMsg: "request_failed"},
		{name: "RF-06 RNF-04 panic logs no request data", server: panickingServer{}, target: "/v1/health", wantMsg: "panic_recovered"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			log, logs := jsonLogger()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.target+"?q=secret-query", strings.NewReader("secret-body"))
			req.Header.Set("Authorization", "Bearer secret-token")
			req.Header.Set("X-Custom", "secret-header")

			httpapi.NewHandler(tc.server, testAuth(), log).ServeHTTP(httptest.NewRecorder(), req)

			require.Len(t, entries(t, logs, tc.wantMsg), 1)
			assert.NotContains(t, logs.String(), "secret")
		})
	}
}
