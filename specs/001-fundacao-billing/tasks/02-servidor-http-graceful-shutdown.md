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

- [ ] 2.1 `internal/platform/httpserver`: `Run(ctx context.Context, srv *http.Server, shutdownTimeout time.Duration) error`. Chama `ListenAndServe` numa goroutine; quando o `ctx` termina, chama `srv.Shutdown` com um contexto de prazo `shutdownTimeout`. `http.ErrServerClosed` não é erro. Se o prazo estourar, devolve o erro.
- [ ] 2.2 `New(addr string, h http.Handler) *http.Server` com `ReadHeaderTimeout` (exigido pelo `gosec`), `ReadTimeout`, `WriteTimeout` e `IdleTimeout`. Sugestão: 5 s, 10 s, 15 s e 60 s. Registre os valores escolhidos nas notas.
- [ ] 2.3 No `bootstrap.Run`: `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`, montar um `http.NewServeMux()` vazio e chamar `httpserver.Run`. Registrar `shutting_down` e `stopped` (TechSpec §6).
- [ ] 2.4 Alvo `make run`: `go run ./cmd/billing-api`, que usa as variáveis do ambiente de quem chama. A task 8.0 troca esse alvo pelo Compose.

<critical>

- Não criar rotas, contrato OpenAPI nem middlewares (3.0 em diante).
- Não conectar ao banco (6.0).
- Não usar `time.Sleep` nos testes.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] Uma requisição em andamento termina com 200 depois que o `ctx` é cancelado, e `Run` devolve `nil` (RF-08)
- [ ] Um handler que não termina faz `Run` devolver erro quando o prazo estoura, sem travar (RNF-06)
- [ ] `make run` com as variáveis definidas sobe o servidor, e Ctrl+C encerra com código 0
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/02.md`)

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

</notes>
