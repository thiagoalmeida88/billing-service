package httpapi

import (
	"errors"
	"net/http"
	"slices"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/payment"
	"github.com/thiagoalmeida88/billing-service/internal/port"
)

// failure é a resposta de erro de uma operação de orçamento ou de pagamento.
type failure struct {
	status      int
	problemType string
	detail      string
}

// conflicts liga cada erro de estado a um tipo próprio, para quem chamou saber o motivo do
// 409 sem ler o texto. O detail é fixo: nunca vem da mensagem do erro.
var conflicts = []struct {
	err error
	failure
}{
	{budget.ErrExpired, failure{http.StatusConflict, "/problems/budget-expired", "The budget expired without an answer."}},
	{budget.ErrSuperseded, failure{http.StatusConflict, "/problems/budget-superseded", "A newer revision replaced this budget."}},
	{budget.ErrInvalidTransition, failure{http.StatusConflict, "/problems/budget-invalid-transition", "The budget state does not allow this operation."}},
	{budget.ErrAlreadyApproved, failure{http.StatusConflict, "/problems/budget-already-approved", "The budget was already approved."}},
	{budget.ErrServiceOrderCanceled, failure{http.StatusConflict, "/problems/service-order-canceled", "The service order was canceled."}},
	{budget.ErrConflict, failure{http.StatusConflict, "/problems/budget-conflict", "The budget changed at the same time. Read it again before retrying."}},
	{payment.ErrBudgetNotApproved, failure{http.StatusConflict, "/problems/budget-not-approved", "Only an approved budget can be charged."}},
	{payment.ErrConflict, failure{http.StatusConflict, "/problems/payment-conflict", "The payment changed at the same time. Read it again before retrying."}},
}

// internalFields são os campos que não vêm da requisição: o relógio, a validade e o ID
// gerado. Inválidos, são defeito de montagem, e não culpa de quem chamou: viram 500.
var internalFields = []string{"now", "validity", "id"}

// paymentRequestFields são os campos do pagamento que vêm da requisição.
var paymentRequestFields = []string{payerEmailField, budgetIDField, outcomeField}

const (
	payerEmailField = "payerEmail"
	budgetIDField   = "budgetId"
	outcomeField    = "outcome"
	// retryAfterSeconds é quanto o cliente espera depois de um 503. É o tempo em que o
	// circuito do Mercado Pago fica aberto.
	retryAfterSeconds = "30"
)

// domainProblem traduz um erro do domínio ou da porta em resposta. Devolve false para o
// erro que não conhece, que vira 500 com o detalhe só no log (RNF-03).
func domainProblem(err error) (failure, bool) {
	// O ValidationError não traz o valor recebido, então campo e regra podem ir para quem
	// chamou.
	var invalid *budget.ValidationError
	if errors.As(err, &invalid) {
		if slices.Contains(internalFields, invalid.Field) {
			return failure{}, false
		}

		return failure{http.StatusBadRequest, problemTypeBlank, invalid.Field + ": " + invalid.Reason}, true
	}
	// No pagamento é o contrário: poucos campos vêm da requisição, e o resto é defeito interno.
	var invalidPayment *payment.ValidationError
	if errors.As(err, &invalidPayment) && slices.Contains(paymentRequestFields, invalidPayment.Field) {
		return failure{http.StatusBadRequest, problemTypeBlank, invalidPayment.Field + ": " + invalidPayment.Reason}, true
	}

	switch {
	case errors.Is(err, budget.ErrNotFound), errors.Is(err, payment.ErrNotFound):
		return failure{http.StatusNotFound, problemTypeBlank, ""}, true
	case errors.Is(err, port.ErrForbidden):
		return failure{http.StatusForbidden, problemTypeBlank, ""}, true
	case errors.Is(err, port.ErrChargeRejected):
		// O valor e o vencimento são do serviço: do que o cliente mandou, só o e-mail pode ter
		// sido recusado.
		return failure{http.StatusBadRequest, problemTypeBlank, payerEmailField + ": was refused by the payment provider"}, true
	case errors.Is(err, port.ErrGatewayUnavailable):
		return failure{http.StatusServiceUnavailable, problemTypeBlank, "The payment provider is unavailable. Try again."}, true
	}

	for _, c := range conflicts {
		if errors.Is(err, c.err) {
			return c.failure, true
		}
	}

	return failure{}, false
}
