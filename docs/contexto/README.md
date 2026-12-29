# Contexto do projeto

Cópias do planejamento do grupo (Tech Challenge Fase 4), feitas em 14/12/2026. Servem para responder as perguntas que as skills do SDD fariam e que o grupo já decidiu. **Quando um arquivo daqui divergir de uma TechSpec em `specs/`, vale a TechSpec.**

| Arquivo | O que tem |
|---|---|
| `requisitos-fase4.md` | Requisitos do enunciado, com a página do PDF |
| `catalogo-eventos.md` | Envelope CloudEvents, transporte (SNS + SQS), eventos que o Billing publica e consome, compensações e contratos no Glue |
| `billing-desenho.md` | Desenho do Billing: endpoints, tabelas, Mercado Pago (Pix via Checkout Transparente na API de Orders, webhook com HMAC, testes no sandbox), idempotência e resiliência |
| `contextos-delimitados.md` | De onde vem cada serviço no monolito da Fase 3 e o mapa de contexto |

## Decisões do grupo que valem para este serviço

| Tema | Decisão |
|---|---|
| Serviços | 3: OS Service, Billing e Execução |
| SAGA | **Coreografada**, com Transactional Outbox |
| Mensageria | SQS (SNS na frente ainda a confirmar) |
| Envelope dos eventos | CloudEvents 1.0; o `subject` é o ID da OS |
| Contratos dos eventos | JSON Schema draft-07 no repositório de contratos, registrado no AWS Glue Schema Registry |
| Dinheiro | Centavos, em inteiro. Nunca `float` |
| Dados pessoais | Não trafegam. Só IDs |
| Pagamento | Mercado Pago, **Pix via Checkout Transparente** (API de Orders, `type: online`). No sandbox, `payer.first_name = "APRO"` aprova sozinho. QR dinâmico só como alternativa |
| E-mail do pagador | O Mercado Pago exige. O cliente informa ao pedir a cobrança; o Billing repassa ao MP e **não grava** em banco, evento ou log |
| Compensação | Todo desfazimento começa no evento `os.service-order.canceled` |
| Momento do pagamento (D5) | O cliente paga **antes** do reparo |
| OS sem aprovação (D20) | O OS Service a cancela **7 dias depois da criação dela**. Vale também para a OS **aprovada e não paga**. O Billing só reage ao `os.service-order.canceled` |

O `catalogo-eventos.md` ainda cita a D5 e a D20 como suposição: vale esta tabela.

## Ainda em aberto no grupo

- SNS na frente das filas.
