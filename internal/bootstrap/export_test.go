package bootstrap

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
)

// Os testes usam a regra do relógio com um instante fixo.
var (
	Clock     = clock
	Truncated = truncated
)

// NewApp monta a API e a rotina com um log próprio, sem subir o processo inteiro. mercadoPago
// leva as chamadas do SDK para o servidor do teste.
func NewApp(
	cfg config.Config, pool *pgxpool.Pool, log *slog.Logger, now func() time.Time, mercadoPago http.RoundTripper,
) (handler http.Handler, reconcile func(context.Context), err error) {
	a, err := newApp(appDeps{cfg: cfg, pool: pool, log: log, now: now, mercadoPago: mercadoPago})

	return a.handler, a.reconcile, err
}

// RunProcess roda o servidor e a rotina e os encerra em ordem.
func RunProcess(
	ctx context.Context, srv *http.Server, reconcile func(context.Context), closeDatabase func(time.Duration),
	timeout time.Duration, log *slog.Logger,
) error {
	return process{
		srv: srv, reconcile: reconcile, closeDatabase: closeDatabase, stopSignals: func() {}, timeout: timeout, log: log,
	}.run(ctx)
}
