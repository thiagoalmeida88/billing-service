package mercadopago

import (
	"errors"
	"strings"

	"github.com/mercadopago/sdk-go/pkg/webhook"
)

// Verifier confere a assinatura dos avisos do Mercado Pago (RF-03).
type Verifier struct {
	secret string
}

// NewVerifier cria o Verifier com o segredo do webhook.
func NewVerifier(secret string) *Verifier { return &Verifier{secret: secret} }

var errNoSecret = errors.New("webhook secret is empty")

// Verify confere o HMAC de x-signature, que cobre o data.id, o x-request-id e o instante. A
// documentação do SDK diz que ele passa o data.id para minúsculas, mas o código não passa: por
// isso valem as duas formas. O erro traz o motivo, mas nunca a assinatura.
func (v *Verifier) Verify(signature, requestID, dataID string) error {
	// Com o segredo vazio, qualquer um conseguiria assinar.
	if v.secret == "" {
		return errNoSecret
	}

	err := webhook.ValidateSignature(signature, requestID, dataID, v.secret)
	if lower := strings.ToLower(dataID); err != nil && lower != dataID {
		return webhook.ValidateSignature(signature, requestID, lower, v.secret)
	}

	return err
}
