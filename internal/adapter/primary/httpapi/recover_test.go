package httpapi_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
)

type panickingServer struct{ httpapi.StrictServerInterface }

func (panickingServer) GetHealth(context.Context, httpapi.GetHealthRequestObject) (httpapi.GetHealthResponseObject, error) {
	panic("internal detail")
}

func TestRecover(t *testing.T) {
	t.Parallel()

	t.Run("RF-04 panic returns a generic 500 and goes to the log with the request id", func(t *testing.T) {
		t.Parallel()

		log, logs := jsonLogger()
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/health", http.NoBody)
		req.Header.Set("X-Request-Id", "abc-123")

		httpapi.NewHandler(panickingServer{}, testAuth(), false, log).ServeHTTP(rec, req)

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Equal(t, "application/problem+json", rec.Result().Header.Get("Content-Type"))
		assert.JSONEq(t,
			`{"type":"about:blank","title":"Internal Server Error","status":500,"instance":"/v1/health"}`,
			rec.Body.String())

		panics := entries(t, logs, "panic_recovered")
		require.Len(t, panics, 1)
		assert.Equal(t, "ERROR", panics[0]["level"])
		assert.Equal(t, "abc-123", panics[0]["request_id"])
		assert.Equal(t, "internal detail", panics[0]["panic"])
		assert.Contains(t, panics[0]["stack"], "panickingServer", "the stack must point to the cause")

		requests := entries(t, logs, "http_request")
		require.Len(t, requests, 1)
		assert.EqualValues(t, http.StatusInternalServerError, requests[0]["status"])
		assert.Equal(t, "GET /v1/health", requests[0]["route"])
	})

	// Servidor de verdade, porque o corte da conexão é trabalho do net/http.
	t.Run("RF-04 panic after the response started cuts the connection", func(t *testing.T) {
		t.Parallel()

		log, logs := jsonLogger()
		partial := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"partial":`)
			_ = http.NewResponseController(w).Flush()
			panic("too late")
		})
		srv := httptest.NewServer(httpapi.AccessLog(log)(httpapi.Recover(log)(partial)))

		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
		require.NoError(t, err)
		res, err := srv.Client().Do(req)
		require.NoError(t, err)
		body, err := io.ReadAll(res.Body)
		require.Error(t, err, "the client must notice that the response is incomplete")
		require.NoError(t, res.Body.Close())
		assert.JSONEq(t, `{"partial":null}`, string(body)+"null}", "nothing may be appended to the body")

		srv.Close() // espera o handler terminar antes de ler o log
		require.Len(t, entries(t, logs, "panic_recovered"), 1)
		requests := entries(t, logs, "http_request")
		require.Len(t, requests, 1)
		assert.EqualValues(t, http.StatusOK, requests[0]["status"], "the log must show the status that was sent")
		assert.Equal(t, "INFO", requests[0]["level"])
	})

	t.Run("RF-04 http.ErrAbortHandler is not treated as a failure", func(t *testing.T) {
		t.Parallel()

		log, logs := jsonLogger()
		h := httpapi.AccessLog(log)(httpapi.Recover(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		})))

		assert.PanicsWithValue(t, http.ErrAbortHandler, func() { serve(t, h, http.MethodGet, "/") })

		assert.Empty(t, entries(t, logs, "panic_recovered"))
		requests := entries(t, logs, "http_request")
		require.Len(t, requests, 1)
		assert.EqualValues(t, 0, requests[0]["status"], "no status was sent")
	})
}
