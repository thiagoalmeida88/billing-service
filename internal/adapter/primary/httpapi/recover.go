package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
)

// Recover transforma um panic do handler em 500 com corpo genérico. O valor do panic e
// o stack trace vão só para o log.
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sw := &statusWriter{ResponseWriter: w}

			defer func() {
				value := recover()
				if value == nil {
					return
				}
				// É o jeito documentado de o handler pedir o corte da conexão; não é uma falha.
				if err, ok := value.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(http.ErrAbortHandler)
				}

				log.ErrorContext(r.Context(), "panic_recovered",
					slog.String("request_id", requestIDFrom(r.Context())),
					slog.String("method", logMethod(r)),
					slog.String("panic", fmt.Sprint(value)),
					slog.String("stack", string(debug.Stack())),
				)

				if sw.status != 0 {
					// O status já foi enviado. Cortar a conexão é o que resta para o cliente
					// não tomar uma resposta incompleta por sucesso.
					panic(http.ErrAbortHandler)
				}
				writeProblem(sw, r, http.StatusInternalServerError, "")
			}()

			next.ServeHTTP(sw, r)
		})
	}
}
