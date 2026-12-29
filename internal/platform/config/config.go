// Package config lê e valida a configuração do serviço a partir das variáveis de ambiente.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/caarlos0/env/v11"
)

const (
	// minJWTSecretLength é o mesmo mínimo exigido pela Lambda que assina os tokens.
	minJWTSecretLength = 32
	// maxShutdownTimeout deixa folga antes dos 30 s em que o Kubernetes mata o processo (RNF-06).
	maxShutdownTimeout = 25 * time.Second
	// Limites da validade do orçamento (RF-06): menos de um minuto não dá tempo de o
	// cliente responder, e mais de uma semana segura a OS demais.
	minBudgetValidity = time.Minute
	maxBudgetValidity = 168 * time.Hour
	// Limites da validade do Pix: o mínimo é o da documentação do Mercado Pago.
	minPixExpiration = 30 * time.Minute
	maxPixExpiration = 24 * time.Hour
	// maxRefundAttempts é o teto das tentativas de estorno (RF-07).
	maxRefundAttempts = 50
)

// Valores de PAYMENT_GATEWAY.
const (
	// GatewayFake é o simulador, que dispensa o Mercado Pago (RF-08).
	GatewayFake        = "fake"
	GatewayMercadoPago = "mercadopago"
)

const (
	envJWTSecret        = "JWT_SECRET"
	envJWTIssuers       = "JWT_ISSUERS"
	envLogLevel         = "LOG_LEVEL"
	envReadinessTimeout = "READINESS_TIMEOUT"
	envShutdownTimeout  = "SHUTDOWN_TIMEOUT"
	envBudgetValidity   = "BUDGET_VALIDITY"
	envPaymentGateway   = "PAYMENT_GATEWAY"
	envPixExpiration    = "MP_PIX_EXPIRATION"
	envMPAccessToken    = "MP_ACCESS_TOKEN"
	envMPWebhookSecret  = "MP_WEBHOOK_SECRET" //nolint:gosec // é o nome da variável, não o valor
	envRefundAttempts   = "REFUND_MAX_ATTEMPTS"
)

// Config guarda a configuração do serviço. DatabaseURL, JWTSecret, MPAccessToken e
// MPWebhookSecret são segredos: nunca vão para o log.
type Config struct {
	DatabaseURL      string        `env:"DATABASE_URL,required,notEmpty"`
	JWTSecret        string        `env:"JWT_SECRET,required,notEmpty"`
	JWTIssuers       []string      `env:"JWT_ISSUERS" envDefault:"techchallenge-auth-lambda,techchallenge-app"`
	HTTPAddr         string        `env:"HTTP_ADDR" envDefault:":8080"`
	LogLevel         slog.Level    `env:"LOG_LEVEL" envDefault:"info"`
	ReadinessTimeout time.Duration `env:"READINESS_TIMEOUT" envDefault:"500ms"`
	ShutdownTimeout  time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"20s"`
	BudgetValidity   time.Duration `env:"BUDGET_VALIDITY" envDefault:"48h"`
	// DevRoutesEnabled liga as rotas /v1/dev/*, que fazem o papel dos eventos do OS
	// Service. Desligado por padrão: em produção, essas rotas não existem.
	DevRoutesEnabled bool `env:"DEV_ROUTES_ENABLED" envDefault:"false"`
	// PaymentGateway não tem padrão de propósito: esquecer a variável não pode fazer a
	// produção cobrar de mentira.
	PaymentGateway string        `env:"PAYMENT_GATEWAY,required,notEmpty"`
	PixExpiration  time.Duration `env:"MP_PIX_EXPIRATION" envDefault:"30m"`
	// Os dois segredos do Mercado Pago só são exigidos com ele ligado.
	MPAccessToken   string `env:"MP_ACCESS_TOKEN"`
	MPWebhookSecret string `env:"MP_WEBHOOK_SECRET"`
	// MPSandboxAutoApprove faz o sandbox aprovar o Pix sozinho. Nunca em produção.
	MPSandboxAutoApprove bool `env:"MP_SANDBOX_AUTO_APPROVE" envDefault:"false"`
	RefundMaxAttempts    int  `env:"REFUND_MAX_ATTEMPTS" envDefault:"10"`
}

// problem liga um erro à variável que o causou.
type problem struct {
	variable string
	err      error
}

// Load lê a configuração do ambiente. O erro cita de uma vez todas as variáveis
// ausentes ou inválidas, sem mostrar o valor dos segredos.
func Load() (Config, error) {
	cfg, err := env.ParseAs[Config]()

	var aggregate env.AggregateError
	if err != nil && !errors.As(err, &aggregate) {
		return Config{}, fmt.Errorf("load config: %w", err)
	}

	cfg.JWTIssuers = cleanList(cfg.JWTIssuers)
	// A biblioteca troca a variável vazia pelo padrão. Numa lista de segurança, isso
	// aceitaria emissores que o operador tentou remover; por isso vazio conta como vazio.
	if value, set := os.LookupEnv(envJWTIssuers); set && value == "" {
		cfg.JWTIssuers = nil
	}

	if err := joinProblems(parseProblems[Config](aggregate), cfg.validate()); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// Seed é o que o subcomando seed usa: o banco e a validade do orçamento, sem o segredo do JWT.
type Seed struct {
	DatabaseURL    string        `env:"DATABASE_URL,required,notEmpty"`
	BudgetValidity time.Duration `env:"BUDGET_VALIDITY" envDefault:"48h"`
}

// LoadSeed lê a configuração do seed, com as mesmas regras do Load para as duas variáveis.
func LoadSeed() (Seed, error) {
	cfg, err := env.ParseAs[Seed]()

	var aggregate env.AggregateError
	if err != nil && !errors.As(err, &aggregate) {
		return Seed{}, fmt.Errorf("load config: %w", err)
	}

	var problems []problem
	if p, ok := budgetValidityProblem(cfg.BudgetValidity); !ok {
		problems = append(problems, p)
	}
	if err := joinProblems(parseProblems[Seed](aggregate), problems); err != nil {
		return Seed{}, err
	}

	return cfg, nil
}

// joinProblems une os erros de leitura e os de validação num só, citando cada variável uma vez.
func joinProblems(parsed, invalid []problem) error {
	problems := parsed
	for _, p := range invalid {
		// Quem já falhou na leitura ficou com o valor zero: validar de novo só repetiria o erro.
		if !slices.ContainsFunc(problems, func(q problem) bool { return q.variable == p.variable }) {
			problems = append(problems, p)
		}
	}
	if len(problems) == 0 {
		return nil
	}

	errs := make([]error, 0, len(problems))
	for _, p := range problems {
		errs = append(errs, p.err)
	}

	return fmt.Errorf("load config: %w", errors.Join(errs...))
}

// LoadDatabaseURL lê só o que a migração usa, para quem a executa não precisar receber o
// segredo do JWT.
func LoadDatabaseURL() (string, error) {
	cfg, err := env.ParseAs[struct {
		DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`
	}]()
	if err != nil {
		return "", fmt.Errorf("load config: %w", err)
	}

	return cfg.DatabaseURL, nil
}

func (c Config) validate() []problem {
	var problems []problem
	report := func(variable, format string, args ...any) {
		problems = append(problems, problem{
			variable: variable,
			err:      fmt.Errorf(variable+" "+format, args...),
		})
	}

	if utf8.RuneCountInString(c.JWTSecret) < minJWTSecretLength {
		report(envJWTSecret, "must have at least %d characters", minJWTSecretLength)
	}
	if len(c.JWTIssuers) == 0 {
		report(envJWTIssuers, "must have at least one issuer")
	}

	// slog.Level também aceita valores como "info+2", que não fazem parte do contrato.
	levels := []slog.Level{slog.LevelDebug, slog.LevelInfo, slog.LevelWarn, slog.LevelError}
	if !slices.Contains(levels, c.LogLevel) {
		report(envLogLevel, "must be one of debug, info, warn, error")
	}

	if c.ReadinessTimeout <= 0 {
		report(envReadinessTimeout, "must be greater than zero")
	}
	if c.ShutdownTimeout <= 0 || c.ShutdownTimeout > maxShutdownTimeout {
		report(envShutdownTimeout, "must be greater than zero and at most %s", maxShutdownTimeout)
	}
	if p, ok := budgetValidityProblem(c.BudgetValidity); !ok {
		problems = append(problems, p)
	}

	switch c.PaymentGateway {
	case GatewayFake:
	case GatewayMercadoPago:
		if strings.TrimSpace(c.MPAccessToken) == "" {
			report(envMPAccessToken, "is required with %s", GatewayMercadoPago)
		}
		if strings.TrimSpace(c.MPWebhookSecret) == "" {
			report(envMPWebhookSecret, "is required with %s", GatewayMercadoPago)
		}
	default:
		report(envPaymentGateway, "must be %s or %s", GatewayMercadoPago, GatewayFake)
	}
	if c.RefundMaxAttempts < 1 || c.RefundMaxAttempts > maxRefundAttempts {
		report(envRefundAttempts, "must be between 1 and %d", maxRefundAttempts)
	}
	if c.PixExpiration < minPixExpiration || c.PixExpiration > maxPixExpiration {
		report(envPixExpiration, "must be between %s and %s", minPixExpiration, maxPixExpiration)
	}

	return problems
}

// budgetValidityProblem confere os limites da validade do orçamento (RF-06).
func budgetValidityProblem(validity time.Duration) (problem, bool) {
	if validity >= minBudgetValidity && validity <= maxBudgetValidity {
		return problem{}, true
	}

	return problem{
		variable: envBudgetValidity,
		err: fmt.Errorf("%s must be between %s and %s", envBudgetValidity, minBudgetValidity,
			maxBudgetValidity),
	}, false
}

// parseProblems identifica a variável de cada erro de leitura de T. Nos erros de conversão,
// a biblioteca cita o campo da struct, e o operador só conhece o nome da variável.
func parseProblems[T any](aggregate env.AggregateError) []problem {
	problems := make([]problem, 0, len(aggregate.Errors))
	for _, err := range aggregate.Errors {
		p := problem{err: err}

		var (
			notSet   env.VarIsNotSetError
			empty    env.EmptyVarError
			parseErr env.ParseError
		)
		switch {
		case errors.As(err, &notSet):
			p.variable = notSet.Key
		case errors.As(err, &empty):
			p.variable = empty.Key
		case errors.As(err, &parseErr):
			p.variable = variableName[T](parseErr.Name)
			p.err = fmt.Errorf("environment variable %q is invalid: %w", p.variable, parseErr.Err)
		}
		problems = append(problems, p)
	}

	return problems
}

func variableName[T any](field string) string {
	f, ok := reflect.TypeFor[T]().FieldByName(field)
	if !ok {
		return field
	}
	name, _, _ := strings.Cut(f.Tag.Get("env"), ",")

	return name
}

func cleanList(items []string) []string {
	cleaned := make([]string, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			cleaned = append(cleaned, item)
		}
	}

	return cleaned
}
