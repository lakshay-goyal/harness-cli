// Package validators holds small, reusable checks for user input.
//
// Each function checks exactly one rule and returns a typed ErrInvalidInput
// when the rule is broken. Request structs combine these in their Validate method.
package validators

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
)

// simpleNamePattern allows lowercase letters, digits and dashes, starting with a letter or digit.
var simpleNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// RequireNotBlank fails when the value is empty or only spaces.
func RequireNotBlank(field string, value string) error {
	if strings.TrimSpace(value) == "" {
		return sharederrors.NewErrInvalidInput(field, "is required")
	}
	return nil
}

// RequireMaxLength fails when the value has more than maxLength characters.
func RequireMaxLength(field string, value string, maxLength int) error {
	if len([]rune(value)) > maxLength {
		return sharederrors.NewErrInvalidInput(field, fmt.Sprintf("must be at most %d characters", maxLength))
	}
	return nil
}

// RequireSimpleName fails unless the value looks like "my-project-2".
func RequireSimpleName(field string, value string) error {
	if !simpleNamePattern.MatchString(value) {
		return sharederrors.NewErrInvalidInput(field, "may only contain lowercase letters, digits and dashes")
	}
	return nil
}

// RequireNoWhitespace fails when the value has a space, tab or line break anywhere, as a pasted key never should.
func RequireNoWhitespace(field string, value string) error {
	if strings.ContainsAny(value, " \t\r\n\v\f") {
		return sharederrors.NewErrInvalidInput(field, "must not contain spaces or line breaks")
	}
	return nil
}

// RequireOneOf fails unless the value is exactly one of the options; the message lists them.
func RequireOneOf(field string, value string, options []string) error {
	for _, option := range options {
		if value == option {
			return nil
		}
	}
	return sharederrors.NewErrInvalidInput(field, "must be one of: "+strings.Join(options, ", "))
}

// RequireModelIdentifier fails unless the value looks like a model id: letters, digits and . _ - : / only, such as
// "deepseek/deepseek-v4.1-flash" or "claude-opus-5-5". Whether the model exists is OpenRouter's answer, not ours.
func RequireModelIdentifier(field string, value string) error {
	for _, character := range value {
		isLetterOrDigit := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z') || (character >= '0' && character <= '9')
		if isLetterOrDigit || strings.ContainsRune("._-:/", character) {
			continue
		}
		return sharederrors.NewErrInvalidInput(field, "must be a model id such as deepseek/deepseek-v4.1-flash")
	}
	return nil
}

// RequireSingleLine fails when the value holds a line break or any other control character (such as the escape
// character that starts a terminal sequence). Tabs are refused too, so the value is one plain line.
func RequireSingleLine(field string, value string) error {
	for _, character := range value {
		if unicode.IsControl(character) {
			return sharederrors.NewErrInvalidInput(field, "must be one line without control characters")
		}
	}
	return nil
}

// RequireNotContaining fails when the value holds the forbidden text.
func RequireNotContaining(field string, value string, forbiddenText string) error {
	if strings.Contains(value, forbiddenText) {
		return sharederrors.NewErrInvalidInput(field, "must not contain "+forbiddenText)
	}
	return nil
}
