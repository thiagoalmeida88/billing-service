//go:build integration

package database_test

import (
	"net"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thiagoalmeida88/billing-service/internal/platform/database"
)

// emptyDatabase sobe um Postgres só para o teste e devolve a URL dele.
func emptyDatabase(t *testing.T) string {
	t.Helper()

	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine", tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)

	return url
}

func newMigrator(t *testing.T, fsys fstest.MapFS, url string) *database.Migrator {
	t.Helper()

	m, err := database.NewMigrator(fsys, url)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, m.Close()) })

	return m
}

func requireVersion(t *testing.T, m *database.Migrator, want uint, wantDirty bool) {
	t.Helper()

	version, dirty, err := m.Version()
	require.NoError(t, err)
	require.Equal(t, want, version)
	require.Equal(t, wantDirty, dirty)
}

func requireNoVersion(t *testing.T, m *database.Migrator) {
	t.Helper()

	_, _, err := m.Version()
	require.ErrorIs(t, err, database.ErrNoVersion)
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

func TestMigratorSteps(t *testing.T) {
	t.Parallel()

	url := emptyDatabase(t)
	fsys := oneMigration()
	fsys["migrations/000002_b.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE b (id int);")}
	fsys["migrations/000002_b.down.sql"] = &fstest.MapFile{Data: []byte("DROP TABLE b;")}
	m := newMigrator(t, fsys, url)

	requireNoVersion(t, m)
	require.NoError(t, m.Down(), "RF-07 nothing to undo is not an error")

	require.NoError(t, m.Up())
	requireVersion(t, m, 2, false)
	require.NoError(t, m.Up(), "RF-07 nothing to apply is not an error")
	requireVersion(t, m, 2, false)
	assert.True(t, tableExists(t, url, "a"), "RF-07 up applies every version")
	assert.True(t, tableExists(t, url, "b"), "RF-07 up applies every version")

	require.NoError(t, m.Down())
	requireVersion(t, m, 1, false)
	assert.True(t, tableExists(t, url, "a"), "RF-07 down undoes only the last version")
	assert.False(t, tableExists(t, url, "b"), "RF-07 down undoes only the last version")

	require.NoError(t, m.Down())
	requireNoVersion(t, m)
}

func TestMigratorAcceptsTheSameURLAsTheAPI(t *testing.T) {
	t.Parallel()

	special := "2024#a?b^c"
	container, err := tcpostgres.Run(t.Context(), "postgres:17-alpine",
		tcpostgres.WithPassword(special), tcpostgres.BasicWaitStrategies())
	testcontainers.CleanupContainer(t, container)
	require.NoError(t, err)
	host, err := container.Host(t.Context())
	require.NoError(t, err)
	port, err := container.MappedPort(t.Context(), "5432/tcp")
	require.NoError(t, err)
	address := net.JoinHostPort(host, port.Port())

	for name, url := range map[string]string{
		"RF-07 special characters in the password": "postgres://postgres:" + special + "@" + address + "/postgres?sslmode=disable",
		"RF-07 pool settings":                      "postgres://postgres:2024%23a%3Fb%5Ec@" + address + "/postgres?sslmode=disable&pool_max_conns=3",
		"RF-07 option with a space":                "postgres://postgres:2024%23a%3Fb%5Ec@" + address + "/postgres?sslmode=disable&options=-c%20statement_timeout%3D5000",
		"RF-07 key value format":                   "host=" + host + " port=" + port.Port() + " user=postgres dbname=postgres sslmode=disable password=" + special,
	} {
		t.Run(name, func(t *testing.T) {
			pool, err := database.NewPool(t.Context(), url)
			require.NoError(t, err)
			t.Cleanup(pool.Close)
			require.NoError(t, pool.Ping(t.Context()), "the API connects")

			m := newMigrator(t, oneMigration(), url)
			require.NoError(t, m.Up(), "the migration connects")
		})
	}
}

func TestMigratorFailure(t *testing.T) {
	t.Parallel()

	url := emptyDatabase(t)
	fsys := oneMigration()
	fsys["migrations/000001_a.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE a (id int); SELECT broken;")}
	m := newMigrator(t, fsys, url)

	require.ErrorContains(t, m.Up(), "broken")

	requireVersion(t, m, 1, true)
	assert.False(t, tableExists(t, url, "a"), "the failed migration leaves nothing behind")
	require.ErrorContains(t, m.Up(), "Dirty database version 1", "RF-07 a dirty schema is not ignored")
	require.ErrorContains(t, m.Down(), "Dirty database version 1", "RF-07 a dirty schema is not ignored")
}
