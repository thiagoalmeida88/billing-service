---
paths:
  - "**/*.go"
---

# Go

- **Erros são valores.** Retornar `error` e nunca ignorá-lo. Ao propagar, acrescentar contexto: `fmt.Errorf("find budget %s: %w", id, err)`.
- Comparar erros com `errors.Is` e `errors.As`, nunca pelo texto.
- **Sem `panic`** fora de `main` e da inicialização. Erro de regra de negócio é `error`.
- **`context.Context` é o primeiro parâmetro** de toda função que faz I/O ou pode demorar. Não guardar `context` em struct.
- Interfaces **pequenas** e definidas **por quem consome**. Os construtores recebem interfaces e devolvem structs concretas.
- Receptor por ponteiro quando o método altera o estado ou a struct é grande; não misturar os dois tipos de receptor no mesmo tipo.
- Sem estado global mutável e sem `init()` com efeito colateral.
- Nomes curtos e claros; sem pacotes `utils`, `helpers` ou `common`. Pacote nomeado pelo que oferece (`budget`, `money`).
- Logs com `log/slog`, estruturados (`slog.String("budget_id", id)`). Nunca logar segredos nem dados pessoais.
- Usar o que o Go atual oferece: `slices`, `maps`, `min`/`max`, `for i := range n`, `t.Context()` nos testes.
- Código gerado (`*.gen.go`, `sqlcgen/`) não se edita à mão.
