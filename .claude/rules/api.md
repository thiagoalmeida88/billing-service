---
paths:
  - "api/**"
  - "internal/adapter/primary/httpapi/**"
---

# API HTTP

- **Contrato primeiro:** mudou a API, muda primeiro o `api/openapi.yaml` (OpenAPI 3.0) e depois roda `make generate`. O handler implementa a interface gerada (`StrictServerInterface`).
- Rotas versionadas com `/v1`. JSON com nomes em `camelCase`.
- Dinheiro em centavos (`totalCents`, inteiro). Datas em RFC 3339 (UTC).
- **Erros em `application/problem+json` (RFC 9457)**: `type`, `title`, `status`, `detail`, `instance`. Sem stack trace nem mensagem interna na resposta.
  - Validação ou ID malformado → 400 · não encontrado → 404 · conflito de versão ou transição inválida → 409 · falha inesperada → 500, com o detalhe só no log.
- **Handler fino:** converte a requisição, chama a porta de entrada, converte a resposta. Nenhuma regra de negócio no handler.
- `GET /v1/health` responde sem depender do banco (liveness). `GET /v1/ready` confere as dependências (readiness).
- Todo endpoint novo tem exemplo de requisição e resposta no OpenAPI.
- Rota pública sem JWT (webhook do Mercado Pago) **só** com a assinatura validada antes de qualquer processamento.
