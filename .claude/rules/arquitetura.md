---
paths:
  - "internal/**/*.go"
  - "cmd/**/*.go"
---

# Arquitetura hexagonal

| Camada | Pode importar | Não pode importar |
|---|---|---|
| `internal/domain` | Só a biblioteca padrão (o UUID vem do pacote `uuid` dela, não do `google/uuid`) | Qualquer outro pacote do projeto; `net/http`, `database/sql`, `jackc/*`, `aws/*`, SDKs |
| `internal/port` | `domain` | `service`, `adapter`, `platform`, infraestrutura |
| `internal/service` | `domain`, `port` | `adapter`, `platform`, infraestrutura |
| `internal/adapter/...` | `domain`, `port` e as bibliotecas da sua tecnologia | Outro adapter; `service` diretamente (falar com a porta) |
| `internal/platform` | Bibliotecas de infraestrutura | `domain`, `port`, `service`, `adapter` |
| `internal/bootstrap` | Tudo | — |

O `depguard` (`.golangci.yml`) garante essas regras no lint. **Se o lint reclamar, o desenho está errado:** corrigir o desenho, não a regra.

## Portas

- `port/incoming.go`: o que o serviço oferece (ex.: `BudgetQueries`). Implementadas em `service`, chamadas pelos adapters primários.
- `port/outgoing.go`: o que o serviço precisa (ex.: `BudgetRepository`, `PaymentGateway`, `EventPublisher`, `Clock`). Implementadas pelos adapters secundários.
- As portas usam tipos do domínio ou DTOs simples. **Nunca** tipos de biblioteca (`pgx.Row`, `http.Request`, tipos do SDK do Mercado Pago).

## Bordas

- O caso de uso devolve **DTO**, nunca o agregado. Quem chama não altera o domínio por fora.
- Os adapters traduzem: tipos gerados (OpenAPI, sqlc) ↔ domínio. A tradução fica no adapter, não no domínio.
- **Erros do domínio** (`ErrNotFound`, `ErrInvalidTransition`, ...) são convertidos para HTTP **só** no adapter HTTP.
- Transação de banco começa e termina no adapter secundário ou numa porta de "unidade de trabalho", nunca no handler HTTP.
