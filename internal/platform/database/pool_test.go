package database_test

import (
	neturl "net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
)

func TestNewPool(t *testing.T) {
	t.Parallel()

	t.Run("RF-01 does not connect when created", func(t *testing.T) {
		t.Parallel()

		pool, err := database.NewPool(t.Context(), "postgres://billing@127.0.0.1:1/billing")
		require.NoError(t, err)
		t.Cleanup(pool.Close)

		assert.Zero(t, pool.Stat().NewConnsCount())
		assert.Equal(t, 5*time.Second, pool.Config().ConnConfig.ConnectTimeout)
	})

	t.Run("keeps the connect timeout from the URL", func(t *testing.T) {
		t.Parallel()

		pool, err := database.NewPool(t.Context(), "postgres://billing@127.0.0.1:1/billing?connect_timeout=2")
		require.NoError(t, err)
		t.Cleanup(pool.Close)

		assert.Equal(t, 2*time.Second, pool.Config().ConnConfig.ConnectTimeout)
	})

	leaked := "hunter2"
	for name, url := range map[string]string{
		"invalid port":         "postgres://billing:" + leaked + "@127.0.0.1:port/billing",
		"invalid pool setting": "postgres://billing:" + leaked + "@127.0.0.1/billing?pool_max_conns=many",
		"broken escape":        "postgres://billing:" + leaked + "%zz@127.0.0.1/billing",
		"key value format":     "host=127.0.0.1 password = " + leaked + " port=port",
		"not a URL":            leaked,
		"@ in the password":    "postgres://billing:P@" + leaked + "@127.0.0.1:1/billing",
		"/ in the password":    "postgres://billing:/" + leaked + "@127.0.0.1:1/billing",
		"digits and /":         "postgresql://billing:2024/" + leaked + "@127.0.0.1:1/billing",
		"quoted URL":           `"postgres://billing:` + leaked + `@127.0.0.1:1/billing?sslmode=disable"`,
		"leading space":        " postgres://billing:" + leaked + "@127.0.0.1:1/billing?sslmode=disable",
		"another scheme":       "jdbc:postgresql://billing:" + leaked + "@127.0.0.1:1/billing?sslmode=disable",
		"/ and @":              "postgres://billing:2024/ab@" + leaked + "@127.0.0.1:1/billing",
	} {
		t.Run("RF-05 RNF-04 error does not show the URL: "+name, func(t *testing.T) {
			t.Parallel()

			_, err := database.NewPool(t.Context(), url)

			require.ErrorIs(t, err, database.ErrInvalidURL)
			assert.ErrorContains(t, err, "DATABASE_URL")
			assert.NotContains(t, err.Error(), leaked)
		})
	}
}

// Esses caracteres têm de chegar intactos à senha, sem deslocar as partes da URL.
func TestNewPoolPassword(t *testing.T) {
	t.Parallel()

	special := "P@ss://w"
	for name, url := range map[string]string{
		"RF-05 encoded":          "postgres://billing:" + neturl.QueryEscape(special) + "@127.0.0.1:1/billing",
		"RF-05 key value format": "host=127.0.0.1 port=1 user=billing dbname=billing password=" + special,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			pool, err := database.NewPool(t.Context(), url)
			require.NoError(t, err)
			t.Cleanup(pool.Close)

			got := pool.Config().ConnConfig
			assert.Equal(t, special, got.Password)
			assert.Equal(t, "127.0.0.1", got.Host)
			assert.Equal(t, "billing", got.Database)
		})
	}
}

type fakePool struct{ release chan struct{} }

func (p fakePool) Close() { <-p.release }

func TestClose(t *testing.T) {
	t.Parallel()

	t.Run("RNF-06 waits for the pool to close", func(t *testing.T) {
		t.Parallel()

		release := make(chan struct{})
		close(release)

		assert.True(t, database.Close(fakePool{release}, 10*time.Second))
	})

	t.Run("RNF-06 gives up when a connection stays in use", func(t *testing.T) {
		t.Parallel()

		release := make(chan struct{})
		t.Cleanup(func() { close(release) })

		assert.False(t, database.Close(fakePool{release}, 10*time.Millisecond))
	})
}
