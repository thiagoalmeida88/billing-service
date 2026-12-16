package httpapi

import (
	"context"
	"log/slog"
	"net/http"
)

// Server responde às rotas do contrato em api/openapi.yaml.
type Server struct{}

var _ StrictServerInterface = (*Server)(nil)

// NewServer cria o Server.
func NewServer() *Server {
	return &Server{}
}

// GetHealth é a liveness probe: não consulta nenhuma dependência, para que uma falha
// do banco não faça o Kubernetes reiniciar um processo saudável.
func (s *Server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{Status: "ok"}, nil
}

// NewHandler monta as rotas do contrato sobre ssi, com todos os erros em problem+json, e
// as envolve nos middlewares. O primeiro da cadeia é o mais externo.
func NewHandler(ssi StrictServerInterface, auth AuthConfig, log *slog.Logger) http.Handler {
	strict := NewStrictHandlerWithOptions(ssi, nil, strictOptions(log))

	routes := ProblemFallback(HandlerWithOptions(strict, routeOptions()))

	return RequestID(AccessLog(log)(Recover(log)(Authenticate(auth)(routes))))
}

// O código gerado tem três pontos de erro, divididos entre strictOptions e routeOptions.
// O padrão de todos é texto puro com a mensagem interna, por isso os três são trocados.

// strictOptions trata o corpo inválido (400) e o erro do handler (500).
func strictOptions(log *slog.Logger) StrictHTTPServerOptions {
	return StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  handleRequestError,
		ResponseErrorHandlerFunc: handleResponseError(log),
	}
}

// routeOptions trata o parâmetro inválido (400).
func routeOptions() StdHTTPServerOptions {
	return StdHTTPServerOptions{
		BaseRouter:       http.NewServeMux(),
		ErrorHandlerFunc: handleRequestError,
	}
}
