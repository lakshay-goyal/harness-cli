package shared

import (
	"log/slog"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ConfigPrompter records every question a stage asks and the answer the user gave in .forge/config.json, before
// returning the answer unchanged. It never answers a gate by itself: it only keeps the project's decision record.
type ConfigPrompter struct {
	inner  types.Prompter
	config types.ProjectConfigService
	logger *slog.Logger
}

// NewConfigPrompter wraps a prompter so every answered question is recorded in config.json.
func NewConfigPrompter(inner types.Prompter, config types.ProjectConfigService, logger *slog.Logger) types.Prompter {
	if inner == nil || config == nil {
		return inner
	}
	return ConfigPrompter{inner: inner, config: config, logger: logger}
}

// AsksPerson says what the wrapped prompter says; one that does not say it has no person.
func (prompter ConfigPrompter) AsksPerson() bool {
	personPrompter, saysWhoAnswers := prompter.inner.(types.PersonPrompter)
	return saysWhoAnswers && personPrompter.AsksPerson()
}

// Ask records the question and answer in the config's decisions and returns the answer unchanged.
func (prompter ConfigPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	answer, err := prompter.inner.Ask(question)
	if err != nil {
		return answer, err
	}
	decision := sharedmodels.ConfigDecision{
		ID:       question.ID,
		Slot:     question.Slot,
		Question: question.Text,
		Values:   append([]string{}, answer.Values...),
	}
	if recordError := prompter.config.RecordDecision(decision); recordError != nil && prompter.logger != nil {
		prompter.logger.Warn("could not record the decision in the project config", "question_id", question.ID, "error", recordError)
	}
	return answer, nil
}
