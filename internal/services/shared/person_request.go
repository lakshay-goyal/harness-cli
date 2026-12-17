package shared

import "context"

// personRequestContextKey marks whether the work of this context is a person's explicit run.
type personRequestContextKey struct{}

// WithPersonRequest marks a context as a person's run (true) or a headless run (false).
func WithPersonRequest(ctx context.Context, person bool) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, personRequestContextKey{}, person)
}

// PersonRequest reports whether this context belongs to a person's explicit run. A context without the mark is
// headless, so no limit is ever raised by default.
func PersonRequest(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	person, _ := ctx.Value(personRequestContextKey{}).(bool)
	return person
}
