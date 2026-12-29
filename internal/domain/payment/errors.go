package payment

import "errors"

// Erros do pagamento. O adapter HTTP os converte em status; o domínio não sabe de HTTP.
var (
	// ErrNotFound indica que o pagamento não existe, ou que quem pediu não pode saber que existe.
	ErrNotFound = errors.New("payment not found")
	// ErrInvalid indica dados inválidos. O erro concreto é um *ValidationError.
	ErrInvalid = errors.New("invalid payment")
	// ErrConflict indica que o pagamento mudou ao mesmo tempo, ou que já existe outro.
	ErrConflict = errors.New("payment changed concurrently")
	// ErrBudgetNotApproved indica que só um orçamento aprovado pode ser cobrado (RF-01).
	ErrBudgetNotApproved = errors.New("budget is not approved")
)

// ValidationError diz qual campo é inválido e por quê. Não traz o valor recebido, que pode
// ser o e-mail do pagador (RNF-02).
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string { return "invalid " + e.Field + ": " + e.Reason }

// Is faz errors.Is(err, ErrInvalid) valer para todo erro de validação.
func (e *ValidationError) Is(target error) bool { return target == ErrInvalid }

func invalid(field, reason string) *ValidationError {
	return &ValidationError{Field: field, Reason: reason}
}
