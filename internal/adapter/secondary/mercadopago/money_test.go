package mercadopago

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

func TestAmount(t *testing.T) {
	t.Parallel()

	for text, cents := range map[string]money.Cents{
		"0.01": 1, "0.10": 10, "250.00": 25000, "19.99": 1999, "92233720368547758.07": math.MaxInt64,
	} {
		t.Run("RNF-01 "+text+" both ways", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, text, formatAmount(cents))
			got, err := parseAmount(text)
			require.NoError(t, err)
			assert.Equal(t, cents, got)
		})
	}

	for text, cents := range map[string]money.Cents{"250": 25000, "250.5": 25050} {
		t.Run("RNF-01 reads "+text, func(t *testing.T) {
			t.Parallel()

			got, err := parseAmount(text)
			require.NoError(t, err)
			assert.Equal(t, cents, got)
		})
	}

	for _, text := range []string{"", ".50", "1.999", "-1.00", "+1.00", "1,00", "abc", "1.-5", "99999999999999999999.00"} {
		t.Run("RN-04 refuses "+text, func(t *testing.T) {
			t.Parallel()

			_, err := parseAmount(text)
			require.ErrorIs(t, err, errAmount)
		})
	}
}
