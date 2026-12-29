# Task 7.0: Adapter do Mercado Pago

**Status:** concluída · [revisão](../reviews/07.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** high · **Depende de:** 5.0 · **Requisitos:** RF-01, RN-03, RNF-01, RNF-02, RNF-03, RNF-05

<task>Com `PAYMENT_GATEWAY=mercadopago`, a cobrança é um Pix de verdade na API de Orders.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task o adapter `mercadopago` implementa a porta `PaymentGateway` com o SDK oficial, prazo curto e circuit breaker. Os testes usam um servidor HTTP local, nunca o Mercado Pago.

<requirements>

### Business

- RF-01: cria o Pix com valor, vencimento e só o e-mail do pagador.
- RN-03: traduz o estado da order para o do domínio.
- RF-01: o vencimento vem sempre preenchido; se a order não o trouxer, é a criação mais a validade. Sem ele, o domínio recusa a cobrança.
- RNF-05: Mercado Pago lento ou fora do ar falha rápido.

### Technical

- Todas as decisões da integração: TechSpec §4.
- Dependências: TechSpec §8.
- Variáveis: TechSpec §3.4.

</requirements>

## Subtarefas

- [x] 7.1 `go.mod`: SDK v1.14.0 e gobreaker v2.4.0.
- [x] 7.2 `gateway.go`: criar, buscar, consultar, cancelar e estornar.
- [x] 7.3 `money.go` e `status.go`: centavos ↔ decimal e estados.
- [x] 7.4 Circuit breaker e tradução dos erros.
- [x] 7.5 `config.go`: `mercadopago`, `MP_ACCESS_TOKEN`, `MP_WEBHOOK_SECRET` e `MP_SANDBOX_AUTO_APPROVE`.
- [x] 7.6 `.golangci.yml`: SDK e gobreaker só neste adapter.

<critical>

- Nenhum tipo do SDK sai do adapter.
- O corpo do erro do Mercado Pago nunca vai para o log nem para o erro.
- Nenhuma credencial real em teste, exemplo ou CI.
- Conferir as assinaturas do SDK no código da versão fixada.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] O corpo e a chave enviados batem com a TechSpec §4 (RF-01)
- [x] Cada estado da tabela da TechSpec §4 tem teste (RN-03)
- [x] Com 5 falhas seguidas, a chamada seguinte nem sai (RNF-05)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/07.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | Corpo, chave e cabeçalhos enviados | RF-01 |
| Unitário | Order sem vencimento | RF-01 |
| Unitário | Centavos ↔ decimal, sem `float` | RNF-01 |
| Unitário | Mapa de estados e de erros HTTP | RN-03 |
| Unitário | Prazo, circuito abre e fecha | RNF-05 |
| Unitário | Erro e log sem e-mail nem token | RNF-02, RNF-03 |
| Unitário | `config`: segredos obrigatórios só com `mercadopago`, e nunca mostrados | RNF-03 |

## Arquivos

- **Criar:** `internal/adapter/secondary/mercadopago/` e os testes
- **Alterar:** `go.mod`, `go.sum`, `config.go`, `bootstrap/run.go`, `.golangci.yml`, `compose.yaml`

<notes>

## Notas da execução

- **O SDK tem o endereço fixo.** Os testes trocam o transporte HTTP, e nunca chamam o Mercado Pago.
- **`FindCharge` faz duas chamadas:** a busca e a consulta da order achada, porque a documentação não garante o QR na busca.
- **404 na criação é indisponibilidade,** e não "cobrança desconhecida".
- **Estado desconhecido** gera `mercadopago_unknown_status`, com o status e o detalhe da order.
- **Valor pago ilegível ou ausente vira zero.** O domínio não aprova (RN-04) e consulta de novo.
- **404 na busca é indisponibilidade:** só a lista vazia diz que a cobrança não existe.
- **`compose.yaml` repassa as variáveis do Mercado Pago.** O padrão continua `fake`.

</notes>
