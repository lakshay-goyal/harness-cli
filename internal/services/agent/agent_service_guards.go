package agent

import (
	"errors"
	"net/http"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/validators"
)

// maxUserPromptLength bounds one prompt, so a pasted file cannot fill the model's context by accident.
const maxUserPromptLength = 20000

// reasoningRefusalWords are the words a provider's 400 answer holds when it refuses saved reasoning blocks.
var reasoningRefusalWords = []string{"reasoning", "thinking", "signature"}

// guardUserPrompt checks that the prompt is not blank and not too long.
func guardUserPrompt(userPrompt string) error {
	if err := validators.RequireNotBlank("prompt", userPrompt); err != nil {
		return err
	}
	if len(userPrompt) > maxUserPromptLength {
		return sharederrors.NewErrInvalidInput("prompt", "is longer than 20000 characters")
	}
	return nil
}

// isReasoningRefusal reports whether the model call failed with HTTP 400 because of the reasoning blocks.
func isReasoningRefusal(err error) bool {
	var statusError *openrouteradapters.ChatStatusError
	if !errors.As(err, &statusError) || statusError.StatusCode != http.StatusBadRequest {
		return false
	}
	lowerBody := strings.ToLower(statusError.Body)
	for _, word := range reasoningRefusalWords {
		if strings.Contains(lowerBody, word) {
			return true
		}
	}
	return false
}

// guardToolMayRunAgain reports whether this tool has failed fewer than maxConsecutiveToolFailures times in a row.
func guardToolMayRunAgain(toolName string, failedCallsByTool map[string]int) bool {
	return failedCallsByTool[toolName] < maxConsecutiveToolFailures
}
