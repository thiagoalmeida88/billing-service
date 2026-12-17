// Package db embute no binário os arquivos SQL do projeto, para que a mesma imagem sirva
// para a API e para a migração.
package db

import "embed"

// Migrations tem as migrações na pasta migrations, no formato do golang-migrate.
//
//go:embed migrations/*.sql
var Migrations embed.FS
