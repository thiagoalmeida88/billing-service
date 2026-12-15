# Regras do projeto

Valem para todo o repositório. Sobrepõem as skills genéricas de Go (`samber/cc-skills-golang`) quando houver conflito.

## Decisões fixas (não perguntar de novo)

- **Arquitetura hexagonal**, sem framework. Camadas e regras de dependência em `.claude/rules/arquitetura.md`.
- **OpenAPI primeiro:** `api/openapi.yaml` é a fonte da verdade, e o código HTTP é gerado pelo oapi-codegen. **Não usar swaggo** nem gerar OpenAPI a partir de comentários.
- **Injeção de dependência por construtor**, montada em `internal/bootstrap/`. Sem container (wire, dig, fx, samber/do).
- **Banco:** PostgreSQL com pgx v5, SQL tipado pelo sqlc e migrações com golang-migrate. Sem ORM.
- **Dinheiro em centavos** (`int64`). Nunca `float`.
- **Sem dados pessoais** em logs, eventos ou na chamada ao Mercado Pago. Só IDs.
- **Qualidade:** cobertura e análise passam pelo SonarCloud. Não configurar Codecov.

## Idioma

- **Código** (identificadores, nomes de pacotes, testes): inglês.
- **Documentação, specs, mensagens de commit e de PR**: português do Brasil.
- **Comentários no código**: português, e só para explicar o **porquê** de algo não óbvio.

## Fluxo

- Implementar só dentro do fluxo SDD (`specs/`), uma task por vez, salvo pedido explícito do usuário.
- **Pronto = `make check` passando + revisão aprovada.** Sem exceção.
- **Nunca fazer `git commit` ou `git push`** sem o usuário pedir.
- Nunca editar código gerado (`*.gen.go`, `internal/adapter/secondary/postgres/sqlcgen/`). Mudar a origem (`api/openapi.yaml`, `db/queries/`) e rodar `make generate`.
- Dependência nova só com justificativa na TechSpec: biblioteca conhecida, mantida e com licença permissiva (MIT, BSD, Apache-2.0).
- Segredos (token do Mercado Pago, segredo do webhook, senha do banco) só por variável de ambiente. Nunca no repositório, nem em exemplo.

## Documentação técnica

Consultar a documentação oficial (pkg.go.dev, documentação da biblioteca, documentação do Mercado Pago) antes de usar uma API de terceiros. Não confiar na memória para assinaturas de função.
