# Tasks: Fundação do Billing Service

**Spec:** `001-fundacao-billing` · [PRD](prd.md) · [TechSpec](techspec.md)

<task>Nove tasks que entregam a fundação do Billing, cada uma com `make check` passando ao final.</task>

Legenda: `[ ]` pendente · `[~]` em andamento · `[x]` concluída (com `make check` passando e revisão aprovada)

<critical>

- Uma task por vez, na ordem das dependências.
- Uma task só fica `[x]` com `make check` passando e a revisão aprovada.

</critical>

## Tasks

| Status | Task | Complexidade | Depende de | Paralela? | Revisão |
|---|---|---|---|---|---|
| [x] | [1.0 Base do módulo e qualidade](tasks/01-base-modulo-qualidade.md) | medium | — | — | [Aprovada](reviews/01.md) |
| [x] | [2.0 Servidor HTTP com graceful shutdown](tasks/02-servidor-http-graceful-shutdown.md) | low | 1.0 | não | [Aprovada com ressalvas](reviews/02.md) |
| [x] | [3.0 Contrato OpenAPI, health e erros padronizados](tasks/03-openapi-health-erros.md) | medium | 2.0 | não | [Aprovada com ressalvas](reviews/03.md) |
| [x] | [4.0 Request ID, log de acesso e Recover](tasks/04-request-id-log-recover.md) | medium | 3.0 | sim, com 5.0 e 6.0 | [Aprovada com ressalvas](reviews/04.md) |
| [x] | [5.0 Autenticação JWT](tasks/05-autenticacao-jwt.md) | medium | 3.0 | sim, com 4.0 e 6.0 | [Aprovada com ressalvas](reviews/05.md) |
| [x] | [6.0 Readiness com Postgres](tasks/06-readiness-postgres.md) | medium | 3.0 | sim, com 4.0 e 5.0 | [Aprovada com ressalvas](reviews/06.md) |
| [x] | [7.0 Migrações e subcomando migrate](tasks/07-migracoes-subcomando.md) | medium | 6.0 | não | [Aprovada com ressalvas](reviews/07.md) |
| [x] | [8.0 Dockerfile e ambiente local](tasks/08-dockerfile-ambiente-local.md) | medium | 7.0 | não | [Aprovada com ressalvas](reviews/08.md) |
| [x] | [9.0 CI com SonarCloud](tasks/09-ci-sonarcloud.md) | medium | 8.0 | não | [Aprovada com ressalvas](reviews/09.md) |

<requirements>

## Matriz de rastreio

| Requisito | Task(s) | Teste(s) que comprovam |
|---|---|---|
| RF-01 | 3.0, 6.0 | `TestNewHandler/RF-01 ...` · `TestNewPool/RF-01 ...` · `TestRunWithoutDatabase` · `TestRunWithDatabase` (integração) |
| RF-02 | 6.0 | `TestReadinessReady` · `TestNewHandler/RF-02 ...` · `TestGetReadyNotReady` · `TestRunWithoutDatabase` · `TestPingerCheck` e `TestRunWithDatabase` (integração) |
| RF-03 | 5.0 | `TestAuthenticateRejects` · `TestAuthenticateAccepts` · `TestAuthenticatePublicPaths` · `TestNewHandlerAuthPaths` · `TestRunAuthentication` |
| RF-04 | 3.0, 4.0 | `TestNewHandler/RF-04 ...` · `TestNewHandlerUnexpectedError` · `TestInvalidRequest` · `TestProblemFallback` · `TestRecover/RF-04 ...` |
| RF-05 | 1.0 | `TestLoad/RF-05 ...` · `TestLoadInvalid/RF-05 ...` |
| RF-06 | 4.0 | `TestRequestID` · `TestAccessLog` · `TestNewHandlerAccessLog` · `TestNewHandlerLogPrivacy` |
| RF-07 | 7.0 | `TestMigrations` · `TestNewMigratorErrors` · `TestLoadDatabaseURL` · `TestRunUsage` · `TestRunMigrateErrors` · `TestMigratorSteps`, `TestMigratorAcceptsTheSameURLAsTheAPI`, `TestMigratorFailure` e `TestRunMigrate` (integração) |
| RF-08 | 2.0, 6.0 | `httpserver`: `TestRun/RF-08 ...` · `bootstrap`: `TestRun/RF-08 ...` (sinais reais) e `TestRunClosesDatabase` |
| RF-09 | 8.0 | `make smoke` |
| RF-10 | 9.0 | CI no PR #3 · PR de teste #4, com cobertura abaixo de 80% |
| RNF-01 | 1.0, 3.0, 9.0 | `make check` · CI |
| RNF-02 | 1.0, 9.0 | `make cover` · SonarCloud |
| RNF-03 | 1.0 | `make lint` (`depguard`) |
| RNF-04 | 1.0, 4.0, 5.0, 6.0, 7.0, 8.0 | `TestLoadInvalid` (nenhum erro mostra segredo) · `TestNewHandlerLogPrivacy` · `TestNewHandlerAuthPrivacy` · `TestNewPool/RF-05 RNF-04 ...` · revisão |
| RNF-05 | 8.0, 9.0 | `make smoke` (tamanho e usuário da imagem) |
| RNF-06 | 1.0, 2.0, 6.0 | `TestLoadInvalid/RNF-06 ...` · `httpserver`: `TestRun/RNF-06 ...` · `TestClose` · `TestRunClosesDatabase` |
| RNF-07 | 3.0 | `make generate-check`, dentro do `make check` |

</requirements>

<notes>

As tasks 4.0, 5.0 e 6.0 mexem em arquivos diferentes, mas as três encaixam algo em `internal/bootstrap/`. Se forem feitas em paralelo, espere conflito de merge nesse arquivo. Em sequência, a ordem recomendada é 4.0 → 5.0 → 6.0.

</notes>
