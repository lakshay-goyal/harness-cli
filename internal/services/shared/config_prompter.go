package shared

import (
	"log/slog"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ConfigPrompter records every question a stage asks and the answer the user gave in .forge/config.json, before
// returning the answer unchanged. Questions about a credential and answers that hold a key are not recorded, because
// config.json is no place for a secret. It never answers a gate by itself: it only keeps the project's decision record.
type ConfigPrompter struct {
	inner  types.Prompter
	config types.ProjectConfigService
	logger *slog.Logger
}

// NewConfigPrompter wraps a prompter so every answered question without a credential is recorded in config.json.
func NewConfigPrompter(inner types.Prompter, config types.ProjectConfigService, logger *slog.Logger) types.Prompter {
	if inner == nil || config == nil {
		return inner
	}
	return ConfigPrompter{inner: inner, config: config, logger: logger}
}

// AsksPerson says what the wrapped prompter says; one that does not say it has no person.
func (prompter ConfigPrompter) AsksPerson() bool {
	return prompteradapters.AsksPerson(prompter.inner)
}

// AnswerFilePath says what the wrapped prompter says.
func (prompter ConfigPrompter) AnswerFilePath() string {
	return prompteradapters.AnswerFilePath(prompter.inner)
}

// AnswerForSlot says what the wrapped prompter says. It is no decision of a question, so it is not recorded.
func (prompter ConfigPrompter) AnswerForSlot(slotID string) ([]string, bool) {
	return prompteradapters.AnswerForSlot(prompter.inner, slotID)
}

// Ask records the question and answer in the config's decisions, unless they hold a credential, and returns the answer
// unchanged.
func (prompter ConfigPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	answer, err := prompter.inner.Ask(question)
	if err != nil {
		return answer, err
	}
	if HoldsCredential(question.Text, answer.Values) {
		return answer, nil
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
