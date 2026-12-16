package database

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/golang-migrate/migrate/v4"
	pgxdriver "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/stdlib"
)

const migrationsDir = "migrations"

// ErrNoVersion indica que nenhuma migração está aplicada.
var ErrNoVersion = migrate.ErrNilVersion

// Migrator aplica e desfaz as versões do esquema.
type Migrator struct {
	m *migrate.Migrate
}

// NewMigrator conecta ao banco. As migrações ficam na pasta migrations de fsys. Quem chama
// deve fechar o Migrator.
func NewMigrator(fsys fs.FS, databaseURL string) (*Migrator, error) {
	cfg, err := parseURL(databaseURL)
	if err != nil {
		return nil, err
	}

	source, err := iofs.New(fsys, migrationsDir)
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}

	// Entrega a conexão pronta, em vez da URL: o golang-migrate a leria com outras regras e
	// recusaria, por exemplo, uma senha com # que a API aceita.
	conn := stdlib.OpenDB(*cfg.ConnConfig)
	driver, err := pgxdriver.WithInstance(conn, &pgxdriver.Config{})
	if err != nil {
		return nil, fmt.Errorf("connect to the database: %w", errors.Join(err, conn.Close(), source.Close()))
	}
	m, err := migrate.NewWithInstance("iofs", source, "pgx5", driver)
	if err != nil {
		return nil, fmt.Errorf("prepare migrations: %w", errors.Join(err, driver.Close(), source.Close()))
	}

	return &Migrator{m: m}, nil
}

// Up aplica todas as versões pendentes. Não ter o que aplicar não é erro.
func (m *Migrator) Up() error {
	if err := m.m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate up: %w", err)
	}

	return nil
}

// Down desfaz só a última versão. Não ter o que desfazer não é erro.
func (m *Migrator) Down() error {
	// Sem versão aplicada, o Steps devolveria "file does not exist", que não ajuda ninguém.
	if _, _, err := m.Version(); errors.Is(err, ErrNoVersion) {
		return nil
	} else if err != nil {
		return err
	}
	if err := m.m.Steps(-1); err != nil {
		return fmt.Errorf("migrate down: %w", err)
	}

	return nil
}

// Version devolve a versão aplicada, ou ErrNoVersion. Com dirty, uma migração parou no meio
// e o banco precisa de correção manual.
func (m *Migrator) Version() (version uint, dirty bool, err error) {
	version, dirty, err = m.m.Version()
	if err != nil {
		return 0, false, fmt.Errorf("read schema version: %w", err)
	}

	return version, dirty, nil
}

// Close encerra a conexão com o banco.
func (m *Migrator) Close() error {
	return errors.Join(m.m.Close())
}
