# 02 — Tech Challenge Fase 4 (12SOAT): resumo dos requisitos

> Fonte: `12SOAT - Fase 4 - Tech challenge.pdf`, com 7 páginas. As páginas 1 e 7 são só capa e contracapa. As citações "p.X" indicam a página do PDF.
> **[FATO]** = está no PDF. **[SUGESTÃO]** = interpretação ou recomendação nossa.

## 0. Contexto e alertas

- **[FATO] O domínio é uma OFICINA MECÂNICA.** "A oficina mecânica atingiu escala nacional e agora opera com múltiplas filiais… atendimento, diagnóstico, execução e cobrança" (p.2). O desafio é **refatorar a aplicação existente** das fases anteriores para microsserviços.
- **[FATO] Peso:** o Tech Challenge "vale **90% da nota** de todas as disciplinas da fase" e é obrigatório, feito em grupo (p.2).
- **Prazo: terça, 19/01/2027, até 23h59** (data informada pelo grupo; o PDF não traz data, é um modelo reaproveitado, com metadados de 08/12/2025).
- **[FATO] Dependência da Fase 3:** pede o "uso de ferramentas de monitoramento e observabilidade já implementadas na Fase 3" (p.5). Na Fase 3 era exigida integração com **Datadog ou New Relic**, com latência, CPU/memória do K8s, healthchecks, alertas e logs JSON (PDF da Fase 3).
- **[FATO, projeto local da fase anterior]** O monolito que existe hoje (repositórios `tech-challenge-app-`, `TechChallange---Function-Serverless`, as duas infras Terraform e `tech-challenge-docs`) usa **NestJS + TypeScript, PostgreSQL (RDS 15) + Prisma, JWT, Swagger, Jest, SonarQube, Kong no EKS, Lambda de autenticação por CPF, Terraform e GitHub Actions**. O status da OS segue o fluxo `RECEIVED → IN_DIAGNOSIS → WAITING_APPROVAL → IN_EXECUTION → FINISHED → DELIVERED → CLOSED` (`prisma/schema.prisma`). **[SUGESTÃO]** Confirmar na reunião se o grupo atual é o mesmo e se vai partir desse código.

## 1. Objetivo (p.2)

"Refatorar a aplicação para arquitetura de microsserviços com gestão transacional distribuída e automação completa de build, testes e deploy."

## 2. Requisitos funcionais

| ID | Requisito | Pág. |
|---|---|---|
| RF-01 | No mínimo **3 microsserviços independentes**, cada um com **repositório, infraestrutura e banco próprios** | p.2 |
| RF-02 | **OS Service** (sugerido): abrir OS, atualizar status, consultar status e histórico | p.3 |
| RF-03 | **Billing Service** (orçamento e pagamento, sugerido): gerar e enviar orçamento para aprovação, registrar e verificar pagamentos, **atualizar o status da OS após o pagamento** | p.3 |
| RF-04 | **Integração com Mercado Pago** no pagamento. O link do PDF aponta para a doc de **QR Code dinâmico** (`/developers/pt/docs/qr-code/integration-configuration/qr-dynamic/integration`) | p.3 |
| RF-05 | **Execução e Produção** (sugerido): gerenciar a fila de execução da OS, atualizar status durante diagnóstico e reparo, comunicar a finalização ao OS Service | p.3 |
| RF-06 | **Saga** que coordena o fluxo da OS. Exemplo do PDF: abrir OS → gerar orçamento → aguardar aprovação → enviar para execução | p.4 |
| RF-07 | **Rollback e compensação** em caso de falha em qualquer etapa | p.4 |

> Os três serviços aparecem no PDF como "Exemplos sugeridos" (p.3). O grupo pode usar outra divisão, desde que justifique (p.6).

## 3. Requisitos não funcionais e técnicos

| ID | Requisito | Pág. |
|---|---|---|
| RNF-01 | Banco próprio por serviço, com **pelo menos 1 relacional (SQL) e 1 não relacional (NoSQL)** | p.3 |
| RNF-02 | Comunicação **REST síncrona** (quando necessário) e **mensageria assíncrona** (RabbitMQ, Kafka, SQS etc.) | p.3-4 |
| RNF-03 | **Nenhum serviço acessa o banco de outro** | p.4 |
| RNF-04 | Saga **orquestrada** (orquestrador central) **ou coreografada** (eventos), com **a escolha documentada e justificada no README** | p.4 |
| RNF-05 | **Testes unitários em todos os microsserviços** | p.4 |
| RNF-06 | **Pelo menos um fluxo completo testado com BDD** | p.4 |
| RNF-07 | **Cobertura mínima de 80% por serviço** | p.4 |
| RNF-08 | **SonarQube ou similar no CI** | p.4 |
| RNF-09 | **Pipeline de CI/CD independente** por serviço: build, testes automatizados, verificação de qualidade, **deploy automatizado em Kubernetes** | p.4 |
| RNF-10 | **Repositórios protegidos**: `main` com PR obrigatório e checagens automáticas | p.5 |
| RNF-11 | Cada serviço no **próprio repositório**; deploy automatizado em K8s; **mensageria** para orquestração ou coreografia | p.5 |
| RNF-12 | **Monitoramento e observabilidade da Fase 3** | p.5 |
| RNF-13 | Contexto: resiliência e tolerância a falhas | p.2 |

## 4. Entregáveis

### 4.1 Repositórios Git, um por microsserviço (p.5)
- [ ] Código-fonte
- [ ] Dockerfile e manifestos Kubernetes
- [ ] Pipelines de CI/CD
- [ ] **Evidências de cobertura** (prints ou links no README)
- [ ] Documentação da arquitetura do serviço
- [ ] **Swagger ou collection do Postman** atualizada

### 4.2 Vídeo (p.5)
- [ ] YouTube ou Vimeo, público ou não listado, **até 15 minutos**
- [ ] Fluxo completo de uma OS passando pelos microsserviços
- [ ] Execução da Saga **e tratamento de falhas**
- [ ] **Deploy automatizado** de pelo menos 1 microsserviço **com validação de testes**
- [ ] **Monitoramento e rastreamento** dos fluxos distribuídos

### 4.3 PDF entregue no portal (p.6)
- [ ] Nome e identificação dos participantes
- [ ] Links dos repositórios
- [ ] Link do vídeo
- [ ] **Diagrama geral da arquitetura final**: microsserviços, bancos e comunicação
- [ ] Descrição da estratégia de Saga (orquestração ou coreografia)
- [ ] **Justificativa da divisão dos microsserviços e das tecnologias**

## 5. Critérios de avaliação

**[FATO]** O PDF **não traz rubrica nem pesos por item**. Os critérios aparecem de forma implícita nos "Requisitos obrigatórios" (p.2-5) e nos "Entregáveis" (p.5-6). **[SUGESTÃO]** Tratar cada item das tabelas acima como critério eliminatório e montar um checklist de aceite no repositório de docs.

## 6. Mercado Pago: o que a doc oficial diz hoje (verificado em 25/11/2026)

- **[FATO]** A página que o PDF linka é a do **QR dinâmico "legacy"**: `POST /instore/orders/qr/seller/collectors/{user_id}/pos/{external_pos_id}/qrs`, que devolve `qr_data` (EMVCo, com Pix se houver chave) e notifica via **IPN `merchant_order`**.
- **[FATO]** A documentação atual de QR Code usa a **API de Orders**: `POST https://api.mercadopago.com/v1/orders` com `"type": "qr"` e `config.qr.mode: "dynamic"`, além de `config.qr.external_pos_id`. Também existem **guias de migração** do modelo dinâmico para Orders. Notificações chegam por **webhook "Order (Mercado Pago)"** com os eventos `order.processed`, `order.canceled`, `order.refunded` e `order.expired`. Detalhes em `04-pagamento-go.md`.
- **[SUGESTÃO]** Usar a **API de Orders**, que é a atual, e citar no README que ela substitui o endpoint legacy linkado no enunciado.
- **[FATO, 14/12/2026]** O professor indicou o **Checkout Transparente** e disse que aceita qualquer produto do Mercado Pago. **Decisão:** Pix via Checkout Transparente (Orders API, `type: online`), porque no sandbox ele é aprovado sem celular (`payer.first_name = "APRO"`). O QR dinâmico fica como alternativa. Detalhes em `04-pagamento-go.md` Parte B.

## 7. Arquitetura-alvo mínima [SUGESTÃO]

```mermaid
flowchart LR
  subgraph Clientes
    U[Cliente / Atendente]
  end
  U -->|HTTPS + JWT| GW[Kong API Gateway<br/>já existe da Fase 3]
  GW --> OS[OS Service<br/>Go]
  GW --> BL[Billing Service<br/>Go]
  GW --> EX[Execução Service]
  OS --- PG[(PostgreSQL<br/>SQL)]
  BL --- MY[(PostgreSQL<br/>SQL)]
  EX --- MG[(MongoDB/DynamoDB<br/>NoSQL)]
  OS <-->|eventos| MQ{{SQS<br/>CloudEvents}}
  BL <-->|eventos| MQ
  EX <-->|eventos| MQ
  BL -->|POST /v1/orders type=online pix| MP[(Mercado Pago)]
  MP -->|webhook order.*| GW
  OS & BL & EX -.->|traces/métricas/logs| OBS[Observabilidade da Fase 3<br/>+ OpenTelemetry]
```
