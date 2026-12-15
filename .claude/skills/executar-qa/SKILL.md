---
name: executar-qa
description: Valida uma spec concluída do billing-service subindo o serviço com docker compose e conferindo cada requisito do PRD pela API real; grava qa.md com evidências e bugs.
argument-hint: <slug-da-funcionalidade>
disable-model-invocation: true
---

# Executar QA

Funcionalidade: `$ARGUMENTS`. Pré-requisito: todas as tasks de `specs/NNN-<slug>/tasks.md` estão `[x]`. Se não estiverem, pare e diga quais faltam.

<critical>Cada RF e RNF do PRD precisa de um resultado: PASSOU, FALHOU ou NÃO SE APLICA, este último com o motivo.</critical>
<critical>Não corrija o código nesta etapa: registre os bugs.</critical>

## Passos

1. **Checklist:** leia o PRD e transforme cada critério de aceite (Dado/Quando/Então) em uma verificação.
2. **Ambiente:**
   - `docker compose up -d --build`, esperar `GET /v1/ready` responder 200;
   - depois `make seed`, se a spec usar dados de exemplo.
3. **Verificar pela API real:**
   - `curl -sS -i` para cada cenário, guardando o comando e a resposta (status, headers relevantes e corpo);
   - conferir também o caminho de erro (400, 404, 409, 503) e o formato problem+json;
   - quando o cenário depender de uma dependência fora do ar, derrube o container dela (`docker compose stop <serviço>`) e suba de novo depois.
4. **Não funcionais:**
   - `make check` (cobertura e lint);
   - tamanho e usuário da imagem (`docker image ls`, `docker inspect`);
   - logs sem dados pessoais nem segredos (`docker compose logs`).
5. **Gravar** `specs/NNN-<slug>/qa.md` seguindo [qa-template.md](qa-template.md). Bugs vão na tabela, com passos para reproduzir.
6. **Limpar:** `docker compose down`.
7. **Responder** com o veredito, a contagem de requisitos (passou/falhou) e os bugs.
