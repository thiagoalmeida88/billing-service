---
paths:
  - "db/**"
  - "sqlc.yaml"
  - "internal/adapter/secondary/postgres/**"
---

# Banco de dados

- **Migrações** em `db/migrations/` (golang-migrate, arquivos `NNNNNN_nome.up.sql` e `.down.sql`). Toda migração tem o `down`.
- **Migração é revisada por uma pessoa antes do merge.** O agente pode propor o SQL, mas deve destacar a migração no resumo da task.
- Nunca alterar uma migração que já foi para a `main`. Corrigir com uma migração nova.
- **Todo SQL fica em `db/queries/`** e passa pelo sqlc. Nada de SQL montado com concatenação de strings.
- Dinheiro em `bigint` (centavos); datas em `timestamptz`; IDs em `uuid`.
- Restrições no banco também (`NOT NULL`, `CHECK`, `UNIQUE`, `FOREIGN KEY`), além da validação no domínio.
- **Lock otimista** com a coluna `version` nas atualizações de agregado (`WHERE id = $1 AND version = $2`). Zero linhas afetadas vira erro de conflito.
- Transação explícita (`pgx.BeginTxFunc` ou equivalente) quando a operação grava em mais de uma tabela. A outbox, quando existir, entra **na mesma transação**.
- O repositório devolve **erros do domínio** (`budget.ErrNotFound`), nunca `pgx.ErrNoRows`.
