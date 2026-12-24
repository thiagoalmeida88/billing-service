// Package money representa valores em dinheiro como centavos inteiros, sem float e sem
// arredondamento.
package money

import (
	"errors"
	"math"
)

// ErrOverflow indica que o resultado não cabe em int64.
var ErrOverflow = errors.New("money: overflow")

// Cents é um valor em centavos de real.
type Cents int64

// Int64 devolve o valor em centavos.
func (c Cents) Int64() int64 { return int64(c) }

// Add soma dois valores. Devolve ErrOverflow se o resultado não couber em int64.
func (c Cents) Add(other Cents) (Cents, error) {
	if (other > 0 && c > math.MaxInt64-other) || (other < 0 && c < math.MinInt64-other) {
		return 0, ErrOverflow
	}

	return c + other, nil
}

// Mul multiplica o valor por uma quantidade. Devolve ErrOverflow se o resultado não couber
// em int64.
func (c Cents) Mul(quantity int64) (Cents, error) {
	if c == 0 || quantity == 0 {
		return 0, nil
	}
	// MinInt64 × -1 é o único caso em que a divisão abaixo não detecta o overflow.
	if (c == math.MinInt64 && quantity == -1) || (quantity == math.MinInt64 && c == -1) {
		return 0, ErrOverflow
	}

	result := c * Cents(quantity)
	if result/Cents(quantity) != c {
		return 0, ErrOverflow
	}

	return result, nil
}
