# QA: Fundação do Billing Service

**Spec:** `001-fundacao-billing` · **Data:** 2026-12-17 · **Veredito:** APROVADO
**Ambiente:** docker compose local, em um projeto separado (`billing-qa`, porta 18080) · **Commit/estado:** `4855860` (o código é o mesmo da `main`, `3166e90`)

## Resumo

- Requisitos verificados: 17 (10 RF e 7 RNF) · passaram: 17 · falharam: 0
- Bugs: 0

Um cenário não dá para provocar pela API: o erro 500 (RF-04), porque nenhuma rota atual falha de forma inesperada. Ele foi conferido pelos testes automatizados.

## Requisitos

| ID | Cenário (Dado/Quando/Então) | Resultado | Evidência |
|---|---|---|---|
| RF-01 | Banco parado → `GET /v1/health` sem token = 200 | PASSOU | E1 |
| RF-02 | Banco acessível → `GET /v1/ready` = 200 | PASSOU | E1 |
| RF-02 | Banco parado → 503 em problem+json, sem a mensagem interna; volta a 200 sem reiniciar a API | PASSOU | E1 |
| RF-03 | Sem token → 401 em problem+json, com `WWW-Authenticate: Bearer` | PASSOU | E2 |
| RF-03 | Token expirado, de outra chave ou malformado (9 casos) → 401 | PASSOU | E2 |
| RF-03 | Token válido (cliente e funcionário) em rota inexistente → 404 em problem+json | PASSOU | E2 |
| RF-04 | `DELETE /v1/health` → 405 em problem+json, com `Allow` | PASSOU | E3 |
| RF-04 | Falha inesperada → 500 genérico, com o erro só no log | PASSOU | E3 (teste automatizado) |
| RF-05 | Variável ausente ou inválida → saída 1, com o nome da variável e sem segredos | PASSOU | E4 |
| RF-06 | `X-Request-Id: abc-123` volta na resposta e aparece no log, com método, rota, status e duração | PASSOU | E5 |
| RF-07 | Banco vazio → aplicar e desfazer sem erro, e a versão muda | PASSOU | E6 |
| RF-08 | SIGTERM com requisição em andamento → ela termina com 200 e o processo sai com 0 | PASSOU | E7 |
| RF-09 | Um comando sobe o ambiente → `GET /v1/ready` = 200 | PASSOU | E1 |
| RF-10 | PR com cobertura abaixo de 80% → o check falha e o merge é bloqueado | PASSOU | E8 |

## Não funcionais

| ID | Verificação | Resultado | Evidência |
|---|---|---|---|
| RNF-01 | `make check`, sem cache de testes, e o mesmo alvo no CI | PASSOU | Saída 0, 229 testes, 0 falhas, lint com 0 issues, nenhuma vulnerabilidade |
| RNF-02 | Cobertura ≥ 80% | PASSOU | 97,9% no `make check`; 97,1% no SonarCloud, com quality gate aprovado |
| RNF-03 | Import proibido em seis pacotes de camadas diferentes → o lint falha | PASSOU | E9 |
| RNF-04 | Segredos só por variável; nenhum nos logs | PASSOU | E5 |
| RNF-05 | Imagem sem root, sem shell, menor que 50 MB | PASSOU | Usuário `65532:65532`, 14,4 MB de arquivos, nenhum shell, certificados presentes |
| RNF-06 | Graceful shutdown em até 25 s | PASSOU | E7. `SHUTDOWN_TIMEOUT=40s` é recusado (E4). O corte no fim do prazo foi conferido por teste automatizado |
| RNF-07 | O contrato descreve todas as rotas e gera o código | PASSOU | As 2 rotas do contrato são as 2 registradas no código gerado; `generate-check` passa |

**RN-01** (lista fechada de rotas públicas): nove caminhos parecidos com os públicos ou comuns em ataques (`/v1/health/`, `/v1//health`, `/v1/HEALTH`, `/metrics`, `/debug/pprof/` e outros) respondem 401 sem token.

## Evidências

Os tokens aparecem só pelo nome do caso. Cabeçalhos irrelevantes foram omitidos.

### E1: RF-01, RF-02 e RF-09

```text
$ docker compose up --build --detach      # saída 0
$ curl -sS -i http://localhost:18080/v1/ready
HTTP/1.1 200 OK
{"status":"ok"}

$ docker compose stop postgres
$ curl -sS -i http://localhost:18080/v1/health
HTTP/1.1 200 OK
{"status":"ok"}

$ curl -sS -i http://localhost:18080/v1/ready
HTTP/1.1 503 Service Unavailable
Content-Type: application/problem+json
{"instance":"/v1/ready","status":503,"title":"Service Unavailable","type":"about:blank"}

$ docker compose start postgres           # /v1/ready volta a 200 sem reiniciar a API

# Banco congelado (docker compose pause): o prazo de 500 ms vale
ready: 503 em 0.506500s
health: 200 em 0.001950s
```

### E2: RF-03

```text
$ curl -sS -i http://localhost:18080/v1/qualquer-rota
HTTP/1.1 401 Unauthorized
Content-Type: application/problem+json
Www-Authenticate: Bearer realm="billing-service"
{"instance":"/v1/qualquer-rota","status":401,"title":"Unauthorized","type":"about:blank"}

$ curl -sS -i -H 'Authorization: Bearer <expirado>' http://localhost:18080/v1/qualquer-rota
HTTP/1.1 401 Unauthorized
Www-Authenticate: Bearer realm="billing-service", error="invalid_token"

# Também 401: outra chave, alg none, alg HS512, sem exp, emissor desconhecido,
# sem sub, sem papel e texto que não é JWT

$ curl -sS -i -H 'Authorization: Bearer <funcionário>' http://localhost:18080/v1/rota-inexistente
HTTP/1.1 404 Not Found
Content-Type: application/problem+json
{"instance":"/v1/rota-inexistente","status":404,"title":"Not Found","type":"about:blank"}
# Igual com o token de cliente
```

### E3: RF-04

```text
$ curl -sS -i -X DELETE http://localhost:18080/v1/health
HTTP/1.1 405 Method Not Allowed
Allow: GET, HEAD
Content-Type: application/problem+json
{"instance":"/v1/health","status":405,"title":"Method Not Allowed","type":"about:blank"}

$ go test -run 'TestNewHandlerUnexpectedError|TestRecover' ./internal/...
PASS: RF-04 handler error returns a generic 500 and goes to the log
PASS: RF-04 panic returns a generic 500 and goes to the log with the request id
```

### E4: RF-05

Todos os casos encerram com saída 1.

```text
# Sem nenhuma variável
billing-api: load config: required environment variable "DATABASE_URL" is not set
required environment variable "JWT_SECRET" is not set

# JWT_SECRET curto (o valor não aparece)
billing-api: load config: JWT_SECRET must have at least 32 characters

# SHUTDOWN_TIMEOUT=40s
SHUTDOWN_TIMEOUT must be greater than zero and at most 25s

# Senha com @ e / sem codificar (a senha não aparece)
billing-api: DATABASE_URL is invalid: check the format, the pool_* settings and the TLS files, and percent-encode @ and / in the password (%40 and %2F)
```

### E5: RF-06 e RNF-04

```text
$ curl -sS -i -H 'X-Request-Id: abc-123' -H 'Authorization: Bearer <funcionário>' http://localhost:18080/v1/health
HTTP/1.1 200 OK
X-Request-Id: abc-123

# Log
{"time":"...","level":"INFO","msg":"http_request","request_id":"abc-123","method":"GET","route":"GET /v1/health","status":200,"duration_ms":0.022}
```

Nas 48 linhas de log da API, todas em JSON, houve **0 ocorrências** de: senha do banco, `JWT_SECRET`, tokens, `Bearer`, `Authorization`, e-mail e IDs do token, corpo da requisição e query string. Um `X-Request-Id` inválido é trocado por um gerado.

### E6: RF-07

```text
$ billing-api migrate up      # from_version 0 → to_version 1, saída 0
schema_migrations: 1
$ billing-api migrate up      # 1 → 1, saída 0
$ billing-api migrate down    # 1 → 0, saída 0
schema_migrations: vazia
$ billing-api migrate down    # 0 → 0, saída 0
$ billing-api migrate up      # 0 → 1, saída 0
```

### E7: RF-08 e RNF-06

Para ter uma requisição real em andamento, o banco foi congelado durante um `GET /v1/ready`, com `READINESS_TIMEOUT=10s`, e liberado 2 s depois do SIGTERM.

```text
SIGTERM enviado
conexão nova durante o encerramento: recusada
requisição em andamento: 200 em 3.976495s
código de saída do processo: 0
do SIGTERM ao fim: 2.8s

{"level":"INFO","msg":"shutting_down","timeout_ms":20000}
{"level":"INFO","msg":"http_request","route":"GET /v1/ready","status":200,"duration_ms":3974.165}
{"level":"INFO","msg":"stopped"}
```

Depois da parada, não sobrou conexão da API no banco.

### E8: RF-10

```text
PR #3: check pass · sonar pass · image pass (mesclado)
PR #4: check fail (cobertura de 47,5%) · sonar e image pulados · merge BLOCKED (fechado sem merge)
Proteção da main: exige check, sonar e image, inclusive de administradores
```

### E9: RNF-03

Violações criadas uma a uma, em uma cópia descartável. Em todas, o `golangci-lint` saiu com 1.

```text
internal/domain             → pgx                  not allowed from list 'domain' (depguard)
internal/port               → pgx                  not allowed from list 'port' (depguard)
internal/service            → adapter postgres     not allowed from list 'service' (depguard)
adapter/primary/httpapi     → adapter postgres     um adapter não importa outro (depguard)
adapter/secondary/postgres  → service              o adapter fala com a porta, não com o serviço (depguard)
internal/platform/config    → service              a plataforma não conhece as outras camadas (depguard)
```

## Bugs

Nenhum.

**Observação, sem impacto no resultado:** a TechSpec §3.4 dizia "abaixo de 25 s" para o prazo do graceful shutdown, e o PRD (RNF-06), "em até 25 s". O código segue o PRD, e a TechSpec foi corrigida.

## Conclusão

A fundação atende a todos os requisitos do PRD e está pronta para a spec 002.
