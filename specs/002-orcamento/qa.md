# QA: Orçamento

**Spec:** `002-orcamento` · **Data:** 2026-12-21 · **Veredito:** APROVADO (depois da correção do BUG-01; a primeira rodada reprovou)
**Ambiente:** docker compose local, projeto isolado `billing-qa`, segredos aleatórios · **Commit/estado:** não commitado (base `e0830d5`, com as tasks 6.0 e 7.0 no diretório)

## Resumo

- Requisitos verificados: 19 (RF, RN e RNF) · passaram: 19 · falharam: 0
- Bugs: 1 (alta: 0, média: 0, baixa: 1), corrigido e conferido de novo (§E16)
- 114 verificações pela API, além das rodadas de concorrência

## Requisitos

| ID | Cenário (Dado/Quando/Então) | Resultado | Evidência |
|---|---|---|---|
| RF-01 | Dada a OS precificada (1×15000 e 2×5000), quando criado, então aguarda aprovação, total 25000 e validade 48 h. Dados inválidos (quantidade 0, sem itens, total 0 etc.) são recusados com o motivo | PASSOU | §E1. O caso do byte NUL está em RNF-03 / BUG-01 |
| RF-02 | Revisão maior substitui; repetida ou menor é ignorada; aprovado não é substituído (409) | PASSOU | §E2 |
| RF-03 | Dono, atendente e admin consultam por ID e por OS; outro cliente 404; mecânico 403 | PASSOU | §E3 |
| RF-04 | Dono aprova dentro da validade e repetir não muda; recusado, expirado e cancelado 409; outro cliente 404; funcionário 403 | PASSOU | §E4, §E6 |
| RF-05 | Dono recusa com os quatro motivos; fora da lista 400 | PASSOU | §E5 |
| RF-06 | Vale 48 h (configurável); vencido aparece expirado e não aceita resposta; nova revisão é aceita | PASSOU | §E6. Expiração real com `BUDGET_VALIDITY=1m`, por um override do compose só do QA |
| RF-07 | Cancelar a OS cancela o atual, menos o recusado; cancelamento antecipado impede a criação; repetir não muda | PASSOU | §E7 |
| RF-08 | Rotas de dev desligadas por padrão (404) e só para funcionário; `seed` cria um orçamento em cada estado e não duplica | PASSOU | §E8. Seed: 7 `budget_created` na primeira execução e 0 na segunda |
| RN-01 | Só "aguardando aprovação" aceita resposta | PASSOU | §E4, §E5 |
| RN-02 | Aprovado não volta atrás pelo orçamento | PASSOU | §E2, §E4 |
| RN-03 | No máximo um orçamento valendo por OS | PASSOU | §E2: 10 revisões simultâneas, vale a 11; uma só linha sem `superseded_at` no banco |
| RN-04 | Total = soma de quantidade × preço | PASSOU | §E1 |

## Não funcionais

| ID | Verificação | Resultado | Evidência |
|---|---|---|---|
| RNF-01 | Dinheiro em centavos inteiros | PASSOU | Preço 1.5 e overflow dão 400 (§E1); coluna `total_cents`; testes do total no `make check` |
| RNF-02 | Aprovação e recusa simultâneas | PASSOU | 30 rodadas, sempre um 200 e um 409 (§E10) |
| RNF-03 | Erros em problem+json, sem detalhe interno; dado inválido com status próprio | PASSOU | §E11. Falhou na primeira rodada (§E9, BUG-01) e passou depois da correção (§E16) |
| RNF-04 | OpenAPI com as rotas, exemplos e erros | PASSOU | §E12; `make check` confere o código gerado |
| RNF-05 | Sem dado pessoal nem token em log, erro ou banco | PASSOU | §E13. O banco guarda só IDs do cliente e a descrição do item |
| RNF-06 | BDD de aprovação, recusa e expiração | PASSOU | §E14 |
| RNF-07 | Cobertura ≥ 80% | PASSOU | §E14: 97,6%. O SonarCloud não foi conferido: o estado não está commitado nem no CI |

Imagem (§E15): 14,7 MB de arquivos no contêiner (limite de 50 MB), usuário `65532:65532`.

## Evidências

Os tokens aparecem como `$TOKEN_*`. `A` e `B` são clientes do QA; `SEED` é o `seed-customer-1`.

### E1: RF-01

```text
# RF-01 criação: 1x15000 + 2x5000  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-rf01-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", …'
HTTP/1.1 201 Created
content-type: application/json
{"createdAt":"2026-12-21T20:37:42.687363Z","current":true,"id":"01a29a53-089f-75d3-8713-66fe6238dabb","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf01-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:42.687363Z"}

# RF-01 inválido: quantidade 0 = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 0, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items[0].quantity: must be between 1 and 9999","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: sem itens = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": []}'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items: must have 1 to 100 items","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: total 0 = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 0}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "quan…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items: total must be greater than zero","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: preço negativo = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": -1}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "qua…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items[0].unitPriceCents: must not be negative","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: preço fracionado = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 1.5}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "qu…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: quantidade 10000 = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 10000, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items[0].quantity: must be between 1 and 9999","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: 101 itens = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items: must have 1 to 100 items","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: overflow do total = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 9999, "unitPriceCents": 9223372036854775807}, {"type": "PART", "referenceId": "part-filter", "description": "F…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items: total is too large","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: descrição vazia = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "", "quantity": 1, "unitPriceCents": 15000}]}'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items[0].description: must have 1 to 200 characters and not be blank","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: tipo desconhecido = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "X", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}]}'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items[0].type: must be SERVICE or PART","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: revisão 0 = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "qa-customer-a", "revision": 0, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"revision: must be at least 1","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: cliente vazio = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "quantity": 2,…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"customerId: must have 1 to 64 characters among letters, digits, '.', '_' and '-'","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: cliente com espaço = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-inv-54eaa0", "customerId": "a b", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "quantity":…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"customerId: must have 1 to 64 characters among letters, digits, '.', '_' and '-'","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: ID de OS com caractere proibido = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "os ruim!", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "quant…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"serviceOrderId: must have 1 to 64 characters among letters, digits, '.', '_' and '-'","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-01 inválido: JSON malformado = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}
```

### E2: RF-02 e RN-03

```text
# RF-02 recusa da revisão 1  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0979-79e8-a644-5c3d4bc398a3/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "PRICE_TOO_HIGH"}'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:42.905619Z","current":true,"id":"01a29a53-0979-79e8-a644-5c3d4bc398a3","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:42.916986Z","rejectionReason":"PRICE_TOO_HIGH","revision":1,"serviceOrderId":"qa-rf02-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:42.905619Z"}

# RF-02 revisão 2 depois da recusa  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-rf02-54eaa0", "customerId": "qa-customer-a", "revision": 2, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", …'
HTTP/1.1 201 Created
content-type: application/json
{"createdAt":"2026-12-21T20:37:42.925903Z","current":true,"id":"01a29a53-098d-7e75-8130-040fb6036859","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":2,"serviceOrderId":"qa-rf02-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:42.925903Z"}

# RF-02 revisão 1 deixa de ser a atual  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0979-79e8-a644-5c3d4bc398a3' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:42.905619Z","current":false,"id":"01a29a53-0979-79e8-a644-5c3d4bc398a3","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:42.916986Z","rejectionReason":"PRICE_TOO_HIGH","revision":1,"serviceOrderId":"qa-rf02-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:42.905619Z"}

# RF-02 aprovar a revisão 1 = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0979-79e8-a644-5c3d4bc398a3/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"A newer revision replaced this budget.","instance":"/v1/budgets/01a29a53-0979-79e8-a644-5c3d4bc398a3/approve","status":409,"title":"Conflict","type":"/problems/budget-superseded"}

# RF-02 revisão 2 repetida: nada muda  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-rf02-54eaa0", "customerId": "qa-customer-a", "revision": 2, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 3, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", …'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:42.925903Z","current":true,"id":"01a29a53-098d-7e75-8130-040fb6036859","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":2,"serviceOrderId":"qa-rf02-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:42.925903Z"}

# RF-02 revisão menor é ignorada  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-rf02-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", …'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:42.925903Z","current":true,"id":"01a29a53-098d-7e75-8130-040fb6036859","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":2,"serviceOrderId":"qa-rf02-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:42.925903Z"}

# RF-02 aprova a revisão 2  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-098d-7e75-8130-040fb6036859/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"approvedAt":"2026-12-21T20:37:42.980419Z","createdAt":"2026-12-21T20:37:42.925903Z","current":true,"id":"01a29a53-098d-7e75-8130-040fb6036859","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":2,"serviceOrderId":"qa-rf02-54eaa0","status":"APPROVED","totalCents":25000,"validUntil":"2026-12-23T20:37:42.925903Z"}

# RF-02 revisão maior sobre aprovado = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-rf02-54eaa0", "customerId": "qa-customer-a", "revision": 3, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", …'
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget was already approved.","instance":"/v1/dev/budgets","status":409,"title":"Conflict","type":"/problems/budget-already-approved"}

# RF-02 o aprovado continua sendo o atual  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-098d-7e75-8130-040fb6036859' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"approvedAt":"2026-12-21T20:37:42.980419Z","createdAt":"2026-12-21T20:37:42.925903Z","current":true,"id":"01a29a53-098d-7e75-8130-040fb6036859","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":2,"serviceOrderId":"qa-rf02-54eaa0","status":"APPROVED","totalCents":25000,"validUntil":"2026-12-23T20:37:42.925903Z"}

# RN-03 10 revisões simultâneas: vale a maior  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-rn3-54eaa0' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:45.033497Z","current":true,"id":"01a29a53-11c9-77f5-8b8f-0342940f2016","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":11,"serviceOrderId":"qa-rn3-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:45.033497Z"}

# status das 10 requisições simultâneas: [201, 201, 200, 201, 201, 201, 200, 200, 200, 201]; OS=qa-rn3-54eaa0
```

### E3: RF-03

```text
# RF-03 GET por ID como A  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.008672Z","current":true,"id":"01a29a53-09e0-7ac2-bb69-676d105af200","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf03-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.008672Z"}

# RF-03 GET pela OS como A  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-rf03-54eaa0' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.008672Z","current":true,"id":"01a29a53-09e0-7ac2-bb69-676d105af200","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf03-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.008672Z"}

# RF-03 GET por ID como ATT  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.008672Z","current":true,"id":"01a29a53-09e0-7ac2-bb69-676d105af200","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf03-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.008672Z"}

# RF-03 GET pela OS como ATT  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-rf03-54eaa0' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.008672Z","current":true,"id":"01a29a53-09e0-7ac2-bb69-676d105af200","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf03-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.008672Z"}

# RF-03 GET por ID como ADM  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200' -H "Authorization: Bearer $TOKEN_ADM"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.008672Z","current":true,"id":"01a29a53-09e0-7ac2-bb69-676d105af200","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf03-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.008672Z"}

# RF-03 GET pela OS como ADM  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-rf03-54eaa0' -H "Authorization: Bearer $TOKEN_ADM"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.008672Z","current":true,"id":"01a29a53-09e0-7ac2-bb69-676d105af200","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf03-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.008672Z"}

# RF-03 GET por ID como B  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200' -H "Authorization: Bearer $TOKEN_B"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200","status":404,"title":"Not Found","type":"about:blank"}

# RF-03 GET pela OS como B  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-rf03-54eaa0' -H "Authorization: Bearer $TOKEN_B"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/budgets","status":404,"title":"Not Found","type":"about:blank"}

# RF-03 GET por ID como MEC  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200' -H "Authorization: Bearer $TOKEN_MEC"
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200","status":403,"title":"Forbidden","type":"about:blank"}

# RF-03 GET pela OS como MEC  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-rf03-54eaa0' -H "Authorization: Bearer $TOKEN_MEC"
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/budgets","status":403,"title":"Forbidden","type":"about:blank"}

# RF-03 GET por ID como None  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200'
HTTP/1.1 401 Unauthorized
content-type: application/problem+json
www-authenticate: Bearer realm="billing-service"
{"instance":"/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200","status":401,"title":"Unauthorized","type":"about:blank"}

# RF-03 GET pela OS como None  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-rf03-54eaa0'
HTTP/1.1 401 Unauthorized
content-type: application/problem+json
www-authenticate: Bearer realm="billing-service"
{"instance":"/v1/budgets","status":401,"title":"Unauthorized","type":"about:blank"}

# RF-03 ID malformado = 400  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/abc' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/budgets/abc","status":400,"title":"Bad Request","type":"about:blank"}

# RF-03 ID inexistente = 404  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01890000-0000-7000-8000-000000000000' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/budgets/01890000-0000-7000-8000-000000000000","status":404,"title":"Not Found","type":"about:blank"}

# RF-03 sem serviceOrderId = 400  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# RF-03 OS sem orçamento = 404  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=nada' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/budgets","status":404,"title":"Not Found","type":"about:blank"}

# rota inexistente = 404  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/nada' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/nada","status":404,"title":"Not Found","type":"about:blank"}

# método errado = 405  [ok]
$ curl -sS -i -X DELETE 'http://localhost:18080/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 405 Method Not Allowed
allow: GET, HEAD
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-09e0-7ac2-bb69-676d105af200","status":405,"title":"Method Not Allowed","type":"about:blank"}
```

### E4: RF-04

```text
# RF-04 aprovar como B  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve' -H "Authorization: Bearer $TOKEN_B"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve","status":404,"title":"Not Found","type":"about:blank"}

# RF-04 aprovar como ATT  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve","status":403,"title":"Forbidden","type":"about:blank"}

# RF-04 aprovar como ADM  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve' -H "Authorization: Bearer $TOKEN_ADM"
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve","status":403,"title":"Forbidden","type":"about:blank"}

# RF-04 aprovar como MEC  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve' -H "Authorization: Bearer $TOKEN_MEC"
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve","status":403,"title":"Forbidden","type":"about:blank"}

# RF-04 aprovar como None  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve'
HTTP/1.1 401 Unauthorized
content-type: application/problem+json
www-authenticate: Bearer realm="billing-service"
{"instance":"/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve","status":401,"title":"Unauthorized","type":"about:blank"}

# RF-04 continua pendente  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.177108Z","current":true,"id":"01a29a53-0a89-71bd-afd1-8fa4897fac51","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf04-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.177108Z"}

# RF-04 dono aprova  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"approvedAt":"2026-12-21T20:37:43.270315Z","createdAt":"2026-12-21T20:37:43.177108Z","current":true,"id":"01a29a53-0a89-71bd-afd1-8fa4897fac51","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf04-54eaa0","status":"APPROVED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.177108Z"}

# RF-04 repetir não muda nada  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"approvedAt":"2026-12-21T20:37:43.270315Z","createdAt":"2026-12-21T20:37:43.177108Z","current":true,"id":"01a29a53-0a89-71bd-afd1-8fa4897fac51","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf04-54eaa0","status":"APPROVED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.177108Z"}

# RF-04 data igual na leitura  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"approvedAt":"2026-12-21T20:37:43.270315Z","createdAt":"2026-12-21T20:37:43.177108Z","current":true,"id":"01a29a53-0a89-71bd-afd1-8fa4897fac51","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf04-54eaa0","status":"APPROVED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.177108Z"}

# RN-02 recusar aprovado = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "NOT_NOW"}'
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget state does not allow this operation.","instance":"/v1/budgets/01a29a53-0a89-71bd-afd1-8fa4897fac51/reject","status":409,"title":"Conflict","type":"/problems/budget-invalid-transition"}

# RF-04 aprovar recusado = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b05-7eff-b215-f9f07c9ca6f2/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget state does not allow this operation.","instance":"/v1/budgets/01a29a53-0b05-7eff-b215-f9f07c9ca6f2/approve","status":409,"title":"Conflict","type":"/problems/budget-invalid-transition"}

# RF-04 aprovar cancelado = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b21-754a-8539-2dc6b0c207e2/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget state does not allow this operation.","instance":"/v1/budgets/01a29a53-0b21-754a-8539-2dc6b0c207e2/approve","status":409,"title":"Conflict","type":"/problems/budget-invalid-transition"}

# RF-04 estado não mudou  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0b21-754a-8539-2dc6b0c207e2' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"canceledAt":"2026-12-21T20:37:43.337945Z","createdAt":"2026-12-21T20:37:43.32933Z","current":true,"id":"01a29a53-0b21-754a-8539-2dc6b0c207e2","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf04c-54eaa0","status":"CANCELED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.32933Z"}
```

### E5: RF-05

```text
# RF-05 recusa PRICE_TOO_HIGH  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b45-7a5f-a68e-6836f43eda6f/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "PRICE_TOO_HIGH"}'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.365647Z","current":true,"id":"01a29a53-0b45-7a5f-a68e-6836f43eda6f","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:43.376082Z","rejectionReason":"PRICE_TOO_HIGH","revision":1,"serviceOrderId":"qa-rf050-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.365647Z"}

# RF-05 recusa NOT_NOW  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b59-778b-8c5a-6e6b45b654da/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "NOT_NOW"}'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.38547Z","current":true,"id":"01a29a53-0b59-778b-8c5a-6e6b45b654da","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:43.397265Z","rejectionReason":"NOT_NOW","revision":1,"serviceOrderId":"qa-rf051-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.38547Z"}

# RF-05 recusa ELSEWHERE  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b6e-794f-be82-8eebb16823d3/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "ELSEWHERE"}'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.406581Z","current":true,"id":"01a29a53-0b6e-794f-be82-8eebb16823d3","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:43.417927Z","rejectionReason":"ELSEWHERE","revision":1,"serviceOrderId":"qa-rf052-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.406581Z"}

# RF-05 recusa OTHER  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b83-7c83-8e1b-7b6f31051a2b/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "OTHER"}'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.427781Z","current":true,"id":"01a29a53-0b83-7c83-8e1b-7b6f31051a2b","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:43.440319Z","rejectionReason":"OTHER","revision":1,"serviceOrderId":"qa-rf053-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.427781Z"}

# RF-05 mesma recusa de novo  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b83-7c83-8e1b-7b6f31051a2b/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "OTHER"}'
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.427781Z","current":true,"id":"01a29a53-0b83-7c83-8e1b-7b6f31051a2b","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:43.440319Z","rejectionReason":"OTHER","revision":1,"serviceOrderId":"qa-rf053-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.427781Z"}

# RF-05 outro motivo depois = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0b83-7c83-8e1b-7b6f31051a2b/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "NOT_NOW"}'
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget state does not allow this operation.","instance":"/v1/budgets/01a29a53-0b83-7c83-8e1b-7b6f31051a2b/reject","status":409,"title":"Conflict","type":"/problems/budget-invalid-transition"}

# RF-05 fora da lista = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": "TOO_SLOW"}'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"reason: must be PRICE_TOO_HIGH, NOT_NOW, ELSEWHERE or OTHER","instance":"/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject","status":400,"title":"Bad Request","type":"about:blank"}

# RF-05 sem motivo = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject' -H "Authorization: Bearer $TOKEN_A" -d '{}'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"reason: must be PRICE_TOO_HIGH, NOT_NOW, ELSEWHERE or OTHER","instance":"/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject","status":400,"title":"Bad Request","type":"about:blank"}

# RF-05 JSON quebrado = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject' -H "Authorization: Bearer $TOKEN_A" -d '{'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject","status":400,"title":"Bad Request","type":"about:blank"}

# RF-05 motivo numérico = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject' -H "Authorization: Bearer $TOKEN_A" -d '{"reason": 1}'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"The request body or parameters are invalid.","instance":"/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject","status":400,"title":"Bad Request","type":"about:blank"}

# RF-05 recusar como B  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject' -H "Authorization: Bearer $TOKEN_B" -d '{"reason": "NOT_NOW"}'
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject","status":404,"title":"Not Found","type":"about:blank"}

# RF-05 recusar como ATT  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject' -H "Authorization: Bearer $TOKEN_ATT" -d '{"reason": "NOT_NOW"}'
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject","status":403,"title":"Forbidden","type":"about:blank"}

# RF-05 recusar como None  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject' -d '{"reason": "NOT_NOW"}'
HTTP/1.1 401 Unauthorized
content-type: application/problem+json
www-authenticate: Bearer realm="billing-service"
{"instance":"/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a/reject","status":401,"title":"Unauthorized","type":"about:blank"}

# RF-05 continua pendente  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0bab-73ef-ad9c-a886f660326a' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.467245Z","current":true,"id":"01a29a53-0bab-73ef-ad9c-a886f660326a","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-rf05x-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.467245Z"}
```

### E6: RF-06

```text
# RF-06 expirado aparece EXPIRED  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a52-94c7-7034-bdbd-693d26c72789' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-19T20:36:13.031012Z","current":true,"id":"01a29a52-94c7-7034-bdbd-693d26c72789","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":2,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"seed-os-expired","status":"EXPIRED","totalCents":25000,"validUntil":"2026-12-21T20:36:13.031012Z"}

# RF-06 aprovar expirado = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a52-94c7-7034-bdbd-693d26c72789/approve' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget expired without an answer.","instance":"/v1/budgets/01a29a52-94c7-7034-bdbd-693d26c72789/approve","status":409,"title":"Conflict","type":"/problems/budget-expired"}

# RF-06 recusar expirado = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a52-94c7-7034-bdbd-693d26c72789/reject' -H "Authorization: Bearer $TOKEN_SEED" -d '{"reason": "NOT_NOW"}'
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget expired without an answer.","instance":"/v1/budgets/01a29a52-94c7-7034-bdbd-693d26c72789/reject","status":409,"title":"Conflict","type":"/problems/budget-expired"}

# RF-06 atendente vê EXPIRED  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a52-94c7-7034-bdbd-693d26c72789' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-19T20:36:13.031012Z","current":true,"id":"01a29a52-94c7-7034-bdbd-693d26c72789","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":2,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"seed-os-expired","status":"EXPIRED","totalCents":25000,"validUntil":"2026-12-21T20:36:13.031012Z"}

# RF-06 prazo configurável: BUDGET_VALIDITY=1m  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-ttl-c2205b", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "…'
HTTP/1.1 201 Created
content-type: application/json
{"createdAt":"2026-12-21T20:38:04.025617Z","current":true,"id":"01a29a53-5bf9-79e4-b1a9-38b12e632a0d","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-ttl-c2205b","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-21T20:39:04.025617Z"}

# RF-06 expira pelo tempo real  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-5bf9-79e4-b1a9-38b12e632a0d' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:38:04.025617Z","current":true,"id":"01a29a53-5bf9-79e4-b1a9-38b12e632a0d","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-ttl-c2205b","status":"EXPIRED","totalCents":25000,"validUntil":"2026-12-21T20:39:04.025617Z"}

# RF-06 aprovar depois do prazo = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-5bf9-79e4-b1a9-38b12e632a0d/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget expired without an answer.","instance":"/v1/budgets/01a29a53-5bf9-79e4-b1a9-38b12e632a0d/approve","status":409,"title":"Conflict","type":"/problems/budget-expired"}

# RF-06 atendente manda nova revisão  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-ttl-c2205b", "customerId": "qa-customer-a", "revision": 2, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "…'
HTTP/1.1 201 Created
content-type: application/json
{"createdAt":"2026-12-21T20:39:07.21899Z","current":true,"id":"01a29a54-52d2-7fd8-8687-8c679a9006b9","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":2,"serviceOrderId":"qa-ttl-c2205b","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-21T20:40:07.21899Z"}
```

### E7: RF-07

```text
# RF-07 cancelar pendente = 204  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/service-orders/qa-c1-54eaa0/cancel' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 204 No Content

# RF-07 fica cancelado  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0bfd-79fe-a101-cad06dd3e708' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"canceledAt":"2026-12-21T20:37:43.56162Z","createdAt":"2026-12-21T20:37:43.549623Z","current":true,"id":"01a29a53-0bfd-79fe-a101-cad06dd3e708","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-c1-54eaa0","status":"CANCELED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.549623Z"}

# RF-07 cancelado não aprova  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-0bfd-79fe-a101-cad06dd3e708/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget state does not allow this operation.","instance":"/v1/budgets/01a29a53-0bfd-79fe-a101-cad06dd3e708/approve","status":409,"title":"Conflict","type":"/problems/budget-invalid-transition"}

# RF-07 repetir = 204  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/service-orders/qa-c1-54eaa0/cancel' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 204 No Content

# RF-07 nova revisão de OS cancelada = 409  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-c1-54eaa0", "customerId": "qa-customer-a", "revision": 2, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "q…'
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The service order was canceled.","instance":"/v1/dev/budgets","status":409,"title":"Conflict","type":"/problems/service-order-canceled"}

# RF-07 cancelar antes do orçamento = 204  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/service-orders/qa-c2-54eaa0/cancel' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 204 No Content

# RF-07 orçamento não é criado depois  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-c2-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "q…'
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The service order was canceled.","instance":"/v1/dev/budgets","status":409,"title":"Conflict","type":"/problems/service-order-canceled"}

# RF-07 nada foi criado  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=qa-c2-54eaa0' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/budgets","status":404,"title":"Not Found","type":"about:blank"}

# RF-07 aprovado é cancelado  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0c5d-7695-9e97-7e2f648c5051' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"approvedAt":"2026-12-21T20:37:43.658654Z","canceledAt":"2026-12-21T20:37:43.6684Z","createdAt":"2026-12-21T20:37:43.64541Z","current":true,"id":"01a29a53-0c5d-7695-9e97-7e2f648c5051","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-c3-54eaa0","status":"CANCELED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.64541Z"}

# RF-07 recusado continua recusado  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-0c88-7d55-a00e-5a18d5f75d16' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.688832Z","current":true,"id":"01a29a53-0c88-7d55-a00e-5a18d5f75d16","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:43.70352Z","rejectionReason":"NOT_NOW","revision":1,"serviceOrderId":"qa-c4-54eaa0","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:43.688832Z"}

# RF-07 mecânico não cancela = 403  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/service-orders/qa-c5-54eaa0/cancel' -H "Authorization: Bearer $TOKEN_MEC"
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/dev/service-orders/qa-c5-54eaa0/cancel","status":403,"title":"Forbidden","type":"about:blank"}

# RF-07 cliente não cancela = 403  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/service-orders/qa-c5-54eaa0/cancel' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/dev/service-orders/qa-c5-54eaa0/cancel","status":403,"title":"Forbidden","type":"about:blank"}

# RF-07 ID de OS malformado = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/service-orders/x%20y/cancel' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"serviceOrderId: must have 1 to 64 characters among letters, digits, '.', '_' and '-'","instance":"/v1/dev/service-orders/x%20y/cancel","status":400,"title":"Bad Request","type":"about:blank"}

# 20 rodadas de criar x cancelar simultâneos (criar, cancelar, GET, estado): {(409, 204, 404, None): 14, (201, 204, 200, 'CANCELED'): 6}

# RF-07 expirado é cancelado com a OS  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a54-52e1-7d4b-b2af-950e217c8f44' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 200 OK
content-type: application/json
{"canceledAt":"2026-12-21T20:40:10.313605Z","createdAt":"2026-12-21T20:39:07.23383Z","current":true,"id":"01a29a54-52e1-7d4b-b2af-950e217c8f44","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-ttlc-c2205b","status":"CANCELED","totalCents":25000,"validUntil":"2026-12-21T20:40:07.23383Z"}
```

### E8: RF-08

```text
# RF-08 rota de criar desligada por padrão  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-off-e554b0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "…'
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/dev/budgets","status":404,"title":"Not Found","type":"about:blank"}

# RF-08 rota de cancelar desligada por padrão  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/service-orders/qa-off-e554b0/cancel' -H "Authorization: Bearer $TOKEN_ATT"
HTTP/1.1 404 Not Found
content-type: application/problem+json
{"instance":"/v1/dev/service-orders/qa-off-e554b0/cancel","status":404,"title":"Not Found","type":"about:blank"}

# RF-08 desligada e sem token continua 401  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -d '{}'
HTTP/1.1 401 Unauthorized
content-type: application/problem+json
www-authenticate: Bearer realm="billing-service"
{"instance":"/v1/dev/budgets","status":401,"title":"Unauthorized","type":"about:blank"}

# RF-08 seed-os-pending = PENDING_APPROVAL  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=seed-os-pending' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:13.001282Z","current":true,"id":"01a29a52-94a9-748c-b440-6baac4d5910f","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":2,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"seed-os-pending","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:13.001282Z"}

# RF-08 seed-os-approved = APPROVED  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=seed-os-approved' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 200 OK
content-type: application/json
{"approvedAt":"2026-12-21T20:37:13.027974Z","createdAt":"2026-12-21T20:37:13.02611Z","current":true,"id":"01a29a52-94c2-71c9-9031-b3bfb55d2e4a","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":2,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"seed-os-approved","status":"APPROVED","totalCents":25000,"validUntil":"2026-12-23T20:37:13.02611Z"}

# RF-08 seed-os-rejected = REJECTED  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=seed-os-rejected' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:13.029449Z","current":true,"id":"01a29a52-94c5-7733-8925-1c6fc9a7822a","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":2,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"rejectedAt":"2026-12-21T20:37:13.030656Z","rejectionReason":"PRICE_TOO_HIGH","revision":1,"serviceOrderId":"seed-os-rejected","status":"REJECTED","totalCents":25000,"validUntil":"2026-12-23T20:37:13.029449Z"}

# RF-08 seed-os-expired = EXPIRED  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=seed-os-expired' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-19T20:36:13.031012Z","current":true,"id":"01a29a52-94c7-7034-bdbd-693d26c72789","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":2,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"seed-os-expired","status":"EXPIRED","totalCents":25000,"validUntil":"2026-12-21T20:36:13.031012Z"}

# RF-08 seed-os-canceled = CANCELED  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=seed-os-canceled' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 200 OK
content-type: application/json
{"canceledAt":"2026-12-21T20:37:13.032702Z","createdAt":"2026-12-21T20:37:13.031817Z","current":true,"id":"01a29a52-94c7-7d15-90d5-13e3d6a9e236","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":2,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"seed-os-canceled","status":"CANCELED","totalCents":25000,"validUntil":"2026-12-23T20:37:13.031817Z"}

# RF-08 seed-os-revised = PENDING_APPROVAL  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets?serviceOrderId=seed-os-revised' -H "Authorization: Bearer $TOKEN_SEED"
HTTP/1.1 200 OK
content-type: application/json
{"createdAt":"2026-12-21T20:37:13.034809Z","current":true,"id":"01a29a52-94ca-7cf3-880e-ed4b7db4fc09","items":[{"description":"Troca de óleo","quantity":1,"referenceId":"seed-svc-oil-change","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro de óleo","quantity":1,"referenceId":"seed-part-oil-filter","type":"PART","unitPriceCents":5000}],"revision":2,"serviceOrderId":"seed-os-revised","status":"PENDING_APPROVAL","totalCents":20000,"validUntil":"2026-12-23T20:37:13.034809Z"}

# RF-08 rota de dev ligada, como MEC  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_MEC" -d '{"serviceOrderId": "qa-devMEC-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc"…'
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/dev/budgets","status":403,"title":"Forbidden","type":"about:blank"}

# RF-08 rota de dev ligada, como A  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_A" -d '{"serviceOrderId": "qa-devA-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", …'
HTTP/1.1 403 Forbidden
content-type: application/problem+json
{"instance":"/v1/dev/budgets","status":403,"title":"Forbidden","type":"about:blank"}

# RF-08 rota de dev ligada, como None  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -d '{"serviceOrderId": "qa-devNone-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc…'
HTTP/1.1 401 Unauthorized
content-type: application/problem+json
www-authenticate: Bearer realm="billing-service"
{"instance":"/v1/dev/budgets","status":401,"title":"Unauthorized","type":"about:blank"}

# RF-08 rota de dev ligada, como ADM  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ADM" -d '{"serviceOrderId": "qa-devADM-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc"…'
HTTP/1.1 201 Created
content-type: application/json
{"createdAt":"2026-12-21T20:37:43.786253Z","current":true,"id":"01a29a53-0cea-7410-a252-6a129aa91f22","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-devADM-54eaa0","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T20:37:43.786253Z"}
```

### E9: sondagens (RNF-03)

```text
# sonda: revisão acima de int32 não pode virar 500  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-big-54eaa0", "customerId": "qa-customer-a", "revision": 3000000000, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa…'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"revision: is out of range","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# sonda: descrição com byte NUL não pode virar 500  [FALHOU]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-nul-54eaa0", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "a\u0000b", "quantity": 1, "unitPriceCents": 15000}]}'
HTTP/1.1 500 Internal Server Error
content-type: application/problem+json
{"instance":"/v1/dev/budgets","status":500,"title":"Internal Server Error","type":"about:blank"}
```

### E10: RNF-02

```text
# 30 rodadas de approve x reject simultâneos: {(200, 409): 30}
# resposta 409 da última rodada
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-103a-7f1b-bf52-3b6a6eb3bff6/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 409 Conflict
content-type: application/problem+json
{"detail":"The budget changed at the same time. Read it again before retrying.","instance":"/v1/budgets/01a29a53-103a-7f1b-bf52-3b6a6eb3bff6/approve","status":409,"title":"Conflict","type":"/problems/budget-conflict"}
```

### E11: RNF-03, banco fora do ar

```text
# RNF-03 /ready sem banco = 503  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/ready'
HTTP/1.1 503 Service Unavailable
content-type: application/problem+json
{"instance":"/v1/ready","status":503,"title":"Service Unavailable","type":"about:blank"}

# RNF-03 /health sem banco = 200  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/health'
HTTP/1.1 200 OK
content-type: application/json
{"status":"ok"}

# RNF-03 consulta sem banco = 500 sem detalhe interno  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/budgets/01a29a53-4ed1-7015-8117-c51e603ee5f7' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 500 Internal Server Error
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-4ed1-7015-8117-c51e603ee5f7","status":500,"title":"Internal Server Error","type":"about:blank"}

# RNF-03 aprovar sem banco = 500  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/budgets/01a29a53-4ed1-7015-8117-c51e603ee5f7/approve' -H "Authorization: Bearer $TOKEN_A"
HTTP/1.1 500 Internal Server Error
content-type: application/problem+json
{"instance":"/v1/budgets/01a29a53-4ed1-7015-8117-c51e603ee5f7/approve","status":500,"title":"Internal Server Error","type":"about:blank"}

# /ready volta a 200  [ok]
$ curl -sS -i -X GET 'http://localhost:18080/v1/ready'
HTTP/1.1 200 OK
content-type: application/json
{"status":"ok"}
```

### E12: RNF-04, contrato

```text
GET /v1/health respostas=200,500 sem_exemplo=- corpo=-
GET /v1/ready respostas=200,500,503 sem_exemplo=- corpo=-
GET /v1/budgets/{budgetId} respostas=200,400,401,403,404,500 sem_exemplo=- corpo=-
GET /v1/budgets respostas=200,400,401,403,404,500 sem_exemplo=- corpo=-
POST /v1/budgets/{budgetId}/approve respostas=200,400,401,403,404,409,500 sem_exemplo=- corpo=-
POST /v1/budgets/{budgetId}/reject respostas=200,400,401,403,404,409,500 sem_exemplo=- corpo=com exemplo
POST /v1/dev/budgets respostas=201,200,400,401,403,404,409,500 sem_exemplo=- corpo=com exemplo
POST /v1/dev/service-orders/{serviceOrderId}/cancel respostas=204,400,401,403,404,409,500 sem_exemplo=- corpo=-
```

### E13: RNF-05, logs e banco

```text
Ocorrências nos logs da API e do seed:
log 'qa-customer': 0
log 'seed-customer': 0
log 'qa-desc': 0
log 'Troca de': 0
log 'Filtro': 0
log 'eyJ': 0
log 'Bearer': 0
log 'JWT_SECRET': 0
log 'SENHA': 0

Colunas do banco:
budget_items: budget_id, position, type, reference_id, description, quantity, unit_price_cents
budgets: id, service_order_id, customer_id, revision, status, total_cents, rejection_reason, created_at, valid_until, approved_at, rejected_at, canceled_at, superseded_at, version
canceled_service_orders: service_order_id, canceled_at
schema_migrations: version, dirty
```

### E14: make check e BDD

```text
0 issues.
Cobertura: 97.6% (mínimo: 80%)
No vulnerabilities found.
13 scenarios (13 passed)
62 steps (62 passed)
ok  	github.com/thiagoalmeida88/billing-service/test/bdd	1.901s
```

### E15: imagem

```text
IMAGE                   ID             DISK USAGE   CONTENT SIZE   EXTRA
billing-service:local   b2cdd037484d       4.93MB             0B        
user=65532:65532
export bytes:  14691840
```

### E16: BUG-01 depois da correção

```text
# BUG-01 descrição com byte NUL = 400  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-nul-4de38b", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "a\u0000b", "quantity": 1, "unitPriceCents": 15000}]}'
HTTP/1.1 400 Bad Request
content-type: application/problem+json
{"detail":"items[0].description: must have 1 to 200 characters, not be blank and not contain U+0000","instance":"/v1/dev/budgets","status":400,"title":"Bad Request","type":"about:blank"}

# descrição normal continua 201  [ok]
$ curl -sS -i -X POST 'http://localhost:18080/v1/dev/budgets' -H "Authorization: Bearer $TOKEN_ATT" -d '{"serviceOrderId": "qa-ok-4de38b", "customerId": "qa-customer-a", "revision": 1, "items": [{"type": "SERVICE", "referenceId": "svc-oil", "description": "Troca de oleo qa-desc", "quantity": 1, "unitPriceCents": 15000}, {"type": "PART", "referenceId": "part-filter", "description": "Filtro qa-desc", "q…'
HTTP/1.1 201 Created
content-type: application/json
{"createdAt":"2026-12-21T21:21:12.286117Z","current":true,"id":"01a29a7a-da5e-71e0-b163-a085c7dbb120","items":[{"description":"Troca de oleo qa-desc","quantity":1,"referenceId":"svc-oil","type":"SERVICE","unitPriceCents":15000},{"description":"Filtro qa-desc","quantity":2,"referenceId":"part-filter","type":"PART","unitPriceCents":5000}],"revision":1,"serviceOrderId":"qa-ok-4de38b","status":"PENDING_APPROVAL","totalCents":25000,"validUntil":"2026-12-23T21:21:12.286117Z"}
```

`make check` depois da correção: passou, cobertura de 97,6%, 0 issues de lint e nenhuma vulnerabilidade.

## Bugs

| ID | Severidade | Requisito | Descrição | Como reproduzir |
|---|---|---|---|---|
| BUG-01 (corrigido) | baixa | RNF-03 (e RF-01) | Descrição de item com o caractere U+0000 passa pela validação do domínio, o Postgres a rejeita (SQLSTATE 22021) e a API responde 500. Nada é vazado na resposta. Hoje só a rota de dev alcança o caso; na spec de eventos, a mesma validação receberá o `os.service-order.priced`, e a mensagem falharia em toda reentrega | Com `DEV_ROUTES_ENABLED=true`, `POST /v1/dev/budgets` com `"description":"a\u0000b"` (§E9) |

## Observações (não são bugs)

- O `compose.yaml` não repassa `BUDGET_VALIDITY`; o ambiente local usa 48 h (já documentado).

## Conclusão

Os 19 requisitos passam. O BUG-01 foi corrigido a pedido do usuário, fora das tasks: a validação da descrição (`internal/domain/budget/item.go`) recusa U+0000, com o teste `TestNewInvalid/RF-01 RNF-03 ...`. A correção não passou pelo `task-reviewer`. As evidências §E9 mostram o comportamento anterior. A migração `000002` continua pendente de revisão humana.
