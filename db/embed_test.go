package db_test

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/db"
)

func TestMigrations(t *testing.T) {
	t.Parallel()

	files, err := fs.Glob(db.Migrations, "migrations/*")
	require.NoError(t, err)
	require.Contains(t, files, "migrations/000001_init.up.sql", "RF-07")
	require.Contains(t, files, "migrations/000002_budgets.up.sql", "spec 002 RF-02")
	require.Contains(t, files, "migrations/000003_payments.up.sql", "spec 003 RF-01")

	// O golang-migrate ignora em silêncio um arquivo com o nome fora do padrão.
	name := regexp.MustCompile(`^migrations/\d{6}_[a-z0-9_]+\.(up|down)\.sql$`)
	for _, file := range files {
		assert.Regexp(t, name, file)

		pair := strings.Replace(file, ".up.sql", ".down.sql", 1)
		if pair == file {
			pair = strings.Replace(file, ".down.sql", ".up.sql", 1)
		}
		assert.Contains(t, files, pair, "RF-07 every up has its down")
	}
}
