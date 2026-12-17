package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

type routeKey struct{}

// matchedRoute leva a rota do mux até o AccessLog. O mux grava r.Pattern só na requisição
// que ele recebe, e qualquer r.WithContext no caminho cria uma cópia; o ponteiro no
// contexto é o mesmo em todas elas.
type matchedRoute struct {
	pattern string
}

// recordRoute não faz nada se a requisição não passou pelo AccessLog.
func recordRoute(r *http.Request) {
	if route, ok := r.Context().Value(routeKey{}).(*matchedRoute); ok {
		route.pattern = r.Pattern
	}
}

// logMethod devolve o método para o log. O net/http aceita qualquer token como método, e
// um cliente poderia usá-lo para gravar no log um texto seu, longo ou com um JWT.
func logMethod(r *http.Request) string {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return r.Method
	default:
		return "_OTHER"
	}
}

// AccessLog registra uma linha por requisição. Cabeçalhos, corpo, caminho e query ficam
// de fora de propósito, porque podem trazer token ou dado pessoal. Status 0 significa que a
// conexão foi cortada antes de enviar qualquer resposta.
func AccessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			route := &matchedRoute{}
			sw := &statusWriter{ResponseWriter: w}
			completed := false

			// Com defer, a linha sai mesmo quando um panic corta a conexão.
			defer func() {
				status := sw.status
				if status == 0 && completed {
					// O net/http envia 200 quando o handler termina sem escrever nada.
					status = http.StatusOK
				}

				level := slog.LevelInfo
				if status >= http.StatusInternalServerError {
					level = slog.LevelError
				}
				log.LogAttrs(r.Context(), level, "http_request",
					slog.String("request_id", requestIDFrom(r.Context())),
					slog.String("method", logMethod(r)),
					slog.String("route", route.pattern),
					slog.Int("status", status),
					slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
				)
			}()

			next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), routeKey{}, route)))
			completed = true
		})
	}
}
