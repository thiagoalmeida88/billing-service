# Task 6.0: Rotina de conferência e rota de simulação

**Status:** concluída · [revisão](../reviews/06.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** high · **Depende de:** 4.0, 5.0 · **Requisitos:** RF-04, RF-05, RF-06, RF-07, RF-08, RNF-04, RNF-05, RNF-07

<task>A API confere os pagamentos sozinha, e o atendente simula pago, vencido ou cancelado.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task o fluxo aprovar → cobrar → pagar → estornar roda de ponta a ponta com o simulador. A rotina roda dentro da API, a cada 5 s ou quando acordada, e para antes de o banco fechar.

<requirements>

### Business

- RF-04: cobrança paga é confirmada sem aviso.
- RF-06, RF-07: cancelar a OS leva ao estorno, com novas tentativas.
- RF-08: a rota de simulação só existe com a configuração ligada e só aceita atendente ou administrador.

### Technical

- `reconciler.Worker` e a rotina: TechSpec §2.1 e §4.
- Rota de simulação: TechSpec §3.4.
- Encerramento dentro do `SHUTDOWN_TIMEOUT`: TechSpec §4.

</requirements>

## Subtarefas

- [x] 6.1 `reconciler/worker.go`: intervalo, `Wake` e fim pelo contexto.
- [x] 6.2 `bootstrap/run.go`: subir, acordar e parar a rotina antes de fechar o banco.
- [x] 6.3 `api/openapi.yaml`: `POST /v1/dev/payments/{paymentId}/simulate`.
- [x] 6.4 `httpapi`: handler e interface `PaymentSimulator`.
- [x] 6.5 `REFUND_MAX_ATTEMPTS` no `config.go`.

<critical>

- Toda goroutine tem fim definido.
- Falha da conferência vai para o log e não derruba a rotina.
- Sem o simulador, a rota de simulação responde 404.
- Sem `time.Sleep` nos testes.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Pagar, vencer, cancelar e estornar funcionam pela API (RF-04 a RF-08)
- [x] Gateway lento não atrasa as consultas de orçamento (RNF-05)
- [x] O encerramento espera a conferência em andamento e respeita o prazo
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/06.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `Worker`: acorda, repete, sobrevive a erro e para | RF-04 |
| Unitário | Rota de simulação: papéis, desligada e sem simulador | RF-08 |
| Integração | Pago, vencido e cancelado pela API | RF-04, RF-05, RF-08 |
| Integração | OS cancelada: aberta e paga, com um estorno só | RF-06, RNF-04 |
| Integração | Gateway lento não prende as outras rotas | RNF-05 |

## Arquivos

- **Criar:** `internal/adapter/primary/reconciler/` e o teste
- **Alterar:** `api/openapi.yaml`, `httpapi/{server,dev}.go`, `config.go`, `bootstrap/run.go`, `.golangci.yml`

<notes>

## Notas da execução

- **`newHandler` virou `newApp`,** que devolve a API e a rotina. O `serve` sobe a rotina, a para com o sinal e só fecha o banco depois dela.
- **`simulator.go` fica no `bootstrap`,** porque liga dois adapters, e um não pode conhecer o outro.
- **Simular uma cobrança já resolvida não muda nada** e devolve o pagamento atual. Cobrança perdida num reinício responde 404.
- **409 na rota de simulação:** só se o pagamento mudar em três conferências seguidas. A TechSpec foi ajustada.
- **Um panic na conferência vai para o log** e não derruba a API.
- **`fake_postgres_test.go`** passou a responder com erro à consulta da rotina, sem gastar os pings contados pelos testes.

</notes>
