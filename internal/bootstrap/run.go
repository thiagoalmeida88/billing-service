// Package bootstrap monta as dependências do serviço e o executa.
package bootstrap

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/primary/httpapi"
	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
	"github.com/thiagoalmeida88/billing-service/internal/platform/httpserver"
	"github.com/thiagoalmeida88/billing-service/internal/platform/logger"
)

// Run carrega a configuração e atende requisições até receber SIGTERM ou SIGINT.
//
// O segundo parâmetro são os argumentos da linha de comando, ainda sem uso: o
// subcomando migrate entra na task 7.0.
func Run(ctx context.Context, _ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logger.New(os.Stdout, cfg.LogLevel)

	ctx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	handler := httpapi.NewHandler(httpapi.NewServer(), httpapi.AuthConfig{
		Secret:  cfg.JWTSecret,
		Issuers: cfg.JWTIssuers,
		Now:     time.Now,
	}, log)
	srv := httpserver.New(cfg.HTTPAddr, handler)
	// Sem isto, os erros internos do net/http sairiam em texto, fora do padrão JSON.
	srv.ErrorLog = slog.NewLogLogger(log.Handler(), slog.LevelError)

	log.InfoContext(ctx, "starting", slog.String("addr", cfg.HTTPAddr))

	logged := make(chan struct{})
	cancelLog := context.AfterFunc(ctx, func() {
		defer close(logged)
		// Devolve o comportamento padrão dos sinais: um segundo Ctrl+C encerra na hora.
		stopSignals()
		log.Info("shutting_down", slog.Int64("timeout_ms", cfg.ShutdownTimeout.Milliseconds()))
	})

	err = httpserver.Run(ctx, srv, cfg.ShutdownTimeout)

	// Se o encerramento começou, espera o registro dele, para a ordem do log não variar.
	if !cancelLog() {
		<-logged
	}
	if err != nil {
		return err
	}
	log.Info("stopped")

	return nil
}
