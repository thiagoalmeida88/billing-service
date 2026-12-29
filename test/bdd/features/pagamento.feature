# language: pt
Funcionalidade: Pagamento do orçamento aprovado por Pix
  O cliente paga antes do reparo. O dinheiro só entra uma vez e volta se a ordem de serviço
  for cancelada. O Mercado Pago é o simulador.

  Contexto:
    Dado que o cliente "A" tem um orçamento aguardando aprovação
    E que o cliente "A" aprovou o orçamento

  Cenário: RF-01 RF-08 RNF-08 cobrança paga
    Quando o cliente "A" pede a cobrança do orçamento
    Então a resposta é 201
    E o pagamento está "PENDING" com o QR do Pix e o valor de 25000 centavos
    Quando o cliente paga o Pix
    Então o pagamento fica "APPROVED"
    E o orçamento continua "APPROVED"

  Cenário: RF-01 RNF-08 pedir a cobrança de novo devolve a mesma
    Dado que o cliente "A" pediu a cobrança do orçamento
    Quando o cliente "A" pede a cobrança do orçamento
    Então a resposta é 200
    E o pagamento e o QR são os mesmos

  Cenário: RF-01 RNF-08 outro cliente não cobra
    Quando o cliente "B" pede a cobrança do orçamento
    Então a resposta é 404

  Cenário: RF-01 RNF-08 orçamento de ordem de serviço cancelada não é cobrado
    Dado que a ordem de serviço foi cancelada
    Quando o cliente "A" pede a cobrança do orçamento
    Então a resposta é o conflito "/problems/service-order-canceled"

  Cenário: RF-05 RNF-08 Pix vencido e nova revisão
    Dado que o cliente "A" pediu a cobrança do orçamento
    Quando passam 31 minutos
    Então o pagamento fica "FAILED" com o motivo "EXPIRED"
    E o orçamento continua "CANCELED"
    Quando o cliente "A" aprova a revisão 2 da ordem de serviço
    E o cliente "A" pede a cobrança do orçamento
    Então a resposta é 201

  Cenário: RF-06 RNF-08 cancelar a ordem de serviço cancela a cobrança aberta
    Dado que o cliente "A" pediu a cobrança do orçamento
    Quando a ordem de serviço é cancelada
    Então o pagamento fica "FAILED" com o motivo "CANCELED"
    E o orçamento continua "CANCELED"

  Cenário: RF-06 RNF-08 cancelar a ordem de serviço estorna o que foi pago
    Dado que o cliente "A" pediu a cobrança do orçamento
    E que o cliente pagou o Pix
    Quando a ordem de serviço é cancelada
    Então o pagamento fica "REFUNDED"
    E o orçamento continua "CANCELED"
