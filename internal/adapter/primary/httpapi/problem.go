package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
)

const (
	contentTypeProblem = "application/problem+json"
	problemTypeBlank   = "about:blank"
)

// writeProblem responde com um erro no formato da RFC 9457. O detail vai para quem
// chamou: nunca deve trazer mensagem interna. Vazio, ele é omitido.
func writeProblem(w http.ResponseWriter, r *http.Request, status int, detail string) {
	problem := Problem{
		Type:     problemTypeBlank,
		Title:    http.StatusText(status),
		Status:   status,
		Instance: r.URL.EscapedPath(),
	}
	if detail != "" {
		problem.Detail = &detail
	}

	w.Header().Del("Content-Length")
	w.Header().Set("Content-Type", contentTypeProblem)
	w.WriteHeader(status)
	// O status já foi enviado, e Problem só tem tipos simples: um erro aqui significa
	// que o cliente desconectou, e não há mais a quem responder.
	_ = json.NewEncoder(w).Encode(problem)
}

// handleRequestError responde 400. O erro original não vai para a resposta nem para o
// log, porque a mensagem do código gerado repete o valor enviado pelo cliente.
func handleRequestError(w http.ResponseWriter, r *http.Request, _ error) {
	writeProblem(w, r, http.StatusBadRequest, "The request body or parameters are invalid.")
}

// handleResponseError responde 500 com corpo genérico e deixa o erro só no log.
func handleResponseError(log *slog.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		log.ErrorContext(r.Context(), "request_failed",
			slog.String("method", r.Method),
			slog.String("route", r.Pattern),
			slog.Any("error", err),
		)
		writeProblem(w, r, http.StatusInternalServerError, "")
	}
}

// ProblemFallback troca por problem+json os 404 e 405 que o http.ServeMux escreve em
// texto puro. Respostas que já estão em problem+json passam sem mudança.
func ProblemFallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&problemFallbackWriter{ResponseWriter: w, request: r}, r)
	})
}

type problemFallbackWriter struct {
	http.ResponseWriter
	request  *http.Request
	started  bool // a resposta já começou: não dá mais para trocar o corpo
	replaced bool // o problem+json já foi escrito; o corpo original é descartado
}

func (w *problemFallbackWriter) WriteHeader(status int) {
	if w.replaced {
		return
	}

	replaceable := !w.started && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed)
	if !replaceable || strings.HasPrefix(w.Header().Get("Content-Type"), contentTypeProblem) {
		// Os status 1xx são informativos: a resposta final ainda vem.
		w.started = w.started || status >= http.StatusOK
		w.ResponseWriter.WriteHeader(status)
		return
	}

	w.replaced = true
	writeProblem(w.ResponseWriter, w.request, status, "")
}

func (w *problemFallbackWriter) Write(body []byte) (int, error) {
	if w.replaced {
		return len(body), nil
	}
	w.started = true

	return w.ResponseWriter.Write(body)
}

// Unwrap deixa o http.ResponseController alcançar o ResponseWriter original.
func (w *problemFallbackWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
