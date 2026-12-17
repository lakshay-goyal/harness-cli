package openrouteradapters

import (
	"errors"
	"regexp"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// structuredStatusPattern finds an HTTP status that is labelled in an error message, never a bare number.
var structuredStatusPattern = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:http(?:\s+status)?|status(?:[ _]?code)?|api\s+error|code)\s*[:=]?\s*(\d{3})\b`)

// IsThinkingLevelRefusal reports whether err is an HTTP 400 refusal of the thinking option.
// It requires a structured status (typed ChatStatusError or a labelled HTTP/API status in the message) and an
// explicit refusal phrase together with a thinking/reasoning/effort word. Bare words like "off", "none", "invalid" or
// a model id containing "off" never count.
func IsThinkingLevelRefusal(err error) bool {
	if err == nil {
		return false
	}
	var status int
	var body string
	var statusError *ChatStatusError
	var upstreamError *sharederrors.ErrCoreUpstream
	switch {
	case errors.As(err, &statusError):
		status = statusError.StatusCode
		body = statusError.Body
	case errors.As(err, &upstreamError):
		status = structuredStatusOf(upstreamError.Message)
		body = upstreamError.Message
	default:
		status = structuredStatusOf(err.Error())
		body = err.Error()
	}
	if status != 400 {
		return false
	}
	lowerBody := strings.ToLower(body)
	if !containsAny(lowerBody, thinkingWords) {
		return false
	}
	return containsAny(lowerBody, refusalPhrases)
}

// structuredStatusOf returns the labelled three-digit status in text, or 0 when none is labelled.
func structuredStatusOf(text string) int {
	match := structuredStatusPattern.FindStringSubmatch(text)
	if len(match) != 2 {
		return 0
	}
	status := 0
	for _, digit := range match[1] {
		status = status*10 + int(digit-'0')
	}
	return status
}

// containsAny reports whether text contains one of the words.
func containsAny(text string, words []string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

var thinkingWords = []string{"thinking", "reasoning", "effort"}

var refusalPhrases = []string{
	"not supported", "unsupported", "does not support", "doesn't support", "do not support",
	"not allowed", "not permitted", "does not allow", "doesn't allow", "not enabled", "refus",
}
