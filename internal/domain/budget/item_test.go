package budget_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thiagoalmeida88/billing-service/internal/domain/budget"
	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

func TestRehydrateItemKeepsCentsForRNF01(t *testing.T) {
	t.Parallel()

	// Reconstrói sem validar: o dado já passou pelas regras quando foi gravado.
	item := budget.RehydrateItem(budget.ItemParams{
		Type: budget.ItemService, ReferenceID: "svc-9", Description: "Alinhamento", Quantity: 4, UnitPriceCents: 2500,
	})

	assert.Equal(t, budget.ItemService, item.Type())
	assert.Equal(t, "svc-9", item.ReferenceID())
	assert.Equal(t, "Alinhamento", item.Description())
	assert.Equal(t, 4, item.Quantity())
	assert.Equal(t, money.Cents(2500), item.UnitPrice(), "RNF-01 the unit price stays in cents")
}
