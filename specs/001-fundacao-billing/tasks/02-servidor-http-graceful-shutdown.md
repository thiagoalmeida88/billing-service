# Task 2.0: Servidor HTTP com graceful shutdown

**Spec:** `001-fundacao-billing` · **Complexidade:** low · **Depende de:** 1.0 · **Requisitos:** RF-08, RNF-06

<task>`billing-api` sobe um servidor HTTP e faz graceful shutdown ao receber SIGTERM.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, `billing-api` (modo `serve`, o padrão) sobe um servidor HTTP em `HTTP_ADDR`. Ao receber SIGTERM ou SIGINT, ele para de aceitar conexões, termina as requisições em andamento dentro de `SHUTDOWN_TIMEOUT` e sai com código zero. Ainda não há rotas: tudo responde 404, o que é esperado.

<requirements>

### Business

- RF-08: depois do SIGTERM, as requisições em andamento terminam e o processo sai com código 0.
- RNF-06: o encerramento respeita o prazo configurado, abaixo de 25 s.

### Technical

- Componente e responsabilidade: TechSpec §2.1 (`httpserver.Run`, `bootstrap.Run`).
- Prazo: `SHUTDOWN_TIMEOUT` (padrão de 20 s), TechSpec §3.4; o limite de 25 s vem do RNF-06.
- Risco do tráfego que ainda chega depois do SIGTERM: TechSpec §13 (fica para a spec de entrega).

</requirements>

## Subtarefas

- [x] 2.1 `internal/platform/httpserver`: `Run(ctx context.Context, srv *http.Server, shutdownTimeout time.Duration) error`. Chama `ListenAndServe` numa goroutine; quando o `ctx` termina, chama `srv.Shutdown` com um contexto de prazo `shutdownTimeout`. `http.ErrServerClosed` não é erro. Se o prazo estourar, devolve o erro.
- [x] 2.2 `New(addr string, h http.Handler) *http.Server` com `ReadHeaderTimeout` (exigido pelo `gosec`), `ReadTimeout`, `WriteTimeout` e `IdleTimeout`. Sugestão: 5 s, 10 s, 15 s e 60 s. Registre os valores escolhidos nas notas.
- [x] 2.3 No `bootstrap.Run`: `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`, montar um `http.NewServeMux()` vazio e chamar `httpserver.Run`. Registrar `shutting_down` e `stopped` (TechSpec §6).
- [x] 2.4 Alvo `make run`: `go run ./cmd/billing-api`, que usa as variáveis do ambiente de quem chama. A task 8.0 troca esse alvo pelo Compose.

<critical>

- Não criar rotas, contrato OpenAPI nem middlewares (3.0 em diante).
- Não conectar ao banco (6.0).
- Não usar `time.Sleep` nos testes.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Uma requisição em andamento termina com 200 depois que o `ctx` é cancelado, e `Run` devolve `nil` (RF-08)
- [x] Um handler que não termina faz `Run` devolver erro quando o prazo estoura, sem travar (RNF-06)
- [x] `make run` com as variáveis definidas sobe o servidor, e Ctrl+C encerra com código 0 (vale para o processo do serviço; ver as notas)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/02.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | Listener em `127.0.0.1:0`; handler bloqueado num canal; cancelar o `ctx`; liberar o handler; resposta 200 e `Run` = `nil` | RF-08 |
| Unitário | Handler que nunca termina; prazo curto (ex.: 50 ms); `Run` devolve erro de prazo | RNF-06 |
| Unitário | Endereço já em uso: `Run` devolve o erro do `ListenAndServe` | RF-08 |

Sem `time.Sleep`: sincronize com canais (o handler avisa que começou; o teste espera o aviso antes de cancelar). Use `select` com `time.After` só como limite de segurança do teste.

## Arquivos

- **Criar:** `internal/platform/httpserver/server.go` e `server_test.go`
- **Alterar:** `internal/bootstrap/run.go`, `Makefile`

<notes>

## Notas da execução

**Concluída em 2026-12-15.** `make check` passou: 30 testes e cobertura de 97,1%.

**Prazos do servidor:** `ReadHeaderTimeout` 5 s, `ReadTimeout` 10 s, `WriteTimeout` 15 s e `IdleTimeout` 60 s. O `WriteTimeout` fica abaixo do prazo padrão de encerramento (20 s), para a resposta em andamento caber nele.

**Decisões:**
- **`Close` depois do `Shutdown`:** quando o prazo estoura, o `Shutdown` desiste, mas não corta as conexões. O `Close` faz isso.
- **Segundo Ctrl+C:** encerra na hora, sem esperar o prazo.

**Além do pedido:**
- `ErrorLog` do servidor ligado ao slog, para os erros internos do `net/http` saírem em JSON (TechSpec §6).
- `internal/bootstrap/run_test.go`, que sobe o serviço e envia SIGTERM e SIGINT de verdade (RF-08).

**Critério do `make run`:** com Ctrl+C, o serviço encerra com código 0, mas o `make run` mostra `Error 1`. A causa é o `go run`, que marca saída 1 ao receber SIGINT, mesmo com o programa saindo com 0 (`cmd/go/internal/work/exec.go`, Go 1.27.5). Medido com Ctrl+C num terminal:

| Comando | Código de saída |
|---|---|
| Binário direto | 0 |
| `go run ./cmd/billing-api` | 1 |
| `make run` | encerrado pelo SIGINT, com `Error 1` |

O `go run` foi mantido, como pede a 2.4. No contêiner, quem recebe o sinal é o binário.

**Desvios da TechSpec:** nenhum.

**Para outras tasks:**
- **6.0:** ao fechar o pool do pgx, limitar a espera. O fechamento aguarda as conexões em uso e pode passar do prazo do RNF-06.

**Migrações para revisão humana:** nenhuma.

</notes>
