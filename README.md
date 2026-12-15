# billing-service

Microsserviço de **orçamento e pagamento** de uma oficina mecânica. Faz parte do Tech Challenge da Fase 4 da FIAP (12SOAT), junto com outros dois serviços: OS Service e Execução.

> **Situação atual:** em especificação. O repositório ainda **não tem código executável**. A [spec 001](specs/001-fundacao-billing/prd.md) define a fundação técnica, e a implementação segue as [tasks](specs/001-fundacao-billing/tasks.md).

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

As versões e o motivo de cada dependência da fundação estão na [TechSpec da spec 001](specs/001-fundacao-billing/techspec.md).

## Como rodar

Ainda não é possível. O ambiente local com Docker chega na [task 8.0](specs/001-fundacao-billing/tasks/08-dockerfile-ambiente-local.md), e esta seção será preenchida com ela.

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
