# Task 1.0: Domínio do pagamento

**Status:** concluída · [revisão](../reviews/01.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** medium · **Depende de:** — · **Requisitos:** RF-01, RF-03, RF-05, RF-06, RF-07, RN-01 a RN-05, RNF-02

<task>O agregado `Payment` decide sozinho todas as transições do pagamento, sem banco nem HTTP.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task existe o pacote `internal/domain/payment`, com as regras de cobrança, vencimento, desfazimento e estorno. Os casos de uso só chamam os métodos dele. O e-mail do pagador vira um tipo que nunca se mostra.

<requirements>

### Business

- RF-01: o pagamento nasce aguardando, com o valor do orçamento.
- RF-03, RF-05: uma cobrança paga, vencida ou cancelada leva o pagamento ao estado certo; aviso antigo não desfaz estado novo.
- RF-06, RN-05: o pago com a OS cancelada, ou pago depois de falhar, pede estorno.
- RF-07: o estorno repete até o limite e depois fica com falha; o estorno manual ainda o fecha.
- RN-04: só o valor exato aprova.

### Technical

- Transições, métodos e agenda: TechSpec §3.2.
- Regras: `.claude/rules/dominio.md`.

</requirements>

## Subtarefas

- [x] 1.1 `status.go`: `Status`, `FailureReason` e `ChargeStatus`, com `Valid`.
- [x] 1.2 `email.go`: `Email`, com validação e `[redacted]` em `String` e `LogValue`.
- [x] 1.3 `charge.go`: `Charge`, o retrato da cobrança.
- [x] 1.4 `payment.go`: `New`, `Rehydrate`, `AttachCharge`, `Observe`, `RequestUndo`, `RefundAttemptFailed`, `RejectAttempt`, `OwnedBy` e a agenda.
- [x] 1.5 `errors.go`: `ErrNotFound`, `ErrConflict` e os erros de validação.

<critical>

- Só a biblioteca padrão e o próprio domínio.
- Nenhum `time.Now()`: o instante é parâmetro.
- Nada de porta, banco ou caso de uso (tasks 2.0 e 3.0).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Cada linha da tabela de transições da TechSpec §3.2 tem um teste (RF-03, RF-05 a RF-07)
- [x] Combinação fora da tabela não muda o pagamento (RF-03)
- [x] O e-mail não aparece em `fmt`, `slog` nem JSON (RNF-02)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/01.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | Tabela de transições completa | RF-03, RF-05, RF-06, RF-07, RN-01, RN-05 |
| Unitário | Valor diferente não aprova e sai da agenda | RN-04 |
| Unitário | Agenda: 1 min aberta; 1 min a 1 h no estorno; vazia no estado final | RF-07 |
| Unitário | Limite de tentativas de estorno | RF-07 |
| Unitário | `Email`: válidos, inválidos e oculto | RF-01, RNF-02 |

## Arquivos

- **Criar:** `internal/domain/payment/{payment,charge,status,email,errors}.go` e os `_test.go`
- **Alterar:** nada

<notes>

## Notas da execução

**Migrações:** nenhuma.

### Decisões e desvios

- **Estornada vale em qualquer estado.** A tabela original só previa `APPROVED`, `REFUND_PENDING` e `REFUND_FAILED`. Um estorno feito no painel antes de o Billing ver o pagamento deixaria o `PENDING` em conferência para sempre. A TechSpec §3.2 foi atualizada.
- **Pago com valor diferente e OS cancelada:** o dinheiro volta. A RN-04 diz que só o valor exato *aprova*, e aqui nada é aprovado. A TechSpec §3.2 foi atualizada.
- **`ChargeMissing(now)`** é o método do passo "não achada depois de 5 min", que a TechSpec descrevia sem dar nome.
- **`Observe` devolve um `Outcome`**, para o caso de uso saber o que registrar no log.
- **`approvedAt`** é quando o Billing soube que o dinheiro entrou, mesmo que o pagamento vá direto para o estorno.
- **Depois da revisão:** `RejectAttempt` recebe a tentativa recusada; a agenda espaça os casos sem desfecho e vigia por 24 h a cobrança aberta de um pagamento que falhou; o QR some quando o valor pago é diferente. A TechSpec §3.2 passou a contar o conflito como tentativa de estorno, para nenhum ficar pendente para sempre.
- **Vencida com a OS cancelada:** o motivo é `EXPIRED`, o que o Mercado Pago mostrou (RN-03).
- **Motivo da cobrança vencida que o Billing cancelou:** `EXPIRED`. Com a OS cancelada, `CANCELED`.

</notes>
