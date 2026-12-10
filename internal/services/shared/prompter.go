package shared

import "harness_cli/internal/models/sharedmodels"

// Prompter asks the user one typed question and returns a checked answer.
// Implementations: cli.TerminalPrompter (a person) and adapters.AnswerFilePrompter (headless).
// A Prompter is used by one goroutine at a time.
type Prompter interface {
	Ask(question sharedmodels.Question) (sharedmodels.Answer, error)
}
