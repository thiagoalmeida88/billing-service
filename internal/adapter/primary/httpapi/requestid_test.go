package httpapi_test

import (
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
