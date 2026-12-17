package database_test

import (
	"net"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
)

func oneMigration() fstest.MapFS {
	return fstest.MapFS{
		"migrations/000001_a.up.sql":   {Data: []byte("CREATE TABLE a (id int);")},
		"migrations/000001_a.down.sql": {Data: []byte("DROP TABLE a;")},
	}
}

func TestNewMigratorErrors(t *testing.T) {
	t.Parallel()

	leaked := "hunter2"
	tests := []struct {
		name    string
		url     string
		wantErr error
		wantMsg string
	}{
		// Chegar a tentar a conexão prova que o formato foi aceito.
		{name: "RF-07 accepts postgres://", url: "postgres://billing:" + leaked + "@127.0.0.1:1/billing", wantMsg: "connection refused"},
		{name: "RF-07 accepts postgresql://", url: "postgresql://billing:" + leaked + "@127.0.0.1:1/billing", wantMsg: "connection refused"},
		{name: "RF-07 accepts the key value format", url: "host=127.0.0.1 port=1 user=billing password=" + leaked, wantMsg: "connection refused"},
		{name: "RF-07 rejects another scheme", url: "mysql://billing:" + leaked + "@127.0.0.1:1/billing", wantErr: database.ErrInvalidURL},
		{name: "RF-07 rejects an invalid port", url: "postgres://billing:" + leaked + "@127.0.0.1:port/billing", wantErr: database.ErrInvalidURL},
		{name: "RF-07 rejects @ in the password", url: "postgres://billing:P@" + leaked + "@127.0.0.1:1/billing", wantErr: database.ErrInvalidURL, wantMsg: "%40"},
		{name: "RF-07 rejects / in the password", url: "postgres://billing:2024/" + leaked + "@127.0.0.1:1/billing", wantErr: database.ErrInvalidURL, wantMsg: "%2F"},
		{name: "RF-07 rejects a broken escape", url: "postgres://billing:" + leaked + "%zz@127.0.0.1:1/billing", wantErr: database.ErrInvalidURL},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := database.NewMigrator(oneMigration(), tc.url)

			require.Error(t, err)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
			assert.ErrorContains(t, err, tc.wantMsg)
			assert.NotContains(t, err.Error(), leaked, "RNF-04")
		})
	}

	// Aceita a conexão e fica em silêncio.
	var lc net.ListenConfig
	silent, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = silent.Close() })

	for name, tc := range map[string]struct {
		query string
		limit time.Duration
	}{
		"RF-07 gives up on a database that never answers": {limit: 15 * time.Second},
		"RF-07 respects the timeout from the URL":         {query: "&connect_timeout=1", limit: 4 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			// Sem t.Parallel: o listener fecha quando o teste de fora termina.
			result := make(chan error, 1)
			go func() {
				_, err := database.NewMigrator(oneMigration(), "postgres://billing@"+silent.Addr().String()+"/billing?sslmode=disable"+tc.query)
				result <- err
			}()

			select {
			case err := <-result:
				require.ErrorContains(t, err, "connect to the database")
			case <-time.After(tc.limit):
				require.FailNow(t, "the connection took too long")
			}
		})
	}

	t.Run("RF-07 rejects a file system without migrations", func(t *testing.T) {
		t.Parallel()

		_, err := database.NewMigrator(fstest.MapFS{}, "postgres://billing@127.0.0.1:1/billing")

		require.ErrorContains(t, err, "read migrations")
	})
}
