# Task 5.0: Simulador e API de cobrança e consulta

**Status:** concluída · [revisão](../reviews/05.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** high · **Depende de:** 3.0 · **Requisitos:** RF-01, RF-02, RF-08, RNF-02, RNF-04, RNF-07

<task>O cliente pede e consulta a cobrança pela API, com um simulador no lugar do Mercado Pago.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task as três rotas de pagamento respondem de verdade, sobre o Postgres e o `fakegateway`. A cobrança ainda não é dada como paga: isso chega na task 6.0.

<requirements>

### Business

- RF-01: `POST /v1/payments` responde 201, 200, 400, 403, 404, 409 ou 503.
- RF-02: as duas consultas mostram estado e, enquanto aguarda, o QR.
- RF-08: o serviço funciona sem o Mercado Pago.

### Technical

- Rotas e corpo: TechSpec §3.4. Erros: TechSpec §3.5.
- `PAYMENT_GATEWAY` e `MP_PIX_EXPIRATION`: TechSpec §3.4.
- Regras: `.claude/rules/api.md`.

</requirements>

## Subtarefas

- [x] 5.1 `api/openapi.yaml`: tag `payments`, as três rotas, schemas e exemplos; `make generate`.
- [x] 5.2 `fakegateway/gateway.go`: simulador em memória, seguro para uso concorrente.
- [x] 5.3 `httpapi/payments.go`: os handlers e a tradução dos erros.
- [x] 5.4 `config.go`: `PAYMENT_GATEWAY` (só `fake` por enquanto) e `MP_PIX_EXPIRATION`.
- [x] 5.5 `bootstrap/run.go`: montagem e `warn payment_gateway_fake`.
- [x] 5.6 `compose.yaml` com `PAYMENT_GATEWAY: fake`; regra do adapter no `.golangci.yml`.

<critical>

- `detail` de erro nunca traz o e-mail.
- Do pagamento, só o erro de validação de `payerEmail` vira 400; os outros são defeito interno, 500.
- `mercadopago` ainda não é valor aceito (task 7.0).
- Sem rota de simulação nem rotina (task 6.0).
- Não editar `api.gen.go`.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Pedidos simultâneos geram uma cobrança só, contada no simulador (RNF-04)
- [x] Banco e log capturados não têm o e-mail (RNF-02)
- [x] Sem `PAYMENT_GATEWAY`, o `serve` não sobe
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/05.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | Handlers com fake: cada status da TechSpec §3.4 | RF-01, RF-02, RNF-07 |
| Unitário | QR só enquanto aguarda pagamento | RF-02 |
| Unitário | `fakegateway`: criar, repetir a chave, 409 com outro corpo, buscar, cancelar, estornar | RF-08 |
| Unitário | `config`: gateway ausente ou inválido; limites da validade | RF-08 |
| Integração | Aprovar, cobrar, repetir e consultar pela API | RF-01, RF-02 |
| Integração | Pedidos simultâneos | RF-01, RNF-04 |
| Integração | Banco e log sem o e-mail | RNF-02 |

## Arquivos

- **Criar:** `internal/adapter/secondary/fakegateway/`, `internal/adapter/primary/httpapi/payments.go` e os testes
- **Alterar:** `api/openapi.yaml`, `api.gen.go` (via `make generate`), `httpapi/{server,budget_problem}.go`, `config.go`, `bootstrap/run.go`, `compose.yaml`, `.golangci.yml`, `test/bdd/bdd_integration_test.go` (montagem)

<notes>

## Notas da execução

### Decisões e desvios

- **`NewServer` recebe uma struct,** porque seriam sete parâmetros.
- **`budget_problem.go` virou `domain_problem.go`:** traduz também os erros do pagamento e do gateway.
- **`/problems/payment-conflict`** foi acrescentado para a gravação concorrente do pagamento.
- **Funcionário com e-mail inválido recebe 403,** e não 400: a autorização vem primeiro.
- **O simulador guarda só o hash do e-mail,** para comparar pedidos com a mesma chave.
- **"Contada no simulador":** o teste exige um 201, o resto 200 e o mesmo QR em todos, sem cobrança descartada no log.
- **A cobrança simulada vence sozinha** pelo relógio, como no Mercado Pago.
- **`approvedAt` no contrato** é quando o Billing soube do dinheiro, e não o instante do Pix.
- **`REFUND_MAX_ATTEMPTS`** ainda é constante no `run.go`; a variável é da 6.0.

</notes>
