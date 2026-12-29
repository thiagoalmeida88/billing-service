package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// notifyTimeout responde bem antes dos 22 s em que o Mercado Pago desiste e reenvia (RNF-06).
const notifyTimeout = 5 * time.Second

// SignatureVerifier confere quem mandou o aviso.
type SignatureVerifier interface {
	Verify(signature, requestID, dataID string) error
}

// ReceiveMercadoPagoWebhook recebe o aviso de que uma order mudou (RF-03). A assinatura vem
// antes de tudo. O corpo é ignorado, porque ela não o cobre. O aviso só agenda a conferência:
// quem diz o estado é a consulta ao Mercado Pago.
func (s *Server) ReceiveMercadoPagoWebhook(
	ctx context.Context, request ReceiveMercadoPagoWebhookRequestObject,
) (ReceiveMercadoPagoWebhookResponseObject, error) {
	if s.webhook == nil {
		return ReceiveMercadoPagoWebhook404ApplicationProblemPlusJSONResponse{
			NotFoundApplicationProblemPlusJSONResponse(newProblem(http.StatusNotFound, webhookPath)),
		}, nil
	}

	chargeID := deref(request.Params.DataId)
	if err := s.webhook.Verify(deref(request.Params.XSignature), deref(request.Params.XRequestId), chargeID); err != nil {
		s.log.WarnContext(ctx, "webhook_signature_invalid",
			slog.String("request_id", requestIDFrom(ctx)), slog.Any("error", err))

		return ReceiveMercadoPagoWebhook401ApplicationProblemPlusJSONResponse(newProblem(http.StatusUnauthorized, webhookPath)), nil
	}

	ctx, cancel := context.WithTimeout(ctx, notifyTimeout)
	defer cancel()
	if err := s.notifications.Notify(ctx, chargeID); err != nil {
		return nil, err
	}

	return ReceiveMercadoPagoWebhook200Response{}, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}
