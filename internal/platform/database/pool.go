// Package database cuida da conexão com o PostgreSQL.
package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// connectTimeout limita cada tentativa de conexão. O pool continua tentando em segundo
// plano depois que quem pediu desiste, e o padrão do pgx é de 2 minutos.
const connectTimeout = 5 * time.Second

// ErrInvalidURL não traz detalhes de propósito: o pgx só mascara a senha na mensagem dele
// "na medida do possível", e esse erro vai para o log de quem opera o serviço.
var ErrInvalidURL = errors.New("DATABASE_URL is invalid: check the format, the pool_* settings and the TLS files, " +
	"and percent-encode @ and / in the password (%40 and %2F)")

// NewPool cria o pool sem conectar: com o banco fora do ar, o serviço sobe mesmo assim, e a
// readiness probe avisa que ele não está pronto.
func NewPool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := parseURL(url)
	if err != nil {
		return nil, err
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	return pool, nil
}

// parseURL é usada pela API e pela migração, para a mesma DATABASE_URL valer nas duas.
func parseURL(url string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil || isMisread(url) {
		return nil, ErrInvalidURL
	}
	if cfg.ConnConfig.ConnectTimeout <= 0 {
		cfg.ConnConfig.ConnectTimeout = connectTimeout
	}

	return cfg, nil
}

// isMisread acusa a URL que o pgx aceita, mas lê com as partes trocadas. O erro de conexão
// mostraria um pedaço da senha como se fosse host, banco ou parâmetro, e ele vai para o log.
func isMisread(url string) bool {
	scheme, rest, found := strings.Cut(url, "://")
	if scheme != "postgres" && scheme != "postgresql" {
		// URL entre aspas ou com outro esquema: o pgx a lê como "chave=valor". Com um = antes
		// do ://, é mesmo esse formato, com :// dentro de um valor.
		return found && !strings.Contains(scheme, "=")
	}
	// Um @ ou / não codificado na senha faz sobrar um @ depois das credenciais.
	if i := strings.IndexAny(rest, "@/"); i >= 0 && rest[i] == '@' {
		rest = rest[i+1:]
	}

	return strings.Contains(rest, "@")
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
