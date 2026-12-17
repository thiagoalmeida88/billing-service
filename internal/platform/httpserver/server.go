// Package httpserver executa o servidor HTTP e o encerra com graceful shutdown.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	// writeTimeout fica abaixo do que o servidor tem para encerrar no padrão (18 s: os 20 s
	// do SHUTDOWN_TIMEOUT menos o décimo do banco), para que uma requisição em andamento
	// termine antes de ser cortada.
	writeTimeout = 15 * time.Second
	idleTimeout  = 60 * time.Second
)

// New cria o servidor com prazos que impedem um cliente lento de prender conexões.
func New(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		// Sem isto, o net/http responde sozinho ao "OPTIONS *", sem autenticação nem log.
		DisableGeneralOptionsHandler: true,
	}
}

// Run atende requisições até ctx terminar. Depois, para de aceitar conexões e espera
// as requisições em andamento por até shutdownTimeout. Se o prazo estourar, corta as
// conexões que restarem e devolve o erro.
func Run(ctx context.Context, srv *http.Server, shutdownTimeout time.Duration) error {
	// Com espaço para um valor, a goroutine termina mesmo que ninguém leia o resultado.
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()

	select {
	case err := <-serveErr:
		return ignoreClosed(err)
	case <-ctx.Done():
	}

	// ctx já terminou; o prazo do encerramento precisa de um contexto que ainda vale.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		// Shutdown desiste no prazo, mas não corta as conexões: isso é papel do Close.
		return fmt.Errorf("graceful shutdown: %w", errors.Join(err, srv.Close()))
	}

	return ignoreClosed(<-serveErr)
}

// ignoreClosed trata http.ErrServerClosed como sucesso: é o retorno normal após o encerramento.
func ignoreClosed(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}

	return fmt.Errorf("serve http: %w", err)
}
