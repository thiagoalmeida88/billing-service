# Task 5.0: Autenticação JWT

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 3.0 · **Requisitos:** RF-03, RNF-04

<task>Toda rota fora da lista pública exige um JWT válido da Fase 3, e a identidade fica no contexto.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, toda rota fora da lista pública, existente ou não, exige um JWT válido emitido pela Lambda (clientes) ou pela aplicação (funcionários). Sem token, ou com token inválido, a resposta é 401. A identidade fica no contexto para as próximas specs.

<requirements>

### Business

- RF-03: sem token, ou com token inválido, a resposta é 401; com token válido, uma rota inexistente dá 404; health e ready não exigem token.
- RN-01: as rotas públicas formam uma lista fechada.
- RN-03: esta task só autentica.
- RNF-04: o token e as claims nunca aparecem em log.

### Technical

- Algoritmo, emissores e claims (conferidos no código da Fase 3): TechSpec §1 e §4.
- Respostas e cabeçalhos: TechSpec §3.5.
- Por que middleware e não o validador do OpenAPI: TechSpec §12.
- **Nunca** registrar as claims em log: o token de funcionário traz `email` (TechSpec §4).

</requirements>

## Subtarefas

- [ ] 5.1 Adicionar `github.com/golang-jwt/jwt/v5` v5.4.0.
- [ ] 5.2 `auth.go`: tipos `Identity` e `IdentityKind`, e as funções `IdentityFrom(ctx)` e `Authenticate(cfg AuthConfig) func(http.Handler) http.Handler`. O `AuthConfig` traz o segredo, os emissores e um relógio (`func() time.Time`), injetável nos testes.
- [ ] 5.3 Rotas públicas por **caminho**, sem olhar o método: `/v1/health` e `/v1/ready` (TechSpec §2.2). Assim, `DELETE /v1/health` chega ao mux e recebe 405.
- [ ] 5.4 Validação conforme a TechSpec §4: `ParseWithClaims` com `WithValidMethods([]string{"HS256"})`, `WithExpirationRequired()`, `WithLeeway(30*time.Second)` e `WithTimeFunc(cfg.Now)`. Conferir o `iss` contra a lista depois do parse. `Kind` = cliente se `type == "customer"`; senão, funcionário com `role`.
- [ ] 5.5 Respostas 401 em problem+json com `WWW-Authenticate`, conforme a TechSpec §3.5 (com `error="invalid_token"` quando havia um token).
- [ ] 5.6 Encaixar o `Authenticate` na cadeia, entre `Recover` e `ProblemFallback` (TechSpec §2.2), lendo `JWT_SECRET` e `JWT_ISSUERS` da config.
- [ ] 5.7 Acrescentar a resposta `Unauthorized` às operações protegidas no contrato, quando elas existirem. Nesta spec não há nenhuma: só conferir se o `security` global está documentado.

<critical>

- Não implementar autorização por papel (RN-03 do PRD).
- Não aceitar algoritmo além de HS256.
- Não registrar o token nem as claims: o token de funcionário traz `email`.
- Não usar o validador de segurança do OpenAPI (TechSpec §12).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] `GET /v1/qualquer-rota` sem token → 401 problem+json com `WWW-Authenticate: Bearer realm="billing-service"` (RF-03)
- [ ] Token expirado, assinado com outra chave, HS512, `alg: none`, sem `exp` ou com emissor desconhecido → 401 (RF-03)
- [ ] Token válido em `GET /v1/rota-inexistente` → 404 problem+json (RF-03)
- [ ] `GET /v1/health` e `GET /v1/ready` sem token não recebem 401 (RF-03)
- [ ] Nenhum log contém o token nem as claims (RNF-04)
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/05.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário (tabela) | Sem cabeçalho; `Basic ...`; `Bearer` vazio; expirado; outra chave; HS512 com a mesma chave; `alg: none`; sem `exp`; `iss` desconhecido → 401 e o `WWW-Authenticate` certo | RF-03 |
| Unitário | Token de cliente da Lambda (`iss`, `sub`, `type: customer`, `jti`, `exp`) → passa; `IdentityFrom` = cliente | RF-03 |
| Unitário | Token de funcionário (`iss: techchallenge-app`, `sub`, `email`, `role`) → passa; `IdentityFrom` = funcionário com `role` | RF-03 |
| Unitário | Rotas públicas sem token; `DELETE /v1/health` sem token → 405 | RF-03, RF-04 |
| Unitário | Cadeia completa: token válido em rota inexistente → 404 | RF-03 |
| Unitário | Log da requisição com token de funcionário não contém o `email` | RNF-04 |

Os tokens são assinados no próprio teste com uma chave fixa de 32 caracteres e um relógio fixo.

## Arquivos

- **Criar:** `internal/adapter/primary/httpapi/auth.go` e `auth_test.go`
- **Alterar:** `go.mod`, `go.sum`, `internal/bootstrap/run.go`, função que monta a cadeia no `httpapi`

<notes>

## Notas da execução

</notes>
