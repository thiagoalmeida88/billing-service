//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thiagoalmeida88/billing-service/internal/adapter/secondary/postgres"
)

func TestPingerCheck(t *testing.T) {
	t.Parallel()

	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine",
		tcpostgres.WithPassword("hunter2"), tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)

	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)
	pool, err := pgxpool.New(t.Context(), url)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	pinger := postgres.NewPinger(pool)
	assert.Equal(t, "postgres", pinger.Name())

	check := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		return pinger.Check(ctx)
	}

	// Em sequência, porque o segundo passo derruba o banco do primeiro.
	require.NoError(t, check(), "RF-02 the database is up")

	require.NoError(t, container.Stop(t.Context(), nil))

	err = check()
	require.Error(t, err, "RF-02 the database is down")
	assert.NotContains(t, err.Error(), "hunter2", "RNF-04 the error goes to the log")
}
