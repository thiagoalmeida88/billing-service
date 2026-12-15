# Task 4.0: Request ID, log de acesso e Recover

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 3.0 · **Requisitos:** RF-06, RF-04

<task>Toda requisição tem um request ID e gera uma linha de log JSON, e um pânico vira 500 em problem+json.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, toda requisição tem um ID que volta em `X-Request-Id` e gera uma linha de log JSON com o resultado. Um pânico num handler vira 500 em problem+json, em vez de derrubar a conexão. Nenhum log traz token, corpo ou dado pessoal.

<requirements>

### Business

- RF-06: o `X-Request-Id` volta na resposta e o log traz ID, método, rota, status e duração, sem token, corpo ou dado pessoal.
- RF-04: um pânico num handler responde 500 com corpo genérico.

### Technical

- Campos, níveis e o que nunca registrar: TechSpec §6.
- Ordem dos middlewares: TechSpec §2.2.
- Pânico → 500: TechSpec §3.5.

</requirements>

## Subtarefas

- [ ] 4.1 `RequestID`: aceita `X-Request-Id` se tiver até 128 caracteres de `[A-Za-z0-9._-]`; senão, gera um com `uuid.NewV7()`, do pacote `uuid` da **biblioteca padrão** (Go 1.27). Grava o ID no contexto e no cabeçalho da resposta.
- [ ] 4.2 `AccessLog(logger)`: uma linha `http_request` com `request_id`, `method`, `route`, `status` e `duration_ms`. Nível `info`; `error` quando o status for 5xx. Usar um `ResponseWriter` que guarda o status.
- [ ] 4.3 Capturar `route`: o `ServeMux` grava `r.Pattern` na requisição que **ele** recebe. O `AccessLog` põe no contexto um registro mutável, e o `ProblemFallback`, que envolve o mux, copia o `r.Pattern` para esse registro depois de chamar o mux. Comprove com teste que o valor chega mesmo com middlewares que copiam a requisição (`r.WithContext`) no meio.
- [ ] 4.4 `Recover(logger)`: `recover()` → 500 problem+json genérico; registra o valor do pânico e o `request_id` em nível `error`. Sem stack trace na resposta.
- [ ] 4.5 Montar a cadeia na ordem da TechSpec §2.2: `RequestID → AccessLog → Recover → [Authenticate, na 5.0] → ProblemFallback → mux`, numa função do `httpapi` que o `bootstrap` usa.
- [ ] 4.6 Atualizar `.claude/rules/arquitetura.md`: o domínio usa o `uuid` da biblioteca padrão, e não o `google/uuid` (TechSpec §12 e §9). Ajustar o `depguard` se ele citar o `google/uuid`.

<critical>

- Nenhuma dependência nova: o UUID vem do pacote `uuid` da biblioteca padrão, não do `google/uuid`.
- Não registrar cabeçalhos, corpo nem claims.
- Não expor stack trace na resposta.
- Não implementar autenticação (5.0).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] `X-Request-Id: abc-123` volta igual na resposta e aparece no log (RF-06)
- [ ] `X-Request-Id` com quebra de linha ou mais de 128 caracteres é trocado por um UUID v7 (RF-06)
- [ ] O log de uma requisição com `Authorization: Bearer xyz` não contém `xyz` (RF-06, RNF-04)
- [ ] Um pânico num handler gera 500 problem+json e uma linha `error` com o `request_id` (RF-04)
- [ ] Nenhuma dependência nova no `go.mod`
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/04.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `RequestID`: ID válido ecoado; ausente → gerado e válido como UUID v7; inválido → trocado | RF-06 |
| Unitário | `AccessLog` com o logger escrevendo num `bytes.Buffer`: decodificar o JSON e conferir os campos; `route` = `GET /v1/health`; `route` vazio no 404 | RF-06 |
| Unitário | `AccessLog`: nível `error` em 500 | RF-06 |
| Unitário | `AccessLog`: o log não contém o valor de `Authorization` nem o corpo | RF-06 |
| Unitário | `Recover`: handler que entra em pânico → 500 problem+json; log com `request_id` | RF-04 |

## Arquivos

- **Criar:** `internal/adapter/primary/httpapi/{requestid,accesslog,recover}.go` e os respectivos `_test.go`
- **Alterar:** `internal/adapter/primary/httpapi/problem.go` (captura do `r.Pattern`), `internal/bootstrap/run.go`, `.claude/rules/arquitetura.md`, `.golangci.yml` (se necessário)

<notes>

## Notas da execução

</notes>
