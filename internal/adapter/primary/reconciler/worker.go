// Package reconciler é a rotina que confere os pagamentos: roda a cada intervalo, ou quando
// alguém a acorda (RF-04).
package reconciler

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// Worker chama a conferência. Uma só goroutine deve rodar o Run.
type Worker struct {
	interval time.Duration
	log      *slog.Logger
	wake     chan struct{}
}

// New cria a rotina, que só trabalha dentro de Run.
func New(interval time.Duration, log *slog.Logger) *Worker {
	// Com um lugar, um aviso que chega durante a conferência fica guardado, e vários viram um.
	return &Worker{interval: interval, log: log, wake: make(chan struct{}, 1)}
}

// Wake adianta a próxima conferência. Nunca bloqueia, e pode ser chamado antes do Run ou
// depois do fim dele.
func (w *Worker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run confere até ctx terminar. Só volta depois que a conferência em andamento acabar.
func (w *Worker) Run(ctx context.Context, payments port.PaymentReconciler) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		w.reconcile(ctx, payments)

		select {
		case <-ctx.Done():
		case <-ticker.C:
		case <-w.wake:
		}
	}
}

// reconcile faz uma conferência. Nem um erro nem um panic encerram a rotina: sem ela, nenhum
// pagamento seria confirmado, e um panic numa goroutine derrubaria a API inteira.
func (w *Worker) reconcile(ctx context.Context, payments port.PaymentReconciler) {
	defer func() {
		if p := recover(); p != nil {
			w.log.ErrorContext(ctx, "reconcile_panic",
				slog.String("panic", fmt.Sprint(p)), slog.String("stack", string(debug.Stack())))
		}
	}()

	done, err := payments.ReconcileDue(ctx)
	if err != nil && ctx.Err() == nil {
		w.log.ErrorContext(ctx, "reconcile_failed", slog.Any("error", err))
	}
	if done > 0 {
		w.log.DebugContext(ctx, "reconciled", slog.Int("payments", done))
	}
}
