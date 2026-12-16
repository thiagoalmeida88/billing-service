# Task 4.0: Request ID, log de acesso e Recover

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 3.0 · **Requisitos:** RF-06, RF-04

<task>Toda requisição tem um request ID e gera uma linha de log JSON, e um `panic` vira 500 em problem+json.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, toda requisição tem um ID que volta em `X-Request-Id` e gera uma linha de log JSON com o resultado. Um `panic` (a forma como o Go interrompe o código diante de um erro inesperado) num handler vira 500 em problem+json, em vez de derrubar a conexão. Nenhum log traz token, corpo ou dado pessoal.

<requirements>

### Business

- RF-06: o `X-Request-Id` volta na resposta e o log traz ID, método, rota, status e duração, sem token, corpo ou dado pessoal.
- RF-04: um `panic` num handler responde 500 com corpo genérico.

### Technical

- Campos, níveis e o que nunca registrar: TechSpec §6.
- Ordem dos middlewares: TechSpec §2.2.
- `panic` → 500: TechSpec §3.5.

</requirements>

## Subtarefas

- [x] 4.1 `RequestID`: aceita `X-Request-Id` se tiver até 128 caracteres de `[A-Za-z0-9._-]`; senão, gera um com `uuid.NewV7()`, do pacote `uuid` da **biblioteca padrão** (Go 1.27). Grava o ID no contexto e no cabeçalho da resposta.
- [x] 4.2 `AccessLog(logger)`: uma linha `http_request` com `request_id`, `method`, `route`, `status` e `duration_ms`. Nível `info`; `error` quando o status for 5xx. Usar um `ResponseWriter` que guarda o status.
- [x] 4.3 Capturar `route`: o `ServeMux` grava `r.Pattern` na requisição que **ele** recebe. O `AccessLog` põe no contexto um registro mutável, e o `ProblemFallback`, que envolve o mux, copia o `r.Pattern` para esse registro depois de chamar o mux. Comprove com teste que o valor chega mesmo com middlewares que copiam a requisição (`r.WithContext`) no meio.
- [x] 4.4 `Recover(logger)`: `recover()` → 500 problem+json genérico; registra o valor do `panic` e o `request_id` em nível `error`. Sem stack trace na resposta.
- [x] 4.5 Montar a cadeia na ordem da TechSpec §2.2: `RequestID → AccessLog → Recover → [Authenticate, na 5.0] → ProblemFallback → mux`, numa função do `httpapi` que o `bootstrap` usa.
- [x] 4.6 Atualizar `.claude/rules/arquitetura.md`: o domínio usa o `uuid` da biblioteca padrão, e não o `google/uuid` (TechSpec §12 e §9). Ajustar o `depguard` se ele citar o `google/uuid`.

<critical>

- Nenhuma dependência nova: o UUID vem do pacote `uuid` da biblioteca padrão, não do `google/uuid`.
- Não registrar cabeçalhos, corpo nem claims.
- Não expor stack trace na resposta.
- Não implementar autenticação (5.0).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] `X-Request-Id: abc-123` volta igual na resposta e aparece no log (RF-06)
- [x] `X-Request-Id` com quebra de linha ou mais de 128 caracteres é trocado por um UUID v7 (RF-06)
- [x] O log de uma requisição com `Authorization: Bearer xyz` não contém `xyz` (RF-06, RNF-04)
- [x] Um `panic` num handler gera 500 problem+json e uma linha `error` com o `request_id` (RF-04)
- [x] Nenhuma dependência nova no `go.mod`
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/04.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `RequestID`: ID válido ecoado; ausente → gerado e válido como UUID v7; inválido → trocado | RF-06 |
| Unitário | `AccessLog` com o logger escrevendo num `bytes.Buffer`: decodificar o JSON e conferir os campos; `route` = `GET /v1/health`; `route` vazio no 404 | RF-06 |
| Unitário | `AccessLog`: nível `error` em 500 | RF-06 |
| Unitário | `AccessLog`: o log não contém o valor de `Authorization` nem o corpo | RF-06 |
| Unitário | `Recover`: handler que gera `panic` → 500 problem+json; log com `request_id` | RF-04 |

## Arquivos

- **Criar:** `internal/adapter/primary/httpapi/{requestid,accesslog,recover}.go` e os respectivos `_test.go`
- **Alterar:** `internal/adapter/primary/httpapi/problem.go` (captura do `r.Pattern`), `internal/bootstrap/run.go`, `.claude/rules/arquitetura.md`, `.golangci.yml` (se necessário)

<notes>

## Notas da execução

**Concluída em 2026-12-15.** `make check` passou: 89 testes e cobertura de 98,1%.

**Decisões:**
- **`panic` depois de a resposta começar:** não dá mais para mandar 500. O `Recover` registra o erro e corta a conexão, para o cliente não tomar uma resposta incompleta por sucesso.
- **Exceção à regra "sem `panic`":** para cortar a conexão, o `Recover` usa `panic(http.ErrAbortHandler)`, que é o mecanismo do `net/http`.
- **Método fora do padrão sai como `_OTHER` no log:** o `net/http` aceita qualquer token como método, e um cliente poderia gravar ali um texto longo ou um JWT.
- **Status 0 no log:** a conexão foi cortada antes de enviar qualquer resposta.
- **`route` vazio:** acontece no 404 e também no 405, porque o mux não grava a rota nesses casos.
- **`duration_ms` decimal:** sem isso, toda requisição abaixo de 1 ms sairia como 0.

**Além do pedido:**
- `statuswriter.go`, fora da lista da TechSpec §9: guarda o status já enviado, e os três middlewares precisam dele. Resolve também o `Flush` e o status 101, abertos na revisão 03.
- Stack trace no log do `panic`. Sem ele, não dá para achar a causa, porque o `Recover` impede o `net/http` de registrá-lo.

**Não mudaram:** `bootstrap/run.go`, que já usa o `NewHandler`, e `.golangci.yml`, que não citava o `google/uuid`. Conferido: no domínio, o lint aceita o `uuid` da biblioteca padrão e barra o `google/uuid`.

**Provas:** os testes pegaram os defeitos plantados numa cópia temporária. O binário de verdade, chamado com um token, não o registrou.

**Riscos aceitos:**
- O valor do `panic` vai inteiro para o log. **Nunca usar `panic` com token, claims ou dado pessoal.**
- O 500 do `panic` mantém cabeçalhos que o handler já definiu (`Cache-Control`, `ETag`, `Content-Encoding`). Tratar quando o primeiro handler os usar.

**Para a 5.0:** o `Authenticate` entra entre o `Recover` e as rotas. O 401 sai com `route` vazio, porque não chega ao mux.

**Desvios da TechSpec:** nenhum. **Migrações para revisão humana:** nenhuma.

</notes>
