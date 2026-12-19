# Task 4.0: API de consulta, aprovação e recusa

**Spec:** `002-orcamento` · **Complexidade:** high · **Depende de:** 3.0 · **Requisitos:** RF-03, RF-04, RF-05, RF-06, RNF-02, RNF-03, RNF-04, RNF-05

<task>O cliente consulta, aprova e recusa o orçamento pela API real, com a validade configurável e os erros em problem+json.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, as quatro rotas de orçamento estão no contrato, implementadas e montadas no `bootstrap`. Os orçamentos ainda só existem se criados direto no banco ou pelo repositório nos testes: a criação por rota vem na task 5.0.

<requirements>

### Business

- RF-03: `GET /v1/budgets/{budgetId}` e `GET /v1/budgets?serviceOrderId=`, com as permissões da task 2.0.
- RF-04 e RF-05: `POST /v1/budgets/{budgetId}/approve` e `/reject`, com 409 nos estados que não permitem.
- RF-06: a validade vem de `BUDGET_VALIDITY` (padrão `48h`); um orçamento vencido aparece como expirado.
- RNF-02: aprovação e recusa simultâneas: um 200 e um 409.
- RNF-03: todo erro em problem+json, sem detalhe interno.
- RNF-04: as rotas novas no contrato, com exemplos e erros.
- RNF-05: nenhum dado pessoal nem token no log ou na resposta de erro.

### Technical

- Contrato: TechSpec §3.4. Erros e `budgetProblem`: TechSpec §3.5.
- Conversão de `Identity` em `port.Actor`: TechSpec §2.1 e §3.1.
- Variável `BUDGET_VALIDITY`: TechSpec §3.4.
- Handler fino (`.claude/rules/api.md`): converte, chama a porta e converte de volta.

</requirements>

## Subtarefas

- [ ] 4.1 `api/openapi.yaml`: tag `budgets`, as quatro rotas, os schemas `Budget`, `BudgetItem` e `RejectRequest` (com `enum`), as respostas 400, 403, 404 e 409 reutilizáveis e exemplos. Rodar `make generate`.
- [ ] 4.2 `internal/adapter/primary/httpapi/budgets.go`: os quatro métodos do `StrictServerInterface`, a conversão de `Identity` em `port.Actor` e de `BudgetView` no schema gerado.
- [ ] 4.3 `internal/adapter/primary/httpapi/budget_problem.go`: `budgetProblem(err)`, com o mapa da TechSpec §3.5. O 400 de validação cita o campo e a regra, sem o valor enviado.
- [ ] 4.4 `httpapi.Server` passa a receber as portas `BudgetQueries` e `BudgetDecisions` no construtor.
- [ ] 4.5 `internal/platform/config/config.go`: `BUDGET_VALIDITY`, entre `1m` e `168h`.
- [ ] 4.6 `internal/bootstrap/run.go`: montar `BudgetStore` → `service.Budgets` → `Server`, com `time.Now` e `uuid.NewV7`.
- [ ] 4.7 Testes unitários do handler com fakes das portas e testes de integração da API com Postgres.
- [ ] 4.8 Pendência da task 2.0: um decorador de `slog.Handler` no `httpapi` que acrescenta o `request_id` do contexto a todo log, montado no `bootstrap` no logger passado ao `service.Budgets`. Ele fica no `httpapi`, dono da chave do request ID, porque o adapter não pode importar `platform`.
- [ ] 4.9 Pendência da task 3.0: o relógio montado no `bootstrap` trunca em `time.Microsecond`, a precisão do `timestamptz`. Sem isso, a resposta logo depois de criar ou aprovar mostra uma data diferente da que um GET posterior devolve. Testar a ida e volta de um instante com nanossegundos.

<critical>

- Sem as rotas `/v1/dev/*` (task 5.0) e sem o `seed` (task 6.0).
- Não editar `api.gen.go`: mudar o contrato e rodar `make generate`.
- O GET não grava nada.
- O `customerId` não aparece na resposta, no log nem no `detail` do erro.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] Cada rota responde os status da TechSpec §3.4, com problem+json nos erros (RNF-03)
- [ ] Outro cliente recebe 404, e o mecânico, 403 (RF-03 a RF-05)
- [ ] Aprovação e recusa simultâneas do mesmo orçamento: um 200 e um 409 (RNF-02)
- [ ] Orçamento vencido: o GET mostra `EXPIRED`, e a aprovação recebe 409 (RF-06)
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/04.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | Handlers com fakes: cada status, corpo e `Content-Type` | RF-03 a RF-05, RNF-03 |
| Unitário | `budgetProblem`: cada erro do domínio e de porta; erro desconhecido → 500 sem a mensagem | RNF-03 |
| Unitário | `Identity` → `Actor`: cliente, cada papel de funcionário | RF-03 |
| Unitário | `config`: `BUDGET_VALIDITY` padrão, abaixo de `1m`, acima de `168h`, inválido | RF-06 |
| Integração | API com Postgres: consultar, aprovar e recusar; orçamento vencido com relógio adiantado | RF-03 a RF-06 |
| Integração | Aprovação e recusa simultâneas, sincronizadas por canal, sem `time.Sleep` | RNF-02 |
| Integração | Log capturado: sem token, `customer_id` nem descrição de item | RNF-05 |

## Arquivos

- **Criar:** `internal/adapter/primary/httpapi/{budgets,budget_problem}.go` e os `_test.go`
- **Alterar:** `api/openapi.yaml`, `api.gen.go` (via `make generate`), `httpapi/server.go` e `server_test.go`, `internal/platform/config/config.go` e `config_test.go`, `internal/bootstrap/run.go` e os testes dele

<notes>

## Notas da execução

[Preenchido por `/executar-task`.]

</notes>
