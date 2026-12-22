package budget

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/thiagoalmeida88/billing-service/internal/domain/money"
)

const (
	maxDescriptionLength = 200
	maxQuantity          = 9999
)

// externalID é o formato aceito para os IDs que vêm de outros serviços: o da OS, o do
// cliente e o de referência do item. O formato deles não é fixado pelo catálogo do grupo.
var externalID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

const externalIDRule = "must have 1 to 64 characters among letters, digits, '.', '_' and '-'"

// ItemParams são os dados de um item, como chegam da OS precificada.
type ItemParams struct {
	Type           ItemType
	ReferenceID    string
	Description    string
	Quantity       int
	UnitPriceCents money.Cents
}

// Item é um serviço ou uma peça do orçamento, com o preço que veio do OS Service (RN-04).
type Item struct {
	itemType    ItemType
	referenceID string
	description string
	quantity    int
	unitPrice   money.Cents
}

// newItem valida um item. O campo do erro vem sem prefixo; quem chama acrescenta a posição.
func newItem(p ItemParams) (Item, *ValidationError) {
	switch {
	case !p.Type.Valid():
		return Item{}, invalid("type", "must be SERVICE or PART")
	case !externalID.MatchString(p.ReferenceID):
		return Item{}, invalid("referenceId", externalIDRule)
	case !validDescription(p.Description):
		return Item{}, invalid("description", "must have 1 to 200 characters, not be blank and not contain U+0000")
	case p.Quantity < 1 || p.Quantity > maxQuantity:
		return Item{}, invalid("quantity", "must be between 1 and 9999")
	case p.UnitPriceCents < 0:
		return Item{}, invalid("unitPriceCents", "must not be negative")
	}

	return Item{
		itemType:    p.Type,
		referenceID: p.ReferenceID,
		description: p.Description,
		quantity:    p.Quantity,
		unitPrice:   p.UnitPriceCents,
	}, nil
}

func validDescription(s string) bool {
	// O U+0000 é UTF-8 válido, mas o Postgres não o grava em text: sem recusar aqui, o dado
	// inválido só falharia no banco, como erro inesperado.
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) || strings.TrimSpace(s) == "" {
		return false
	}

	return utf8.RuneCountInString(s) <= maxDescriptionLength
}

// RehydrateItem reconstrói um item gravado, sem reaplicar as regras de criação.
func RehydrateItem(p ItemParams) Item {
	return Item{
		itemType:    p.Type,
		referenceID: p.ReferenceID,
		description: p.Description,
		quantity:    p.Quantity,
		unitPrice:   p.UnitPriceCents,
	}
}

// Type devolve o tipo do item.
func (i Item) Type() ItemType { return i.itemType }

// ReferenceID devolve o ID do serviço ou da peça no OS Service.
func (i Item) ReferenceID() string { return i.referenceID }

// Description devolve a descrição do item.
func (i Item) Description() string { return i.description }

// Quantity devolve a quantidade.
func (i Item) Quantity() int { return i.quantity }

// UnitPrice devolve o preço unitário em centavos.
func (i Item) UnitPrice() money.Cents { return i.unitPrice }
