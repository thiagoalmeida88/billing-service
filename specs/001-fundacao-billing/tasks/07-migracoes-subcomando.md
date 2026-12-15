# Task 7.0: Migrações e subcomando migrate

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 6.0 · **Requisitos:** RF-07

<task>O esquema do banco é versionado e aplicado pelo subcomando `billing-api migrate up|down`.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, o esquema do banco é versionado. `billing-api migrate up` aplica todas as versões e `billing-api migrate down` desfaz a última, com as migrações embutidas no próprio binário. Assim, a mesma imagem serve para a API e para a migração.

<requirements>

### Business

- RF-07: um comando aplica as versões do esquema e outro desfaz a última.

### Technical

- Modelo de dados e comportamento do `down`: TechSpec §3.3.
- Por que um subcomando e não migrar ao subir: TechSpec §12.
- Componentes `database.Migrator` e `db.Migrations`: TechSpec §2.1.
- Confira no `go doc` do golang-migrate v4.20.1 o `NewWithSourceInstance`, o `ErrNoChange` e o `ErrNilVersion`.

</requirements>

## Subtarefas

- [ ] 7.1 Adicionar `github.com/golang-migrate/migrate/v4` v4.20.1 (fonte `source/iofs`, driver `database/pgx/v5`).
- [ ] 7.2 `db/migrations/000001_init.up.sql` e `.down.sql`, com `SELECT 1;` e um comentário explicando que ela só inicia o versionamento (TechSpec §3.3).
- [ ] 7.3 `db/embed.go`: `package db` com `//go:embed migrations/*.sql` e `var Migrations embed.FS`.
- [ ] 7.4 `internal/platform/database/migrator.go`: `NewMigrator(fsys fs.FS, databaseURL string)` com os métodos `Up()` e `Down()`. O `Down` usa `Steps(-1)`. `ErrNoChange` não é erro. Trocar o esquema `postgres://` ou `postgresql://` por `pgx5://`, que é o nome registrado pelo driver. O `platform` recebe o `fs.FS` e **não** importa o pacote `db`.
- [ ] 7.5 `bootstrap.Run`: reconhecer `migrate up` e `migrate down`. Subcomando desconhecido ou sem argumento → erro com o uso correto e saída ≠ 0. Sem argumentos → `serve`.
- [ ] 7.6 `Makefile`: alvos `migrate-up` e `migrate-down` (`go run ./cmd/billing-api migrate up|down`).
- [ ] 7.7 Atualizar o `CLAUDE.md`: na tabela de comandos, `make generate` passa a citar só o oapi-codegen (o sqlc entra na 002), `make seed` passa para a spec 002, e entram `make migrate-up` e `make migrate-down`.

<critical>

- Não migrar ao subir a API (TechSpec §12).
- Não criar tabelas de negócio (spec 002).
- `internal/platform` não importa o pacote `db`: recebe o `fs.FS` do `bootstrap`.
- A migração precisa de revisão humana antes do merge (`.claude/rules/banco.md`).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] Banco vazio → `migrate up` → versão 1, sem `dirty` (RF-07)
- [ ] `migrate up` de novo → sem erro (RF-07)
- [ ] `migrate down` → sem versão registrada (`ErrNilVersion`) (RF-07)
- [ ] `billing-api migrate` sem argumento ou com `migrate xyz` → saída ≠ 0 com a mensagem de uso
- [ ] **A migração está destacada no resumo da task, para revisão humana** (`.claude/rules/banco.md`)
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/07.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Integração | Contêiner Postgres limpo: `Up` → `Version()` = 1; `Up` de novo → nil; `Down` → `ErrNilVersion` | RF-07 |
| Unitário | Troca do esquema da URL: `postgres://`, `postgresql://` → `pgx5://`; esquema inválido → erro | RF-07 |
| Unitário | `db.Migrations` contém `000001_init.up.sql` e `.down.sql` (todo `up` tem seu `down`) | RF-07 |

Se `bootstrap` estiver fora da cobertura, a análise dos argumentos pode ficar numa função pequena e testável fora dele. Registre a escolha nas notas.

## Arquivos

- **Criar:** `db/embed.go`, `db/embed_test.go`, `db/migrations/000001_init.up.sql`, `db/migrations/000001_init.down.sql`, `internal/platform/database/migrator.go` e `migrator_test.go`
- **Alterar:** `internal/bootstrap/run.go`, `Makefile`, `CLAUDE.md`, `go.mod`, `go.sum`

<notes>

## Notas da execução

</notes>
