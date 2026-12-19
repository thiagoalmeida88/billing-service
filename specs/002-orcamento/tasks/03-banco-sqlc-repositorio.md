# Task 3.0: Banco: sqlc, migração e repositório

**Status:** concluída · [revisão](../reviews/03.md) (aprovada com ressalvas)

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

- [x] 3.1 **Primeiro, o risco da TechSpec §13:** criar `tools/go.mod` com o sqlc v1.31.1 (`go get -tool -modfile=tools/go.mod github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1`), um `sqlc.yaml` e uma consulta mínima, e conferir se o override para o `uuid` da biblioteca padrão gera código que compila. Se não gerar, usar `pgtype.UUID` no `sqlcgen`, converter no adapter e registrar o desvio nas notas.
- [x] 3.2 `db/migrations/000002_budgets.{up,down}.sql`, com as tabelas, restrições e índices da TechSpec §3.3. O `down` apaga na ordem inversa.
- [x] 3.3 `db/queries/budgets.sql`: inserir orçamento e itens, buscar por ID e o atual da OS (com os itens), atualizar com versão, guardar e consultar o cancelamento da OS e o lock consultivo.
- [x] 3.4 `Makefile`: `generate` roda o oapi-codegen e o sqlc; `generate-check` confere também a pasta `sqlcgen`; `COVER_EXCLUDE` passa a excluir `sqlcgen`. Atualizar `sonar-project.properties` do mesmo jeito.
- [x] 3.5 `internal/adapter/secondary/postgres/budget_store.go`: `BudgetStore`, que implementa `BudgetRepository` e `ServiceOrderUnitOfWork`. A transação usa `pgx.BeginTxFunc`. A tradução entre as linhas do sqlc e o agregado usa `budget.Rehydrate`.
- [x] 3.6 Erros: nenhuma linha → `budget.ErrNotFound`; zero linhas no `Update` ou código `23505` → `budget.ErrConflict`. Nunca devolver `pgx.ErrNoRows`.
- [x] 3.7 Testes de integração com testcontainers, criando os dados de cada teste.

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

- [x] `make generate` roda os dois geradores, e `make generate-check` falha se o `sqlcgen` estiver desatualizado
- [x] `migrate up` e `migrate down` aplicam e desfazem a `000002`
- [x] Duas atualizações com a mesma versão: uma grava, a outra recebe `ErrConflict` (RNF-02)
- [x] Inserir um segundo orçamento atual na mesma OS falha no índice parcial e vira `ErrConflict` (RN-03)
- [x] `make check` passa
- [x] Revisão aprovada com ressalvas ([reviews/03.md](../reviews/03.md))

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

### ⚠️ Migração para revisão humana: `db/migrations/000002_budgets.up.sql`

Precisa de revisão de uma pessoa antes do merge. O que ela cria:

- **`budgets`**: os IDs externos (`service_order_id`, `customer_id`) são `text` com `CHECK` pelo regex `^[A-Za-z0-9._-]{1,64}$`. Também há `CHECK` para estes campos:
  - `revision > 0`;
  - `status` no enum;
  - `total_cents > 0`;
  - `rejection_reason` no enum;
  - `version > 0`.
- **Restrições nomeadas de `budgets`:**
  - `budgets_service_order_revision_key`: `UNIQUE (service_order_id, revision)`;
  - `budgets_validity_check`: `valid_until > created_at`;
  - `budgets_rejected_has_reason_check` e `budgets_rejected_has_date_check`: recusado ⇔ tem motivo ⇔ tem `rejected_at`;
  - `budgets_approved_has_date_check`: aprovado ⇒ tem `approved_at`. É de um lado só, porque um aprovado que foi cancelado guarda a data da aprovação;
  - `budgets_canceled_has_date_check`: cancelado ⇔ tem `canceled_at`.
- **`budgets_one_current_per_service_order`**: índice único parcial em `(service_order_id) WHERE superseded_at IS NULL` (RN-03).
- **`budget_items`**: a chave é `(budget_id, position)`, com FK `ON DELETE CASCADE`. Há `CHECK` para estes campos:
  - `type`;
  - `reference_id`, com o regex;
  - `description`, de 1 a 200 caracteres;
  - `quantity`, de 1 a 9.999;
  - `unit_price_cents >= 0`.
- **`canceled_service_orders`**: a chave é `service_order_id`, e há `canceled_at`.
- O `down` apaga as três tabelas na ordem inversa.

Os `CHECK`s a mais, além dos da TechSpec §3.3, repetem os limites que o domínio já valida. Um nome não foi escolhido por acaso: `budgets_rejection_reason_check` já é o nome automático que o Postgres dá ao `CHECK` da coluna. Por isso, a regra "recusado tem motivo" se chama `budgets_rejected_has_reason_check`.

### Decisões e desvios

- **Risco da §13 resolvido sem desvio.** O override `import: uuid` do sqlc v1.31.1 gera código que compila com o `uuid` da biblioteca padrão, e não precisou do `pgtype.UUID`. O `timestamptz` também tem override para `time.Time` (e `*time.Time` quando aceita nulo). Para o override funcionar, o `db_type` tem de ser `timestamptz`, não `pg_catalog.timestamptz`.
- **Mudança de regra decidida pelo usuário (2026-12-18).** Um orçamento recusado não é cancelado quando a OS é cancelada: ele fica no histórico como recusado. O cancelamento da OS continua guardado e impede revisões novas. A mudança foi feita no domínio (`Cancel`), no serviço (comentários e teste) e no PRD (RF-07), na TechSpec §3.2 e na task 1.0. Com ela, a regra `CHECK ((status = 'REJECTED') = (rejection_reason IS NOT NULL))` da TechSpec pôde ficar como está.
- **`StoredStatus()` no domínio.** A persistência precisa do estado gravado sem a validade, para não gravar o `EXPIRED` calculado. O fake do serviço passou a usá-lo no lugar de `Status(time.Time{})`.
- **Instante zero ↔ NULL.** `optionalTime` e `fromOptionalTime` ficam no adapter, e os dois sentidos estão testados. As datas lidas voltam em UTC.
- **A OS precisa ser a do lock.** `serviceOrderTx.Insert` e `Update` recusam o orçamento de outra OS.
- **Testes de integração.** Um Postgres por pacote, criado no `TestMain`, com as migrações aplicadas pelo protocolo simples, porque o adapter não pode importar o migrador da `platform`. Cada teste usa um ID de OS próprio. O up e o down da `000002` são testados em `internal/bootstrap/run_integration_test.go`.
- **`generate-check`.** Apaga os `*.go` do `sqlcgen` antes de gerar, para não sobrar arquivo de uma consulta removida. O CI passou a usar o `tools/go.sum` no cache.
- **Pendência para a task 4.0** (subtarefa 4.9): truncar o relógio em microssegundos, a precisão do `timestamptz`.
- **`make check`** depois das correções da revisão: passou (exit 0), com 463 testes, cobertura de 97,5%, 0 issues de lint e nenhuma vulnerabilidade.

</notes>
