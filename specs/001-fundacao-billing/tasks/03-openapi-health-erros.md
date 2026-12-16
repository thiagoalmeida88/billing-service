# Task 3.0: Contrato OpenAPI, health e erros padronizados

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 2.0 · **Requisitos:** RF-01, RF-04, RNF-07

<task>O contrato OpenAPI gera o código HTTP, `GET /v1/health` responde e todo erro sai em problem+json.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, existe o contrato `api/openapi.yaml`, o código HTTP é gerado a partir dele e `GET /v1/health` responde 200. Todo erro (404, 405, 400 e 500) sai em `application/problem+json`. A partir daqui, toda rota nova nasce no contrato.

<requirements>

### Business

- RF-01: `GET /v1/health` responde 200, sem token e sem consultar o banco.
- RF-04: 404, 405, 400 e 500 saem em problem+json, sem detalhe interno no corpo.
- RNF-07: o contrato descreve as rotas com exemplos e erros, e o código HTTP sai dele.

### Technical

- Contrato e configuração do gerador: TechSpec §3.4.
- Tabela de erros: TechSpec §3.5.
- Por que o pacote é `httpapi`, e por que um wrapper e não o chi: TechSpec §12.
- Confira na documentação do oapi-codegen v2.9.0 os nomes exatos de `StdHTTPServerOptions` e `StrictHTTPServerOptions`, olhando o código gerado.

</requirements>

## Subtarefas

- [x] 3.1 `api/openapi.yaml` (OpenAPI 3.0.3) com `GET /v1/health` (`security: []`), o schema `Problem`, o `securitySchemes.bearerAuth` global e as respostas reutilizáveis `Unauthorized`, `NotFound`, `MethodNotAllowed` e `InternalError`, cada uma com exemplo. O `/v1/ready` entra na task 6.0.
- [x] 3.2 `api/oapi-codegen.yaml` conforme a TechSpec §3.4. Adicionar o oapi-codegen v2.9.0 pela diretiva `tool`. Alvo `make generate` (`go tool oapi-codegen -config api/oapi-codegen.yaml api/openapi.yaml`).
- [x] 3.3 Acrescentar ao `make check` a conferência do código gerado: rodar `make generate` e falhar se `internal/adapter/primary/httpapi/api.gen.go` mudar (`git diff --exit-code`, que também cobre arquivo novo não rastreado via `git status --porcelain`).
- [x] 3.4 `internal/adapter/primary/httpapi/server.go`: `Server` implementa `StrictServerInterface`, e `GetHealth` devolve `{"status":"ok"}`.
- [x] 3.5 `problem.go`: função que escreve problem+json (`type: about:blank`, `title` = texto do status, `status`, `detail` opcional, `instance` = caminho da requisição). Handlers de `RequestErrorHandlerFunc` (400) e `ResponseErrorHandlerFunc` (500 genérico; o erro vai para o log).
- [x] 3.6 `ProblemFallback(next http.Handler) http.Handler`: intercepta `WriteHeader(404|405)` quando o `Content-Type` ainda não é `application/problem+json` e troca o corpo em texto pelo problem+json, mantendo o cabeçalho `Allow` (TechSpec §3.5).
- [x] 3.7 No `bootstrap`: `HandlerWithOptions(NewStrictHandlerWithOptions(...))` sobre um `ServeMux`, envolto por `ProblemFallback`. A função que monta o handler fica no `httpapi` (ex.: `NewHandler(deps) http.Handler`), para os testes usarem a mesma cadeia.
- [x] 3.8 Trocar o glob de `.claude/rules/api.md` para `internal/adapter/primary/httpapi/**` (TechSpec §11).

<critical>

- Não editar `api.gen.go` à mão.
- Não adicionar `/v1/ready` (6.0) nem autenticação (5.0).
- Não trocar o `ServeMux` por chi ou outro roteador (TechSpec §12).
- Nenhuma regra de negócio no handler.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] `GET /v1/health` → 200 `{"status":"ok"}` (RF-01)
- [x] `GET /v1/nao-existe` → 404 em problem+json (RF-04)
- [x] `DELETE /v1/health` → 405 em problem+json, com `Allow: GET, HEAD` (RF-04)
- [x] Editar o `openapi.yaml` sem rodar `make generate` faz o `make check` falhar (RNF-07)
- [x] `api.gen.go` não foi editado à mão
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/03.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `httptest` sobre `NewHandler`: `GET /v1/health` → 200 e corpo | RF-01 |
| Unitário | Rota inexistente → 404 problem+json com `status` e `instance` | RF-04 |
| Unitário | `DELETE /v1/health` → 405 problem+json com `Allow` | RF-04 |
| Unitário | `RequestErrorHandlerFunc` → 400; `ResponseErrorHandlerFunc` → 500 sem a mensagem interna no corpo | RF-04 |
| Unitário | Handler que já escreveu problem+json 404 não é reescrito pelo `ProblemFallback` | RF-04 |

## Arquivos

- **Criar:** `api/openapi.yaml`, `api/oapi-codegen.yaml`, `internal/adapter/primary/httpapi/{api.gen,server,problem}.go` e os testes `server_test.go` e `problem_test.go`
- **Alterar:** `go.mod`, `Makefile`, `internal/bootstrap/run.go`, `.claude/rules/api.md`

<notes>

## Notas da execução

**Concluída em 2026-12-15.** `make check` passou: 48 testes e cobertura de 98,0%.

**Decisões:**
- **Três pontos de erro no gerador:** além dos dois citados na 3.5, o `StdHTTPServerOptions.ErrorHandlerFunc` trata o parâmetro inválido. O padrão dos três devolve a mensagem interna em texto puro, então todos foram trocados.
- **O 400 não vai para o log:** a mensagem do código gerado repete o valor enviado pelo cliente, que pode ser dado pessoal.
- **405 fora do `GET /v1/health` no contrato:** um GET nessa rota nunca dá 405. A resposta fica em `components`, e a descrição da API cita o 404 e o 405.
- **500 no `GET /v1/health`:** acrescentado ao contrato, que na TechSpec §3.4 lista só o 200.

**Desvio da subtarefa 3.3:** o `make generate-check` gera o código de novo e compara a soma do arquivo, em vez de usar o git. Com o git, o `make check` falharia até o primeiro commit, e o fluxo só permite commitar depois. Se o arquivo estiver desatualizado, a primeira execução falha e já deixa o arquivo certo. O `-o` do gerador não serve para comparar, porque o `output` da configuração vence.

**Provas feitas em cópia temporária:**
- O `generate-check` falha com contrato editado, com `api.gen.go` editado à mão e com contrato inválido.
- Defeitos plantados no `httpapi`: os testes não pegam dois, a troca de `routeOptions()` no `NewHandler` e o limite dos status 1xx.

**Conferido no binário de verdade:** 200, 404 e 405 com `Allow`.

**Para outras tasks:**
- **4.0:** incluir o `request_id` no log `request_failed`.
- **Primeira rota com corpo ou parâmetro (spec 002):** testar o 400 pelo `NewHandler` e conferir o limite de tamanho do corpo.
- **Decisão em aberto:** validar o contrato por completo no `make check` exige o kin-openapi como dependência direta (TechSpec §8).

**Migrações para revisão humana:** nenhuma.

</notes>
