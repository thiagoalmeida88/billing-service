# TechSpec: Fundação do Billing Service

**Spec:** `001-fundacao-billing` · **PRD:** [prd.md](prd.md) · **Status:** aprovada · **Data:** 2026-12-14

<task>Construir a fundação do Billing como um binário Go hexagonal com API gerada do OpenAPI, JWT, readiness, migrações, contêiner e CI.</task>

## 1. Resumo

Um único binário, `billing-api`, com dois modos: `serve` (padrão), que sobe a API, e `migrate up|down`, que aplica ou desfaz as migrações embutidas no binário (RF-07). A API usa `net/http` com o `ServeMux` da biblioteca padrão e handlers gerados pelo oapi-codegen (`std-http-server` + `strict-server`). Uma cadeia de middlewares própria cuida de request ID, log de acesso, recuperação de `panic`, JWT e conversão dos 404/405 do `ServeMux` para `problem+json`.

O JWT (RF-03) segue o que a Fase 3 emite, conferido no código da Lambda e da aplicação, o que responde às perguntas em aberto do PRD: **HS256**, segredo compartilhado (`JWT_SECRET`, ≥ 32 caracteres) e dois emissores, `techchallenge-auth-lambda` (clientes, `type: "customer"`) e `techchallenge-app` (funcionários, claim `role`). O pool do pgx não conecta na criação, então o processo sobe sem banco (RF-01, RF-02). O sqlc fica para a 002.

<requirements>

**Business:** RF-01 a RF-10 e RNF-01 a RNF-07 do PRD; o mapeamento fica na coluna "Requisitos" de §2.1 e §5.

**Technical:** as seções 2 a 9.

## 2. Arquitetura

### 2.1 Componentes

| Componente | Camada | Novo/alterado | Responsabilidade | Requisitos |
|---|---|---|---|---|
| `cmd/billing-api/main.go` | cmd | novo | Chama `bootstrap.Run(ctx, os.Args[1:])` e converte o erro em código de saída | RF-05 |
| `bootstrap.Run` | bootstrap | novo | Escolhe o modo (`serve`/`migrate`), monta as dependências por construtor e trata o `signal.NotifyContext` | RF-07, RF-08 |
| `config.Load` | platform | novo | Lê as variáveis com `caarlos0/env` e valida o tamanho do segredo e a lista de emissores. `LoadDatabaseURL` lê só o que o `migrate` usa | RF-05, RF-07 |
| `logger.New` | platform | novo | `slog.NewJSONHandler(os.Stdout)` com o nível configurável | RF-06 |
| `database.NewPool` | platform | novo | `pgxpool.New`, sem conectar na hora | RF-01, RF-02 |
| `database.Migrator` | platform | novo | golang-migrate com fonte `iofs` e driver `pgx5` | RF-07 |
| `httpserver.Run` | platform | novo | `http.Server` com timeouts, `ListenAndServe` e `Shutdown` com prazo | RF-08 |
| `db.Migrations` (`db/embed.go`) | assets | novo | `//go:embed migrations/*.sql`, injetado pelo bootstrap | RF-07 |
| `port.ReadinessChecker`, `port.HealthProbe` | port | novo | Portas de entrada e de saída da prontidão | RF-02 |
| `service.Readiness` | service | novo | Roda as sondas com prazo e junta os erros | RF-02 |
| `postgres.Pinger` | adapter/secondary | novo | `pool.Ping(ctx)` | RF-02 |
| `httpapi.Server` | adapter/primary | novo | Implementa `StrictServerInterface` (`GetHealth`, `GetReady`) | RF-01, RF-02 |
| `httpapi` middlewares | adapter/primary | novo | `RequestID`, `AccessLog`, `Recover`, `Authenticate`, `ProblemFallback` | RF-03, RF-04, RF-06 |
| `httpapi/api.gen.go` | adapter/primary | novo (gerado) | Tipos, rotas e servidor strict | RNF-07 |

### 2.2 Fluxo

```mermaid
sequenceDiagram
  participant K as Kubernetes/Kong
  participant MW as Middlewares (RequestID→AccessLog→Recover→Authenticate→ProblemFallback)
  participant H as httpapi.Server
  participant S as service.Readiness
  participant P as postgres.Pinger
  K->>MW: GET /v1/ready
  MW->>H: rota pública, sem JWT
  H->>S: Ready(ctx) [port.ReadinessChecker]
  S->>P: Check(ctx) com prazo [port.HealthProbe]
  P-->>S: erro ou nil
  S-->>H: erro ou nil
  H-->>K: 200 {"status":"ok"} ou 503 problem+json
```

Ordem dos middlewares, do mais externo para o mais interno. O `Authenticate` fica **antes** do `ServeMux` para que rotas inexistentes também deem 401 (RF-03). A lista de rotas públicas é por caminho, sem olhar o método: `/v1/health` e `/v1/ready`. Por isso `DELETE /v1/health` chega ao mux e recebe 405 (RF-04).

## 3. Design

### 3.1 Portas

```go
// internal/port/incoming.go
type ReadinessChecker interface {
	Ready(ctx context.Context) error // nil = pronto
}

// ProbeError traz o nome da sonda separado do erro, para o campo "probe" do log.
type ProbeError struct {
	Probe string
	Err   error
}

// internal/port/outgoing.go
type HealthProbe interface {
	Name() string                    // "postgres", usado só no log
	Check(ctx context.Context) error
}
```

```go
// internal/service/readiness.go
func NewReadiness(timeout time.Duration, probes ...port.HealthProbe) *Readiness
```

A identidade autenticada fica no adapter HTTP. Quando uma spec de negócio precisar dela, o handler passa os dados ao caso de uso como parâmetro:

```go
// internal/adapter/primary/httpapi/auth.go
type Identity struct {
	Subject string
	Kind    IdentityKind // KindCustomer | KindEmployee
	Role    string       // vazio para cliente
}
func IdentityFrom(ctx context.Context) (Identity, bool)
```

### 3.2 Domínio

Não há domínio nesta spec. `internal/domain` nasce na 002.

### 3.3 Modelo de dados

Migração `000001_init` (`up` e `down`), com o corpo `SELECT 1;` e um comentário explicando o motivo: ela só inicia o versionamento (tabela `schema_migrations`, do golang-migrate). `migrate down` desfaz **uma** versão (`Steps(-1)`). `ErrNoChange` não é erro, nem `migrate down` sem versão aplicada. A conexão é aberta com a mesma leitura da `DATABASE_URL` que a API usa e entregue pronta ao golang-migrate.

### 3.4 Contratos

**REST** (`api/openapi.yaml`, OpenAPI 3.0.3):

| Rota | Segurança | Respostas |
|---|---|---|
| `GET /v1/health` | `security: []` | 200 `{"status":"ok"}` |
| `GET /v1/ready` | `security: []` | 200 `{"status":"ok"}` · 503 `Problem` |

- `components.securitySchemes.bearerAuth` (HTTP bearer, JWT) é declarado como segurança **global**, para documentar o Swagger. Quem aplica é o middleware, e não um validador gerado a partir do contrato.
- Schema `Problem`: `type`, `title`, `status`, `detail?`, `instance`. Respostas reutilizáveis `Unauthorized` (401), `NotFound` (404), `MethodNotAllowed` (405) e `InternalError` (500), todas com exemplo.
- Configuração do gerador em `api/oapi-codegen.yaml`: `package: httpapi`, `generate: {std-http-server: true, strict-server: true, models: true}`, saída `internal/adapter/primary/httpapi/api.gen.go`.

**Eventos:** nenhum.

**Variáveis de ambiente** (RF-05). A tabela vale para o modo `serve`; o `migrate` lê só a `DATABASE_URL`, para quem roda a migração não precisar receber o segredo do JWT.

| Variável | Obrigatória | Padrão | Observação |
|---|---|---|---|
| `DATABASE_URL` | sim | — | Segredo; nunca aparece em log. Na forma de URL, `@` e `/` na senha precisam ser codificados (`%40`, `%2F`); sem isso, é recusada. Sem senha na URL, o pgx usa a `PGPASSWORD`, como faz o `compose.yaml` |
| `JWT_SECRET` | sim | — | ≥ 32 caracteres, como na Lambda; nunca aparece em log |
| `JWT_ISSUERS` | não | `techchallenge-auth-lambda,techchallenge-app` | Lista separada por vírgula |
| `HTTP_ADDR` | não | `:8080` | |
| `LOG_LEVEL` | não | `info` | `debug`, `info`, `warn`, `error` |
| `READINESS_TIMEOUT` | não | `500ms` | Abaixo do `timeoutSeconds: 1` padrão da probe |
| `SHUTDOWN_TIMEOUT` | não | `20s` | RNF-06: abaixo de 25 s |

### 3.5 Erros

| Situação | Resposta |
|---|---|
| Sem `Authorization`, ou sem o prefixo `Bearer` | 401 + `WWW-Authenticate: Bearer realm="billing-service"` |
| Assinatura inválida, `alg` ≠ HS256, sem `exp`, expirado, `iss` fora da lista, sem `sub`, ou sem `type: customer` nem `role` | 401 + `WWW-Authenticate: Bearer realm="billing-service", error="invalid_token"` |
| Rota inexistente (token válido) | 404 problem+json |
| Método não permitido | 405 problem+json, com o cabeçalho `Allow` do mux mantido |
| Corpo ou parâmetro inválido (`RequestErrorHandlerFunc`) | 400 problem+json |
| Erro do handler (`ResponseErrorHandlerFunc`) ou `panic` (`Recover`) | 500 problem+json genérico; o erro vai para o log com `request_id` |
| `ReadinessChecker` com erro | 503 problem+json, sem a mensagem interna |
| Configuração inválida | Saída ≠ 0, com a mensagem citando a variável |

O `ProblemFallback` envolve o `ServeMux` com um `ResponseWriter` que intercepta `WriteHeader(404|405)` quando o `Content-Type` ainda não é `application/problem+json`, ou seja, quando quem escreveu foi o mux e não um handler nosso. Nesse caso, ele troca o corpo em texto pelo problem+json.

## 4. Integrações externas

**PostgreSQL.** O pool é criado sem conexão. O `Ping` da prontidão respeita o `READINESS_TIMEOUT`. Não há retry: a probe repete sozinha. No `Shutdown`, o pool fecha depois do servidor HTTP, dentro do `SHUTDOWN_TIMEOUT`: um décimo do prazo fica reservado para ele.

**JWT.** O parse usa `jwt.ParseWithClaims` com `WithValidMethods([]string{"HS256"})`, `WithExpirationRequired()` e `WithLeeway(30*time.Second)`. O `iss` é conferido contra `JWT_ISSUERS` depois do parse, porque o `WithIssuer` aceita um emissor só. O `Kind` é cliente se `type == "customer"`, e funcionário se houver `role`. Token sem `sub`, ou que não seja nem um nem outro, é recusado com 401, para que um token incompleto não vire funcionário por omissão. As claims **nunca** vão para o log, porque o token de funcionário traz `email`.

## 5. Testes

| Nível | O que cobre | Requisitos |
|---|---|---|
| Unitário | `httpapi.Server` (health; ready 200/503 com fake) e `service.Readiness` (ok, erro, prazo estourado) | RF-01, RF-02 |
| Unitário | `Authenticate`: sem token, sem `Bearer`, expirado, outra chave, `alg` HS512/`none`, sem `exp`, emissor desconhecido, cliente e funcionário válidos, rota pública | RF-03 |
| Unitário | `ProblemFallback` e handlers de erro: 404, 405 com `Allow`, 400, 500 e `panic` | RF-04 |
| Unitário | `config.Load`: ausente, segredo curto, duração inválida, mensagem sem o segredo | RF-05 |
| Unitário | `RequestID`/`AccessLog` com log num `bytes.Buffer`: ID ecoado, ID inválido trocado, campos, sem `Authorization` | RF-06 |
| Unitário | `httpserver.Run`: requisição em andamento termina após o cancelamento, dentro do prazo | RF-08, RNF-06 |
| Integração (`-tags integration`) | `Migrator` up/down; `Pinger` com o contêiner de pé e parado; `/v1/health` sem banco | RF-01, RF-02, RF-07 |
| CI (smoke) | `docker compose up`, `migrate up`, `/v1/ready` = 200; imagem < 50 MB | RF-09, RNF-05 |

Dublês feitos à mão: `fakeReadinessChecker`, `fakeHealthProbe`. Os tokens de teste são assinados no próprio teste, com chave e relógio fixos (`WithTimeFunc`).

## 6. Observabilidade

- **Logs** (`slog`, JSON, stdout): uma linha `http_request` por requisição (`info`, ou `error` em 5xx) com `request_id`, `method`, `route` (o `r.Pattern` do mux; vazio no 404), `status` e `duration_ms`. Também `starting`, `shutting_down`, `stopped` e, em `warn`, a falha de prontidão com `probe`. Nunca registra cabeçalhos, corpo, claims ou segredos.
- **`X-Request-Id`**: aceito se tiver até 128 caracteres de `[A-Za-z0-9._-]`; senão, é gerado um UUID v7. Isso evita injeção no log.
- **Tracing e métricas:** fora do escopo.

## 7. Sequência de implementação

1. Módulo, `Makefile`, `.golangci.yml` com `depguard`, `config`, `logger`, `main` e `bootstrap` mínimos. É o que permite o `make check` desde o primeiro commit.
2. Contrato OpenAPI, geração, `httpapi.Server` com `health`, problem+json e `ProblemFallback`.
3. `RequestID`, `AccessLog` e `Recover`.
4. `Authenticate`.
5. Pool, `Pinger`, `service.Readiness` e `ready`.
6. Migrações embutidas e o subcomando `migrate`.
7. `httpserver.Run` com graceful shutdown.
8. `Dockerfile` e `compose.yaml`.
9. CI com SonarCloud.

## 8. Dependências

| Biblioteca ou ferramenta | Versão | Licença | Por quê |
|---|---|---|---|
| `github.com/oapi-codegen/oapi-codegen/v2` (diretiva `tool`) | v2.9.0 | Apache-2.0 | OpenAPI primeiro (regra do projeto) |
| `github.com/oapi-codegen/runtime` | v1.10.0 | Apache-2.0 | Obrigatório: o código gerado importa `runtime.JSONMarshalWrite` (conferido gerando o código) |
| `github.com/jackc/pgx/v5` | v5.13.0 | MIT | Driver e pool do Postgres (regra do projeto) |
| `github.com/golang-migrate/migrate/v4` | v4.20.1 | MIT | Migrações (regra do projeto); fonte `iofs` e driver `pgx5`. Só acrescenta `x/sync`, `x/text` e `jackc/pgerrcode` ao binário |
| `github.com/golang-jwt/jwt/v5` | v5.4.0 | MIT | Validação de JWT; restringe o algoritmo e exige `exp`. Sem dependências transitivas |
| `github.com/caarlos0/env/v11` | v11.4.2 | MIT | Configuração por variáveis, com `required` e tipos; compensa com as variáveis de MP, SQS e OTel das próximas specs |
| `github.com/stretchr/testify` | v1.12.1 | MIT | Asserções (regra de testes) |
| `github.com/testcontainers/testcontainers-go` + `modules/postgres` | v0.45.0 | MIT | Postgres real nos testes de integração |
| `golang.org/x/vuln` (`govulncheck`, diretiva `tool`) | v1.11.0 | BSD-3-Clause | Varredura de vulnerabilidades no `make check` |
| `golangci-lint` (binário, não vai no `go.mod`) | v2.16.0 | GPL-3.0 (ferramenta, não é linkada) | Lint e `depguard`; instalado pelo script oficial no CI |
| Imagens `golang:1.27.5`, `gcr.io/distroless/static-debian13:nonroot`, `postgres:17-alpine` | — | BSD / Apache-2.0 / PostgreSQL | Build, execução e banco local |
| Actions `checkout` v7, `setup-go` v7, `SonarSource/sonarqube-scan-action` v8 | v7.0.1 / v7.1.0 / v8.5.1 | MIT / MIT / LGPL-3.0 | CI; fixadas por SHA no workflow |
| Actions `upload-artifact` v7, `download-artifact` v8 | v7.0.2 / v8.0.2 | MIT / MIT | Levam o `coverage.out` do job `check` para o `sonar`, sem repetir os testes; fixadas por SHA |

As versões das bibliotecas foram conferidas no proxy de módulos do Go em 14/12/2026; as das actions, nas tags do GitHub, em 17/12/2026; e as assinaturas usadas acima, no `go doc` de cada versão.

## 9. Arquivos

- **Criados:** `go.mod`, `Makefile`, `.golangci.yml`, `sonar-project.properties`, `Dockerfile`, `.dockerignore`, `compose.yaml`, `.github/workflows/ci.yml`, `api/{openapi,oapi-codegen}.yaml`, `db/embed.go`, `db/migrations/000001_init.*.sql`, os pacotes Go da §2.1 e os respectivos `_test.go`.
- **Alterados:** `.gitignore` (`coverage.out`, `.env`, binários), `.claude/rules/api.md` (glob `httpapi`), `.claude/rules/arquitetura.md` (o domínio usa o `uuid` da biblioteca padrão, não o `google/uuid`), `CLAUDE.md` (`make seed` e sqlc passam para a 002; nova linha `make migrate-up`/`migrate-down`), `README.md` (como rodar e evidência de cobertura).

</requirements>

<critical>

## 10. Restrições

- Nenhuma dependência fora da §8; dependência nova exige atualizar esta TechSpec antes.
- Nenhum arquivo fora da §9 sem registrar o motivo nas notas da task.
- Não editar `api.gen.go` à mão: mudar `api/openapi.yaml` e rodar `make generate`.
- Não criar `internal/domain`, tabelas de negócio, sqlc nem o `make seed` (spec 002).
- Não registrar cabeçalhos, corpo, claims do JWT, `DATABASE_URL` ou `JWT_SECRET` em log.
- Não aplicar migrações ao subir a API; só pelo subcomando `migrate`.

## 11. Conformidade com as regras

| Regra (`.claude/rules/`) | Como é atendida |
|---|---|
| `projeto.md`: OpenAPI primeiro, DI por construtor, segredos por variável, dependência justificada | §3.4, §2.1, §3.4 (variáveis) e §8 |
| `arquitetura.md`: camadas e portas sem tipos de biblioteca | §2.1; as portas usam só `context`; `depguard` com uma regra por camada em `.golangci.yml` |
| `api.md`: `/v1`, problem+json, `health` sem banco, `ready` com dependências, exemplos | §3.4 e §3.5 |
| `banco.md`: migração com `down`, pgx v5 | §3.3. Lock otimista e sqlc não se aplicam (não há agregado) |
| `dominio.md` | Não se aplica: não há domínio nesta spec |
| `go.md`: `context` primeiro, sem estado global, sem `init()`, slog sem segredos | Toda a configuração passa por construtor; §6 |
| `testes.md`: tabela, testes que citam os RFs, fakes à mão, integração com tag, sem `time.Sleep` | §5; o teste de shutdown espera por canal com prazo |
| **Desvio:** o glob de `api.md` aponta para `internal/adapter/primary/http/**` | O glob passa a ser `internal/adapter/primary/httpapi/**` |

</critical>

<notes>

## 12. Decisões e alternativas

| Decisão | Alternativa rejeitada | Motivo |
|---|---|---|
| Subcomando `migrate` no binário | Migrar ao subir; CLI do golang-migrate | Réplicas disputariam a migração; o CLI exige build tags e não roda no distroless |
| JWT validado em middleware antes do mux | Validação pelo `securitySchemes` com `nethttp-middleware` | O validador só age em rota existente, e o RF-03 exige 401 também em rota inexistente |
| `ProblemFallback` sobre o `ServeMux` | Trocar por chi (`NotFound`/`MethodNotAllowed`) | A regra do projeto fixa `net/http`; o wrapper tem poucas linhas |
| Pacote `httpapi` (pasta `adapter/primary/httpapi`) | Pasta `http` com pacote `http` | Evita o conflito com `net/http` dentro do pacote |
| Pacote `uuid` da biblioteca padrão (Go 1.27, `uuid.NewV7()`) | `github.com/google/uuid` | Já existe na biblioteca padrão. Se o pgx aceita esse tipo direto, confere-se na 002 |
| `golang-jwt/jwt` | HS256 à mão com `crypto/hmac` | É código de segurança (confusão de algoritmo, `alg: none`, `exp`); a biblioteca não traz dependências |
| Uma rodada com `-tags integration` gera a cobertura | Mesclar perfis separados | Um único `coverage.out` para o limite e o SonarCloud |

## 13. Riscos

| Risco | Mitigação |
|---|---|
| A Fase 4 muda o emissor ou o segredo do JWT de funcionário (o login sai do monolito) | `JWT_ISSUERS` e `JWT_SECRET` configuráveis; avisar o grupo no PR |
| HS256 obriga o Billing a ter o segredo que **assina** tokens | Segredo só por Secret/SSM; registrar o RS256 como melhoria para o grupo |
| No deploy, o Kubernetes ainda manda tráfego por alguns instantes depois do SIGTERM | O prazo de 20 s cobre a maior parte; um `preStop` entra na spec de entrega |
| O Billing não consulta o cadastro de usuários: quem for removido mantém o acesso até o token expirar (1 h nos tokens da Fase 3) | Aceito, para não acoplar o Billing a outro serviço |
| O SonarCloud exige um projeto criado e o `SONAR_TOKEN` | Premissa do PRD; a task do CI começa conferindo isso |

</notes>
