# Task 1.0: Base do módulo e qualidade

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** — · **Requisitos:** RF-05, RNF-01, RNF-02, RNF-03, RNF-04

<task>O módulo Go, o `make check` completo e a leitura validada da configuração existem.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, o módulo Go existe, `make check` roda toda a verificação de qualidade e o binário `billing-api` lê e valida a configuração: sem uma variável obrigatória, ele encerra com erro. É a base que todas as outras tasks usam para provar que estão prontas.

<requirements>

### Business

- RF-05: sem uma variável obrigatória, ou com valor inválido, o binário não sobe e a mensagem cita a variável.
- RNF-04: a mensagem de erro nunca mostra o valor dos segredos.
- RNF-01, RNF-02, RNF-03: `make check` roda toda a verificação, exige cobertura ≥ 80% e o lint barra import proibido entre camadas.

### Technical

- Variáveis e padrões: TechSpec §3.4.
- Camadas e o que cada uma pode importar: TechSpec §2.1 e `.claude/rules/arquitetura.md`.
- Versões das dependências: TechSpec §8. O `golangci-lint` é o binário v2.16.0, fora do `go.mod`.
- Como a cobertura é medida (uma rodada com `-tags integration`): TechSpec §12.

</requirements>

## Subtarefas

- [ ] 1.1 `go mod init github.com/thiagoalmeida88/billing-service` com `go 1.27.5`. Adicionar `govulncheck` pela diretiva `tool` (`go get -tool golang.org/x/vuln/cmd/govulncheck@v1.11.0`).
- [ ] 1.2 `Makefile` com os alvos `fmt-check` (`gofmt -l` vazio), `vet`, `lint`, `test` (unitários, `-race`), `test-integration` (`-tags integration`, `-race`, gera `coverage.out`), `cover` (falha abaixo de 80%), `vuln` (`go tool govulncheck ./...`) e `check`, que roda todos em sequência. Ainda não há testes de integração, e o alvo precisa passar assim mesmo.
- [ ] 1.3 A cobertura ignora `*.gen.go`, `cmd/` e `internal/bootstrap/` (TechSpec §12, RNF-02). Filtrar o `coverage.out` antes de calcular o total.
- [ ] 1.4 `.golangci.yml` (formato v2) com `depguard`, uma regra por camada, conforme `.claude/rules/arquitetura.md`. As regras já valem para pastas que ainda não existem. Incluir `gosec`, `errcheck`, `govet`, `staticcheck`, `revive` e `errorlint`.
- [ ] 1.5 `internal/platform/config`: struct com as variáveis da TechSpec §3.4, lidas com `caarlos0/env/v11`. Validar `JWT_SECRET` (≥ 32 caracteres), `JWT_ISSUERS` (pelo menos um) e `LOG_LEVEL`. A mensagem de erro cita a variável e **nunca** o valor dos segredos.
- [ ] 1.6 `internal/platform/logger`: `New(level)`, que devolve um `*slog.Logger` com `slog.NewJSONHandler` (recebe um `io.Writer` para ser testável).
- [ ] 1.7 `cmd/billing-api/main.go` só chama `bootstrap.Run(ctx, os.Args[1:])` e sai com código 1 em caso de erro. Nesta task, o `bootstrap.Run` carrega a config, cria o logger, registra `starting` e retorna `nil`.
- [ ] 1.8 `.gitignore`: acrescentar `coverage.out`, `.env`, `bin/`.

<critical>

- Não criar servidor HTTP, rotas nem conexão com o banco (tasks 2.0, 3.0 e 6.0).
- Não pôr o golangci-lint no `go.mod`: ele é um binário à parte (TechSpec §8).
- Não baixar o limite de cobertura nem afrouxar o `depguard` para o lint passar.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] Sem `DATABASE_URL`, `go run ./cmd/billing-api` sai com código ≠ 0 e a mensagem cita `DATABASE_URL` (RF-05)
- [ ] Com `JWT_SECRET` curto, a mensagem cita `JWT_SECRET` e não mostra o valor (RF-05, RNF-04)
- [ ] Um import proibido, como `internal/platform` dentro de `internal/service`, faz o `make lint` falhar. Testar e desfazer (RNF-03)
- [ ] `make cover` falha se a cobertura ficar abaixo de 80% (RNF-02)
- [ ] `make check` passa (RNF-01)
- [ ] Revisão aprovada (`reviews/01.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `config.Load`: todas as variáveis válidas; padrões aplicados | RF-05 |
| Unitário | `config.Load`: `DATABASE_URL` ausente; `JWT_SECRET` ausente | RF-05 |
| Unitário | `config.Load`: `JWT_SECRET` com 31 caracteres; a mensagem não contém o valor | RF-05, RNF-04 |
| Unitário | `config.Load`: `READINESS_TIMEOUT` inválido; `LOG_LEVEL` inválido; `JWT_ISSUERS` vazio | RF-05 |
| Unitário | `logger.New`: escreve JSON no nível pedido e omite o que está abaixo dele | RF-06 (base) |

Usar `t.Setenv` nos testes de configuração. Testes que usam `t.Setenv` não podem chamar `t.Parallel()`.

## Arquivos

- **Criar:** `go.mod`, `go.sum`, `Makefile`, `.golangci.yml`, `cmd/billing-api/main.go`, `internal/bootstrap/run.go`, `internal/platform/config/config.go` e `config_test.go`, `internal/platform/logger/logger.go` e `logger_test.go`
- **Alterar:** `.gitignore`

<notes>

## Notas da execução

</notes>
