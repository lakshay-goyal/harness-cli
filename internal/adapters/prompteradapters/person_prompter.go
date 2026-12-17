package prompteradapters

import "harness_cli/internal/types"

// AsksPerson reports whether a person reads the prompter's questions. A prompter that does not say so has none. A
// prompter that wraps another one passes the answer of the inner one on, because a wrapper that says nothing hides the
// person (D102).
func AsksPerson(prompter types.Prompter) bool {
	personPrompter, saysWhoAnswers := prompter.(types.PersonPrompter)
	return saysWhoAnswers && personPrompter.AsksPerson()
}
