package httpapi

import (
	"errors"
	"net/http"
)

// statusWriter guarda o status enviado ao cliente. Zero significa que a resposta ainda
// não começou, ou seja, que ainda dá para trocá-la.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	// Antes de guardar o status, porque o net/http gera um panic se ele for inválido, e
	// nesse caso nada foi enviado.
	w.ResponseWriter.WriteHeader(status)

	// Os status 1xx são informativos, menos o 101, que encerra a resposta HTTP.
	final := status >= http.StatusOK || status == http.StatusSwitchingProtocols
	if w.status == 0 && final {
		w.status = status
	}
}

func (w *statusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}

	return w.ResponseWriter.Write(body)
}

// FlushError existe porque o flush também envia o 200 implícito. É o método que o
// http.ResponseController procura.
func (w *statusWriter) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	// Um erro de conexão não desfaz o 200; só a falta de suporte significa que nada saiu.
	if !errors.Is(err, http.ErrNotSupported) && w.status == 0 {
		w.status = http.StatusOK
	}

	return err
}

// Unwrap deixa o http.ResponseController alcançar o ResponseWriter original.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
