# Task 8.0: Webhook assinado

**Status:** concluída · [revisão](../reviews/08.md) (aprovada com ressalvas)

**Spec:** `003-pagamento` · **Complexidade:** medium · **Depende de:** 6.0, 7.0 · **Requisitos:** RF-03, RF-07, RNF-03, RNF-06, RNF-07

<task>O aviso do Mercado Pago, com assinatura válida, antecipa a conferência do pagamento.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task existe a única rota pública de negócio do serviço. Ela confere a assinatura antes de tudo, agenda a conferência e responde na hora.

<requirements>

### Business

- RF-03: aviso válido leva à confirmação; sem assinatura válida, 401 e nada muda.
- RF-03: aviso repetido ou atrasado é aceito e não muda nada.
- RF-07: o aviso do estorno manual fecha o estorno que falhou.

### Technical

- Rota e regras do webhook: TechSpec §3.4 e §10.
- Assinatura: TechSpec §4.

</requirements>

## Subtarefas

- [x] 8.1 `mercadopago/verifier.go`: assinatura com o SDK, aceitando o `data.id` como veio ou em minúsculas.
- [x] 8.2 `api/openapi.yaml`: a rota, com `security: []`.
- [x] 8.3 `httpapi/webhook.go`: handler e interface `SignatureVerifier`.
- [x] 8.4 `httpapi/auth.go`: o caminho na lista pública.
- [x] 8.5 `bootstrap/run.go`: montagem.

<critical>

- A assinatura é conferida antes de qualquer acesso ao banco.
- O corpo é ignorado e não vai para o log.
- O webhook não muda estado nem chama o Mercado Pago.
- O 401 não diz o motivo.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Aviso assinado leva o pagamento a aprovado (RF-03)
- [x] Assinatura ausente, errada ou de outro ID dá 401 sem tocar no banco (RF-03)
- [x] Com o simulador, a rota responde 404
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/08.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `Verifier` com vetores conhecidos: maiúsculas, minúsculas, inválida | RF-03 |
| Unitário | Handler: 200, 401, 404 e 500; corpo ignorado | RF-03, RNF-06, RNF-07 |
| Unitário | Só este caminho exato fica público | RF-03 |
| Integração | Aviso assinado, repetido e de cobrança desconhecida, com servidor local no lugar do Mercado Pago | RF-03 |
| Integração | Estorno manual | RF-07 |
| Integração | Log sem segredo nem assinatura | RNF-03 |

## Arquivos

- **Criar:** `internal/adapter/secondary/mercadopago/verifier.go`, `internal/adapter/primary/httpapi/webhook.go` e os testes
- **Alterar:** `api/openapi.yaml`, `httpapi/{auth,server}.go`, `bootstrap/run.go`

<notes>

## Notas da execução

- **Sem `data.id`, a resposta é 401,** e não 400: a assinatura é conferida como veio. Só cabeçalho ou parâmetro repetido dá 400, pelo código gerado. A TechSpec foi ajustada.
- **O log leva o motivo da recusa,** mas nunca a assinatura, o segredo ou o corpo.
- **O aviso tem 5 s** para ser agendado, bem abaixo dos 22 s do Mercado Pago (RNF-06).
- **Sem limite de idade do aviso:** um aviso reenviado só provoca uma consulta a mais, e nunca antecipa um estorno pendente.

</notes>
