// Package payment é o pagamento de um orçamento: a cobrança, a confirmação, o desfazimento e
// o estorno.
package payment

import (
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

const (
	// checkInterval é o intervalo entre as conferências de uma cobrança aberta e o primeiro
	// intervalo do estorno.
	checkInterval = time.Minute
	// maxInterval é o teto do intervalo, que cresce no estorno e nos casos sem desfecho.
	maxInterval = time.Hour
	// lateMoneyWindow é por quanto tempo um pagamento que falhou, mas cuja cobrança ainda não
	// aparece encerrada, continua em conferência: dinheiro que entrar nele volta (RN-05).
	lateMoneyWindow = 24 * time.Hour
	// grace é a folga antes de desistir: do vencimento até o Billing cancelar a cobrança, e do
	// pedido de desfazer até concluir que a cobrança não chegou a ser criada.
	grace = 5 * time.Minute
)

// zeroNow protege a convenção de que um instante zerado significa "não ocorreu".
func zeroNow() error { return invalid("now", "must not be empty") }

// NewParams são os dados para criar o pagamento de um orçamento.
type NewParams struct {
	ID             uuid.UUID
	BudgetID       uuid.UUID
	ServiceOrderID string
	CustomerID     string
	Amount         money.Cents
	Now            time.Time
}

// RehydrateParams são os dados de um pagamento gravado.
type RehydrateParams struct {
	ID              uuid.UUID
	BudgetID        uuid.UUID
	ServiceOrderID  string
	CustomerID      string
	Amount          money.Cents
	Status          Status
	FailureReason   FailureReason
	ChargeID        string
	ChargeAttempt   int
	QRCode          string
	QRCodeBase64    string
	TicketURL       string
	ExpiresAt       time.Time
	RefundAttempts  int
	NextCheckAt     time.Time
	UndoRequestedAt time.Time
	CreatedAt       time.Time
	ApprovedAt      time.Time
	FailedAt        time.Time
	RefundedAt      time.Time
	Version         int
}

// Payment é o pagamento de um orçamento (RN-02). Os instantes zerados não ocorreram. A OS e
// o cliente são os do orçamento.
type Payment struct {
	id              uuid.UUID
	budgetID        uuid.UUID
	serviceOrderID  string
	customerID      string
	amount          money.Cents
	status          Status
	failureReason   FailureReason
	chargeID        string
	chargeAttempt   int
	qrCode          string
	qrCodeBase64    string
	ticketURL       string
	expiresAt       time.Time
	refundAttempts  int
	nextCheckAt     time.Time
	undoRequestedAt time.Time
	createdAt       time.Time
	approvedAt      time.Time
	failedAt        time.Time
	refundedAt      time.Time
	version         int
}

// New cria o pagamento aguardando, ainda sem cobrança (RF-01). Devolve um *ValidationError se
// algum dado for inválido.
func New(p NewParams) (*Payment, error) {
	switch {
	case p.ID == uuid.Nil():
		return nil, invalid("id", "must not be empty")
	case p.BudgetID == uuid.Nil():
		return nil, invalid("budgetId", "must not be empty")
	case p.ServiceOrderID == "":
		return nil, invalid("serviceOrderId", "must not be empty")
	case p.CustomerID == "":
		return nil, invalid("customerId", "must not be empty")
	case p.Amount <= 0:
		return nil, invalid("amountCents", "must be greater than zero")
	case p.Now.IsZero():
		return nil, zeroNow()
	}

	return &Payment{
		id:             p.ID,
		budgetID:       p.BudgetID,
		serviceOrderID: p.ServiceOrderID,
		customerID:     p.CustomerID,
		amount:         p.Amount,
		status:         StatusPending,
		chargeAttempt:  1,
		createdAt:      p.Now,
		version:        1,
	}, nil
}

// Rehydrate reconstrói um pagamento gravado, sem reaplicar as regras de criação.
func Rehydrate(p RehydrateParams) *Payment {
	return &Payment{
		id:              p.ID,
		budgetID:        p.BudgetID,
		serviceOrderID:  p.ServiceOrderID,
		customerID:      p.CustomerID,
		amount:          p.Amount,
		status:          p.Status,
		failureReason:   p.FailureReason,
		chargeID:        p.ChargeID,
		chargeAttempt:   p.ChargeAttempt,
		qrCode:          p.QRCode,
		qrCodeBase64:    p.QRCodeBase64,
		ticketURL:       p.TicketURL,
		expiresAt:       p.ExpiresAt,
		refundAttempts:  p.RefundAttempts,
		nextCheckAt:     p.NextCheckAt,
		undoRequestedAt: p.UndoRequestedAt,
		createdAt:       p.CreatedAt,
		approvedAt:      p.ApprovedAt,
		failedAt:        p.FailedAt,
		refundedAt:      p.RefundedAt,
		version:         p.Version,
	}
}

// AttachCharge guarda a cobrança criada no Mercado Pago. Repetir a mesma não muda nada; uma
// outra, ou uma cobrança para um pagamento encerrado, é ErrConflict. O estado não muda aqui:
// uma cobrança que já não esteja aberta só fica com a conferência marcada para agora.
func (p *Payment) AttachCharge(c Charge, now time.Time) error {
	switch {
	case now.IsZero():
		return zeroNow()
	case c.ID == "":
		return invalid("charge.id", "must not be empty")
	case c.ExpiresAt.IsZero():
		return invalid("charge.expiresAt", "must not be empty")
	case p.chargeID == c.ID:
		return nil
	case p.chargeID != "" || p.status != StatusPending:
		return ErrConflict
	}

	p.chargeID = c.ID
	p.qrCode = c.QRCode
	p.qrCodeBase64 = c.QRCodeBase64
	p.ticketURL = c.TicketURL
	p.expiresAt = c.ExpiresAt
	p.nextCheckAt = now
	if c.Status == ChargeWaiting && p.undoRequestedAt.IsZero() {
		p.nextCheckAt = now.Add(checkInterval)
	}

	return nil
}

// RejectAttempt encerra a tentativa de criar a cobrança, para a próxima usar outra chave de
// idempotência. Só vale para a tentativa atual e enquanto não há cobrança: uma recusa atrasada
// não encerra a tentativa seguinte, que pode estar criando a cobrança agora.
func (p *Payment) RejectAttempt(attempt int) {
	if p.status == StatusPending && p.chargeID == "" && p.chargeAttempt == attempt {
		p.chargeAttempt++
	}
}

// Outcome diz o que mudou no pagamento, para quem chama registrar.
type Outcome string

// Resultados possíveis. Unchanged também é o de um aviso antigo ou repetido. Mesmo com ele, é
// preciso gravar o pagamento, porque a agenda pode ter mudado.
const (
	Unchanged       Outcome = ""
	Approved        Outcome = "approved"
	Failed          Outcome = "failed"
	RefundRequested Outcome = "refund_requested"
	Refunded        Outcome = "refunded"
	// AmountMismatch: o valor pago não é o da cobrança, e o pagamento sai da agenda (RN-04).
	AmountMismatch Outcome = "amount_mismatch"
	// AmountUnknown: o Mercado Pago diz que a cobrança foi paga, mas não quanto. O pagamento
	// continua na agenda, porque a resposta incompleta pode ser passageira.
	AmountUnknown Outcome = "amount_unknown"
)

// Observe aplica o que o Mercado Pago mostrou (RN-03) e marca a próxima conferência. Uma
// combinação sem transição não muda o estado: um retrato antigo não desfaz um estado novo.
func (p *Payment) Observe(c Charge, now time.Time) Outcome {
	if now.IsZero() || c.ID == "" || c.ID != p.chargeID {
		return Unchanged
	}

	outcome := p.transition(c, now)
	p.nextCheckAt = p.scheduleAfter(outcome, c.Status == ChargeWaiting || c.Status == ChargeUnknown, now)

	return outcome
}

func (p *Payment) transition(c Charge, now time.Time) Outcome {
	// O estorno encerra qualquer estado: feito no painel, ele pode aparecer antes de o Billing
	// ter visto o pagamento.
	if c.Status == ChargeRefunded && p.status != StatusRefunded {
		p.markPaid(now)
		p.status = StatusRefunded
		p.refundedAt = now

		return Refunded
	}

	switch p.status {
	case StatusPending:
		return p.transitionPending(c, now)
	case StatusFailed:
		// Dinheiro que entra depois da falha volta inteiro, seja qual for o valor (RN-05).
		if c.Status == ChargePaid {
			return p.requestRefund(now)
		}
	}

	return Unchanged
}

func (p *Payment) transitionPending(c Charge, now time.Time) Outcome {
	switch {
	case c.Status == ChargePaid && !p.undoRequestedAt.IsZero():
		return p.requestRefund(now)
	case c.Status == ChargePaid && c.PaidCents == 0:
		return AmountUnknown
	case c.Status == ChargePaid && c.PaidCents != p.amount:
		return AmountMismatch
	case c.Status == ChargePaid:
		p.markPaid(now)
		p.status = StatusApproved

		return Approved
	case c.Status == ChargeExpired:
		return p.fail(ReasonExpired, now)
	case c.Status == ChargeCanceled && p.Overdue(now) && p.undoRequestedAt.IsZero():
		// Foi o próprio Billing que cancelou a cobrança vencida.
		return p.fail(ReasonExpired, now)
	case c.Status == ChargeCanceled:
		return p.fail(ReasonCanceled, now)
	default:
		return Unchanged
	}
}

// markPaid guarda quando o Billing soube do pagamento. O primeiro instante vale.
func (p *Payment) markPaid(now time.Time) {
	if p.approvedAt.IsZero() {
		p.approvedAt = now
	}
}

func (p *Payment) requestRefund(now time.Time) Outcome {
	p.markPaid(now)
	p.status = StatusRefundPending

	return RefundRequested
}

func (p *Payment) fail(reason FailureReason, now time.Time) Outcome {
	p.status = StatusFailed
	p.failureReason = reason
	p.failedAt = now

	return Failed
}

// scheduleAfter devolve a próxima conferência, zerada se não houver o que esperar. open diz se
// a cobrança ainda não aparece encerrada.
func (p *Payment) scheduleAfter(outcome Outcome, open bool, now time.Time) time.Time {
	switch {
	case outcome == AmountMismatch:
		return time.Time{}
	case outcome == RefundRequested:
		return now
	case p.Overdue(now):
		return now.Add(growingInterval(p.expiresAt, now))
	case p.status == StatusPending:
		return now.Add(checkInterval)
	case p.status == StatusRefundPending:
		return now.Add(refundInterval(p.refundAttempts))
	case p.status == StatusFailed && open && now.Before(p.failedAt.Add(lateMoneyWindow)):
		return now.Add(growingInterval(p.failedAt, now))
	default:
		return time.Time{}
	}
}

// growingInterval espaça a conferência conforme o tempo passa sem desfecho, até 1 h.
func growingInterval(since, now time.Time) time.Duration {
	return min(max(now.Sub(since), checkInterval), maxInterval)
}

// refundInterval dobra a cada falha: 1 min, 2, 4... até 1 h.
func refundInterval(failures int) time.Duration {
	interval := checkInterval
	for range failures - 1 {
		interval *= 2
		if interval >= maxInterval {
			return maxInterval
		}
	}

	return interval
}

// RequestUndo registra que a OS foi cancelada (RF-06). A cobrança aberta continua aguardando
// até o Mercado Pago confirmar o cancelamento; a paga passa a aguardar o estorno. Devolve
// changed false se não houver o que desfazer ou se o pedido já existir.
func (p *Payment) RequestUndo(now time.Time) (changed bool) {
	if now.IsZero() || !p.undoRequestedAt.IsZero() {
		return false
	}

	switch p.status {
	case StatusPending:
	case StatusApproved:
		p.status = StatusRefundPending
	default:
		return false
	}
	p.undoRequestedAt = now
	p.nextCheckAt = now

	return true
}

// ChargeNotFound registra que o Mercado Pago não conhece a cobrança gravada. O pagamento não
// falha sozinho: pode ser credencial de outra conta, com o dinheiro já pago lá. A conferência
// continua, cada vez mais espaçada.
func (p *Payment) ChargeNotFound(now time.Time) {
	if now.IsZero() || p.chargeID == "" {
		return
	}
	p.nextCheckAt = p.scheduleAfter(Unchanged, true, now)
}

// ChargeMissing registra que a cobrança a desfazer não foi achada no Mercado Pago. Dentro da
// folga, marca nova busca, porque uma cobrança recém-criada demora a aparecer; depois, o
// pagamento falha como cancelado.
func (p *Payment) ChargeMissing(now time.Time) Outcome {
	if now.IsZero() || p.status != StatusPending || p.chargeID != "" || p.undoRequestedAt.IsZero() {
		return Unchanged
	}
	if now.Before(p.undoRequestedAt.Add(grace)) {
		p.nextCheckAt = now.Add(checkInterval)

		return Unchanged
	}
	p.nextCheckAt = time.Time{}

	return p.fail(ReasonCanceled, now)
}

// RefundAttemptFailed conta uma tentativa de estorno que falhou (RF-07). Devolve last true
// quando foi a última: o estorno fica com falha e sai da agenda.
func (p *Payment) RefundAttemptFailed(now time.Time, maxAttempts int) (last bool) {
	if now.IsZero() || p.status != StatusRefundPending {
		return false
	}

	p.refundAttempts++
	if p.refundAttempts >= maxAttempts {
		p.status = StatusRefundFailed
		p.nextCheckAt = time.Time{}

		return true
	}
	p.nextCheckAt = now.Add(refundInterval(p.refundAttempts))

	return false
}

// Overdue diz se a cobrança passou do vencimento e da folga ainda sem desfecho.
func (p *Payment) Overdue(now time.Time) bool {
	return p.status == StatusPending && p.chargeID != "" && !now.Before(p.expiresAt.Add(grace))
}

// Payable diz se o cliente ainda deve pagar: é quando o QR pode ser mostrado. Uma cobrança
// aberta sempre tem conferência marcada; sem ela, o cliente já pagou um valor diferente (RN-04).
// Limite conhecido: enquanto o Mercado Pago não informa quanto foi pago, o QR continua visível.
func (p *Payment) Payable() bool {
	return p.status == StatusPending && p.chargeID != "" && p.undoRequestedAt.IsZero() && !p.nextCheckAt.IsZero()
}

// OwnedBy diz se o pagamento é do cliente informado.
func (p *Payment) OwnedBy(customerID string) bool { return p.customerID == customerID }

// HasCharge diz se a cobrança já existe no Mercado Pago.
func (p *Payment) HasCharge() bool { return p.chargeID != "" }

// UndoRequested diz se a OS foi cancelada com o pagamento em andamento.
func (p *Payment) UndoRequested() bool { return !p.undoRequestedAt.IsZero() }

// ID devolve o ID do pagamento.
func (p *Payment) ID() uuid.UUID { return p.id }

// BudgetID devolve o ID do orçamento cobrado.
func (p *Payment) BudgetID() uuid.UUID { return p.budgetID }

// ServiceOrderID devolve o ID da OS.
func (p *Payment) ServiceOrderID() string { return p.serviceOrderID }

// CustomerID devolve o ID do cliente dono.
func (p *Payment) CustomerID() string { return p.customerID }

// Amount devolve o valor da cobrança.
func (p *Payment) Amount() money.Cents { return p.amount }

// Status devolve o estado.
func (p *Payment) Status() Status { return p.status }

// FailureReason devolve o motivo da falha, vazio se o pagamento não falhou.
func (p *Payment) FailureReason() FailureReason { return p.failureReason }

// ChargeID devolve o ID da cobrança no Mercado Pago, vazio até ela existir.
func (p *Payment) ChargeID() string { return p.chargeID }

// ChargeAttempt devolve o número da tentativa de criar a cobrança, a partir de 1.
func (p *Payment) ChargeAttempt() int { return p.chargeAttempt }

// QRCode devolve o "copia e cola".
func (p *Payment) QRCode() string { return p.qrCode }

// QRCodeBase64 devolve a imagem do QR.
func (p *Payment) QRCodeBase64() string { return p.qrCodeBase64 }

// TicketURL devolve o link de pagamento.
func (p *Payment) TicketURL() string { return p.ticketURL }

// ExpiresAt devolve o vencimento da cobrança, zerado até ela existir.
func (p *Payment) ExpiresAt() time.Time { return p.expiresAt }

// RefundAttempts devolve quantas tentativas de estorno falharam.
func (p *Payment) RefundAttempts() int { return p.refundAttempts }

// NextCheckAt devolve a próxima conferência, zerada se não houver.
func (p *Payment) NextCheckAt() time.Time { return p.nextCheckAt }

// UndoRequestedAt devolve quando a OS foi cancelada, zerado se não foi.
func (p *Payment) UndoRequestedAt() time.Time { return p.undoRequestedAt }

// CreatedAt devolve o instante da criação.
func (p *Payment) CreatedAt() time.Time { return p.createdAt }

// ApprovedAt devolve quando o Billing soube que o dinheiro entrou, zerado se não entrou.
func (p *Payment) ApprovedAt() time.Time { return p.approvedAt }

// FailedAt devolve o instante da falha, zerado se não houve.
func (p *Payment) FailedAt() time.Time { return p.failedAt }

// RefundedAt devolve o instante do estorno, zerado se não houve.
func (p *Payment) RefundedAt() time.Time { return p.refundedAt }

// Version devolve a versão gravada, usada no lock otimista.
func (p *Payment) Version() int { return p.version }
