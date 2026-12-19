package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"uuid"
)

const headerRequestID = "X-Request-Id"

// validRequestID limita o que o cliente consegue escrever no nosso log.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

type requestIDKey struct{}

// RequestID aceita o X-Request-Id do cliente, se for válido, ou gera um UUID v7. O ID
// volta na resposta e fica no contexto, para ligar os logs da mesma requisição.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(headerRequestID)
		if !validRequestID.MatchString(id) {
			id = uuid.NewV7().String()
		}

		w.Header().Set(headerRequestID, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
	})
}

// requestIDFrom devolve vazio se a requisição não passou pelo RequestID.
func requestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)

	return id
}

// WithRequestID envolve h para que todo registro feito com o contexto de uma requisição
// leve o request_id dela. Serve para os logs de quem não conhece HTTP, como os casos de
// uso: eles recebem o contexto, mas não sabem onde o ID fica.
func WithRequestID(h slog.Handler) slog.Handler {
	return requestIDHandler{Handler: h}
}

type requestIDHandler struct {
	slog.Handler
}

func (h requestIDHandler) Handle(ctx context.Context, record slog.Record) error {
	if id := requestIDFrom(ctx); id != "" {
		// Clone, porque o registro pode ser repassado a outros handlers depois deste.
		record = record.Clone()
		record.AddAttrs(slog.String("request_id", id))
	}

	return h.Handler.Handle(ctx, record)
}

func (h requestIDHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return requestIDHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h requestIDHandler) WithGroup(name string) slog.Handler {
	return requestIDHandler{Handler: h.Handler.WithGroup(name)}
}
