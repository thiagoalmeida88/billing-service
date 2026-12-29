# Task 2.0: Banco: migração e repositório

**Status:** concluída · [revisão](../reviews/02.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** high · **Depende de:** 1.0 · **Requisitos:** RF-01, RF-05, RF-06, RN-02, RNF-01, RNF-02, RNF-04

<task>Os pagamentos são gravados no Postgres, um por orçamento, e só uma rotina por vez confere cada um.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task existe a tabela `payments`, com o repositório e as portas de saída do banco. As operações de pagamento entram na unidade de trabalho da OS, para pagamento e orçamento mudarem na mesma transação.

<requirements>

### Business

- RN-02: o banco recusa um segundo pagamento do mesmo orçamento.
- RF-05, RF-06: pagamento e orçamento são gravados juntos ou não são gravados.
- RNF-04: duas rotinas ao mesmo tempo nunca reservam o mesmo pagamento.

### Technical

- Tabela, restrições, `ClaimDue` e `Schedule`: TechSpec §3.3.
- Portas `PaymentRepository` e `ServiceOrderTx`: TechSpec §3.1.
- Regras: `.claude/rules/banco.md`.

</requirements>

## Subtarefas

- [x] 2.1 `db/migrations/000003_payments.{up,down}.sql`.
- [x] 2.2 `db/queries/payments.sql` e `make generate`.
- [x] 2.3 `port/outgoing.go`: `PaymentRepository` e as operações novas da `ServiceOrderTx`.
- [x] 2.4 `postgres/payment_store.go`: o repositório.
- [x] 2.5 `postgres/budget_store.go`: as operações novas na transação da OS.
- [x] 2.6 Ampliar o `fakeUnitOfWork` dos testes de `service`, para o pacote compilar.

<critical>

- Não alterar as migrações `000001` e `000002`.
- O e-mail do pagador não tem coluna.
- Não editar `sqlcgen/` à mão.
- Nenhum caso de uso novo (tasks 3.0 e 4.0).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Subir e desfazer a migração funciona
- [x] O segundo pagamento do mesmo orçamento dá conflito (RN-02)
- [x] Duas reservas simultâneas não devolvem o mesmo pagamento (RNF-04)
- [x] Um aviso durante a conferência faz a gravação dela falhar por versão (RNF-04)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/02.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Integração | Gravar e reler o pagamento em cada estado | RF-01, RNF-01 |
| Integração | `UNIQUE` por orçamento e por cobrança; `CHECK` de cada estado | RN-02 |
| Integração | `ClaimDue` concorrente e com prazo de reserva | RNF-04 |
| Integração | `Schedule` avança a versão; cobrança desconhecida devolve `ErrNotFound` | RNF-04 |
| Integração | Transação desfeita não grava pagamento nem orçamento | RF-05, RF-06 |
| Integração | A tabela não tem coluna de e-mail | RNF-02 |

## Arquivos

- **Criar:** `db/migrations/000003_payments.{up,down}.sql`, `db/queries/payments.sql`, `internal/adapter/secondary/postgres/payment_store.go` e o teste
- **Alterar:** `internal/port/outgoing.go`, `postgres/budget_store.go`, `sqlcgen/` (via `make generate`), `service/budgets_test.go`

<notes>

## Notas da execução

**Migrações: a `000003_payments` precisa de revisão humana antes do merge.** Ela só cria a tabela `payments` e um índice; o `down` apaga a tabela.

### Decisões e desvios

- **`FindPayment` busca pelo ID do orçamento.** Serve à criação, que só tem o orçamento, e à conferência, que tem o pagamento e, com ele, o orçamento.
- **O motivo da falha está ligado a `failed_at`, e não ao estado `FAILED`:** um pagamento que falhou ainda pode ser pago e estornado (RN-05), e o histórico fica.
- **`ClaimDue` não avança a versão;** o `Schedule` avança. Assim, o aviso que chega durante uma conferência descarta o resultado dela, e a reserva não.
- **Gravar o pagamento só dentro da transação da OS.** O `PaymentStore` lê e cuida da agenda; `InsertPayment` e `UpdatePayment` ficam na `ServiceOrderTx`.
- **`Schedule` devolve `payment.ErrNotFound` para uma cobrança desconhecida.** Quem decide que isso não é erro é o `Notify`, na 4.0.
- **As operações da transação ficaram em `payment_store.go`,** junto do resto do pagamento, e não em `budget_store.go`.
- **Valor diferente (RN-04) e aviso repetido:** o aviso volta a marcar a agenda, e o QR reaparece até a conferência terminar. Aceito: a cobrança já está paga, e o Mercado Pago não recebe o mesmo Pix duas vezes.
- **O `down` apaga o vínculo com as orders do Mercado Pago.** Com cobranças abertas ou estornos pendentes, a perda não tem volta.
- **`fakeTx` dos testes de `service`** só embute a interface nesta task. As operações de pagamento entram no fake na 3.0.

</notes>
