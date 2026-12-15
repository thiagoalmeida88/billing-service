---
paths:
  - "internal/domain/**/*.go"
---

# Domínio

- **O objeto nasce válido.** As invariantes são conferidas no construtor (`budget.New(...)`), que devolve `(*Budget, error)`. Nada de objeto "meio pronto" completado depois.
- **Reconstrução a partir do banco** usa uma função separada (`budget.Rehydrate(...)`), que não reaplica as regras de criação.
- **Tell, Don't Ask:** a mudança de estado é um método do agregado (`b.Approve(now)`), que confere se a transição é válida. Quem está de fora nunca altera `Status` diretamente.
- **Campos não exportados** e leitura por métodos. Coleções saem como cópia (`slices.Clone`), nunca a fatia interna.
- **Value objects** para conceitos com regra: `money.Cents` (inteiro, sem float, soma com checagem de overflow), status como tipo próprio com constantes.
- **Sem modelo anêmico:** a regra fica no agregado, não espalhada nos casos de uso.
- **Erros de domínio** são variáveis exportadas (`var ErrInvalidTransition = errors.New(...)`) ou tipos com contexto. O domínio não sabe de HTTP.
- **Tempo é parâmetro.** O domínio recebe `now time.Time`; não chama `time.Now()`.
- **IDs:** UUID v7. Gerados fora do agregado e passados ao construtor, o que deixa os testes determinísticos.
- Nenhum import de infraestrutura (ver `.claude/rules/arquitetura.md`).
