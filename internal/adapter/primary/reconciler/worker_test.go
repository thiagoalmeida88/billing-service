package reconciler_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/reconciler"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// fakeReconciler conta as conferências e roda do, se houver, em cada uma.
type fakeReconciler struct {
	runs atomic.Int32 // lido enquanto a rotina roda
	do   func(ctx context.Context, run int) (int, error)
}

func (f *fakeReconciler) ReconcileDue(ctx context.Context) (int, error) {
	run := f.runs.Add(1)
	if f.do == nil {
		return 0, nil
	}

	return f.do(ctx, int(run))
}

func (f *fakeReconciler) Reconcile(context.Context, uuid.UUID) (port.PaymentView, error) {
	return port.PaymentView{}, nil
}

const interval = 5 * time.Second

// O synctest dá um relógio falso: o tempo só anda quando todas as goroutines esperam.
func start(t *testing.T, fake *fakeReconciler) (w *reconciler.Worker, logs *bytes.Buffer, stop func()) {
	t.Helper()

	logs = &bytes.Buffer{}
	w = reconciler.New(interval, slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx, fake)
	}()
	synctest.Wait()

	return w, logs, func() {
		cancel()
		<-done
	}
}

func TestWorker(t *testing.T) {
	t.Parallel()

	t.Run("RF-04 checks at startup and at every interval", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			fake := &fakeReconciler{do: func(context.Context, int) (int, error) { return 2, nil }}
			_, logs, stop := start(t, fake)
			assert.Equal(t, 1, int(fake.runs.Load()))

			time.Sleep(2*interval + time.Second)
			stop()

			assert.Equal(t, 3, int(fake.runs.Load()))
			assert.Contains(t, logs.String(), `"msg":"reconciled","payments":2`)
		})
	})

	t.Run("RF-03 RF-04 wakes up before the interval, and many calls become one check", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			fake := &fakeReconciler{}
			w, _, stop := start(t, fake)

			for range 5 {
				w.Wake()
			}
			synctest.Wait()
			stop()
			w.Wake()

			assert.GreaterOrEqual(t, int(fake.runs.Load()), 2)
			assert.LessOrEqual(t, int(fake.runs.Load()), 3)
		})
	})

	t.Run("RF-04 survives an error and a panic", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			fake := &fakeReconciler{do: func(_ context.Context, run int) (int, error) {
				switch run {
				case 1:
					return 0, errors.New("database is down")
				case 2:
					panic("boom")
				}

				return 0, nil
			}}
			_, logs, stop := start(t, fake)

			time.Sleep(2*interval + time.Second)
			stop()

			assert.Equal(t, 3, int(fake.runs.Load()))
			assert.Contains(t, logs.String(), `"level":"ERROR","msg":"reconcile_failed","error":"database is down"`)
			assert.Contains(t, logs.String(), `"msg":"reconcile_panic","panic":"boom"`)
		})
	})

	t.Run("RF-04 stopping waits for the check in progress and is not an error", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			finished := false
			_, logs, stop := start(t, &fakeReconciler{do: func(ctx context.Context, _ int) (int, error) {
				<-ctx.Done()
				finished = true

				return 0, ctx.Err()
			}})

			stop()

			assert.True(t, finished)
			assert.Empty(t, logs.String())
		})
	})
}
