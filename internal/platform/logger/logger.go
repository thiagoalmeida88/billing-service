// Package logger cria o logger estruturado do serviço.
package logger

import (
	"io"
	"log/slog"
)

// New devolve um logger que escreve em w um objeto JSON por linha e descarta o que está abaixo de level.
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))
}
