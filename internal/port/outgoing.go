package port

import "context"

// HealthProbe confere se uma dependência externa responde.
type HealthProbe interface {
	// Name identifica a dependência no log.
	Name() string
	// Check deve respeitar o prazo de ctx.
	Check(ctx context.Context) error
}
