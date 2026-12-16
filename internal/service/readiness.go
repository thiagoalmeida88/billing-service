// Package service implementa os casos de uso do Billing.
package service

import (
	"context"
	"errors"
	"time"

	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// Readiness considera o serviço pronto quando todas as dependências respondem.
type Readiness struct {
	timeout time.Duration
	probes  []port.HealthProbe
}

var _ port.ReadinessChecker = (*Readiness)(nil)

// NewReadiness cria o caso de uso. O timeout vale para cada sonda.
func NewReadiness(timeout time.Duration, probes ...port.HealthProbe) *Readiness {
	return &Readiness{timeout: timeout, probes: probes}
}

// Ready roda todas as sondas, mesmo que uma falhe, para o log mostrar tudo o que está fora.
func (r *Readiness) Ready(ctx context.Context) error {
	var errs []error
	for _, probe := range r.probes {
		if err := r.check(ctx, probe); err != nil {
			errs = append(errs, &port.ProbeError{Probe: probe.Name(), Err: err})
		}
	}

	return errors.Join(errs...)
}

func (r *Readiness) check(ctx context.Context, probe port.HealthProbe) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	return probe.Check(ctx)
}
