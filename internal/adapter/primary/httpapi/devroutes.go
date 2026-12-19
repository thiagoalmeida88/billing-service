package httpapi

import (
	"net/http"
	"strings"
)

const devPrefix = "/v1/dev/"

// DevRoutes responde 404 em /v1/dev/* quando as rotas de desenvolvimento estão desligadas,
// como se elas não existissem (RF-08). Fica depois do Authenticate: sem token, a resposta
// continua 401, igual a qualquer rota inexistente.
func DevRoutes(enabled bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if enabled {
			return next
		}

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// EscapedPath, como no Authenticate: é o caminho que o mux vai comparar.
			if path := r.URL.EscapedPath(); path == strings.TrimSuffix(devPrefix, "/") || strings.HasPrefix(path, devPrefix) {
				writeProblem(w, r, http.StatusNotFound, "")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
