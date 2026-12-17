package httpserver_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/platform/httpserver"
)

// safetyLimit só evita que um defeito trave o teste; nenhum caso espera esse tempo para passar.
const safetyLimit = 10 * time.Second

func receive[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()

	select {
	case v := <-ch:
		return v
	case <-time.After(safetyLimit):
		require.FailNow(t, "timed out waiting for "+what)
		panic("unreachable")
	}
}

type runningServer struct {
	addr     string
	stop     context.CancelFunc
	stopping <-chan struct{} // fechado quando o listener já não aceita conexões
	result   <-chan error
}

func start(t *testing.T, h http.Handler, shutdownTimeout time.Duration) runningServer {
	t.Helper()

	addr := make(chan string, 1)
	stopping := make(chan struct{})
	result := make(chan error, 1)

	srv := httpserver.New("127.0.0.1:0", h)
	srv.BaseContext = func(ln net.Listener) context.Context {
		addr <- ln.Addr().String()
		return context.Background()
	}
	srv.RegisterOnShutdown(func() { close(stopping) })

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { result <- httpserver.Run(ctx, srv, shutdownTimeout) }()

	return runningServer{
		addr:     receive(t, addr, "the server to listen"),
		stop:     cancel,
		stopping: stopping,
		result:   result,
	}
}

type response struct {
	status int
	body   string
	err    error
}

func get(ctx context.Context, addr string) <-chan response {
	ch := make(chan response, 1)
	go func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr, http.NoBody)
		if err != nil {
			ch <- response{err: err}
			return
		}
		res, err := (&http.Client{Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
		if err != nil {
			ch <- response{err: err}
			return
		}
		body, err := io.ReadAll(res.Body)
		if closeErr := res.Body.Close(); err == nil {
			err = closeErr
		}
		ch <- response{status: res.StatusCode, body: string(body), err: err}
	}()

	return ch
}

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("RF-08 finishes the in-flight request and refuses new connections", func(t *testing.T) {
		t.Parallel()

		started := make(chan struct{})
		release := make(chan struct{})
		srv := start(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release
			_, _ = io.WriteString(w, "done")
		}), safetyLimit)

		inFlight := get(t.Context(), srv.addr)
		receive(t, started, "the request to reach the handler")

		srv.stop()
		receive(t, srv.stopping, "the shutdown to begin")

		var dialer net.Dialer
		conn, err := dialer.DialContext(t.Context(), "tcp", srv.addr)
		if err == nil {
			_ = conn.Close()
		}
		require.Error(t, err, "a stopping server must refuse new connections")

		select {
		case err := <-srv.result:
			require.FailNow(t, "Run returned before the in-flight request finished", "error: %v", err)
		default:
		}

		close(release)

		res := receive(t, inFlight, "the in-flight response")
		require.NoError(t, res.err)
		assert.Equal(t, http.StatusOK, res.status)
		assert.Equal(t, "done", res.body)
		assert.NoError(t, receive(t, srv.result, "Run to return"))
	})

	t.Run("RNF-06 returns an error and cuts the connection when the deadline expires", func(t *testing.T) {
		t.Parallel()

		started := make(chan struct{})
		cut := make(chan struct{})
		srv := start(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			close(started)
			<-r.Context().Done() // só termina se o servidor cortar a conexão
			close(cut)
		}), 50*time.Millisecond)

		inFlight := get(t.Context(), srv.addr)
		receive(t, started, "the request to reach the handler")

		srv.stop()

		require.ErrorIs(t, receive(t, srv.result, "Run to return"), context.DeadlineExceeded)
		receive(t, cut, "the stuck handler to be released")
		assert.Error(t, receive(t, inFlight, "the client to notice the cut").err)
	})

	t.Run("RF-08 returns without error when the context is already canceled", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		result := make(chan error, 1)
		go func() {
			result <- httpserver.Run(ctx, httpserver.New("127.0.0.1:0", http.NotFoundHandler()), safetyLimit)
		}()

		assert.NoError(t, receive(t, result, "Run to return"))
	})

	t.Run("RF-08 returns the listen error when the address is in use", func(t *testing.T) {
		t.Parallel()

		var lc net.ListenConfig
		ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		require.NoError(t, err)
		t.Cleanup(func() { _ = ln.Close() })

		srv := httpserver.New(ln.Addr().String(), http.NotFoundHandler())

		require.ErrorIs(t, httpserver.Run(t.Context(), srv, time.Second), syscall.EADDRINUSE)
	})
}

func TestNew(t *testing.T) {
	t.Parallel()

	srv := httpserver.New(":8080", http.NotFoundHandler())

	assert.Equal(t, ":8080", srv.Addr)
	assert.NotNil(t, srv.Handler)
	assert.True(t, srv.DisableGeneralOptionsHandler, "RF-03 OPTIONS * must reach the handler")
	assert.Positive(t, srv.ReadHeaderTimeout)
	assert.Positive(t, srv.ReadTimeout)
	assert.Positive(t, srv.IdleTimeout)
	assert.Positive(t, srv.WriteTimeout)
	assert.Less(t, srv.WriteTimeout, 18*time.Second, "RNF-06 a response must fit in the server share of the default shutdown deadline")
}
