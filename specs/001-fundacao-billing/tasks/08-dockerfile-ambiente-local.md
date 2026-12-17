# Task 8.0: Dockerfile e ambiente local

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 7.0 · **Requisitos:** RF-09, RNF-05, RNF-04

<task>O serviço tem uma imagem distroless sem root e um ambiente local que sobe com `make run`.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, o serviço tem uma imagem de contêiner pequena, que roda sem root, e um ambiente local: `make run` sobe o Postgres, aplica as migrações e sobe a API com um único comando. O `make smoke` comprova que o conjunto funciona, e o CI vai reutilizá-lo na 9.0.

<requirements>

### Business

- RF-09: com Docker, um comando sobe o Postgres, aplica as migrações e sobe a API, e `GET /v1/ready` responde 200.
- RNF-05: a imagem roda sem root, contém só o binário e os certificados e tem menos de 50 MB.
- RNF-04: nenhum segredo no repositório, nem de exemplo.

### Technical

- Imagens e versões: TechSpec §8.
- Variáveis: TechSpec §3.4. Segredos: `.claude/rules/projeto.md` e RNF-04.
- A imagem distroless não tem shell nem `curl`: o healthcheck fica só no Postgres, e a API é conferida de fora, pelo `make smoke`.

</requirements>

## Subtarefas

- [x] 8.1 `Dockerfile` multi-stage: build em `golang:1.27.5` com `CGO_ENABLED=0`, `-trimpath` e `-ldflags "-s -w"`; imagem final `gcr.io/distroless/static-debian13:nonroot`, com `USER nonroot`, `EXPOSE 8080` e `ENTRYPOINT ["/billing-api"]`.
- [x] 8.2 `.dockerignore` (`.git`, `.claude`, `specs`, `docs`, `coverage.out`, `.env`, `bin`).
- [x] 8.3 `compose.yaml` com três serviços:
  - `postgres` (`postgres:17-alpine`, com healthcheck `pg_isready`);
  - `migrate` (a mesma imagem, `command: ["migrate", "up"]`, depende do `postgres` saudável);
  - `api` (depende do `migrate` com `service_completed_successfully`; porta 8080).
- [x] 8.4 Segredos **sem valor no repositório**: o Compose usa `${POSTGRES_PASSWORD:?}` e `${JWT_SECRET:?}`, que o desenvolvedor exporta no shell ou num `.env` local (já no `.gitignore`). Documentar no `CLAUDE.md` só os **nomes** das variáveis.
- [x] 8.5 `Makefile`: `docker-build`; `run` passa a ser `docker compose up --build`; `smoke` sobe o Compose em segundo plano, espera `GET /v1/ready` = 200 com prazo (`curl --retry` ou laço com limite, sem `sleep` fixo), confere o tamanho da imagem (< 50 MB) e o usuário (não root), e derruba tudo ao fim, mesmo em caso de falha.
- [x] 8.6 `README.md`: preencher a seção "Como rodar" (pré-requisitos, **nomes** das variáveis, `make run` e como conferir `/v1/ready`) e atualizar o aviso "Situação atual", que diz que ainda não há código executável.

<critical>

- Nenhum segredo, nem de exemplo, em `compose.yaml`, `Dockerfile` ou `Makefile`.
- Não ler nem criar o `.env`: ele é do desenvolvedor.
- Não instalar shell nem `curl` na imagem final.
- Não criar manifestos Kubernetes (spec de entrega).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Com `POSTGRES_PASSWORD` e `JWT_SECRET` exportados, `make run` sobe tudo e `curl localhost:8080/v1/ready` → 200 (RF-09)
- [x] Sem essas variáveis, `docker compose up` falha com mensagem clara, e não com um valor padrão (RNF-04)
- [x] `make smoke` passa: ready 200, imagem < 50 MB, usuário não root (RF-09, RNF-05)
- [x] Nenhum segredo, nem de exemplo, em `compose.yaml`, `Dockerfile` ou `Makefile` (RNF-04)
- [x] Seguindo só o "Como rodar" do `README.md`, o ambiente sobe do zero (RF-09)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/08.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Smoke | `make smoke`: Compose de pé → `/v1/ready` = 200 → derruba | RF-09 |
| Smoke | Tamanho da imagem (`docker image inspect --format '{{.Size}}'`) < 52.428.800 bytes; `Config.User` não vazio e diferente de `root`/`0` | RNF-05 |

Esta task não acrescenta testes Go: a verificação é o `make smoke`. A cobertura não muda.

## Arquivos

- **Criar:** `Dockerfile`, `.dockerignore`, `compose.yaml`
- **Alterar:** `Makefile`, `CLAUDE.md`, `README.md`

<notes>

## Notas da execução

**Concluída em 2026-12-16.** `make smoke` passou: `/v1/ready` = 200, imagem com 14,4 MB e usuário `65532:65532`. `make check` passou: 229 testes e cobertura de 97,9%.

**Decisões:**
- **Senha em `PGPASSWORD`, separada da `DATABASE_URL`:** aceita qualquer caractere sem codificação. O pgx lê essa variável quando a URL não tem senha (TechSpec §3.4).
- **`pg_isready` pelo TCP:** durante a inicialização, o Postgres já responde no socket local, mas ainda não aceita conexões de fora.
- **Smoke isolado:** projeto `billing-smoke` e porta livre escolhida pelo Docker. Não mexe no ambiente do `make run`.
- **`stop_grace_period` de 25 s:** o padrão do Compose (10 s) cortaria o graceful shutdown.
- **API publicada só em `127.0.0.1`.** O Postgres não é publicado: para desfazer uma migração, `docker compose run --rm migrate migrate down`.

**Desvios do texto da task:**
- **`USER 65532:65532`** em vez de `USER nonroot` (8.1): é o mesmo usuário, mas o `runAsNonRoot` do Kubernetes recusa o nome.
- **Tamanho pelos arquivos do contêiner** em vez do `docker image inspect` (8.5): o `inspect` mostrou 4,8 MB, o tamanho comprimido, para 14 MB de arquivos.

**Arquivo além da lista:** `techspec.md` (§3.4).

**O que foi conferido:**
- `make run`: `localhost:8080/v1/ready` e `/v1/health` = 200, e outra rota sem token = 401.
- `make smoke` completo, sem sobras no fim.
- `make smoke IMAGE_MAX_BYTES=1`: reprova com "A imagem passou do limite", mostra os logs e limpa tudo.
- Subida do zero com senha cheia de caracteres especiais, parada da API com saída 0 e ausência de shell na imagem.
- Sem `POSTGRES_PASSWORD` ou `JWT_SECRET`, o Compose e o smoke param e dizem qual falta.

**O que não foi executado:** a limpeza do smoke com Ctrl+C.

**Para a 9.0:** o job `image` precisa exportar as duas variáveis no mesmo passo do `make smoke`. O `curl` precisa ser 7.71 ou mais novo.

**Migrações para revisão humana:** nenhuma nova.

</notes>
