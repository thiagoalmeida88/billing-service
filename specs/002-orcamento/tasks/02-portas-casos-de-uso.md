# Task 2.0: Portas e casos de uso

**Spec:** `002-orcamento` · **Complexidade:** medium · **Depende de:** 1.0 · **Requisitos:** RF-01 a RF-07, RN-02

<task>As portas do orçamento e o `service.Budgets` existem, com as permissões e a orquestração testadas com fakes.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, os casos de uso de consultar, aprovar, recusar, criar e cancelar existem e decidem quem pode fazer o quê. Eles ainda não têm banco nem HTTP: os testes usam fakes das portas de saída. Isso fixa o contrato que as tasks 3.0 e 4.0 vão implementar e usar.

<requirements>

### Business

- RF-01 e RF-02: `Price` cria o orçamento; a revisão igual ou menor que a atual devolve a atual sem criar; uma revisão maior substitui a atual, exceto se ela estiver aprovada (conflito).
- RF-03: o cliente dono, o atendente e o admin consultam; outro cliente recebe "não encontrado"; o mecânico recebe "proibido".
- RF-04 e RF-05: só o cliente dono aprova ou recusa; outro cliente recebe "não encontrado"; funcionário recebe "proibido".
- RF-07: `Cancel` guarda o cancelamento da OS e cancela o orçamento atual; com a OS cancelada, `Price` não cria nada.

### Technical

- Portas, `Actor` e construtor: TechSpec §3.1. Autorização: TechSpec §3.1, "Autorização".
- Ordem do `Price` e do `Cancel`, com o retry em `ErrConflict`: TechSpec §3.2.
- `BudgetView` é um DTO com os campos de `Budget` da TechSpec §3.4, exceto o `customerId`. O caso de uso nunca devolve o agregado (`.claude/rules/arquitetura.md`).
- Logs: TechSpec §6.

</requirements>

## Subtarefas

- [x] 2.1 `internal/port/incoming.go`: `BudgetQueries`, `BudgetDecisions`, `ServiceOrderEvents`, `Actor`, `ActorKind`, os papéis (`RoleAttendant`, `RoleMechanic`, `RoleAdmin`), `PricedServiceOrder`, `BudgetView` e `ErrForbidden`.
- [x] 2.2 `internal/port/outgoing.go`: `BudgetRepository`, `ServiceOrderUnitOfWork` e `ServiceOrderTx`.
- [x] 2.3 `internal/service/budgets.go`: `NewBudgets(...)` e os métodos `Get`, `GetCurrent`, `Approve`, `Reject`, `Price` e `Cancel`, com a autorização no início de cada um.
- [x] 2.4 Conversão do agregado para `BudgetView`, com `status` lido de `Status(now)` e `current` de `supersededAt`.
- [x] 2.5 Logs de `info` e `warn` da TechSpec §6, com o `*slog.Logger` recebido no construtor. Sem `customer_id` nem descrição de item.
- [x] 2.6 Fakes à mão no `budgets_test.go`: `fakeBudgetRepository` e `fakeUnitOfWork`, com um modo que devolve `ErrConflict` nas primeiras N chamadas de `Update`.

<critical>

- `service` só importa `domain`, `port` e a biblioteca padrão (`depguard`).
- Sem banco, sem HTTP e sem `bootstrap`: são das tasks 3.0 e 4.0.
- Nenhuma regra de estado no serviço: ele chama os métodos do agregado.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Cada combinação de tipo e papel tem um teste de permissão em consultar, aprovar e recusar (RF-03 a RF-05)
- [x] `Price` com revisão igual, menor, maior, com a atual aprovada e com a OS cancelada (RF-01, RF-02, RF-07)
- [x] `Cancel` repete depois de `ErrConflict` e desiste depois de 3 tentativas (RF-07)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/02.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `Get` e `GetCurrent`: dono, outro cliente → `ErrNotFound`, atendente, admin, mecânico → `ErrForbidden`, inexistente | RF-03 |
| Unitário | `Approve` e `Reject`: dono, outro cliente → `ErrNotFound`, funcionário → `ErrForbidden`, erro do domínio repassado | RF-04, RF-05 |
| Unitário | `Price`: cria (`created=true`); revisão ≤ atual (`created=false`, sem gravar); substitui; atual aprovada → `ErrAlreadyApproved`; OS cancelada → `ErrServiceOrderCanceled` | RF-01, RF-02, RN-02, RF-07 |
| Unitário | `Cancel`: com e sem orçamento atual; repetido; retry em `ErrConflict` | RF-07 |
| Unitário | Log capturado num `bytes.Buffer`: sem `customer_id` | RNF-05 |

## Arquivos

- **Criar:** `internal/service/budgets.go` e `budgets_test.go`
- **Alterar:** `internal/port/incoming.go`, `internal/port/outgoing.go`

<notes>

## Notas da execução

**Concluída em 2026-12-18.** `make check` passou: 439 testes no total e cobertura de 98,9%; `internal/service/budgets.go` com 100%. Revisão: [aprovada com ressalvas](../reviews/02.md), com as ressalvas corrigidas.

**Decisões e desvios:**

- **`NewBudgets` recebe também o `*slog.Logger`**, como pede a subtarefa 2.5. A TechSpec §3.1 lista o construtor sem ele.
- **`budget.CheckServiceOrderID` e a constante `externalIDRule`** entraram no domínio, fora da lista de arquivos da task. O `Cancel` e o `GetCurrent` só recebem o ID da OS e precisam validá-lo com a mesma regra do `New`. No `GetCurrent`, a validação vem depois da autorização, para que o mecânico receba 403 mesmo com um ID malformado.
- **`Price` valida os dados antes de abrir a unidade de trabalho**, para que um pedido inválido não segure o lock da OS. Consequência: dados inválidos respondem 400 mesmo se a OS estiver cancelada ou a revisão for ≤ a atual. Uma repetição legítima traz dados válidos.
- **`request_id` nos logs do serviço:** adiado para a task 4.0 (subtarefa 4.8). O serviço já passa o `ctx` em todo log; falta o decorador de `slog.Handler` no `httpapi`.
- **`BudgetView`** usa ponteiros para as datas opcionais e o motivo, e não traz o ID do cliente nem a versão.
- **Autorização falha fechada:** funcionário com papel desconhecido, ou ator sem tipo, recebe `ErrForbidden`.
- **Fakes:** `fakeBudgetRepository` imita o banco (confere e avança a versão, guarda cópias, recusa um segundo orçamento atual), e `fakeUnitOfWork` desfaz tudo quando a função falha.

**Migrações:** nenhuma nesta task.

</notes>
