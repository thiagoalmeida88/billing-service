//go:build integration

package bootstrap_test

import (
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thiagoalmeida88/billing-service/db"
	"github.com/thiagoalmeida88/billing-service/internal/bootstrap"
	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
)

func TestRunWithDatabase(t *testing.T) {
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	databaseURL, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)

	// Com folga no prazo, para a primeira conexão não falhar numa máquina de CI lenta.
	addr, stop, result := startRun(t, map[string]string{"DATABASE_URL": databaseURL, "READINESS_TIMEOUT": "5s"})

	assert.Equal(t, http.StatusOK, getStatus(t, addr, "/v1/ready"), "RF-02 the database is up")

	require.NoError(t, container.Stop(t.Context(), nil))

	assert.Equal(t, http.StatusServiceUnavailable, getStatus(t, addr, "/v1/ready"), "RF-02 the database went down")
	assert.Equal(t, http.StatusOK, getStatus(t, addr, "/v1/health"), "RF-01 health does not depend on the database")

	stop()
	requireStopped(t, result)
}

// Com as migrações de verdade do projeto, que têm de aplicar e desfazer.
func TestRunMigrate(t *testing.T) {
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	databaseURL, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("JWT_SECRET", "")

	m, err := database.NewMigrator(db.Migrations, databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, m.Close()) })

	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "up"}), "RF-07 applies the schema without the JWT secret")
	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "up"}), "RF-07 nothing to apply is not an error")
	version, dirty, err := m.Version()
	require.NoError(t, err)
	assert.Equal(t, uint(2), version)
	assert.False(t, dirty)
	budgetTables := []string{"budgets", "budget_items", "canceled_service_orders"}
	for _, table := range budgetTables {
		assert.True(t, tableExists(t, databaseURL, table), "spec 002 RF-02 creates %s", table)
	}

	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "down"}), "RF-07 undoes the last version")
	version, _, err = m.Version()
	require.NoError(t, err)
	assert.Equal(t, uint(1), version)
	for _, table := range budgetTables {
		assert.False(t, tableExists(t, databaseURL, table), "spec 002 RF-02 the down drops %s", table)
	}

	require.NoError(t, bootstrap.Run(t.Context(), []string{"migrate", "down"}))
	_, _, err = m.Version()
	require.ErrorIs(t, err, database.ErrNoVersion)

	// Uma migração quebrada deixa o banco dirty, e o comando tem de falhar.
	broken, err := database.NewMigrator(fstest.MapFS{
		"migrations/000001_broken.up.sql": {Data: []byte("SELECT broken;")},
	}, databaseURL)
	require.NoError(t, err)
	require.Error(t, broken.Up())
	require.NoError(t, broken.Close())

	for _, direction := range []string{"up", "down"} {
		err := bootstrap.Run(t.Context(), []string{"migrate", direction})
		require.ErrorContains(t, err, "Dirty database version 1", "RF-07 migrate %s must report the failure", direction)
	}
}

func tableExists(t *testing.T, url, table string) bool {
	t.Helper()

	conn, err := pgx.Connect(t.Context(), url)
	require.NoError(t, err)
	defer func() { assert.NoError(t, conn.Close(t.Context())) }()

	var exists bool
	require.NoError(t, conn.QueryRow(t.Context(), "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))

	return exists
}
