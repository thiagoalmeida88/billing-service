# PRD: Pagamento

**Spec:** `003-pagamento` · **Status:** aprovado · **Data:** 2026-12-24

<task>Permitir que o cliente pague por Pix o orçamento aprovado, com confirmação automática, e devolver o dinheiro se a OS for cancelada.</task>

## 1. Visão geral

O cliente paga antes do reparo: com o orçamento aprovado, pede a cobrança, recebe um QR Code e paga no app do banco. O Mercado Pago avisa o Billing, que confere e registra o pagamento.

Se a OS for cancelada, a cobrança aberta é cancelada, e a paga, estornada: é a compensação da SAGA. Os eventos ficam para a próxima spec; até lá, a rota de desenvolvimento que cancela a OS aciona o desfazimento.

## 2. Objetivos e métricas de sucesso

- Nenhum orçamento é cobrado duas vezes.
- Todo pagamento chega a um estado final, mesmo que o aviso do Mercado Pago se perca.
- O fluxo aprovar → cobrar → pagar → estornar roda em BDD.

## 3. Requisitos do enunciado atendidos

| Requisito da Fase 4 | Página do PDF | Como esta funcionalidade atende |
|---|---|---|
| Billing: registrar e verificar pagamentos | p.3 | Cobrança, confirmação e consulta |
| Integração com Mercado Pago | p.3 | Pix pelo Checkout Transparente, aceito pelo professor |
| Rollback e compensação em caso de falha | p.4 | Cancelamento da cobrança e estorno |
| Fluxo completo com BDD; cobertura ≥ 80% | p.4 | Cenários de pagamento e estorno; cobertura mantida |
| Swagger | p.5 | Contrato REST com as rotas novas |

Atualizar o status da OS após o pagamento (p.3) depende dos eventos, na próxima spec.

## 4. Atores e histórias

- Como **cliente**, quero pagar por Pix o orçamento que aprovei, para o reparo começar.
- Como **atendente**, quero ver a situação do pagamento, para orientar o cliente.
- Como **OS Service**, quero a cobrança desfeita quando a OS é cancelada.
- Como **desenvolvedor**, quero simular pagamentos, para demonstrar.

<requirements>

## 5. Requisitos funcionais (Business)

### RF-01: Pedir a cobrança

O cliente dono pede a cobrança de um orçamento aprovado e informa um e-mail, exigido pelo Mercado Pago. Recebe o QR Code (imagem e "copia e cola"), o link de pagamento, o vencimento e o valor, que é o total do orçamento. Não há prazo para pedir, enquanto o orçamento estiver aprovado.

**Critérios de aceite**

```gherkin
Cenário: cobrança
  Dado um orçamento aprovado de 25000 centavos
  Quando o cliente dono pede a cobrança com um e-mail válido
  Então recebe o QR Code de 25000 centavos, que vence em 30 minutos

Cenário: pedido repetido
  Quando o cliente pede a cobrança de novo, mesmo ao mesmo tempo
  Então recebe a mesma cobrança, e nenhuma outra é criada

Cenário: orçamento não aprovado
  Dado um orçamento que não está aprovado
  Quando o cliente dono pede a cobrança
  Então a resposta é conflito

Cenário: Mercado Pago fora do ar
  Quando o cliente pede a cobrança e o Mercado Pago não responde
  Então a resposta é "serviço indisponível", e tentar de novo não gera cobrança dupla
```

### RF-02: Consultar o pagamento

Consulta pelo ID do pagamento ou do orçamento, com estado, valor, datas e, enquanto aguarda pagamento, o QR Code. Podem consultar o cliente dono, o atendente e o administrador.

**Critérios de aceite**

```gherkin
Cenário: cliente dono
  Quando o cliente dono consulta a cobrança
  Então recebe o estado e o QR Code

Cenário: outro cliente
  Quando outro cliente a consulta
  Então a resposta é "não encontrado"
```

### RF-03: Confirmar pelo aviso do Mercado Pago

O Billing recebe o aviso numa rota pública (*webhook*) e só o aceita com a assinatura válida. O aviso não muda o estado sozinho: vale o que o Billing consulta no Mercado Pago.

**Critérios de aceite**

```gherkin
Cenário: pagamento confirmado
  Dado uma cobrança já paga no Mercado Pago
  Quando chega um aviso com assinatura válida
  Então o pagamento fica aprovado, com a data

Cenário: assinatura inválida
  Quando chega um aviso sem assinatura válida
  Então ele é recusado, e nada muda

Cenário: aviso repetido ou atrasado
  Dado um pagamento aprovado
  Quando o mesmo aviso, ou um mais antigo, chega
  Então ele é aceito, e nada muda
```

### RF-04: Conferir sem depender do aviso

Em intervalos, o Billing consulta no Mercado Pago as cobranças que aguardam pagamento e aplica a resposta.

**Critérios de aceite**

```gherkin
Cenário: aviso perdido
  Dado uma cobrança paga cujo aviso nunca chegou
  Quando a conferência roda
  Então o pagamento fica aprovado
```

### RF-05: Pix vencido ou cancelado

A cobrança vale 30 minutos, prazo configurável. Se vencer ou for cancelada no Mercado Pago sem ser paga, o pagamento falha, com o motivo, e o orçamento é cancelado. O atendente pode mandar uma nova revisão.

**Critérios de aceite**

```gherkin
Cenário: vencimento
  Dado uma cobrança vencida e não paga
  Quando o Billing confirma isso no Mercado Pago
  Então o pagamento falha como expirado, e o orçamento fica cancelado

Cenário: nova revisão
  Dado um orçamento cancelado por Pix vencido
  Quando chega uma revisão maior e o cliente a aprova
  Então ela pode ser cobrada
```

### RF-06: Desfazer com a OS cancelada

Com a OS cancelada, a cobrança não paga é cancelada, e a paga, estornada por inteiro. O que for pago depois do cancelamento também é estornado.

**Critérios de aceite**

```gherkin
Cenário: cobrança em aberto
  Dado uma cobrança não paga
  Quando a OS é cancelada
  Então o pagamento falha como cancelado

Cenário: pagamento aprovado
  Dado um pagamento aprovado
  Quando a OS é cancelada
  Então o valor total é estornado, uma única vez

Cenário: pagamento depois do cancelamento
  Dado uma OS cancelada
  Quando o Mercado Pago confirma o pagamento dela
  Então o valor é estornado
```

### RF-07: Estorno que falha

O cancelamento da OS não espera o estorno. Se ele falhar, fica pendente, e o Billing repete até um limite configurável. Depois, fica como **estorno com falha**, visível na consulta e no log, para resolver no painel do Mercado Pago. O aviso desse estorno manual atualiza o pagamento.

**Critérios de aceite**

```gherkin
Cenário: falha temporária
  Dado um estorno pendente
  Quando uma nova tentativa dá certo
  Então o pagamento fica estornado

Cenário: limite atingido
  Quando a última tentativa falha
  Então o estorno fica com falha, e o Billing para de tentar

Cenário: estorno manual
  Dado um estorno com falha, feito depois no painel
  Quando chega o aviso do Mercado Pago
  Então o pagamento fica estornado
```

### RF-08: Simular pagamentos

O serviço funciona sem o Mercado Pago, com um simulador. Uma rota de desenvolvimento leva a cobrança a paga, vencida ou cancelada. Como as demais, é desligada por padrão e só aceita atendente ou administrador.

**Critérios de aceite**

```gherkin
Cenário: simulação
  Dado o simulador e a rota ligados
  Quando o atendente simula um pagamento
  Então o pagamento fica aprovado

Cenário: rota desligada
  Quando alguém a chama com a configuração padrão
  Então a resposta é "não encontrado"
```

## 6. Regras de negócio (Business)

- **RN-01:** Estados: aguardando pagamento, aprovado, falhou (expirado ou cancelado), estorno pendente, estornado e estorno com falha.
- **RN-02:** Cada orçamento tem no máximo uma cobrança.
- **RN-03:** O Mercado Pago é a fonte da verdade, inclusive para o vencimento.
- **RN-04:** Só o valor exato da cobrança aprova o pagamento; valor diferente vai para o log.
- **RN-05:** Dinheiro que entra numa cobrança que já falhou é estornado.

## 7. Requisitos não funcionais (Technical)

| ID | Requisito | Como verificar |
|---|---|---|
| RNF-01 | Dinheiro em centavos, sem arredondamento | Testes de conversão |
| RNF-02 | E-mail do pagador nunca em banco, log, evento ou resposta | Testes de log e de banco |
| RNF-03 | Credenciais só por variável de ambiente, nunca em log | Testes de log e revisão |
| RNF-04 | Avisos, conferência e cancelamento simultâneos não duplicam cobrança nem estorno | Testes de concorrência |
| RNF-05 | Mercado Pago lento ou fora do ar não derruba o serviço nem as outras rotas | Teste com simulador lento |
| RNF-06 | Aviso respondido em até 22 segundos, limite do Mercado Pago | Teste da API |
| RNF-07 | Erros em problem+json; contrato OpenAPI com rotas, exemplos e erros | `make check` |
| RNF-08 | Pagamento, vencimento e estorno em BDD, com o simulador | `make check` |
| RNF-09 | Cobrança e aprovação conferidas no *sandbox* (ambiente de testes) do Mercado Pago | Roteiro manual no QA |
| RNF-10 | Cobertura ≥ 80% | `make check` e SonarCloud |

</requirements>

<critical>

## 8. Fora do escopo e restrições

- Consumir e publicar eventos, inclusive `billing.payment.*`: próxima spec.
- Cartão, boleto, QR dinâmico, parcelamento, desconto e estorno parcial.
- Nova cobrança do mesmo orçamento depois do vencimento.
- Tela de pagamento e envio de e-mail.
- Simulador e rota de simulação: nunca em produção.
- O Mercado Pago recebe só o e-mail, o valor e o ID do pagamento.

</critical>

<notes>

## 9. Dependências e premissas

- Aplicação no Mercado Pago com credenciais de teste: criada em 2026-12-24 (`billing-service-oficina`, Checkout Transparente com a API de Orders). Falta o segredo do *webhook*, gerado ao cadastrar a URL. Testar o aviso real exige URL pública em HTTPS.
- A conta que recebe precisa ter uma chave Pix cadastrada (exigência da documentação do Mercado Pago).
- O *sandbox* só simula a aprovação; o resto usa o simulador.
- Conferido no *sandbox* em 2026-12-24: a cobrança aberta pode ser cancelada. A validade mínima de 30 minutos vem da documentação; o *sandbox* aceita menos.
- O estorno exige saldo na conta e vale até 180 dias após o pagamento.
- O OS Service também cancela a OS aprovada e não paga, no mesmo prazo de 7 dias da criação dela (respondido em 2026-12-24). Registrar em `docs/contexto/README.md`, junto da D20.
- O estorno com falha não terá evento: basta a consulta (respondido em 2026-12-24).
- O catálogo diz, em `billing.budget.approved`, que o Billing cobra sozinho. Vale o pedido do cliente, como no fluxo do próprio catálogo: o e-mail vem dele.

## 10. Perguntas em aberto

Nenhuma.

</notes>
