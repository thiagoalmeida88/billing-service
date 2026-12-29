package mercadopago

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

var errAmount = errors.New("invalid amount")

// formatAmount escreve os centavos como o Mercado Pago pede: 25000 vira "250.00".
func formatAmount(c money.Cents) string {
	return fmt.Sprintf("%d.%02d", c.Int64()/100, c.Int64()%100)
}

// parseAmount lê "250.00", "250.5" ou "250" em centavos, sem passar por float (RNF-01).
func parseAmount(s string) (money.Cents, error) {
	units, fraction, _ := strings.Cut(s, ".")
	if units == "" || len(fraction) > 2 || strings.ContainsAny(units+fraction, "+-_") {
		return 0, errAmount
	}
	cents, err := strconv.ParseInt(units+(fraction + "00")[:2], 10, 64)
	if err != nil {
		return 0, errAmount
	}

	return money.Cents(cents), nil
}
