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

- [x] 7.1 Adicionar `github.com/golang-migrate/migrate/v4` v4.20.1 (fonte `source/iofs`, driver `database/pgx/v5`).
- [x] 7.2 `db/migrations/000001_init.up.sql` e `.down.sql`, com `SELECT 1;` e um comentário explicando que ela só inicia o versionamento (TechSpec §3.3).
- [x] 7.3 `db/embed.go`: `package db` com `//go:embed migrations/*.sql` e `var Migrations embed.FS`.
- [x] 7.4 `internal/platform/database/migrator.go`: `NewMigrator(fsys fs.FS, databaseURL string)` com os métodos `Up()` e `Down()`. O `Down` usa `Steps(-1)`. `ErrNoChange` não é erro. Trocar o esquema `postgres://` ou `postgresql://` por `pgx5://`, que é o nome registrado pelo driver. O `platform` recebe o `fs.FS` e **não** importa o pacote `db`.
- [x] 7.5 `bootstrap.Run`: reconhecer `migrate up` e `migrate down`. Subcomando desconhecido ou sem argumento → erro com o uso correto e saída ≠ 0. Sem argumentos → `serve`.
- [x] 7.6 `Makefile`: alvos `migrate-up` e `migrate-down` (`go run ./cmd/billing-api migrate up|down`).
- [x] 7.7 Atualizar o `CLAUDE.md`: na tabela de comandos, `make generate` passa a citar só o oapi-codegen (o sqlc entra na 002), `make seed` passa para a spec 002, e entram `make migrate-up` e `make migrate-down`.

<critical>

- Não migrar ao subir a API (TechSpec §12).
- Não criar tabelas de negócio (spec 002).
- `internal/platform` não importa o pacote `db`: recebe o `fs.FS` do `bootstrap`.
- A migração precisa de revisão humana antes do merge (`.claude/rules/banco.md`).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Banco vazio → `migrate up` → versão 1, sem `dirty` (RF-07)
- [x] `migrate up` de novo → sem erro (RF-07)
- [x] `migrate down` → sem versão registrada (`ErrNilVersion`) (RF-07)
- [x] `billing-api migrate` sem argumento ou com `migrate xyz` → saída ≠ 0 com a mensagem de uso
- [x] **A migração está destacada no resumo da task, para revisão humana** (`.claude/rules/banco.md`)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/07.md`)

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

**Concluída em 2026-12-16.** `make check` passou: 229 testes e cobertura de 97,9%.

> **Migração para revisão humana antes do merge:** `db/migrations/000001_init.up.sql` e `000001_init.down.sql`. As duas só têm `SELECT 1;`: iniciam o versionamento e não criam tabela de negócio.

**Decisão do usuário:** o `migrate` lê só a `DATABASE_URL`, sem exigir o `JWT_SECRET` (TechSpec §3.4).

**Desvio da subtarefa 7.4:** em vez de trocar o esquema da URL por `pgx5://` e usar o `NewWithSourceInstance`, o `Migrator` abre a conexão com a mesma leitura da API e a entrega pronta (`NewWithInstance`). Com a troca de esquema, a biblioteca recusava URLs que a API aceita: senha com `#`, opções `pool_*` e `options` com espaço.

**Outras decisões:**
- **`DATABASE_URL` mal lida é recusada ao subir.** Com `@` ou `/` não codificado na senha, ou com a URL entre aspas, o pgx trocava as partes e podia mostrar um pedaço da senha no erro. Vale para a API e para a migração.
- **`migrate down` sem versão aplicada não é erro.**
- **`billing-api serve`** também é aceito. Qualquer outro argumento é erro de uso.
- **A análise dos argumentos ficou no `bootstrap`**, fora da cobertura, mas com testes (`TestRunUsage`).

**Arquivos além da lista:**
- `config/config.go` e o teste: `LoadDatabaseURL`.
- `database/pool.go` e o teste: leitura única da URL.
- `database/migrator_integration_test.go`, `bootstrap/run_test.go` e `run_integration_test.go`.
- `techspec.md`: §2.1, §3.3, §3.4 e §8.

**Limitações:**
- Uma segunda migração simultânea espera a primeira terminar, sem limite. Na entrega, usar um prazo no Job do Kubernetes (`activeDeadlineSeconds`).
- Não há tratamento de sinal: interromper no meio pode deixar o banco `dirty`.
- Nunca pôr segredo num arquivo de migração: se ela falhar, o SQL aparece no erro.
- Aceitos: itens 12, 13 e 15 da revisão.

**Como corrigir um banco `dirty`** (o `migrate` responde `Dirty database version N`, e este binário não tem o `force` que a mensagem cita):
1. Conferir no banco o que foi de fato aplicado. Em geral nada, porque o arquivo roda numa transação só.
2. Corrigir o arquivo SQL.
3. Pôr em `schema_migrations` a versão em que o banco realmente está, com `dirty = false`. Se nenhuma estiver aplicada, esvaziar a tabela. A versão N mostrada é a de **destino** da migração que falhou, não a atual.
4. Rodar o `migrate` de novo.

**Provas:**
- O binário foi chamado com um Postgres real: aplicar, repetir, desfazer, duas migrações ao mesmo tempo, senha errada e comando inválido.
- Defeitos plantados numa cópia: três escaparam na primeira rodada e viraram testes. No código final, todos os plantados foram pegos.

</notes>
