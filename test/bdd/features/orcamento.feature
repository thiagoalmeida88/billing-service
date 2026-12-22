# language: pt
Funcionalidade: Orçamento da ordem de serviço
  Como cliente da oficina
  Quero consultar, aprovar ou recusar o orçamento da minha OS
  Para o reparo seguir ou não

  Contexto:
    Dado que o cliente "A" tem um orçamento aguardando aprovação

  Cenário: RF-04 RNF-06 aprovação dentro da validade
    Quando passam 47 horas
    E o cliente "A" aprova o orçamento
    Então a resposta é 200
    E o orçamento está "APPROVED" com a data da aprovação

  Esquema do Cenário: RF-04 RNF-06 orçamento <situacao> não pode ser aprovado
    Dado que <acontecimento>
    Quando o cliente "A" aprova o orçamento
    Então a resposta é o conflito "/problems/budget-invalid-transition"
    E o orçamento continua "<estado>"

    Exemplos:
      | situacao  | acontecimento                                            | estado   |
      | recusado  | o cliente "A" recusou o orçamento com o motivo "NOT_NOW" | REJECTED |
      | cancelado | a ordem de serviço foi cancelada                         | CANCELED |

  Cenário: RF-04 RNF-06 funcionário não aprova pelo cliente
    Quando o atendente tenta aprovar o orçamento
    Então a resposta é 403
    E o orçamento continua "PENDING_APPROVAL"

  Cenário: RF-04 RNF-06 outro cliente não aprova
    Quando o cliente "B" aprova o orçamento
    Então a resposta é 404
    E o orçamento continua "PENDING_APPROVAL"

  Cenário: RF-05 RNF-06 recusa com um motivo da lista
    Quando o cliente "A" recusa o orçamento com o motivo "PRICE_TOO_HIGH"
    Então a resposta é 200
    E o orçamento está "REJECTED" com o motivo "PRICE_TOO_HIGH" e a data da recusa

  Cenário: RF-05 RNF-06 motivo fora da lista
    Quando o cliente "A" recusa o orçamento com o motivo "TOO_SLOW"
    Então a resposta é 400
    E o orçamento continua "PENDING_APPROVAL"

  Cenário: RF-06 RNF-06 expiração depois de 48 horas
    Quando passam 49 horas
    E o cliente "A" consulta o orçamento
    Então a resposta é 200
    E o orçamento está "EXPIRED"
    Quando o cliente "A" aprova o orçamento
    Então a resposta é o conflito "/problems/budget-expired"
    E o orçamento continua "EXPIRED"

  Cenário: RF-03 RNF-06 o cliente dono consulta o orçamento
    Quando o cliente "A" consulta o orçamento
    Então a resposta é 200
    E o orçamento está "PENDING_APPROVAL"

  Cenário: RF-03 RNF-06 outro cliente não encontra o orçamento
    Quando o cliente "B" consulta o orçamento
    Então a resposta é 404

  Cenário: RF-02 RNF-06 nova revisão depois da recusa
    Dado que o cliente "A" recusou o orçamento com o motivo "PRICE_TOO_HIGH"
    Quando chega a revisão 2 da ordem de serviço
    Então a resposta é 201
    E a revisão 2 está "PENDING_APPROVAL" e vale 48 horas
    E o orçamento da revisão 1 deixa de valer

  Cenário: RF-02 RNF-06 revisão repetida não muda nada
    Quando chega a revisão 1 da ordem de serviço
    Então a resposta é 200
    E o orçamento continua o mesmo

  Cenário: RF-02 RNF-06 orçamento aprovado não é substituído
    Dado que o cliente "A" aprovou o orçamento
    Quando chega a revisão 2 da ordem de serviço
    Então a resposta é o conflito "/problems/budget-already-approved"
    E o orçamento continua "APPROVED"
    E o orçamento continua sendo o atual
