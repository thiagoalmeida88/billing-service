package httpapi_test

import (
	"net/http"
	"net/http/httptest"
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
