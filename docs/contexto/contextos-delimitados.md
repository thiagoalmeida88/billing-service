# 06 — Da Fase 3 para a Fase 4: contextos delimitados, extração dos microsserviços e pontos de atenção

> **[FATO]** = lido no código da `main` do GitHub (conferido em 01/12/2026 com `git fetch`). **[SUGESTÃO]** = proposta para o grupo decidir.
> Repositórios da Fase 3: `tech-challenge-app-`, `TechChallange---Function-Serverless`, `TechChallenge---Infraestrutura-Kubernetes-com-Terraform`, `tech-challenge-database-infra` e `tech-challenge-docs`. Nota da Fase 3: **90/90**.

## 1. Os contextos que já existem no monolito [FATO]

O app já é um **monolito modular** (ADR-001 do `tech-challenge-app-`), com 4 contextos de negócio e um *shared kernel*:

| Contexto (`src/`) | O que contém | Tabelas (Prisma) |
|---|---|---|
| `service-orders` | OS, histórico de status, diagnóstico, **orçamento e itens**, atribuição de mecânico, métrica de tempo médio de execução e o subcontexto `catalog` (catálogo de serviços) | `service_orders`, `service_order_status_history`, `estimates`, `estimate_items`, `service_catalog` |
| `customer-management` | Clientes e veículos (VOs de documento, e-mail, placa e ano) | `customers`, `vehicles` |
| `materials` | Peças e insumos, com estoque | `parts` |
| `access-identity` | Login de funcionários (ATTENDANT, MECHANIC, ADMIN), JWT, guards | `users` |
| `common` | Validadores, filtros, Prisma, unit of work | — |

Máquina de estados da OS: `RECEIVED → IN_DIAGNOSIS → WAITING_APPROVAL → IN_EXECUTION → FINISHED → DELIVERED → CLOSED`. A recusa do orçamento volta de `WAITING_APPROVAL` para `IN_DIAGNOSIS`.

## 2. Candidatos a microsserviço

| Contexto | Candidato? | Por quê |
|---|---|---|
| `service-orders` | **Sim, e precisa ser dividido** | Junta três responsabilidades que o PDF sugere como serviços separados: OS, orçamento e execução |
| `customer-management` | Bom candidato, mas não agora | Já tem fachada própria (`CustomerManagementFacade`). Extrair aumentaria o número de serviços sem ser exigido |
| `materials` | Possível, mas não agora | Viraria mais um passo distribuído na SAGA (reserva de peças) sem ganho para a nota |
| `access-identity` | Não | A autenticação é transversal e o Kong já valida o JWT |
| `common` | Não | Vira uma biblioteca comum ou é copiado em cada serviço |

## 3. Como os contextos viram os 3 serviços [SUGESTÃO]

| Serviço | Vem de | Tabelas que leva | Banco |
|---|---|---|---|
| **OS Service** | Núcleo do `service-orders` (abrir OS, status, histórico, entrega, encerramento) + `customer-management` + `catalog` + `materials` + `access-identity` | `service_orders`, `service_order_status_history`, `customers`, `vehicles`, `service_catalog`, `parts`, `users` | PostgreSQL (o RDS atual) |
| **Billing** (orçamento + pagamento) | Orçamento do `service-orders` (`estimate/*` use cases) + **pagamento com Mercado Pago (novo)** | `estimates`, `estimate_items` + `payments`, `webhook_events`, `outbox`, `inbox` | PostgreSQL (instância própria) |
| **Execução/Produção** | Diagnóstico, mecânico, início e fim do serviço e métricas do `service-orders` (`diagnosis/*`, `mechanic/*`, `start-service`, `finish-service`, `metrics/*`) | Fila de execução, mecânicos e tempos | NoSQL (MongoDB/DocumentDB ou DynamoDB) |

**Com o OS Service em Go (intenção de Silvio, D3), o código NestJS não é reaproveitado.** O que se aproveita são as regras de negócio, o schema do banco e os testes, como especificação.

Tamanho do código da Fase 3 (`src/`, sem testes) **[FATO]**:

| Contexto | Linhas | Endpoints | Para onde vai |
|---|---|---|---|
| `service-orders` | 5.421 | 23 | Dividido entre os 3 serviços |
| `customer-management` | 2.742 | 10 | OS Service |
| `materials` | 1.330 | 6 | OS Service |
| `access-identity` | 996 | 3 | OS Service |
| `common` | 1.052 | — | Reescrito conforme a necessidade |

São cerca de **5.000 linhas e 19 endpoints de cadastro e login**, além do núcleo da OS, para reescrever com cobertura ≥ 80%. **[SUGESTÃO]**
1. Portar primeiro o que o fluxo da OS usa: abrir, precificar, reservar peças, cancelar, status e histórico. Cliente, veículo, catálogo e peças entram por **seed** e com consulta.
2. Deixar os cadastros completos para depois de 20/12, se der tempo. O PDF não os pede no OS Service (p.3).
3. Dividir com o Billing um **módulo Go comum** (envelope CloudEvents, outbox, inbox, SQS/SNS, validação de schema), sem regra de negócio.
4. **Ponto de controle em 20/12:** sem o fluxo feliz rodando, voltar ao NestJS da Fase 3 no OS Service.

## 4. Chamadas diretas que viram passos da SAGA [FATO → SUGESTÃO]

Hoje essas operações acontecem no mesmo processo e no mesmo banco. Separadas, viram eventos (SAGA coreografada, D4):

| # | Hoje (arquivo em `tech-challenge-app-/src/service-orders/`) | Na Fase 4 |
|---|---|---|
| 1 | O estoque é baixado quando a peça entra no orçamento (`application/usecases/estimate/add-estimate-item.use-case.ts:56`) | O OS Service **reserva as peças** localmente e publica `os.service-order.priced`; o Billing reage criando o orçamento |
| 2 | A recusa do orçamento devolve o estoque (`update-estimate-status.use-case.ts:140`, `reject-estimate.use-case.ts:53`) | **Muda.** A recusa mantém a reserva; quem libera as peças é o **cancelamento da OS** (ver §5.5) |
| 3 | Aprovar o orçamento muda a OS para `IN_EXECUTION` (`update-estimate-status.use-case.ts`, `order.startService()`) | Entre a aprovação e a execução entra o **pagamento**, como o PDF pede ("atualizar o status da OS após o pagamento", p.3) |
| 4 | O item do orçamento busca o preço no catálogo e nas peças (`add-estimate-item.use-case.ts`) | O OS Service publica os itens **já com preço** em `os.service-order.priced` |
| 5 | A abertura da OS consulta cliente e veículo pela fachada interna (`create-service-order.use-case.ts:24`) | Continua local, porque os dois ficam no OS Service |
| 6 | A aprovação externa do orçamento chega com assinatura no header (`infra/controllers/estimate-notification.controller.ts`, `x-webhook-signature`) | **Padrão reaproveitável**: o Billing recebe a aprovação do cliente e o webhook do Mercado Pago da mesma forma |

## 5. Pontos de atenção

### 5.1 A Lambda de autenticação lê o banco do app [FATO]

O caminho da chamada é **cliente → Kong `/auth` → Lambda → JWT**. Para decidir se o CPF é autorizado, a Lambda **consulta a tabela `customers` direto no RDS** (versão da `main` do `TechChallange---Function-Serverless`):
- `src/handler.ts:2`: `import { Pool } from 'pg'`
- `src/infra/repositories/pg-customer.repository.ts:30`: `SELECT id, status, deleted_at FROM customers WHERE document = $1 AND document_type = 'CPF'`
- Host e credenciais vêm do SSM (`src/infra/database/database-settings.ts`), publicados pelo `tech-challenge-database-infra`.

Na Fase 3 isso foi aceito. O PDF da Fase 4 diz que **nenhum serviço acessa o banco de outro** (p.4), e a tabela `customers` passa a ser do banco do OS Service.

| Opção | Como fica | Prós e contras |
|---|---|---|
| A. Manter e justificar | A Lambda continua lendo `customers`; um ADR explica que ela pertence ao contexto do OS Service e só lê | Zero trabalho; requisito atendido "com interpretação" |
| **B. Lambda chama a API (recomendada)** | A Lambda faz `GET /internal/customers/by-cpf/{cpf}` no OS Service, numa rota que não sai pelo Kong público | Atende o requisito sem discussão. Só troca o adapter: `PgCustomerRepository` vira `HttpCustomerRepository`, com a mesma interface. Custa uma chamada a mais e depende do OS Service no ar |
| C. Lambda com dados próprios | Tabela mínima (id, CPF, status) atualizada por eventos de cliente | Mais desacoplado, mas mais trabalho e desnecessário para a nota |

### 5.2 Outros acoplamentos que precisam ser cortados [FATO]

- **Chaves estrangeiras entre contextos** no `schema.prisma`: `ServiceOrder` aponta para `Customer`, `Vehicle` e `User`, e `Estimate` aponta para `ServiceOrder`. No Billing e na Execução ficam só os IDs.
- **Disponibilidade do mecânico** em `User.available` (contexto `access-identity`). A Execução precisa da própria lista de mecânicos, montada a partir de eventos ou do JWT (`sub` e `role`).
- **Preços**: `service_catalog.price` e `parts.price` são `Float`, e o orçamento usa `Decimal(10,2)`. Nos eventos entre serviços, usar **centavos (inteiro)**.

### 5.3 Contrato de rede entre os repositórios de infra (feedback do professor) [FATO → SUGESTÃO]

**Como está hoje:**
- O `TechChallenge---Infraestrutura-Kubernetes-com-Terraform` cria a VPC (`module.vpc`) e o EKS. Ele já publica o security group dos nós no SSM (`terraform/discovery.tf`).
- O `tech-challenge-database-infra` **encontra a VPC e as subnets privadas por tags** (`modules/database/network.tf`: `Project`, `ManagedBy`, `Environment` e `kubernetes.io/role/internal-elb`). O comentário explica por que não usaram remote state: o state do repositório de Kubernetes guarda segredos em texto claro e não exporta `vpc_id`.

É exatamente o ponto do professor: o contrato existe, mas está **implícito** (as tags). Se alguém mudar uma tag ou a VPC, o repositório do banco só descobre no `plan`.

**Proposta para a Fase 4**, em que haverá mais bancos (Postgres do OS, Postgres do Billing, NoSQL da Execução) consumindo a mesma rede:
1. **Dono da rede:** o repositório de Kubernetes (ou um repositório `network` separado, se o grupo preferir).
2. Ele **publica no SSM** `/<projeto>/<ambiente>/network/vpc_id` e `/<projeto>/<ambiente>/network/private_subnet_ids`, o mesmo padrão já usado para o security group dos nós. Assim não é preciso expor o state.
3. Os repositórios de banco **leem esses parâmetros** em vez de procurar por tag.
4. O contrato fica num **ADR no `tech-challenge-docs`** ("Contrato de rede"), com a regra: mudar VPC, subnets ou os nomes dos parâmetros exige PR aprovado pelos donos dos dois lados antes do `apply`.

### 5.4 Sonar e observabilidade [FATO]

- **Sonar:** na Fase 3, o SonarQube rodava **localmente** pelo docker compose (`scripts/sonar.sh`) e não estava no CI (`ci.yml`, `deploy.yml` e `seed.yml` não chamam o Sonar). A Fase 4 exige **Sonar no CI** em cada serviço, então isso é trabalho novo. O mais simples é o SonarCloud, que é gratuito para repositório público.
- **Observabilidade:** a Fase 3 usou **New Relic** (`nri-bundle` no cluster, consultas NRQL). Na Fase 4, manter o New Relic e acrescentar **tracing distribuído** entre os serviços e no broker (OpenTelemetry ou o agente do New Relic), que o vídeo precisa mostrar.

### 5.5 Quando as peças reservadas são liberadas (D20) [FATO → SUGESTÃO]

**O que o grupo desenhou na Fase 1** (`Tech Challenge 16SOAT Grupo 8.docx`):
- **Storytelling "Fluxo de Reprovação do Orçamento" (§3.2):** o cliente reprova (8), o atendente faz uma contraproposta (10), o cliente recusa de novo (12), o atendente encerra a OS (15), o status vira CANCELADO e **só então o sistema libera as peças (17)**.
- **Event Storming (§3.1):** "Após a baixa do cancelamento, o sistema deve liberar as peças e insumos" e "O encerramento da OS exige a utilização ou o cancelamento de todos os materiais reservados".
- **Storytelling "Uso de peça em Ordem de Serviço":** a peça é reservada **antes** de o orçamento ser atualizado, e a baixa acontece depois do serviço.

**O que o código da Fase 3 faz:** devolve o estoque já na primeira recusa. Também não existe o status `CANCELED` no enum, nem diferença entre peça **reservada** e peça **baixada** (há só `stock_quantity`).

**Proposta:**
1. A reserva pertence à **OS**, não ao orçamento: tabela `stock_reservations` (`service_order_id`, `material_id`, `quantity`, `status`: `ACTIVE`, `CONSUMED` ou `RELEASED`).
2. Recusa mantém a reserva. A nova proposta ajusta só a diferença de peças.
3. Criar o status **`CANCELED`** na OS. Cancelar a OS libera as reservas `ACTIVE`, na mesma transação (o estoque fica no OS Service, D19).
4. No fim do reparo, as peças usadas viram `CONSUMED` e a sobra é liberada. Nenhuma OS encerra com reserva `ACTIVE`.
5. **Falta decidir:** o prazo para cancelar uma OS com orçamento sem resposta. Sem prazo, a peça fica presa indefinidamente.

Na SAGA coreografada, o cancelamento da OS publica `os.service-order.canceled`, que dispara as compensações dos outros serviços. A liberação das peças continua local no OS Service.

### 5.6 Estoque: agregado separado, no mesmo serviço (D19) [FATO → SUGESTÃO]

**O que o Event Storming da Fase 1 mostra** (quadro do Miro, "Visão geral de todos agregados"):
- Dois agregados: **Ordem de Serviço** e **Estoque de peças e insumos**.
- A política "Reservar peças/insumos no estoque", disparada por "Diagnóstico finalizado", chama o comando "Reserva peças/insumos" do agregado de estoque, que gera "Estoque reservado".
- No quadro "Gestão de peças e insumos", o agregado **Material** tem: material reservado, utilizado, baixado e reserva cancelada; alerta quando o estoque fica **abaixo de 10 unidades**; e material que chega de uma encomenda é **reservado na hora para o cliente** que esperava.

**Proposta:**
1. O estoque fica no OS Service como **módulo próprio** (pacote Go separado), com tabelas próprias (`parts`, `stock_reservations`). A OS não altera o estoque direto: chama o módulo de estoque.
2. A reserva e a OS mudam na **mesma transação local**, sem evento entre serviços. Nenhum outro serviço precisa saber de estoque.
3. Se um dia o estoque virar serviço, o módulo já tem fronteira clara, e a reserva passa a ser um passo da SAGA.
4. Ficam fora dos 3 serviços (estoquista, fornecedor e pedido de compra): o alerta de estoque mínimo vira, no máximo, um log ou uma métrica no New Relic.

### 5.7 Mapa de contexto: da Fase 1 para a Fase 4 [FATO → SUGESTÃO]

**Fase 1 (Miro) [FATO]:** 4 contextos, os mesmos 4 módulos do código da Fase 3.
- **Gestão de Ordem de Serviço** (núcleo) é *Customer* de **Gestão de materiais**, **Gestão de clientes** e **Identidade e acesso**, com uma **ACL** em cada relação.
- Materiais e Clientes são *Conformist* de Identidade e acesso.

**Fase 4:** Billing e Execução **saem de dentro** da Gestão de OS. Os outros 3 contextos continuam no OS Service, como módulos.

```mermaid
flowchart TB
  subgraph OSS["OS Service (Go)"]
    OS[Gestão de OS<br/>núcleo]
    MAT[Gestão de materiais<br/>estoque]
    CLI[Gestão de clientes]
    IAM[Identidade e acesso]
    MAT -->|"U → D · ACL (interface)"| OS
    CLI -->|"U → D · ACL (interface)"| OS
    IAM -->|"U → D · ACL"| OS
  end
  PL{{"Published Language<br/>CloudEvents + JSON Schema<br/>(oficina-contracts / Glue)"}}
  BL[Billing<br/>orçamento + pagamento]
  EX[Execução<br/>diagnóstico + reparo]
  MP[(Mercado Pago)]
  LBD[Lambda<br/>auth por CPF]
  OS <-->|Partnership| PL
  BL <-->|Partnership| PL
  EX <-->|Partnership| PL
  MP -->|"U → D · ACL (adapter MP)"| BL
  CLI -->|"Open Host Service<br/>endpoint interno (D17 = B)"| LBD
```

| Upstream | Downstream | Fase 1 | Fase 4 |
|---|---|---|---|
| Gestão de materiais | Gestão de OS | Customer/Supplier + ACL | Mesmo serviço. A ACL vira uma **interface Go** entre os módulos, e a OS nunca acessa as tabelas de estoque direto |
| Gestão de clientes | Gestão de OS | Customer/Supplier + ACL | Igual à linha de cima |
| Identidade e acesso | Gestão de OS, materiais, clientes | Customer/Supplier + ACL; Conformist | Igual |
| — | OS ↔ Billing ↔ Execução | Não existia: era tudo Gestão de OS | **Partnership + Published Language**: os três combinam os eventos no `oficina-contracts`, e ninguém muda um contrato sozinho |
| Mercado Pago | Billing | — | **ACL**: o adapter traduz centavos ↔ decimal e os status do MP ↔ status do pagamento. O domínio do Billing não conhece o MP |
| Gestão de clientes | Lambda | A Lambda lia o banco direto | **Open Host Service**: endpoint interno do OS Service (D17 = B) |
| Identidade e acesso | Billing, Execução | — | **Conformist**: aceitam o JWT do jeito que ele é emitido |

Esse mapa serve para o trecho 2 do vídeo ("Por que essa divisão") e para o PDF.
