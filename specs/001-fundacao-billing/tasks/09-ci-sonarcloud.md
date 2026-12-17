# Task 9.0: CI com SonarCloud

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 8.0 · **Requisitos:** RF-10, RNF-01, RNF-02, RNF-05

<task>Todo PR para a `main` roda o `make check`, o smoke test da imagem e a análise do SonarCloud.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, todo PR para a `main` roda o mesmo `make check` que o desenvolvedor roda localmente, o smoke test da imagem e a análise do SonarCloud com a cobertura. Qualquer falha, inclusive no quality gate, reprova o PR. É a evidência de qualidade que o professor vai avaliar.

## Pré-requisitos (manuais, do dono do repositório)

- [x] Remoto `origin` no GitHub configurado. O push é feito pelo usuário.
- [x] Projeto criado no SonarCloud, com a análise automática **desligada** (a análise vem do CI).
- [x] Segredo `SONAR_TOKEN` cadastrado no repositório do GitHub.

<requirements>

### Business

- RF-10: um PR com falha em qualquer passo, ou no quality gate, fica reprovado.
- RNF-01: o CI roda o mesmo `make check` da máquina local.
- RNF-02: a cobertura aparece no SonarCloud.
- RNF-05: o tamanho e o usuário da imagem são conferidos no CI.

### Technical

- Versões das actions e licenças: TechSpec §8.
- Cobertura, exclusões e o motivo de uma rodada só: TechSpec §12 e RNF-02.
- Risco do SonarCloud sem projeto ou sem token: TechSpec §13.

</requirements>

## Subtarefas

- [x] 9.1 `sonar-project.properties`: `sonar.projectKey`, `sonar.organization`, `sonar.sources=.`, `sonar.tests=.`, `sonar.test.inclusions=**/*_test.go`, `sonar.exclusions` (`**/*_test.go`, `**/*.gen.go`, `specs/**`, `docs/**`, `.claude/**`), `sonar.coverage.exclusions` (`cmd/**`, `internal/bootstrap/**`: fora só da cobertura, não da análise), `sonar.go.coverage.reportPaths=coverage.out` e `sonar.qualitygate.wait=true`.
- [x] 9.2 `.github/workflows/ci.yml`, acionado em `pull_request` e `push` para a `main`, com `permissions: contents: read` e `concurrency` por branch.
  - Job `check`: `actions/checkout` (`fetch-depth: 0`, necessário ao Sonar); `actions/setup-go` (`go-version-file: go.mod`); golangci-lint v2.16.0 pelo script oficial de instalação; `make check`; upload do `coverage.out` como artefato.
  - Job `sonar` (depende do `check`): baixa o `coverage.out` e roda `SonarSource/sonarqube-scan-action` com o `SONAR_TOKEN`.
  - Job `image` (depende do `check`): gera `POSTGRES_PASSWORD` e `JWT_SECRET` aleatórios no próprio passo (`openssl rand -hex 32`) e roda `make smoke`.
- [x] 9.3 Fixar cada action por **SHA do commit**, com a versão num comentário (TechSpec §8). Obter o SHA com `gh api repos/<owner>/<action>/git/ref/tags/<versão>`.
- [x] 9.4 Instruções para o dono: proteger a `main` com PR obrigatório e os checks `check`, `sonar` e `image` como exigidos (RNF-10 do enunciado). Registrar nas notas que isso foi feito.
- [x] 9.5 `README.md`: criar a seção "Qualidade" com os badges do CI, do quality gate e da cobertura, e o link do projeto no SonarCloud. É a evidência de cobertura que o enunciado pede (p.5).

<critical>

- Não fazer `git push`, nem criar o remoto ou o projeto no SonarCloud: são tarefas manuais do dono.
- Nenhum segredo no workflow além de `secrets.SONAR_TOKEN` e dos valores gerados na hora.
- Não referenciar actions por tag móvel: fixar por SHA.
- Não configurar Codecov (`.claude/rules/projeto.md`).
- Sem deploy (spec de entrega).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [x] Um PR com `make check` verde mostra os três checks verdes e a cobertura no SonarCloud (RF-10, RNF-02)
- [x] Um PR de teste que derruba a cobertura abaixo de 80% fica vermelho e não pode ser mesclado. Fechar o PR sem merge depois (RF-10)
- [x] O job `image` falha se a imagem passar de 50 MB (RNF-05)
- [x] Nenhum segredo no workflow; só `secrets.SONAR_TOKEN` e valores gerados na hora (RNF-04)
- [x] Proteção da `main` configurada pelo dono (manual)
- [ ] O `README.md` mostra a cobertura, com link para o SonarCloud (RNF-02)
- [x] `make check` passa
- [x] Revisão aprovada (`reviews/09.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| CI | PR normal → `check`, `sonar` e `image` verdes | RF-10, RNF-01 |
| CI | PR de teste com cobertura < 80% → `check` vermelho | RF-10, RNF-02 |
| CI | Quality gate reprovado → `sonar` vermelho | RF-10 |

Antes de abrir o PR, dá para validar o YAML localmente com o `actionlint`, se estiver instalado. Não é obrigatório.

## Arquivos

- **Criar:** `.github/workflows/ci.yml`, `sonar-project.properties`
- **Alterar:** `README.md`

<notes>

## Notas da execução

**Em andamento.** Em 2026-12-17, os arquivos foram escritos e revisados, e o `make check` passou localmente. Os passos 1 a 6 abaixo estão feitos. Falta o 7, que depende do merge do PR #3.

**Primeira rodada no GitHub (PR #3):**
- `check` passou, com 97,9% de cobertura, e `image` passou, com 15,1 MB e usuário `65532:65532`.
- `sonar` reprovou pelo quality gate: três apontamentos de segurança no `ci.yml`. Cobertura do código novo: 97,1%. Comprova o caso "quality gate reprovado → `sonar` vermelho".
- Corrigidos dois: o instalador do golangci-lint era executado direto do download e sem exigir HTTPS. Agora a soma SHA-256 dele é conferida antes.
- O terceiro (`yaml:S2068`, senha fixa no código) é falso positivo: a `POSTGRES_PASSWORD` é gerada na hora pelo `openssl rand`. O dono o marcou como falso positivo no SonarCloud.

**Segunda rodada (PR #3):** `check`, `sonar` e `image` verdes. Nenhum apontamento aberto, e 97,1% de cobertura no código novo.

**PR de teste (#4, fechado sem merge):** um pacote sem testes derrubou a cobertura para 47,5%. O `check` reprovou, `sonar` e `image` foram pulados, e o GitHub bloqueou o merge.

**Proteção da `main`, conferida pela API do GitHub:** exige PR, os três checks e a branch atualizada, inclusive de administradores.

**Limite de 50 MB:** o job `image` roda o `make smoke`, que reprova acima do limite (testado localmente com 1 byte, na 8.0). A reprovação não foi provocada no CI.

**Passos do dono, nesta ordem (9.4):**
1. Criar o projeto no SonarCloud, no plano Free, e desligar a análise automática.
2. Conferir a organização e a chave. Se não forem `thiagoalmeida88` e `thiagoalmeida88_billing-service`, corrigir o `sonar-project.properties` e o `README.md` juntos.
3. Cadastrar o segredo `SONAR_TOKEN` no GitHub (Settings → Secrets and variables → Actions).
4. Abrir o PR para a `main` e conferir os três checks.
5. Na proteção da `main`, exigir **os três**: `check`, `sonar` e `image`. Se o `check` falha, os outros dois são pulados, e o GitHub aceita um check pulado como sucesso. PR obrigatório e branch atualizada já estão ativos.
6. Abrir um PR de teste com cobertura abaixo de 80%, confirmar que não pode ser mesclado e fechá-lo sem merge.
7. Depois do merge, conferir os badges do README.

**Decisões:**
- **`cmd/` e `internal/bootstrap/` fora só da cobertura** (9.1, mudança proposta ao usuário antes de aplicar): o texto original os tirava também da análise, e o Sonar não procuraria problemas neles.
- **Script de instalação do golangci-lint fixado por commit e por soma SHA-256.** Ao trocar a versão, atualizar os três valores no `ci.yml`.
- **PR de fork ou do Dependabot:** o `sonar` falha, porque o GitHub não entrega o token. Não usar `pull_request_target`, que exporia o segredo.

**Arquivo além da lista:** `techspec.md` (§8: actions de artefato, pedidas pela 9.2, e como as versões foram conferidas).

**Migrações para revisão humana:** nenhuma nova. A `000001_init`, da 7.0, precisa de revisão antes do merge.

</notes>
