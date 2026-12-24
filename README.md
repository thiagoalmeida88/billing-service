# billing-service

Microsserviço de **orçamento e pagamento** de uma oficina mecânica. Faz parte do Tech Challenge da Fase 4 da FIAP (16SOAT), junto com outros dois serviços: OS Service e Execução.

> **Situação atual:** estão implementados a fundação técnica ([spec 001](specs/001-fundacao-billing/prd.md)) e o ciclo de vida do orçamento por REST ([spec 002](specs/002-orcamento/prd.md)): criar, revisar, consultar, aprovar, recusar, expirar e cancelar. **Ainda não há eventos nem pagamento.** Até os eventos chegarem, a criação e o cancelamento são feitos por [rotas de desenvolvimento](#testar-o-orçamento-à-mão).

## O que o serviço faz

- Cria o orçamento quando a ordem de serviço (OS) é precificada.
- Registra aprovação, recusa e expiração do orçamento.
- Cobra por Pix no Mercado Pago (Checkout Transparente, API de Orders).
- Estorna o pagamento quando a OS é cancelada.
- Publica eventos para os outros serviços.

Ele **não** cadastra cliente, veículo ou estoque. Dos outros serviços, recebe só IDs e valores, sem dados pessoais.

## Arquitetura

### Entre os serviços

```mermaid
flowchart LR
  C[Cliente] -->|HTTPS + JWT| K[Kong]
  K --> B[Billing]
  OS[OS Service] <-->|eventos| Q{{Mensageria AWS}}
  B <-->|eventos| Q
  E[Execução] <-->|eventos| Q
  B --- PG[(PostgreSQL)]
  B -->|cobrança Pix e estorno| MP[Mercado Pago]
  MP -->|webhook| K
```

Cada serviço tem o próprio repositório e o próprio banco, e nenhum acessa o banco do outro. Os eventos seguem o formato CloudEvents 1.0.

### SAGA coreografada

Uma SAGA mantém a consistência entre serviços sem uma transação única: se uma etapa falha, as anteriores são desfeitas por compensações. O grupo escolheu a versão **coreografada**: cada serviço publica o que aconteceu e os outros reagem, sem um orquestrador central.

**Por quê:**

- **Menos acoplamento:** quem publica um evento não precisa saber quem o consome.
- **Sem ponto central de falha:** se um serviço cai, as mensagens esperam na fila até ele voltar.
- **Compensação simples:** todo desfazimento começa num só evento, `os.service-order.canceled`.

**O custo:** ninguém vigia o fluxo inteiro. Por isso, cada serviço controla os próprios prazos, e o histórico da OS mostra em que passo o fluxo está.

Para não perder nem duplicar eventos, o serviço usa *Transactional Outbox* (o evento é gravado na mesma transação da mudança de estado) e *inbox* (eventos repetidos são ignorados).

O fluxo completo e a lista de eventos estão no [catálogo de eventos](docs/contexto/catalogo-eventos.md).

### Dentro do serviço

Arquitetura hexagonal, sem framework. As regras de negócio não conhecem HTTP, banco nem Mercado Pago.

| Caminho | Conteúdo |
|---|---|
| `cmd/billing-api/` | Ponto de entrada |
| `internal/domain/` | Regras de negócio puras |
| `internal/port/` | Interfaces de entrada e de saída |
| `internal/service/` | Casos de uso |
| `internal/adapter/` | HTTP, Postgres, Mercado Pago e filas |
| `internal/platform/` | Configuração, log, servidor HTTP e conexão com o banco |
| `internal/bootstrap/` | Montagem das dependências |
| `api/openapi.yaml` | Contrato REST, a fonte da verdade da API |
| `db/` | Migrações e consultas do sqlc |
| `test/bdd/` | Cenários de aceite em Gherkin |
| `tools/` | `go.mod` à parte com o sqlc, para as dependências dele não entrarem no do serviço |

Essas pastas surgem conforme as tasks são implementadas.

## Stack

| Tema | Escolha |
|---|---|
| Linguagem | Go 1.27 |
| API | `net/http` + oapi-codegen, a partir do contrato OpenAPI |
| Banco | PostgreSQL, com pgx, sqlc e golang-migrate |
| Testes | testify, testcontainers e godog (BDD) |
| Qualidade | golangci-lint, govulncheck e SonarCloud, com cobertura mínima de 80% |
| Entrega | Docker, Kubernetes e GitHub Actions |

As versões e o motivo de cada dependência estão nas TechSpecs das specs [001](specs/001-fundacao-billing/techspec.md) e [002](specs/002-orcamento/techspec.md).

## Como rodar

**Pré-requisitos:** Docker com o Compose, e `make`. Para desenvolver, também o Go 1.27 e o [golangci-lint](https://golangci-lint.run).

**1. Defina as variáveis**, no shell ou num arquivo `.env` na raiz (ele já está no `.gitignore`):

| Variável | O que é |
|---|---|
| `POSTGRES_PASSWORD` | Senha do banco local |
| `JWT_SECRET` | Segredo que assina os tokens, com no mínimo 32 caracteres |
| `API_PORT` | Opcional: porta da API na sua máquina (padrão `8080`) |

Não há valor de exemplo de propósito. Para gerar um aleatório, use `openssl rand -hex 32`. No `.env`, um valor com caracteres especiais precisa ficar entre aspas simples.

As duas primeiras são exigidas por `make run`, `make seed`, `make smoke` e todo comando `docker compose`. Com `export`, valem só naquele terminal; com o `.env`, em qualquer um.

**2. Suba o ambiente:**

```bash
make run
```

Esse comando gera a imagem, sobe o Postgres, aplica as migrações e sobe a API.

**3. Confira**, em outro terminal:

```bash
curl -i localhost:8080/v1/ready
```

A resposta é `200` com `{"status":"ok"}`. Fora `/v1/health` e `/v1/ready`, toda rota responde `401` sem um JWT válido.

**Para parar,** use `Ctrl+C`. Os dados ficam num volume do Docker e continuam lá na próxima vez. Para apagar tudo, use `docker compose down --volumes`. Isso também é necessário **se você trocar a `POSTGRES_PASSWORD`**, porque o Postgres só lê a senha quando cria o banco.

### Comandos úteis

| Comando | Para quê |
|---|---|
| `make check` | Tudo o que o código precisa passar (precisa do Docker) |
| `make seed` | Com o `make run` no ar, carrega orçamentos de exemplo |
| `make generate` | Gera o código do contrato OpenAPI e o das consultas SQL |
| `go test -tags integration -v ./test/bdd/` | Roda só os cenários BDD |
| `make smoke` | Confere a imagem e o ambiente do zero, sem mexer no que o `make run` criou |
| `docker compose run --rm migrate migrate down` | Desfaz a última migração do banco local |

## Orçamento

Cada revisão da OS é um orçamento, com ID próprio. Ele nasce aguardando aprovação e termina aprovado, recusado, expirado (48 h sem resposta) ou cancelado. Só o cliente dono aprova ou recusa. Uma revisão maior substitui a anterior, menos quando a anterior já foi aprovada.

| Rota | Quem chama |
|---|---|
| `GET /v1/budgets/{budgetId}` e `GET /v1/budgets?serviceOrderId=` | Cliente dono, atendente ou administrador |
| `POST /v1/budgets/{budgetId}/approve` e `.../reject` | Cliente dono |
| `POST /v1/dev/budgets` | Atendente ou administrador, só em desenvolvimento |
| `POST /v1/dev/service-orders/{serviceOrderId}/cancel` | Atendente ou administrador, só em desenvolvimento |

Os corpos, os erros e os exemplos estão no [contrato OpenAPI](api/openapi.yaml).

| Variável do serviço | Padrão | Para quê |
|---|---|---|
| `BUDGET_VALIDITY` | `48h` | Validade de cada revisão, entre `1m` e `168h`. O `compose.yaml` não a repassa: o ambiente local usa o padrão |
| `DEV_ROUTES_ENABLED` | `false` | Liga as rotas `/v1/dev/*`. **Nunca em produção** |

### Testar o orçamento à mão

Com o ambiente no ar (`make run`), em outro terminal:

```bash
make seed
```

Os exemplos são do cliente `seed-customer-1`. Rodar de novo não duplica nada.

| OS | Estado |
|---|---|
| `seed-os-pending` | Aguardando aprovação |
| `seed-os-approved` | Aprovado |
| `seed-os-rejected` | Recusado |
| `seed-os-expired` | Expirado |
| `seed-os-canceled` | Cancelado |
| `seed-os-revised` | Revisão 1 recusada e revisão 2 aguardando aprovação |

Depois de 48 h, os que aguardavam aprovação aparecem expirados, e o seed não os renova. Para recomeçar, apague o banco com `docker compose down --volumes` e repita `make run` e `make seed`.

As rotas exigem um JWT. Para gerar tokens locais, com o `JWT_SECRET` exportado no shell, use a função `token`. Ela recebe as claims além de `iss` e `exp`, e o token vale 1 hora:

```bash
b64() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
token() {
  local header payload signature
  header=$(printf '{"alg":"HS256","typ":"JWT"}' | b64)
  payload=$(printf '{"iss":"techchallenge-app","exp":%d,%s}' "$(($(date +%s) + 3600))" "$1" | b64)
  signature=$(printf '%s.%s' "$header" "$payload" | openssl dgst -sha256 -hmac "$JWT_SECRET" -binary | b64)
  printf '%s.%s.%s' "$header" "$payload" "$signature"
}
CUSTOMER=$(token '"sub":"seed-customer-1","type":"customer"')
ATTENDANT=$(token '"sub":"local-attendant","role":"ATTENDANT"')

curl "localhost:8080/v1/budgets?serviceOrderId=seed-os-pending" -H "Authorization: Bearer $CUSTOMER"
```

Para criar e cancelar orçamentos, suba o ambiente com `DEV_ROUTES_ENABLED=true make run`:

```bash
curl -X POST localhost:8080/v1/dev/budgets -H "Authorization: Bearer $ATTENDANT" \
  -H 'Content-Type: application/json' \
  -d '{"serviceOrderId":"os-1","customerId":"seed-customer-1","revision":1,"items":[{"type":"SERVICE","referenceId":"svc-1","description":"Troca de óleo","quantity":1,"unitPriceCents":15000}]}'

curl -X POST localhost:8080/v1/dev/service-orders/os-1/cancel -H "Authorization: Bearer $ATTENDANT"
```

## Testes de aceite (BDD)

Os critérios de aceite de consulta, aprovação, recusa, expiração e nova revisão (RF-02 a RF-06) estão em [cenários Gherkin em português](test/bdd/features/orcamento.feature), executados com o godog contra a API real e um Postgres de verdade. Os passos só usam HTTP, e o relógio é adiantado no teste para vencer um orçamento. Eles rodam no `make check`.

## Qualidade

[![CI](https://github.com/thiagoalmeida88/billing-service/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/thiagoalmeida88/billing-service/actions/workflows/ci.yml)
[![Quality gate](https://sonarcloud.io/api/project_badges/measure?project=thiagoalmeida88_billing-service&metric=alert_status)](https://sonarcloud.io/summary/new_code?id=thiagoalmeida88_billing-service)
[![Cobertura](https://sonarcloud.io/api/project_badges/measure?project=thiagoalmeida88_billing-service&metric=coverage)](https://sonarcloud.io/summary/new_code?id=thiagoalmeida88_billing-service)

Todo PR para a `main` passa por três checks no GitHub Actions:

| Check | O que confere |
|---|---|
| `check` | `make check`: formatação, lint, testes unitários e de integração, cobertura mínima de 80%, vulnerabilidades e código gerado |
| `sonar` | Análise e cobertura no [SonarCloud](https://sonarcloud.io/summary/new_code?id=thiagoalmeida88_billing-service). Reprova se o quality gate falhar |
| `image` | `make smoke`: sobe o ambiente e confere a resposta da API, o tamanho da imagem (menos de 50 MB) e se ela roda sem root |

A cobertura não conta o código gerado, o `main` nem a montagem das dependências (`internal/bootstrap/`). O `main` e a montagem continuam na análise do SonarCloud.

## Como contribuir

O projeto usa *Spec-Driven Development* (SDD): primeiro se escreve o que será feito e como, e só depois o código. Cada etapa passa por aprovação humana.

1. **PRD:** o quê e por quê.
2. **TechSpec:** como.
3. **Tasks:** no máximo 10, cada uma com os próprios testes.
4. **Implementação:** uma task por vez, com revisão independente.
5. **QA:** cada requisito conferido na API de verdade.

As etapas são skills do Claude Code, descritas no [CLAUDE.md](CLAUDE.md). Uma task só está pronta quando `make check` passa e a revisão é aprovada.

## Documentação

| Documento | Para quê |
|---|---|
| [Specs](specs/) | PRD, TechSpec e tasks de cada funcionalidade |
| [Decisões do grupo](docs/contexto/README.md) | O que já foi decidido e o que está em aberto |
| [Desenho do Billing](docs/contexto/billing-desenho.md) | Endpoints, tabelas, Mercado Pago e resiliência |
| [Catálogo de eventos](docs/contexto/catalogo-eventos.md) | Eventos publicados e consumidos, falhas e compensações |
| [Contextos delimitados](docs/contexto/contextos-delimitados.md) | De onde vem cada serviço no monolito da Fase 3 |
| [Requisitos da Fase 4](docs/contexto/requisitos-fase4.md) | Resumo do enunciado |
