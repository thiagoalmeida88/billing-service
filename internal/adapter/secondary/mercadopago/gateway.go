// Package mercadopago cobra por Pix na API de Orders do Mercado Pago, pelo SDK oficial.
package mercadopago

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/mercadopago/sdk-go/pkg/config"
	"github.com/mercadopago/sdk-go/pkg/mperror"
	"github.com/mercadopago/sdk-go/pkg/order"
	"github.com/mercadopago/sdk-go/pkg/requestoptions"
	"github.com/sony/gobreaker/v2"

	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const (
	// callTimeout é o prazo de cada chamada.
	callTimeout = 5 * time.Second
	// O circuito abre depois de tantas falhas seguidas e fica aberto por esse tempo (RNF-05).
	breakerFailures = 5
	breakerOpenFor  = 30 * time.Second
	// maxSearchPeriod é o maior período que a busca de orders aceita.
	maxSearchPeriod = 30 * 24 * time.Hour
	// searchLeeway cobre uma order criada com o relógio do Mercado Pago adiantado.
	searchLeeway = 5 * time.Minute
	// approveName faz o sandbox aprovar o Pix sozinho.
	approveName = "APRO"
)

// Options configura o Gateway.
type Options struct {
	AccessToken string // segredo: nunca vai para log nem erro
	Expiration  time.Duration
	// AutoApprove pede ao sandbox que aprove o Pix sozinho. Nunca em produção.
	AutoApprove bool
	Now         func() time.Time
	Log         *slog.Logger
	// Transport troca o transporte HTTP nos testes. Nil usa o padrão.
	Transport http.RoundTripper
}

// Gateway implementa port.PaymentGateway.
type Gateway struct {
	orders      order.Client
	breaker     *gobreaker.CircuitBreaker[any]
	expiration  time.Duration
	autoApprove bool
	now         func() time.Time
	log         *slog.Logger
}

var _ port.PaymentGateway = (*Gateway)(nil)

// New cria o Gateway.
func New(o Options) (*Gateway, error) {
	// O transporte padrão do SDK repete sozinho por até 46 s. Aqui, quem repete é o cliente ou
	// a rotina de conferência, com a mesma chave de idempotência.
	client := &http.Client{Timeout: callTimeout, Transport: o.Transport}
	cfg, err := config.New(o.AccessToken, config.WithHTTPClient(client))
	if err != nil {
		return nil, fmt.Errorf("mercado pago: %w", err)
	}

	return &Gateway{
		orders:      order.NewClient(cfg),
		breaker:     newBreaker(o.Log),
		expiration:  o.Expiration,
		autoApprove: o.AutoApprove,
		now:         o.Now,
		log:         o.Log,
	}, nil
}

func newBreaker(log *slog.Logger) *gobreaker.CircuitBreaker[any] {
	return gobreaker.NewCircuitBreaker[any](gobreaker.Settings{
		Name:        "mercadopago",
		Timeout:     breakerOpenFor,
		ReadyToTrip: func(c gobreaker.Counts) bool { return c.ConsecutiveFailures >= breakerFailures },
		// Uma recusa ou um conflito mostra que o Mercado Pago está de pé.
		IsSuccessful: func(err error) bool { return !errors.Is(err, port.ErrGatewayUnavailable) },
		// Quem cancelou foi o Billing.
		IsExcluded: func(err error) bool { return errors.Is(err, context.Canceled) },
		OnStateChange: func(_ string, _, to gobreaker.State) {
			log.Warn("payment_gateway_circuit", slog.String("state", to.String()))
		},
	})
}

// CreateCharge cria a order com um Pix.
func (g *Gateway) CreateCharge(ctx context.Context, in port.NewCharge) (payment.Charge, error) {
	amount := formatAmount(in.Amount)
	request := order.Request{
		Type:              "online",
		ProcessingMode:    "automatic",
		ExternalReference: in.Reference,
		TotalAmount:       amount,
		Payer:             &order.PayerRequest{Email: in.Email.Reveal()},
		Transactions: &order.TransactionRequest{Payments: []order.PaymentRequest{{
			Amount:         amount,
			ExpirationTime: fmt.Sprintf("PT%dM", int(g.expiration.Minutes())),
			PaymentMethod:  &order.PaymentMethodRequest{ID: "pix", Type: "bank_transfer"},
		}}},
	}
	if g.autoApprove {
		request.Payer.FirstName = approveName
	}

	o, err := call(ctx, g, "create", func() (*order.Response, error) {
		return g.orders.Create(requestoptions.WithIdempotencyKey(ctx, in.Key), request)
	})
	// Um 404 na criação não fala de cobrança nenhuma.
	if errors.Is(err, port.ErrChargeNotFound) {
		return payment.Charge{}, unavailable("create", "status 404")
	}
	if err != nil {
		return payment.Charge{}, err
	}

	return g.charge("create", o)
}

// FindCharge busca a order pela referência. Entre várias, prefere a paga, depois a aberta e
// depois a mais nova.
func (g *Gateway) FindCharge(ctx context.Context, reference string, since time.Time) (payment.Charge, error) {
	now := g.now()
	if oldest := now.Add(-maxSearchPeriod + searchLeeway); since.Before(oldest) {
		since = oldest
	}
	found, err := call(ctx, g, "find", func() (*order.SearchResponse, error) {
		return g.orders.Search(ctx, order.SearchRequest{Filters: map[string]string{
			"external_reference": reference,
			"begin_date":         since.UTC().Format(time.RFC3339),
			"end_date":           now.Add(searchLeeway).UTC().Format(time.RFC3339),
		}})
	})
	// Só a lista vazia diz que a cobrança não existe: um 404 aqui fala da rota.
	if errors.Is(err, port.ErrChargeNotFound) {
		return payment.Charge{}, unavailable("find", "status 404")
	}
	if err != nil {
		return payment.Charge{}, err
	}

	matches := slices.DeleteFunc(found.Data, func(o order.Response) bool {
		return o.ID == "" || o.ExternalReference != reference
	})
	if len(matches) == 0 {
		return payment.Charge{}, port.ErrChargeNotFound
	}
	best := slices.MinFunc(matches, func(a, b order.Response) int {
		if byStatus := searchRank(&a) - searchRank(&b); byStatus != 0 {
			return byStatus
		}

		return createdAt(&b).Compare(createdAt(&a))
	})

	// A documentação não garante que a busca traga o QR: a consulta traz.
	c, err := g.GetCharge(ctx, best.ID)
	// A busca acabou de achá-la: um 404 aqui não diz que ela não existe.
	if errors.Is(err, port.ErrChargeNotFound) {
		return payment.Charge{}, unavailable("find", "order found but not readable")
	}

	return c, err
}

func searchRank(o *order.Response) int {
	switch chargeStatus(o) {
	case payment.ChargePaid:
		return 0
	case payment.ChargeWaiting:
		return 1
	default:
		return 2
	}
}

// GetCharge consulta a order.
func (g *Gateway) GetCharge(ctx context.Context, chargeID string) (payment.Charge, error) {
	o, err := call(ctx, g, "get", func() (*order.Response, error) { return g.orders.Get(ctx, chargeID) })
	if err != nil {
		return payment.Charge{}, err
	}

	return g.charge("get", o)
}

// CancelCharge cancela a order ainda não paga.
func (g *Gateway) CancelCharge(ctx context.Context, chargeID, key string) error {
	_, err := call(ctx, g, "cancel", func() (*order.Response, error) {
		return g.orders.Cancel(requestoptions.WithIdempotencyKey(ctx, key), chargeID)
	})

	return err
}

// RefundCharge estorna a order inteira: sem corpo, o estorno é total.
func (g *Gateway) RefundCharge(ctx context.Context, chargeID, key string) error {
	_, err := call(ctx, g, "refund", func() (*order.Response, error) {
		return g.orders.Refund(requestoptions.WithIdempotencyKey(ctx, key), chargeID, nil)
	})

	return err
}

// call faz a chamada pelo circuit breaker e traduz o erro.
func call[T any](ctx context.Context, g *Gateway, operation string, do func() (*T, error)) (*T, error) {
	result, err := g.breaker.Execute(func() (any, error) {
		response, err := do()
		if err != nil {
			// Cancelado durante a leitura da resposta, o SDK devolve só o texto do erro.
			if errors.Is(ctx.Err(), context.Canceled) {
				err = ctx.Err()
			}

			return nil, translate(operation, err)
		}
		if response == nil {
			return nil, unavailable(operation, "empty response")
		}

		return response, nil
	})
	if errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests) {
		return nil, unavailable(operation, "circuit open")
	}
	if err != nil {
		return nil, err
	}

	return result.(*T), nil
}

// translate converte o erro do SDK num erro da porta. A mensagem só leva a operação e o status:
// a do SDK é o corpo da resposta, que pode repetir o e-mail do pagador (RNF-02).
func translate(operation string, err error) error {
	var response *mperror.ResponseError
	if !errors.As(err, &response) {
		switch {
		case errors.Is(err, context.Canceled):
			return fmt.Errorf("%w: %s: %w", port.ErrGatewayUnavailable, operation, context.Canceled)
		case errors.Is(err, context.DeadlineExceeded):
			return unavailable(operation, "timeout")
		default:
			return unavailable(operation, "no valid response")
		}
	}

	status := fmt.Sprintf("status %d", response.StatusCode)
	switch response.StatusCode {
	case http.StatusBadRequest, http.StatusPaymentRequired, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %s: %s", port.ErrChargeRejected, operation, status)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", port.ErrChargeNotFound, operation)
	case http.StatusConflict, http.StatusLocked:
		return fmt.Errorf("%w: %s: %s", port.ErrChargeConflict, operation, status)
	default:
		return unavailable(operation, status)
	}
}

func unavailable(operation, reason string) error {
	return fmt.Errorf("%w: %s: %s", port.ErrGatewayUnavailable, operation, reason)
}

// charge traduz a order no retrato da cobrança.
func (g *Gateway) charge(operation string, o *order.Response) (payment.Charge, error) {
	if o.ID == "" {
		return payment.Charge{}, unavailable(operation, "order without ID")
	}

	pix, status := firstPayment(o), chargeStatus(o)
	if status == payment.ChargeUnknown {
		g.log.Warn("mercadopago_unknown_status", slog.String("charge_id", o.ID),
			slog.String("order_status", o.Status), slog.String("order_status_detail", o.StatusDetail))
	}
	c := payment.Charge{
		ID:           o.ID,
		Status:       status,
		ExpiresAt:    g.expiresAt(o),
		QRCode:       pix.PaymentMethod.QrCode,
		QRCodeBase64: pix.PaymentMethod.QrCodeBase64,
		TicketURL:    pix.PaymentMethod.TicketURL,
	}
	if status == payment.ChargePaid {
		paid := pix.PaidAmount
		if paid == "" {
			paid = o.TotalPaidAmount
		}
		var err error
		if c.PaidCents, err = parseAmount(paid); err != nil {
			// Zero diz ao domínio que o valor é desconhecido: ele não aprova e consulta de novo.
			g.log.Warn("mercadopago_unreadable_amount", slog.String("charge_id", o.ID))
		}
	}

	return c, nil
}

// expiresAt lê o vencimento do Pix. Sem ele, vale a criação mais a validade pedida: o domínio
// não aceita cobrança sem vencimento.
func (g *Gateway) expiresAt(o *order.Response) time.Time {
	if at, err := time.Parse(time.RFC3339, firstPayment(o).DateOfExpiration); err == nil {
		return at.UTC()
	}
	created := createdAt(o)
	if created.IsZero() {
		created = g.now()
	}

	return created.Add(g.expiration)
}

func createdAt(o *order.Response) time.Time {
	at, err := time.Parse(time.RFC3339, o.CreatedDate)
	if err != nil {
		return time.Time{}
	}

	return at.UTC()
}
