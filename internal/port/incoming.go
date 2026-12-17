// Package port define as interfaces entre o núcleo do serviço e o mundo externo: as de
// entrada, que o serviço oferece, e as de saída, de que ele precisa.
package port

import "context"

// ReadinessChecker diz se o serviço consegue atender requisições.
type ReadinessChecker interface {
	// Ready devolve nil se o serviço estiver pronto. Senão, devolve um ProbeError por
	// sonda que falhou, unidos com errors.Join.
	Ready(ctx context.Context) error
}

// ProbeError é a falha de uma sonda. O nome fica separado do erro para sair num campo
// próprio do log.
type ProbeError struct {
	Probe string
	Err   error
}

func (e *ProbeError) Error() string { return e.Probe + ": " + e.Err.Error() }

func (e *ProbeError) Unwrap() error { return e.Err }
