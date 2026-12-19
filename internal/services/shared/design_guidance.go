package shared

import (
	"context"
	"strings"
)

// designGuidanceContextKey carries the guidance the forge agent passes to one design run.
type designGuidanceContextKey struct{}

// WithDesignGuidance adds guidance for the next design run: what the person asked for in the chat, or what the
// agent learnt from a failed design (for example "no AI node; write the file with file.write"). Blank guidance
// leaves the context as it is.
func WithDesignGuidance(ctx context.Context, guidance string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(guidance) == "" {
		return ctx
	}
	return context.WithValue(ctx, designGuidanceContextKey{}, strings.TrimSpace(guidance))
}

// DesignGuidance returns the guidance of this context, or "" when there is none.
func DesignGuidance(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	guidance, _ := ctx.Value(designGuidanceContextKey{}).(string)
	return guidance
}
