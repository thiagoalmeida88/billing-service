# 📨 Catálogo de eventos (rascunho v0.2)

**Status:** rascunho para discussão · **Congelar como v1 até:** 13/12 (fim da S1) · **Fonte da verdade depois de congelado:** repositório `oficina-contracts` (mudanças só via PR)
**Guardião:** dono da Execução

**Já decidido pelo grupo:** SAGA **coreografada** (D4) · **Transactional Outbox** · **SQS** como mensageria (D6) · **CloudEvents** como envelope e **AWS Glue Schema Registry** para os contratos (D8)

**Ainda é suposição deste rascunho:** SNS na frente das filas SQS (§2) · pagamento após a aprovação e antes do reparo (D5) · estoque no OS Service (D19) · peças liberadas só no cancelamento da OS (D20). Se a D5 ou a D19 mudar, o fluxo da §3 muda.

> **O que mudou da v0:** não existe mais orquestrador, então **não existem mais comandos** (`*.cmd.*`). Cada serviço publica o que aconteceu, e os outros reagem. Saiu também o RabbitMQ.

---

## 1. Envelope: CloudEvents 1.0

A mensagem inteira é um JSON no formato CloudEvents (modo estruturado). O que é específico do evento fica em `data`.

```json
{
  "specversion": "1.0",
  "id": "01JF8Z…",
  "source": "/oficina/billing-service",
  "type": "br.com.oficina.billing.payment.approved.v1",
  "subject": "<serviceOrderId>",
  "time": "2026-12-14T12:00:00Z",
  "datacontenttype": "application/json",
  "dataschema": "https://github.com/<org>/oficina-contracts/blob/main/schemas/billing.payment.approved/1.0.json",
  "causationid": "<id do evento que originou este>",
  "traceparent": "00-…",
  "data": {
    "paymentId": "01JF…",
    "budgetId": "01JF…",
    "paidAmountCents": 45000
  }
}
```

| Campo | Regra |
|---|---|
| `id` + `source` | Identificam o evento. **Reenvio mantém o mesmo `id`**, e é por esse par que o consumidor descarta repetidos |
| `type` | `br.com.oficina.<serviço>.<entidade>.<fato>.v<versão maior>`. O prefixo é sugestão; o padrão recomenda domínio invertido |
| `subject` | Sempre o **ID da OS**. É a correlação do fluxo: aparece nos logs como `correlationId` |
| `dataschema` | Aponta a versão exata do schema de `data` |
| `causationid` | Extensão nossa. Nomes de atributo em CloudEvents só aceitam **letras minúsculas e números**, então `causationId` é inválido |
| `traceparent` | Extensão oficial de rastreamento. Precisa ser gravado **junto com o evento na outbox**, senão o trace quebra ali |
| `data` | Dinheiro em **centavos, inteiro**. **Sem dados pessoais**, só IDs |

Não há mapeamento oficial de CloudEvents para SQS ou SNS. Os SDKs de JavaScript e Go ajudam a montar e ler o evento, mas o envio é feito com o SDK da AWS, com o JSON acima no corpo da mensagem.

---

## 2. Transporte: SQS, com SNS para distribuir

**Ponto para o grupo confirmar:** cada mensagem de uma fila SQS é processada por **um** consumidor. Na coreografia, o mesmo evento pode interessar a dois serviços (ex.: `payment.approved` vai para OS **e** Execução). Há duas saídas:

| Opção | Como fica | Avaliação |
|---|---|---|
| **SNS + SQS** | O serviço publica num tópico SNS, que copia para a fila de cada interessado | **Sugestão.** Quem publica não precisa saber quem consome. |
| Só SQS | O publicador envia uma cópia para a fila de cada consumidor | Funciona, mas todo consumidor novo exige mudar o publicador |

```mermaid
flowchart LR
  OS[OS Service] -->|outbox| T1([SNS os-events])
  B[Billing] -->|outbox| T2([SNS billing-events])
  EX[Execução] -->|outbox| T3([SNS execution-events])
  T1 --> QB[[SQS billing-queue]]
  T1 --> QE[[SQS execution-queue]]
  T2 --> QO[[SQS os-queue]]
  T2 --> QE
  T3 --> QO
  QB --> B
  QE --> EX
  QO --> OS
```

| Tema | Regra |
|---|---|
| Tópicos e filas | Um tópico por **produtor**, uma fila por **consumidor**, cada fila com a sua **DLQ** (`maxReceiveCount` = 5, a ajustar) |
| Assinatura | **Raw message delivery ligado**, para o CloudEvents chegar sem o envelope do SNS. Filtro pelo atributo de mensagem `type` |
| Tipo de fila | **Standard**. Pode entregar repetido e fora de ordem, por isso as duas regras abaixo |
| Repetido | Tabela ou coleção `inbox` com `source` + `id`, gravada na mesma transação do efeito |
| Fora de ordem | A máquina de estados do consumidor decide: evento de um passo já superado é ignorado; evento adiantado volta para a fila e é tentado de novo |
| Publicação | **Transactional Outbox**: evento gravado na mesma transação da mudança de estado; um processo à parte publica e marca como enviado |

---

## 3. Fluxo da SAGA coreografada

```mermaid
sequenceDiagram
  participant OS as OS Service
  participant EX as Execução
  participant B as Billing
  participant MP as Mercado Pago
  Note over OS: atendente abre a OS (REST)
  OS-->>EX: os.service-order.opened
  EX-->>OS: execution.diagnosis.started
  EX-->>OS: execution.diagnosis.completed (itens)
  Note over OS: reserva as peças e precifica
  OS-->>B: os.service-order.priced (itens com preço)
  B-->>OS: billing.budget.created
  Note over B: cliente aprova (REST via Kong)
  B-->>OS: billing.budget.approved
  Note over B: cliente pede a cobrança (POST /v1/payments)
  B->>MP: cria cobrança Pix
  MP->>B: webhook order.processed
  par o mesmo evento, dois consumidores
    B-->>OS: billing.payment.approved
  and
    B-->>EX: billing.payment.approved
  end
  alt execução aceita
    EX-->>OS: execution.repair.started
    EX-->>OS: execution.repair.finished
  else execução recusa
    EX-->>OS: execution.repair.rejected
    Note over OS: cancela a OS e libera as peças
    OS-->>B: os.service-order.canceled
    B->>MP: estorna
    B-->>OS: billing.payment.refunded
  end
```

---

## 4. Eventos

Nomes sem o prefixo `br.com.oficina.` e sem o sufixo `.v1`. Todos levam o ID da OS em `subject`.

### Publicados pelo OS Service

| Evento | Quem reage | `data` | Reação |
|---|---|---|---|
| `os.service-order.opened` | Execução | `vehicleId`, `notes` | Põe a OS na fila de diagnóstico |
| `os.service-order.priced` | Billing | `revision`, `items[{type: SERVICE\|PART, referenceId, description, quantity, unitPriceCents}]` | Cria o orçamento. Na renegociação, vem de novo com a próxima `revision`, que substitui a anterior |
| `os.service-order.canceled` | **Billing e Execução** | `reason` | **Compensação.** Billing cancela o orçamento e a cobrança, ou estorna se já foi pago. Execução tira a OS da fila |

### Publicados pelo Billing

| Evento | Quem reage | `data` | Reação |
|---|---|---|---|
| `billing.budget.created` | OS | `budgetId`, `revision`, `totalCents`, `validUntil` | OS → `WAITING_APPROVAL` |
| `billing.budget.approved` | OS | `budgetId`, `revision`, `approvedAt` | Registra no histórico. O Billing cria a cobrança sozinho |
| `billing.budget.rejected` | OS | `budgetId`, `revision`, `reason` | **1ª recusa:** OS → `IN_DIAGNOSIS`, com as peças ainda reservadas, e o atendente monta uma nova proposta (`revision` 2). **2ª recusa:** o atendente cancela a OS (Event Storming da Fase 1) |
| `billing.budget.expired` | OS | `budgetId`, `revision` | Avisa o atendente; cancela a OS depois do prazo (D20) |
| `billing.payment.approved` | **OS e Execução** | `paymentId`, `budgetId`, `paidAmountCents`, `items[{type, referenceId, quantity}]` | OS registra o pagamento. Execução põe o reparo na fila, com os itens aprovados |
| `billing.payment.failed` | OS | `paymentId`, `budgetId`, `reason: canceled\|expired` | O Billing já cancelou o orçamento. O OS trata como recusa: renegocia ou cancela |
| `billing.payment.refunded` | OS | `paymentId`, `refundedAt` | Registra o estorno no histórico |

### Publicados pela Execução

| Evento | Quem reage | `data` | Reação |
|---|---|---|---|
| `execution.diagnosis.started` | OS | `mechanicId`, `startedAt` | OS → `IN_DIAGNOSIS` |
| `execution.diagnosis.completed` | OS | `items[{type, referenceId, quantity, notes}]`, `findings` | Reserva as peças, precifica e publica `priced` |
| `execution.repair.started` | OS | `mechanicId`, `startedAt` | OS → `IN_EXECUTION` |
| `execution.repair.rejected` | OS | `reason: NO_MECHANIC\|NO_CAPACITY\|…` | Cancela a OS, libera as peças e publica `canceled` |
| `execution.repair.finished` | OS | `finishedAt`, `durationMinutes`, `usedItems[{referenceId, quantity}]` | OS → `FINISHED`; dá **baixa** nas peças usadas e libera a sobra |

O QR do Pix não trafega em evento: o cliente consulta direto no Billing (`GET /v1/payments`). O e-mail do pagador, exigido pelo Mercado Pago, também não: o cliente informa ao pedir a cobrança, e o Billing só o repassa ao MP.

---

## 5. Falhas e compensações

**Regra única: todo desfazimento começa em `os.service-order.canceled`.** Assim o estorno tem um só gatilho, e não há dois serviços tentando compensar a mesma falha.

| Falha | Quem percebe | O que acontece |
|---|---|---|
| Orçamento recusado (1ª vez) | Billing | OS segue aberta com as peças reservadas; o atendente monta uma nova proposta |
| Nova proposta recusada | Billing | O atendente cancela a OS: peças liberadas e veículo devolvido sem reparo |
| Orçamento sem resposta | Billing (prazo do orçamento) | `budget.expired`; o OS cancela depois do prazo da D20 |
| Pagamento expirado ou cancelado | Billing (webhook ou consulta ao Mercado Pago) | Cancela o orçamento e publica `payment.failed` |
| Execução recusa | Execução | `repair.rejected` → OS cancela e libera as peças → Billing estorna |
| OS cancelada pelo atendente | OS | Libera as peças e publica `canceled`. Depois, o veículo é entregue ao cliente e a OS é encerrada (local, sem evento) |
| Serviço fora do ar | — | As mensagens esperam na fila; depois de N falhas, vão para a DLQ |

**Sem orquestrador, ninguém vigia o fluxo inteiro.** Por isso:
- **Cada serviço controla os próprios prazos**: o Billing, os do orçamento e da cobrança; a Execução, o da fila; o OS Service roda uma rotina que lista as OS paradas há tempo demais.
- **Cancelamento pode cruzar com outro evento.** Se o `canceled` chegar ao Billing antes do `priced`, ele guarda o cancelamento e não cria o orçamento. Se o pagamento cair depois do cancelamento, o Billing estorna.
- **O histórico da OS mostra a SAGA.** Como o OS Service recebe quase todos os eventos, é nele que se vê em que passo o fluxo está.

---

## 6. Contratos: JSON Schema + Glue Schema Registry

Cada evento tem um **JSON Schema draft-07** para o `data` (o Glue aceita os drafts 04, 06 e 07).

**O Glue não valida a mensagem em produção.** A API dele guarda versões e recusa uma versão incompatível, mas não recebe um evento para conferir. Quem faz isso é uma biblioteca em cada serviço, e a da AWS é para **Java e C#**. Para a nossa stack, o caminho é:

| Momento | O que acontece | Ferramenta |
|---|---|---|
| PR em `oficina-contracts` | Valida a sintaxe do schema e os exemplos de evento | CI, sem AWS |
| Merge na `main` | Registra a nova versão; o Glue **recusa se quebrar a compatibilidade** (`BACKWARD`) | `RegisterSchemaVersion`, via pipeline |
| Serviço vai publicar | Valida o `data` **antes** de gravar na outbox | Go (OS e Billing): `santhosh-tekuri/jsonschema`. Se a Execução for em Node: `ajv` |
| Serviço recebe | Lê só os campos de que precisa e ignora os desconhecidos | — |

**Os serviços levam os schemas embutidos**, copiados de `oficina-contracts` no build, e não consultam o Glue em execução. Assim continuam funcionando no docker compose e com o lab da AWS desligado.

### Versões

| Mudança | O que fazer |
|---|---|
| Campo novo **opcional** | Nova versão menor (`1.0` → `1.1`). O `type` continua `.v1` |
| Remover, renomear, mudar o tipo ou tornar obrigatório | Novo `type` com **`.v2`**. O produtor publica v1 e v2 juntos até todos migrarem |

Usar `additionalProperties: false` nos schemas: sem isso, o Glue pode recusar até um campo opcional novo.

---

## 7. Chamadas REST entre sistemas

| De | Para | Chamada | Observação |
|---|---|---|---|
| Cliente | Kong → Lambda | `POST /auth` (CPF) | Devolve o JWT do cliente |
| Lambda | OS Service | `GET /internal/customers/by-cpf/{cpf}` | Se D17 = B; rota interna, fora do Kong público |
| Atendente | OS Service | Abrir, renegociar e cancelar OS; consultar status e histórico | Via Kong, JWT de funcionário |
| Mecânico | Execução | Registrar diagnóstico, iniciar e finalizar o reparo | Via Kong, JWT de funcionário |
| Cliente | Billing | `POST /v1/budgets/{id}/approve` e `/reject`; `POST /v1/payments` (cria o Pix); `GET /v1/payments/{id}` (QR) | Via Kong, JWT do cliente |
| Mercado Pago | Billing | `POST /v1/webhooks/mercadopago` | Rota pública no Kong, sem JWT, **com assinatura validada** |

---

## 8. Perguntas para o grupo fechar até 13/12

1. **SNS na frente das filas?** (§2)
2. **D5:** o cliente paga antes ou depois do reparo? Se for depois, `payment.approved` deixa de iniciar o reparo e o estorno quase some da SAGA.
3. **D19:** o estoque fica num módulo do OS Service (sugestão), na Execução ou num serviço próprio? No Event Storming da Fase 1 ele é um agregado separado da OS. Se virar serviço, a reserva e a liberação passam a ser eventos (`stock.reserved`, `stock.released`).
4. **D20:** depois de quantos dias sem resposta a OS é cancelada?
5. O **lab AWS Academy** libera SNS, SQS e Glue Schema Registry para o usuário e para o `LabRole`? Testar criando um de cada.
6. Prefixo dos tipos: `br.com.oficina` serve?
7. **Falta de peça na hora de reservar.** Na Fase 1 (storytelling "peças/insumos indisponível" e política "material deve ser reservado para o cliente imediatamente no momento do registro"), o atendente pede ao fornecedor e, quando o estoquista registra a chegada, o sistema reserva a peça para aquela OS. Na Fase 4 a compra fica fora dos 3 serviços. A OS espera a peça num status próprio (ex.: `WAITING_PARTS`), ou o orçamento sai com a peça marcada como "aguardando chegada"?
8. A Execução precisa de placa e modelo do veículo? Se sim, entram em `service-order.opened`.
9. Na 1ª recusa, o cliente **pede** uma nova proposta (como no Event Storming) ou ela é automática? Se ele pede, o endpoint de recusa do Billing precisa de um campo como `wantsNewProposal`.
