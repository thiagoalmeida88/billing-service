package bootstrap_test

import (
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/bootstrap"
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

// Sem t.Parallel: o teste muda o ambiente e manda um sinal ao próprio processo.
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

			addr := freeAddr(t)
			t.Setenv("DATABASE_URL", "postgres://localhost/billing")
			t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
			t.Setenv("JWT_ISSUERS", "test-issuer")
			t.Setenv("HTTP_ADDR", addr)
			t.Setenv("LOG_LEVEL", "info")
			t.Setenv("READINESS_TIMEOUT", "500ms")
			t.Setenv("SHUTDOWN_TIMEOUT", "5s")

			result := make(chan error, 1)
			go func() { result <- bootstrap.Run(t.Context(), nil) }()

			// Aceitar conexão prova que o sinal já está sendo tratado: o registro vem antes.
			var dialer net.Dialer
			require.Eventually(t, func() bool {
				if len(result) > 0 {
					return true
				}
				conn, err := dialer.DialContext(t.Context(), "tcp", addr)
				if err != nil {
					return false
				}

				return conn.Close() == nil
			}, safetyLimit, 5*time.Millisecond)

			select {
			case err := <-result:
				require.FailNow(t, "Run returned before the signal", "error: %v", err)
			default:
			}

			require.NoError(t, syscall.Kill(os.Getpid(), sig))

			select {
			case err := <-result:
				assert.NoError(t, err)
			case <-time.After(safetyLimit):
				require.FailNow(t, "timed out waiting for Run to return")
			}
		})
	}
}
