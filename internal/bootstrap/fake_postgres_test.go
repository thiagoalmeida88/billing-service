package bootstrap_test

import (
	"encoding/binary"
	"io"
	"net"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakePostgres fala o mínimo do protocolo do Postgres para aceitar a conexão e responder ao
// ping. Depois de responder a pings consultas, congela: não responde a mais nada, nem fecha a
// conexão quando o cliente se despede. Um contêiner não deixa controlar isso com precisão.
type fakePostgres struct {
	ln         net.Listener
	pings      atomic.Int32
	terminated chan struct{}
}

func newFakePostgres(t *testing.T, pings int32) *fakePostgres {
	t.Helper()

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	db := &fakePostgres{ln: ln, terminated: make(chan struct{}, 8)}
	db.pings.Store(pings)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go db.serve(conn)
		}
	}()

	return db
}

func (db *fakePostgres) url() string {
	return "postgres://billing@" + db.ln.Addr().String() + "/billing?sslmode=disable"
}

func (db *fakePostgres) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	const (
		authenticationOK = "R\x00\x00\x00\x08\x00\x00\x00\x00"
		emptyQuery       = "I\x00\x00\x00\x04"
		readyForQuery    = "Z\x00\x00\x00\x05I"
		queryError       = "E\x00\x00\x00\x19SERROR\x00C42P01\x00Mfake\x00\x00"
	)

	// A mensagem inicial é a única sem o byte do tipo.
	if !skipBody(conn) {
		return
	}
	if _, err := io.WriteString(conn, authenticationOK+readyForQuery); err != nil {
		return
	}

	kind := make([]byte, 1)
	for {
		if _, err := io.ReadFull(conn, kind); err != nil || !skipBody(conn) {
			return
		}
		switch {
		case kind[0] == 'X': // Terminate
			db.terminated <- struct{}{}
			return
		// A rotina de conferência usa o protocolo estendido: recebe erro, sem gastar um ping.
		case kind[0] == 'P': // Parse
			if _, err := io.WriteString(conn, queryError); err != nil {
				return
			}
		case kind[0] == 'S': // Sync
			if _, err := io.WriteString(conn, readyForQuery); err != nil {
				return
			}
		case kind[0] != 'Q': // o resto do pedido que já falhou
		case db.pings.Add(-1) >= 0:
			if _, err := io.WriteString(conn, emptyQuery+readyForQuery); err != nil {
				return
			}
		default:
			_, _ = io.Copy(io.Discard, conn)
			return
		}
	}
}

// skipBody lê o tamanho da mensagem, que inclui os 4 bytes dele mesmo, e descarta o corpo.
func skipBody(r io.Reader) bool {
	var size uint32
	if err := binary.Read(r, binary.BigEndian, &size); err != nil || size < 4 {
		return false
	}
	_, err := io.CopyN(io.Discard, r, int64(size-4))

	return err == nil
}
