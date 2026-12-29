# TechSpec: Pagamento

**Spec:** `003-pagamento` · **PRD:** [prd.md](prd.md) · **Status:** aprovada · **Data:** 2026-12-24

<task>Construir o agregado `Payment` com cobrança Pix pela API de Orders do Mercado Pago, webhook assinado e uma rotina na própria API que confere, cancela e estorna até o estado final.</task>

## 1. Resumo

O pagamento é um agregado à parte do orçamento, gravado na mesma transação quando um muda o outro. **Nenhuma transação fica aberta durante uma chamada ao Mercado Pago:** o serviço grava a intenção, chama e grava o resultado.

Depois de criada a cobrança, só a **conferência** a dá como paga, vencida, cancelada ou estornada, pelo que consultou no Mercado Pago. O webhook apenas a antecipa; o cancelamento da OS registra o pedido de desfazer e também a antecipa. Assim, aviso repetido, perdido ou fora de ordem segue o mesmo caminho.

<requirements>

**Business:** RF-01 a RF-08, RN-01 a RN-05 e RNF-01 a RNF-10 do PRD. O mapeamento fica na coluna "Requisitos" de §2.1 e §5.

**Technical:** as seções 2 a 9.

## 2. Arquitetura

### 2.1 Componentes

| Componente | Camada | Novo/alterado | Responsabilidade | Requisitos |
|---|---|---|---|---|
| `payment.Payment`, `Charge`, `Status`, `Email` | domain | novo | Transições, tentativas e valor exato | RF-01, RF-03, RF-05 a RF-07, RN-01 a RN-05 |
| `port.PaymentCases`, `PaymentNotifications`, `PaymentReconciler` | port | novo | Portas de entrada | RF-01 a RF-07 |
| `port.PaymentGateway`, `PaymentRepository` | port | novo | Portas de saída | RF-01, RF-03 a RF-07 |
| `port.ServiceOrderTx` | port | alterado | Ganha as operações de pagamento | RF-05, RF-06 |
| `service.Payments` | service | novo | Casos de uso e conferência | RF-01 a RF-07 |
| `service.Budgets.Cancel` | service | alterado | Pede o desfazimento na mesma transação | RF-06 |
| `postgres.PaymentStore` e `BudgetStore` | adapter secundário | novo e alterado | SQL do pagamento e reserva de linhas | RNF-04 |
| `mercadopago.Gateway`, `Verifier` | adapter secundário | novo | SDK, circuit breaker, centavos ↔ decimal, assinatura | RF-01, RF-03, RNF-01, RNF-05 |
| `fakegateway.Gateway` | adapter secundário | novo | Simulador em memória | RF-08 |
| `reconciler.Worker` | adapter primário | novo | Chama a conferência em intervalos ou quando acordado | RF-04, RF-07 |
| `httpapi` | adapter primário | alterado | Rotas, webhook e simulação | RF-01 a RF-03, RF-08 |

### 2.2 Fluxo

```mermaid
sequenceDiagram
  participant C as Cliente
  participant H as httpapi
  participant S as service.Payments
  participant DB as postgres
  participant MP as Mercado Pago
  participant W as reconciler.Worker
  C->>H: POST /v1/payments
  H->>S: Create [PaymentCases]
  S->>DB: tx: orçamento aprovado? grava o pagamento
  S->>MP: CreateCharge [PaymentGateway]
  S->>DB: tx: grava a cobrança e o QR
  S-->>C: 201 com o QR
  MP->>H: webhook (assinatura válida)
  H->>S: Notify: conferir agora
  H-->>MP: 200
  W->>S: ReconcileDue [PaymentReconciler]
  S->>DB: reserva um pagamento vencido para conferência
  S->>MP: GetCharge
  S->>DB: tx: aplica o estado
```

## 3. Design

### 3.1 Portas

```go
// internal/port/incoming.go
type PaymentCases interface {
	Create(ctx context.Context, actor Actor, budgetID uuid.UUID, email payment.Email) (view PaymentView, created bool, err error)
	Get(ctx context.Context, actor Actor, id uuid.UUID) (PaymentView, error)
	GetByBudget(ctx context.Context, actor Actor, budgetID uuid.UUID) (PaymentView, error)
}
type PaymentNotifications interface {
	Notify(ctx context.Context, chargeID string) error // cobrança desconhecida: nil
}
type PaymentReconciler interface {
	ReconcileDue(ctx context.Context) (done int, err error) // até não haver mais o que conferir
	Reconcile(ctx context.Context, id uuid.UUID) (PaymentView, error)
}
```

```go
// internal/port/outgoing.go
type PaymentGateway interface {
	CreateCharge(ctx context.Context, in NewCharge) (payment.Charge, error)
	// FindCharge busca pela referência da tentativa: recupera a cobrança cuja resposta se perdeu.
	FindCharge(ctx context.Context, reference string, since time.Time) (payment.Charge, error)
	GetCharge(ctx context.Context, chargeID string) (payment.Charge, error)
	CancelCharge(ctx context.Context, chargeID, key string) error
	RefundCharge(ctx context.Context, chargeID, key string) error
}
type PaymentRepository interface {
	FindByID(ctx context.Context, id uuid.UUID) (*payment.Payment, error)
	FindByBudget(ctx context.Context, budgetID uuid.UUID) (*payment.Payment, error)
	Schedule(ctx context.Context, chargeID string, at time.Time) error
	ClaimDue(ctx context.Context, now, leaseUntil time.Time) (uuid.UUID, bool, error)
}
```

- `ServiceOrderTx` ganha `FindBudget`, `FindPayment`, `ListPayments`, `InsertPayment` e `UpdatePayment`.
- Erros da porta: `ErrGatewayUnavailable` (rede, prazo, 401, 403, 429, 5xx ou circuito aberto), `ErrChargeRejected` (400, 402 e 422), `ErrChargeConflict` (409 e 423) e `ErrChargeNotFound`.
- O `httpapi` define as interfaces `SignatureVerifier` e `PaymentSimulator`, que o bootstrap preenche.

### 3.2 Domínio

`payment.Charge` é o retrato da cobrança: ID, estado (`WAITING`, `PAID`, `EXPIRED`, `CANCELED`, `REFUNDED` ou `UNKNOWN`), valor pago, vencimento e QR.

| De | Acontece | Para |
|---|---|---|
| `PENDING` | paga, com o valor exato | `APPROVED` |
| `PENDING` com pedido de desfazer | paga, com qualquer valor | `REFUND_PENDING` |
| `PENDING` | vencida ou cancelada | `FAILED`, com motivo `EXPIRED` ou `CANCELED` |
| `PENDING` | OS cancelada | continua `PENDING`, com `undoRequestedAt`, até o Mercado Pago confirmar |
| `APPROVED` | OS cancelada | `REFUND_PENDING` |
| `FAILED` | paga (RN-05) | `REFUND_PENDING` |
| `REFUND_PENDING` | última tentativa falhou | `REFUND_FAILED` |
| Qualquer um, menos `REFUNDED` | estornada (o estorno no painel pode aparecer antes de o Billing ter visto o pagamento) | `REFUNDED` |

- **Métodos:** `New`, `Rehydrate`, `AttachCharge`, `Observe(charge, now)`, `RequestUndo(now)`, `ChargeMissing(now)`, `RefundAttemptFailed(now, max)`, `RejectAttempt(attempt)` e `OwnedBy`. Outra combinação não muda nada: aviso antigo não desfaz estado novo.
- **`Email`** valida formato e tamanho (até 254) e se mostra como `[redacted]` em `String` e `LogValue`.
- **Valor diferente (RN-04):** continua `PENDING`, registra `payment_amount_mismatch` e sai da conferência periódica. Um aviso ou o cancelamento da OS o traz de volta.
- **Pago sem valor legível:** continua `PENDING` e **na agenda**, com `payment_amount_unknown`, porque a resposta incompleta pode ser passageira. Até o valor chegar, a consulta ainda mostra o QR.
- **`nextCheckAt`** é a agenda: 1 min na cobrança aberta; de 1 min a 1 h, dobrando, no estorno; vazio nos estados finais. Uma cobrança vencida e sem desfecho é conferida cada vez menos, até de hora em hora. Um pagamento que falhou, mas cuja cobrança ainda aparece aberta, é conferido por 24 h (RN-05).

**Criar (RF-01):**
1. Na transação da OS, exige orçamento aprovado e insere o pagamento, ou lê o existente. Se já tem cobrança, devolve-a.
2. Se o pagamento já existia sem cobrança, chama `FindCharge` antes de criar: a resposta anterior pode ter se perdido.
3. Cria com a referência `<paymentID>-<tentativa>` e a chave `pay-<referência>`. A busca é pela referência: uma order morta de tentativa antiga não pode encerrar a atual, que a busca talvez ainda não mostre. Em `ErrChargeConflict`, usa `FindCharge`. Se não achar, outro pedido pode estar criando a cobrança: lê o pagamento a cada 250 ms, por até 6 s, e devolve a cobrança quando ela for gravada, ou 409 se a OS for cancelada nesse meio-tempo. Sem ela, busca mais uma vez e responde 503 **sem avançar a tentativa**. O mesmo conflito acontece com o cliente que repete o pedido com outro e-mail: o Mercado Pago responde 409 e sugere outra chave, mas trocá-la criaria uma segunda cobrança. A tentativa só avança com recusa definitiva, ou quando a order achada já morreu sem o cliente ter visto o QR.
4. Grava a cobrança. Se outro pedido já gravou uma diferente, cancela a que sobrou e registra `payment_charge_discarded`. Se a OS foi cancelada nesse meio-tempo, grava, agenda o desfazimento e responde 409.

Até a cobrança existir, o pagamento é "não encontrado" na consulta. O prazo total das chamadas é de 10 s, e o do pedido inteiro, com as gravações, de 13 s.

**Conferir (RF-03 a RF-07):** `ClaimDue` reserva **um** pagamento por vez, adiantando `nextCheckAt` em 1 min. Fora da transação, o serviço age e consulta; dentro, relê o pagamento e só aplica se a **versão** não mudou. Se mudou, descarta: a agenda traz de volta.

- Qualquer estado agendado: `GetCharge` e `Observe`. Os casos abaixo somam uma ação.
- `PENDING` com pedido de desfazer: `CancelCharge` antes. Se a cobrança ainda não foi gravada, `FindCharge` primeiro; não achada depois de 5 min, o pagamento falha como `CANCELED`.
- `PENDING` 5 min além do vencimento e ainda em aberto no Mercado Pago: `CancelCharge`, com motivo `EXPIRED`.
- `REFUND_PENDING`: `GetCharge` e, se ainda não estornada, `RefundCharge` com a chave `refund-<paymentID>-<tentativa>`. Estornada, encerra. **Todo o resto conta como tentativa que falhou:** Mercado Pago fora do ar, recusa, `ErrChargeConflict` (estorno em andamento ou já feito, que a consulta seguinte confirma) e cobrança que não aparece como paga. Assim, nenhum estorno fica pendente para sempre.
- Cobrança que o Mercado Pago não conhece: registra `payment_charge_not_found` e espaça a conferência, até de hora em hora. O pagamento não falha sozinho, porque a causa pode ser a credencial de outra conta, com o dinheiro já pago lá.
- `ErrChargeConflict` no `CancelCharge` (já cancelada, por exemplo) não é falha: vale o que o `GetCharge` seguinte mostrar.
- `FAILED` cancela o orçamento na mesma transação.

### 3.3 Modelo de dados

Migração `000003_payments` (`up` e `down`), tabela **`payments`**:

- `id uuid PK`; `budget_id uuid NOT NULL UNIQUE REFERENCES budgets` (RN-02); `amount_cents bigint CHECK > 0`; `status text CHECK IN` (os seis estados); `failure_reason text NULL CHECK IN ('EXPIRED','CANCELED')`, presente só em pagamento que falhou.
- `charge_id text NULL UNIQUE`; `charge_attempt int CHECK > 0`; `qr_code`, `qr_code_base64` e `ticket_url` `text NULL`.
- `refund_attempts int CHECK >= 0`; `next_check_at`, `expires_at`, `undo_requested_at`, `approved_at`, `failed_at`, `refunded_at` `timestamptz NULL`; `created_at timestamptz NOT NULL`; `version int`.
- `CHECK`: data obrigatória em cada estado. Índice parcial em `next_check_at WHERE next_check_at IS NOT NULL`.

O dono e a OS vêm do `budgets`, por `JOIN`. `ClaimDue` usa `FOR UPDATE SKIP LOCKED LIMIT 1`. `Schedule` também soma 1 em `version`, para um aviso não se perder durante uma conferência. Num estorno pendente ele não muda nada: cada conferência é uma tentativa, e avisos em sequência gastariam todas. O e-mail não tem coluna.

### 3.4 Contratos

**REST** (`api/openapi.yaml`, tags `payments`, `webhooks` e `dev`). As rotas com token também respondem 401; todas, 500.

| Rota | Respostas |
|---|---|
| `POST /v1/payments`, corpo `{budgetId, payerEmail}` | 201 · 200 (já existia) · 400 · 403 · 404 · 409 · 413 · 503 |
| `GET /v1/payments/{paymentId}` | 200 · 400 · 403 · 404 |
| `GET /v1/payments?budgetId=` | 200 · 400 · 403 · 404 |
| `POST /v1/webhooks/mercadopago?data.id=` (`security: []`) | 200 · 400 (cabeçalho ou parâmetro repetido) · 401 · 404 (simulador) |
| `POST /v1/dev/payments/{paymentId}/simulate`, corpo `{outcome: PAID\|EXPIRED\|CANCELED}` | 200 `Payment` · 400 · 403 · 404 · 409 · 413 |

- **`Payment`:** `id`, `budgetId`, `status`, `failureReason?`, `amountCents`, `createdAt`, `expiresAt` e, se houver, `approvedAt`, `failedAt`, `refundedAt`. `qrCode`, `qrCodeBase64` e `ticketUrl` só em `PENDING` sem pedido de desfazer.
- **Webhook:** usa só `data.id` da query, `x-signature` e `x-request-id`. **O corpo é ignorado**, porque a assinatura não o cobre.
- **Simulação:** muda o simulador e confere na hora. Cobrança que já não está aberta fica como está. Com o Mercado Pago ligado, responde 404.

**Eventos:** nenhum.

**Variáveis novas:**

| Variável | Padrão | Observação |
|---|---|---|
| `PAYMENT_GATEWAY` | — | `mercadopago` ou `fake`; obrigatória no `serve`. O `compose.yaml` usa `fake`. Com `fake`, `warn payment_gateway_fake` ao subir |
| `MP_ACCESS_TOKEN`, `MP_WEBHOOK_SECRET` | — | Segredos; obrigatórios com `mercadopago` |
| `MP_PIX_EXPIRATION` | `30m` | Entre `30m` e `24h` |
| `MP_SANDBOX_AUTO_APPROVE` | `false` | Manda `first_name = "APRO"`; `warn` ao subir. Nunca em produção |
| `REFUND_MAX_ATTEMPTS` | `10` | De 1 a 50. Dez dão cerca de 4 h |

### 3.5 Erros

| Erro | Resposta |
|---|---|
| Orçamento não aprovado | 409 `/problems/budget-not-approved` |
| `budget.ErrServiceOrderCanceled` | 409 `/problems/service-order-canceled`, já existente |
| E-mail inválido, ou `ErrChargeRejected` | 400, com `detail` fixo sobre `payerEmail`, sem o valor |
| `payment.ErrNotFound`, outro cliente ou cobrança ainda inexistente | 404 |
| `ErrGatewayUnavailable`, ou conflito sem cobrança encontrada | 503, com `Retry-After: 30` |
| Assinatura ausente ou inválida | 401, sem dizer o motivo |

## 4. Integrações externas

**Mercado Pago, API de Orders**, pelo SDK oficial (`pkg/order` e `pkg/webhook`):

| Tema | Decisão |
|---|---|
| Criação | `type: online`, `processing_mode: automatic`, `external_reference = <paymentID>-<tentativa>`, Pix com `expiration_time` em ISO 8601. O pagador leva só o e-mail |
| Prazo e retry | `http.Client` de 5 s no lugar do transporte padrão do SDK, que repetiria sozinho por até 46 s. Quem repete é o cliente ou a rotina |
| Circuit breaker | Abre com 5 falhas seguidas, por 30 s. Só contam `ErrGatewayUnavailable`; recusa e cancelamento do contexto, não |
| Busca | `GET /v1/orders` com `external_reference`, `begin_date` e `end_date`, até 30 dias. Entre várias, prefere a paga e depois a aberta. Uma order nova levou cerca de 9 s para aparecer (uma medição no *sandbox*) |
| Conflitos (409) | `idempotency_key_already_used` (mesma chave, corpo diferente), `order_already_refunded` e `order_already_canceled`. Todos viram `ErrChargeConflict` |
| Estados | `action_required`, `created` e `processing` → `WAITING`; `processed/accredited` → `PAID`; `expired`, ou `canceled` e `failed` com `expired` no detalhe → `EXPIRED`; demais `canceled` e `failed` → `CANCELED`; `refunded`, no status ou no detalhe → `REFUNDED`; resto → `UNKNOWN`, com `warn` |
| Assinatura | HMAC do SDK. Aceita o `data.id` como veio **ou** em minúsculas: a documentação do SDK diz que ele converte, e o código não converte |
| Erros | O adapter guarda só o status HTTP e a operação. O corpo do erro pode repetir o e-mail e nunca sai dele |

**Se cair:** criar cobrança responde 503; consultas, orçamento e cancelamento da OS seguem funcionando, porque nada deles chama o Mercado Pago.

**Rotina:** uma goroutine por pod, a cada 5 s, acordada também por `Notify` e pelo cancelamento da OS. No encerramento, para antes de o banco fechar, dentro do `SHUTDOWN_TIMEOUT`.

## 5. Testes

| Nível | O que cobre | Requisitos |
|---|---|---|
| Unitário | `payment`: tabela de transições, valor diferente, agenda, limite de tentativas, `Email` oculto | RF-03, RF-05 a RF-07, RN-01 a RN-05, RNF-02 |
| Unitário | `service.Payments` com fakes: autorização, resposta perdida, repetição com outro e-mail (409 não troca a chave), recusa, OS cancelada durante a criação, versão que mudou | RF-01 a RF-07 |
| Unitário | `mercadopago` contra `httptest`: corpo e chave enviados, estados, centavos, prazo, circuito, erro sem o e-mail; `Verifier` com vetores conhecidos | RF-01, RF-03, RNF-01 a RNF-03, RNF-05 |
| Unitário | `httpapi`: rotas, webhook 200 e 401, simulação desligada; `config`: variáveis condicionais | RF-02, RF-03, RF-08, RNF-06, RNF-07 |
| Unitário | `reconciler`: acorda, repete e para com o contexto | RF-04 |
| Integração | `PaymentStore`: restrições, reserva por duas rotinas, aviso durante a conferência | RNF-04 |
| Integração | Pedidos simultâneos de cobrança: uma só no gateway; cancelar × confirmar: um estorno só | RF-01, RF-06, RNF-04 |
| Integração | Banco e log sem o e-mail nem segredos | RNF-02, RNF-03 |
| BDD | `pagamento.feature`: pagamento, vencimento, cancelamento e estorno, com o simulador | RF-01, RF-05, RF-06, RF-08, RNF-08 |
| Manual (QA) | Cobrança, aprovação e cancelamento no *sandbox* | RNF-09 |

Dublês à mão: `fakePaymentRepository`, `fakePaymentGateway` e o `fakeUnitOfWork` ampliado. O BDD espera o estado com prazo, sem `time.Sleep` fixo.

## 6. Observabilidade

- **`info`:** `payment_created`, `payment_approved`, `payment_failed`, `payment_refund_requested`, `payment_refunded`, com `payment_id`, `budget_id`, `service_order_id`, `status` e `charge_id`.
- **`warn`:** `payment_amount_mismatch`, `payment_refund_attempt_failed` (com `attempt`), `payment_gateway_unavailable`, `payment_charge_discarded` (com `discarded_charge_id`), `payment_charge_not_found`, `payment_notice_unknown_charge` (com `charge_id`), `payment_amount_unknown`, `payment_cancel_refused`, `payment_reconcile_failed`, `mercadopago_unknown_status`, `mercadopago_unreadable_amount`, `payment_gateway_circuit` (com o novo estado), `payment_charge_unknown_status`, `webhook_signature_invalid`.
- **`error`:** `payment_refund_failed`, que pede ação manual.
- E-mail, QR, token, assinatura e corpo do Mercado Pago nunca vão para o log.

## 7. Sequência de implementação

1. Conferência no *sandbox* (§13): feita em 2026-12-24, sem mudar o fluxo.
2. `payment` (domínio).
3. Migração `000003`, consultas e `PaymentStore`.
4. Portas, `service.Payments` e a mudança no `Budgets.Cancel`, com fakes.
5. `fakegateway`, OpenAPI, rotas de cobrança e consulta, configuração.
6. `reconciler`, desligamento e rota de simulação.
7. `mercadopago`: gateway, circuit breaker e assinatura; rota do webhook.
8. BDD e documentação.

## 8. Dependências

| Biblioteca ou ferramenta | Versão | Licença | Por quê |
|---|---|---|---|
| `github.com/mercadopago/sdk-go` | v1.14.0 | MIT | SDK oficial: tipos da API de Orders e assinatura. Traz só o `google/uuid` (BSD-3), restrito ao SDK |
| `github.com/sony/gobreaker/v2` | v2.4.0 | MIT | Circuit breaker consagrado; o código de produção não traz outra dependência |

Conferido em 24/12/2026 no proxy de módulos e no código das duas. O `billing-desenho.md` cita o SDK 1.17.0, mas a versão mais nova publicada é a 1.14.0.

## 9. Arquivos

- **Criados:** `internal/domain/payment/`, `internal/service/payments.go`, `internal/adapter/secondary/postgres/payment_store.go`, `internal/adapter/secondary/{mercadopago,fakegateway}/`, `internal/adapter/primary/reconciler/`, `internal/adapter/primary/httpapi/{payments,webhook}.go`, `db/migrations/000003_payments.{up,down}.sql`, `db/queries/payments.sql`, `test/bdd/features/pagamento.feature` e os `_test.go`.
- **Alterados:** `internal/port/{incoming,outgoing}.go`, `service/budgets.go`, `postgres/budget_store.go`, `httpapi/{server,auth,dev,budget_problem}.go`, `config.go`, `bootstrap/{run,seed}.go`, `api/openapi.yaml` (e os gerados), `compose.yaml`, `.golangci.yml` (regras dos adapters novos; SDK e gobreaker só no `mercadopago`), `go.mod`, `test/bdd/bdd_integration_test.go`, `README.md`, `CLAUDE.md`, `docs/contexto/README.md` (D20 vale também para a OS aprovada e não paga).

</requirements>

<critical>

## 10. Restrições

- Nenhuma dependência fora da §8. Não editar `api.gen.go` nem `sqlcgen/` à mão.
- Nenhuma chamada ao Mercado Pago dentro de transação.
- O e-mail só existe na memória durante o `POST /v1/payments`: nunca em banco, log, erro ou resposta.
- O webhook não muda estado e não lê o corpo. A assinatura é validada antes de qualquer acesso ao banco.
- Os tipos do SDK não saem do adapter.
- Nenhum evento ou outbox: é a próxima spec.
- Credenciais reais nunca entram em teste, exemplo ou CI.
- A migração `000003` precisa de revisão humana antes do merge.

## 11. Conformidade com as regras

| Regra (`.claude/rules/`) | Como é atendida |
|---|---|
| `projeto.md`: OpenAPI primeiro, sqlc, centavos, segredos por variável, sem dados pessoais | §3.4, §3.3, conversão só no adapter, `Email` oculto, §10 |
| `arquitetura.md`: camadas; um adapter não importa outro | §2.1; `SignatureVerifier` e `PaymentSimulator` são interfaces do `httpapi`, montadas no bootstrap |
| `dominio.md`: `New`/`Rehydrate`, Tell Don't Ask, `now` como parâmetro | §3.2 |
| `banco.md`: `down`, `CHECK`, lock otimista, transação em mais de uma tabela | §3.3; pagamento e orçamento na mesma transação |
| `api.md`: problem+json; rota pública só com assinatura validada antes | §3.5 e §3.4 |
| `go.md` e `testes.md` | Erros com `%w`; fakes à mão; relógio injetado; goroutine com fim definido |
| **Desvio:** 503 fora da lista de status da `api.md` | Já usado na readiness; é o status certo para dependência fora do ar |

</critical>

<notes>

## 12. Decisões e alternativas

| Decisão | Alternativa rejeitada | Motivo |
|---|---|---|
| Webhook agenda a conferência | Conferir na requisição; tabela `webhook_events` do desenho do grupo | Um caminho só, naturalmente idempotente (escolha do usuário) |
| Rotina dentro da API | Processo separado; CronJob | Nada a mais para implantar, e o aviso a acorda na hora (escolha do usuário) |
| Timeout e circuit breaker | Só timeout | Falha rápida com o Mercado Pago fora (escolha do usuário) |
| 10 tentativas de estorno, cerca de 4 h | 5 ou 30 | Cobre instabilidade e avisa no mesmo dia (escolha do usuário) |
| Buscar por `external_reference` antes de repetir | Confiar só na chave de idempotência | Repetir a chave só devolve a mesma order se o corpo for igual; com outro e-mail, dá 409 |
| Versão conferida ao aplicar | Transação aberta durante a chamada | Não prende conexão do banco num serviço externo |
| Simulador em memória | Tabela de cobranças simuladas | Não leva dado de teste ao esquema de produção |

## 13. Riscos

| Risco | Mitigação |
|---|---|
| O *sandbox* aceita validade menor que os 30 min da documentação e não acusa valor inválido | O mínimo é imposto na configuração (`MP_PIX_EXPIRATION`) |
| O Pix vencido chegar como `canceled` ou `failed`, ou nem mudar | Os dois são mapeados; 5 min depois do vencimento, o Billing cancela. Conferir no QA com uma order de 10 min criada direto na API |
| Repetir a chave devolver 409 em vez da mesma order | Confirmado quando o e-mail muda. `FindCharge`, sem trocar a chave |
| A busca demorar a mostrar uma order recém-criada | Confirmado, cerca de 9 s. Pedidos simultâneos esperam a gravação do primeiro; sem ela, 503 e nova tentativa com a mesma chave; não cria outra |
| Aviso assinado com o `data.id` em maiúsculas ou minúsculas | Aceita as duas formas; testar com "Simular notificação" |
| Reiniciar a API perde as cobranças simuladas | Só no simulador; documentado no README. O pagamento aberto fica `PENDING`, conferido de hora em hora. Com mais de um pod, usar o *sandbox* |
| Um aviso capturado ser reenviado | Só provoca uma consulta a mais |
| Estorno feito no painel com a OS ativa | O pagamento fica `REFUNDED`, e o orçamento, aprovado; vai para o log |

</notes>
