# Tasks: Orçamento

**Spec:** `002-orcamento` · [PRD](prd.md) · [TechSpec](techspec.md)

<task>Sete tasks que entregam o ciclo de vida do orçamento por REST, cada uma com `make check` passando ao final.</task>

Legenda: `[ ]` pendente · `[~]` em andamento · `[x]` concluída (com `make check` passando e revisão aprovada)

<critical>

- Uma task por vez, na ordem das dependências.
- Uma task só fica `[x]` com `make check` passando e a revisão aprovada.

</critical>

## Tasks

| Status | Task | Complexidade | Depende de | Paralela? | Revisão |
|---|---|---|---|---|---|
| [x] | [1.0 Domínio: dinheiro e orçamento](tasks/01-dominio-orcamento.md) | medium | — | — | [Aprovada com ressalvas](reviews/01.md) |
| [x] | [2.0 Portas e casos de uso](tasks/02-portas-casos-de-uso.md) | medium | 1.0 | não | [Aprovada com ressalvas](reviews/02.md) |
| [x] | [3.0 Banco: sqlc, migração e repositório](tasks/03-banco-sqlc-repositorio.md) | high | 2.0 | não | [Aprovada com ressalvas](reviews/03.md) |
| [x] | [4.0 API de consulta, aprovação e recusa](tasks/04-api-consulta-decisao.md) | high | 3.0 | não | [Aprovada com ressalvas](reviews/04.md) |
| [x] | [5.0 Rotas de desenvolvimento](tasks/05-rotas-desenvolvimento.md) | medium | 4.0 | sim, com 6.0 | [Aprovada com ressalvas](reviews/05.md) |
| [x] | [6.0 Seed de exemplo](tasks/06-seed.md) | low | 4.0 | sim, com 5.0 | [Aprovada com ressalvas](reviews/06.md) |
| [x] | [7.0 BDD e documentação](tasks/07-bdd-documentacao.md) | medium | 5.0 | sim, com 6.0 | [Aprovada com ressalvas](reviews/07.md) |

Revisão da spec inteira: [aprovada com ressalvas, na segunda rodada](reviews/final.md).

<requirements>

## Matriz de rastreio

| Requisito | Task(s) | Teste(s) que comprovam |
|---|---|---|
| RF-01 | 1.0, 2.0, 5.0 | 1.0: `TestNew/RF-01 ...` · `TestNewInvalid/RF-01 ...` · `TestNewAcceptsLimits` · `TestItemTypeValid` · 2.0: `TestPrice/RF-01 ...` · `TestPriceFailures/RF-01 ...` · 5.0: `TestDevRoutesCreate/RF-01 ...` · `TestDevRoutesAPI/RF-01 ...` |
| RF-02 | 1.0, 2.0, 3.0, 5.0, 7.0 | 1.0: `TestSupersede/RF-02 ...` · `TestCanBeReplaced/RF-02 ...` · `TestApprove/RF-02 ...` · `TestReject/RF-02 ...` · 2.0: `TestPrice/RF-02 ...` · `TestApproveOutcomes/RF-02 ...` · `TestPriceFailures/RF-02 ...` · 3.0: `TestBudgetStoreRoundTrip/RF-02 ...` · `TestBudgetStoreServiceOrder/RF-02 ...` · `TestRunMigrate` · 5.0: `TestDevRoutesCreate/RF-02 ...` · `TestDevRoutesAPI/RF-01 RF-02 ...` · `TestDevRoutesAPI/RF-02 RN-02 ...` · 7.0: `TestBudgetFeatures/RF-02 ...` |
| RF-03 | 1.0, 2.0, 4.0, 7.0 | 1.0: `TestOwnedBy/RF-03 ...` · 2.0: `TestGet/RF-03 ...` · `TestGetView/RF-03 ...` · `TestGetCurrent/RF-03 ...` · 4.0: `TestBudgetRoutes/RF-03 ...` · `TestBudgetRoutesActor/RF-03 ...` · `TestBudgetRoutesBadRequests/RF-03 ...` · `TestBudgetAPI/RF-03 ...` · 7.0: `TestBudgetFeatures/RF-03 ...` |
| RF-04 | 1.0, 2.0, 4.0, 7.0 | 1.0: `TestApprove/RF-04 ...` · `TestTransitionsRejectAZeroInstant/RF-04 ...` · 2.0: `TestApprove/RF-04 ...` · `TestApproveOutcomes/RF-04 ...` · 4.0: `TestBudgetRoutes/RF-04 ...` · `TestBudgetRoutesErrors/RF-04 ...` · `TestBudgetAPI/RF-04 ...` · `TestClock` · 7.0: `TestBudgetFeatures/RF-04 ...` |
| RF-05 | 1.0, 2.0, 4.0, 7.0 | 1.0: `TestReject/RF-05 ...` · `TestRejectWithInvalidReasonNamesTheField` · `TestRejectionReasonValid` · 2.0: `TestReject/RF-05 ...` · `TestGetView/RF-05 ...` · 4.0: `TestBudgetRoutes/RF-05 ...` · `TestBudgetRoutesErrors/RF-05 ...` · `TestBudgetAPI/RF-05 ...` · 7.0: `TestBudgetFeatures/RF-05 ...` |
| RF-06 | 1.0, 2.0, 4.0, 7.0 | 1.0: `TestStatus/RF-06 ...` · `TestApprove/RF-06 ...` · `TestRehydrateKeepsTheStoredStatusUntilTheDeadline` · `TestStoredStatusIgnoresTheValidity` · 2.0: `TestGetView/RF-06 ...` · `TestApproveOutcomes/RF-06 ...` · 4.0: `TestLoad/RF-06 ...` · `TestLoadInvalid/RF-06 ...` · `TestBudgetRoutesErrors/RF-06 ...` · `TestBudgetAPI/RF-06 ...` · 7.0: `TestBudgetFeatures/RF-06 ...` |
| RF-07 | 1.0, 2.0, 3.0, 5.0 | 1.0: `TestCancel/RF-07 ...` · 2.0: `TestCancel/RF-07 ...` · `TestCancelFailures/RF-07 ...` · `TestPrice/RF-07 ...` · 3.0: `TestBudgetStoreServiceOrder/RF-07 ...` · `TestBudgetStoreSerializesTheServiceOrder` · 5.0: `TestDevRoutesCancel/RF-07 ...` · `TestDevRoutesAPI/RF-07 ...` (inclui a corrida criar × cancelar) |
| RF-08 | 5.0, 6.0 | 5.0: `TestDevRoutesMiddleware/RF-08 ...` · `TestDevRoutesDisabledWithEncodedPath/RF-08 ...` · `TestDevRoutesRoles/RF-08 ...` · `TestLoadKeepsTheDevRoutesOffByDefault` · `TestLoadInvalid/RF-08 ...` · `TestRunWarnsWhenTheDevRoutesAreOn` · `TestBudgetAPI/RF-08 ...` · `TestDevRoutesAPI/RF-08 ...` · 6.0: `TestRunSeed/RF-08 ...` · `TestRunSeedErrors/RF-08 ...` · `TestRunUsage/RF-08 ...` · `TestRunInvalidDatabaseURL/RF-08 seed` · `TestLoadSeed/RF-08 ...` · `TestLoadSeedInvalid/RF-08 ...` |
| RN-01 | 1.0 | 1.0: `TestStatusValid` · `TestErrorsAreDistinctForRN01` · `TestApprove` · `TestReject` |
| RN-02 | 1.0, 2.0 | 1.0: `TestSupersede/RN-02 ...` · `TestCanBeReplaced/RN-02 ...` · 2.0: `TestPrice/RN-02 ...` |
| RN-03 | 1.0, 3.0 | 1.0: `TestSupersede/RN-03 ...` · 3.0: `TestBudgetStoreServiceOrder/RN-03 ...` |
| RN-04 | 1.0 | 1.0: `TestMul/RN-04 ...` · `TestNew/RN-04 ...` · `TestItemsReturnsACopy` |
| RNF-01 | 1.0, 3.0 | 1.0: `TestAdd/RNF-01 ...` · `TestMul/RNF-01 ...` · `TestNewInvalid/RNF-01 ...` · `TestRehydrateItemKeepsCentsForRNF01` · 3.0: `TestBudgetStoreRoundTrip/RNF-01 ...` |
| RNF-02 | 2.0, 3.0, 4.0 | 2.0: `TestApproveOutcomes/RNF-02 ...` (com fake) · 3.0: `TestBudgetStoreUpdate/RNF-02 ...` (Postgres real) · 4.0: `TestBudgetRoutesErrors/RNF-02 ...` · `TestBudgetAPI/RNF-02 ...` (pela API) |
| RNF-03 | 4.0, 5.0 | 4.0: `TestBudgetRoutesErrors/RNF-03 ...` · `TestBudgetRoutesBadRequests` · `TestBudgetRoutesWithoutIdentity` · 5.0: `TestDevRoutesCreate` · `TestDevRoutesCancel` · `TestDevRoutesWithoutIdentity` · `TestBodyLimit/... RNF-03 ...` |
| RNF-04 | 4.0, 5.0 | `make generate-check`, dentro do `make check` · 4.0: as quatro rotas em `api/openapi.yaml`, com exemplos · 5.0: as duas rotas de dev, com exemplos |
| RNF-05 | 2.0, 4.0, 5.0 | 2.0: `TestBudgetLogPrivacy` · 4.0: `TestBudgetRoutesKeepTheTokenOutOfTheLog` · `TestWithRequestID/RNF-05 ...` · `TestBudgetAPI/RNF-05 ...` · 5.0: `TestDevRoutesAPI/RNF-05 ...` |
| RNF-06 | 7.0 | 7.0: `TestBudgetFeatures` (cenários `RF-xx RNF-06 ...` de `orcamento.feature`), no `make check` |
| RNF-07 | todas | `make cover` · SonarCloud |

</requirements>

<notes>

- **Migração:** a `000002`, da task 3.0, precisa de revisão humana antes do merge.
- **Paralelismo:** a 5.0 e a 6.0 mexem no `internal/bootstrap/run.go` e no `compose.yaml`. Em paralelo, espere conflito nesses arquivos; em sequência, a ordem recomendada é 5.0 → 6.0 → 7.0.
- **Pendência externa:** o grupo aceitar o `customerId` em `os.service-order.priced` (PRD §10). Não bloqueia nenhuma task desta spec.

</notes>
