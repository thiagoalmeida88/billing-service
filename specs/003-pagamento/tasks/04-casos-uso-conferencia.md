# Task 4.0: Casos de uso: conferir, desfazer e estornar

**Status:** concluída · [revisão](../reviews/04.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** high · **Depende de:** 3.0 · **Requisitos:** RF-03, RF-04, RF-05, RF-06, RF-07, RN-03, RN-04, RN-05, RNF-04

<task>A conferência leva cada pagamento ao estado final pelo que o gateway informa, e cancelar a OS pede o desfazimento.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task o `service.Payments` confere, cancela e estorna, e o `Budgets.Cancel` pede o desfazimento na mesma transação. O aviso do Mercado Pago só antecipa a conferência.

<requirements>

### Business

- RF-03, RF-04: o estado vem da consulta, nunca do aviso.
- RF-05: vencida ou cancelada, o pagamento falha e o orçamento é cancelado.
- RF-06: OS cancelada cancela a cobrança aberta ou estorna a paga, uma vez só.
- RF-07: o estorno repete até o limite, e o manual fecha o que falhou.

### Technical

- Portas `PaymentNotifications` e `PaymentReconciler`: TechSpec §3.1.
- Passos de "Conferir": TechSpec §3.2.
- Eventos de log: TechSpec §6.

</requirements>

## Subtarefas

- [x] 4.1 `port/incoming.go`: as duas portas.
- [x] 4.2 `service/payments.go`: `Notify`, `ReconcileDue` e `Reconcile`.
- [x] 4.3 `service/budgets.go`: `Cancel` pede o desfazimento de todos os pagamentos da OS e acorda a rotina.

<critical>

- Nenhuma chamada ao gateway dentro de transação, nem no cancelamento da OS.
- Se a versão mudou, descartar o resultado e deixar a agenda repetir.
- `ErrChargeConflict` no estorno também conta tentativa, para nenhum ficar pendente para sempre (TechSpec §3.2).
- Sem goroutine nem intervalo: é a task 6.0.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Cada passo de "Conferir" da TechSpec §3.2 tem teste (RF-03 a RF-07)
- [x] Cancelar a OS duas vezes gera um estorno só (RF-06)
- [x] O cancelamento da OS funciona com o gateway fora do ar (RF-07)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/04.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | Paga, vencida, cancelada, estornada, desconhecida | RF-03, RF-04, RF-05 |
| Unitário | Desfazer: aberta, paga, sem cobrança gravada, paga depois do cancelamento | RF-06, RN-05 |
| Unitário | Estorno: sucesso, falha, limite, conflito, manual | RF-07 |
| Unitário | Valor diferente vai para o log e não aprova | RN-04 |
| Unitário | Versão que mudou descarta o resultado | RNF-04 |
| Integração | Cancelar × confirmar ao mesmo tempo: um estorno só | RF-06, RNF-04 |

## Arquivos

- **Criar:** nada, ou `internal/service/reconcile.go` se o `payments.go` ficar longo
- **Alterar:** `internal/port/incoming.go`, `internal/service/{payments,budgets}.go` e os testes, `bootstrap/{run,seed}.go` se o construtor mudar

<notes>

## Notas da execução

### Decisões e desvios

- **Conferência em `service/reconcile.go`,** para o `payments.go` não ficar longo.
- **Todo estorno que não termina estornado conta como tentativa,** inclusive o aceito que a consulta não confirma. Contar a mais não estorna duas vezes: a tentativa seguinte consulta antes de pedir.
- **Limite conhecido:** se a última tentativa for aceita e a consulta seguinte falhar, o pagamento fica `REFUND_FAILED` com o dinheiro já devolvido, até um aviso do Mercado Pago. Antes de estornar à mão, conferir no painel.
- **Aviso não antecipa estorno pendente,** e cobrança desconhecida pelo gateway não falha o pagamento: as duas regras vieram da revisão (TechSpec §3.2 e §3.3).
- **O encerramento do serviço não conta como tentativa.**
- **Gravar mesmo com `Unchanged`:** a agenda muda.
- **Falha ao consultar uma cobrança aberta** não grava nada: a reserva de 1 min a traz de volta.
- **`payment_charge_unknown_status`** sai no serviço, que tem os IDs do pagamento.
- **`NewBudgets` recebe `wake`,** que não pode bloquear. Até a 6.0, `run` e `seed` passam uma função vazia.
- **Integração:** `TestCancelWhileConfirming` disputa cancelamento e duas rotinas em 20 rodadas, sobre o Postgres, com um estorno em cada.

</notes>
