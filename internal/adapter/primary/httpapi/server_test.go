package httpapi_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

func serve(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody))

	return rec
}

type fakeReadinessChecker struct{ err error }

func (c fakeReadinessChecker) Ready(context.Context) error { return c.err }

// newServer devolve um Server com todas as dependências no ar.
func newServer() *httpapi.Server {
	return httpapi.NewServer(httpapi.ServerDeps{Readiness: fakeReadinessChecker{}, Log: slog.New(slog.DiscardHandler)})
}

func TestNewHandler(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		method          string
		target          string
		authorization   string
		wantStatus      int
		wantContentType string
		wantAllow       string
		wantBody        string
	}{
		{
			name:            "RF-01 health returns 200 without a token",
			method:          http.MethodGet,
			target:          "/v1/health",
			wantStatus:      http.StatusOK,
			wantContentType: "application/json",
			wantBody:        `{"status":"ok"}`,
		},
		{
			name:            "RF-02 ready returns 200 without a token when the dependencies answer",
			method:          http.MethodGet,
			target:          "/v1/ready",
			wantStatus:      http.StatusOK,
			wantContentType: "application/json",
			wantBody:        `{"status":"ok"}`,
		},
		{
			name:            "RF-03 RF-04 unknown route with a valid token returns 404 as problem+json",
			method:          http.MethodGet,
			target:          "/v1/nao-existe?token=abc",
			authorization:   bearer(t, customerClaims()),
			wantStatus:      http.StatusNotFound,
			wantContentType: "application/problem+json",
			wantBody:        `{"type":"about:blank","title":"Not Found","status":404,"instance":"/v1/nao-existe"}`,
		},
		{
			name:            "RF-03 RF-04 wrong method on a public path returns 405 without a token and keeps Allow",
			method:          http.MethodDelete,
			target:          "/v1/health",
			wantStatus:      http.StatusMethodNotAllowed,
			wantContentType: "application/problem+json",
			wantAllow:       "GET, HEAD",
			wantBody:        `{"type":"about:blank","title":"Method Not Allowed","status":405,"instance":"/v1/health"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h := httpapi.NewHandler(newServer(), testAuth(), false, slog.New(slog.DiscardHandler))

			rec := serveWith(t, h, tc.method, tc.target, tc.authorization)

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, tc.wantContentType, rec.Result().Header.Get("Content-Type"))
			assert.Equal(t, tc.wantAllow, rec.Result().Header.Get("Allow"))
			assert.JSONEq(t, tc.wantBody, rec.Body.String())
		})
	}
}

func TestGetReadyNotReady(t *testing.T) {
	t.Parallel()

	postgresDown := &port.ProbeError{Probe: "postgres", Err: errors.New("internal detail")}
	queueDown := &port.ProbeError{Probe: "queue", Err: errors.New("internal detail")}

	tests := []struct {
		name       string
		err        error
		wantProbes []any
	}{
		{name: "RF-02 one probe down", err: errors.Join(postgresDown), wantProbes: []any{"postgres"}},
		{name: "RF-02 one log line per probe down", err: errors.Join(postgresDown, queueDown), wantProbes: []any{"postgres", "queue"}},
		{name: "RF-02 single error that is not joined", err: postgresDown, wantProbes: []any{"postgres"}},
		{
			name:       "RF-02 a probe with several causes is still one line",
			err:        &port.ProbeError{Probe: "postgres", Err: errors.Join(errors.New("internal detail"))},
			wantProbes: []any{"postgres"},
		},
		{name: "RF-02 error without a probe name", err: errors.New("internal detail"), wantProbes: []any{""}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			log, logs := jsonLogger()
			h := httpapi.NewHandler(httpapi.NewServer(httpapi.ServerDeps{Readiness: fakeReadinessChecker{err: tc.err}, Log: log}), testAuth(), false, log)

			rec := serve(t, h, http.MethodGet, "/v1/ready")

			assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
			assert.Equal(t, "application/problem+json", rec.Result().Header.Get("Content-Type"))
			assert.JSONEq(t,
				`{"type":"about:blank","title":"Service Unavailable","status":503,"instance":"/v1/ready"}`,
				rec.Body.String())

			var probes []any
			for _, line := range entries(t, logs, "not_ready") {
				probes = append(probes, line["probe"])
				assert.Equal(t, "WARN", line["level"])
				assert.Equal(t, "internal detail", line["error"])
				assert.Equal(t, rec.Result().Header.Get("X-Request-Id"), line["request_id"])
			}
			assert.Equal(t, tc.wantProbes, probes)
		})
	}

	t.Run("RF-01 health does not depend on readiness", func(t *testing.T) {
		t.Parallel()

		log, _ := jsonLogger()
		h := httpapi.NewHandler(httpapi.NewServer(httpapi.ServerDeps{Readiness: fakeReadinessChecker{err: postgresDown}, Log: log}), testAuth(), false, log)

		assert.Equal(t, http.StatusOK, serve(t, h, http.MethodGet, "/v1/health").Code)
	})
}

type failingServer struct {
	httpapi.StrictServerInterface
	err error
}

func (s failingServer) GetHealth(context.Context, httpapi.GetHealthRequestObject) (httpapi.GetHealthResponseObject, error) {
	return nil, s.err
}

func TestNewHandlerUnexpectedError(t *testing.T) {
	t.Parallel()

	t.Run("RF-04 handler error returns a generic 500 and goes to the log", func(t *testing.T) {
		t.Parallel()

		log, logs := jsonLogger()
		h := httpapi.NewHandler(failingServer{err: errors.New("internal detail")}, testAuth(), false, log)

		rec := serve(t, h, http.MethodGet, "/v1/health")

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Equal(t, "application/problem+json", rec.Result().Header.Get("Content-Type"))
		assert.JSONEq(t,
			`{"type":"about:blank","title":"Internal Server Error","status":500,"instance":"/v1/health"}`,
			rec.Body.String())

		failures := entries(t, logs, "request_failed")
		require.Len(t, failures, 1)
		assert.Equal(t, "ERROR", failures[0]["level"])
		assert.Equal(t, "internal detail", failures[0]["error"])
		assert.Equal(t, "GET /v1/health", failures[0]["route"])
		assert.NotEmpty(t, failures[0]["request_id"])
		assert.Equal(t, rec.Result().Header.Get("X-Request-Id"), failures[0]["request_id"])
	})
}
