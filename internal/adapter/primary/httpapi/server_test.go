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
)

func serve(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody))

	return rec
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

			h := httpapi.NewHandler(httpapi.NewServer(), testAuth(), slog.New(slog.DiscardHandler))

			rec := serveWith(t, h, tc.method, tc.target, tc.authorization)

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, tc.wantContentType, rec.Result().Header.Get("Content-Type"))
			assert.Equal(t, tc.wantAllow, rec.Result().Header.Get("Allow"))
			assert.JSONEq(t, tc.wantBody, rec.Body.String())
		})
	}
}

type failingServer struct{ err error }

func (s failingServer) GetHealth(context.Context, httpapi.GetHealthRequestObject) (httpapi.GetHealthResponseObject, error) {
	return nil, s.err
}

func TestNewHandlerUnexpectedError(t *testing.T) {
	t.Parallel()

	t.Run("RF-04 handler error returns a generic 500 and goes to the log", func(t *testing.T) {
		t.Parallel()

		log, logs := jsonLogger()
		h := httpapi.NewHandler(failingServer{err: errors.New("internal detail")}, testAuth(), log)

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
