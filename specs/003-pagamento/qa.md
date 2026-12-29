# QA: Pagamento

**Spec:** `003-pagamento` · **Data:** 2026-12-28 · **Veredito:** APROVADO (depois da correção do BUG-01; a primeira rodada reprovou)
**Ambiente:** docker compose local, em três projetos isolados (`billing-qa-*`) com segredos aleatórios: um com o simulador e dois com o *sandbox* do Mercado Pago · **Commit/estado:** não commitado (base `d87b19f`)

## Resumo

- Requisitos verificados: 23 (8 RF, 5 RN e 10 RNF) · passaram: 23 · falharam: 0
- Bugs: 1 (alta: 0, média: 1, baixa: 0), corrigido e conferido de novo (§E9)
- Os horários das evidências estão em UTC, já no dia 29

## Requisitos

| ID | Cenário (Dado/Quando/Então) | Resultado | Evidência |
|---|---|---|---|
| RF-01 | O dono cobra 25000 centavos: QR, link e vencimento em 30 min. Pedir de novo, até com outro e-mail, devolve a mesma. Não aprovado: 409. Mercado Pago sem resposta: 503 em 5 s, e repetir cria uma cobrança só | PASSOU | §E1, §E2, §E4 |
| RF-01 | Pedidos **ao mesmo tempo** recebem a mesma cobrança | PASSOU | §E9, depois da correção. Na primeira rodada, falhou: BUG-01, §E2, §E5 |
| RF-02 | Dono, atendente e administrador consultam por ID e por orçamento; outro cliente 404; mecânico 403; QR só enquanto aguarda | PASSOU | §E1 |
| RF-03 | Aviso válido confirma; sem assinatura ou com outro segredo, 401; repetido ou atrasado, 200 e nada muda | PASSOU | §E3, e com avisos reais em §E7 |
| RF-04 | Sem aviso, a rotina aprova em cerca de um minuto | PASSOU | §E3. Os avisos do Mercado Pago não chegavam a este ambiente |
| RF-05 | Pix vencido: `FAILED`/`EXPIRED` e orçamento cancelado; a nova revisão é cobrada; validade configurável | PASSOU | §E6 (vencimento real, visto 2min23s depois do prazo), §E1 |
| RF-06 | OS cancelada: a cobrança aberta é cancelada, a paga é estornada uma vez, e a paga sem o Billing saber também é estornada | PASSOU | §E1 a §E4 |
| RF-07 | O cancelamento não espera o estorno; a nova tentativa conclui; no limite, `REFUND_FAILED` e para; o estorno manual, com o aviso, leva a `REFUNDED` | PASSOU | §E4 (limite de 1 tentativa), §E5 |
| RF-08 | O atendente simula pago, vencido e cancelado; cliente e mecânico 403; desligada por padrão, 404; com o Mercado Pago, 404 | PASSOU | §E1, §E2 |
| RN-01 | Os seis estados | PASSOU | §E1 a §E6. `REFUND_PENDING` aparece no log |
| RN-02 | No máximo uma cobrança por orçamento | PASSOU | Orders listadas no Mercado Pago: uma por pagamento, também nos pedidos simultâneos |
| RN-03 | Vale o que o Mercado Pago diz, inclusive no vencimento | PASSOU | §E3, §E6 |
| RN-04 | Valor diferente não aprova | PASSOU | Só por teste automático (`internal/service/reconcile_test.go`): o *sandbox* não paga outro valor |
| RN-05 | Dinheiro em cobrança que falhou é estornado | PASSOU | Só por teste automático (`payment_test.go`, `reconcile_test.go`), pelo mesmo motivo |

## Não funcionais

| ID | Verificação | Resultado | Evidência |
|---|---|---|---|
| RNF-01 | Centavos sem arredondamento: 25000 vira 250.00 no Mercado Pago | PASSOU | Orders listadas; testes de `money` |
| RNF-02 | E-mail do pagador fora de banco, log e resposta | PASSOU | 0 ocorrências nos logs de todos os ambientes e na tabela `payments` |
| RNF-03 | Sem token nem segredo no log | PASSOU | 0 ocorrências nos logs de todos os ambientes |
| RNF-04 | Simultâneos não duplicam cobrança nem estorno | PASSOU | §E1, §E3, §E5: uma cobrança e um estorno |
| RNF-05 | Mercado Pago sem resposta não prende as outras rotas | PASSOU | §E4: respostas em 2 a 3 ms durante a cobrança presa |
| RNF-06 | Aviso respondido em até 22 s | PASSOU | §E3 a §E5: menos de 0,1 s; com o banco parado, 5 s (teste automático) |
| RNF-07 | problem+json e contrato OpenAPI | PASSOU | §E1, §E8 |
| RNF-08 | Pagamento, vencimento e estorno em BDD | PASSOU | §E8 |
| RNF-09 | Cobrança e aprovação no *sandbox* | PASSOU | §E3, §E7. Também cancelamento, estorno e vencimento |
| RNF-10 | Cobertura ≥ 80% | PASSOU | 97,3% no `make check` (§E8). O SonarCloud só roda no PR |

## Bugs

| ID | Severidade | Requisito | Descrição | Como reproduzir |
|---|---|---|---|---|
| BUG-01 | média | RF-01 | Pedidos simultâneos de cobrança: um recebe 201, e os que chegam antes de a cobrança ser gravada recebem 503. O Mercado Pago recusa a chave em uso, e a busca ainda não mostra a order (`recoverCharge`, em `internal/service/payments.go`). Não há cobrança dupla, e repetir devolve o Pix. O simulador esconde o problema, porque responde na hora | Com `PAYMENT_GATEWAY=mercadopago` e um orçamento aprovado novo, mandar dois `POST /v1/payments` ao mesmo tempo. Aconteceu nas 5 rodadas feitas. **Corrigido:** o pedido espera até 6 s pela cobrança do outro |

Observação, sem ser bug: as respostas 503 saem no log como `ERROR` em `http_request`.

## Conclusão

O fluxo completo funciona com o Mercado Pago no *sandbox*, inclusive com ele fora do ar. O BUG-01 foi corrigido, com um teste em que o Mercado Pago demora a responder (`TestSimultaneousChargesWithMercadoPago`), e a verificação foi repetida no *sandbox*. O resto do QA não foi refeito: a correção só muda o pedido que encontra a chave em uso, e o `make check` passou de novo. Depois, a [revisão da correção](reviews/10-bug-01.md) pediu ajustes para a OS cancelada durante a espera; eles têm teste automático, mas não foram repetidos no *sandbox*.

Continuam pendentes, fora deste QA: a revisão humana da migração `000003_payments` e a análise do SonarCloud no PR.

## Evidências

Os QR Codes e links estão abreviados. "como dono" indica o papel do JWT usado.

### E1: simulador (RF-01, RF-02, RF-05, RF-06, RF-08, RNF-02)

```text
## RF-01 cobranca
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 201 Created
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","qrCode":"PIX-SIMULADO-FAKE-01a2bf80-719...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf80-719f-7461-b145-06fbcaa6aa6e"}
[0.015276s]

## RF-01 repetida com outro e-mail
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","payerEmail":"outro@example.com"}'
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","qrCode":"PIX-SIMULADO-FAKE-01a2bf80-719...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf80-719f-7461-b145-06fbcaa6aa6e"}
[0.011981s]

## RF-01 12 pedidos simultaneos
  12 01a2bf80-8cd6-7343-adef-eb87656e30a6
linhas no banco: 1

## RF-01 orcamento pendente
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf80-bea1-7a54-9766-08000ed7765a","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 409 Conflict
Content-Type: application/problem+json
{"detail":"Only an approved budget can be charged.","instance":"/v1/payments","status":409,"title":"Conflict","type":"/problems/budget-not-approved"}
[0.015789s]

## RF-01 orcamento recusado
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf80-dd5e-7e84-8e8e-abb6bed1d019","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 409 Conflict
Content-Type: application/problem+json
{"detail":"Only an approved budget can be charged.","instance":"/v1/payments","status":409,"title":"Conflict","type":"/problems/budget-not-approved"}
[0.049383s]

## erros 400
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f"}'
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json
{"detail":"payerEmail: must be a valid email address","instance":"/v1/payments","status":400,"title":"Bad Request","type":"about:blank"}
[0.052338s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","payerEmail":"nao-e-email"}'
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json
{"detail":"payerEmail: must be a valid email address","instance":"/v1/payments","status":400,"title":"Bad Request","type":"about:blank"}
[0.006856s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"payerEmail":"a@example.com"}'
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json
{"detail":"budgetId: must not be empty","instance":"/v1/payments","status":400,"title":"Bad Request","type":"about:blank"}
[0.019891s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{x'
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/payments","status":400,"title":"Bad Request","type":"about:blank"}
[0.005023s]

## erros 401 403 404 413
$ curl -sS -i -X POST localhost:18081/v1/payments (como anon) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 401 Unauthorized
Content-Type: application/problem+json
{"instance":"/v1/payments","status":401,"title":"Unauthorized","type":"about:blank"}
[0.004272s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como atendente) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 403 Forbidden
Content-Type: application/problem+json
{"instance":"/v1/payments","status":403,"title":"Forbidden","type":"about:blank"}
[0.004290s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como outro) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/payments","status":404,"title":"Not Found","type":"about:blank"}
[0.009137s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01937a6e-8f2a-7c3b-9d4e-5f6a7b8c9d0e","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/payments","status":404,"title":"Not Found","type":"about:blank"}
[0.006359s]

{"detail":"The request body must have at most 65536 bytes.","instance":"/v1/payments","status":413,"title":"Request Entity Too Large","type":"about:blank"}
 [413]
{"detail":"The request body or parameters are invalid.","instance":"/v1/payments","status":400,"title":"Bad Request","type":"about:blank"}
 [400] corpo de 1,2 MB

## RF-02
$ curl -sS -i -X GET localhost:18081/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef (como dono)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","qrCode":"PIX-SIMULADO-FAKE-01a2bf80-719...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf80-719f-7461-b145-06fbcaa6aa6e"}
[0.077927s]

$ curl -sS -i -X GET localhost:18081/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef (como atendente)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","qrCode":"PIX-SIMULADO-FAKE-01a2bf80-719...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf80-719f-7461-b145-06fbcaa6aa6e"}
[0.016110s]

$ curl -sS -i -X GET localhost:18081/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef (como admin)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","qrCode":"PIX-SIMULADO-FAKE-01a2bf80-719...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf80-719f-7461-b145-06fbcaa6aa6e"}
[0.006362s]

$ curl -sS -i -X GET localhost:18081/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef (como outro)
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef","status":404,"title":"Not Found","type":"about:blank"}
[0.007183s]

$ curl -sS -i -X GET localhost:18081/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef (como mecanico)
HTTP/1.1 403 Forbidden
Content-Type: application/problem+json
{"instance":"/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef","status":403,"title":"Forbidden","type":"about:blank"}
[0.004178s]

$ curl -sS -i -X GET localhost:18081/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef (como anon)
HTTP/1.1 401 Unauthorized
Content-Type: application/problem+json
{"instance":"/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef","status":401,"title":"Unauthorized","type":"about:blank"}
[0.006360s]

$ curl -sS -i -X GET localhost:18081/v1/payments?budgetId=01a2bf80-6c9f-79f4-b94c-41db173b806f (como dono)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","qrCode":"PIX-SIMULADO-FAKE-01a2bf80-719...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf80-719f-7461-b145-06fbcaa6aa6e"}
[0.008717s]

$ curl -sS -i -X GET localhost:18081/v1/payments?budgetId=01a2bf80-6c9f-79f4-b94c-41db173b806f (como outro)
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/payments","status":404,"title":"Not Found","type":"about:blank"}
[0.030776s]

$ curl -sS -i -X GET localhost:18081/v1/payments/abc (como dono)
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/payments/abc","status":400,"title":"Bad Request","type":"about:blank"}
[0.012595s]

$ curl -sS -i -X GET localhost:18081/v1/payments (como dono)
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/payments","status":400,"title":"Bad Request","type":"about:blank"}
[0.016627s]

$ curl -sS -i -X GET localhost:18081/v1/payments?budgetId=01a2bf80-bea1-7a54-9766-08000ed7765a (como dono)
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/payments","status":404,"title":"Not Found","type":"about:blank"}
[0.025311s]

## RF-08 papeis e corpo
$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef/simulate (como dono) -d '{"outcome":"PAID"}'
HTTP/1.1 403 Forbidden
Content-Type: application/problem+json
{"instance":"/v1/dev/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef/simulate","status":403,"title":"Forbidden","type":"about:blank"}
[0.004275s]

$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef/simulate (como mecanico) -d '{"outcome":"PAID"}'
HTTP/1.1 403 Forbidden
Content-Type: application/problem+json
{"instance":"/v1/dev/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef/simulate","status":403,"title":"Forbidden","type":"about:blank"}
[0.006139s]

$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef/simulate (como atendente) -d '{"outcome":"X"}'
HTTP/1.1 400 Bad Request
Content-Type: application/problem+json
{"detail":"outcome: must be PAID, EXPIRED or CANCELED","instance":"/v1/dev/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef/simulate","status":400,"title":"Bad Request","type":"about:blank"}
[0.005268s]

$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01937a6e-8f2a-7c3b-9d4e-5f6a7b8c9d0e/simulate (como atendente) -d '{"outcome":"PAID"}'
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/dev/payments/01937a6e-8f2a-7c3b-9d4e-5f6a7b8c9d0e/simulate","status":404,"title":"Not Found","type":"about:blank"}
[0.008680s]

## RF-08 pago
$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef/simulate (como atendente) -d '{"outcome":"PAID"}'
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"approvedAt":"2026-12-29T01:55:18.412241Z","budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","status":"APPROVED"}
[0.021960s]

$ curl -sS -i -X GET localhost:18081/v1/payments/01a2bf80-719c-77ea-9bf8-5caec588b1ef (como dono)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"approvedAt":"2026-12-29T01:55:18.412241Z","budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","status":"APPROVED"}
[0.005170s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"approvedAt":"2026-12-29T01:55:18.412241Z","budgetId":"01a2bf80-6c9f-79f4-b94c-41db173b806f","createdAt":"2026-12-29T01:53:15.675269Z","expiresAt":"2026-12-29T02:23:15.679272Z","id":"01a2bf80-719c-77ea-9bf8-5caec588b1ef","status":"APPROVED"}
[0.012812s]

## RF-06 aprovado e OS cancelada, 8 cancelamentos simultaneos
{"status":"REFUNDED","approvedAt":"2026-12-29T01:55:18.412241Z","refundedAt":"2026-12-29T01:55:20.089532Z"}
payment_refunded no log: 1

## RF-05 EXPIRED
$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf82-7510-7d0b-970c-53cd1d839424/simulate (como atendente) -d '{"outcome":"EXPIRED"}'
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf82-72aa-759d-8aa1-2f37e68ebeda","createdAt":"2026-12-29T01:55:27.631544Z","expiresAt":"2026-12-29T02:25:27.635134Z","failedAt":"2026-12-29T01:55:28.092425Z","failureReason":"EXPIRED","id":"01a2bf82-7510-7d0b-970c-53cd1d839424","status":"FAILED"}
[0.012999s]

orcamento: CANCELED
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf82-72aa-759d-8aa1-2f37e68ebeda","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 409 Conflict
Content-Type: application/problem+json
{"detail":"Only an approved budget can be charged.","instance":"/v1/payments","status":409,"title":"Conflict","type":"/problems/budget-not-approved"}
[0.009732s]

nova revisao:
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf82-7ba4-759c-b7e7-8ccc963dfe61","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 201 Created
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf82-7ba4-759c-b7e7-8ccc963dfe61","createdAt":"2026-12-29T01:55:29.888222Z","expiresAt":"2026-12-29T02:25:29.896414Z","id":"01a2bf82-7de3-726a-95cc-752951573374","qrCode":"PIX-SIMULADO-FAKE-01a2bf82-7de...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf82-7de8-76a7-9e05-0eb1d868475b"}
[0.034530s]

## RF-05 CANCELED
$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf82-8068-7250-9f14-936d84c0819c/simulate (como atendente) -d '{"outcome":"CANCELED"}'
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf82-7f2c-7ed1-b22a-3292262c2f71","createdAt":"2026-12-29T01:55:30.534072Z","expiresAt":"2026-12-29T02:25:30.543302Z","failedAt":"2026-12-29T01:55:36.052976Z","failureReason":"CANCELED","id":"01a2bf82-8068-7250-9f14-936d84c0819c","status":"FAILED"}
[0.062516s]

orcamento: CANCELED
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf82-7f2c-7ed1-b22a-3292262c2f71","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 409 Conflict
Content-Type: application/problem+json
{"detail":"Only an approved budget can be charged.","instance":"/v1/payments","status":409,"title":"Conflict","type":"/problems/budget-not-approved"}
[0.028217s]

nova revisao:
$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf83-8c8f-74b9-840d-674040b12b91","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 201 Created
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf83-8c8f-74b9-840d-674040b12b91","createdAt":"2026-12-29T01:57:05.808008Z","expiresAt":"2026-12-29T02:27:05.821295Z","id":"01a2bf83-f496-7444-a31d-54b54623bfb4","qrCode":"PIX-SIMULADO-FAKE-01a2bf83-f49...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://pix-simulado.invalid/FAKE-01a2bf83-f49d-74c0-b43d-c930c08b8f69"}
[0.077303s]

## RF-06 cobranca aberta
$ curl -sS -i -X POST localhost:18081/v1/dev/service-orders/h1/cancel (como atendente)
HTTP/1.1 204 No Content
[0.014105s]

{"status":"FAILED","failureReason":"CANCELED","failedAt":"2026-12-29T01:57:47.876583Z"}
tentar pagar depois:
$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf84-5210-7f63-bf70-87f7e39e79d1/simulate (como atendente) -d '{"outcome":"PAID"}'
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf84-4d62-795b-8d95-25fe7194f1fa","createdAt":"2026-12-29T01:57:29.744447Z","expiresAt":"2026-12-29T02:27:29.748188Z","failedAt":"2026-12-29T01:57:47.876583Z","failureReason":"CANCELED","id":"01a2bf84-5210-7f63-bf70-87f7e39e79d1","status":"FAILED"}
[1.076187s]

$ curl -sS -i -X POST localhost:18081/v1/payments (como dono) -d '{"budgetId":"01a2bf84-4d62-795b-8d95-25fe7194f1fa","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 409 Conflict
Content-Type: application/problem+json
{"detail":"The service order was canceled.","instance":"/v1/payments","status":409,"title":"Conflict","type":"/problems/service-order-canceled"}
[0.053370s]

## webhook com o simulador
$ POST /v1/webhooks/mercadopago?data.id=ORD123&type=order (ts=1798509501000)
HTTP/1.1 404 Not Found
{"instance":"/v1/webhooks/mercadopago","status":404,"title":"Not Found","type":"about:blank"}
[0.014829s]

## RF-05 validade configuravel
{"createdAt":"2026-12-29T01:58:41.527103Z","expiresAt":"2026-12-29T02:43:41.536762Z"}

## RF-08 desligado por padrao
$ curl -sS -i -X POST localhost:18081/v1/dev/payments/01a2bf84-5210-7f63-bf70-87f7e39e79d1/simulate (como atendente) -d '{"outcome":"PAID"}'
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/dev/payments/01a2bf84-5210-7f63-bf70-87f7e39e79d1/simulate","status":404,"title":"Not Found","type":"about:blank"}
[0.007605s]

## RNF-02 banco e log
colunas de payments: id,budget_id,amount_cents,status,failure_reason,charge_id,charge_attempt,qr_code,qr_code_base64,ticket_url,expires_at,refund_attempts,next_check_at,undo_requested_at,created_at,approved_at,failed_at,refunded_at,version
linhas com e-mail: 0
```

### E2: *sandbox*, sem aprovação automática (RF-01, RF-06)

```text
$ curl -sS -i -X POST localhost:18082/v1/payments (como dono) -d '{"budgetId":"01a2bf7f-b704-741a-9728-ded376588c32","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 201 Created
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf7f-b704-741a-9728-ded376588c32","createdAt":"2026-12-29T01:52:28.201897Z","expiresAt":"2026-12-29T02:22:29.039Z","id":"01a2bf7f-b82b-7240-9dcb-3126ada70de1","qrCode":"00020126580014br.gov.bcb.pix01...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://www.mercadopago.com.br/sandbox/payments/196800121113/ticket?caller_id=3968233175\u0026hash=..."}
[1.965112s]

Tue Dec 29 01:52:30 UTC 2026
{"status":"PENDING"}

## repetir com outro e-mail
$ curl -sS -i -X POST localhost:18082/v1/payments (como dono) -d '{"budgetId":"01a2bf7f-b704-741a-9728-ded376588c32","payerEmail":"outro@example.com"}'
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf7f-b704-741a-9728-ded376588c32","createdAt":"2026-12-29T01:52:28.201897Z","expiresAt":"2026-12-29T02:22:29.039Z","id":"01a2bf7f-b82b-7240-9dcb-3126ada70de1","qrCode":"00020126580014br.gov.bcb.pix01...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://www.mercadopago.com.br/sandbox/payments/196800121113/ticket?caller_id=3968233175\u0026hash=..."}
[0.020292s]

## 6 simultaneos
   4 ["01a2bf80-7386-7e2c-97ee-d66ffa53685e","746963041682"]
   2 [null,"503"]

## simulate com Mercado Pago
$ curl -sS -i -X POST localhost:18082/v1/dev/payments/01a2bf80-7386-7e2c-97ee-d66ffa53685e/simulate (como atendente) -d '{"outcome":"PAID"}'
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/dev/payments/01a2bf80-7386-7e2c-97ee-d66ffa53685e/simulate","status":404,"title":"Not Found","type":"about:blank"}
[0.004849s]

## cancelar OS com Pix aberto
$ curl -sS -i -X POST localhost:18082/v1/dev/service-orders/a2/cancel (como atendente)
HTTP/1.1 204 No Content
[0.085782s]

{"status":"FAILED","failureReason":"CANCELED","failedAt":"2026-12-29T01:53:21.949848Z"}
$ curl -sS -i -X GET localhost:18082/v1/payments/01a2bf80-7386-7e2c-97ee-d66ffa53685e (como dono)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf80-6d25-722d-b364-508386aa9cc6","createdAt":"2026-12-29T01:53:16.165863Z","expiresAt":"2026-12-29T02:23:16.649Z","failedAt":"2026-12-29T01:53:21.949848Z","failureReason":"CANCELED","id":"01a2bf80-7386-7e2c-97ee-d66ffa53685e","status":"FAILED"}
[0.008907s]

orcamento: CANCELED
```

### E3: *sandbox*, avisos e conferência periódica (RF-03, RF-04, RNF-04)

```text
P1=01a2bf80-71c5-77f8-8538-1b2bffb708f3 P2=01a2bf80-8635-73c3-9647-5148ddb8cc3f P3=01a2bf80-bfab-781b-892e-b87047d2c1e8 C1=ORDTST01MAZR0X45ZC9D57R591D5EGXY C3=ORDTST01MAZR1G9ZJEAA13100FV8E2DG

## RF-03 assinaturas invalidas
$ curl -sS -i -X POST localhost:18083/v1/webhooks/mercadopago?data.id=ORDTST01MAZR0X45ZC9D57R591D5EGXY (como anon) -d '{}'
HTTP/1.1 401 Unauthorized
Content-Type: application/problem+json
{"instance":"/v1/webhooks/mercadopago","status":401,"title":"Unauthorized","type":"about:blank"}
[0.074317s]

$ POST /v1/webhooks/mercadopago?data.id=ORDTST01MAZR0X45ZC9D57R591D5EGXY&type=order (ts=1798509227000)
HTTP/1.1 401 Unauthorized
{"instance":"/v1/webhooks/mercadopago","status":401,"title":"Unauthorized","type":"about:blank"}
[0.027110s]
antigo:
$ POST /v1/webhooks/mercadopago?data.id=ORDTST01MAZR0X45ZC9D57R591D5EGXY&type=order (ts=1700000000000)
HTTP/1.1 200 OK
[0.057683s]
{"status":"PENDING"}

## RF-04 sem aviso
{"status":"APPROVED","approvedAt":"2026-12-29T01:54:22.702944Z"}
{"status":"APPROVED","approvedAt":"2026-12-29T01:55:42.714704Z"}
{"time":"2026-12-29T01:53:22.269359371Z","level":"INFO","msg":"payment_created","payment_id":"01a2bf80-8635-73c3-9647-5148ddb8cc3f","budget_id":"01a2bf80-8009-7607-b247-34cd7cba2bfc","service_order_id":"b2","status":"PENDING","charge_id":"ORDTST01MAZR11Y7GF7TE3ZVJK6AH4ZG","request_id":"01a2bf80-85fd-7e4e-9eb7-c4c65b40f9ac"}
{"time":"2026-12-29T01:54:22.708730192Z","level":"INFO","msg":"payment_approved","payment_id":"01a2bf80-8635-73c3-9647-5148ddb8cc3f","budget_id":"01a2bf80-8009-7607-b247-34cd7cba2bfc","service_order_id":"b2","status":"APPROVED","charge_id":"ORDTST01MAZR11Y7GF7TE3ZVJK6AH4ZG"}
webhooks aceitos: 1

## RF-03 aviso valido, repetido
$ POST /v1/webhooks/mercadopago?data.id=ORDTST01MAZR0X45ZC9D57R591D5EGXY&type=order (ts=1798509386000)
HTTP/1.1 200 OK
[0.018136s]
{"status":"APPROVED","approvedAt":"2026-12-29T01:54:57.752344Z"}
$ POST /v1/webhooks/mercadopago?data.id=ORDTST01MAZR0X45ZC9D57R591D5EGXY&type=order (ts=1798509440000)
HTTP/1.1 200 OK
[0.060601s]
$ POST /v1/webhooks/mercadopago?data.id=ORDTST01MAZR0X45ZC9D57R591D5EGXY&type=order (ts=1798509328000)
HTTP/1.1 200 OK
[0.013053s]
nada mudou: {"status":"APPROVED","approvedAt":"2026-12-29T01:54:57.752344Z"}
$ POST /v1/webhooks/mercadopago?data.id=ORDTST01AAAAAAAAAAAAAAAAAAAAAAAA&type=order (ts=1798509467000)
HTTP/1.1 200 OK
[0.005269s]

## RF-06 5 cancelamentos simultaneos
{"status":"REFUNDED","approvedAt":"2026-12-29T01:54:57.752344Z","refundedAt":"2026-12-29T01:57:56.230347Z"}
payment_refunded: 1
```

### E4: Mercado Pago fora do ar e limite de estorno (RF-01, RF-06, RF-07, RNF-05)

```text
b6 antes de cair: {"status":"PENDING"}

## Mercado Pago sem resposta: cobrar, com as outras rotas em uso [02:08:03]
$ curl -sS -i -X GET localhost:18083/v1/ready (como dono)
HTTP/1.1 200 OK
[0.002129s]
$ curl -sS -i -X GET localhost:18083/v1/budgets/01a2bf8d-d299-76fb-9256-32db40672ca3 (como dono)
HTTP/1.1 200 OK
[0.002702s]
$ curl -sS -i -X POST localhost:18083/v1/payments (como dono) -d '{"budgetId":"01a2bf8d-d299-76fb-9256-32db40672ca3","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 503 Service Unavailable
Content-Type: application/problem+json
{"detail":"The payment provider is unavailable. Try again.","instance":"/v1/payments","status":503,"title":"Service Unavailable","type":"about:blank"}
[5.023531s]

## cancelar a OS paga b2 e a b6, paga sem o Billing saber [02:08:08]
$ curl -sS -i -X POST localhost:18083/v1/dev/service-orders/b2/cancel (como atendente)
HTTP/1.1 204 No Content
[0.012392s]

$ curl -sS -i -X POST localhost:18083/v1/dev/service-orders/b6/cancel (como atendente)
HTTP/1.1 204 No Content
[0.007384s]

b6: {"status":"PENDING"}

## Mercado Pago volta [02:08:15]
$ curl -sS -i -X POST localhost:18083/v1/payments (como dono) -d '{"budgetId":"01a2bf8d-d299-76fb-9256-32db40672ca3","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 201 Created
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf8d-d299-76fb-9256-32db40672ca3","createdAt":"2026-12-29T02:08:03.138582Z","expiresAt":"2026-12-29T02:38:16.674Z","id":"01a2bf8d-fc44-77c4-8e4c-3406bd5e8623","qrCode":"00020126580014br.gov.bcb.pix01...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://www.mercadopago.com.br/sandbox/payments/196802328173/ticket?caller_id=3968233175\u0026hash=..."}
[1.788393s]

HTTP/1.1 200 OK
[0.004751s]
b6: {"status":"REFUNDED","approvedAt":"2026-12-29T02:09:17.613526Z","refundedAt":"2026-12-29T02:09:19.380561Z"}

## limite de estorno: 1 tentativa, conexao recusada [02:10:21]
$ curl -sS -i -X POST localhost:18083/v1/dev/service-orders/b3/cancel (como atendente)
HTTP/1.1 204 No Content
[0.013176s]

{"time":"2026-12-29T02:10:22.746084277Z","level":"ERROR","msg":"payment_refund_failed","payment_id":"01a2bf80-bfab-781b-892e-b87047d2c1e8","budget_id":"01a2bf80-9308-78fb-9bb4-f5bb66166171","service_order_id":"b3","status":"REFUND_FAILED","charge_id":"ORDTST01MAZR1G9ZJEAA13100FV8E2DG","attempts":1}

$ curl -sS -i -X GET localhost:18083/v1/payments/01a2bf80-8635-73c3-9647-5148ddb8cc3f (como atendente)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"approvedAt":"2026-12-29T01:54:22.702944Z","budgetId":"01a2bf80-8009-7607-b247-34cd7cba2bfc","createdAt":"2026-12-29T01:53:20.938741Z","expiresAt":"2026-12-29T02:23:21.415Z","id":"01a2bf80-8635-73c3-9647-5148ddb8cc3f","refundedAt":"2026-12-29T02:09:17.132751Z","status":"REFUNDED"}
[0.015753s]

$ curl -sS -i -X GET localhost:18083/v1/payments/01a2bf80-bfab-781b-892e-b87047d2c1e8 (como dono)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"approvedAt":"2026-12-29T01:55:42.714704Z","budgetId":"01a2bf80-9308-78fb-9bb4-f5bb66166171","createdAt":"2026-12-29T01:53:35.657519Z","expiresAt":"2026-12-29T02:23:36.136Z","id":"01a2bf80-bfab-781b-892e-b87047d2c1e8","status":"REFUND_FAILED"}
[0.003103s]

b1|REFUNDED|0|t
b2|REFUNDED|1|t
b3|REFUND_FAILED|1|t
b5|APPROVED|0|t
b6|REFUNDED|0|t
{"time":"2026-12-29T02:10:22.742207986Z","level":"INFO","msg":"budget_canceled","budget_id":"01a2bf80-9308-78fb-9bb4-f5bb66166171","service_order_id":"b3","revision":1,"status":"CANCELED","request_id":"01a2bf90-1d8c-76a4-b681-9436fd597283"}
{"time":"2026-12-29T02:10:22.742228861Z","level":"INFO","msg":"payment_refund_requested","payment_id":"01a2bf80-bfab-781b-892e-b87047d2c1e8","budget_id":"01a2bf80-9308-78fb-9bb4-f5bb66166171","service_order_id":"b3","status":"REFUND_PENDING","charge_id":"ORDTST01MAZR1G9ZJEAA13100FV8E2DG","request_id":"01a2bf90-1d8c-76a4-b681-9436fd597283"}
{"time":"2026-12-29T02:10:22.742267694Z","level":"INFO","msg":"http_request","request_id":"01a2bf90-1d8c-76a4-b681-9436fd597283","method":"POST","route":"POST /v1/dev/service-orders/{serviceOrderId}/cancel","status":204,"duration_ms":9.728}
{"time":"2026-12-29T02:10:22.746053236Z","level":"WARN","msg":"payment_refund_attempt_failed","payment_id":"01a2bf80-bfab-781b-892e-b87047d2c1e8","budget_id":"01a2bf80-9308-78fb-9bb4-f5bb66166171","service_order_id":"b3","status":"REFUND_FAILED","charge_id":"ORDTST01MAZR1G9ZJEAA13100FV8E2DG","attempt":1,"error":"get charge: payment gateway unavailable: get: no valid response"}
{"time":"2026-12-29T02:10:22.746084277Z","level":"ERROR","msg":"payment_refund_failed","payment_id":"01a2bf80-bfab-781b-892e-b87047d2c1e8","budget_id":"01a2bf80-9308-78fb-9bb4-f5bb66166171","service_order_id":"b3","status":"REFUND_FAILED","charge_id":"ORDTST01MAZR1G9ZJEAA13100FV8E2DG","attempts":1}
```

### E5: estorno manual (RF-07) e BUG-01

```text
## RF-07 estorno manual
{"status":"REFUND_FAILED","approvedAt":"2026-12-29T01:55:42.714704Z"}
$ POST /v1/webhooks/mercadopago?data.id=ORDTST01MAZR1G9ZJEAA13100FV8E2DG&type=order (ts=1798510375000)
HTTP/1.1 200 OK
[0.005548s]
{"status":"REFUNDED","approvedAt":"2026-12-29T01:55:42.714704Z","refundedAt":"2026-12-29T02:12:55.700728Z"}

## BUG-01 de novo, com a maquina livre
   1 201    5 503 | repetir depois: PENDING | linhas: 1
   1 201    5 503 | repetir depois: PENDING | linhas: 1
   1 201    5 503 | repetir depois: PENDING | linhas: 1

## 2 pedidos (clique duplo)
503 201 
log: email=/tmp/qa3/ev/mpb2.log:0 /tmp/qa3/ev/mpb3.log:0  token=0 segredos=0
e-mail no banco: 0
```

### E6: Pix vencido no *sandbox* (RF-05)

```text
Tue Dec 29 02:25:02 UTC 2026
$ curl -sS -i -X GET localhost:18082/v1/payments/01a2bf7f-b82b-7240-9dcb-3126ada70de1 (como dono)
HTTP/1.1 200 OK
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf7f-b704-741a-9728-ded376588c32","createdAt":"2026-12-29T01:52:28.201897Z","expiresAt":"2026-12-29T02:22:29.039Z","failedAt":"2026-12-29T02:24:52.292424Z","failureReason":"EXPIRED","id":"01a2bf7f-b82b-7240-9dcb-3126ada70de1","status":"FAILED"}
[0.003467s]

orcamento: CANCELED
{"time":"2026-12-29T01:52:30.14520693Z","level":"INFO","msg":"payment_created","payment_id":"01a2bf7f-b82b-7240-9dcb-3126ada70de1","budget_id":"01a2bf7f-b704-741a-9728-ded376588c32","service_order_id":"qa-exp","status":"PENDING","charge_id":"ORDTST01MAZQZES6NRS3BA2DGVD4A4H2","request_id":"01a2bf7f-b826-73b5-86db-38261edffe00"}
{"time":"2026-12-29T02:24:52.297451817Z","level":"INFO","msg":"payment_failed","payment_id":"01a2bf7f-b82b-7240-9dcb-3126ada70de1","budget_id":"01a2bf7f-b704-741a-9728-ded376588c32","service_order_id":"qa-exp","status":"FAILED","charge_id":"ORDTST01MAZQZES6NRS3BA2DGVD4A4H2","reason":"EXPIRED"}
nova revisao:
$ curl -sS -i -X POST localhost:18082/v1/payments (como dono) -d '{"budgetId":"01a2bf9d-8d03-76b9-8daa-37cdf64c12ee","payerEmail":"qa.pagador@example.com"}'
HTTP/1.1 201 Created
Content-Type: application/json
{"amountCents":25000,"budgetId":"01a2bf9d-8d03-76b9-8daa-37cdf64c12ee","createdAt":"2026-12-29T02:25:03.295431Z","expiresAt":"2026-12-29T02:55:03.915Z","id":"01a2bf9d-8d40-769a-9125-39daee42ce50","qrCode":"00020126580014br.gov.bcb.pix01...","qrCodeBase64":"iVBORw0KGgoAAAANSUhE...","status":"PENDING","ticketUrl":"https://www.mercadopago.com.br/sandbox/payments/197954780638/ticket?caller_id=3968233175\u0026hash=..."}
[1.326012s]
```

### E7: aviso real do Mercado Pago, pelo túnel (RF-03, RNF-09)

```text
{"time":"2026-12-29T01:39:01.926415544Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"123456","request_id":"e55a404f-2473-4c16-ac98-c0d813aefe8e"}
{"time":"2026-12-29T01:39:01.926536461Z","level":"INFO","msg":"http_request","request_id":"e55a404f-2473-4c16-ac98-c0d813aefe8e","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":4.861}
{"time":"2026-12-29T01:44:33.835828744Z","level":"INFO","msg":"payment_created","payment_id":"01a2bf78-73fc-7bb3-8207-a83bb8d0d547","budget_id":"01a2bf78-73dc-7282-8ff9-e5fd40ce9034","service_order_id":"os-mp-1","status":"PENDING","charge_id":"ORDTST01MAZQGXQ5TAAEFESB835GWD80","request_id":"01a2bf78-73fb-7b51-84fa-dfb66195eea2"}
{"time":"2026-12-29T01:44:36.10360912Z","level":"INFO","msg":"http_request","request_id":"8c8815c4-b55d-4552-9204-21c4c229852d","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":0.84}
{"time":"2026-12-29T01:44:36.313237704Z","level":"INFO","msg":"payment_approved","payment_id":"01a2bf78-73fc-7bb3-8207-a83bb8d0d547","budget_id":"01a2bf78-73dc-7282-8ff9-e5fd40ce9034","service_order_id":"os-mp-1","status":"APPROVED","charge_id":"ORDTST01MAZQGXQ5TAAEFESB835GWD80"}
{"time":"2026-12-29T01:44:37.91502033Z","level":"INFO","msg":"http_request","request_id":"462c97ee-0568-410c-99f2-46c119c6b198","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":1.2}
{"time":"2026-12-29T01:47:45.834789711Z","level":"INFO","msg":"budget_canceled","budget_id":"01a2bf78-73dc-7282-8ff9-e5fd40ce9034","service_order_id":"os-mp-1","revision":1,"status":"CANCELED","request_id":"01a2bf7b-690c-7844-83e5-0afe0b6629e8"}
{"time":"2026-12-29T01:47:45.835030544Z","level":"INFO","msg":"payment_refund_requested","payment_id":"01a2bf78-73fc-7bb3-8207-a83bb8d0d547","budget_id":"01a2bf78-73dc-7282-8ff9-e5fd40ce9034","service_order_id":"os-mp-1","status":"REFUND_PENDING","charge_id":"ORDTST01MAZQGXQ5TAAEFESB835GWD80","request_id":"01a2bf7b-690c-7844-83e5-0afe0b6629e8"}
{"time":"2026-12-29T01:47:47.760974712Z","level":"INFO","msg":"payment_refunded","payment_id":"01a2bf78-73fc-7bb3-8207-a83bb8d0d547","budget_id":"01a2bf78-73dc-7282-8ff9-e5fd40ce9034","service_order_id":"os-mp-1","status":"REFUNDED","charge_id":"ORDTST01MAZQGXQ5TAAEFESB835GWD80"}
{"time":"2026-12-29T01:47:50.40487988Z","level":"INFO","msg":"http_request","request_id":"02ae0970-4a67-4787-8d7e-f09220f0da31","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":14.76}
{"time":"2026-12-29T01:52:32.199695097Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZQZES6NRS3BA2DGVD4A4H2","request_id":"7d31a2b9-d085-4388-8697-c1002404b3e5"}
{"time":"2026-12-29T01:52:32.200610139Z","level":"INFO","msg":"http_request","request_id":"7d31a2b9-d085-4388-8697-c1002404b3e5","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":8.466}
{"time":"2026-12-29T01:53:19.827787662Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR0X45ZC9D57R591D5EGXY","request_id":"25a355e7-648b-42d6-9ae5-358d5bd6536f"}
{"time":"2026-12-29T01:53:19.828270995Z","level":"INFO","msg":"http_request","request_id":"25a355e7-648b-42d6-9ae5-358d5bd6536f","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":6.271}
{"time":"2026-12-29T01:53:20.176275495Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR0X92X2M4SJFN0K3QE20X","request_id":"ec2678fe-3529-4bd6-b671-950820872a5b"}
{"time":"2026-12-29T01:53:20.176501829Z","level":"INFO","msg":"http_request","request_id":"ec2678fe-3529-4bd6-b671-950820872a5b","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":2.126}
{"time":"2026-12-29T01:53:22.165568788Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR0X92X2M4SJFN0K3QE20X","request_id":"971fabdd-dc0e-4b75-a048-f6f6e36ae8c7"}
{"time":"2026-12-29T01:53:22.165736038Z","level":"INFO","msg":"http_request","request_id":"971fabdd-dc0e-4b75-a048-f6f6e36ae8c7","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":1.22}
{"time":"2026-12-29T01:53:23.848479205Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR11Y7GF7TE3ZVJK6AH4ZG","request_id":"2daa89c4-e424-41f2-b76d-5db9d15a5b57"}
{"time":"2026-12-29T01:53:23.848546205Z","level":"INFO","msg":"http_request","request_id":"2daa89c4-e424-41f2-b76d-5db9d15a5b57","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":2.995}
{"time":"2026-12-29T01:53:27.484311665Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR11Y7GF7TE3ZVJK6AH4ZG","request_id":"05df7e5a-e068-4dc7-83c8-95d5ecc6cce5"}
{"time":"2026-12-29T01:53:27.515251999Z","level":"INFO","msg":"http_request","request_id":"05df7e5a-e068-4dc7-83c8-95d5ecc6cce5","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":573.882}
{"time":"2026-12-29T01:53:38.451131712Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR1G9ZJEAA13100FV8E2DG","request_id":"ebeb9e84-df02-4db5-ad74-10034291081a"}
{"time":"2026-12-29T01:53:38.451239962Z","level":"INFO","msg":"http_request","request_id":"ebeb9e84-df02-4db5-ad74-10034291081a","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":19.632}
{"time":"2026-12-29T01:54:55.510570999Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR0X45ZC9D57R591D5EGXY","request_id":"db7575fe-92a3-48bd-adc7-32bdaad4043d"}
{"time":"2026-12-29T01:54:55.510864166Z","level":"INFO","msg":"http_request","request_id":"db7575fe-92a3-48bd-adc7-32bdaad4043d","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":13.38}
{"time":"2026-12-29T01:54:56.299264416Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR1G9ZJEAA13100FV8E2DG","request_id":"426c5b8c-bb43-490b-a254-fb6453e001f0"}
{"time":"2026-12-29T01:54:56.301093666Z","level":"INFO","msg":"http_request","request_id":"426c5b8c-bb43-490b-a254-fb6453e001f0","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":38.951}
{"time":"2026-12-29T01:58:00.293616545Z","level":"WARN","msg":"payment_notice_unknown_charge","charge_id":"ORDTST01MAZR0X45ZC9D57R591D5EGXY","request_id":"4ae05055-f3f5-4394-a1a4-41f071afea2b"}
{"time":"2026-12-29T01:58:00.297084504Z","level":"INFO","msg":"http_request","request_id":"4ae05055-f3f5-4394-a1a4-41f071afea2b","method":"POST","route":"POST /v1/webhooks/mercadopago","status":200,"duration_ms":10.338}
```

### E8: make check e imagem (RNF-07, RNF-08, RNF-10)

```text
0 issues.
ok  	github.com/thiagoalmeida88/billing-service/test/bdd	4.626s	coverage: 40.3% of statements in ./...
Cobertura: 97.3% (mínimo: 80%)
No vulnerabilities found.
exit 0
imagem: user=65532:65532 tamanho=5273109 bytes
```

### E9: pedidos simultâneos depois da correção (RF-01, BUG-01)

Status, tempo e ID do pagamento de cada resposta, no *sandbox*. No log: 5 `payment_created` para 5 orçamentos, sem `payment_gateway_unavailable`.

```text
Tue Dec 29 02:33:22 UTC 2026
## clique duplo, rodada 1
201 1.774790s 01a2bfa5-68d3-7055-86f3-63bd771c91f7
200 1.775846s 01a2bfa5-68d3-7055-86f3-63bd771c91f7
pagamentos no banco: 1
## clique duplo, rodada 2
201 1.312754s 01a2bfa5-81ea-75da-9d5e-7ba73ae2541c
200 1.425216s 01a2bfa5-81ea-75da-9d5e-7ba73ae2541c
pagamentos no banco: 1
## clique duplo, rodada 3
201 1.347241s 01a2bfa5-9bf2-7adc-932d-90ccaad8a9b5
200 1.563117s 01a2bfa5-9bf2-7adc-932d-90ccaad8a9b5
pagamentos no banco: 1
## 6 pedidos ao mesmo tempo
200 1.415043s 01a2bfa5-ba91-75b9-b7ab-a78779b33e3a
200 1.394878s 01a2bfa5-ba91-75b9-b7ab-a78779b33e3a
200 1.454855s 01a2bfa5-ba91-75b9-b7ab-a78779b33e3a
200 1.427451s 01a2bfa5-ba91-75b9-b7ab-a78779b33e3a
200 1.401558s 01a2bfa5-ba91-75b9-b7ab-a78779b33e3a
201 1.445685s 01a2bfa5-ba91-75b9-b7ab-a78779b33e3a
pagamentos no banco: 1
## 4 pedidos ao mesmo tempo, cada um com um e-mail
201 1.450865s 01a2bfa5-d3ad-713c-9a0f-421582834c01
200 1.432239s 01a2bfa5-d3ad-713c-9a0f-421582834c01
200 1.487748s 01a2bfa5-d3ad-713c-9a0f-421582834c01
200 1.657801s 01a2bfa5-d3ad-713c-9a0f-421582834c01
pagamentos no banco: 1
## log
5
Tue Dec 29 02:34:08 UTC 2026

$ make check
0 issues.
Cobertura: 97.3% (mínimo: 80%)
No vulnerabilities found.
exit 0
```
