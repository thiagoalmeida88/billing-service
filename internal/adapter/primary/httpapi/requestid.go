package httpapi

import (
	"context"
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
