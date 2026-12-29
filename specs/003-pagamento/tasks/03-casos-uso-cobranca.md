# Task 3.0: Casos de uso: cobrar e consultar

**Status:** concluída · [revisão](../reviews/03.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** high · **Depende de:** 2.0 · **Requisitos:** RF-01, RF-02, RN-02, RNF-02, RNF-04

<task>O cliente dono pede a cobrança do orçamento aprovado e a consulta, sem nunca gerar uma segunda.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task o `service.Payments` cria e consulta cobranças por meio da porta `PaymentGateway`, testado com fakes. É aqui que se evita a cobrança dupla quando a resposta do Mercado Pago se perde.

<requirements>

### Business

- RF-01: só o dono cobra, só com orçamento aprovado; pedido repetido devolve a mesma cobrança.
- RF-01: gateway fora do ar é "indisponível", e tentar de novo não duplica.
- RF-02: dono, atendente e administrador consultam; para outro cliente, não existe.

### Technical

- Portas `PaymentCases` e `PaymentGateway`, com os erros: TechSpec §3.1.
- Passos de "Criar": TechSpec §3.2.
- Resultados do *sandbox*: TechSpec §4 e §13.

</requirements>

## Subtarefas

- [x] 3.1 `port/incoming.go`: `PaymentCases` e `PaymentView`.
- [x] 3.2 `port/outgoing.go`: `PaymentGateway`, `NewCharge` e os erros da porta.
- [x] 3.3 `service/payments.go`: `Create`, `Get` e `GetByBudget`.
- [x] 3.4 Fakes `fakePaymentGateway` e `fakePaymentRepository`.

<critical>

- Nenhuma chamada ao gateway dentro de transação.
- Num 409, nunca trocar a chave: buscar a cobrança e, sem achar, responder indisponível.
- O e-mail não vai para log, erro nem banco.
- Conferência, estorno e cancelamento são da task 4.0.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Pedido repetido e resposta perdida terminam com uma cobrança só (RF-01, RN-02)
- [x] O 409 por e-mail diferente não avança a tentativa (RF-01)
- [x] OS cancelada durante a criação grava a cobrança, agenda o desfazimento e dá conflito (RF-01)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/03.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | Autorização: dono, outro cliente, funcionário | RF-01, RF-02 |
| Unitário | Orçamento não aprovado e OS cancelada | RF-01 |
| Unitário | Resposta perdida: a busca acha; a busca não acha e a mesma chave repete | RF-01, RN-02 |
| Unitário | 409 com outro e-mail: achada e não achada | RF-01 |
| Unitário | Recusa definitiva avança a tentativa; indisponível, não | RF-01 |
| Unitário | Nenhuma chamada ao gateway com transação aberta | RNF-04 |
| Unitário | Log e erros sem o e-mail | RNF-02 |

## Arquivos

- **Criar:** `internal/service/payments.go` e o teste
- **Alterar:** `internal/port/{incoming,outgoing}.go`

<notes>

## Notas da execução

### Decisões e desvios

- **`FindCharge` recebe `since`,** porque a busca do Mercado Pago exige o período. O serviço passa a criação do pagamento menos 5 min, para tolerar diferença de relógio.
- **Os erros do gateway ficam em `port`,** e não no domínio: descrevem a dependência, não o pagamento.
- **A referência da cobrança leva a tentativa.** A revisão mostrou que, buscando só pelo pagamento, uma order vencida de uma tentativa antiga encerrava a atual e gerava uma segunda cobrança. A TechSpec §3.2 e §4 mudou.
- **Cobrança que sobra é cancelada.** Se dois pedidos terminarem com cobranças diferentes, vale a primeira gravada; a outra, cujo QR ninguém viu, é cancelada e vai para o log.
- **O cliente que desiste não interrompe a cobrança.** Depois de gravar a intenção, o serviço segue sem o cancelamento da requisição, com prazo próprio de 10 s nas chamadas ao gateway e de 13 s no total.
- **Conflito de chave sem cobrança na busca:** antes do 503, o serviço relê o banco. Outro pedido simultâneo pode ter gravado a cobrança antes de a busca mostrá-la.
- **OS cancelada durante a criação:** a cobrança é gravada com o desfazimento marcado, e a transação é confirmada. O 409 sai depois dela.
- **Risco aceito:** dois pedidos simultâneos com e-mails diferentes usam a mesma chave. Se o Mercado Pago recusar um, aceitar o outro e a resposta deste se perder, a order fica aberta sem registro até vencer. Ninguém viu o QR dela.
- **`canRead`** foi extraído do `budgets.go`: orçamento e pagamento têm a mesma regra de consulta.
- **O teste de pedidos simultâneos usa fakes,** que serializam por OS como o lock do banco. O lock real é testado na 2.0 e o fluxo completo, no BDD da 9.0.

</notes>
