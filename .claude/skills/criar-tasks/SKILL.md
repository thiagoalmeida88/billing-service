---
name: criar-tasks
description: Quebra o PRD e a TechSpec de uma funcionalidade do billing-service em até 10 tasks entregáveis, cada uma com testes, e monta a matriz de rastreio RF → task → teste.
argument-hint: <slug-da-funcionalidade>
disable-model-invocation: true
---

# Criar tasks

Funcionalidade: `$ARGUMENTS`. Entradas obrigatórias: `specs/NNN-$ARGUMENTS/prd.md` e `techspec.md`. Se alguma faltar, pare e diga qual.

<critical>Não implemente nada nesta etapa.</critical>

## Passos

### 1. Analisar

Leia o PRD, a TechSpec e as regras em `.claude/rules/`. Liste os requisitos (RF/RNF) e os componentes.

### 2. Propor a lista (obrigatório, antes de gravar arquivos)

Mostre ao usuário uma tabela com estas colunas: número, título, complexidade (low, medium ou high), dependências, se pode rodar em paralelo e requisitos cobertos. Depois, **pare e espere a aprovação**.

Diretrizes:
- **No máximo 10 tasks.** Numere como `1.0`, `2.0`... e as subtarefas como `1.1`, `1.2`...
- **Cada task é um entregável que funciona sozinho:** ao fim dela, `make check` passa.
- Cada task tem os **próprios testes** (unitários e, se tocar infraestrutura, de integração).
- Dependências antes dos dependentes: domínio → portas → adapters → montagem → infraestrutura de entrega.
- Todo RF e RNF do PRD aparece em pelo menos uma task.
- Leitor: desenvolvedor júnior. Seja explícito.

### 3. Gravar (só depois da aprovação)

- `specs/NNN-<slug>/tasks.md`, seguindo exatamente [tasks-template.md](tasks-template.md), com a **matriz de rastreio**.
- Um arquivo por task: `specs/NNN-<slug>/tasks/NN-<slug-da-task>.md`, seguindo exatamente [task-template.md](task-template.md). O detalhe técnico **referencia a TechSpec** em vez de copiá-la.
- Mantenha as tags XML dos templates: `<task>` (uma frase só), `<requirements>` (Business e Technical), `<critical>` (o que a task NÃO pode fazer, obrigatório) e `<notes>`. Deixe uma linha em branco depois de abrir e antes de fechar cada tag, senão o Markdown de dentro não é renderizado.

### 4. Responder

Liste os arquivos criados e sugira: `/executar-task <slug>`.
