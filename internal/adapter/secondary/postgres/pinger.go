// Package postgres implementa as portas de saída que dependem do PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"github.com/thiagoalmeida88/billing-service/internal/port"
)

type pingable interface {
	Ping(ctx context.Context) error
}

// Pinger confere se o banco responde.
type Pinger struct {
	pool pingable
}

var _ port.HealthProbe = (*Pinger)(nil)

// NewPinger cria a sonda do banco; em produção, pool é um *pgxpool.Pool.
func NewPinger(pool pingable) *Pinger {
	return &Pinger{pool: pool}
}

// Name devolve o nome da sonda no log.
func (p *Pinger) Name() string { return "postgres" }

// Check não tenta de novo: a probe do Kubernetes já repete sozinha.
func (p *Pinger) Check(ctx context.Context) error {
	if err := p.pool.Ping(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}

	return nil
}
