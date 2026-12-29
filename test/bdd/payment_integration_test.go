//go:build integration

package bdd_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
	"uuid"

	"github.com/cucumber/godog"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/fakegateway"
	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const (
	pixExpiration = 30 * time.Minute
	// reconcileInterval é curto para o cenário não esperar os 5 s de produção.
	reconcileInterval = 20 * time.Millisecond
	waitLimit         = 10 * time.Second
)

// simulator liga a rota de simulação ao simulador, como o bootstrap faz.
type simulator struct {
	gateway    *fakegateway.Gateway
	payments   *postgres.PaymentStore
	reconciler port.PaymentReconciler
}

var _ httpapi.PaymentSimulator = simulator{}

func (s simulator) Simulate(ctx context.Context, id uuid.UUID, status payment.ChargeStatus) (port.PaymentView, error) {
	p, err := s.payments.FindByID(ctx, id)
	if err != nil {
		return port.PaymentView{}, err
	}
	if err := s.gateway.Simulate(p.ChargeID(), status); err != nil {
		return port.PaymentView{}, err
	}

	return s.reconciler.Reconcile(ctx, id)
}

type paymentBody struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	FailureReason string `json:"failureReason"`
	AmountCents   int64  `json:"amountCents"`
	QRCode        string `json:"qrCode"`
}

func (r reply) payment() (paymentBody, error) {
	var body paymentBody
	if r.status != http.StatusOK && r.status != http.StatusCreated {
		return body, fmt.Errorf("a resposta não é um pagamento: %d %s", r.status, r.raw)
	}
	if err := json.Unmarshal(r.raw, &body); err != nil {
		return body, fmt.Errorf("corpo inválido: %w", err)
	}

	return body, nil
}

func (s *scenario) paymentSteps(sc *godog.ScenarioContext) {
	sc.Step(`^o cliente "([^"]+)" pede a cobrança do orçamento$`, s.customerCharges)
	sc.Step(`^que o cliente "([^"]+)" pediu a cobrança do orçamento$`, s.customerCharged)
	sc.Step(`^(?:que )?o cliente (?:paga|pagou) o Pix$`, s.customerPays)
	sc.Step(`^passam (\d+) minutos$`, s.minutesPass)
	sc.Step(`^a ordem de serviço é cancelada$`, s.serviceOrderCanceled)
	sc.Step(`^o cliente "([^"]+)" aprova a revisão (\d+) da ordem de serviço$`, s.customerApprovesRevision)
	sc.Step(`^o pagamento está "([^"]+)" com o QR do Pix e o valor de (\d+) centavos$`, s.responsePaymentIs)
	sc.Step(`^o pagamento e o QR são os mesmos$`, s.paymentIsTheSame)
	sc.Step(`^o pagamento fica "([^"]+)"$`, s.paymentBecomes)
	sc.Step(`^o pagamento fica "([^"]+)" com o motivo "([^"]+)"$`, s.paymentFails)
}

func (s *scenario) customerCharges(ctx context.Context, name string) error {
	body, err := json.Marshal(map[string]string{"budgetId": s.first.ID, "payerEmail": "pagador@example.com"})
	if err != nil {
		return err
	}
	s.last, err = s.call(ctx, customerClaims(customerID(name)), http.MethodPost, "/v1/payments", string(body))

	return err
}

// customerCharged é o passo de preparação: guarda o pagamento que os passos seguintes usam.
func (s *scenario) customerCharged(ctx context.Context, name string) error {
	if err := s.customerCharges(ctx, name); err != nil {
		return err
	}
	if err := expectStatus(s.last, http.StatusCreated); err != nil {
		return err
	}
	charged, err := s.last.payment()
	s.payment = charged

	return err
}

func (s *scenario) customerPays(ctx context.Context) error {
	paid, err := s.call(ctx, attendantClaims(), http.MethodPost, "/v1/dev/payments/"+s.payment.ID+"/simulate", `{"outcome":"PAID"}`)
	if err != nil {
		return err
	}

	return expectStatus(paid, http.StatusOK)
}

func (s *scenario) minutesPass(minutes int) {
	s.ahead.Add(int64(time.Duration(minutes) * time.Minute))
}

// customerApprovesRevision cria a revisão e a aprova. Dali em diante, "o orçamento" é ela.
func (s *scenario) customerApprovesRevision(ctx context.Context, name string, revision int) error {
	created, err := s.price(ctx, revision)
	if err != nil {
		return err
	}
	if err := expectStatus(created, http.StatusCreated); err != nil {
		return err
	}
	if s.first, err = created.budget(); err != nil {
		return err
	}

	return s.customerApproved(ctx, name)
}

func (s *scenario) responsePaymentIs(status string, amount int64) error {
	got, err := s.last.payment()
	if err != nil {
		return err
	}
	s.payment = got
	if got.QRCode == "" {
		return errors.New("sem qrCode")
	}

	return errors.Join(expectEqual("status", got.Status, status), expectEqual("amountCents", got.AmountCents, amount))
}

func (s *scenario) paymentIsTheSame() error {
	got, err := s.last.payment()
	if err != nil {
		return err
	}

	return expectEqual("pagamento", got, s.payment)
}

func (s *scenario) paymentBecomes(ctx context.Context, status string) error {
	return s.waitPayment(ctx, status, "")
}

func (s *scenario) paymentFails(ctx context.Context, status, reason string) error {
	return s.waitPayment(ctx, status, reason)
}

// waitPayment consulta o pagamento até a rotina de conferência levá-lo ao estado, ou até o prazo.
func (s *scenario) waitPayment(ctx context.Context, status, reason string) error {
	ctx, cancel := context.WithTimeout(ctx, waitLimit)
	defer cancel()
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()

	var got paymentBody
	for {
		read, err := s.call(ctx, customerClaims(s.customerID), http.MethodGet, "/v1/payments/"+s.payment.ID, "")
		if err != nil {
			return fmt.Errorf("o pagamento estava %+v: %w", got, err)
		}
		if got, err = read.payment(); err != nil {
			return err
		}
		if got.Status == status {
			return expectEqual("failureReason", got.FailureReason, reason)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("o pagamento ficou em %+v, esperado %s", got, status)
		case <-ticker.C:
		}
	}
}
