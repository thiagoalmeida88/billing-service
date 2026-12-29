package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/fakegateway"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// simulator liga a rota de simulação ao simulador do Mercado Pago. Fica aqui porque um adapter
// não pode conhecer o outro.
type simulator struct {
	gateway    *fakegateway.Gateway
	payments   port.PaymentRepository
	reconciler port.PaymentReconciler
}

var _ httpapi.PaymentSimulator = simulator{}

// Simulate muda a cobrança no simulador e confere o pagamento na hora.
func (s simulator) Simulate(ctx context.Context, id uuid.UUID, status payment.ChargeStatus) (port.PaymentView, error) {
	p, err := s.payments.FindByID(ctx, id)
	if err != nil {
		return port.PaymentView{}, fmt.Errorf("simulate: %w", err)
	}
	err = s.gateway.Simulate(p.ChargeID(), status)
	// Sem cobrança ainda, ou criada antes de o serviço reiniciar: não há o que simular.
	if errors.Is(err, port.ErrChargeNotFound) {
		return port.PaymentView{}, fmt.Errorf("simulate: %w", payment.ErrNotFound)
	}
	if err != nil {
		return port.PaymentView{}, fmt.Errorf("simulate: %w", err)
	}

	return s.reconciler.Reconcile(ctx, id)
}
