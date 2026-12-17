// Teste interno porque o contrato ainda não tem rota com corpo ou parâmetro: pela API
// pública, não há como provocar o 400.
package httpapi

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		handle func(http.ResponseWriter, *http.Request, error)
	}{
		{name: "RF-04 invalid body returns 400 without the internal message", handle: strictOptions(slog.New(slog.DiscardHandler)).RequestErrorHandlerFunc},
		{name: "RF-04 invalid parameter returns 400 without the internal message", handle: routeOptions().ErrorHandlerFunc},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.NotNil(t, tc.handle, "without a handler, the generated code answers with the internal message")

			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/budgets", http.NoBody)

			tc.handle(rec, req, errors.New("json: cannot unmarshal secret-value"))

			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Equal(t, contentTypeProblem, rec.Result().Header.Get("Content-Type"))
			assert.JSONEq(t, `{
				"type": "about:blank",
				"title": "Bad Request",
				"status": 400,
				"detail": "The request body or parameters are invalid.",
				"instance": "/v1/budgets"
			}`, rec.Body.String())
		})
	}
}

func TestProblemFallback(t *testing.T) {
	t.Parallel()

	respond := func(status int, contentType, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
	}

	tests := []struct {
		name            string
		next            http.Handler
		wantStatus      int
		wantContentType string
		wantBody        string
	}{
		{
			name:            "RF-04 keeps a 404 that is already problem+json",
			next:            respond(http.StatusNotFound, contentTypeProblem, `{"detail":"budget not found"}`),
			wantStatus:      http.StatusNotFound,
			wantContentType: contentTypeProblem,
			wantBody:        `{"detail":"budget not found"}`,
		},
		{
			name:            "RF-04 replaces a plain text 404",
			next:            http.NotFoundHandler(),
			wantStatus:      http.StatusNotFound,
			wantContentType: contentTypeProblem,
			wantBody:        `{"type":"about:blank","title":"Not Found","status":404,"instance":"/v1/a%20b"}`,
		},
		{
			name:            "RF-04 does not touch other statuses",
			next:            respond(http.StatusConflict, "application/json", `{"kept":true}`),
			wantStatus:      http.StatusConflict,
			wantContentType: "application/json",
			wantBody:        `{"kept":true}`,
		},
		{
			name: "RF-04 does not touch an implicit 200",
			next: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"kept":true}`)
			}),
			wantStatus:      http.StatusOK,
			wantContentType: "application/json",
			wantBody:        `{"kept":true}`,
		},
		{
			name: "RF-04 does not append a problem to a started response",
			next: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"kept":true}`)
				w.WriteHeader(http.StatusNotFound)
			}),
			wantStatus:      http.StatusOK,
			wantContentType: "application/json",
			wantBody:        `{"kept":true}`,
		},
		{
			name: "RF-04 does not append a problem after an explicit status",
			next: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"kept":true}`)
			}),
			wantStatus:      http.StatusConflict,
			wantContentType: "application/json",
			wantBody:        `{"kept":true}`,
		},
		{
			name: "RF-04 does not append a problem after a flush",
			next: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = http.NewResponseController(w).Flush()
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"kept":true}`)
			}),
			wantStatus:      http.StatusOK,
			wantContentType: "application/json",
			wantBody:        `{"kept":true}`,
		},
		{
			name: "RF-04 writes the problem only once",
			next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.NotFound(w, r)
				http.NotFound(w, r)
			}),
			wantStatus:      http.StatusNotFound,
			wantContentType: contentTypeProblem,
			wantBody:        `{"type":"about:blank","title":"Not Found","status":404,"instance":"/v1/a%20b"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/a%20b", http.NoBody)

			ProblemFallback(tc.next).ServeHTTP(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			assert.Equal(t, tc.wantContentType, rec.Result().Header.Get("Content-Type"))
			assert.JSONEq(t, tc.wantBody, rec.Body.String())
		})
	}

	t.Run("keeps http.ResponseController working", func(t *testing.T) {
		t.Parallel()

		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)

		ProblemFallback(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			assert.NoError(t, http.NewResponseController(w).Flush())
		})).ServeHTTP(rec, req)

		require.True(t, rec.Flushed)
	})
}
