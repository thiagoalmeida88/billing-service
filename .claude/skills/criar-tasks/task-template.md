# Task N.0: [título]

**Spec:** `NNN-<slug>` · **Complexidade:** low | medium | high · **Depende de:** [tasks] · **Requisitos:** [RF-01, RNF-02]

<task>[Uma frase: o que existe ao fim desta task.]</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

[O que existe ao fim desta task e por que importa. 2 a 4 linhas.]

<requirements>

### Business

- [RF-01: comportamento observável que precisa existir ao fim da task]

### Technical

- [Só as referências: "ver TechSpec §3.2 (domínio)". Não copiar a TechSpec.]

</requirements>

## Subtarefas

- [ ] N.1 [...]
- [ ] N.2 [...]

<critical>

- [O que esta task NÃO pode fazer ou alterar: escopo de outra task, dependência fora da TechSpec, código gerado, ...]
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] [Resultado verificável, ligado a um requisito]
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/NN.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | [...] | RF-01 |
| Integração | [...] | RF-02 |

## Arquivos

- **Criar:** [...]
- **Alterar:** [...]

<notes>

## Notas da execução

[Preenchido por `/executar-task`: decisões tomadas, desvios da TechSpec e por quê, migrações que precisam de revisão humana.]

</notes>
