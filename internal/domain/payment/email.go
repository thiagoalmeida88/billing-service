package payment

import (
	"log/slog"
	"net/mail"
	"regexp"
)

const (
	maxEmailLength = 254 // RFC 5321
	redacted       = "[redacted]"
)

// emailShape recusa o que o net/mail aceita e um cadastro não: nome de exibição, aspas e
// domínio sem ponto.
var emailShape = regexp.MustCompile(`^[^\s@"<>]+@[^\s@"<>]+\.[^\s@"<>]+$`)

// Email é o e-mail do pagador, exigido pelo Mercado Pago. É dado pessoal: só Reveal o
// mostra, e log, erro e JSON recebem "[redacted]" (RNF-02).
type Email struct {
	// Ponteiro porque o fmt não chama String em campo não exportado de outra struct: ele
	// imprimiria o texto, e assim imprime só o endereço de memória.
	value *string
}

// NewEmail valida o formato e o tamanho. O erro não traz o valor.
func NewEmail(value string) (Email, error) {
	if len(value) > maxEmailLength {
		return Email{}, invalid("payerEmail", "must have at most 254 characters")
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || !emailShape.MatchString(value) {
		return Email{}, invalid("payerEmail", "must be a valid email address")
	}

	return Email{value: &value}, nil
}

// Reveal devolve o e-mail. Só o adapter do Mercado Pago deve chamar.
func (e Email) Reveal() string {
	if e.value == nil {
		return ""
	}

	return *e.value
}

// IsZero diz se não há e-mail.
func (e Email) IsZero() bool { return e.value == nil }

func (e Email) String() string { return redacted }

// GoString cobre o %#v.
func (e Email) GoString() string { return redacted }

// LogValue cobre o slog.
func (e Email) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText cobre o JSON.
func (e Email) MarshalText() ([]byte, error) { return []byte(redacted), nil }
