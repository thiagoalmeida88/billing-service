---
name: executar-task
description: Implementa uma única task de uma spec do billing-service, roda make check, passa pela revisão independente do task-reviewer e marca a task como concluída.
argument-hint: <slug-da-funcionalidade> [número-da-task]
disable-model-invocation: true
---

# Executar task

Argumentos: `$ARGUMENTS`, no formato `<slug> [N]`. Sem `N`, use a **primeira task pendente** (`[ ]`) de `specs/NNN-<slug>/tasks.md` cujas dependências estejam concluídas.

<critical>Uma task por execução. Ao terminar, pare.</critical>
<critical>A task só está pronta com `make check` passando e a revisão APROVADA ou APROVADA COM RESSALVAS.</critical>
<critical>Não faça `git commit` nem `git push`.</critical>

## Passos

### 1. Preparar

- Leia o arquivo da task, o PRD, a TechSpec e as regras em `.claude/rules/`.
- Confira se as dependências estão `[x]`. Se não estiverem, pare e diga quais faltam.
- Marque a task como `[~]` em `tasks.md`.

### 2. Resumir antes de codar

Mostre em poucas linhas: o objetivo, os requisitos cobertos, os arquivos que vai criar ou alterar e os riscos. Depois **siga para a implementação** (não precisa esperar aprovação, a menos que algo contradiga a TechSpec).

### 3. Implementar

- Siga a TechSpec. **Se precisar desviar, pare e pergunte** (AskUserQuestion). Não decida sozinho.
- Antes de usar uma API de biblioteca, confira a assinatura na documentação oficial (pkg.go.dev).
- Escreva os testes junto com o código. Cada requisito da task tem um teste que o cita no nome.
- Para mudar a API REST ou o SQL, altere `api/openapi.yaml` ou `db/queries/` e rode `make generate`.
- Sem gambiarra: nada de `//nolint` sem justificativa, teste pulado ou erro ignorado.

### 4. Verificar

Rode `make check`. Se falhar, corrija e rode de novo. Não avance com falha.

### 5. Revisar

- Chame o subagente **`task-reviewer`** (ferramenta Agent) com o slug, o número da task e a lista de arquivos alterados.
- Grave o relatório em `specs/NNN-<slug>/reviews/NN.md`.
- Se vier **REPROVADO**, corrija os itens na ordem de prioridade, rode `make check` e peça nova revisão. Repita até aprovar.

### 6. Fechar

- Marque as subtarefas e a task como `[x]` no arquivo da task e em `tasks.md`, com o link da revisão.
- Preencha na matriz de rastreio os testes que comprovam cada requisito.
- Em "Notas da execução", registre as decisões, os desvios e **as migrações que precisam de revisão humana**.
- Responda com: o que foi feito, o resultado do `make check` (testes e cobertura), o status da revisão e a próxima task.
