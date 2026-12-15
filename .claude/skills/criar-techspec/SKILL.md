---
name: criar-techspec
description: Cria a TechSpec (o como) de uma funcionalidade do billing-service a partir do PRD aprovado, com arquitetura hexagonal, contratos, modelo de dados e estratégia de testes.
argument-hint: <slug-da-funcionalidade>
disable-model-invocation: true
---

# Criar TechSpec

Funcionalidade: `$ARGUMENTS`. Entrada obrigatória: `specs/NNN-$ARGUMENTS/prd.md`. Se não existir, pare e sugira `/criar-prd`.

A TechSpec diz **como** implementar. **Não repete** os requisitos do PRD: referencia os IDs (RF-01, RNF-02).

## Passos

### 1. Ler (obrigatório)

- O PRD inteiro.
- `CLAUDE.md` e todas as regras em `.claude/rules/`.
- `docs/contexto/` no que tocar o assunto.
- As TechSpecs anteriores em `specs/`, para manter as decisões coerentes.

### 2. Explorar o repositório (obrigatório)

Pacotes, portas e adapters existentes; `api/openapi.yaml`; migrações e consultas; `Makefile`; CI; testes. Liste o que será **criado** e o que será **alterado**.

### 3. Pesquisar

- Para cada biblioteca ou API externa, consulte a **documentação oficial** (pkg.go.dev, site da biblioteca, documentação do Mercado Pago ou da AWS) com WebFetch, na versão que o `go.mod` usa ou vai usar.
- Use as skills de Go do plugin `cc-skills-golang` quando o assunto for padrão da linguagem (erros, testes, banco, concorrência, lint, CI). As regras em `.claude/rules/projeto.md` prevalecem sobre elas.
- **Preferir biblioteca consagrada a escrever do zero.** Para cada dependência nova, registre a versão, a licença e o motivo.

### 4. Perguntar (obrigatório)

Use **AskUserQuestion** para as decisões técnicas que ainda estão abertas, com a opção recomendada primeiro. Por exemplo: fronteira entre agregados, formato de contrato, falhas e timeouts de dependências, idempotência, o que testar em integração. Não pergunte o que já está decidido nas regras ou nas specs anteriores.

<critical>Não escreva a TechSpec antes das respostas.</critical>

### 5. Escrever

- Use **exatamente** o template [template.md](template.md), com as tags XML dele: `<task>` (uma frase só), `<requirements>` (Business e Technical), `<critical>` (restrições e conformidade, obrigatório) e `<notes>` (decisões e riscos). Deixe uma linha em branco depois de abrir e antes de fechar cada tag, senão o Markdown de dentro não é renderizado.
- Interfaces e tipos em Go, com no máximo 20 linhas por exemplo.
- Diga **em qual camada** cada componente fica e confira as regras de dependência (`.claude/rules/arquitetura.md`).
- Seção de conformidade: para cada regra de `.claude/rules/` que se aplica, diga como é atendida. Se houver desvio, justifique.
- No máximo cerca de 2.000 palavras.

### 6. Gravar e responder

Grave em `specs/NNN-<slug>/techspec.md`. Informe o caminho, as decisões principais em até 5 linhas e os riscos. Sugira o próximo passo: `/criar-tasks <slug>`.
