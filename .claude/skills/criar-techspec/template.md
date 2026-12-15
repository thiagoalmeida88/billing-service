# TechSpec: [nome da funcionalidade]

**Spec:** `NNN-<slug>` · **PRD:** [prd.md](prd.md) · **Status:** rascunho | aprovada · **Data:** AAAA-MM-DD

<task>[Uma frase: como a funcionalidade será construída.]</task>

## 1. Resumo

[A abordagem e as decisões principais, em 1 a 2 parágrafos.]

<requirements>

**Business:** [os RF e RNF do PRD cobertos; o mapeamento fica na coluna "Requisitos" de §2.1 e §5.]

**Technical:** as seções 2 a 9.

## 2. Arquitetura

### 2.1 Componentes

| Componente | Camada | Novo/alterado | Responsabilidade | Requisitos |
|---|---|---|---|---|
| [ex.: `budget.Budget`] | domain | novo | [...] | RF-01 |

### 2.2 Fluxo

```mermaid
sequenceDiagram
  [chamador ->> adapter primário ->> porta de entrada ->> serviço ->> porta de saída ->> adapter secundário]
```

## 3. Design

### 3.1 Portas

```go
// port/incoming.go e port/outgoing.go (≤ 20 linhas por exemplo)
```

### 3.2 Domínio

[Agregados, value objects, invariantes, transições de estado e erros.]

### 3.3 Modelo de dados

[Tabelas, colunas, restrições e índices. Migração: número e nome.]

### 3.4 Contratos

- **REST** (`api/openapi.yaml`): [método, rota, status e corpo de cada resposta]
- **Eventos** (CloudEvents): [tipo, quem publica ou consome, schema de `data`], se houver

### 3.5 Erros

| Erro do domínio ou da infraestrutura | Resposta (HTTP ou reação ao evento) |
|---|---|
| [ex.: `budget.ErrNotFound`] | [404 problem+json] |

## 4. Integrações externas

[Serviço, autenticação, timeout, retry, idempotência, o que acontece se cair. Omitir se não houver.]

## 5. Testes

| Nível | O que cobre | Requisitos |
|---|---|---|
| Unitário | [...] | RF-01 |
| Integração (`-tags integration`) | [...] | RF-02 |
| BDD (godog) | [quando houver] | [...] |

Dublês: [quais portas terão fakes].

## 6. Observabilidade

- **Logs** (`slog`): [eventos importantes, nível e campos; sem dados pessoais]
- **Tracing** (OpenTelemetry → New Relic): [spans, quando houver]
- **Métricas:** [quando houver]

## 7. Sequência de implementação

1. [Componente, e por que vem primeiro]

## 8. Dependências

| Biblioteca ou ferramenta | Versão | Licença | Por quê |
|---|---|---|---|

## 9. Arquivos

- **Criados:** [...]
- **Alterados:** [...]

</requirements>

<critical>

## 10. Restrições

- [O que a implementação NÃO pode fazer: dependência fora de §8, mudança fora de §9, editar código gerado, ...]

## 11. Conformidade com as regras

| Regra (`.claude/rules/`) | Como é atendida |
|---|---|

</critical>

<notes>

## 12. Decisões e alternativas

| Decisão | Alternativa rejeitada | Motivo |
|---|---|---|

## 13. Riscos

| Risco | Mitigação |
|---|---|

</notes>
