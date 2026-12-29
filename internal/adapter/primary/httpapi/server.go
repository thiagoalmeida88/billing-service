package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/thiagoalmeida88/billing-service/internal/port"
)

const statusOK = "ok"

// Server responde às rotas do contrato em api/openapi.yaml.
type Server struct {
	readiness port.ReadinessChecker
	budgets   port.BudgetQueries
	decisions port.BudgetDecisions
	events    port.ServiceOrderEvents
	payments  port.PaymentCases
	log       *slog.Logger

	notifications port.PaymentNotifications
	webhook       SignatureVerifier
	simulator     PaymentSimulator
}

var _ StrictServerInterface = (*Server)(nil)

// ServerDeps são as portas que o Server chama.
type ServerDeps struct {
	Readiness port.ReadinessChecker
	Budgets   port.BudgetQueries
	Decisions port.BudgetDecisions
	Events    port.ServiceOrderEvents
	Payments  port.PaymentCases
	Log       *slog.Logger
	// Notifications e Webhook recebem os avisos do Mercado Pago. Sem Webhook, a rota responde 404.
	Notifications port.PaymentNotifications
	Webhook       SignatureVerifier
	// Simulator só existe com o simulador do Mercado Pago. Sem ele, a rota responde 404.
	Simulator PaymentSimulator
}

// NewServer cria o Server.
func NewServer(d ServerDeps) *Server {
	return &Server{
		readiness: d.Readiness, budgets: d.Budgets, decisions: d.Decisions, events: d.Events, payments: d.Payments, log: d.Log,
		notifications: d.Notifications, webhook: d.Webhook, simulator: d.Simulator,
	}
}

// GetHealth é a liveness probe: não consulta nenhuma dependência, para que uma falha
// do banco não faça o Kubernetes reiniciar um processo saudável.
func (s *Server) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	return GetHealth200JSONResponse{Status: statusOK}, nil
}

// GetReady é a readiness probe: com 503, o Kubernetes para de mandar tráfego, mas não
// reinicia o processo.
func (s *Server) GetReady(ctx context.Context, _ GetReadyRequestObject) (GetReadyResponseObject, error) {
	if err := s.readiness.Ready(ctx); err != nil {
		s.logNotReady(ctx, err)

		return GetReady503ApplicationProblemPlusJSONResponse{
			ServiceUnavailableApplicationProblemPlusJSONResponse(newProblem(http.StatusServiceUnavailable, readyPath)),
		}, nil
	}

	return GetReady200JSONResponse{Status: statusOK}, nil
}

// logNotReady registra uma linha por sonda que falhou.
func (s *Server) logNotReady(ctx context.Context, err error) {
	failures := []error{err}
	//nolint:errorlint // só o nível de fora: um errors.Join dentro de uma sonda é uma falha só.
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		failures = joined.Unwrap()
	}

	for _, failure := range failures {
		var probe string
		var probeErr *port.ProbeError
		if errors.As(failure, &probeErr) {
			probe, failure = probeErr.Probe, probeErr.Err
		}
		s.log.WarnContext(ctx, "not_ready",
			slog.String("request_id", requestIDFrom(ctx)),
			slog.String("probe", probe),
			slog.Any("error", failure),
		)
	}
}

// NewHandler monta as rotas do contrato sobre ssi, com todos os erros em problem+json, e
// as envolve nos middlewares. O primeiro da cadeia é o mais externo. devRoutes liga as
// rotas /v1/dev/*.
func NewHandler(ssi StrictServerInterface, auth AuthConfig, devRoutes bool, log *slog.Logger) http.Handler {
	strict := NewStrictHandlerWithOptions(ssi, nil, strictOptions(log))

	routes := ProblemFallback(HandlerWithOptions(strict, routeOptions()))

	return LimitBody(RequestID(AccessLog(log)(Recover(log)(Authenticate(auth)(DevRoutes(devRoutes)(routes))))))
}

// O código gerado tem três pontos de erro, divididos entre strictOptions e routeOptions.
// O padrão de todos é texto puro com a mensagem interna, por isso os três são trocados.

// strictOptions trata o corpo inválido (400) ou grande demais (413) e o erro do handler (500).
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
