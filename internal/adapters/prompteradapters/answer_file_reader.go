package prompteradapters

import "harness_cli/internal/types"

// AnswerFilePath returns the path of the answer file the prompter answers from, or "" when it has none. A prompter that
// wraps another one passes the path of the inner one on.
func AnswerFilePath(prompter types.Prompter) string {
	reader, canRead := prompter.(types.AnswerFileReader)
	if !canRead {
		return ""
	}
	return reader.AnswerFilePath()
}

// AnswerForSlot returns what the prompter's answer file says for an intake slot, without a question. A prompter without
// an answer file has nothing. A wrapper that keeps this for itself hides the user's answers from the intake.
func AnswerForSlot(prompter types.Prompter, slotID string) ([]string, bool) {
	reader, canRead := prompter.(types.AnswerFileReader)
	if !canRead {
		return nil, false
	}
	return reader.AnswerForSlot(slotID)
}
