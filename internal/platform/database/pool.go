// Package database cuida da conexão com o PostgreSQL.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// connectTimeout limita cada tentativa de conexão. O pool continua tentando em segundo
// plano depois que quem pediu desiste, e o padrão do pgx é de 2 minutos.
const connectTimeout = 5 * time.Second

// ErrInvalidURL não traz detalhes de propósito: o pgx só mascara a senha na mensagem dele
// "na medida do possível", e esse erro vai para o log de quem opera o serviço.
var ErrInvalidURL = errors.New("DATABASE_URL is invalid: check the format, the pool_* settings and the TLS files")

// NewPool cria o pool sem conectar: com o banco fora do ar, o serviço sobe mesmo assim, e a
// readiness probe avisa que ele não está pronto.
func NewPool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, ErrInvalidURL
	}
	if cfg.ConnConfig.ConnectTimeout <= 0 {
		cfg.ConnConfig.ConnectTimeout = connectTimeout
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	return pool, nil
}

// Close fecha o pool, mas espera no máximo limit e devolve false se não der tempo. O Close
// do pgx não tem prazo: ele espera as conexões em uso e até 15 s por uma que travou.
func Close(pool interface{ Close() }, limit time.Duration) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Close()
	}()

	select {
	case <-done:
		return true
	case <-time.After(limit):
		return false
	}
}
