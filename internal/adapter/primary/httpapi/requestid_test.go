package httpapi_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
)

func TestRequestID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		sent     string
		wantSame bool
	}{
		{name: "RF-06 echoes a valid id", sent: "abc-123", wantSame: true},
		{name: "RF-06 echoes every allowed kind of character", sent: "AZaz09._-", wantSame: true},
		{name: "RF-06 echoes an id with 128 characters", sent: strings.Repeat("a", 128), wantSame: true},
		{name: "RF-06 generates an id when there is none", sent: ""},
		{name: "RF-06 replaces an id with 129 characters", sent: strings.Repeat("a", 129)},
		{name: "RF-06 replaces an id with a line break", sent: "abc\nlevel=ERROR"},
		{name: "RF-06 replaces an id that ends with a line break", sent: "abc\n"},
		{name: "RF-06 replaces an id with a space", sent: "abc 123"},
		{name: "RF-06 replaces an id with a non-ASCII letter", sent: "ação"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
			req.Header.Set("X-Request-Id", tc.sent)

			httpapi.RequestID(http.NotFoundHandler()).ServeHTTP(rec, req)

			got := rec.Result().Header.Get("X-Request-Id")
			if tc.wantSame {
				assert.Equal(t, tc.sent, got)
				return
			}
			assert.NotEqual(t, tc.sent, got)
			id, err := uuid.Parse(got)
			require.NoError(t, err)
			assert.Equal(t, byte(7), id[6]>>4, "must be a version 7 UUID")
		})
	}
}

func TestWithRequestID(t *testing.T) {
	t.Parallel()

	// logWith registra uma linha dentro de uma requisição com o X-Request-Id dado e devolve
	// a linha decodificada.
	logWith := func(t *testing.T, sent string, use func(*slog.Logger) *slog.Logger) map[string]any {
		t.Helper()

		var buf bytes.Buffer
		log := use(slog.New(httpapi.WithRequestID(slog.NewJSONHandler(&buf, nil))))
		handler := httpapi.RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			log.InfoContext(r.Context(), "budget_approved", slog.String("budget_id", "b-1"))
		}))
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.Header.Set("X-Request-Id", sent)
		handler.ServeHTTP(httptest.NewRecorder(), req)

		var entry map[string]any
		require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))

		return entry
	}
	same := func(log *slog.Logger) *slog.Logger { return log }

	t.Run("RNF-05 adds the request ID to a log of the use cases", func(t *testing.T) {
		t.Parallel()

		entry := logWith(t, "req-42", same)

		assert.Equal(t, "req-42", entry["request_id"])
		assert.Equal(t, "b-1", entry["budget_id"])
	})

	t.Run("RNF-05 keeps the attributes and the request ID after With", func(t *testing.T) {
		t.Parallel()

		entry := logWith(t, "req-43", func(log *slog.Logger) *slog.Logger { return log.With(slog.String("operation", "approve")) })

		assert.Equal(t, "req-43", entry["request_id"])
		assert.Equal(t, "approve", entry["operation"])
	})

	t.Run("RNF-05 keeps the request ID after WithGroup", func(t *testing.T) {
		t.Parallel()

		entry := logWith(t, "req-44", func(log *slog.Logger) *slog.Logger { return log.WithGroup("budget") })

		group, ok := entry["budget"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, "req-44", group["request_id"], "inside the group, as every attribute of the record")
	})

	t.Run("RNF-05 without a request, nothing is added", func(t *testing.T) {
		t.Parallel()

		var buf bytes.Buffer
		slog.New(httpapi.WithRequestID(slog.NewJSONHandler(&buf, nil))).InfoContext(t.Context(), "seeded")

		var entry map[string]any
		require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
		assert.NotContains(t, entry, "request_id")
	})
}
