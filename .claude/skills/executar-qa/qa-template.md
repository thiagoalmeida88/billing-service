# QA: [nome da funcionalidade]

**Spec:** `NNN-<slug>` · **Data:** AAAA-MM-DD · **Veredito:** APROVADO | REPROVADO
**Ambiente:** docker compose local · **Commit/estado:** [hash ou "não commitado"]

## Resumo

- Requisitos verificados: X · passaram: Y · falharam: Z
- Bugs: N (alta: a, média: b, baixa: c)

## Requisitos

| ID | Cenário (Dado/Quando/Então) | Resultado | Evidência |
|---|---|---|---|
| RF-01 | [...] | PASSOU | [comando e resposta abaixo, §E1] |

## Não funcionais

| ID | Verificação | Resultado | Evidência |
|---|---|---|---|
| RNF-01 | [...] | PASSOU | [...] |

## Evidências

### E1: RF-01

```text
$ curl -sS -i http://localhost:8080/...
HTTP/1.1 200 OK
...
```

## Bugs

| ID | Severidade | Requisito | Descrição | Como reproduzir |
|---|---|---|---|---|
| BUG-01 | alta/média/baixa | RF-0X | [...] | [...] |

## Conclusão

[Parecer final e o que falta para aprovar, se for o caso.]
