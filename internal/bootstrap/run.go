// Package bootstrap monta as dependências do serviço e o executa.
package bootstrap

import (
	"context"
	"log/slog"
	"os"

	"github.com/thiagoalmeida88/billing-service/internal/platform/config"
	"github.com/thiagoalmeida88/billing-service/internal/platform/logger"
)

// Run carrega a configuração e inicia o serviço.
//
// O segundo parâmetro são os argumentos da linha de comando, ainda sem uso: o
// subcomando migrate entra na task 7.0.
func Run(ctx context.Context, _ []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logger.New(os.Stdout, cfg.LogLevel)
	log.InfoContext(ctx, "starting", slog.String("addr", cfg.HTTPAddr))

	return nil
}
