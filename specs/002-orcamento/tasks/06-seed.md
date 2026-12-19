# Task 6.0: Seed de exemplo

**Spec:** `002-orcamento` · **Complexidade:** low · **Depende de:** 4.0 · **Requisitos:** RF-08

<task>`make seed` carrega no ambiente local um orçamento em cada estado, passando pelos casos de uso.</task>

<critical>Antes de começar, leia `prd.md` e `techspec.md` desta spec e as regras em `.claude/rules/`.</critical>

## Objetivo

Ao fim desta task, quem sobe o ambiente com `make run` pode rodar `make seed` e ter orçamentos aguardando aprovação, aprovado, recusado, expirado e cancelado, além de uma OS com duas revisões. Serve para testar à mão e gravar o vídeo da entrega.

<requirements>

### Business

- RF-08: um comando carrega orçamentos de exemplo em cada estado. Rodar de novo não duplica nada.

### Technical

- Subcomando `seed` e uso dos casos de uso: TechSpec §2.1 e §12.
- O orçamento expirado é criado com um relógio no passado (`now` menos a validade e mais um pouco), sem mexer no banco por fora.
- Os IDs de exemplo são fixos e legíveis (`seed-os-pending`, `seed-customer-1` etc.), para quem testa saber o que consultar.

</requirements>

## Subtarefas

- [ ] 6.1 `internal/bootstrap/seed.go`: o subcomando `billing-api seed`, que lê `DATABASE_URL` e `BUDGET_VALIDITY`, monta o `service.Budgets` e cria os exemplos.
- [ ] 6.2 Aceitar `seed` no `Run` e atualizar o `ErrUsage`.
- [ ] 6.3 Ao final, registrar em `info` o ID de cada orçamento criado e o estado.
- [ ] 6.4 `compose.yaml`: serviço `seed` no profile `seed`, com a mesma imagem e depois do `migrate`.
- [ ] 6.5 `Makefile`: alvo `seed` (`docker compose --profile seed run --rm seed`).

<critical>

- O seed passa pelos casos de uso. Nada de SQL direto.
- Só dados de exemplo, com IDs fictícios e sem nomes, e-mails ou documentos.
- Não ligar as rotas de dev para o seed funcionar.
- Sempre criar e executar os testes da task antes de considerá-la pronta.

</critical>

## Critérios de pronto

- [ ] Depois de `make run` e `make seed`, há um orçamento em cada um dos cinco estados e uma OS com duas revisões (RF-08)
- [ ] Rodar `make seed` de novo não cria nada e não falha (RF-08)
- [ ] `make check` passa
- [ ] Revisão aprovada (`reviews/06.md`)

## Testes

| Tipo | Caso | Requisito |
|---|---|---|
| Integração | `Run(ctx, ["seed"])` com Postgres: um orçamento em cada estado, lido pelo repositório | RF-08 |
| Integração | Seed duas vezes: mesmos orçamentos, sem erro | RF-08 |
| Unitário | Argumentos: `seed` aceito; `seed extra` → `ErrUsage` | RF-08 |

## Arquivos

- **Criar:** `internal/bootstrap/seed.go` e o teste de integração dele
- **Alterar:** `internal/bootstrap/run.go` e `run_test.go`, `compose.yaml`, `Makefile`

<notes>

## Notas da execução

[Preenchido por `/executar-task`.]

</notes>
