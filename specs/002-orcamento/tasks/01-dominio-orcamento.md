# Task 1.0: Domínio: dinheiro e orçamento

**Spec:** `002-orcamento` · **Complexidade:** medium · **Depende de:** — · **Requisitos:** RF-01, RF-02, RF-04, RF-05, RF-06, RF-07, RN-01 a RN-04, RNF-01

<task>Os pacotes `money` e `budget` existem com todas as regras do orçamento, testadas sem banco nem HTTP.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, o agregado `Budget` nasce válido, calcula o total em centavos sem overflow, sabe se está vencido e muda de estado só pelos próprios métodos. É a base de todas as outras tasks e não depende de nada além da biblioteca padrão.

<requirements>

### Business

- RF-01: um orçamento com 1 × 15000 e 2 × 5000 nasce aguardando aprovação, com total 25000 e validade de 48 h; quantidade 0, nenhum item ou total 0 são recusados com o motivo.
- RF-02 e RN-02: um orçamento aprovado não pode ser substituído; os outros podem ser marcados como substituídos.
- RF-04: aprovar um orçamento pendente e dentro da validade grava a data; aprovar de novo não muda nada; nos outros estados, a aprovação é recusada.
- RF-05: recusar exige um motivo da lista fixa e grava o motivo e a data.
- RF-06: depois de 48 h sem resposta, o estado lido é expirado, e aprovar ou recusar é recusado.
- RF-07: cancelar funciona em qualquer estado exceto recusado (mudança da task 3.0), e cancelar de novo não muda nada.
- RN-01, RN-03 e RN-04: os cinco estados, um orçamento valendo por OS (o não substituído) e o total como soma de quantidade × preço.
- RNF-01: dinheiro em `int64`, sem `float` e sem arredondamento.

### Technical

- Domínio: TechSpec §3.2. Tipos e regras do `money.Cents`: TechSpec §2.1.
- O UUID é o pacote `uuid` da biblioteca padrão, gerado fora do agregado (`.claude/rules/dominio.md`).
- O tempo entra como parâmetro (`now time.Time`). O domínio nunca chama `time.Now()`.

</requirements>

## Subtarefas

- [x] 1.1 `internal/domain/money/money.go`: tipo `Cents int64`, `Add` e `Mul(quantity)` com checagem de overflow (`ErrOverflow`). Use `math.MaxInt64` e confira antes de somar ou multiplicar.
- [x] 1.2 `internal/domain/budget/status.go`: `Status` (`PENDING_APPROVAL`, `APPROVED`, `REJECTED`, `EXPIRED`, `CANCELED`), `RejectionReason` (`PRICE_TOO_HIGH`, `NOT_NOW`, `ELSEWHERE`, `OTHER`) e `ItemType` (`SERVICE`, `PART`), cada um com função de validação (`ParseRejectionReason` e afins).
- [x] 1.3 `internal/domain/budget/errors.go`: os erros da TechSpec §3.2 como variáveis exportadas e o tipo `*ValidationError{Field, Reason}`, que responde `true` a `errors.Is(err, ErrInvalid)`.
- [x] 1.4 `internal/domain/budget/item.go`: o value object `Item`, com as regras de tipo, referência, descrição e quantidade da TechSpec §3.2, e o subtotal.
- [x] 1.5 `internal/domain/budget/budget.go`: `New(NewParams)`, `Rehydrate(...)` e os métodos de leitura. `Items()` devolve uma cópia (`slices.Clone`).
- [x] 1.6 Métodos de mudança de estado: `Status(now)`, `Approve(now)`, `Reject(reason, now)`, `Cancel(now)`, `Supersede(now)`, `CanBeReplaced()` e `OwnedBy(customerID)`, com a ordem de checagem da TechSpec §3.2 (substituído → expirado → estado).
- [x] 1.7 Testes em tabela de cada arquivo, com o requisito no nome do caso.

<critical>

- Só a biblioteca padrão. Nenhum import de outro pacote do projeto além de `internal/domain` (`depguard`).
- Sem portas, serviço, banco ou HTTP: são das tasks 2.0 a 4.0.
- Campos não exportados. Ninguém de fora muda o estado sem passar por um método.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] O cenário de criação do RF-01 (total 25000, validade de 48 h) passa num teste
- [x] Cada transição inválida devolve o erro certo, comparado com `errors.Is` (RN-01, RF-04, RF-05)
- [x] O limite das 48 h é testado nos dois lados: um instante antes e no instante exato (RF-06)
- [x] Overflow na soma e na multiplicação devolve `ErrOverflow` (RNF-01)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/01.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `money`: soma, multiplicação, overflow nos dois | RNF-01, RN-04 |
| Unitário | `New`: válido; cada campo inválido gera `*ValidationError` com o campo certo; total 0; overflow | RF-01, RN-04 |
| Unitário | `Status(now)`: pendente antes das 48 h, expirado no instante exato; outros estados não expiram | RF-06 |
| Unitário | `Approve` e `Reject`: pendente, idempotência, substituído, expirado, outros estados; motivo fora da lista | RF-04, RF-05, RN-01 |
| Unitário | `Cancel` em cada estado e repetido; `Supersede`; `CanBeReplaced` aprovado e não aprovado | RF-07, RF-02, RN-02, RN-03 |
| Unitário | `Items()` devolve cópia: mudar a fatia não muda o orçamento | RN-04 |

## Arquivos

- **Criar:** `internal/domain/money/{money,money_test}.go`, `internal/domain/budget/{budget,item,status,errors}.go` e os `_test.go` de cada um
- **Alterar:** —

<notes>

## Notas da execução

**Concluída em 2026-12-18.** `make check` passou: 356 testes no total e cobertura de 98,5%; `money` e `budget` com 100%. Revisão: [aprovada com ressalvas](../reviews/01.md), com as ressalvas corrigidas.

**Decisões e desvios:**

- **Validação dos tipos por `Valid()`**, e não por funções `Parse*`: o adapter converte a string no tipo (`budget.RejectionReason(s)`), e o agregado confere. Assim, a validação fica num lugar só.
- **`RehydrateItem`** foi exportado, porque os campos de `Item` não são exportados e o adapter postgres precisa reconstruir os itens.
- **`Supersede(now)` devolve `error`** (`ErrAlreadyApproved`), além de existir `CanBeReplaced()`. O agregado protege a RN-02 sozinho, e o serviço ainda pode perguntar antes.
- **Instante zerado = "não ocorreu"** (`ApprovedAt`, `RejectedAt`, `CanceledAt`, `SupersededAt`), em vez de ponteiro. Por isso, `Approve`, `Reject` e `Supersede` recusam `now` zerado, e o `Cancel` documenta a pré-condição. **Na task 3.0, o adapter precisa converter zero ↔ `NULL` e testar isso:** gravar `0001-01-01` em `superseded_at` quebraria o índice parcial da RN-03.
- **`Version()` é a da leitura.** Nenhum fluxo da TechSpec §3.2 grava o mesmo agregado duas vezes. Na task 2.0, o `fakeBudgetRepository` deve conferir e avançar a versão como o banco e guardar uma cópia, não o ponteiro.
- **`New` também recusa** descrição em branco ou fora de UTF-8, `now` zerado e validade ≤ 0, além das regras da TechSpec.
- **Mensagens de validação em inglês**, como os `detail` da spec 001. Elas citam o campo e a regra, nunca o valor recebido.

**Migrações:** nenhuma nesta task.

</notes>
