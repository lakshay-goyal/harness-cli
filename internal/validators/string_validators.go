// Package validators holds small, reusable checks for user input.
//
// Each function checks exactly one rule and returns a typed ErrInvalidInput
// when the rule is broken. Request structs combine these in their Validate method.
package validators

import (
	"fmt"
	"regexp"
	"strings"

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
