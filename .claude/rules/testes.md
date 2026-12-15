---
paths:
  - "**/*_test.go"
  - "test/**"
---

# Testes

- **Um arquivo de teste por arquivo de código** (`budget.go` → `budget_test.go`).
- **Testes em tabela** com `t.Run(tc.name, ...)`. O nome de cada caso diz o comportamento e, se houver, o requisito: `"RF-03 returns 404 when budget does not exist"`.
- Cada requisito (RF/RNF) da spec tem **pelo menos um teste** que o cita no nome. É o que liga o PRD à evidência.
- `require` para pré-condições (para o teste na hora) e `assert` para as verificações. Criar `assert`/`require` **dentro** do `t.Run`, nunca reaproveitar o do teste pai.
- **Fakes escritos à mão** para as portas, no pacote de teste de quem consome. Sem framework de mock no início.
- Testar **comportamento pela API pública** do pacote, não detalhes internos.
- **Integração:** arquivos com `//go:build integration`, Postgres real via testcontainers-go. Cada teste cria os próprios dados e não depende da ordem.
- Usar `t.Context()` e `t.Parallel()` quando o teste for independente.
- Sem `time.Sleep` para esperar algo: usar o relógio injetado ou esperar a condição com prazo.
- Cobertura mínima de **80%** (código gerado, `cmd/` e `bootstrap/` ficam fora). Cobertura aponta lacunas; não justifica teste sem assert.
