# Task 6.0: Readiness com Postgres

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 3.0 · **Requisitos:** RF-02, RF-01

<task>`GET /v1/ready` reflete o estado do Postgres, passando por todas as camadas do hexágono.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, o serviço tem um pool de conexões com o Postgres e `GET /v1/ready` responde 200 quando o banco responde e 503 quando não responde. É a primeira passagem completa pelas camadas (adapter primário → porta de entrada → serviço → porta de saída → adapter secundário), e serve de modelo para as próximas specs.

<requirements>

### Business

- RF-02: `GET /v1/ready` responde 200 com o banco acessível e 503 sem ele, sem a mensagem interna no corpo.
- RF-01: com o banco fora, o processo sobe e `GET /v1/health` responde 200.

### Technical

- Portas e construtor: TechSpec §3.1. Fluxo: TechSpec §2.2.
- Postgres, timeout e ausência de retry: TechSpec §4.
- Erros: TechSpec §3.5. Logs: TechSpec §6.
- Confira na documentação do pgx v5.13.0 que o `pgxpool.New` não abre conexão na criação. O teste do RF-01 sem banco comprova isso.

</requirements>

## Subtarefas

- [ ] 6.1 Adicionar ao contrato `GET /v1/ready` (`security: []`), com respostas 200 e 503 (`Problem`) e exemplos. Rodar `make generate`.
- [ ] 6.2 `internal/port/incoming.go` (`ReadinessChecker`) e `internal/port/outgoing.go` (`HealthProbe`), conforme a TechSpec §3.1.
- [ ] 6.3 `internal/service/readiness.go`: `NewReadiness(timeout, probes...)`. Roda cada sonda com `context.WithTimeout`, junta os erros com `errors.Join` e acrescenta o nome da sonda a cada um.
- [ ] 6.4 `internal/platform/database`: `NewPool(ctx, url)` com `pgxpool.New`, que **não** conecta na criação.
- [ ] 6.5 `internal/adapter/secondary/postgres/pinger.go`: `Pinger` implementa `HealthProbe` com `pool.Ping(ctx)`. O pool entra como interface pequena (`Ping(ctx) error`), definida no próprio adapter.
- [ ] 6.6 `httpapi.Server.GetReady`: chama o `ReadinessChecker`. Com erro, registra em `warn` (com `probe`) e responde 503 problem+json **sem** a mensagem interna.
- [ ] 6.7 `bootstrap`: criar o pool, o `Pinger`, o `service.Readiness` (com `READINESS_TIMEOUT`) e passá-los ao `Server`. Fechar o pool **depois** que o `httpserver.Run` retornar.
- [ ] 6.8 Adicionar `testify` v1.12.1 (se ainda não estiver) e `testcontainers-go` + `modules/postgres` v0.45.0, com a imagem `postgres:17-alpine`.

<critical>

- Não criar tabelas nem migrações (7.0).
- Sem retry no ping: a probe do Kubernetes já repete.
- Não importar o pgx fora de `internal/platform/database` e `internal/adapter/secondary/postgres`.
- As portas não usam tipos de biblioteca.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] Com o banco de pé, `GET /v1/ready` → 200 (RF-02)
- [ ] Com o banco parado, `GET /v1/ready` → 503 problem+json, sem a mensagem do pgx no corpo, em menos de `READINESS_TIMEOUT` + margem (RF-02)
- [ ] Com o banco parado, `GET /v1/health` → 200 e o processo sobe normalmente (RF-01)
- [ ] `internal/service` só importa `port` e a biblioteca padrão (`depguard`)
- [ ] `make check` passa (incluindo `make test-integration`, que precisa do Docker)
- [ ] Revisão aprovada (`reviews/06.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `service.Readiness`: sem sondas → nil; sonda ok → nil; sonda com erro → erro com o nome; sonda que espera `ctx.Done()` → erro de prazo | RF-02 |
| Unitário | `Server.GetReady` com `fakeReadinessChecker`: nil → 200; erro → 503 problem+json sem o texto do erro | RF-02 |
| Integração | `Pinger` com o contêiner de pé → nil; depois de `container.Stop` → erro | RF-02 |
| Integração | Handler completo com pool apontando para uma porta fechada: `/v1/health` → 200, `/v1/ready` → 503 | RF-01, RF-02 |

Dublês à mão: `fakeReadinessChecker`, `fakeHealthProbe` (TechSpec §5). Testes de integração com `//go:build integration`.

## Arquivos

- **Criar:** `internal/port/{incoming,outgoing}.go`, `internal/service/readiness.go` e `readiness_test.go`, `internal/platform/database/pool.go`, `internal/adapter/secondary/postgres/pinger.go` e `pinger_test.go` (integração)
- **Alterar:** `api/openapi.yaml`, `internal/adapter/primary/httpapi/api.gen.go` (via `make generate`), `server.go` e `server_test.go`, `internal/bootstrap/run.go`, `go.mod`, `go.sum`

<notes>

## Notas da execução

</notes>
