# Task 9.0: BDD, documentação e roteiro do sandbox

**Status:** concluída · [revisão](../reviews/09.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** medium · **Depende de:** 8.0 · **Requisitos:** RF-01, RF-05, RF-06, RF-08, RNF-08, RNF-09

<task>O fluxo de pagamento está em cenários em português, e a documentação explica como usá-lo e conferi-lo no *sandbox*.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task o professor e o grupo leem o comportamento em Gherkin e sobem o serviço seguindo o README. O QA tem um roteiro para o Mercado Pago de teste.

<requirements>

### Business

- RF-01, RF-05, RF-06, RF-08: cenários de cobrança, pagamento, vencimento, nova revisão, cancelamento e estorno.
- RNF-09: roteiro manual do *sandbox*.

### Technical

- BDD: TechSpec §5.
- Documentos a alterar: TechSpec §9.

</requirements>

## Subtarefas

- [x] 9.1 `test/bdd/features/pagamento.feature` e os passos.
- [x] 9.2 `README.md`: variáveis, simulador, *sandbox* e webhook.
- [x] 9.3 `CLAUDE.md`: mapa e variáveis.
- [x] 9.4 `docs/contexto/README.md`: a D20 vale também para a OS aprovada e não paga.

<critical>

- Esperar o estado com prazo, sem `time.Sleep` fixo.
- Nenhuma credencial real em exemplo.
- Não chamar o Mercado Pago em teste automático.
- Não mudar o `catalogo-eventos.md`.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Os cenários passam no `make check` (RNF-08)
- [x] Quem segue o README cobra, simula o pagamento e vê o estorno (RF-08)
- [x] O roteiro do *sandbox* cobre cobrança, aprovação e cancelamento (RNF-09)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/09.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| BDD | Cobrança, pedido repetido e pagamento | RF-01, RF-08, RNF-08 |
| BDD | Vencimento e nova revisão | RF-05, RNF-08 |
| BDD | OS cancelada: aberta e paga | RF-06, RNF-08 |
| Manual (QA) | Roteiro do *sandbox* | RNF-09 |

## Arquivos

- **Criar:** `test/bdd/features/pagamento.feature`
- **Alterar:** `test/bdd/bdd_integration_test.go`, `README.md`, `CLAUDE.md`, `docs/contexto/README.md`

<notes>

## Notas da execução

- **O roteiro do simulador no README foi executado** num ambiente isolado em 2026-12-24: pago virou `APPROVED`, e o cancelamento da OS, `REFUNDED`.
- **O roteiro do *sandbox* não foi executado por aqui,** porque depende da credencial de quem o roda. Fica para o QA.
- **A rotina do BDD confere a cada 20 ms,** para o cenário não esperar os 5 s de produção.
- **`TestBudgetFeatures` manteve o nome,** que a matriz da spec 002 cita, e agora roda os dois arquivos `.feature`.
- **O `compose.yaml` passou a repassar** `MP_PIX_EXPIRATION` e `REFUND_MAX_ATTEMPTS`.

</notes>
