package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
)

const (
	contentTypeProblem = "application/problem+json"
	problemTypeBlank   = "about:blank"
)

func newProblem(status int, instance string) Problem {
	return Problem{
		Type:     problemTypeBlank,
		Title:    http.StatusText(status),
		Status:   status,
		Instance: instance,
	}
}

// writeProblem responde com um erro no formato da RFC 9457. O detail vai para quem
// chamou: nunca deve trazer mensagem interna. Vazio, ele é omitido.
func writeProblem(w http.ResponseWriter, r *http.Request, status int, detail string) {
	writeTypedProblem(w, r, status, problemTypeBlank, detail)
}

// writeTypedProblem é o writeProblem com um tipo próprio no lugar de about:blank.
func writeTypedProblem(w http.ResponseWriter, r *http.Request, status int, problemType, detail string) {
	problem := newProblem(status, r.URL.EscapedPath())
	problem.Type = problemType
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

// handleRequestError responde 413 ao corpo acima do limite e 400 ao resto. O erro original
// não vai para a resposta nem para o log, porque a mensagem do código gerado repete o valor
// enviado pelo cliente.
func handleRequestError(w http.ResponseWriter, r *http.Request, err error) {
	if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeProblem(w, r, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("The request body must have at most %d bytes.", tooLarge.Limit))
		return
	}

	writeProblem(w, r, http.StatusBadRequest, "The request body or parameters are invalid.")
}

// handleResponseError converte o erro do handler. Um erro conhecido do domínio ou da porta
// segue o domainProblem, sem log; qualquer outro responde 500 com corpo genérico e fica só no log.
func handleResponseError(log *slog.Logger) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		if f, ok := domainProblem(err); ok {
			if f.status == http.StatusServiceUnavailable {
				w.Header().Set("Retry-After", retryAfterSeconds)
			}
			writeTypedProblem(w, r, f.status, f.problemType, f.detail)
			return
		}

		log.ErrorContext(r.Context(), "request_failed",
			slog.String("request_id", requestIDFrom(r.Context())),
			slog.String("method", logMethod(r)),
			slog.String("route", r.Pattern),
			slog.Any("error", err),
		)
		writeProblem(w, r, http.StatusInternalServerError, "")
	}
}

// ProblemFallback troca por problem+json os 404 e 405 que o http.ServeMux escreve em
// texto puro. Respostas que já estão em problem+json passam sem mudança. Deve envolver o
// mux diretamente, porque também lê a rota que ele gravou em r.Pattern.
func ProblemFallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Com defer, a rota chega ao log mesmo se o handler gerar um panic.
		defer recordRoute(r)

		next.ServeHTTP(&problemFallbackWriter{statusWriter: statusWriter{ResponseWriter: w}, request: r}, r)
	})
}

type problemFallbackWriter struct {
	statusWriter
	request  *http.Request
	replaced bool // o problem+json já foi escrito; o corpo original é descartado
}

func (w *problemFallbackWriter) WriteHeader(status int) {
	if w.replaced {
		return
	}

	replaceable := w.status == 0 && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed)
	if !replaceable || strings.HasPrefix(w.Header().Get("Content-Type"), contentTypeProblem) {
		w.statusWriter.WriteHeader(status)
		return
	}

	w.replaced = true
	writeProblem(&w.statusWriter, w.request, status, "")
}

func (w *problemFallbackWriter) Write(body []byte) (int, error) {
	if w.replaced {
		return len(body), nil
	}

	return w.statusWriter.Write(body)
}
