package bootstrap_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/bootstrap"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
	"github.com/thiagoalmeida88/billing-service/internal/platform/httpserver"
)

// safetyLimit só evita que um defeito trave o teste.
const safetyLimit = 10 * time.Second

func freeAddr(t *testing.T) string {
	t.Helper()

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, ln.Close())

	return ln.Addr().String()
}

const (
	testIssuer = "test-issuer"
	// A porta 1 não tem ninguém escutando: a conexão é recusada na hora.
	unreachableDatabase = "postgres://billing@127.0.0.1:1/billing?sslmode=disable"
)

func testKey() string { return strings.Repeat("s", 32) }

// startRun sobe o serviço e espera ele aceitar conexões; env troca os valores padrão do
// teste. Muda o ambiente, então quem chama não pode usar t.Parallel.
func startRun(t *testing.T, env map[string]string) (addr string, stop context.CancelFunc, result <-chan error) {
	t.Helper()

	addr = freeAddr(t)
	t.Setenv("DATABASE_URL", unreachableDatabase)
	t.Setenv("JWT_SECRET", testKey())
	t.Setenv("JWT_ISSUERS", testIssuer)
	t.Setenv("HTTP_ADDR", addr)
	t.Setenv("LOG_LEVEL", "info")
	t.Setenv("READINESS_TIMEOUT", "500ms")
	t.Setenv("SHUTDOWN_TIMEOUT", "5s")
	t.Setenv("PAYMENT_GATEWAY", "fake")
	// Sem herdar do shell: o padrão das rotas de dev é desligado (RF-08).
	t.Setenv("DEV_ROUTES_ENABLED", "")
	require.NoError(t, os.Unsetenv("DEV_ROUTES_ENABLED"))
	for name, value := range env {
		t.Setenv(name, value)
	}

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- bootstrap.Run(ctx, nil) }()

	// Aceitar conexão prova que os sinais já estão sendo tratados: o registro vem antes.
	var dialer net.Dialer
	require.Eventually(t, func() bool {
		if len(done) > 0 {
			return true
		}
		conn, err := dialer.DialContext(t.Context(), "tcp", addr)
		if err != nil {
			return false
		}

		return conn.Close() == nil
	}, safetyLimit, 5*time.Millisecond)

	select {
	case err := <-done:
		require.FailNow(t, "Run returned too early", "error: %v", err)
	default:
	}

	return addr, cancel, done
}

func requireStopped(t *testing.T, result <-chan error) {
	t.Helper()

	select {
	case err := <-result:
		require.NoError(t, err)
	case <-time.After(safetyLimit):
		require.FailNow(t, "timed out waiting for Run to return")
	}
}

func TestRun(t *testing.T) {
	for name, sig := range map[string]syscall.Signal{
		"RF-08 stops without error on SIGTERM": syscall.SIGTERM,
		"RF-08 stops without error on SIGINT":  syscall.SIGINT,
	} {
		t.Run(name, func(t *testing.T) {
			// Se o Run falhar antes de tratar o sinal, o teste acusa o erro em vez de o processo morrer.
			guard := make(chan os.Signal, 1)
			signal.Notify(guard, sig)
			t.Cleanup(func() { signal.Stop(guard) })

			_, _, result := startRun(t, nil)

			require.NoError(t, syscall.Kill(os.Getpid(), sig))

			requireStopped(t, result)
		})
	}
}

func getStatus(t *testing.T, addr, path string) int {
	t.Helper()

	client := &http.Client{Timeout: safetyLimit, Transport: &http.Transport{DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, http.NoBody)
	require.NoError(t, err)
	res, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, res.Body.Close())

	return res.StatusCode
}

func TestRunWithoutDatabase(t *testing.T) {
	// Aceita a conexão e nunca responde, como um banco travado.
	var lc net.ListenConfig
	silent, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = silent.Close() })

	for name, databaseURL := range map[string]string{
		"RF-01 RF-02 database refuses connections": unreachableDatabase,
		"RF-01 RF-02 database never answers":       "postgres://billing@" + silent.Addr().String() + "/billing?sslmode=disable",
	} {
		t.Run(name, func(t *testing.T) {
			addr, stop, result := startRun(t, map[string]string{"DATABASE_URL": databaseURL})

			assert.Equal(t, http.StatusOK, getStatus(t, addr, "/v1/health"))

			start := time.Now()
			assert.Equal(t, http.StatusServiceUnavailable, getStatus(t, addr, "/v1/ready"))
			assert.Less(t, time.Since(start), 3*time.Second, "READINESS_TIMEOUT is 500ms")

			stop()
			requireStopped(t, result)
		})
	}
}

func TestRunClosesDatabase(t *testing.T) {
	t.Run("RF-08 says goodbye to the database", func(t *testing.T) {
		db := newFakePostgres(t, 1)
		addr, stop, result := startRun(t, map[string]string{"DATABASE_URL": db.url(), "READINESS_TIMEOUT": "5s"})
		require.Equal(t, http.StatusOK, getStatus(t, addr, "/v1/ready"))

		stop()
		requireStopped(t, result)

		select {
		case <-db.terminated:
		case <-time.After(safetyLimit):
			require.FailNow(t, "the connection was left open")
		}
	})

	t.Run("RNF-06 a frozen connection does not hold the shutdown", func(t *testing.T) {
		db := newFakePostgres(t, 1)
		addr, stop, result := startRun(t, map[string]string{"DATABASE_URL": db.url(), "SHUTDOWN_TIMEOUT": "1s"})
		require.Equal(t, http.StatusOK, getStatus(t, addr, "/v1/ready"))
		require.Equal(t, http.StatusServiceUnavailable, getStatus(t, addr, "/v1/ready"), "the database is frozen")

		start := time.Now()
		stop()
		requireStopped(t, result)

		// Sem prazo, o pgx levaria 15 s limpando a conexão que travou.
		assert.Less(t, time.Since(start), 5*time.Second)
	})
}

func TestRunUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"RF-07 migrate without a direction":       {"migrate"},
		"RF-07 migrate with another direction":    {"migrate", "xyz"},
		"RF-07 migrate with too many arguments":   {"migrate", "up", "2"},
		"RF-07 serve with an unexpected argument": {"serve", "now"},
		"RF-07 two words in one argument":         {"migrate up"},
		"RF-07 empty argument":                    {""},
		"RF-07 unknown command":                   {"server"},
		"RF-08 seed with an unexpected argument":  {"seed", "extra"},
		"RF-08 seed in uppercase":                 {"SEED"},
	} {
		t.Run(name, func(t *testing.T) {
			err := bootstrap.Run(t.Context(), args)

			require.ErrorIs(t, err, bootstrap.ErrUsage)
			assert.ErrorContains(t, err, "migrate up")
			assert.ErrorContains(t, err, "seed", "RF-08 the usage lists the seed")
		})
	}
}

// O seed é aceito como comando: os erros são os da configuração e do banco, nunca o de uso.
func TestRunSeedErrors(t *testing.T) {
	t.Setenv("JWT_SECRET", "")

	for name, tc := range map[string]struct {
		databaseURL, validity, mentions string
	}{
		"RF-08 seed names the missing variable":      {databaseURL: "", mentions: "DATABASE_URL"},
		"RF-08 seed checks the validity limits":      {databaseURL: unreachableDatabase, validity: "169h", mentions: "BUDGET_VALIDITY"},
		"RF-08 seed fails when the database is down": {databaseURL: unreachableDatabase, mentions: "seed seed-os-pending revision 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", tc.databaseURL)
			t.Setenv("BUDGET_VALIDITY", tc.validity)
			if tc.validity == "" {
				require.NoError(t, os.Unsetenv("BUDGET_VALIDITY"))
			}

			err := bootstrap.Run(t.Context(), []string{"seed"})

			require.Error(t, err)
			assert.NotErrorIs(t, err, bootstrap.ErrUsage)
			assert.ErrorContains(t, err, tc.mentions)
		})
	}
}

func TestRunMigrateErrors(t *testing.T) {
	t.Setenv("JWT_SECRET", "")

	t.Run("RF-07 names the missing variable", func(t *testing.T) {
		t.Setenv("DATABASE_URL", "")

		require.ErrorContains(t, bootstrap.Run(t.Context(), []string{"migrate", "up"}), "DATABASE_URL")
	})

	t.Run("RF-07 fails when the database is down", func(t *testing.T) {
		t.Setenv("DATABASE_URL", unreachableDatabase)

		require.ErrorContains(t, bootstrap.Run(t.Context(), []string{"migrate", "down"}), "connect to the database")
	})
}

func TestRunInvalidDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://billing:hunter2@127.0.0.1:port/billing")
	t.Setenv("JWT_SECRET", testKey())
	t.Setenv("PAYMENT_GATEWAY", "fake")

	for name, args := range map[string][]string{
		"RF-05 without arguments": nil,
		"RF-05 serve":             {"serve"},
		"RF-05 migrate":           {"migrate", "up"},
		"RF-08 seed":              {"seed"},
	} {
		t.Run(name, func(t *testing.T) {
			err := bootstrap.Run(t.Context(), args)

			require.ErrorIs(t, err, database.ErrInvalidURL)
			assert.ErrorContains(t, err, "DATABASE_URL", "the message names the variable")
			assert.NotContains(t, err.Error(), "hunter2", "RNF-04")
		})
	}
}

// Prova que o segredo e os emissores da configuração chegam ao Authenticate.
func TestRunAuthentication(t *testing.T) {
	sign := func(t *testing.T, key, issuer string) string {
		t.Helper()

		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"iss": issuer, "sub": "customer-1", "type": "customer", "exp": time.Now().Add(time.Hour).Unix(),
		}).SignedString([]byte(key))
		require.NoError(t, err)

		return token
	}

	addr, stop, result := startRun(t, nil)
	// Sem keep-alive: o cliente padrão pode deixar no pool uma conexão aberta e nunca usada,
	// e o Shutdown do net/http espera cerca de 5 s por ela.
	client := &http.Client{Timeout: safetyLimit, Transport: &http.Transport{DisableKeepAlives: true}}
	unknownRoute := &url.URL{Scheme: "http", Host: addr, Path: "/v1/nao-existe"}

	tests := []struct {
		name   string
		method string
		url    *url.URL
		token  string
		want   int
	}{
		{name: "RF-03 without a token", method: http.MethodGet, url: unknownRoute, want: http.StatusUnauthorized},
		{name: "RF-03 configured secret and issuer", method: http.MethodGet, url: unknownRoute, token: sign(t, testKey(), testIssuer), want: http.StatusNotFound},
		{name: "RF-03 another secret", method: http.MethodGet, url: unknownRoute, token: sign(t, strings.Repeat("x", 32), testIssuer), want: http.StatusUnauthorized},
		{name: "RF-03 issuer outside the configuration", method: http.MethodGet, url: unknownRoute, token: sign(t, testKey(), "techchallenge-app"), want: http.StatusUnauthorized},
		{name: "RF-03 OPTIONS * without a token", method: http.MethodOptions, url: &url.URL{Scheme: "http", Host: addr, Opaque: "*"}, want: http.StatusUnauthorized},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := (&http.Request{Method: tc.method, URL: tc.url, Header: http.Header{}}).WithContext(t.Context())
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}

			res, err := client.Do(req)
			require.NoError(t, err)
			require.NoError(t, res.Body.Close())

			assert.Equal(t, tc.want, res.StatusCode)
		})
	}

	stop()
	requireStopped(t, result)
}

func TestClock(t *testing.T) {
	t.Parallel()

	brasilia := time.FixedZone("BRT", -3*3600)
	fixed := time.Date(2026, 12, 19, 10, 30, 0, 123456789, brasilia)

	got := bootstrap.Truncated(func() time.Time { return fixed })()

	assert.Equal(t, time.Date(2026, 12, 19, 13, 30, 0, 123456000, time.UTC), got,
		"RF-04 RF-06 UTC, cut to the microseconds that timestamptz keeps")
	assert.Equal(t, time.UTC, bootstrap.Clock().Location(), "the real clock uses the same rule")
}

// captureStdout troca o os.Stdout, onde o Run escreve o log, por um pipe até o fim do teste.
// Quem chama não pode usar t.Parallel.
func captureStdout(t *testing.T) func() string {
	t.Helper()

	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stdout
	os.Stdout = writer

	var out strings.Builder
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(&out, reader)
	}()

	restored := false
	restore := func() string {
		if !restored {
			restored = true
			os.Stdout = original
			assert.NoError(t, writer.Close())
			<-copied
			assert.NoError(t, reader.Close())
		}

		return out.String()
	}
	t.Cleanup(func() { restore() })

	return restore
}

func TestRunWarnsWhenTheDevRoutesAreOn(t *testing.T) {
	for name, tc := range map[string]struct {
		value    string
		wantWarn bool
	}{
		"RF-08 warns at startup when the dev routes are on": {value: "true", wantWarn: true},
		"RF-08 stays quiet with the default configuration":  {value: "", wantWarn: false},
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureStdout(t)
			env := map[string]string{}
			if tc.value != "" {
				env["DEV_ROUTES_ENABLED"] = tc.value
			}

			_, stop, result := startRun(t, env)
			stop()
			requireStopped(t, result)

			out := logs()
			assert.Contains(t, out, `"msg":"starting"`)
			assert.Contains(t, out, `"level":"WARN","msg":"payment_gateway_fake"`, "spec 003 RF-08")
			if tc.wantWarn {
				assert.Contains(t, out, `"level":"WARN","msg":"dev_routes_enabled"`)
			} else {
				assert.NotContains(t, out, "dev_routes_enabled")
			}
		})
	}
}

func TestRunProcess(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		timeout time.Duration
		// frozen é uma conferência que não respeita o cancelamento.
		frozen bool
		// busy ocupa a porta: o servidor falha sem nenhum sinal.
		busy bool
	}{
		"spec 003 RF-04 the database closes only after the check in progress": {timeout: safetyLimit},
		"spec 003 RF-04 a frozen check does not hold the shutdown":            {timeout: 200 * time.Millisecond, frozen: true},
		"spec 003 RF-04 a server that fails also stops the check":             {timeout: safetyLimit, busy: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			addr := "127.0.0.1:0"
			if tc.busy {
				var lc net.ListenConfig
				ln, err := lc.Listen(t.Context(), "tcp", addr)
				require.NoError(t, err)
				t.Cleanup(func() { _ = ln.Close() })
				addr = ln.Addr().String()
			}
			ctx, stop := context.WithCancel(t.Context())
			t.Cleanup(stop)
			release := make(chan struct{})
			t.Cleanup(func() { close(release) })
			var checking atomic.Bool
			checking.Store(true)
			reconcile := func(ctx context.Context) {
				if !tc.busy {
					stop()
				}
				<-ctx.Done()
				if tc.frozen {
					<-release
				}
				// Dá ao encerramento a chance de passar na frente, se ele não esperar.
				runtime.Gosched()
				checking.Store(false)
			}
			closed, stillChecking := false, false
			logs := &bytes.Buffer{}

			err := bootstrap.RunProcess(ctx, httpserver.New(addr, http.NotFoundHandler()), reconcile,
				func(time.Duration) { closed, stillChecking = true, checking.Load() },
				tc.timeout, slog.New(slog.NewJSONHandler(logs, nil)))

			assert.Equal(t, tc.busy, err != nil)
			assert.True(t, closed)
			assert.Equal(t, tc.frozen, stillChecking)
			assert.Equal(t, tc.frozen, strings.Contains(logs.String(), "reconciler_stop_timeout"))
		})
	}
}
