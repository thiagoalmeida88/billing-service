# PRD: Orçamento

**Spec:** `002-orcamento` · **Status:** aprovado · **Data:** 2026-12-17

<task>Dar ao cliente da oficina um orçamento que ele consulta, aprova ou recusa, com prazo de validade, para a OS seguir para o pagamento.</task>

## 1. Visão geral

Depois do diagnóstico, o OS Service precifica os itens da OS. O Billing os transforma num orçamento, que o cliente aprova ou recusa. Só um orçamento aprovado pode ser cobrado, e o pagamento vem antes do reparo.

Esta spec entrega o ciclo de vida do orçamento por REST. Os eventos que o ligam à SAGA ficam para a spec seguinte. Até lá, a criação e o cancelamento, que virão de eventos do OS Service, são acionados por rotas de desenvolvimento com as mesmas regras.

## 2. Objetivos e métricas de sucesso

- Só o cliente dono vê e responde o próprio orçamento.
- Todo orçamento termina aprovado, recusado, expirado ou cancelado.
- A aprovação roda como cenário BDD, base do fluxo completo exigido no enunciado.
- A cobertura continua ≥ 80%.

## 3. Requisitos do enunciado atendidos

| Requisito da Fase 4 | Página do PDF | Como esta funcionalidade atende |
|---|---|---|
| Billing: gerar e enviar orçamento para aprovação | p.3 | Criação, consulta, aprovação e recusa |
| Testes unitários em todos os serviços; cobertura ≥ 80% | p.4 | Regras do orçamento testadas; cobertura mantida |
| Pelo menos um fluxo completo testado com BDD | p.4 | Cenários de aprovação e recusa executáveis |
| Swagger | p.5 | Contrato REST com as rotas novas |

## 4. Atores e histórias

- Como **cliente**, quero ver o orçamento da minha OS e aprová-lo ou recusá-lo, para o reparo seguir ou não.
- Como **atendente**, quero consultar o orçamento de uma OS, para acompanhar o cliente.
- Como **OS Service**, quero que o Billing crie o orçamento com os itens precificados e o cancele com a OS.
- Como **desenvolvedor**, quero criar orçamentos localmente, para testar e demonstrar.

<requirements>

## 5. Requisitos funcionais (Business)

### RF-01: Criar o orçamento

O orçamento nasce dos dados da OS precificada: ID da OS, ID do cliente, número da revisão e itens (tipo serviço ou peça, referência, descrição, quantidade e preço unitário em centavos). O Billing calcula o total, deixa o orçamento aguardando aprovação e registra a validade (RF-06).

**Critérios de aceite**

```gherkin
Cenário: criação
  Dado uma OS precificada com 2 itens: 1 x 15000 e 2 x 5000 centavos
  Quando o orçamento é criado
  Então ele aguarda aprovação, com total de 25000 centavos e validade de 48 horas

Cenário: dados inválidos
  Dado um item com quantidade 0, ou nenhum item, ou total 0
  Quando o orçamento é criado
  Então a criação é recusada, com o motivo
```

### RF-02: Nova revisão

Na renegociação, a OS manda uma revisão maior, que substitui o orçamento anterior. Uma revisão igual ou menor que a atual é ignorada, sem erro. Um orçamento aprovado não é substituído.

**Critérios de aceite**

```gherkin
Cenário: renegociação depois da recusa
  Dado o orçamento da revisão 1 recusado
  Quando chega a revisão 2
  Então a revisão 2 aguarda aprovação, com nova validade, e a revisão 1 deixa de valer

Cenário: revisão repetida
  Dado o orçamento da revisão 2
  Quando a revisão 2 chega de novo
  Então nada muda

Cenário: orçamento já aprovado
  Dado o orçamento aprovado
  Quando chega uma revisão maior
  Então ela é recusada como conflito, e o aprovado continua valendo
```

### RF-03: Consultar

Consulta pelo ID ou pela OS (revisão atual), com estado, revisão, itens, total e validade. Podem consultar o cliente dono, o atendente e o administrador; o mecânico, não.

**Critérios de aceite**

```gherkin
Cenário: cliente dono
  Dado um orçamento do cliente A
  Quando o cliente A o consulta
  Então recebe o orçamento

Cenário: outro cliente
  Dado um orçamento do cliente A
  Quando o cliente B o consulta
  Então a resposta é "não encontrado", sem revelar que ele existe
```

### RF-04: Aprovar

Só o cliente dono aprova, e só um orçamento aguardando aprovação e dentro da validade. Repetir a aprovação não muda nada.

**Critérios de aceite**

```gherkin
Cenário: aprovação
  Dado um orçamento aguardando aprovação e dentro da validade
  Quando o cliente dono o aprova
  Então ele fica aprovado, com a data da aprovação

Cenário: estado que não permite
  Dado um orçamento recusado, expirado ou cancelado
  Quando o cliente dono tenta aprová-lo
  Então a resposta é conflito, e o estado não muda

Cenário: outro cliente ou funcionário
  Quando outro cliente ou um funcionário tenta aprovar
  Então a aprovação é negada
```

### RF-05: Recusar

Só o cliente dono recusa, nas mesmas condições da aprovação, e escolhe um motivo de uma lista fixa: preço acima do esperado, não quer o serviço agora, vai fazer em outro lugar ou outro. Não há texto livre.

**Critérios de aceite**

```gherkin
Cenário: recusa
  Dado um orçamento aguardando aprovação
  Quando o cliente dono o recusa com o motivo "preço acima do esperado"
  Então ele fica recusado, com o motivo e a data

Cenário: motivo fora da lista
  Quando o cliente recusa com um motivo que não está na lista
  Então a recusa é rejeitada como inválida
```

### RF-06: Validade de 48 horas

O orçamento vale 48 horas da criação da revisão, prazo configurável. Vencido sem resposta, fica expirado. A OS segue aberta, e o atendente pode mandar nova revisão até o OS Service cancelá-la, 7 dias após a criação dela.

**Critérios de aceite**

```gherkin
Cenário: expiração
  Dado um orçamento criado há mais de 48 horas, sem resposta
  Quando alguém o consulta ou tenta aprová-lo
  Então ele aparece expirado, e a aprovação é recusada como conflito
```

### RF-07: Cancelar com a OS

Quando a OS é cancelada, o orçamento atual é cancelado, em qualquer estado exceto recusado: o recusado fica no histórico como recusado. Se o cancelamento chegar antes do orçamento, ele é guardado, e o orçamento daquela OS não é criado depois. Repetir o cancelamento não muda nada.

**Critérios de aceite**

```gherkin
Cenário: cancelamento
  Dado um orçamento aguardando aprovação
  Quando a OS é cancelada
  Então ele fica cancelado e não pode mais ser aprovado

Cenário: cancelamento antes do orçamento
  Dado uma OS cancelada que ainda não tem orçamento
  Quando os itens precificados dessa OS chegam
  Então o orçamento não é criado
```

### RF-08: Ambiente de desenvolvimento

Rotas só de desenvolvimento criam o orçamento (RF-01, RF-02) e cancelam a OS (RF-07). Elas são desligadas por padrão e exigem um token de funcionário. Um comando carrega orçamentos de exemplo em cada estado.

**Critérios de aceite**

```gherkin
Cenário: rotas desligadas
  Dado o serviço com a configuração padrão
  Quando alguém chama uma rota de desenvolvimento
  Então a resposta é "não encontrado"
```

## 6. Regras de negócio (Business)

- **RN-01:** Estados: aguardando aprovação, aprovado, recusado, expirado e cancelado. Só "aguardando aprovação" aceita aprovação ou recusa.
- **RN-02:** Aprovado não volta atrás pelo orçamento. Para desistir, o atendente cancela a OS, e o Billing desfaz o que for dele.
- **RN-03:** Cada OS tem no máximo um orçamento valendo: o da maior revisão.
- **RN-04:** O total é a soma de quantidade × preço unitário, em centavos. O Billing não altera preços: eles vêm do OS Service.

## 7. Requisitos não funcionais (Technical)

| ID | Requisito | Como verificar |
|---|---|---|
| RNF-01 | Dinheiro em centavos, inteiro, sem arredondamento | Testes do total |
| RNF-02 | Aprovação e recusa simultâneas do mesmo orçamento: só uma vale, e a outra recebe conflito | Teste de concorrência |
| RNF-03 | Todo erro em problem+json, sem detalhe interno; conflito e dado inválido com status próprios | Testes da API |
| RNF-04 | Contrato OpenAPI com todas as rotas novas, exemplos e erros | `make check` |
| RNF-05 | Nenhum dado pessoal nem token em log, resposta de erro ou banco | Testes de log e revisão |
| RNF-06 | Cenários de aprovação, recusa e expiração automatizados em BDD | Execução no `make check` |
| RNF-07 | Cobertura ≥ 80% | `make check` e SonarCloud |

</requirements>

<critical>

## 8. Fora do escopo e restrições

- Eventos e mensageria: consumir `os.service-order.priced` e `os.service-order.canceled` e publicar `billing.budget.*`. Entram na próxima spec, sem mudar o contrato do catálogo do grupo.
- Pagamento, Pix, Mercado Pago, webhook e estorno: spec própria.
- Cancelar a OS, a regra da segunda recusa e o prazo de 7 dias: são do OS Service.
- Editar itens ou preços no Billing.
- As rotas de desenvolvimento nunca ficam ligadas em produção.
- O Billing guarda só IDs: nunca nome, CPF, e-mail ou veículo.

</critical>

<notes>

## 9. Dependências e premissas

- Decisões do grupo usadas aqui: o cliente paga antes do reparo (D5); a OS sem aprovação é cancelada pelo OS Service 7 dias depois da criação dela (D20). Registrar as duas em `docs/contexto/README.md`.
- O evento `os.service-order.priced` precisa trazer o **ID do cliente**, para o Billing saber quem é o dono. Hoje ele não traz. A proposta é um campo opcional, compatível com a versão atual (1.0 → 1.1). Até o grupo aceitar, a rota de desenvolvimento recebe o ID.
- O token de cliente traz o ID do cliente no `sub`, e o de funcionário traz o papel (spec 001).

## 10. Perguntas em aberto

- O grupo aceita o ID do cliente no `os.service-order.priced`? Dono: Thiago, com o guardião do catálogo. Prazo: antes da spec de eventos.
- Se as 48 horas passarem do prazo de 7 dias da OS, ela é cancelada antes, e o `billing.budget.expired` não sai. Confirmar com quem faz o OS Service.

</notes>
