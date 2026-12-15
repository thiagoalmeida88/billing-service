# Tasks: [nome da funcionalidade]

**Spec:** `NNN-<slug>` · [PRD](prd.md) · [TechSpec](techspec.md)

<task>[Uma frase: o que o conjunto de tasks entrega.]</task>

Legenda: `[ ]` pendente · `[~]` em andamento · `[x]` concluída (com `make check` passando e revisão aprovada)

<critical>

- Uma task por vez, na ordem das dependências.
- Uma task só fica `[x]` com `make check` passando e a revisão aprovada.

</critical>

## Tasks

| Status | Task | Complexidade | Depende de | Paralela? | Revisão |
|---|---|---|---|---|---|
| [ ] | [1.0 Título](tasks/01-slug.md) | low | — | — | — |
| [ ] | [2.0 Título](tasks/02-slug.md) | medium | 1.0 | não | — |

<requirements>

## Matriz de rastreio

| Requisito | Task(s) | Teste(s) que comprovam |
|---|---|---|
| RF-01 | 2.0 | `TestX/RF-01 ...` (preenchido ao concluir a task) |
| RNF-01 | 1.0, 7.0 | `make check` · CI |

</requirements>

<notes>

[Observações sobre paralelismo, conflitos esperados e pendências externas. Omitir se não houver.]

</notes>
