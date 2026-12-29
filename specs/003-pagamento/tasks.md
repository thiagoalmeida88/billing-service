# Tasks: Pagamento

**Spec:** `003-pagamento` · [PRD](prd.md) · [TechSpec](techspec.md)

<task>Nove tasks que entregam o pagamento por Pix, da cobrança ao estorno, cada uma com `make check` passando ao final.</task>

Legenda: `[ ]` pendente · `[~]` em andamento · `[x]` concluída (com `make check` passando e revisão aprovada)

<critical>

- Uma task por vez, na ordem das dependências.
- Uma task só fica `[x]` com `make check` passando e a revisão aprovada.

</critical>

## Tasks

| Status | Task | Complexidade | Depende de | Paralela? | Revisão |
|---|---|---|---|---|---|
| [x] | [1.0 Domínio do pagamento](tasks/01-dominio-pagamento.md) | medium | — | — | [Aprovada com ressalvas](reviews/01.md) |
| [x] | [2.0 Banco: migração e repositório](tasks/02-banco-pagamento.md) | high | 1.0 | não | [Aprovada com ressalvas](reviews/02.md) |
| [x] | [3.0 Casos de uso: cobrar e consultar](tasks/03-casos-uso-cobranca.md) | high | 2.0 | não | [Aprovada com ressalvas](reviews/03.md) |
| [x] | [4.0 Casos de uso: conferir, desfazer e estornar](tasks/04-casos-uso-conferencia.md) | high | 3.0 | sim, com 5.0 | [Aprovada com ressalvas](reviews/04.md) |
| [x] | [5.0 Simulador e API de cobrança e consulta](tasks/05-simulador-api-cobranca.md) | high | 3.0 | sim, com 4.0 | [Aprovada com ressalvas](reviews/05.md) |
| [x] | [6.0 Rotina de conferência e rota de simulação](tasks/06-rotina-simulacao.md) | high | 4.0, 5.0 | sim, com 7.0 | [Aprovada com ressalvas](reviews/06.md) |
| [x] | [7.0 Adapter do Mercado Pago](tasks/07-adapter-mercadopago.md) | high | 5.0 | sim, com 6.0 | [Aprovada com ressalvas](reviews/07.md) |
| [x] | [8.0 Webhook assinado](tasks/08-webhook.md) | medium | 6.0, 7.0 | não | [Aprovada com ressalvas](reviews/08.md) |
| [x] | [9.0 BDD, documentação e roteiro do sandbox](tasks/09-bdd-documentacao.md) | medium | 8.0 | não | [Aprovada com ressalvas](reviews/09.md) |

<requirements>

## Matriz de rastreio

| Requisito | Task(s) | Teste(s) que comprovam |
|---|---|---|
| RF-01 | 1.0, 2.0, 3.0, 5.0, 7.0, 9.0 | 1.0: `TestNewEmail/RF-01 ...` · `TestNewInvalid/RF-01 ...` · `TestAttachCharge/RF-01 ...` · `TestChargeDeadForRF01` · `TestNewForRF01` · `TestRejectAttemptForRF01AndRN02` · 2.0: `TestPaymentStoreRoundTrip/RF-01 ...` · `TestPaymentStoreUpdate/RF-01 ...` · `TestServiceOrderTxPayments/RF-01 ...` · `TestPaymentStoreConstraints/RF-01 ...` · 3.0: `TestCreatePaymentRefusals/RF-01 ...` · `TestCreatePaymentDatabaseErrors/RF-01 ...` · `TestCreatePayment/RF-01 ...` · `TestCreatePaymentAfterTheUndoFinished/RF-01 ...` · `TestCreatePaymentWithTheServiceOrderCanceledMeanwhile/RF-01 ...` · `TestCreatePaymentRecovery/RF-01 ...` · 5.0: `TestPaymentRoutesErrors/RF-01 ...` · `TestCreatePaymentRoute/RF-01 ...` · `TestLoadInvalid/spec 003 RF-01 ...` · `TestPaymentAPI/RF-01 ...` · `TestPaymentHandlersWithoutIdentity` · 7.0: `TestCreateCharge/RF-01 ...` · `TestFindCharge/RF-01 ...` · `TestErrors/RF-01 ...` · 9.0: `TestBudgetFeatures/RF-01 ...` · QA: `TestCreatePaymentWhileAnotherRequestCharges` · `TestSimultaneousChargesWithMercadoPago` |
| RF-02 | 3.0, 5.0 | 1.0: `TestNewForRF01` · `TestAttachCharge` · `TestObserveDatesAndReasons` · 2.0: `TestPaymentStoreNotFound` · 3.0: `TestGetPayment/RF-02 ...` · `TestCreatePaymentRecovery` · 4.0: `TestUndo` · 5.0: `TestReadPaymentRoutes/RF-02 ...` · `TestPaymentAPI/RF-02 ...` · `TestPaymentHandlersWithoutIdentity` |
| RF-03 | 1.0, 4.0, 8.0 | 1.0: `TestObserveDatesAndReasons/RF-03 ...` · `TestAttachCharge/RF-03 ...` · `TestObserve/RF-03 ...` · 2.0: `TestPaymentStoreClaimDue/RF-03 ...` · `TestPaymentStoreRoundTrip/RF-03 ...` · `TestPaymentStoreConstraints/RF-03 ...` · `TestPaymentStoreNotFound` · 4.0: `TestNotify/RF-03 ...` · `TestReconcileDue/RF-03 ...` · 6.0: `TestWorker/RF-03 ...` · 7.0: `TestGetCharge/RF-03 ...` · 8.0: `TestWebhookRoute/RF-03 ...` · `TestVerifier/RF-03 ...` · `TestMercadoPagoWebhook` |
| RF-04 | 4.0, 6.0 | 1.0: `TestChargeNotFound/RF-04 ...` · `TestObserveDatesAndReasons/RF-04 ...` · `TestObserveAmountUnknownForRN04` · 2.0: `TestPaymentStoreClaimDue/RF-04 ...` · 4.0: `TestReconcileDue/RF-04 ...` · 6.0: `TestWorker/RF-04 ...` · `TestSimulatedPayments/RF-04 ...` · `TestRunProcess/spec 003 RF-04 ...` · 7.0: `TestErrors/RF-04 ...` |
| RF-05 | 1.0, 2.0, 4.0, 6.0, 9.0 | 1.0: `TestObserveDatesAndReasons/RF-05 ...` · `TestObserve/RF-05 ...` · `TestFailureReasonValidForRF05` · `TestOverdueForRF05` · 2.0: `TestPaymentStoreRoundTrip/RF-05 ...` · `TestPaymentStoreUpdate/RF-05 ...` · `TestPaymentStoreConstraints/RF-05 ...` · 4.0: `TestReconcile/RF-05 ...` · `TestReconcileDue/RF-05 ...` · 6.0: `TestSimulatedPayments/RF-05 ...` · 9.0: `TestBudgetFeatures/RF-05 ...` |
| RF-06 | 1.0, 2.0, 4.0, 6.0, 9.0 | 1.0: `TestRequestUndo/RF-06 ...` · `TestChargeMissing/RF-06 ...` · `TestObserveDatesAndReasons/RF-06 ...` · `TestAttachCharge/RF-06 ...` · `TestObserveAmountMismatchForRN04` · 2.0: `TestPaymentStoreRoundTrip/RF-06 ...` · `TestPaymentStoreUpdate/RF-06 ...` · `TestServiceOrderTxPayments/RF-06 ...` · `TestPaymentStoreConstraints/RF-06 ...` · 3.0: `TestCreatePaymentAfterTheUndoFinished/RF-06 ...` · `TestCreatePaymentWithTheServiceOrderCanceledMeanwhile/RF-06 ...` · 4.0: `TestUndo/RF-06 ...` · `TestCancelWhileConfirming/RF-06 ...` · `TestReconcileDue` · 6.0: `TestSimulatedPayments/RF-06 ...` · 7.0: `TestFindCharge/RF-06 ...` · `TestCancelAndRefund` · 9.0: `TestBudgetFeatures/RF-06 ...` |
| RF-07 | 1.0, 4.0, 6.0, 8.0 | 1.0: `TestRefundAttemptFailed/RF-07 ...` · `TestObserveDatesAndReasons/RF-07 ...` · `TestRequestUndo/RF-07 ...` · `TestObserve/RF-07 ...` · 2.0: `TestPaymentStoreRoundTrip/RF-07 ...` · `TestPaymentStoreUpdate/RF-07 ...` · `TestPaymentStoreConstraints/RF-07 ...` · `TestPaymentStoreScheduleOfAPendingRefund` · 4.0: `TestUndo/RF-07 ...` · `TestRefund/RF-07 ...` · `TestReconcileDue/RF-07 ...` · 6.0: `TestLoadInvalid/spec 003 RF-07 ...` · 8.0: `TestMercadoPagoWebhook` |
| RF-08 | 5.0, 6.0, 9.0 | 4.0: `TestReconcile/RF-08 ...` · 5.0: `TestChangeCharge/RF-08 ...` · `TestCreateCharge/RF-08 ...` · `TestFindCharge/RF-08 ...` · `TestLoadInvalid/spec 003 RF-08 ...` · 6.0: `TestSimulateRoute/RF-08 ...` · `TestSimulate/RF-08 ...` · `TestSimulatedPayments/RF-08 ...` · 8.0: `TestWebhookRoute/RF-08 ...` · `TestMercadoPagoWebhook` · 9.0: `TestBudgetFeatures/RF-08 ...` |
| RN-01 | 1.0 | 1.0: `TestObserve/RN-01 ...` · `TestErrorsAreDistinctForRN01` · `TestStatusValidForRN01` · 2.0: `TestPaymentStoreConstraints/RN-01 ...` |
| RN-02 | 1.0, 2.0, 3.0 | 1.0: `TestAttachCharge/RN-02 ...` · `TestRejectAttemptForRF01AndRN02` · 2.0: `TestPaymentStoreConstraints/RN-02 ...` · 3.0: `TestCreatePayment/RN-02 ...` · `TestCreatePaymentRecovery/RN-02 ...` · 5.0: `TestCreatePaymentRoute/RN-02 ...` · `TestCreateCharge/RN-02 ...` |
| RN-03 | 1.0, 4.0, 7.0 | 1.0: `TestObserveDatesAndReasons` · 7.0: `TestGetCharge/RN-03 ...` · `TestChargeStatus/RN-03 ...` |
| RN-04 | 1.0, 4.0 | 1.0: `TestObserveAmountMismatchForRN04` · `TestObserveAmountUnknownForRN04` · 4.0: `TestReconcileDue/RN-04 ...` · 7.0: `TestGetCharge/RN-04 ...` · `TestAmount/RN-04 ...` |
| RN-05 | 1.0, 4.0 | 1.0: `TestObserveDatesAndReasons/RN-05 ...` · `TestObserve/RN-05 ...` · 2.0: `TestPaymentStoreRoundTrip/RN-05 ...` · 4.0: `TestReconcileDue/RN-05 ...` |
| RNF-01 | 2.0, 7.0 | 2.0: `TestPaymentStoreRoundTrip/RNF-01 ...` · `TestPaymentStoreConstraints/RNF-01 ...` · 7.0: `TestGetCharge/RNF-01 ...` · `TestCreateCharge/RNF-01 ...` · `TestAmount/RNF-01 ...` |
| RNF-02 | 1.0, 2.0, 3.0, 5.0, 7.0 | 1.0: `TestNewEmail` · `TestEmailIsNeverShownForRNF02` · 2.0: `TestPaymentStoreConstraints/RNF-02 ...` · 3.0: `TestCreatePaymentDatabaseErrors` · 5.0: `TestCreatePaymentRoute/RNF-02 ...` · `TestPaymentAPI/RNF-02 ...` · 7.0: `TestErrors/RNF-02 ...` · 8.0: `TestMercadoPagoWebhook` |
| RNF-03 | 7.0, 8.0 | 7.0: `TestErrors/RNF-03 ...` · `TestLoadInvalid/spec 003 RNF-03 ...` · 8.0: `TestWebhookRoute/RNF-03 ...` · `TestVerifier/RNF-03 ...` · `TestMercadoPagoWebhook` |
| RNF-04 | 2.0 a 6.0 | 2.0: `TestPaymentStoreClaimDue/RNF-04 ...` · `TestServiceOrderTxPayments/RNF-04 ...` · `TestPaymentStoreUpdate/RNF-04 ...` · 3.0: `TestCreatePayment/RNF-04 ...` · 4.0: `TestReconcile/RNF-04 ...` · `TestCancelWhileConfirming/RNF-04 ...` · 5.0: `TestPaymentRoutesErrors/RNF-04 ...` · `TestPaymentAPI/RNF-04 ...` · 7.0: `TestCancelAndRefund` · QA: `TestCreatePaymentWhileAnotherRequestCharges` · `TestSimultaneousChargesWithMercadoPago` |
| RNF-05 | 6.0, 7.0 | 3.0: `TestCreatePayment` · 5.0: `TestPaymentRoutesErrors/RNF-05 ...` · 6.0: `TestSlowMercadoPago` · 7.0: `TestTimeoutAndCircuit/RNF-05 ...` · `TestErrors` |
| RNF-06 | 8.0 | 8.0: `TestWebhookRoute/RNF-06 ...` |
| RNF-07 | 5.0, 6.0, 8.0 | 5.0: `TestReadPaymentRoutes/RNF-07 ...` · `TestPaymentRoutesErrors/RNF-07 ...` · `TestCreatePaymentRoute/RNF-07 ...` · 6.0: `TestSimulateRoute/RNF-07 ...` · 8.0: `TestWebhookRoute` |
| RNF-08 | 9.0 | 9.0: `TestBudgetFeatures/RNF-08 ...` |
| RNF-09 | 9.0 (roteiro) e QA | 7.0: `TestCreateCharge/RNF-09 ...` · Manual: roteiro do *sandbox* no `README.md` · conferido em parte em 2026-12-24 (TechSpec §4) |
| RNF-10 | todas | `make cover` · SonarCloud |

</requirements>

<notes>

- **Migração:** a `000003`, da task 2.0, precisa de revisão humana antes do merge.
- **Paralelismo:** 4.0 e 5.0, e 6.0 e 7.0, mexem no `bootstrap/run.go`. Em sequência, siga a ordem numérica.
- **Conferência no *sandbox*:** a criação, a aprovação, o cancelamento e o estorno foram conferidos em 2026-12-24 (TechSpec §4 e §13).

</notes>
