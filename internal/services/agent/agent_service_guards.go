package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"time"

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

// guardToolMayRunAgain reports whether a tool may run again: it has failed fewer than maxToolFailuresInARow times
// in a row, and it has not returned the same error twice in a row. After the same error twice, only a tool whose
// arguments can fix the failure may run again, and only with other arguments (run_design with guidance …).
func guardToolMayRunAgain(toolName string, failures toolFailureRecord, arguments string) bool {
	if failures.failuresInARow >= maxToolFailuresInARow {
		return false
	}
	if failures.sameErrorInARow < maxSameToolErrorsInARow {
		return true
	}
	return toolsFixedByChangedArguments[toolName] && canonicalArguments(arguments) != failures.lastArguments
}

// toolsFixedByChangedArguments are the tools whose arguments can fix what failed: guidance for a design, a changed
// answer, a smaller repair, another file. run_research is not among them: its only argument, from_scratch, never
// fixes a failure and only the person may start research over (D1713).
var toolsFixedByChangedArguments = map[string]bool{
	"run_design": true, "start_project": true, "repair_spec": true,
	"read_project_file": true, "grep_project": true, "list_project_files": true,
}

// canonicalArguments writes tool arguments the same way whatever their spacing or key order, so a call that only
// moves keys or spaces around counts as the same call. Arguments that are not JSON are compared trimmed.
func canonicalArguments(arguments string) string {
	var decoded any
	if err := json.Unmarshal([]byte(arguments), &decoded); err != nil {
		return strings.TrimSpace(arguments)
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return strings.TrimSpace(arguments)
	}
	return string(canonical)
}

// transientRetryWaits are the waits before each retry of a model call that failed for a moment.
var transientRetryWaits = []time.Duration{1 * time.Second, 3 * time.Second}

// transientStatusCodes are the HTTP answers that say "try again soon".
var transientStatusCodes = []int{http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
	http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout}

// isTransientModelError reports whether a model call failed for a moment: one of transientStatusCodes, or a
// timeout, reset or cut-off connection before the answer came.
func isTransientModelError(err error) bool {
	var statusError *openrouteradapters.ChatStatusError
	if errors.As(err, &statusError) {
		return slices.Contains(transientStatusCodes, statusError.StatusCode)
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return true
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) {
		return true
	}
	lowerText := strings.ToLower(err.Error())
	return strings.Contains(lowerText, "timeout awaiting response headers") || strings.Contains(lowerText, "connection reset")
}

// waitUnlessCancelled waits for the duration and reports false when the context ends first.
func waitUnlessCancelled(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
