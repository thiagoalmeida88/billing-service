# TechSpec: Orçamento

**Spec:** `002-orcamento` · **PRD:** [prd.md](prd.md) · **Status:** aprovada · **Data:** 2026-12-18

<task>Construir o agregado `Budget` com os casos de uso de criar, consultar, aprovar, recusar e cancelar, gravado no Postgres pelo sqlc e exposto em REST, com rotas de desenvolvimento, seed e BDD.</task>

## 1. Resumo

Cada revisão é um orçamento com **ID próprio** (UUID v7). A anterior fica no histórico, marcada como substituída, e para de aceitar aprovação e recusa: o cliente nunca aprova um preço que não viu. As regras ficam no agregado, com o total em `money.Cents`. A expiração é **calculada na leitura** (`Status(now)`), e o GET não grava nada. Gravar `EXPIRED` e publicar o evento fica para a spec de eventos.

Criar e cancelar rodam numa unidade de trabalho com `pg_advisory_xact_lock` por OS. Aprovar e recusar usam o lock otimista (RNF-02). A criação e o cancelamento não dependem de HTTP: agora, quem os chama são as rotas `/v1/dev/*`; na próxima spec, os consumidores de fila.

<requirements>

**Business:** RF-01 a RF-08, RN-01 a RN-04 e RNF-01 a RNF-07 do PRD. O mapeamento fica na coluna "Requisitos" de §2.1 e §5.

**Technical:** as seções 2 a 9.

## 2. Arquitetura

### 2.1 Componentes

| Componente | Camada | Novo/alterado | Responsabilidade | Requisitos |
|---|---|---|---|---|
| `money.Cents` | domain | novo | `int64`; `Add` e `Mul` devolvem `ErrOverflow` | RN-04, RNF-01 |
| `budget.Budget`, `Item`, `Status`, `RejectionReason` | domain | novo | Invariantes, transições, validade, substituição e dono | RF-01, RF-02, RF-04 a RF-07, RN-01 a RN-03 |
| `port.BudgetQueries`, `BudgetDecisions`, `ServiceOrderEvents` | port | novo | Portas de entrada; devolvem `BudgetView` (DTO) | RF-01 a RF-07 |
| `port.BudgetRepository`, `ServiceOrderUnitOfWork` | port | novo | Portas de saída | RF-02, RF-07, RNF-02 |
| `port.Actor`, `ErrForbidden` | port | novo | Quem chama (cliente ou funcionário com papel) | RF-03 a RF-05 |
| `service.Budgets` | service | novo | Casos de uso, autorização e retry do cancelamento | RF-01 a RF-07 |
| `postgres.BudgetStore` | adapter/secondary | novo | Repositório e unidade de trabalho sobre `sqlcgen` | RF-01, RF-02, RF-07, RNF-02 |
| `postgres/sqlcgen` | adapter/secondary | novo (gerado) | Consultas tipadas | — |
| `httpapi.Server` | adapter/primary | alterado | Rotas de orçamento e de desenvolvimento; `Identity` → `port.Actor`; erros → problem+json | RF-03 a RF-05, RF-08, RNF-03 |
| `httpapi.DevRoutes` | adapter/primary | novo | Middleware: 404 em `/v1/dev/*` se desligado | RF-08 |
| `config.Load` | platform | alterado | `BUDGET_VALIDITY` e `DEV_ROUTES_ENABLED` | RF-06, RF-08 |
| `bootstrap.Run` | bootstrap | alterado | Monta o serviço; novo subcomando `seed` | RF-08 |
| `test/bdd` | teste | novo | godog sobre a API real com Postgres | RNF-06 |

### 2.2 Fluxo

```mermaid
sequenceDiagram
  participant C as Cliente
  participant H as httpapi.Server
  participant S as service.Budgets
  participant R as postgres.BudgetStore
  C->>H: POST /v1/budgets/{id}/approve (JWT)
  H->>S: Approve(ctx, actor, id) [port.BudgetDecisions]
  S->>R: FindByID [port.BudgetRepository]
  S->>S: dono? b.Approve(now)
  S->>R: Update (WHERE id AND version)
  R-->>S: nil ou budget.ErrConflict
  S-->>H: BudgetView ou erro
  H-->>C: 200 Budget ou 404/403/409 problem+json
```

Criar e cancelar: `ServiceOrderEvents` → `ServiceOrderUnitOfWork.WithServiceOrder(soID, fn)` → `BEGIN; SELECT pg_advisory_xact_lock(hashtextextended(soID, 0)); fn(tx); COMMIT`.

## 3. Design

### 3.1 Portas

```go
// internal/port/incoming.go
type BudgetQueries interface {
	Get(ctx context.Context, actor Actor, id uuid.UUID) (BudgetView, error)
	GetCurrent(ctx context.Context, actor Actor, serviceOrderID string) (BudgetView, error)
}
type BudgetDecisions interface {
	Approve(ctx context.Context, actor Actor, id uuid.UUID) (BudgetView, error)
	Reject(ctx context.Context, actor Actor, id uuid.UUID, reason budget.RejectionReason) (BudgetView, error)
}
// Origem: rotas de dev agora; consumidores de os.service-order.* na próxima spec.
type ServiceOrderEvents interface {
	Price(ctx context.Context, in PricedServiceOrder) (view BudgetView, created bool, err error)
	Cancel(ctx context.Context, serviceOrderID string) error
}
type Actor struct {
	Subject string
	Kind    ActorKind // ActorCustomer | ActorEmployee
	Role    string    // ATTENDANT, MECHANIC, ADMIN
}
```

```go
// internal/port/outgoing.go
type BudgetRepository interface {
	FindByID(ctx context.Context, id uuid.UUID) (*budget.Budget, error)
	FindCurrent(ctx context.Context, serviceOrderID string) (*budget.Budget, error)
	Update(ctx context.Context, b *budget.Budget) error // lock otimista
}
type ServiceOrderUnitOfWork interface {
	WithServiceOrder(ctx context.Context, serviceOrderID string, fn func(ServiceOrderTx) error) error
}
type ServiceOrderTx interface {
	IsCanceled(ctx context.Context) (bool, error)
	MarkCanceled(ctx context.Context, at time.Time) error // ON CONFLICT DO NOTHING
	FindCurrent(ctx context.Context) (*budget.Budget, error)
	Insert(ctx context.Context, b *budget.Budget) error
	Update(ctx context.Context, b *budget.Budget) error
}
```

`service.NewBudgets(repo, uow, now func() time.Time, newID func() uuid.UUID, validity time.Duration)`. O `uuid` é o da biblioteca padrão.

**Autorização**, no serviço:
- **Consultar:** cliente dono, `ATTENDANT` ou `ADMIN`. Outro cliente recebe `ErrNotFound`; `MECHANIC`, `ErrForbidden`.
- **Aprovar e recusar:** só o cliente dono. Outro cliente recebe `ErrNotFound`; funcionário, `ErrForbidden`.
- **Rotas de dev:** o handler exige `ATTENDANT` ou `ADMIN`. É acesso à ferramenta, e o consumidor de fila não terá token.

### 3.2 Domínio

- **`budget.New(NewParams)`** confere: IDs externos com 1 a 64 caracteres de `[A-Za-z0-9._-]`; `revision ≥ 1`; 1 a 100 itens com tipo `SERVICE` ou `PART`, descrição de 1 a 200 caracteres (não só espaços e sem U+0000, que o Postgres não grava), quantidade de 1 a 9.999 e preço ≥ 0; total > 0, sem overflow. O erro é um `*ValidationError{Field, Reason}`, com `errors.Is(err, ErrInvalid)`. Nasce `PENDING_APPROVAL`, com `validUntil = now + validade`. **`Rehydrate`** reconstrói sem reaplicar as regras.
- **`Status(now)`** devolve `EXPIRED` se o estado gravado é `PENDING_APPROVAL` e `now ≥ validUntil` (RF-06). **`StoredStatus()`** devolve o estado gravado, sem a validade, para a persistência (acrescentado na task 3.0).
- **`Approve(now) (changed bool, err error)`**: já aprovado dá `false, nil`; substituído, `ErrSuperseded`; expirado, `ErrExpired`; outro estado, `ErrInvalidTransition`.
- **`Reject(reason, now)`**: mesmas regras, idempotente com o mesmo motivo. Motivos: `PRICE_TOO_HIGH`, `NOT_NOW`, `ELSEWHERE`, `OTHER`.
- **`Cancel(now) bool`**, em qualquer estado exceto `REJECTED`, que fica no histórico (decisão de 2026-12-18, na task 3.0). **`Supersede(now)`** marca `supersededAt` sem mudar o estado. **`CanBeReplaced()`** dá `ErrAlreadyApproved` (RN-02). **`OwnedBy(customerID)`**.
- **Erros:** `ErrNotFound`, `ErrInvalid`, `ErrInvalidTransition`, `ErrExpired`, `ErrSuperseded`, `ErrAlreadyApproved`, `ErrServiceOrderCanceled`, `ErrConflict`.

**`Price`**, em `WithServiceOrder`: OS cancelada dá `ErrServiceOrderCanceled`; revisão ≤ a atual devolve a atual com `created=false`; senão, `CanBeReplaced`, `Supersede` e `Update` na atual e `Insert` na nova. **`Cancel`**, também em `WithServiceOrder`: `MarkCanceled`, depois `Cancel` e `Update` na atual. Se uma aprovação ganhar a corrida (`ErrConflict`), repete até 3 vezes.

### 3.3 Modelo de dados

Migração `000002_budgets` (`up` e `down`):

- **`budgets`**: `id uuid PK`; `service_order_id` e `customer_id` `text` com `CHECK` de tamanho; `revision int CHECK > 0`; `status text CHECK IN (PENDING_APPROVAL, APPROVED, REJECTED, EXPIRED, CANCELED)` (o `EXPIRED` já entra para a spec de eventos); `total_cents bigint CHECK > 0`; `valid_until`, `created_at` e, `NULL`, `approved_at`, `rejected_at`, `canceled_at`, `superseded_at` (`timestamptz`); `rejection_reason text NULL` com `CHECK ((status = 'REJECTED') = (rejection_reason IS NOT NULL))`; `version int NOT NULL DEFAULT 1`; `UNIQUE (service_order_id, revision)`; índice único parcial `(service_order_id) WHERE superseded_at IS NULL`, que garante a RN-03.
- **`budget_items`**: PK `(budget_id, position)`, `FK ON DELETE CASCADE`; `type text CHECK IN (SERVICE, PART)`, `reference_id`, `description`; `quantity int CHECK > 0`; `unit_price_cents bigint CHECK >= 0`.
- **`canceled_service_orders`**: `service_order_id text PK`, `canceled_at timestamptz`.

O sqlc lê o esquema das migrações e as consultas de `db/queries/budgets.sql`, e gera em `postgres/sqlcgen` com `sql_package: pgx/v5`, `emit_pointers_for_null_types: true` e `query_parameter_limit: 0`. O `uuid` vira o `uuid.UUID` da biblioteca padrão por override (com e sem `nullable`). O `Update` usa `WHERE id = $1 AND version = $2`; zero linhas, ou violação de unicidade (`23505`), viram `budget.ErrConflict`.

### 3.4 Contratos

**REST** (`api/openapi.yaml`, tags `budgets` e `dev`):

| Rota | Respostas |
|---|---|
| `GET /v1/budgets/{budgetId}` | 200 `Budget` · 400 · 403 · 404 |
| `GET /v1/budgets?serviceOrderId=` | 200 `Budget` (revisão atual) · 400 · 403 · 404 |
| `POST /v1/budgets/{budgetId}/approve` | 200 `Budget` · 403 · 404 · 409 |
| `POST /v1/budgets/{budgetId}/reject`, corpo `{reason}` | 200 · 400 · 403 · 404 · 409 · 413 |
| `POST /v1/dev/budgets`, corpo `{serviceOrderId, customerId, revision, items[]}` | 201 (criado) · 200 (revisão ignorada, devolve a atual) · 400 · 403 · 409 · 413 |
| `POST /v1/dev/service-orders/{serviceOrderId}/cancel` | 204 · 403 |

`Budget`: `id`, `serviceOrderId`, `revision`, `status` (de `Status(now)`), `current`, `items[]`, `totalCents`, `validUntil`, `createdAt` e, se houver, `approvedAt`, `rejectedAt`, `rejectionReason`, `canceledAt`. Sem `customerId`. `reason` e `type` são `enum`; toda rota tem exemplos, inclusive de erro.

**Eventos:** nenhum. O corpo de `POST /v1/dev/budgets` espelha o `data` de `os.service-order.priced`, acrescido do `customerId` (PRD §9).

**Variáveis novas:**

| Variável | Padrão | Observação |
|---|---|---|
| `BUDGET_VALIDITY` | `48h` | Entre `1m` e `168h` |
| `DEV_ROUTES_ENABLED` | `false` | Com `true`, o serviço registra `warn dev_routes_enabled` ao subir. O `compose.yaml` passa `${DEV_ROUTES_ENABLED:-false}` |

### 3.5 Erros

| Erro | Resposta |
|---|---|
| `budget.ErrInvalid` (`*ValidationError`) | 400, com `detail` citando o campo e a regra, sem ecoar o valor |
| `budget.ErrNotFound` | 404 |
| `port.ErrForbidden` | 403 |
| `ErrExpired`, `ErrSuperseded`, `ErrInvalidTransition`, `ErrAlreadyApproved`, `ErrServiceOrderCanceled` e `ErrConflict` | 409, com `type` próprio (`/problems/budget-expired` etc.) e `detail` fixo |
| Leitura do corpo acima de 64 KiB (vai até o fim do JSON; o que vem depois é ignorado) | 413, no middleware `LimitBody`, o mais externo (acrescentado na revisão final) |
| Rota de dev desligada | 404, só depois do `Authenticate`: sem token, continua 401, como na 001. Compara o caminho decodificado, como o `ServeMux` |
| Outro erro | 500 genérico; o erro vai para o log |

A tradução fica em `budgetProblem(err)`, no `httpapi`.

## 4. Integrações externas

**PostgreSQL**, pelo pool da 001. O lock consultivo é de transação (`xact`) e some se a conexão cair. Sem retry além do cancelamento; banco fora dá 500, e a readiness tira o pod do tráfego.

## 5. Testes

| Nível | O que cobre | Requisitos |
|---|---|---|
| Unitário | `money`: soma, multiplicação, overflow | RNF-01, RN-04 |
| Unitário | `budget`: validação, total, borda das 48 h, transições, idempotência, substituição | RF-01, RF-02, RF-04 a RF-07, RN-01 a RN-03 |
| Unitário | `service.Budgets` com fakes: autorização, revisão ignorada, OS cancelada, retry | RF-01 a RF-07 |
| Unitário | `httpapi`: conversão `Identity` → `Actor`, mapa de erros, `DevRoutes` desligado (inclusive com caminho codificado) e ligado, limite do corpo | RF-08, RNF-03 |
| Unitário | `config`: `BUDGET_VALIDITY` fora do limite; `DEV_ROUTES_ENABLED` inválido | RF-06, RF-08 |
| Integração | `BudgetStore`: CRUD, lock otimista, `23505` → `ErrConflict`, índice parcial | RF-02, RN-03 |
| Integração | `Approve` × `Reject` simultâneos: exatamente um 200 e um 409 | RNF-02 |
| Integração | `Price` × `Cancel` simultâneos: cancelado ou não criado | RF-07 |
| Integração | `seed` duas vezes: um orçamento em cada estado, sem duplicar | RF-08 |
| Integração | Log sem token, `customer_id` nem descrição | RNF-05 |
| BDD (godog, `-tags integration`) | `orcamento.feature` em português: aprovação, recusa, expiração, outro cliente, nova revisão | RNF-06, RF-03 a RF-06 |

O BDD sobe o `httpapi.NewHandler` num `httptest.Server`, com Postgres do testcontainers, `now` controlado e tokens assinados no teste, pelo `godog.TestSuite` com `Options.TestingT`. Dublês à mão: `fakeBudgetRepository` e `fakeUnitOfWork`.

## 6. Observabilidade

- **Logs** (`info`): `budget_created`, `budget_revision_ignored`, `budget_approved`, `budget_rejected` e `budget_canceled`, com `request_id` (se houver), `budget_id`, `service_order_id`, `revision` e `status`. Em `warn`: `budget_conflict` e `dev_routes_enabled`.
- O `customer_id`, as descrições e os corpos ficam fora do log (RNF-05).
- **Tracing e métricas:** fora do escopo.

## 7. Sequência de implementação

1. `money` e `budget` (domínio), porque não dependem de nada.
2. Portas e `service.Budgets` com fakes.
3. `tools/go.mod` com o sqlc, `sqlc.yaml`, a migração `000002`, as consultas e o `BudgetStore`, com os testes de integração.
4. OpenAPI das rotas de orçamento e handlers.
5. Rotas de dev, `DevRoutes` e a configuração nova.
6. Subcomando `seed`, `make seed` e o serviço `seed` no compose.
7. BDD com godog.
8. Documentação: `CLAUDE.md`, `README.md` e `docs/contexto/README.md` (D5 e D20).

## 8. Dependências

| Biblioteca ou ferramenta | Versão | Licença | Por quê |
|---|---|---|---|
| `github.com/sqlc-dev/sqlc` (diretiva `tool` em `tools/go.mod`) | v1.31.1 | MIT | SQL tipado (regra do projeto). Num modfile à parte, para não levar ao `go.mod` do serviço as dependências dele (gRPC, MySQL, SQLite, wazero). Chamado com `go tool -modfile=tools/go.mod sqlc`. Sem CGO, usa o parser em WebAssembly |
| `github.com/cucumber/godog` | v0.16.0 | MIT | BDD exigido pelo enunciado; integra com `go test` |

O godog traz, só em teste, três dependências da HashiCorp em **MPL-2.0** (`go-memdb`, `go-immutable-radix`, `golang-lru`). Não entram no binário (o depguard barra o godog fora de teste), e a MPL só obriga a abrir mudanças nos arquivos delas. Não há alternativa mantida para Gherkin em Go.

Conferido em 18/12/2026: versões no proxy de módulos, API do godog no `go doc`, opções do sqlc na documentação da v1.31.1 e, no código do `pgtype`, que o pgx v5.13 aceita tipos com base `[16]byte`.

## 9. Arquivos

- **Criados:** `internal/domain/{money,budget}/`, `internal/service/budgets.go`, `internal/adapter/secondary/postgres/{budget_store.go,sqlcgen/}`, `internal/adapter/primary/httpapi/{budgets.go,dev.go,devroutes.go,bodylimit.go,budget_problem.go}`, `db/migrations/000002_budgets.{up,down}.sql`, `db/queries/budgets.sql`, `sqlc.yaml`, `tools/go.{mod,sum}`, `test/bdd/{bdd_integration_test.go,features/orcamento.feature}` e os `_test.go`.
- **Alterados:** `internal/port/{incoming,outgoing}.go`, `config.go`, `bootstrap/run.go` (montagem e `seed`), `httpapi/server.go`, `httpapi/problem.go`, `api/openapi.yaml` (e o `api.gen.go`), `Makefile` (sqlc no `generate` e no `generate-check`, `seed`, `sqlcgen` no `COVER_EXCLUDE`), `compose.yaml` (`DEV_ROUTES_ENABLED`, serviço `seed` no profile `seed`), `.golangci.yml` (godog em `test-libraries`), `sonar-project.properties`, `go.mod`, `CLAUDE.md`, `README.md`, `docs/contexto/README.md` (D5 e D20).

</requirements>

<critical>

## 10. Restrições

- Nenhuma dependência fora da §8, e nada do sqlc no `go.mod` do serviço.
- Não editar `api.gen.go` nem `sqlcgen/` à mão.
- Nenhum evento, outbox ou fila: é a próxima spec. O catálogo do grupo não muda.
- O GET não grava: a expiração só é calculada.
- O `customer_id` não vai para a resposta, para o log nem para a mensagem de erro.
- As rotas `/v1/dev/*` ficam desligadas por padrão. O teste de configuração garante o padrão `false`.
- A migração `000002` precisa de revisão humana antes do merge.

## 11. Conformidade com as regras

| Regra (`.claude/rules/`) | Como é atendida |
|---|---|
| `projeto.md`: OpenAPI primeiro, DI por construtor, sqlc sem ORM, centavos, sem dados pessoais | §3.4, §2.1, §3.3, `money.Cents`, §6 |
| `arquitetura.md`: camadas, DTO na borda, erro → HTTP só no adapter, transação fora do handler | §2.1; `BudgetView`; `budgetProblem`; `ServiceOrderUnitOfWork` no adapter postgres |
| `dominio.md`: `New`/`Rehydrate`, Tell Don't Ask, campos não exportados, `now` como parâmetro, UUID v7 de fora | §3.2; `Items()` devolve `slices.Clone` |
| `banco.md`: `down`, `bigint`, `timestamptz`, `CHECK`/`UNIQUE`/`FK`, lock otimista, transação, erro do domínio | §3.3 |
| `api.md`: `/v1`, camelCase, problem+json, 400/404/409/500, exemplos | §3.4 e §3.5; 403 para papel sem permissão |
| `go.md` e `testes.md` | `context` primeiro; um teste por arquivo citando os RFs; fakes à mão; sem `time.Sleep` (relógio injetado) |
| **Desvio:** `banco.md` pede IDs em `uuid` | Só o do orçamento é nosso. Os da OS e do cliente vêm de fora, sem formato fixado no catálogo: `text` com `CHECK` |
| **Desvio:** licenças permissivas | MPL-2.0 só em teste, transitiva do godog (§8) |

</critical>

<notes>

## 12. Decisões e alternativas

| Decisão | Alternativa rejeitada | Motivo |
|---|---|---|
| Um ID por revisão, com `supersededAt` | Sobrescrever o orçamento da OS | Aprovar pelo ID garante a revisão que o cliente viu (escolha do usuário) |
| Expiração calculada na leitura | Gravar no GET ou numa rotina já | GET sem efeito colateral; a rotina vem com o evento |
| Lock consultivo por OS | Só restrições únicas | Sem ele, um `cancel` concorrente não vê o orçamento recém-criado |
| sqlc em `tools/go.mod` | `tool` no `go.mod`; binário baixado | Versão fixada sem inflar o `go.mod` (escolha do usuário) |
| `seed` como subcomando, pelos casos de uso | SQL com `psql` | Os dados passam pelas regras do domínio (escolha do usuário) |
| BDD na API real com Postgres | Casos de uso com fakes | Prova JWT, HTTP e banco juntos (escolha do usuário) |
| `GET /v1/budgets?serviceOrderId=` | `/v1/service-orders/{id}/budget` | É a rota do desenho do grupo (`billing-desenho.md` C.2) |
| Outro cliente recebe 404 também ao aprovar | 403 | Não revela que o orçamento existe |

## 13. Riscos

| Risco | Mitigação |
|---|---|
| O sqlc recusar o override para o `uuid` da biblioteca padrão | A task testa primeiro; senão, `pgtype.UUID` no `sqlcgen`, convertido no adapter |
| O `tools/go.mod` repetir as dependências do serviço | Aceito: só serve ao `go tool` |
| O grupo recusar o `customerId` no `priced` | A rota de dev cobre a demonstração; decidir antes da spec de eventos |
| O formato do ID da OS e do cliente mudar | `text` com limite de tamanho aceita UUID e outros formatos |
| Vencido fica `PENDING_APPROVAL` no banco até a spec de eventos | Toda leitura usa `Status(now)`; nada filtra por estado no SQL |
| 48 h passarem dos 7 dias da OS | Em aberto no PRD; não muda o Billing |

</notes>
