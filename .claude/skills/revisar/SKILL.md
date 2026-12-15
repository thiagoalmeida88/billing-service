---
name: revisar
description: Revisão independente e somente leitura das mudanças de uma task ou spec do billing-service contra o PRD, a TechSpec, as tasks e as regras do projeto.
argument-hint: <slug-da-funcionalidade> [número-da-task]
disable-model-invocation: true
context: fork
agent: task-reviewer
---

Revise as mudanças da spec `$ARGUMENTS` (formato `<slug> [N]`).

- Com `N`, revise só a task N. Sem `N`, revise todas as tasks marcadas como concluídas ou em andamento.
- Se o slug vier vazio, use a pasta mais recente em `specs/` e diga no relatório qual escopo foi revisado.

Siga o processo e o formato de relatório definidos no seu papel de `task-reviewer`. Devolva o relatório completo como resposta. Quem chamou grava em `specs/NNN-<slug>/reviews/`.
