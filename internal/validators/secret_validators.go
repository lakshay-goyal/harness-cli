package validators

import (
	"regexp"
	"strings"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

const (
	environmentReferencePrefix = "$"
	commandReferencePrefix     = "!"
	literalSecretReason        = "must be a secret reference ($NAME or !command), not a literal value"
)

// environmentNamePattern is the portable shell rule for variable names.
var environmentNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ParseSecretReference reads "$NAME" or "!command". It returns false for anything else.
func ParseSecretReference(value string) (models.SecretReference, bool) {
	if strings.HasPrefix(value, environmentReferencePrefix) {
		return parseEnvironmentReference(value)
	}
	if strings.HasPrefix(value, commandReferencePrefix) {
		return parseCommandReference(value)
	}
	return models.SecretReference{}, false
}

// parseEnvironmentReference handles the "$NAME" form.
func parseEnvironmentReference(value string) (models.SecretReference, bool) {
	name := strings.TrimPrefix(value, environmentReferencePrefix)
	if !environmentNamePattern.MatchString(name) {
		return models.SecretReference{}, false
	}
	return models.SecretReference{Kind: models.SecretReferenceKindEnvironment, Name: name, Raw: value}, true
}

// parseCommandReference handles the "!command" form.
func parseCommandReference(value string) (models.SecretReference, bool) {
	if strings.ContainsAny(value, "\n\r\x00") {
		return models.SecretReference{}, false
	}
	command := strings.TrimSpace(strings.TrimPrefix(value, commandReferencePrefix))
	if command == "" {
		return models.SecretReference{}, false
	}
	return models.SecretReference{Kind: models.SecretReferenceKindCommand, Command: command, Raw: value}, true
}

// RequireSecretReference fails with ErrInvalidInput when the value is not a secret reference.
// The error never contains the value.
func RequireSecretReference(field string, value string) error {
	if _, isReference := ParseSecretReference(value); !isReference {
		return apperrors.NewErrInvalidInput(field, literalSecretReason)
	}
	return nil
}
