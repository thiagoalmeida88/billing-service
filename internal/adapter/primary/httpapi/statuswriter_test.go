package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noFlush esconde o Flush do httptest.ResponseRecorder.
type noFlush struct{ http.ResponseWriter }

// brokenFlush simula um cliente que caiu: o flush envia o 200 e falha na conexão.
type brokenFlush struct{ http.ResponseWriter }

func (brokenFlush) FlushError() error { return errors.New("broken pipe") }

func TestStatusWriter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		send func(w http.ResponseWriter)
		want int
	}{
		{name: "starts with zero", send: func(http.ResponseWriter) {}, want: 0},
		{name: "keeps the first final status", send: func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusConflict)
			w.WriteHeader(http.StatusNotFound)
		}, want: http.StatusConflict},
		{name: "write implies 200", send: func(w http.ResponseWriter) { _, _ = w.Write([]byte("x")) }, want: http.StatusOK},
		{name: "flush implies 200", send: func(w http.ResponseWriter) { _ = http.NewResponseController(w).Flush() }, want: http.StatusOK},
		{name: "informational status does not start the response", send: func(w http.ResponseWriter) { w.WriteHeader(http.StatusEarlyHints) }, want: 0},
		{name: "101 is final", send: func(w http.ResponseWriter) { w.WriteHeader(http.StatusSwitchingProtocols) }, want: http.StatusSwitchingProtocols},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			w := &statusWriter{ResponseWriter: httptest.NewRecorder()}

			tc.send(w)

			assert.Equal(t, tc.want, w.status)
		})
	}

	t.Run("flush that fails on the connection still starts the response", func(t *testing.T) {
		t.Parallel()

		w := &statusWriter{ResponseWriter: brokenFlush{httptest.NewRecorder()}}

		require.Error(t, http.NewResponseController(w).Flush())
		assert.Equal(t, http.StatusOK, w.status)
	})

	t.Run("invalid status does not start the response", func(t *testing.T) {
		t.Parallel()

		w := &statusWriter{ResponseWriter: httptest.NewRecorder()}

		require.Panics(t, func() { w.WriteHeader(1000) })
		assert.Zero(t, w.status)
	})

	t.Run("unsupported flush does not start the response", func(t *testing.T) {
		t.Parallel()

		w := &statusWriter{ResponseWriter: noFlush{httptest.NewRecorder()}}

		require.ErrorIs(t, http.NewResponseController(w).Flush(), http.ErrNotSupported)
		assert.Zero(t, w.status)
	})
}
