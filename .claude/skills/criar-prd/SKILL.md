---
name: criar-prd
description: Cria o PRD (o quê e por quê) de uma funcionalidade do billing-service, com requisitos numerados e critérios de aceite em Dado/Quando/Então.
argument-hint: <slug-da-funcionalidade>
disable-model-invocation: true
---

# Criar PRD

Funcionalidade: `$ARGUMENTS` (slug em kebab-case; se vier vazio, pergunte qual é).

O PRD diz **o quê** e **por quê**. O **como** fica na TechSpec. Leitor: um desenvolvedor júnior do grupo e o professor da FIAP.

## Passos

### 1. Ler o contexto (obrigatório, antes de perguntar)

- `CLAUDE.md`, `docs/contexto/README.md` e os arquivos de `docs/contexto/` que tocam o assunto.
- As specs anteriores em `specs/*/prd.md`, para não repetir nem contradizer.
- O código existente, se houver, só para entender o estado atual.

### 2. Perguntar (obrigatório)

Use a ferramenta **AskUserQuestion**, com até 4 perguntas por vez e as opções recomendadas primeiro. **Não pergunte o que `docs/contexto/` já decidiu.**

Cubra, se ainda não estiver claro:
- o problema e o resultado esperado;
- quem usa (cliente, atendente, OS Service, Execução, Mercado Pago);
- as entradas, as saídas e as regras de negócio;
- o que fica **fora** do escopo;
- os requisitos do enunciado da Fase 4 que esta funcionalidade atende.

<critical>Não escreva o PRD antes das respostas.</critical>

### 3. Escrever

- Use **exatamente** o template [template.md](template.md), com as tags XML dele: `<task>` (uma frase só), `<requirements>` (Business e Technical), `<critical>` (fora do escopo e restrições, obrigatório) e `<notes>`. Deixe uma linha em branco depois de abrir e antes de fechar cada tag, senão o Markdown de dentro não é renderizado.
- Requisitos funcionais **RF-01, RF-02...** e não funcionais **RNF-01...**, cada um verificável.
- Cada RF tem pelo menos um **critério de aceite em Dado/Quando/Então**. Eles viram, mais tarde, testes e cenários BDD (godog).
- Sem detalhe de implementação: nada de nome de tabela, biblioteca ou pacote.
- No máximo 1.500 palavras.

### 4. Gravar

- Pasta: `specs/NNN-<slug>/`, em que `NNN` é o próximo número livre em `specs/` (001, 002, ...). Se já existir uma pasta com o mesmo slug, use-a.
- Arquivo: `specs/NNN-<slug>/prd.md`.

### 5. Responder

Informe o caminho do arquivo e um resumo de no máximo 5 linhas: quantos RFs e RNFs e o que ficou fora do escopo. Sugira o próximo passo: `/criar-techspec <slug>`.
