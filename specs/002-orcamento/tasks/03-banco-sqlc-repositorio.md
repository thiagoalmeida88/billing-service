# Task 3.0: Banco: sqlc, migração e repositório

**Spec:** `002-orcamento` · **Complexidade:** high · **Depende de:** 2.0 · **Requisitos:** RF-02, RF-07, RN-03, RNF-01, RNF-02

<task>As tabelas do orçamento existem, e o `postgres.BudgetStore` implementa as portas de saída sobre o código gerado pelo sqlc.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, o orçamento é gravado e lido no Postgres, com lock otimista nas atualizações e lock por OS na criação e no cancelamento. O sqlc entra no projeto por um módulo de ferramentas à parte, e o `make check` confere que o código gerado corresponde às consultas.

<requirements>

### Business

- RF-02 e RN-03: cada OS tem no máximo um orçamento não substituído, garantido também pelo banco.
- RF-07: o cancelamento da OS fica guardado, mesmo sem orçamento.
- RNF-01: dinheiro em `bigint` (centavos).
- RNF-02: duas atualizações do mesmo orçamento com a mesma versão: só uma grava, e a outra recebe `ErrConflict`.

### Technical

- Modelo de dados, opções do sqlc e override do `uuid`: TechSpec §3.3.
- Portas de saída e unidade de trabalho com `pg_advisory_xact_lock`: TechSpec §3.1 e §2.2.
- sqlc em `tools/go.mod`, chamado com `go tool -modfile=tools/go.mod sqlc`: TechSpec §8.
- Antes de usar, confira na documentação da v1.31.1 do sqlc e no `go doc` do pgx v5.13.0 as opções e as assinaturas usadas.

</requirements>

## Subtarefas

- [ ] 3.1 **Primeiro, o risco da TechSpec §13:** criar `tools/go.mod` com o sqlc v1.31.1 (`go get -tool -modfile=tools/go.mod github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1`), um `sqlc.yaml` e uma consulta mínima, e conferir se o override para o `uuid` da biblioteca padrão gera código que compila. Se não gerar, usar `pgtype.UUID` no `sqlcgen`, converter no adapter e registrar o desvio nas notas.
- [ ] 3.2 `db/migrations/000002_budgets.{up,down}.sql`, com as tabelas, restrições e índices da TechSpec §3.3. O `down` apaga na ordem inversa.
- [ ] 3.3 `db/queries/budgets.sql`: inserir orçamento e itens, buscar por ID e o atual da OS (com os itens), atualizar com versão, guardar e consultar o cancelamento da OS e o lock consultivo.
- [ ] 3.4 `Makefile`: `generate` roda o oapi-codegen e o sqlc; `generate-check` confere também a pasta `sqlcgen`; `COVER_EXCLUDE` passa a excluir `sqlcgen`. Atualizar `sonar-project.properties` do mesmo jeito.
- [ ] 3.5 `internal/adapter/secondary/postgres/budget_store.go`: `BudgetStore`, que implementa `BudgetRepository` e `ServiceOrderUnitOfWork`. A transação usa `pgx.BeginTxFunc`. A tradução entre as linhas do sqlc e o agregado usa `budget.Rehydrate`.
- [ ] 3.6 Erros: nenhuma linha → `budget.ErrNotFound`; zero linhas no `Update` ou código `23505` → `budget.ErrConflict`. Nunca devolver `pgx.ErrNoRows`.
- [ ] 3.7 Testes de integração com testcontainers, criando os dados de cada teste.

<critical>

- Não editar `sqlcgen/` à mão: mudar `db/queries/` e rodar `make generate`.
- Nada do sqlc no `go.mod` do serviço.
- Nenhum SQL montado com concatenação.
- Não mudar a migração `000001`.
- A migração `000002` precisa de revisão humana: destacá-la no resumo da task.
- Sem HTTP nem `bootstrap` (task 4.0).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] `make generate` roda os dois geradores, e `make generate-check` falha se o `sqlcgen` estiver desatualizado
- [ ] `migrate up` e `migrate down` aplicam e desfazem a `000002`
- [ ] Duas atualizações com a mesma versão: uma grava, a outra recebe `ErrConflict` (RNF-02)
- [ ] Inserir um segundo orçamento atual na mesma OS falha no índice parcial e vira `ErrConflict` (RN-03)
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/03.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Integração | Inserir e ler de volta, por ID e o atual da OS, com os itens na ordem | RF-02, RNF-01 |
| Integração | `Update` com a versão certa e com a versão antiga | RNF-02 |
| Integração | Duas revisões atuais na mesma OS → `ErrConflict` | RN-03 |
| Integração | `MarkCanceled` repetido e `IsCanceled` | RF-07 |
| Integração | Duas transações `WithServiceOrder` na mesma OS rodam uma de cada vez | RF-07 |
| Integração | `migrate up` e `down` com a `000002` | — |

## Arquivos

- **Criar:** `tools/go.{mod,sum}`, `sqlc.yaml`, `db/migrations/000002_budgets.{up,down}.sql`, `db/queries/budgets.sql`, `internal/adapter/secondary/postgres/sqlcgen/` (gerado), `internal/adapter/secondary/postgres/budget_store.go` e `budget_store_test.go`
- **Alterar:** `Makefile`, `sonar-project.properties`, `go.mod` e `go.sum` (se o código gerado pedir algo novo do pgx), `.github/workflows/ci.yml` (só se o `generate-check` precisar)

<notes>

## Notas da execução

[Preenchido por `/executar-task`.]

</notes>
