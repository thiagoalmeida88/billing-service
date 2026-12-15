# Task 9.0: CI com SonarCloud

**Spec:** `001-fundacao-billing` · **Complexidade:** medium · **Depende de:** 8.0 · **Requisitos:** RF-10, RNF-01, RNF-02, RNF-05

<task>Todo PR para a `main` roda o `make check`, o smoke test da imagem e a análise do SonarCloud.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, todo PR para a `main` roda o mesmo `make check` que o desenvolvedor roda localmente, o smoke test da imagem e a análise do SonarCloud com a cobertura. Qualquer falha, inclusive no quality gate, reprova o PR. É a evidência de qualidade que o professor vai avaliar.

## Pré-requisitos (manuais, do dono do repositório)

- [x] Remoto `origin` no GitHub configurado. O push é feito pelo usuário.
- [ ] Projeto criado no SonarCloud, com a análise automática **desligada** (a análise vem do CI).
- [ ] Segredo `SONAR_TOKEN` cadastrado no repositório do GitHub.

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

- [ ] 9.1 `sonar-project.properties`: `sonar.projectKey`, `sonar.organization`, `sonar.sources=.`, `sonar.tests=.`, `sonar.test.inclusions=**/*_test.go`, `sonar.exclusions` (`**/*_test.go`, `**/*.gen.go`, `cmd/**`, `internal/bootstrap/**`, `specs/**`, `docs/**`, `.claude/**`), `sonar.go.coverage.reportPaths=coverage.out` e `sonar.qualitygate.wait=true`.
- [ ] 9.2 `.github/workflows/ci.yml`, acionado em `pull_request` e `push` para a `main`, com `permissions: contents: read` e `concurrency` por branch.
  - Job `check`: `actions/checkout` (`fetch-depth: 0`, necessário ao Sonar); `actions/setup-go` (`go-version-file: go.mod`); golangci-lint v2.16.0 pelo script oficial de instalação; `make check`; upload do `coverage.out` como artefato.
  - Job `sonar` (depende do `check`): baixa o `coverage.out` e roda `SonarSource/sonarqube-scan-action` com o `SONAR_TOKEN`.
  - Job `image` (depende do `check`): gera `POSTGRES_PASSWORD` e `JWT_SECRET` aleatórios no próprio passo (`openssl rand -hex 32`) e roda `make smoke`.
- [ ] 9.3 Fixar cada action por **SHA do commit**, com a versão num comentário (TechSpec §8). Obter o SHA com `gh api repos/<owner>/<action>/git/ref/tags/<versão>`.
- [ ] 9.4 Instruções para o dono: proteger a `main` com PR obrigatório e os checks `check`, `sonar` e `image` como exigidos (RNF-10 do enunciado). Registrar nas notas que isso foi feito.
- [ ] 9.5 `README.md`: criar a seção "Qualidade" com os badges do CI, do quality gate e da cobertura, e o link do projeto no SonarCloud. É a evidência de cobertura que o enunciado pede (p.5).

<critical>

- Não fazer `git push`, nem criar o remoto ou o projeto no SonarCloud: são tarefas manuais do dono.
- Nenhum segredo no workflow além de `secrets.SONAR_TOKEN` e dos valores gerados na hora.
- Não referenciar actions por tag móvel: fixar por SHA.
- Não configurar Codecov (`.claude/rules/projeto.md`).
- Sem deploy (spec de entrega).
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] Um PR com `make check` verde mostra os três checks verdes e a cobertura no SonarCloud (RF-10, RNF-02)
- [ ] Um PR de teste que derruba a cobertura abaixo de 80% fica vermelho e não pode ser mesclado. Fechar o PR sem merge depois (RF-10)
- [ ] O job `image` falha se a imagem passar de 50 MB (RNF-05)
- [ ] Nenhum segredo no workflow; só `secrets.SONAR_TOKEN` e valores gerados na hora (RNF-04)
- [ ] Proteção da `main` configurada pelo dono (manual)
- [ ] O `README.md` mostra a cobertura, com link para o SonarCloud (RNF-02)
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/09.md`)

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

</notes>
