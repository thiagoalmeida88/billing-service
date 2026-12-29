// Package fakegateway é o simulador do Mercado Pago: cobranças em memória, para desenvolver e
// testar sem conta nem rede (RF-08). Reiniciar o serviço apaga as cobranças.
package fakegateway

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// qrImage é um PNG de 1 × 1 pixel: o suficiente para a tela de quem integra mostrar algo.
const qrImage = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

// Gateway simula o Mercado Pago. Seguro para uso concorrente.
type Gateway struct {
	now        func() time.Time
	expiration time.Duration

	mu      sync.Mutex
	charges []*charge
}

type charge struct {
	id        string
	reference string
	key       string
	// emailHash compara pedidos com a mesma chave sem guardar o e-mail.
	emailHash [sha256.Size]byte
	amount    money.Cents
	status    payment.ChargeStatus
	createdAt time.Time
	expiresAt time.Time
	refundKey string
}

var _ port.PaymentGateway = (*Gateway)(nil)

// New cria o simulador. expiration é a validade de cada Pix.
func New(now func() time.Time, expiration time.Duration) *Gateway {
	return &Gateway{now: now, expiration: expiration}
}

// CreateCharge cria a cobrança. Como no Mercado Pago, repetir a chave com os mesmos dados
// devolve a mesma; com outros dados, dá conflito.
func (g *Gateway) CreateCharge(_ context.Context, in port.NewCharge) (payment.Charge, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	emailHash := sha256.Sum256([]byte(in.Email.Reveal()))
	for _, c := range g.charges {
		if c.key != in.Key {
			continue
		}
		if c.reference != in.Reference || c.amount != in.Amount || c.emailHash != emailHash {
			return payment.Charge{}, port.ErrChargeConflict
		}

		return g.view(c), nil
	}

	now := g.now()
	c := &charge{
		id: "FAKE-" + uuid.NewV7().String(), reference: in.Reference, key: in.Key, emailHash: emailHash, amount: in.Amount,
		status: payment.ChargeWaiting, createdAt: now, expiresAt: now.Add(g.expiration),
	}
	g.charges = append(g.charges, c)

	return g.view(c), nil
}

// FindCharge devolve a cobrança da referência: a paga, a aberta ou a mais nova, nessa ordem.
func (g *Gateway) FindCharge(_ context.Context, reference string, since time.Time) (payment.Charge, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	var found []payment.Charge
	for _, c := range slices.Backward(g.charges) {
		if c.reference == reference && !c.createdAt.Before(since) {
			found = append(found, g.view(c))
		}
	}
	for _, status := range []payment.ChargeStatus{payment.ChargePaid, payment.ChargeWaiting} {
		if i := slices.IndexFunc(found, func(c payment.Charge) bool { return c.Status == status }); i >= 0 {
			return found[i], nil
		}
	}
	if len(found) == 0 {
		return payment.Charge{}, port.ErrChargeNotFound
	}

	return found[0], nil
}

// GetCharge devolve o estado atual da cobrança.
func (g *Gateway) GetCharge(_ context.Context, chargeID string) (payment.Charge, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	c, err := g.find(chargeID)
	if err != nil {
		return payment.Charge{}, err
	}

	return g.view(c), nil
}

// CancelCharge cancela a cobrança aberta.
func (g *Gateway) CancelCharge(_ context.Context, chargeID, _ string) error {
	return g.move(chargeID, payment.ChargeWaiting, payment.ChargeCanceled)
}

// RefundCharge estorna a cobrança paga. Repetir a chave não estorna de novo.
func (g *Gateway) RefundCharge(_ context.Context, chargeID, key string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	c, err := g.find(chargeID)
	if err != nil {
		return err
	}
	if c.refundKey == key {
		return nil
	}
	if c.status != payment.ChargePaid {
		return port.ErrChargeConflict
	}
	c.status, c.refundKey = payment.ChargeRefunded, key

	return nil
}

// Simulate faz o papel do cliente e do banco: leva a cobrança aberta a status. A que já não
// está aberta fica como está.
func (g *Gateway) Simulate(chargeID string, status payment.ChargeStatus) error {
	err := g.move(chargeID, payment.ChargeWaiting, status)
	if errors.Is(err, port.ErrChargeConflict) {
		return nil
	}

	return err
}

func (g *Gateway) move(chargeID string, from, to payment.ChargeStatus) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	c, err := g.find(chargeID)
	if err != nil {
		return err
	}
	if g.view(c).Status != from {
		return port.ErrChargeConflict
	}
	c.status = to

	return nil
}

func (g *Gateway) find(chargeID string) (*charge, error) {
	for _, c := range g.charges {
		if c.id == chargeID {
			return c, nil
		}
	}

	return nil, port.ErrChargeNotFound
}

// view é a cobrança vista agora: a aberta que passou do vencimento aparece como vencida.
func (g *Gateway) view(c *charge) payment.Charge {
	status := c.status
	if status == payment.ChargeWaiting && !g.now().Before(c.expiresAt) {
		status = payment.ChargeExpired
	}
	var paid money.Cents
	if status == payment.ChargePaid || status == payment.ChargeRefunded {
		paid = c.amount
	}

	return payment.Charge{
		ID: c.id, Status: status, PaidCents: paid, ExpiresAt: c.expiresAt,
		QRCode: "PIX-SIMULADO-" + c.id, QRCodeBase64: qrImage, TicketURL: "https://pix-simulado.invalid/" + c.id,
	}
}
