# billing-service

Microsserviço de **orçamento e pagamento** da oficina mecânica (FIAP, Tech Challenge Fase 4). Faz parte de uma SAGA coreografada com o OS Service e o serviço de Execução.

- **Faz:** cria o orçamento quando a OS é precificada, registra aprovação, recusa e expiração, cobra por Pix no Mercado Pago (Checkout Transparente, API de Orders), estorna quando a OS é cancelada e publica eventos.
- **Não faz:** cadastro de cliente, veículo ou estoque. Recebe só IDs e valores, sem dados pessoais.

## Stack

Go · arquitetura hexagonal sem framework · `net/http` + oapi-codegen (OpenAPI primeiro) · PostgreSQL com pgx, sqlc e golang-migrate · slog · testify + testcontainers · godog (BDD) · golangci-lint com `depguard`.

## Mapa do repositório

| Caminho | Conteúdo |
|---|---|
| `cmd/billing-api/` | `main`, que só chama `bootstrap.Run` |
| `internal/domain/` | Regras de negócio puras (só stdlib) |
| `internal/port/` | Interfaces: `incoming.go` (o que o serviço oferece) e `outgoing.go` (o que ele precisa) |
| `internal/service/` | Casos de uso; implementam as portas de entrada |
| `internal/adapter/primary/` | Quem chama o serviço: HTTP, a rotina que confere os pagamentos (`reconciler/`) e, depois, consumidores de fila |
| `internal/adapter/secondary/` | O que o serviço chama: Postgres, Mercado Pago (`mercadopago/`), o simulador dele (`fakegateway/`) e, depois, SQS |
| `internal/platform/` | Transversal: config, log, servidor HTTP, conexão com o banco |
| `internal/bootstrap/` | Monta tudo (injeção por construtor, sem container) |
| `api/openapi.yaml` | Contrato REST: a fonte da verdade |
| `db/` | Migrações e consultas do sqlc |
| `test/bdd/` | Cenários Gherkin em português (godog), contra a API real |
| `tools/` | `go.mod` à parte com o sqlc, para as dependências dele não entrarem no do serviço |
| `specs/NNN-<slug>/` | Artefatos do fluxo SDD: PRD, TechSpec, tasks, revisões e QA |
| `docs/contexto/` | Decisões do grupo copiadas do planejamento (ver o README da pasta) |
| `.claude/` | Regras, skills, revisor e configurações do Claude Code |

## Fluxo de desenvolvimento (SDD)

Toda funcionalidade passa por estas etapas, com aprovação humana entre elas:

1. `/criar-prd <slug>`: o quê e por quê, com requisitos numerados e critérios de aceite.
2. `/criar-techspec <slug>`: como, sem repetir o PRD.
3. `/criar-tasks <slug>`: no máximo 10 tasks, cada uma com os próprios testes.
4. `/executar-task <slug> [N]`: implementa **uma** task e só a encerra com o revisor aprovando.
5. `/revisar <slug> [N]`: revisão independente, sem permissão para editar.
6. `/executar-qa <slug>`: confere cada requisito chamando a API de verdade.

**Nunca implementar fora desse fluxo** sem o usuário pedir explicitamente.

## Comandos

`make check` é a **definição de pronto**, e o CI roda o mesmo alvo. Ele executa: formatação, `go vet`, lint, testes unitários e de integração, cobertura ≥ 80%, `govulncheck` e conferência do código gerado.

Os alvos do Makefile são criados na task 1.0 da spec `001`:

| Alvo | Para quê |
|---|---|
| `make generate` | Gera o código do oapi-codegen e o do sqlc (`go tool -modfile=tools/go.mod sqlc`) |
| `make lint` | `golangci-lint` |
| `make test` | Testes unitários |
| `make test-integration` | Testes de integração e cenários BDD (precisa do Docker) |
| `make cover` | Relatório de cobertura |
| `make run` | Sobe o Postgres, aplica as migrações e sobe a API no Docker |
| `make seed` | Com o `make run` no ar, carrega um orçamento em cada estado |
| `make smoke` | Sobe o mesmo ambiente à parte, confere `/v1/ready`, o tamanho e o usuário da imagem, e derruba tudo |
| `make docker-build` | Gera a imagem do serviço |
| `make migrate-up` | Aplica as versões pendentes do esquema no banco da `DATABASE_URL` |
| `make migrate-down` | Desfaz a última versão do esquema |

`make run`, `make seed` e `make smoke` exigem duas variáveis, no shell ou num `.env` local: `POSTGRES_PASSWORD` e `JWT_SECRET`. O `.env` é de cada desenvolvedor: não ler nem criar.

Só o BDD: `go test -tags integration -v ./test/bdd/`.

Variáveis do orçamento e do pagamento:

| Variável | Padrão | Para quê |
|---|---|---|
| `BUDGET_VALIDITY` | `48h` | Validade de cada revisão, entre `1m` e `168h`. O `compose.yaml` não a repassa |
| `DEV_ROUTES_ENABLED` | `false` | Liga as rotas `/v1/dev/*`, que criam orçamento, cancelam a OS no lugar dos eventos e simulam o pagamento. **Nunca em produção** |
| `PAYMENT_GATEWAY` | nenhum | `fake` (simulador em memória, o do `compose.yaml`) ou `mercadopago`. Obrigatória no `serve` |
| `MP_ACCESS_TOKEN`, `MP_WEBHOOK_SECRET` | nenhum | Segredos, obrigatórios com `mercadopago`. Nunca em código, exemplo ou log |
| `MP_PIX_EXPIRATION` | `30m` | Validade do Pix, entre `30m` e `24h` |
| `MP_SANDBOX_AUTO_APPROVE` | `false` | O *sandbox* aprova o Pix sozinho. **Nunca em produção** |
| `REFUND_MAX_ATTEMPTS` | `10` | Tentativas de estorno, de 1 a 50 |

Os testes nunca chamam o Mercado Pago. A conferência no *sandbox* é manual, pelo roteiro do `README.md`.

## Contexto do projeto

@docs/contexto/README.md
