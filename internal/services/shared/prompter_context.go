package shared

import (
	"context"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

type prompterContextKey struct{}

// WithPrompter attaches the current person prompter to a context for services that ask inside a stage.
func WithPrompter(ctx context.Context, prompter types.Prompter) context.Context {
	return context.WithValue(ctx, prompterContextKey{}, prompter)
}

// PrompterFromContext returns the prompter attached to ctx, or nil.
func PrompterFromContext(ctx context.Context) types.Prompter {
	prompter, _ := ctx.Value(prompterContextKey{}).(types.Prompter)
	return prompter
}

// NoPersonPrompter answers like a closed prompt: a headless run has nobody to ask.
type NoPersonPrompter struct{}

// Ask refuses with the prompt input closed error.
func (NoPersonPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed(question.ID)
}
