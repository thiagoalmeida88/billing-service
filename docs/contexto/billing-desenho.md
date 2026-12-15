# 04 — Microsserviço de Pagamento (Billing) em Go + Mercado Pago

> **[FATO]** = verificado na doc oficial ou no repositório, em 25/11/2026. **[SUGESTÃO]** = proposta nossa.

---

## Parte A — Stack e estrutura escolhidas (14/12/2026)

**Repositório:** `github.com/thiagoalmeida88/billing-service`, na conta pessoal de Thiago; os colegas entram como colaboradores. A D9 da pauta previa uma organização. Local: `/Users/pedu/dev/fiap/projects/billing-service`.

**Sem framework.** O Zord, o go-zero, o Kratos e o go-kit foram avaliados e descartados (motivos no ADR do repositório). A arquitetura hexagonal é montada com bibliotecas consagradas, e o `depguard` do golangci-lint garante as regras de camada.

| Camada | Escolha |
|---|---|
| Linguagem | Go 1.27.5; ferramentas fixadas com a diretiva `tool` do `go.mod` |
| HTTP | `net/http` + **oapi-codegen v2.9** (`std-http-server` + `strict-server`), a partir de `api/openapi.yaml` |
| Banco | PostgreSQL com **pgx v5.11**, **sqlc v1.31** e **golang-migrate v4.20** |
| Erros HTTP | `application/problem+json` (RFC 9457) |
| IDs | UUID v7 |
| Logs | `log/slog`; OpenTelemetry na S4 |
| Testes | `testing` + `testify`, fakes à mão, **testcontainers-go**, godog para BDD |
| Qualidade | golangci-lint 2.16 (com `depguard`), `govulncheck`, SonarCloud |
| Mensageria (próximo passo) | `aws-sdk-go-v2` (SQS/SNS) + CloudEvents; avaliar o Watermill |

```
billing-service/
  cmd/billing-api/              # main mínimo
  internal/domain/              # money, budget (só stdlib)
  internal/port/                # incoming.go, outgoing.go
  internal/service/             # casos de uso
  internal/adapter/primary/     # http (gerado pelo oapi-codegen + handlers)
  internal/adapter/secondary/   # postgres (sqlc); depois mercadopago e sqs
  internal/platform/            # config, logger, httpserver, database
  internal/bootstrap/           # injeção por construtor
  api/openapi.yaml  db/{migrations,queries,seed}/  specs/  docs/
```

**Processo:** kit SDD próprio para o Claude Code no repositório (`.claude/`): regras por pasta, as skills `/criar-prd`, `/criar-techspec`, `/criar-tasks`, `/executar-task`, `/revisar` e `/executar-qa`, e o revisor `task-reviewer`, que não pode editar arquivos. As skills de Go do `samber/cc-skills-golang` vêm habilitadas pelo `.claude/settings.json`.

---

## Parte B — Mercado Pago: Checkout Transparente com Pix (verificado em 14/12/2026)

**Decisão (14/12/2026):** o Billing cobra por **Pix via Checkout Transparente**, usando a **API de Orders** (`type: "online"`). O professor indicou o Checkout Transparente e disse que aceita qualquer produto do Mercado Pago. O QR dinâmico do link do PDF fica como alternativa (B.7).

**Por quê:**
1. **Dá para testar sem celular.** No sandbox, `payer.first_name = "APRO"` faz o Pix ser aprovado sozinho. O QR dinâmico exige o app do Mercado Pago logado como comprador de teste, lendo o QR.
2. **Sem cadastro prévio** de loja e caixa.
3. **O cliente continua vendo um QR** (`qr_code_base64`) e o "copia e cola" (`qr_code`), e paga com o app de qualquer banco.
4. **Sem frontend.** O cartão precisaria de token gerado pelo SDK JavaScript ou pelos Bricks; por isso fica fora.

Legenda: **[FATO]** = texto da documentação · **[CONFIRMAR]** = veio de trecho resumido da página ou há divergência; testar no sandbox na S1.

### B.1 Criar a cobrança Pix [FATO]

`POST https://api.mercadopago.com/v1/orders` · headers `Authorization: Bearer <ACCESS_TOKEN>` e `X-Idempotency-Key: <chave>`.

```json
{
  "type": "online",
  "processing_mode": "automatic",
  "external_reference": "<paymentId do Billing>",
  "total_amount": "150.00",
  "payer": { "email": "<e-mail informado pelo cliente>" },
  "transactions": {
    "payments": [{
      "amount": "150.00",
      "payment_method": { "id": "pix", "type": "bank_transfer" },
      "expiration_time": "PT30M"
    }]
  }
}
```

| Campo | Observação |
|---|---|
| `total_amount`, `amount` | **String** decimal. O Billing guarda centavos e converte só no adapter |
| `external_reference` | ID do pagamento no Billing (≤ 64, sem dados pessoais) |
| `payer.email` | **Obrigatório.** É dado pessoal: ver B.5 |
| `expiration_time` | Duração ISO 8601. Padrão 24 h; mínimo 30 min, máximo 30 dias [CONFIRMAR] |
| `processing_mode` | `automatic` (padrão). Não mandar `expiration_time` da order nesse modo |

**Resposta:** `id` da order; `status: "action_required"` e `status_detail: "waiting_transfer"`; em `transactions.payments[].payment_method`:
- `qr_code`: o "copia e cola" do Pix;
- `qr_code_base64`: a imagem do QR;
- `ticket_url`: página do Mercado Pago com o QR e as instruções.

### B.2 Consultar, cancelar e estornar

| Operação | Chamada | Observações |
|---|---|---|
| Consultar | `GET /v1/orders/{order_id}` | **Fonte da verdade** antes de mudar o estado [FATO] |
| Estornar | `POST /v1/orders/{order_id}/refund` | Corpo vazio = total; parcial com `amount` e o ID da transação. Até **180 dias** após a aprovação. **A conta precisa de saldo** [FATO] |
| Cancelar | `POST /v1/orders/{order_id}/cancel` (o SDK Go tem `Cancel`) | Só para order ainda não paga. A doc fala em modo `manual`; **testar no modo `automatic`** [CONFIRMAR]. Se não der, deixar expirar |

### B.3 Webhooks [FATO]

- Configuração: **Suas integrações → aplicação → Webhooks**, escolher Teste ou Produção, URL HTTPS e evento **"Order (Mercado Pago)"**. Ao salvar, o painel gera a **chave secreta**. O botão **"Simular notificação"** manda um teste.
- Corpo: `action` (ex.: `order.processed`), `type: "order"`, `data.id` (ID da order), `data.status`, `data.status_detail`. Order expirada chega com `status_detail: "expired"` [CONFIRMAR o `action` exato].
- **Assinatura:** header `x-signature: ts=<ms>,v1=<hex>` e header `x-request-id`. Manifesto **`id:<data.id em minúsculas>;request-id:<x-request-id>;ts:<ts>;`**, com **HMAC-SHA256** e comparação em tempo constante (`pkg/webhook.ValidateSignature` do SDK).
- Resposta: **HTTP 200 ou 201 em até 22 s**. Sem resposta, o Mercado Pago tenta de novo a cada 15 min.

### B.4 Testes no sandbox [FATO]

- Bastam as **credenciais de teste** da aplicação; contas de teste (comprador e vendedor) não são necessárias.
- **Pix aprovado:** criar a order com `payer.first_name = "APRO"`. Ela nasce `action_required` e passa sozinha para aprovada. Conferir com `GET /v1/orders/{id}` ou na aba "Pagamentos de teste".
- O sandbox **só simula a aprovação**. Expiração (mínimo de 30 min) e cancelamento ficam com o **gateway fake** e o endpoint de simulação (C.2), ou com o cancelamento pela API.
- **[SUGESTÃO]** Variável `MP_SANDBOX_AUTO_APPROVE=true` faz o adapter mandar `first_name = "APRO"`. Nunca ligada em produção.

### B.5 Dados pessoais: o e-mail do pagador [SUGESTÃO]

A regra do grupo é não trafegar dados pessoais entre os serviços. Proposta:
- o **cliente informa o e-mail** ao pedir a cobrança (`POST /v1/payments`, autenticado pelo JWT do CPF);
- o Billing repassa o e-mail **só** ao Mercado Pago, na mesma requisição;
- o e-mail **não é gravado** no banco, nem em eventos, nem em logs. Se o Mercado Pago falhar, o Billing responde 503 e o cliente tenta de novo.

Assim, o OS Service nunca precisa mandar esse dado.

### B.6 SDK Go oficial: `github.com/mercadopago/sdk-go` [FATO]

| Item | Valor |
|---|---|
| Licença | MIT |
| Última release | **1.17.0 (11/12/2026)** |
| `pkg/order` | `Create`, `Get`, `Process`, `Cancel`, `Capture`, `Refund`, `Search`. O `ConfigRequest` agora tem `online` **e** `qr` |
| `pkg/webhook` | `ValidateSignature` |

**[SUGESTÃO]** Usar o SDK no adapter secundário do Mercado Pago (criar, consultar, cancelar, estornar e validar o webhook). Os tipos do SDK **não saem do adapter**: a porta `PaymentGateway` usa tipos do Billing.

### B.7 Alternativa: QR dinâmico (link do PDF)

A página do PDF é do QR **legado**, que o Mercado Pago "descontinuará" (sem data); a versão atual é a mesma API de Orders com `type: "qr"`, `config.qr.mode: "dynamic"` e `config.qr.external_pos_id`. Exige **loja e caixa** cadastrados (`POST /users/{user_id}/stores` e `POST /v2/pos`), devolve `type_response.qr_data` (EMVCo), só permite estorno total e, no sandbox, só é pago lendo o QR com o app do Mercado Pago logado como comprador de teste. Como a porta `PaymentGateway` não depende do produto, a troca fica só no adapter.

---

## Parte C — Design do Billing Service (orçamento + pagamento) [SUGESTÃO]

### C.1 Responsabilidades

1. **Orçamento:** criar o orçamento a partir dos itens da OS (serviços e peças com valores vindos no evento `os.service-order.priced`), enviar para aprovação, registrar aprovação ou recusa e expirar orçamentos sem resposta.
2. **Pagamento:** criar a cobrança **Pix** no MP (Checkout Transparente, Orders API `type: online`), expor o QR (`qr_code`, `qr_code_base64`, `ticket_url`), receber o webhook, validar a assinatura, conciliar via `GET /v1/orders/{id}` e registrar o resultado.
3. **Compensações da SAGA**, ao receber `os.service-order.canceled`: cancelar o orçamento, cancelar a order no MP (se ainda não paga) e **estornar** (se `processed`).
4. **Publicar eventos** de orçamento e pagamento e **reagir** a `os.service-order.priced` e `os.service-order.canceled`.
5. **Não** conhece cliente, veículo nem estoque. Recebe só IDs e valores, sem dados pessoais, o que respeita a regra do MP.

### C.2 Endpoints REST (prefixo `/v1`, documentados em `openapi.yaml`)

| Método e rota | Quem chama | Descrição |
|---|---|---|
| `GET /v1/health` · `GET /v1/ready` | K8s | Liveness e readiness |
| `GET /v1/budgets/{id}` · `GET /v1/budgets?serviceOrderId=` | Front, OS Service | Consultar orçamento |
| `POST /v1/budgets/{id}/approve` · `POST /v1/budgets/{id}/reject` | Cliente (via Kong + JWT) | Aprovação ou recusa. Publica o evento correspondente |
| `POST /v1/payments` | Cliente (via Kong + JWT) | Cria a cobrança Pix do orçamento aprovado. Corpo: `budgetId` e `payerEmail` (B.5). Idempotente por `budgetId` |
| `GET /v1/payments/{id}` · `GET /v1/payments?budgetId=` | Front, OS | Status e QR do pagamento (`qrCode`, `qrCodeBase64`, `ticketUrl`) |
| `POST /v1/webhooks/mercadopago` | **Mercado Pago** (rota pública no Kong, sem JWT, com assinatura validada) | Recebe `order.*` |
| `POST /v1/dev/payments/{id}/simulate` | **Só em dev e homologação** (desligado por variável de ambiente) | Simula `processed`, `canceled` ou `expired` com o gateway fake. Útil para o **vídeo** e para o BDD |

> O orçamento é criado quando chega o evento `os.service-order.priced`, sem POST público. Se o grupo preferir, dá para expor também `POST /v1/budgets` para facilitar testes.

### C.3 Eventos (catálogo completo em `notion/03-catalogo-eventos.md`)

SAGA **coreografada**: o Billing não recebe comandos, ele reage a eventos. Envelope **CloudEvents 1.0**, com o ID da OS em `subject`. Nomes abaixo sem o prefixo `br.com.oficina.` e sem o sufixo `.v1`.

| Direção | Evento | `data` / reação |
|---|---|---|
| Reage a | `os.service-order.priced` | Cria o orçamento da `revision` recebida; a anterior deixa de valer |
| Reage a (compensação) | `os.service-order.canceled` | Cancela o orçamento; cancela a cobrança se ainda não paga, ou estorna se `processed` |
| Publica | `billing.budget.created` | `budgetId`, `revision`, `totalCents`, `validUntil` |
| Publica | `billing.budget.approved` / `rejected` / `expired` | `budgetId`, `revision`. Depois da aprovação, o cliente pede a cobrança (`POST /v1/payments`) |
| Publica | `billing.payment.approved` | `paymentId`, `budgetId`, `paidAmountCents`, `items[]`. **Vai para o OS e para a Execução** |
| Publica | `billing.payment.failed` | `paymentId`, `budgetId`, `reason`: `canceled` ou `expired` |
| Publica | `billing.payment.refunded` | `paymentId`, `refundedAt` |

O QR não vai em evento: o cliente consulta `GET /v1/payments`.

### C.4 Banco: PostgreSQL (SQL)

| Tabela | Campos-chave |
|---|---|
| `budgets` | `id` (ULID), `service_order_id`, `status` (`PENDING_APPROVAL`, `APPROVED`, `REJECTED`, `EXPIRED`, `CANCELED`), `total_cents`, `version` (lock otimista, aula 2.2), timestamps |
| `budget_items` | `budget_id`, `code`, `description`, `qty`, `unit_price_cents` |
| `payments` | `id` (UUID v7, que também vai como `external_reference`), `budget_id` (UNIQUE entre os ativos), `mp_order_id` (UNIQUE), `mp_transaction_id`, `status` (`PENDING`, `APPROVED`, `FAILED`, `REFUNDED`), `qr_code`, `ticket_url`, `expires_at`, `idempotency_key` (UNIQUE). **Sem o e-mail do pagador** (B.5) |
| `webhook_events` | `x_request_id` (UNIQUE), `mp_order_id`, `action`, `received_at`, `processed_at` |
| `outbox` | `id`, `type`, `payload` (o CloudEvents completo, com `traceparent`), `published_at`. É gravada **na mesma transação** da mudança de estado (Transactional Outbox, aula 2.1) |
| `inbox` (processed_events) | `source` + `event_id` (PK). Faz a **deduplicação** de eventos (aula 1.5) |
| `canceled_service_orders` | `service_order_id` (PK). Guarda cancelamentos que chegaram antes do `priced`, para não criar o orçamento |

Valores monetários em **centavos (int64)**. Converter para string decimal só no adapter do MP.

### C.5 Papel na SAGA (coreografada)

```mermaid
sequenceDiagram
  autonumber
  participant C as Cliente
  participant OS as OS Service
  participant B as Billing (Go)
  participant MP as Mercado Pago
  participant EX as Execução
  OS-->>B: os.service-order.priced (itens com preço)
  B-->>OS: billing.budget.created
  C->>B: POST /budgets/{id}/approve
  B-->>OS: billing.budget.approved
  C->>B: POST /v1/payments (budgetId, payerEmail)
  B->>MP: POST /v1/orders (type=online, pix, X-Idempotency-Key)
  MP-->>B: id + qr_code + qr_code_base64
  B-->>C: QR do Pix
  C->>MP: paga o Pix (app do banco)
  MP->>B: webhook order.processed (x-signature)
  B->>B: valida HMAC, dedupe, GET /v1/orders/{id}
  B-->>OS: billing.payment.approved
  B-->>EX: billing.payment.approved
  alt execução aceita
    EX-->>OS: execution.repair.started ... finished
  else execução recusa
    EX-->>OS: execution.repair.rejected
    OS->>OS: cancela a OS e libera as peças
    OS-->>B: os.service-order.canceled (COMPENSAÇÃO)
    B->>MP: POST /v1/orders/{id}/refund(s)
    B-->>OS: billing.payment.refunded
  end
```

| Falha | Compensação |
|---|---|
| Orçamento recusado ou expirado | O Billing só publica `budget.rejected` ou `budget.expired`. A OS segue aberta **com as peças reservadas**, e o atendente manda uma nova revisão do orçamento ou cancela a OS. As peças só são liberadas no cancelamento da OS (D20) |
| Pagamento `order.expired` ou `order.canceled` | O Billing cancela o próprio orçamento e publica `billing.payment.failed`. O atendente renegocia ou cancela a OS |
| Webhook não chega | Uma rotina do Billing consulta `GET /v1/orders/{id}` (reconciliação) e, se a order ainda estiver `action_required` depois do prazo, cancela no MP |
| Execução recusa ou falha | `repair.rejected` → o OS cancela a OS e publica `service-order.canceled` → o Billing estorna no MP → `payment.refunded` |
| Billing fora do ar | Os eventos ficam na fila SQS e são processados quando ele volta, sem duplicar graças ao inbox; o webhook do MP tenta de novo a cada 15 min |

> **Decisão em aberto:** pagar **antes** da execução (como no diagrama, em que a SAGA tem estorno como compensação, o que fica ótimo para o vídeo) ou **depois** da finalização (mais realista numa oficina, mas a compensação fica mais pobre).

### C.6 Idempotência (lista de verificação)

- [ ] **Saída para o MP:** `X-Idempotency-Key` determinística por tentativa (ex.: `pay-<paymentId>-<n>`) e `external_reference = paymentId`.
- [ ] **Eventos de entrada:** tabela `inbox` por `source` + `id`, na mesma transação do efeito; evento repetido é ignorado.
- [ ] **Fora de ordem:** `canceled` antes do `priced` não cria orçamento; pagamento aprovado depois do `canceled` é estornado.
- [ ] **Webhook:** responder 200 **rápido** (persistir em `webhook_events` e processar de forma assíncrona), deduplicar por `x-request-id` e por `(mp_order_id, status)`, **sempre consultar** `GET /v1/orders/{id}` antes de mudar o estado e ignorar transições inválidas (ex.: `approved` → `failed`).
- [ ] **Transições** de estado validadas no agregado (máquina de estados) com `version` (lock otimista).

### C.7 Resiliência

- Timeout e retry com backoff exponencial e jitter na chamada ao MP, **só** em operações idempotentes ou com chave de idempotência.
- Circuit breaker no adapter do MP (ex.: `sony/gobreaker`) e fallback para "pagamento pendente" com reconciliação depois.
- DLQ no SQS (`maxReceiveCount`) para mensagens que falharem N vezes.
- Probes de liveness e readiness, graceful shutdown (`context` + `signal.NotifyContext`).

### C.8 Testes exigidos (p.4) e como cumprir em Go

| Exigência | Como |
|---|---|
| Unitários | `testing` + `testify`. Serviços (casos de uso) com mocks das portas (`mockery` ou fakes escritos à mão), testes em tabela para a máquina de estados, `ValidateSignature` com vetores conhecidos |
| Integração | `//go:build integration` com PostgreSQL real (testcontainers-go ou service container no GitHub Actions) e SQS/SNS emulados (LocalStack ou Moto) |
| BDD | **`godog`**, com `features/pagamento.feature`: "Dado um orçamento aprovado, quando o MP notificar order.processed, então o pagamento fica APROVADO e o evento payment.approved é publicado" e o cenário de estorno. No sandbox, o cenário de aprovação roda contra o MP real com `first_name = "APRO"` (B.4); expiração e estorno com o gateway fake. O **fluxo completo** em BDD (p.4) pode ficar no OS Service ou num repositório e2e |
| Cobertura ≥ 80% | `go test ./... -coverprofile=coverage.out -covermode=atomic`, e no Sonar `sonar.go.coverage.reportPaths=coverage.out`. Excluir `cmd/**/main.go` e o código de ligação (wiring), com justificativa no README |
| Sonar no CI | SonarCloud (grátis para repositório público) ou o SonarQube que o grupo já usou na Fase 1. Quality Gate como check obrigatório do PR |
| Lint | `gofmt`, `go vet`, `golangci-lint` |

### C.9 Variáveis de ambiente

`MP_ACCESS_TOKEN`, `MP_WEBHOOK_SECRET`, `MP_PIX_EXPIRATION` (ex.: `PT30M`), `MP_SANDBOX_AUTO_APPROVE` (só em teste), `PAYMENT_GATEWAY=mercadopago|fake`, `DB_*`, `AWS_REGION`, `SQS_QUEUE_URL`, `SNS_TOPIC_ARN`, `AWS_ENDPOINT_URL` (só local), `OTEL_EXPORTER_OTLP_ENDPOINT`. Segredos ficam em Secret do K8s ou no SSM/Secrets Manager (o padrão da Fase 3 usava SSM), **nunca no repositório**.


---

## Parte D — Roteiro mínimo de Go (2 a 3 semanas, em paralelo) [SUGESTÃO]

| Semana | Estudo | Prática no serviço |
|---|---|---|
| 1 | **Tour of Go** (https://go.dev/tour): básico, métodos e interfaces, genéricos, concorrência · **How to Write Go Code** (https://go.dev/doc/code) · tutorial de módulos (https://go.dev/doc/tutorial/create-module) · **Go by Example** (https://gobyexample.com): structs, interfaces, errors, `context`, JSON, HTTP | Criar o módulo (`go mod init`), estrutura de pastas, `GET /v1/health`, primeiro domínio `Budget` com testes |
| 2 | **Effective Go** (https://go.dev/doc/effective_go) · Code Review Comments (https://go.dev/wiki/CodeReviewComments) · testes: https://go.dev/doc/tutorial/add-a-test e Table Driven Tests (https://go.dev/wiki/TableDrivenTests) · erros: https://go.dev/blog/go1.13-errors · context: https://go.dev/blog/context · acesso a banco: https://go.dev/doc/tutorial/database-access · chi (https://go-chi.io) · pgx (https://github.com/jackc/pgx) | Casos de uso, adapter do MP com gateway fake, testes em tabela, cobertura |
| 3 | SQS e SNS com o AWS SDK for Go v2 (https://docs.aws.amazon.com/sdk-for-go/v2/developer-guide/) · CloudEvents (https://cloudevents.io) · godog (https://github.com/cucumber/godog) · OpenTelemetry Go (https://opentelemetry.io/docs/languages/go/) · Dockerfile multi-stage (imagem final distroless ou scratch) | Consumidor e publicador, BDD, tracing, deploy |

**Conceitos de Go que mais aparecem neste serviço:** interfaces implícitas (portas e adaptadores), `error` como valor (`errors.Is/As`), `context.Context` em toda chamada de I/O, structs com tags `json`/`db`, goroutines para o consumidor, `defer` e transações, e testes em tabela.
