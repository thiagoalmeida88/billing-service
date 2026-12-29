package config_test

import (
	"log/slog"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
)

// Valores de mentira, montados aqui para o gosec não confundi-los com credenciais.
var (
	validSecret = strings.Repeat("s", 32)
	dbPassword  = strings.Repeat("p", 12)
	mpToken     = strings.Repeat("t", 20)
	mpWebhook   = strings.Repeat("w", 20)
	databaseURL = "postgres://billing:" + dbPassword + "@localhost:5432/billing"
)

// setEnv deixa no ambiente só as variáveis do caso, sem herdar nada da máquina.
func setEnv(t *testing.T, vars map[string]string) {
	t.Helper()

	for _, key := range []string{
		"DATABASE_URL", "JWT_SECRET", "JWT_ISSUERS", "HTTP_ADDR",
		"LOG_LEVEL", "READINESS_TIMEOUT", "SHUTDOWN_TIMEOUT", "BUDGET_VALIDITY", "DEV_ROUTES_ENABLED",
		"PAYMENT_GATEWAY", "MP_PIX_EXPIRATION", "MP_ACCESS_TOKEN", "MP_WEBHOOK_SECRET", "MP_SANDBOX_AUTO_APPROVE",
		"REFUND_MAX_ATTEMPTS",
	} {
		value, ok := vars[key]
		t.Setenv(key, value) // registra a restauração do valor original
		if !ok {
			require.NoError(t, os.Unsetenv(key))
		}
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name string
		vars map[string]string
		want config.Config
	}{
		{
			name: "RF-05 applies defaults when only required variables are set",
			vars: map[string]string{"DATABASE_URL": databaseURL, "JWT_SECRET": validSecret, "PAYMENT_GATEWAY": "fake"},
			want: config.Config{
				DatabaseURL:       databaseURL,
				JWTSecret:         validSecret,
				JWTIssuers:        []string{"techchallenge-auth-lambda", "techchallenge-app"},
				HTTPAddr:          ":8080",
				LogLevel:          slog.LevelInfo,
				ReadinessTimeout:  500 * time.Millisecond,
				ShutdownTimeout:   20 * time.Second,
				BudgetValidity:    48 * time.Hour,
				PaymentGateway:    "fake",
				PixExpiration:     30 * time.Minute,
				RefundMaxAttempts: 10,
			},
		},
		{
			name: "RF-05 reads every variable and trims the issuer list",
			vars: map[string]string{
				"DATABASE_URL":            databaseURL,
				"JWT_SECRET":              validSecret,
				"JWT_ISSUERS":             "issuer-a, issuer-b,",
				"HTTP_ADDR":               "127.0.0.1:9090",
				"LOG_LEVEL":               "debug",
				"READINESS_TIMEOUT":       "1s",
				"SHUTDOWN_TIMEOUT":        "25s",
				"BUDGET_VALIDITY":         "168h",
				"DEV_ROUTES_ENABLED":      "true",
				"PAYMENT_GATEWAY":         "mercadopago",
				"MP_PIX_EXPIRATION":       "24h",
				"MP_ACCESS_TOKEN":         mpToken,
				"MP_WEBHOOK_SECRET":       mpWebhook,
				"MP_SANDBOX_AUTO_APPROVE": "true",
				"REFUND_MAX_ATTEMPTS":     "50",
			},
			want: config.Config{
				DatabaseURL:          databaseURL,
				JWTSecret:            validSecret,
				JWTIssuers:           []string{"issuer-a", "issuer-b"},
				HTTPAddr:             "127.0.0.1:9090",
				LogLevel:             slog.LevelDebug,
				ReadinessTimeout:     time.Second,
				ShutdownTimeout:      25 * time.Second,
				BudgetValidity:       168 * time.Hour,
				DevRoutesEnabled:     true,
				PaymentGateway:       "mercadopago",
				PixExpiration:        24 * time.Hour,
				MPAccessToken:        mpToken,
				MPWebhookSecret:      mpWebhook,
				MPSandboxAutoApprove: true,
				RefundMaxAttempts:    50,
			},
		},
		{
			name: "RF-06 accepts the shortest BUDGET_VALIDITY",
			vars: map[string]string{"DATABASE_URL": databaseURL, "JWT_SECRET": validSecret, "PAYMENT_GATEWAY": "fake", "BUDGET_VALIDITY": "1m"},
			want: config.Config{
				DatabaseURL:       databaseURL,
				JWTSecret:         validSecret,
				JWTIssuers:        []string{"techchallenge-auth-lambda", "techchallenge-app"},
				HTTPAddr:          ":8080",
				LogLevel:          slog.LevelInfo,
				ReadinessTimeout:  500 * time.Millisecond,
				ShutdownTimeout:   20 * time.Second,
				BudgetValidity:    time.Minute,
				PaymentGateway:    "fake",
				PixExpiration:     30 * time.Minute,
				RefundMaxAttempts: 10,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setEnv(t, tc.vars)

			got, err := config.Load()

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestLoadInvalid(t *testing.T) {
	shortSecret := strings.Repeat("k", 31)

	tests := []struct {
		name     string
		override map[string]string
		unset    []string
		mentions []string
	}{
		{name: "RF-05 missing DATABASE_URL", unset: []string{"DATABASE_URL"}, mentions: []string{"DATABASE_URL"}},
		{name: "RF-05 empty DATABASE_URL", override: map[string]string{"DATABASE_URL": ""}, mentions: []string{"DATABASE_URL"}},
		{name: "RF-05 missing JWT_SECRET", unset: []string{"JWT_SECRET"}, mentions: []string{"JWT_SECRET"}},
		{
			name:     "RF-05 reports every missing variable at once",
			unset:    []string{"DATABASE_URL", "JWT_SECRET"},
			mentions: []string{"DATABASE_URL", "JWT_SECRET"},
		},
		{
			name:     "RF-05 reports missing and invalid variables together",
			override: map[string]string{"JWT_SECRET": shortSecret, "LOG_LEVEL": "verbose", "READINESS_TIMEOUT": "0s"},
			unset:    []string{"DATABASE_URL"},
			mentions: []string{"DATABASE_URL", "JWT_SECRET", "LOG_LEVEL", "READINESS_TIMEOUT"},
		},
		{
			name:     "RF-05 RNF-04 JWT_SECRET with 31 characters",
			override: map[string]string{"JWT_SECRET": shortSecret},
			mentions: []string{"JWT_SECRET", "32"},
		},
		{name: "RF-05 empty JWT_ISSUERS", override: map[string]string{"JWT_ISSUERS": ""}, mentions: []string{"JWT_ISSUERS"}},
		{name: "RF-05 JWT_ISSUERS with only separators", override: map[string]string{"JWT_ISSUERS": " , "}, mentions: []string{"JWT_ISSUERS"}},
		{name: "RF-05 unknown LOG_LEVEL", override: map[string]string{"LOG_LEVEL": "verbose"}, mentions: []string{"LOG_LEVEL"}},
		{name: "RF-05 LOG_LEVEL with offset", override: map[string]string{"LOG_LEVEL": "info+2"}, mentions: []string{"LOG_LEVEL"}},
		{name: "RF-05 malformed READINESS_TIMEOUT", override: map[string]string{"READINESS_TIMEOUT": "soon"}, mentions: []string{"READINESS_TIMEOUT"}},
		{name: "RF-05 zero READINESS_TIMEOUT", override: map[string]string{"READINESS_TIMEOUT": "0s"}, mentions: []string{"READINESS_TIMEOUT"}},
		{name: "RF-05 negative SHUTDOWN_TIMEOUT", override: map[string]string{"SHUTDOWN_TIMEOUT": "-1s"}, mentions: []string{"SHUTDOWN_TIMEOUT"}},
		{name: "RNF-06 SHUTDOWN_TIMEOUT above 25s", override: map[string]string{"SHUTDOWN_TIMEOUT": "26s"}, mentions: []string{"SHUTDOWN_TIMEOUT", "25s"}},
		{name: "RF-06 BUDGET_VALIDITY below 1m", override: map[string]string{"BUDGET_VALIDITY": "59s"}, mentions: []string{"BUDGET_VALIDITY", "1m0s", "168h"}},
		{name: "RF-06 BUDGET_VALIDITY above 168h", override: map[string]string{"BUDGET_VALIDITY": "169h"}, mentions: []string{"BUDGET_VALIDITY", "168h"}},
		{name: "RF-08 malformed DEV_ROUTES_ENABLED", override: map[string]string{"DEV_ROUTES_ENABLED": "yes please"}, mentions: []string{"DEV_ROUTES_ENABLED"}},
		{name: "spec 003 RF-08 missing PAYMENT_GATEWAY", unset: []string{"PAYMENT_GATEWAY"}, mentions: []string{"PAYMENT_GATEWAY"}},
		{name: "spec 003 RF-08 unknown PAYMENT_GATEWAY", override: map[string]string{"PAYMENT_GATEWAY": "paypal"}, mentions: []string{"PAYMENT_GATEWAY"}},
		{name: "spec 003 RF-01 MP_PIX_EXPIRATION below 30m", override: map[string]string{"MP_PIX_EXPIRATION": "29m"}, mentions: []string{"MP_PIX_EXPIRATION", "30m"}},
		{name: "spec 003 RF-01 MP_PIX_EXPIRATION above 24h", override: map[string]string{"MP_PIX_EXPIRATION": "25h"}, mentions: []string{"MP_PIX_EXPIRATION", "24h"}},
		{
			name:     "spec 003 RNF-03 mercadopago without its secrets",
			override: map[string]string{"PAYMENT_GATEWAY": "mercadopago", "MP_WEBHOOK_SECRET": " "},
			mentions: []string{"MP_ACCESS_TOKEN", "MP_WEBHOOK_SECRET"},
		},
		{
			name:     "spec 003 RNF-03 never shows the secrets of Mercado Pago",
			override: map[string]string{"PAYMENT_GATEWAY": "paypal", "MP_ACCESS_TOKEN": mpToken, "MP_WEBHOOK_SECRET": mpWebhook},
			mentions: []string{"PAYMENT_GATEWAY"},
		},
		{name: "spec 003 malformed MP_SANDBOX_AUTO_APPROVE", override: map[string]string{"MP_SANDBOX_AUTO_APPROVE": "sim"}, mentions: []string{"MP_SANDBOX_AUTO_APPROVE"}},
		{name: "spec 003 RF-07 REFUND_MAX_ATTEMPTS below 1", override: map[string]string{"REFUND_MAX_ATTEMPTS": "0"}, mentions: []string{"REFUND_MAX_ATTEMPTS", "50"}},
		{name: "spec 003 RF-07 REFUND_MAX_ATTEMPTS above 50", override: map[string]string{"REFUND_MAX_ATTEMPTS": "51"}, mentions: []string{"REFUND_MAX_ATTEMPTS"}},
		{name: "RF-06 malformed BUDGET_VALIDITY", override: map[string]string{"BUDGET_VALIDITY": "2 days"}, mentions: []string{"BUDGET_VALIDITY"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]string{"DATABASE_URL": databaseURL, "JWT_SECRET": validSecret, "PAYMENT_GATEWAY": "fake"}
			maps.Copy(vars, tc.override)
			for _, key := range tc.unset {
				delete(vars, key)
			}
			setEnv(t, vars)

			got, err := config.Load()

			require.Error(t, err)
			assert.Equal(t, config.Config{}, got)
			for _, want := range tc.mentions {
				assert.Equal(t, 1, strings.Count(err.Error(), want), "%s must be mentioned exactly once", want)
			}
			for _, secret := range []string{validSecret, shortSecret, databaseURL, dbPassword, mpToken, mpWebhook} {
				assert.NotContains(t, err.Error(), secret, "the error must not leak secrets")
			}
		})
	}
}

func TestLoadDatabaseURL(t *testing.T) {
	t.Run("RF-07 does not need the JWT secret", func(t *testing.T) {
		setEnv(t, map[string]string{"DATABASE_URL": databaseURL})

		url, err := config.LoadDatabaseURL()

		require.NoError(t, err)
		assert.Equal(t, databaseURL, url)
	})

	for name, vars := range map[string]map[string]string{
		"RF-05 missing DATABASE_URL": {},
		"RF-05 empty DATABASE_URL":   {"DATABASE_URL": ""},
	} {
		t.Run(name, func(t *testing.T) {
			setEnv(t, vars)

			_, err := config.LoadDatabaseURL()

			require.ErrorContains(t, err, "DATABASE_URL")
		})
	}
}

func TestLoadKeepsTheDevRoutesOffByDefault(t *testing.T) {
	setEnv(t, map[string]string{"DATABASE_URL": databaseURL, "JWT_SECRET": validSecret, "PAYMENT_GATEWAY": "fake"})

	got, err := config.Load()

	require.NoError(t, err)
	assert.False(t, got.DevRoutesEnabled, "RF-08 the dev routes are off unless someone turns them on")
}

func TestLoadSeed(t *testing.T) {
	for name, tc := range map[string]struct {
		vars map[string]string
		want config.Seed
	}{
		"RF-08 does not need the JWT secret and applies the default validity": {
			vars: map[string]string{"DATABASE_URL": databaseURL},
			want: config.Seed{DatabaseURL: databaseURL, BudgetValidity: 48 * time.Hour},
		},
		"RF-08 RF-06 reads BUDGET_VALIDITY": {
			vars: map[string]string{"DATABASE_URL": databaseURL, "BUDGET_VALIDITY": "2h"},
			want: config.Seed{DatabaseURL: databaseURL, BudgetValidity: 2 * time.Hour},
		},
	} {
		t.Run(name, func(t *testing.T) {
			setEnv(t, tc.vars)

			got, err := config.LoadSeed()

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestLoadSeedInvalid(t *testing.T) {
	for name, tc := range map[string]struct {
		vars     map[string]string
		mentions []string
	}{
		"RF-08 missing DATABASE_URL": {vars: map[string]string{}, mentions: []string{"DATABASE_URL"}},
		"RF-08 RF-06 BUDGET_VALIDITY above 168h": {
			vars:     map[string]string{"DATABASE_URL": databaseURL, "BUDGET_VALIDITY": "169h"},
			mentions: []string{"BUDGET_VALIDITY", "168h"},
		},
		"RF-08 RF-06 malformed BUDGET_VALIDITY names the variable once": {
			vars:     map[string]string{"DATABASE_URL": databaseURL, "BUDGET_VALIDITY": "2 days"},
			mentions: []string{"BUDGET_VALIDITY"},
		},
		"RF-08 reports both variables at once": {
			vars:     map[string]string{"BUDGET_VALIDITY": "59s"},
			mentions: []string{"DATABASE_URL", "BUDGET_VALIDITY"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			setEnv(t, tc.vars)

			got, err := config.LoadSeed()

			require.Error(t, err)
			assert.Equal(t, config.Seed{}, got)
			for _, want := range tc.mentions {
				assert.Equal(t, 1, strings.Count(err.Error(), want), "%s must be mentioned exactly once", want)
			}
			assert.NotContains(t, err.Error(), dbPassword, "the error must not leak secrets")
		})
	}
}
