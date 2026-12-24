package budget

import "errors"

// Erros do orçamento. O adapter HTTP os converte em status; o domínio não sabe de HTTP.
var (
	// ErrNotFound indica que o orçamento não existe, ou que quem pediu não pode saber que existe.
	ErrNotFound = errors.New("budget not found")
	// ErrInvalid indica dados inválidos. O erro concreto é um *ValidationError.
	ErrInvalid = errors.New("invalid budget")
	// ErrInvalidTransition indica que o estado atual não permite a mudança pedida.
	ErrInvalidTransition = errors.New("invalid budget transition")
	// ErrExpired indica que a validade acabou sem resposta do cliente.
	ErrExpired = errors.New("budget expired")
	// ErrSuperseded indica que uma revisão mais nova substituiu este orçamento.
	ErrSuperseded = errors.New("budget superseded by a newer revision")
	// ErrAlreadyApproved indica que um orçamento aprovado não pode ser substituído (RN-02).
	ErrAlreadyApproved = errors.New("budget already approved")
	// ErrServiceOrderCanceled indica que a OS foi cancelada e não aceita orçamento.
	ErrServiceOrderCanceled = errors.New("service order canceled")
	// ErrConflict indica que outra gravação mudou o orçamento ao mesmo tempo.
	ErrConflict = errors.New("budget changed concurrently")
)

// ValidationError diz qual campo é inválido e por quê. Não traz o valor recebido, para que
// a mensagem possa ir para quem chamou sem ecoar o que ele mandou.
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
