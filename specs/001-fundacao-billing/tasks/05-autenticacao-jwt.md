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

- [x] 5.1 Adicionar `github.com/golang-jwt/jwt/v5` v5.4.0.
- [x] 5.2 `auth.go`: tipos `Identity` e `IdentityKind`, e as funções `IdentityFrom(ctx)` e `Authenticate(cfg AuthConfig) func(http.Handler) http.Handler`. O `AuthConfig` traz o segredo, os emissores e um relógio (`func() time.Time`), injetável nos testes.
- [x] 5.3 Rotas públicas por **caminho**, sem olhar o método: `/v1/health` e `/v1/ready` (TechSpec §2.2). Assim, `DELETE /v1/health` chega ao mux e recebe 405.
- [x] 5.4 Validação conforme a TechSpec §4: `ParseWithClaims` com `WithValidMethods([]string{"HS256"})`, `WithExpirationRequired()`, `WithLeeway(30*time.Second)` e `WithTimeFunc(cfg.Now)`. Conferir o `iss` contra a lista depois do parse. `Kind` = cliente se `type == "customer"`; funcionário se houver `role`; senão, ou sem `sub`, 401.
- [x] 5.5 Respostas 401 em problem+json com `WWW-Authenticate`, conforme a TechSpec §3.5 (com `error="invalid_token"` quando havia um token).
- [x] 5.6 Encaixar o `Authenticate` na cadeia, entre `Recover` e `ProblemFallback` (TechSpec §2.2), lendo `JWT_SECRET` e `JWT_ISSUERS` da config.
- [x] 5.7 Acrescentar a resposta `Unauthorized` às operações protegidas no contrato, quando elas existirem. Nesta spec não há nenhuma: só conferir se o `security` global está documentado.

<critical>

- Não implementar autorização por papel (RN-03 do PRD).
- Não aceitar algoritmo além de HS256.
- Não registrar o token nem as claims: o token de funcionário traz `email`.
- Não usar o validador de segurança do OpenAPI (TechSpec §12).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] `GET /v1/qualquer-rota` sem token → 401 problem+json com `WWW-Authenticate: Bearer realm="billing-service"` (RF-03)
- [x] Token expirado, assinado com outra chave, HS512, `alg: none`, sem `exp` ou com emissor desconhecido → 401 (RF-03)
- [x] Token válido em `GET /v1/rota-inexistente` → 404 problem+json (RF-03)
- [x] `GET /v1/health` e `GET /v1/ready` sem token não recebem 401 (RF-03)
- [x] Nenhum log contém o token nem as claims (RNF-04)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/05.md`)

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

**Concluída em 2026-12-15.** `make check` passou: 145 testes e cobertura de 98,5%.

**Mudança na TechSpec, decidida pelo usuário:** token sem `sub`, ou que não seja de cliente nem traga `role`, é recusado com 401. Antes, todo token que não fosse de cliente virava funcionário. Alteradas as seções §3.5, §4 e §13.

**Decisões:**
- **Caminho sem decodificar (`EscapedPath`):** `/v1%2Fhealth` decodifica para `/v1/health`, mas para o mux é outra rota. Comparando o caminho como foi enviado, ele exige token.
- **`Bearer` em maiúsculas ou minúsculas:** aceito dos dois jeitos (RFC 9110).
- **Sem `error="invalid_token"`:** quando não há token, quando o `Bearer` vem vazio e quando o `Authorization` vem repetido.
- **`Authorization` repetido é recusado:** o Kong poderia validar um token e o Billing usar outro.
- **O motivo da recusa não aparece na resposta nem no log.** É mais seguro, mas dificulta o diagnóstico. Uma categoria fixa no log (`expired`, `issuer`) é uma opção futura.
- **O `email` do token de funcionário não é lido.**
- **Segredo vazio ou lista de emissores vazia:** todo token é recusado.

**Arquivos além da lista:**
- `httpserver/server.go` e o teste: o `OPTIONS *` agora passa pela autenticação e pelo log.
- `bootstrap/run_test.go`: prova que `JWT_SECRET` e `JWT_ISSUERS` chegam à autenticação.
- `server_test.go`, `accesslog_test.go` e `recover_test.go`: nova assinatura do `NewHandler`.

**Provas:**
- O formato dos tokens foi conferido no código da Lambda e da aplicação da Fase 3.
- Os testes pegaram os 13 defeitos plantados numa cópia, antes das correções da revisão.
- O binário de verdade foi chamado com tokens montados fora da biblioteca, também antes dessas correções.

**Cuidado com o `SHUTDOWN_TIMEOUT`:** no encerramento, o `net/http` pode esperar até cerca de 6 s por uma conexão aberta que nunca enviou nada. Com um prazo menor que isso, o serviço pode sair com erro sem motivo real. O padrão, de 20 s, tem folga.

**Aceitos como estão:** os itens 7 e 8 da revisão.

**Para as próximas:**
- **6.0:** `/v1/ready` já é público, mas responde 404 até a rota existir.
- **Spec 002:** autorizar por lista explícita de `role`, nunca só por `KindEmployee`, e comparar o dono por `Kind` e `Subject` juntos.

**Migrações para revisão humana:** nenhuma.

</notes>
