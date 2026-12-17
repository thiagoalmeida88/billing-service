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

- [x] 6.1 Adicionar ao contrato `GET /v1/ready` (`security: []`), com respostas 200 e 503 (`Problem`) e exemplos. Rodar `make generate`.
- [x] 6.2 `internal/port/incoming.go` (`ReadinessChecker`) e `internal/port/outgoing.go` (`HealthProbe`), conforme a TechSpec §3.1.
- [x] 6.3 `internal/service/readiness.go`: `NewReadiness(timeout, probes...)`. Roda cada sonda com `context.WithTimeout`, junta os erros com `errors.Join` e acrescenta o nome da sonda a cada um.
- [x] 6.4 `internal/platform/database`: `NewPool(ctx, url)` com `pgxpool.New`, que **não** conecta na criação.
- [x] 6.5 `internal/adapter/secondary/postgres/pinger.go`: `Pinger` implementa `HealthProbe` com `pool.Ping(ctx)`. O pool entra como interface pequena (`Ping(ctx) error`), definida no próprio adapter.
- [x] 6.6 `httpapi.Server.GetReady`: chama o `ReadinessChecker`. Com erro, registra em `warn` (com `probe`) e responde 503 problem+json **sem** a mensagem interna.
- [x] 6.7 `bootstrap`: criar o pool, o `Pinger`, o `service.Readiness` (com `READINESS_TIMEOUT`) e passá-los ao `Server`. Fechar o pool **depois** que o `httpserver.Run` retornar.
- [x] 6.8 Adicionar `testify` v1.12.1 (se ainda não estiver) e `testcontainers-go` + `modules/postgres` v0.45.0, com a imagem `postgres:17-alpine`.

<critical>

- Não criar tabelas nem migrações (7.0).
- Sem retry no ping: a probe do Kubernetes já repete.
- Não importar o pgx fora de `internal/platform/database` e `internal/adapter/secondary/postgres`.
- As portas não usam tipos de biblioteca.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Com o banco de pé, `GET /v1/ready` → 200 (RF-02)
- [x] Com o banco parado, `GET /v1/ready` → 503 problem+json, sem a mensagem do pgx no corpo, em menos de `READINESS_TIMEOUT` + margem (RF-02)
- [x] Com o banco parado, `GET /v1/health` → 200 e o processo sobe normalmente (RF-01)
- [x] `internal/service` só importa `port` e a biblioteca padrão (`depguard`)
- [x] `make check` passa (incluindo `make test-integration`, que precisa do Docker)
- [x] Revisão aprovada (`reviews/06.md`)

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

**Concluída em 2026-12-15.** `make check` passou: 180 testes e cobertura de 98,3%.

**Decisões:**
- **`port.ProbeError`:** leva o nome da sonda separado do erro, para o campo `probe` do log. Acrescentado à TechSpec §3.1.
- **`ParseConfig` + `NewWithConfig`** em vez de `pgxpool.New`, que faz exatamente isso por dentro. Permite duas coisas:
  - limitar cada tentativa de conexão a 5 s (o padrão do pgx é de 2 minutos); `connect_timeout` na URL prevalece;
  - trocar o erro de `DATABASE_URL` inválida por um texto fixo, porque o pgx não garante que esconde a senha.
- **Fechamento do pool com prazo:** o pgx não tem limite e leva até 15 s numa conexão que travou. Um décimo do `SHUTDOWN_TIMEOUT` fica reservado para isso (TechSpec §4). Se não der tempo, sai o aviso `database_close_timeout`.
- **Testes de integração com `-p 1`:** em paralelo, dois pacotes disputaram a criação do contêiner de limpeza do testcontainers. A biblioteca só reconhece o texto de conflito do Docker oficial, e a falha apareceu no Kiri. O custo é compilar em sequência.

**Arquivos além da lista:**
- `Makefile` (`-p 1`).
- `internal/bootstrap/`: `run_test.go`, `run_integration_test.go` e `fake_postgres_test.go`, um Postgres falso que congela quando o teste manda.
- `internal/platform/database/pool_test.go`.
- `httpapi/auth.go` e `problem.go`: constantes dos caminhos e `newProblem`.
- `accesslog_test.go`, `auth_test.go` e `recover_test.go`: nova assinatura do `NewServer`.
- `httpserver/server.go` e o teste: o limite do `writeTimeout` passou a considerar o décimo do banco.

**Provas:**
- O binário foi chamado com um Postgres real no ar, congelado, parado e com senha errada. Congelado, o 503 saiu em 0,5 s, e o serviço se recuperou sozinho.
- Defeitos plantados numa cópia: um escapou (pool nunca fechado) e virou teste. No código corrigido, todos os que foram plantados de novo foram pegos.

**Para as próximas:**
- **7.0:** recusar subcomando desconhecido. Hoje `migrate up` é ignorado, e o serviço sobe.
- **9.0:** reavaliar o `-p 1` com o Docker oficial do CI.
- **Spec 002:** testar o encerramento com uma consulta demorada em andamento.
- **Segunda sonda:** rodar em paralelo ou com prazo total, porque duas travadas somariam 1 s, o limite padrão da probe do Kubernetes.

**Migrações para revisão humana:** nenhuma.

</notes>
