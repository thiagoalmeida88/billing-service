# Task 7.0: BDD e documentação

**Spec:** `002-orcamento` · **Complexidade:** medium · **Depende de:** 5.0 · **Requisitos:** RF-02, RF-03, RF-04, RF-05, RF-06, RNF-06

<task>Os cenários de aprovação, recusa e expiração rodam em BDD no `make check`, e a documentação descreve o orçamento.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, os critérios de aceite do PRD viram cenários Gherkin em português, executados contra a API real com Postgres. É a base do fluxo completo em BDD que o enunciado exige. A documentação do repositório passa a refletir a spec 002 e as decisões do grupo.

<requirements>

### Business

- RF-02: uma nova revisão depois da recusa aguarda aprovação.
- RF-03: o cliente dono consulta, e outro cliente recebe 404.
- RF-04: o cliente dono aprova, e a aprovação de um orçamento recusado recebe 409.
- RF-05: o cliente dono recusa com um motivo da lista, e um motivo fora da lista recebe 400.
- RF-06: depois das 48 h, o orçamento aparece expirado, e a aprovação recebe 409.
- RNF-06: os cenários rodam no `make check`.

### Technical

- Como o BDD roda: TechSpec §5, último parágrafo.
- godog v0.16.0 e a nota da licença MPL-2.0: TechSpec §8. Confira a API no `go doc` da versão.
- Os orçamentos dos cenários são criados pela rota de dev (`DEV_ROUTES_ENABLED=true` no teste).

</requirements>

## Subtarefas

- [x] 7.1 Adicionar o godog v0.16.0 ao `go.mod` e ao `test-libraries` do `.golangci.yml`, para barrar o uso fora de teste.
- [x] 7.2 `test/bdd/features/orcamento.feature`, com `# language: pt`: aprovação, recusa, motivo inválido, expiração, outro cliente e nova revisão depois da recusa.
- [x] 7.3 `test/bdd/bdd_integration_test.go` (`//go:build integration`): sobe o Postgres, aplica as migrações, monta o `httpapi.NewHandler` num `httptest.Server` com relógio controlado e roda o `godog.TestSuite` com `Options.TestingT`.
- [x] 7.4 Passos em Go que assinam os tokens no teste, chamam a API e conferem status e corpo. O passo de tempo adianta o relógio, sem `time.Sleep`. Pendência da task 4.0: o `newHandler` do `bootstrap` passa a receber `now func() time.Time` (o `serve` passa o `clock`), para o BDD controlar o relógio. Depois disso, trocar o teste de vencido em `run_integration_test.go`, que hoje cria o orçamento 49 h no passado, por um que adianta o relógio.
- [x] 7.5 `docs/contexto/README.md`: registrar a D5 (pagamento antes do reparo) e a D20 (OS sem aprovação cancelada pelo OS Service 7 dias depois da criação) e tirá-las de "Ainda em aberto".
- [x] 7.6 `CLAUDE.md` e `README.md`: o sqlc em `tools/go.mod`, o `make seed`, as rotas de dev, as variáveis novas e como rodar o BDD.

<critical>

- Os cenários usam só a API: nada de chamar o repositório ou o serviço direto.
- O godog não pode ser importado fora de teste.
- Não mudar o catálogo de eventos do grupo nem `docs/contexto/catalogo-eventos.md`.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] `make test-integration` roda os cenários e falha se algum passo falhar (RNF-06)
- [x] Os cenários de aprovação, recusa e expiração do PRD passam (RF-04 a RF-06)
- [x] A D5 e a D20 estão em "Decisões do grupo" no `docs/contexto/README.md`
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/07.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| BDD | Aprovação dentro da validade | RF-04, RNF-06 |
| BDD | Recusa com motivo da lista; motivo fora da lista | RF-05, RNF-06 |
| BDD | Expiração depois de 48 h | RF-06, RNF-06 |
| BDD | Outro cliente consulta → não encontrado | RF-03, RNF-06 |
| BDD | Nova revisão depois da recusa | RF-02, RNF-06 |

## Arquivos

- **Criar:** `test/bdd/bdd_integration_test.go`, `test/bdd/features/orcamento.feature`
- **Alterar:** `go.mod`, `go.sum`, `.golangci.yml`, `docs/contexto/README.md`, `CLAUDE.md`, `README.md`

<notes>

## Notas da execução

**Migrações:** nenhuma nesta task. A `000002`, da task 3.0, continua pendente de revisão humana antes do merge.

**Revisão:** [aprovada com ressalvas](../reviews/07.md).

### Decisões e desvios

- **O BDD monta a API com o `httpapi.NewHandler`**, como pedem a subtarefa 7.3 e a TechSpec §5, e não com o `newHandler` do `bootstrap`. Cada cenário tem o próprio servidor, relógio e OS; o Postgres é um só.
- **Dois relógios.** O dos casos de uso é adiantado nos passos. O do `Authenticate` é o de verdade, para adiantar 49 h não vencer os tokens.
- **`newHandler`** passou a receber `now` (pendência da task 4.0) e trunca em microssegundos ele mesmo, para a precisão do banco não depender de quem chama. O teste de vencido do `bootstrap` agora adianta o relógio.
- **Passo com "que".** No Gherkin em português, só `Dado` é palavra-chave: em `Dado que …`, o "que" faz parte do texto do passo.
- **Cenários além da tabela**, para cobrir os critérios de aceite do PRD de RF-02 a RF-06: cancelado não aprova, funcionário e outro cliente não aprovam, revisão repetida e aprovado não substituído.
- **Modo estrito.** Passo indefinido e asserção errada derrubam o teste, conferidos à mão. O `depguard` acusa o godog fora de teste.
- **README.** Além do pedido, ganhou um trecho que assina um JWT local com o `JWT_SECRET` do ambiente, sem o qual os exemplos do seed não podem ser consultados. Os comandos foram rodados num projeto compose isolado, depois derrubado.

### Pendências

- **`BUDGET_VALIDITY` não chega ao contêiner:** o `compose.yaml` não a repassa, nem na API nem no seed. A TechSpec §3.4 só pede o `DEV_ROUTES_ENABLED`. A documentação diz isso.
- **`catalogo-eventos.md`** ainda cita a D5 e a D20 como suposição. A task proíbe alterá-lo.

**`make check`:** passou (exit 0), com 607 testes, 13 cenários BDD, cobertura de 97,6%, 0 issues de lint e nenhuma vulnerabilidade.

</notes>
