# Revisão final: spec 002-orcamento, tasks 1.0 a 7.0

## Primeira rodada (2026-12-24): REPROVADO

- **Escopo:** `main...HEAD` até `f6705c9`, incluindo a correção do BUG-01, que o revisor considerou certa e testada.
- **`make check`:** passou, com 608 testes, cobertura de 97,6%, 0 issues e nenhuma vulnerabilidade.
- **Regras, TechSpec e tasks:** conformes, exceto pelos problemas abaixo.

| # | Severidade | Onde | Problema | Correção |
|---|---|---|---|---|
| 1 | **alta** | `httpapi/devroutes.go` | Com `DEV_ROUTES_ENABLED=false`, `/v1/%64ev/budgets` passava pelo filtro e chegava ao handler (RF-08). O filtro comparava o caminho codificado, e o `ServeMux` o decodifica. Um atendente ou administrador conseguia criar orçamentos e cancelar OS. | Comparação com `r.URL.Path`. `TestDevRoutesDisabledWithEncodedPath` falhava com 201 e 204 antes da correção. |
| 2 | média | `httpapi/server.go` | Corpo sem limite de tamanho, pendência deixada pela spec 001. | Middleware `LimitBody`, de 64 KiB, com 413 no contrato e na TechSpec. Teste: `TestBodyLimit`. |
| 3 | baixa | `api/openapi.yaml`, `techspec.md` §3.2 | Regras da descrição do item fora do contrato. | `minLength`, `maxLength` e a regra na descrição do campo; §3.2 atualizada. |
| 4 | baixa | `bootstrap/run_integration_test.go` | Comentário vencido. | Reescrito com o motivo atual. |
| 5 | baixa | `.obsidian/` | Pasta de editor não rastreada. | Sem mudança: decisão do usuário. |

A migração `000002` não teve problemas apontados, mas continua pendente de revisão humana antes do merge.

## Segunda rodada (2026-12-24): APROVADO COM RESSALVAS

- **Escopo:** as correções da primeira rodada, sobre `f6705c9`.
- **`make check`:** passou, com cobertura de 97,6%, 0 issues e nenhuma vulnerabilidade.
- **Rotas de desenvolvimento desligadas:** o revisor não encontrou contorno. Conferiu codificação simples e dupla, barra codificada, barra dupla, `.` e `..`, `CONNECT` e `RawPath` inválido no `net/http` do Go 1.27.5.
- **`LimitBody`:** posição certa na cadeia; 400, 401, logs e panics sem regressão.

As cinco ressalvas, de severidade baixa, foram corrigidas depois da revisão, sem nova rodada:

| # | Problema | Correção |
|---|---|---|
| 1 | O 413 só vale se a leitura chegar ao limite: o que vem depois do JSON é ignorado. | Contrato e TechSpec dizem isso; caso novo em `TestBodyLimit`. |
| 2 | O `LimitBody` reimplementava o `http.MaxBytesHandler`. | Usa a função da biblioteca padrão. |
| 3 | Faltavam casos de codificação dupla, barra dupla, `..` e `CONNECT`. | Acrescentados a `TestDevRoutesDisabledWithEncodedPath`. |
| 4 | Linha de comentário longa em `problem.go`. | Quebrada. |
| 5 | `problem.go` fora da lista de arquivos da TechSpec. | Incluído. |
