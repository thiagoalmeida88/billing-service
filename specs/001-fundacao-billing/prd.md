# PRD: Fundação do Billing Service

**Spec:** `001-fundacao-billing` · **Status:** aprovado · **Data:** 2026-12-14

<task>Entregar o esqueleto técnico do Billing, autenticado e com qualidade conferida, para o grupo construir as specs de negócio.</task>

## 1. Visão geral

Antes de orçamento, Pix ou eventos, o Billing precisa de uma base: subir, dizer se está saudável, falar com o próprio banco, recusar chamadas sem token válido, registrar logs sem dados pessoais e ter a qualidade conferida a cada mudança. Sem ela, cada spec de negócio resolveria isso de novo.

Esta spec entrega só o esqueleto técnico.

## 2. Objetivos e métricas de sucesso

- Um único comando (`make check`) diz se o código está pronto, e o CI roda o mesmo comando em todo PR.
- A cobertura fica ≥ 80% desde o primeiro PR e aparece no SonarCloud.
- O serviço sobe em contêiner, com um PostgreSQL local, num só comando.
- Toda rota futura nasce autenticada.

## 3. Requisitos do enunciado atendidos

| Requisito da Fase 4 | Página do PDF | Como esta funcionalidade atende |
|---|---|---|
| Banco próprio por serviço | p.3–4 | PostgreSQL exclusivo |
| Testes unitários e cobertura ≥ 80% | p.4 | Conferidos no `make check` |
| Sonar no CI e pipeline independente | p.4 | SonarCloud em todo PR; o deploy fica para depois |
| `main` com PR e checagens | p.5 | CI como checagem obrigatória |
| Dockerfile e Swagger | p.5 | Imagem e contrato OpenAPI |
| Observabilidade | p.5 | Logs JSON e health checks |

## 4. Atores e histórias

- Como **Kubernetes**, quero *liveness* e *readiness probes* para reiniciar o serviço travado e só mandar tráfego quando estiver pronto.
- Como **desenvolvedor**, quero saber se o código está pronto e ter banco local.

<requirements>

## 5. Requisitos funcionais (Business)

### RF-01: Liveness probe

`GET /v1/health` responde 200 enquanto o processo estiver de pé, **sem consultar o banco** e sem exigir token. É a *liveness probe* (o Kubernetes reinicia o contêiner se ela falhar).

**Critérios de aceite**

```gherkin
Cenário: vivo com o banco fora do ar
  Dado que o banco está indisponível
  Quando alguém chama GET /v1/health sem token
  Então a resposta é 200
```

### RF-02: Readiness probe

`GET /v1/ready` responde 200 quando o banco responde e 503 quando não responde. Não exige token. É a *readiness probe* (o Kubernetes para de mandar tráfego ao pod se ela falhar).

**Critérios de aceite**

```gherkin
Cenário: pronto com o banco acessível
  Dado que o banco está acessível
  Quando alguém chama GET /v1/ready sem token
  Então a resposta é 200

Cenário: não pronto sem o banco
  Dado que o banco está indisponível
  Quando alguém chama GET /v1/ready
  Então a resposta é 503 em application/problem+json, sem a mensagem interna do erro
```

### RF-03: Autenticação por JWT

Toda rota, existente ou não, exige `Authorization: Bearer <JWT>` com assinatura, emissor e validade corretos. A exceção é uma lista fechada de rotas públicas, que nesta spec tem só health e ready. Sem token, ou com token inválido ou expirado, a resposta é 401 em `application/problem+json`, com `WWW-Authenticate: Bearer`. A identidade do token (`sub` e papel) fica disponível para as próximas specs.

**Critérios de aceite**

```gherkin
Cenário: sem token
  Quando alguém chama GET /v1/qualquer-rota sem token
  Então a resposta é 401 em application/problem+json

Cenário: token inválido
  Dado um JWT expirado ou assinado com outra chave
  Quando alguém o usa em GET /v1/qualquer-rota
  Então a resposta é 401

Cenário: token válido em rota inexistente
  Dado um JWT válido
  Quando alguém chama GET /v1/rota-inexistente
  Então a resposta é 404 em application/problem+json
```

### RF-04: Erros padronizados

Todo erro sai em `application/problem+json` (RFC 9457). Método não permitido dá 405. Falha inesperada dá 500 com corpo genérico, e o detalhe vai só para o log.

**Critérios de aceite**

```gherkin
Cenário: método não permitido
  Quando alguém chama DELETE /v1/health
  Então a resposta é 405 em application/problem+json

Cenário: falha inesperada
  Quando uma requisição falha de forma inesperada
  Então a resposta é 500 com corpo genérico e o log traz o erro
```

### RF-05: Configuração por variáveis de ambiente

Toda configuração vem de variáveis de ambiente. Se uma obrigatória faltar ou for inválida, o serviço não sobe, e a mensagem cita a variável sem mostrar o valor de segredos.

**Critérios de aceite**

```gherkin
Cenário: variável obrigatória ausente
  Dado que a conexão com o banco não foi configurada
  Quando o serviço é iniciado
  Então ele encerra com código diferente de zero e cita a variável que falta
```

### RF-06: Log estruturado por requisição

Cada requisição gera uma linha de log JSON com ID da requisição, método, rota, status e duração. O ID vem de `X-Request-Id`, ou é gerado se não vier, e volta na resposta. O log nunca traz o token, o corpo da requisição nem dados pessoais.

**Critérios de aceite**

```gherkin
Cenário: requisição com ID informado
  Dado o cabeçalho X-Request-Id "abc-123"
  Quando alguém chama GET /v1/health
  Então a resposta traz X-Request-Id "abc-123"
  E o log tem uma linha JSON com esse ID, método, rota, status e duração
  E o log não contém o valor de Authorization
```

### RF-07: Esquema do banco versionado

Um comando aplica as versões do esquema e outro desfaz a última. Aqui só existe a versão inicial.

**Critérios de aceite**

```gherkin
Cenário: aplicar e desfazer
  Dado um banco vazio
  Quando o esquema é aplicado e depois a última versão é desfeita
  Então os dois comandos terminam sem erro e a versão registrada muda de acordo
```

### RF-08: Graceful shutdown

No deploy, o Kubernetes manda SIGTERM e, 30 s depois, mata o processo. Ao receber o SIGTERM, o serviço deixa de aceitar conexões, termina as requisições em andamento dentro de um prazo configurável e fecha a conexão com o banco.

**Critérios de aceite**

```gherkin
Cenário: SIGTERM com requisição em andamento
  Dado uma requisição em andamento
  Quando o serviço recebe SIGTERM
  Então a requisição termina com sucesso e o processo sai com código zero dentro do prazo
```

### RF-09: Contêiner e ambiente local

O serviço tem imagem de contêiner e um ambiente local que sobe o serviço e um PostgreSQL com um comando.

**Critérios de aceite**

```gherkin
Cenário: ambiente local
  Dado uma máquina com Docker
  Quando o desenvolvedor sobe o ambiente local
  Então GET /v1/ready responde 200
```

### RF-10: Integração contínua

Todo PR para a `main` dispara o pipeline. Ele roda o `make check`, gera a imagem e envia análise e cobertura ao SonarCloud. Se qualquer passo ou o quality gate falhar, o PR fica reprovado.

**Critérios de aceite**

```gherkin
Cenário: cobertura abaixo do limite
  Dado um PR que deixa a cobertura abaixo de 80%
  Quando o pipeline roda
  Então a checagem falha e o PR não pode ser mesclado
```

## 6. Regras de negócio (Business)

- **RN-01:** As rotas públicas formam uma lista fechada; toda rota nova nasce protegida. O futuro webhook do Mercado Pago entra nela, protegido pela assinatura.
- **RN-02:** Nenhum dado pessoal, token ou segredo aparece em log ou resposta de erro.
- **RN-03:** Esta spec só autentica. A autorização por papel fica com cada rota de negócio.

## 7. Requisitos não funcionais (Technical)

| ID | Requisito | Como verificar |
|---|---|---|
| RNF-01 | `make check` roda formatação, lint, testes unitários e de integração, cobertura, varredura de vulnerabilidades e conferência do código gerado | Local e no CI |
| RNF-02 | Cobertura ≥ 80%, sem contar código gerado, `main` e montagem de dependências | SonarCloud |
| RNF-03 | Regras de dependência entre camadas conferidas automaticamente | Lint falha com import proibido |
| RNF-04 | Segredos só por variável de ambiente, nunca no repositório | Revisão e SonarCloud |
| RNF-05 | Imagem sem root, só com binário e certificados, menor que 50 MB | Inspeção no CI |
| RNF-06 | Graceful shutdown em até 25 s, abaixo dos 30 s do Kubernetes | Teste do RF-08 |
| RNF-07 | O contrato OpenAPI descreve todas as rotas, com exemplos e erros, e gera o código HTTP | `make check` |

</requirements>

<critical>

## 8. Fora do escopo e restrições

- Orçamento (domínio, consulta e `make seed`): spec 002. Aprovação, recusa e expiração vêm depois.
- Pix, Mercado Pago e webhook; eventos, SQS/SNS e outbox: specs próprias.
- Manifestos Kubernetes e deploy; tracing e métricas: specs próprias.
- BDD: vem com o primeiro fluxo de negócio.
- Emissão do JWT: fica com a Lambda.
- Nenhuma regra de negócio nesta spec.

</critical>

<notes>

## 9. Dependências e premissas

- O Kong repassa `Authorization` ao Billing.
- O Billing aceita o JWT como a Lambda da Fase 3 e o login de funcionários o emitem (*conformist*).
- Existe um projeto no SonarCloud, com o token salvo como segredo do GitHub.
- O dono do repositório protege a `main` no GitHub, com PR obrigatório e o CI como checagem exigida.

## 10. Perguntas em aberto

- Nenhuma: as do JWT foram respondidas na TechSpec §1, pelo código da Fase 3.

</notes>
