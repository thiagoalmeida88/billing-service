# Task 5.0: Rotas de desenvolvimento

**Status:** concluída · [revisão](../reviews/05.md) (aprovada com ressalvas)

**Spec:** `002-orcamento` · **Complexidade:** medium · **Depende de:** 4.0 · **Requisitos:** RF-01, RF-02, RF-07, RF-08, RNF-03, RNF-04, RNF-05

<task>As rotas `/v1/dev/*` criam o orçamento e cancelam a OS, desligadas por padrão.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, quem desenvolve consegue criar orçamentos e cancelar OS pela API, fazendo o papel dos eventos do OS Service. As rotas só existem com `DEV_ROUTES_ENABLED=true` e só aceitam atendente ou admin. Na spec de eventos, os consumidores de fila chamam os mesmos casos de uso.

<requirements>

### Business

- RF-01: `POST /v1/dev/budgets` cria o orçamento (201) ou recusa os dados inválidos com o motivo (400).
- RF-02: a revisão igual ou menor devolve a atual (200); com a atual aprovada, a resposta é 409.
- RF-07: `POST /v1/dev/service-orders/{serviceOrderId}/cancel` cancela (204), mesmo sem orçamento; depois disso, criar para essa OS dá 409.
- RF-08: com a configuração padrão, as duas rotas respondem 404; sem token, 401; com token de cliente ou de mecânico, 403.

### Technical

- Contrato das rotas de dev: TechSpec §3.4. Erros: TechSpec §3.5.
- `DevRoutes` e `DEV_ROUTES_ENABLED`: TechSpec §2.1 e §3.4.
- Quem pode chamar: TechSpec §3.1, "Rotas de dev".

</requirements>

## Subtarefas

- [x] 5.1 `api/openapi.yaml`: tag `dev`, as duas rotas, o schema `CreateBudgetRequest` (o `data` do `priced` mais o `customerId`) e exemplos. Rodar `make generate`.
- [x] 5.2 `internal/adapter/primary/httpapi/dev.go`: os dois handlers. Conferem se é funcionário `ATTENDANT` ou `ADMIN` e chamam `port.ServiceOrderEvents`.
- [x] 5.3 `internal/adapter/primary/httpapi/devroutes.go`: o middleware `DevRoutes(enabled)`, que responde 404 problem+json em `/v1/dev/*` quando desligado. Fica depois do `Authenticate` na cadeia do `NewHandler`.
- [x] 5.4 `config.go`: `DEV_ROUTES_ENABLED`, com padrão `false`.
- [x] 5.5 `bootstrap/run.go`: passar a porta e a configuração; registrar `warn dev_routes_enabled` ao subir com `true`.
- [x] 5.6 `compose.yaml`: `DEV_ROUTES_ENABLED: ${DEV_ROUTES_ENABLED:-false}` no serviço `api`.

<critical>

- O padrão de `DEV_ROUTES_ENABLED` é `false`, e um teste garante isso.
- Nenhuma regra de negócio no handler: só a conferência do papel, que é acesso à ferramenta.
- Sem `seed` (task 6.0) e sem BDD (task 7.0).
- Não editar `api.gen.go`.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Com a configuração padrão, as duas rotas respondem 404 a um token de atendente (RF-08)
- [x] Ligadas, criar, repetir a revisão, criar a revisão seguinte e cancelar respondem como a TechSpec §3.4 (RF-01, RF-02, RF-07)
- [x] Cancelar antes de criar impede a criação (RF-07)
- [x] `make check` passa
- [x] Revisão aprovada com ressalvas ([reviews/05.md](../reviews/05.md))

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Unitário | `DevRoutes`: desligado → 404; ligado → passa; outras rotas não mudam | RF-08 |
| Unitário | Handlers de dev com fake: cliente e mecânico → 403; atendente e admin → chamam a porta; 201, 200, 400 e 409 | RF-01, RF-02, RF-07, RF-08 |
| Unitário | `config`: `DEV_ROUTES_ENABLED` padrão `false`, `true`, inválido | RF-08 |
| Integração | API com Postgres: criar (25000 de total), revisão repetida, revisão 2, revisão maior sobre aprovado → 409 | RF-01, RF-02 |
| Integração | Cancelar com orçamento, sem orçamento e repetido; criar depois de cancelar → 409 | RF-07 |
| Integração | Criar e cancelar a mesma OS ao mesmo tempo: termina cancelado ou não criado | RF-07 |
| Integração | Log capturado: sem `customer_id` nem descrição de item | RNF-05 |

## Arquivos

- **Criar:** `internal/adapter/primary/httpapi/{dev,devroutes}.go` e os `_test.go`
- **Alterar:** `api/openapi.yaml`, `api.gen.go` (via `make generate`), `httpapi/server.go`, `config.go` e `config_test.go`, `bootstrap/run.go`, `compose.yaml`

<notes>

## Notas da execução

**Migrações:** nenhuma nesta task. A `000002`, da task 3.0, continua pendente de revisão humana antes do merge.

### Decisões e desvios

- **Status a mais que a tabela da TechSpec §3.4.**
  - **Nas duas rotas:** 401 (sem token), 404 (rotas desligadas) e 500 (erro inesperado). Os três decorrem da §3.5.
  - **No cancelamento:**
    - 400 para ID de OS malformado, porque o `service.Cancel` valida o ID com `CheckServiceOrderID` e a `api.md` pede 400;
    - 409 `/problems/budget-conflict`, quando o `service.Cancel` desiste depois de três conflitos seguidos (`maxCancelAttempts`).
- **Ordem dos middlewares.** O `DevRoutes` fica depois do `Authenticate`: sem token, a resposta é 401 como em qualquer rota. A comparação usa o caminho decodificado (`URL.Path`; ver "Correções da revisão final") e cobre `/v1/dev` e `/v1/dev/...`, sem pegar `/v1/devices`.
- **Papéis.** Atendente e administrador, conferidos por um `switch` no `requireDevRole`. É acesso à ferramenta, e não regra do orçamento. Sem identidade, a resposta é 500, como na task 4.0.
- **`NewHandler`** passou a receber `devRoutes bool`, e o `NewServer`, a porta `ServiceOrderEvents`.
- **Corrida criar × cancelar.** O teste de integração roda as duas requisições juntas em 5 OS, com largada por canal. Aceita só dois desfechos:
  - 201 e o orçamento termina `CANCELED`;
  - 409 e o orçamento não existe.
- **Aviso `dev_routes_enabled`.** É testado com o `captureStdout`, que troca o `os.Stdout` por um pipe. Os testes do `bootstrap` já não usam `t.Parallel`, porque mexem no ambiente. O `startRun` passou a limpar o `DEV_ROUTES_ENABLED` herdado do shell, para o caso "configuração padrão" não virar falso verde.
- **`make check`** depois das correções da revisão: passou (exit 0), com 573 testes, cobertura de 97,7%, 0 issues de lint e nenhuma vulnerabilidade.

### Correções da revisão final (2026-12-24)

A revisão da spec inteira ([reviews/final.md](../reviews/final.md)) reprovou a primeira versão. Corrigido:

- **Contorno do `DevRoutes`.** A comparação com o `EscapedPath` deixava passar `/v1/%64ev/budgets`, porque o `ServeMux` decodifica cada segmento. O teste `TestDevRoutesDisabledWithEncodedPath` reproduziu a falha (201 com as rotas desligadas) antes da correção.
- **Limite do corpo**, pendência da spec 001: 64 KiB, com 413 em problem+json (`LimitBody`, `TestBodyLimit`). Um corpo dentro das regras de item ainda pode passar do limite em casos extremos, como 100 descrições de 200 emojis (96 KB) ou de 200 letras acentuadas escritas como `\uXXXX` (137 KB); ele recebe 413.
- **Contrato e TechSpec** com as regras da descrição e o 413.

</notes>
