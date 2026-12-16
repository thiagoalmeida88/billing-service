//go:build integration

package bootstrap_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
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
