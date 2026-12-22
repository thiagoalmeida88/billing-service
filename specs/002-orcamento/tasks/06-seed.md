# Task 6.0: Seed de exemplo

**Spec:** `002-orcamento` · **Complexidade:** low · **Depende de:** 4.0 · **Requisitos:** RF-08

<task>`make seed` carrega no ambiente local um orçamento em cada estado, passando pelos casos de uso.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, quem sobe o ambiente com `make run` pode rodar `make seed` e ter orçamentos aguardando aprovação, aprovado, recusado, expirado e cancelado, além de uma OS com duas revisões. Serve para testar à mão e gravar o vídeo da entrega.

<requirements>

### Business

- RF-08: um comando carrega orçamentos de exemplo em cada estado. Rodar de novo não duplica nada.

### Technical

- Subcomando `seed` e uso dos casos de uso: TechSpec §2.1 e §12.
- O orçamento expirado é criado com um relógio no passado (`now` menos a validade e mais um pouco), sem mexer no banco por fora.
- Os IDs de exemplo são fixos e legíveis (`seed-os-pending`, `seed-customer-1` etc.), para quem testa saber o que consultar.

</requirements>

## Subtarefas

- [x] 6.1 `internal/bootstrap/seed.go`: o subcomando `billing-api seed`, que lê `DATABASE_URL` e `BUDGET_VALIDITY`, monta o `service.Budgets` e cria os exemplos.
- [x] 6.2 Aceitar `seed` no `Run` e atualizar o `ErrUsage`.
- [x] 6.3 Ao final, registrar em `info` o ID de cada orçamento criado e o estado.
- [x] 6.4 `compose.yaml`: serviço `seed` no profile `seed`, com a mesma imagem e depois do `migrate`.
- [x] 6.5 `Makefile`: alvo `seed` (`docker compose --profile seed run --rm seed`).

<critical>

- O seed passa pelos casos de uso. Nada de SQL direto.
- Só dados de exemplo, com IDs fictícios e sem nomes, e-mails ou documentos.
- Não ligar as rotas de dev para o seed funcionar.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Depois de `make run` e `make seed`, há um orçamento em cada um dos cinco estados e uma OS com duas revisões (RF-08)
- [x] Rodar `make seed` de novo não cria nada e não falha (RF-08)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/06.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Integração | `Run(ctx, ["seed"])` com Postgres: um orçamento em cada estado, lido pelo repositório | RF-08 |
| Integração | Seed duas vezes: mesmos orçamentos, sem erro | RF-08 |
| Unitário | Argumentos: `seed` aceito; `seed extra` → `ErrUsage` | RF-08 |

## Arquivos

- **Criar:** `internal/bootstrap/seed.go` e o teste de integração dele
- **Alterar:** `internal/bootstrap/run.go` e `run_test.go`, `compose.yaml`, `Makefile`

<notes>

## Notas da execução

**Migrações:** nenhuma nesta task. A `000002`, da task 3.0, continua pendente de revisão humana antes do merge.

**Revisão:** [aprovada com ressalvas](../reviews/06.md).

### Decisões e desvios

- **`config.LoadSeed`, fora da lista de arquivos da task.** A subtarefa 6.1 pede ler `DATABASE_URL` e `BUDGET_VALIDITY`, e a TechSpec §9 já lista o `config.go` como alterado. O `config.Seed` não exige o `JWT_SECRET`, como o `LoadDatabaseURL` da migração. Para a validade valer igual nos dois carregamentos, a regra virou `budgetValidityProblem`, a junção dos erros virou `joinProblems`, e `parseProblems`/`variableName` ficaram genéricos no tipo da configuração.
- **Exemplos** (cliente `seed-customer-1` em todos):

  | OS | Estado |
  |---|---|
  | `seed-os-pending` | aguardando aprovação (25000 centavos) |
  | `seed-os-approved` | aprovado |
  | `seed-os-rejected` | recusado (`PRICE_TOO_HIGH`) |
  | `seed-os-expired` | expirado, criado por um `service.Budgets` com o relógio em `now - validade - 1 min` |
  | `seed-os-canceled` | cancelado, pela OS cancelada |
  | `seed-os-revised` | revisão 1 recusada e substituída; revisão 2 aguardando aprovação (20000 centavos) |

- **Idempotência.** O `Price` com a mesma revisão devolve a atual, e o `Approve`, o `Reject` com o mesmo motivo e o `Cancel` não mudam nada quando repetidos. Na OS cancelada, a segunda execução recebe `ErrServiceOrderCanceled` e só lê o orçamento. Em `seed-os-revised`, só há recusa se o que voltou for a revisão 1: numa segunda execução, volta a 2, que não pode ser recusada.
- **Log `seeded`.** Uma linha `info` por orçamento, com `budget_id`, `service_order_id`, `revision`, `status` e `current`, sem `customer_id` (RNF-05). Na segunda execução, o ID da revisão 1 de `seed-os-revised` não aparece: não há porta que liste revisões.
- **Limitações para a task 7.0 documentar.**
  - Depois da validade (48 h), o seed rodado de novo não renova os exemplos: `seed-os-pending` e a revisão 2 aparecem expirados. Para renovar, recriar o volume (`docker compose down -v`, `make run` e `make seed`).
  - O `make seed` também exige `JWT_SECRET`, porque o compose interpola o serviço `api` mesmo quando só o `seed` roda.
- **Verificação manual.** Rodei o `make seed` duas vezes num projeto compose isolado (`billing-seedcheck`), que depois foi derrubado com os volumes. A primeira execução criou os 7 orçamentos. A segunda só registrou `budget_revision_ignored` e saiu com 0.
- **`make check`:** passou (exit 0), com 593 testes, cobertura de 97,6%, 0 issues de lint e nenhuma vulnerabilidade.

</notes>
