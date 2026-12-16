package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
)

const (
	wantMissing = `Bearer realm="billing-service"`
	wantInvalid = `Bearer realm="billing-service", error="invalid_token"`
)

var (
	testKey = strings.Repeat("k", 32)
	testNow = time.Date(2026, time.December, 15, 12, 0, 0, 0, time.UTC)
)

func testAuth() httpapi.AuthConfig {
	return httpapi.AuthConfig{
		Secret:  testKey,
		Issuers: []string{"techchallenge-auth-lambda", "techchallenge-app"},
		Now:     func() time.Time { return testNow },
	}
}

// customerClaims são as claims que a Lambda da Fase 3 assina.
func customerClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"iss":  "techchallenge-auth-lambda",
		"sub":  "customer-1",
		"type": "customer",
		"jti":  "token-1",
		"iat":  testNow.Unix(),
		"exp":  testNow.Add(time.Hour).Unix(),
	}
}

// employeeClaims são as claims que a aplicação da Fase 3 assina.
func employeeClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"iss":   "techchallenge-app",
		"sub":   "user-1",
		"email": "person@example.com",
		"role":  "ATTENDANT",
		"iat":   testNow.Unix(),
		"exp":   testNow.Add(time.Hour).Unix(),
	}
}

// with devolve claims com um campo trocado; com valor nil, sem o campo.
func with(claims jwt.MapClaims, field string, value any) jwt.MapClaims {
	claims[field] = value
	if value == nil {
		delete(claims, field)
	}

	return claims
}

func sign(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()

	token, err := jwt.NewWithClaims(method, claims).SignedString(key)
	require.NoError(t, err)

	return token
}

func bearer(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()

	return "Bearer " + sign(t, jwt.SigningMethodHS256, []byte(testKey), claims)
}

func serveWith(t *testing.T, h http.Handler, method, target, authorization string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	h.ServeHTTP(rec, req)

	return rec
}

func TestAuthenticateRejects(t *testing.T) {
	t.Parallel()

	valid := bearer(t, customerClaims())
	parts := strings.Split(valid, ".")
	otherPayload := strings.Split(bearer(t, with(customerClaims(), "sub", "customer-2")), ".")[1]

	tests := []struct {
		name          string
		authorization string
		wantChallenge string
	}{
		{name: "RF-03 no header", authorization: "", wantChallenge: wantMissing},
		{name: "RF-03 another scheme", authorization: "Basic dXNlcjpwYXNz", wantChallenge: wantMissing},
		{name: "RF-03 scheme without a token", authorization: "Bearer", wantChallenge: wantMissing},
		{name: "RF-03 scheme with a blank token", authorization: "Bearer   ", wantChallenge: wantMissing},
		{name: "RF-03 token without the scheme", authorization: strings.TrimPrefix(valid, "Bearer "), wantChallenge: wantMissing},
		{name: "RF-03 not a JWT", authorization: "Bearer abc", wantChallenge: wantInvalid},
		{name: "RF-03 expired", authorization: bearer(t, with(customerClaims(), "exp", testNow.Add(-31*time.Second).Unix())), wantChallenge: wantInvalid},
		{name: "RF-03 without exp", authorization: bearer(t, with(customerClaims(), "exp", nil)), wantChallenge: wantInvalid},
		{name: "RF-03 not valid yet", authorization: bearer(t, with(customerClaims(), "nbf", testNow.Add(time.Minute).Unix())), wantChallenge: wantInvalid},
		{name: "RF-03 unknown issuer", authorization: bearer(t, with(customerClaims(), "iss", "someone-else")), wantChallenge: wantInvalid},
		{name: "RF-03 customer without sub", authorization: bearer(t, with(customerClaims(), "sub", nil)), wantChallenge: wantInvalid},
		{name: "RF-03 employee without sub", authorization: bearer(t, with(employeeClaims(), "sub", "")), wantChallenge: wantInvalid},
		{name: "RF-03 neither customer type nor role", authorization: bearer(t, with(customerClaims(), "type", nil)), wantChallenge: wantInvalid},
		{name: "RF-03 employee with an empty role", authorization: bearer(t, with(employeeClaims(), "role", "")), wantChallenge: wantInvalid},
		{name: "RF-03 without issuer", authorization: bearer(t, with(customerClaims(), "iss", nil)), wantChallenge: wantInvalid},
		{
			name:          "RF-03 signed with another key",
			authorization: "Bearer " + sign(t, jwt.SigningMethodHS256, []byte(strings.Repeat("x", 32)), customerClaims()),
			wantChallenge: wantInvalid,
		},
		{
			name:          "RF-03 HS512 with the right key",
			authorization: "Bearer " + sign(t, jwt.SigningMethodHS512, []byte(testKey), customerClaims()),
			wantChallenge: wantInvalid,
		},
		{
			name:          "RF-03 alg none",
			authorization: "Bearer " + sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, customerClaims()),
			wantChallenge: wantInvalid,
		},
		{name: "RF-03 claims changed after signing", authorization: parts[0] + "." + otherPayload + "." + parts[2], wantChallenge: wantInvalid},
		{name: "RF-03 signature removed", authorization: parts[0] + "." + parts[1] + ".", wantChallenge: wantInvalid},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			log, logs := jsonLogger()
			h := httpapi.NewHandler(httpapi.NewServer(), testAuth(), log)

			rec := serveWith(t, h, http.MethodGet, "/v1/qualquer-rota", tc.authorization)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.Equal(t, tc.wantChallenge, rec.Result().Header.Get("WWW-Authenticate"))
			assert.Equal(t, "application/problem+json", rec.Result().Header.Get("Content-Type"))
			assert.JSONEq(t,
				`{"type":"about:blank","title":"Unauthorized","status":401,"instance":"/v1/qualquer-rota"}`,
				rec.Body.String())
			assert.Len(t, entries(t, logs, "http_request"), 1, "a refused request is logged too")
		})
	}

	t.Run("RF-03 repeated Authorization header", func(t *testing.T) {
		t.Parallel()

		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/qualquer-rota", http.NoBody)
		req.Header.Add("Authorization", valid)
		req.Header.Add("Authorization", bearer(t, employeeClaims()))

		httpapi.Authenticate(testAuth())(http.NotFoundHandler()).ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Equal(t, wantMissing, rec.Result().Header.Get("WWW-Authenticate"))
	})

	t.Run("RF-03 rejects every token when no secret is configured", func(t *testing.T) {
		t.Parallel()

		auth := testAuth()
		auth.Secret = ""
		h := httpapi.Authenticate(auth)(http.NotFoundHandler())
		signedWithEmptyKey := "Bearer " + sign(t, jwt.SigningMethodHS256, []byte{}, customerClaims())

		assert.Equal(t, http.StatusUnauthorized, serveWith(t, h, http.MethodGet, "/", signedWithEmptyKey).Code)
	})

	t.Run("RF-03 rejects every token when no issuer is configured", func(t *testing.T) {
		t.Parallel()

		h := httpapi.Authenticate(httpapi.AuthConfig{Secret: testKey, Now: testAuth().Now})(http.NotFoundHandler())

		for _, claims := range []jwt.MapClaims{customerClaims(), with(customerClaims(), "iss", nil)} {
			assert.Equal(t, http.StatusUnauthorized, serveWith(t, h, http.MethodGet, "/", bearer(t, claims)).Code)
		}
	})
}

func TestAuthenticateAccepts(t *testing.T) {
	t.Parallel()

	customer := httpapi.Identity{Subject: "customer-1", Kind: httpapi.KindCustomer}
	employee := httpapi.Identity{Subject: "user-1", Kind: httpapi.KindEmployee, Role: "ATTENDANT"}

	tests := []struct {
		name          string
		authorization string
		want          httpapi.Identity
	}{
		{name: "RF-03 customer token from the Lambda", authorization: bearer(t, customerClaims()), want: customer},
		{name: "RF-03 employee token from the application", authorization: bearer(t, employeeClaims()), want: employee},
		{name: "RF-03 role in a customer token is ignored", authorization: bearer(t, with(customerClaims(), "role", "ADMIN")), want: customer},
		{name: "RF-03 scheme in lower case", authorization: strings.Replace(bearer(t, customerClaims()), "Bearer", "bearer", 1), want: customer},
		{
			name:          "RF-03 expired within the clock leeway",
			authorization: bearer(t, with(customerClaims(), "exp", testNow.Add(-29*time.Second).Unix())),
			want:          customer,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var got httpapi.Identity
			var found bool
			h := httpapi.Authenticate(testAuth())(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got, found = httpapi.IdentityFrom(r.Context())
			}))

			rec := serveWith(t, h, http.MethodGet, "/v1/budgets", tc.authorization)

			require.Equal(t, http.StatusOK, rec.Code)
			require.True(t, found)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestAuthenticatePublicPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		target     string
		wantPublic bool
	}{
		{name: "RF-03 health is public", target: "/v1/health", wantPublic: true},
		{name: "RF-03 ready is public", target: "/v1/ready", wantPublic: true},
		{name: "RF-03 query does not change the path", target: "/v1/health?verbose=1", wantPublic: true},
		{name: "RF-03 trailing slash is another path", target: "/v1/health/"},
		{name: "RF-03 subpath is another path", target: "/v1/health/details"},
		{name: "RF-03 parent path is not public", target: "/v1"},
		{name: "RF-03 upper case is another path", target: "/v1/HEALTH"},
		{name: "RF-03 double slash is another path", target: "http://example.com//v1/health"},
		{name: "RF-03 encoded slash is another path", target: "/v1%2Fhealth"},
		{name: "RF-03 dot segments do not reach a public path", target: "/v1/budgets/../health"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reached := false
			h := httpapi.Authenticate(testAuth())(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				reached = true
				_, found := httpapi.IdentityFrom(r.Context())
				assert.False(t, found, "there is no identity without a token")
			}))

			rec := serveWith(t, h, http.MethodGet, tc.target, "")

			assert.Equal(t, tc.wantPublic, reached)
			assert.Equal(t, !tc.wantPublic, rec.Code == http.StatusUnauthorized)
		})
	}
}

// Com o mux de verdade, para provar que ele e o Authenticate concordam sobre o que é público.
func TestNewHandlerAuthPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		method       string
		target       string
		withoutToken int
		withToken    int
	}{
		{name: "RF-03 CONNECT on a public path", method: http.MethodConnect, target: "/v1/health", withoutToken: http.StatusMethodNotAllowed, withToken: http.StatusMethodNotAllowed},
		{name: "RF-03 encoded letter", method: http.MethodGet, target: "/v1/%68ealth", withoutToken: http.StatusUnauthorized, withToken: http.StatusOK},
		{name: "RF-03 encoded slash", method: http.MethodGet, target: "/v1%2Fhealth", withoutToken: http.StatusUnauthorized, withToken: http.StatusNotFound},
		{name: "RF-03 double slash is redirected only with a token", method: http.MethodGet, target: "http://example.com//v1/health", withoutToken: http.StatusUnauthorized, withToken: http.StatusTemporaryRedirect},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			log, _ := jsonLogger()
			h := httpapi.NewHandler(httpapi.NewServer(), testAuth(), log)
			newRequest := func() *http.Request {
				// CONNECT com caminho não passa pelo httptest.NewRequest, que espera host:porta.
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.target, http.NoBody)
				req.Method = tc.method

				return req
			}

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, newRequest())
			assert.Equal(t, tc.withoutToken, rec.Code)

			rec = httptest.NewRecorder()
			req := newRequest()
			req.Header.Set("Authorization", bearer(t, customerClaims()))
			h.ServeHTTP(rec, req)
			assert.Equal(t, tc.withToken, rec.Code)
		})
	}
}

func TestNewHandlerAuthPrivacy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		claims jwt.MapClaims
		want   int
	}{
		{name: "RNF-04 valid employee token leaves no trace in the log", claims: employeeClaims(), want: http.StatusNotFound},
		{name: "RNF-04 refused employee token leaves no trace in the log", claims: with(employeeClaims(), "exp", testNow.Add(-time.Hour).Unix()), want: http.StatusUnauthorized},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			log, logs := jsonLogger()
			authorization := bearer(t, tc.claims)

			rec := serveWith(t, httpapi.NewHandler(httpapi.NewServer(), testAuth(), log), http.MethodGet, "/v1/nao-existe", authorization)

			require.Equal(t, tc.want, rec.Code)
			require.Len(t, entries(t, logs, "http_request"), 1)
			for _, part := range strings.Split(strings.TrimPrefix(authorization, "Bearer "), ".") {
				assert.NotContains(t, logs.String(), part)
			}
			for _, claim := range []string{"person@example.com", "user-1", "ATTENDANT", "techchallenge-app"} {
				assert.NotContains(t, logs.String(), claim)
				assert.NotContains(t, rec.Body.String(), claim)
			}
		})
	}
}
