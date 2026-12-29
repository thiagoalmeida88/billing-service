package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const (
	// chargeTimeout é o prazo somado das chamadas ao gateway num pedido de cobrança.
	chargeTimeout = 10 * time.Second
	// requestTimeout soma a ele a folga para gravar o resultado. Fica abaixo do limite de
	// escrita do servidor HTTP (15 s), para o cliente receber a resposta.
	requestTimeout = 13 * time.Second
	// awaitTimeout é quanto um pedido espera a cobrança que outro está criando. Cobre o prazo de
	// uma chamada ao gateway (5 s) e a gravação.
	awaitTimeout = 6 * time.Second
	// awaitInterval é o intervalo entre as leituras do banco durante essa espera.
	awaitInterval = 250 * time.Millisecond
	// searchLeeway tolera a diferença entre o relógio do Billing e o do gateway na busca.
	searchLeeway = 5 * time.Minute
)

// Payments implementa os casos de uso do pagamento. Nenhuma transação fica aberta durante uma
// chamada ao gateway: o serviço grava a intenção, chama e grava o resultado.
type Payments struct {
	budgets port.BudgetRepository
	repo    port.PaymentRepository
	uow     port.ServiceOrderUnitOfWork
	gateway port.PaymentGateway
	now     func() time.Time
	newID   func() uuid.UUID
	log     *slog.Logger

	wake              func()
	maxRefundAttempts int
}

var _ port.PaymentCases = (*Payments)(nil)

// PaymentsDeps são as dependências de Payments. Now e NewID vêm de fora para que os testes
// controlem o relógio e os IDs.
type PaymentsDeps struct {
	Budgets  port.BudgetRepository
	Payments port.PaymentRepository
	UoW      port.ServiceOrderUnitOfWork
	Gateway  port.PaymentGateway
	Now      func() time.Time
	NewID    func() uuid.UUID
	Log      *slog.Logger
	// Wake acorda a rotina de conferência. Não pode bloquear.
	Wake func()
	// MaxRefundAttempts é quantas vezes o estorno é tentado antes de pedir ação manual (RF-07).
	MaxRefundAttempts int
}

// NewPayments cria os casos de uso.
func NewPayments(d PaymentsDeps) *Payments {
	return &Payments{
		budgets: d.Budgets, repo: d.Payments, uow: d.UoW, gateway: d.Gateway, now: d.Now, newID: d.NewID, log: d.Log,
		wake: d.Wake, maxRefundAttempts: d.MaxRefundAttempts,
	}
}

// Get devolve o pagamento pelo ID (RF-02).
func (s *Payments) Get(ctx context.Context, actor port.Actor, id uuid.UUID) (port.PaymentView, error) {
	view, err := viewPayment(actor, func() (*payment.Payment, error) { return s.repo.FindByID(ctx, id) })
	if err != nil {
		return port.PaymentView{}, fmt.Errorf("get payment %s: %w", id, err)
	}

	return view, nil
}

// GetByBudget devolve o pagamento do orçamento (RF-02).
func (s *Payments) GetByBudget(ctx context.Context, actor port.Actor, budgetID uuid.UUID) (port.PaymentView, error) {
	view, err := viewPayment(actor, func() (*payment.Payment, error) { return s.repo.FindByBudget(ctx, budgetID) })
	if err != nil {
		return port.PaymentView{}, fmt.Errorf("get payment of budget %s: %w", budgetID, err)
	}

	return view, nil
}

// viewPayment aplica a mesma regra de consulta do orçamento. Um pagamento sem cobrança ainda
// não existe para quem consulta: a criação não terminou, e não há QR nem vencimento.
func viewPayment(actor port.Actor, find func() (*payment.Payment, error)) (port.PaymentView, error) {
	if !canRead(actor) {
		return port.PaymentView{}, port.ErrForbidden
	}

	p, err := find()
	if err != nil {
		return port.PaymentView{}, err
	}
	if !p.HasCharge() || (actor.Kind == port.ActorCustomer && !p.OwnedBy(actor.Subject)) {
		return port.PaymentView{}, payment.ErrNotFound
	}

	return toPaymentView(p), nil
}

// Create cobra o orçamento aprovado (RF-01). Com a cobrança já criada, devolve a mesma e
// created false (RN-02).
func (s *Payments) Create(
	ctx context.Context, actor port.Actor, budgetID uuid.UUID, email payment.Email,
) (view port.PaymentView, created bool, err error) {
	if actor.Kind != port.ActorCustomer {
		return port.PaymentView{}, false, port.ErrForbidden
	}
	if email.IsZero() {
		return port.PaymentView{}, false, &payment.ValidationError{Field: "payerEmail", Reason: "must not be empty"}
	}

	// O prazo conta desde já: esperar pelo lock da OS também gasta o tempo da resposta.
	deadline := time.Now().Add(requestTimeout)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	b, err := s.budgets.FindByID(ctx, budgetID)
	if err != nil {
		return port.PaymentView{}, false, fmt.Errorf("find budget %s: %w", budgetID, err)
	}
	if !b.OwnedBy(actor.Subject) {
		return port.PaymentView{}, false, fmt.Errorf("find budget %s: %w", budgetID, budget.ErrNotFound)
	}

	p, retry, err := s.open(ctx, b)
	if err != nil {
		return port.PaymentView{}, false, fmt.Errorf("open payment of budget %s: %w", budgetID, err)
	}
	if !p.HasCharge() {
		// Se o cliente desistir agora, a cobrança ainda precisa ser gravada.
		ctx, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
		defer cancel()

		p, created, err = s.charge(ctx, p, email, retry)
		if err != nil {
			return port.PaymentView{}, false, fmt.Errorf("charge budget %s: %w", budgetID, err)
		}
	}

	return toPaymentView(p), created, nil
}

// open grava a intenção de cobrar, ou lê a que já existe. retry diz que ela já existia: a
// cobrança pode ter sido criada, e a resposta, perdida.
func (s *Payments) open(ctx context.Context, b *budget.Budget) (p *payment.Payment, retry bool, err error) {
	err = s.uow.WithServiceOrder(ctx, b.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
		p, retry = nil, false

		canceled, err := tx.IsCanceled(ctx)
		if err != nil {
			return fmt.Errorf("check cancellation: %w", err)
		}
		if canceled {
			return budget.ErrServiceOrderCanceled
		}

		now := s.now()
		current, err := tx.FindBudget(ctx, b.ID())
		if err != nil {
			return fmt.Errorf("find budget: %w", err)
		}
		if current.Status(now) != budget.StatusApproved {
			return payment.ErrBudgetNotApproved
		}

		p, err = tx.FindPayment(ctx, b.ID())
		if err == nil {
			retry = true
			return nil
		}
		if !errors.Is(err, payment.ErrNotFound) {
			return fmt.Errorf("find payment: %w", err)
		}

		p, err = payment.New(payment.NewParams{
			ID:             s.newID(),
			BudgetID:       current.ID(),
			ServiceOrderID: current.ServiceOrderID(),
			CustomerID:     current.CustomerID(),
			Amount:         current.Total(),
			Now:            now,
		})
		if err != nil {
			return fmt.Errorf("create payment: %w", err)
		}
		if err := tx.InsertPayment(ctx, p); err != nil {
			return fmt.Errorf("insert payment: %w", err)
		}

		return nil
	})
	if err != nil {
		return nil, false, err
	}

	return p, retry, nil
}

// charge obtém a cobrança no gateway e a grava. A regra é nunca deixar duas valendo: a chave de
// idempotência só muda quando a tentativa atual com certeza não vale mais. Por isso a busca é
// pela tentativa, e não pelo pagamento: a cobrança morta de uma tentativa antiga não diz nada
// sobre a atual, que a busca pode ainda não mostrar.
func (s *Payments) charge(
	ctx context.Context, p *payment.Payment, email payment.Email, retry bool,
) (*payment.Payment, bool, error) {
	callCtx, cancel := context.WithTimeout(ctx, chargeTimeout)
	defer cancel()

	if retry {
		found, err := s.findCharge(callCtx, p)
		switch {
		case err == nil && !found.Dead():
			return s.attach(ctx, p, found)
		case err == nil:
			// Acabou sem que o cliente tenha visto o QR: dá para criar outra.
			if p, err = s.rejectAttempt(ctx, p); err != nil {
				return nil, false, err
			}
			if p.HasCharge() {
				return p, false, nil
			}
		case !errors.Is(err, port.ErrChargeNotFound):
			return nil, false, err
		}
	}

	created, err := s.gateway.CreateCharge(callCtx, port.NewCharge{
		Reference: chargeReference(p),
		Amount:    p.Amount(),
		Email:     email,
		Key:       "pay-" + chargeReference(p),
	})
	switch {
	case err == nil:
		return s.attach(ctx, p, created)
	case errors.Is(err, port.ErrChargeRejected):
		if _, rejectErr := s.rejectAttempt(ctx, p); rejectErr != nil {
			return nil, false, rejectErr
		}

		return nil, false, err
	case errors.Is(err, port.ErrChargeConflict):
		return s.recoverCharge(ctx, callCtx, p)
	default:
		return nil, false, s.gatewayFailed(ctx, p, "create", err)
	}
}

// recoverCharge trata a chave já usada: por outro pedido em andamento, ou pelo mesmo cliente
// com outro e-mail. Trocar a chave, como sugere o Mercado Pago, criaria uma segunda cobrança.
// Por isso ele procura a que existe, espera o outro pedido gravá-la e, sem ela, pede para
// tentar de novo.
func (s *Payments) recoverCharge(ctx, callCtx context.Context, p *payment.Payment) (*payment.Payment, bool, error) {
	found, err := s.findCharge(callCtx, p)
	if errors.Is(err, port.ErrChargeNotFound) {
		stored, waitErr := s.awaitCharge(callCtx, p)
		if waitErr != nil {
			return nil, false, waitErr
		}
		if stored != nil {
			return stored, false, nil
		}
		// A resposta do outro pedido pode ter se perdido, e a busca, passado a mostrar a cobrança.
		// Com o prazo vencido, a chamada só contaria como uma falha do gateway.
		if callCtx.Err() == nil {
			found, err = s.findCharge(callCtx, p)
		}
	}
	switch {
	case err == nil && !found.Dead():
		return s.attach(ctx, p, found)
	case err != nil && !errors.Is(err, port.ErrChargeNotFound):
		return nil, false, err
	}

	return nil, false, s.gatewayFailed(ctx, p, "create",
		fmt.Errorf("%w: idempotency key in use and no open charge found", port.ErrGatewayUnavailable))
}

// awaitCharge espera outro pedido gravar a cobrança, porque a busca demora a mostrar uma recém
// criada. Devolve nil se ela não vier no prazo, ou se já não há o que esperar. Com a OS cancelada
// nesse meio-tempo, devolve budget.ErrServiceOrderCanceled, mesmo que a cobrança tenha vindo: ela
// será desfeita (RF-06).
func (s *Payments) awaitCharge(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	limit := time.NewTimer(awaitTimeout)
	defer limit.Stop()
	poll := time.NewTicker(awaitInterval)
	defer poll.Stop()

	for {
		stored, err := s.repo.FindByID(ctx, p.ID())
		switch {
		case err != nil && ctx.Err() != nil:
			return nil, nil //nolint:nilerr,nilnil // o prazo acabou durante a leitura: é a falta da cobrança, e não uma falha do banco.
		case err != nil:
			return nil, fmt.Errorf("read payment %s: %w", p.ID(), err)
		case stored.UndoRequested():
			return nil, budget.ErrServiceOrderCanceled
		case stored.HasCharge():
			return stored, nil
		case stored.ChargeAttempt() != p.ChargeAttempt() || stored.Status() != payment.StatusPending:
			// O outro pedido foi recusado, ou o pagamento já acabou: esta tentativa não terá cobrança.
			return nil, nil //nolint:nilnil // documentado acima.
		}

		select {
		case <-poll.C:
		case <-limit.C:
			return nil, nil //nolint:nilnil // documentado acima.
		case <-ctx.Done():
			return nil, nil //nolint:nilnil // documentado acima.
		}
	}
}

// chargeReference identifica a tentativa atual no gateway.
func chargeReference(p *payment.Payment) string {
	return fmt.Sprintf("%s-%d", p.ID(), p.ChargeAttempt())
}

// findCharge busca a cobrança da tentativa atual. Só há dois erros: port.ErrChargeNotFound e,
// para qualquer falha da busca, port.ErrGatewayUnavailable.
func (s *Payments) findCharge(ctx context.Context, p *payment.Payment) (payment.Charge, error) {
	c, err := s.gateway.FindCharge(ctx, chargeReference(p), p.CreatedAt().Add(-searchLeeway))
	if err == nil || errors.Is(err, port.ErrChargeNotFound) {
		return c, err
	}

	// Com %v, a recusa da busca não se confunde com a recusa dos dados do cliente.
	return payment.Charge{}, s.gatewayFailed(ctx, p, "find", fmt.Errorf("%w: %v", port.ErrGatewayUnavailable, err)) //nolint:errorlint // de propósito, como explicado acima.
}

// attach grava a cobrança. Se a OS foi cancelada durante a chamada, grava assim mesmo, com o
// desfazimento marcado, e devolve budget.ErrServiceOrderCanceled (RF-06).
func (s *Payments) attach(ctx context.Context, p *payment.Payment, c payment.Charge) (*payment.Payment, bool, error) {
	var (
		result   *payment.Payment
		created  bool
		canceled bool
	)
	now := s.now()
	err := s.uow.WithServiceOrder(ctx, p.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
		result, created = nil, false

		var err error
		if canceled, err = tx.IsCanceled(ctx); err != nil {
			return fmt.Errorf("check cancellation: %w", err)
		}
		if result, err = tx.FindPayment(ctx, p.BudgetID()); err != nil {
			return fmt.Errorf("find payment: %w", err)
		}
		// Outro pedido gravou primeiro, e vale a cobrança dele; ou a OS foi cancelada, e a
		// conferência já encerrou o pagamento.
		if result.HasCharge() || result.Status() != payment.StatusPending {
			return nil
		}

		if err := result.AttachCharge(c, now); err != nil {
			return fmt.Errorf("attach charge: %w", err)
		}
		if canceled {
			result.RequestUndo(now)
		}
		if err := tx.UpdatePayment(ctx, result); err != nil {
			return fmt.Errorf("update payment: %w", err)
		}
		created = true

		return nil
	})
	if err != nil {
		return nil, false, fmt.Errorf("save charge of payment %s: %w", p.ID(), err)
	}
	if created {
		s.logPayment(ctx, slog.LevelInfo, "payment_created", result)
	}
	if result.ChargeID() != c.ID {
		s.discard(ctx, result, c)
	}
	if canceled {
		return nil, false, budget.ErrServiceOrderCanceled
	}

	return result, created, nil
}

// discard cancela a cobrança que sobrou no gateway, porque o pagamento ficou com outra ou já
// tinha acabado. O cliente não viu o QR dela, e uma falha aqui só vai para o log.
func (s *Payments) discard(ctx context.Context, p *payment.Payment, c payment.Charge) {
	attrs := []slog.Attr{slog.String("discarded_charge_id", c.ID)}
	if err := s.gateway.CancelCharge(ctx, c.ID, "discard-"+c.ID); err != nil {
		attrs = append(attrs, slog.Any("error", err))
	}
	s.logPayment(ctx, slog.LevelWarn, "payment_charge_discarded", p, attrs...)
}

// rejectAttempt encerra a tentativa que p usou e devolve o pagamento relido.
func (s *Payments) rejectAttempt(ctx context.Context, p *payment.Payment) (*payment.Payment, error) {
	err := s.uow.WithServiceOrder(ctx, p.ServiceOrderID(), func(tx port.ServiceOrderTx) error {
		current, err := tx.FindPayment(ctx, p.BudgetID())
		if err != nil {
			return fmt.Errorf("find payment: %w", err)
		}
		current.RejectAttempt(p.ChargeAttempt())

		return tx.UpdatePayment(ctx, current)
	})
	if err != nil {
		return nil, fmt.Errorf("reject attempt %d of payment %s: %w", p.ChargeAttempt(), p.ID(), err)
	}

	current, err := s.repo.FindByID(ctx, p.ID())
	if err != nil {
		return nil, fmt.Errorf("read payment %s: %w", p.ID(), err)
	}

	return current, nil
}

// gatewayFailed registra a falha e a devolve. O erro do gateway só traz a operação e o status:
// nunca o e-mail nem o corpo da resposta (RNF-02).
func (s *Payments) gatewayFailed(ctx context.Context, p *payment.Payment, operation string, err error) error {
	s.logPayment(ctx, slog.LevelWarn, "payment_gateway_unavailable", p,
		slog.String("operation", operation), slog.Any("error", err))

	return err
}

// logPayment registra o pagamento só com IDs e o estado: nunca o cliente, o e-mail nem o QR.
func (s *Payments) logPayment(ctx context.Context, level slog.Level, msg string, p *payment.Payment, extra ...slog.Attr) {
	logPayment(ctx, s.log, level, msg, p, extra...)
}

func logPayment(
	ctx context.Context, log *slog.Logger, level slog.Level, msg string, p *payment.Payment, extra ...slog.Attr,
) {
	attrs := append([]slog.Attr{
		slog.String("payment_id", p.ID().String()),
		slog.String("budget_id", p.BudgetID().String()),
		slog.String("service_order_id", p.ServiceOrderID()),
		slog.String("status", string(p.Status())),
		// É por ele que se acha a order no painel do Mercado Pago. Vazio antes da cobrança.
		slog.String("charge_id", p.ChargeID()),
	}, extra...)
	log.LogAttrs(ctx, level, msg, attrs...)
}

func toPaymentView(p *payment.Payment) port.PaymentView {
	view := port.PaymentView{
		ID:          p.ID(),
		BudgetID:    p.BudgetID(),
		Status:      p.Status(),
		AmountCents: p.Amount(),
		CreatedAt:   p.CreatedAt(),
		ExpiresAt:   p.ExpiresAt(),
		ApprovedAt:  optionalTime(p.ApprovedAt()),
		FailedAt:    optionalTime(p.FailedAt()),
		RefundedAt:  optionalTime(p.RefundedAt()),
	}
	if reason := p.FailureReason(); reason != "" {
		view.FailureReason = &reason
	}
	if p.Payable() {
		view.QRCode, view.QRCodeBase64, view.TicketURL = p.QRCode(), p.QRCodeBase64(), p.TicketURL()
	}

	return view
}
