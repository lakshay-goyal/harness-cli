package validators

import (
	"regexp"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

const (
	environmentReferencePrefix = "$"
	commandReferencePrefix     = "!"
	literalSecretReason        = "must be a secret reference ($NAME or !command), not a literal value"
)

// CredentialKeySuffixes lists, space-separated, the credential names PRD §14 ("logs and reports are
// redacted") needs on top of spec S13's key lists (rule 12, R14): env-style names like DB_PASSWORD or
// OPENAI_API_KEY. Orchestrator decision 2026-12-09 (D44), review F03. It is the one home of this list.
const CredentialKeySuffixes = "password passwd secret secret_key secret_access_key api_key apikey " +
	"access_token refresh_token auth_token token private_key client_secret credentials"

// credentialKeySeparator joins the words of a normalised key name.
const credentialKeySeparator = "_"

// environmentNamePattern is the portable shell rule for variable names.
var environmentNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// ParseSecretReference reads "$NAME" or "!command". It returns false for anything else.
func ParseSecretReference(value string) (sharedmodels.SecretReference, bool) {
	if strings.HasPrefix(value, environmentReferencePrefix) {
		return parseEnvironmentReference(value)
	}
	if strings.HasPrefix(value, commandReferencePrefix) {
		return parseCommandReference(value)
	}
	return sharedmodels.SecretReference{}, false
}

// parseEnvironmentReference handles the "$NAME" form.
func parseEnvironmentReference(value string) (sharedmodels.SecretReference, bool) {
	name := strings.TrimPrefix(value, environmentReferencePrefix)
	if !environmentNamePattern.MatchString(name) {
		return sharedmodels.SecretReference{}, false
	}
	return sharedmodels.SecretReference{Kind: sharedmodels.SecretReferenceKindEnvironment, Name: name, Raw: value}, true
}

// parseCommandReference handles the "!command" form.
func parseCommandReference(value string) (sharedmodels.SecretReference, bool) {
	if strings.ContainsAny(value, "\n\r\x00") {
		return sharedmodels.SecretReference{}, false
	}
	command := strings.TrimSpace(strings.TrimPrefix(value, commandReferencePrefix))
	if command == "" {
		return sharedmodels.SecretReference{}, false
	}
	return sharedmodels.SecretReference{Kind: sharedmodels.SecretReferenceKindCommand, Command: command, Raw: value}, true
}

// RequireSecretReference fails with ErrInvalidInput when the value is not a secret reference.
// The error never contains the value.
func RequireSecretReference(field string, value string) error {
	if _, isReference := ParseSecretReference(value); !isReference {
		return sharederrors.NewErrInvalidInput(field, literalSecretReason)
	}
	return nil
}

// IsEnvironmentName reports whether name is a portable shell variable name: a letter or "_", then letters, digits
// or "_".
func IsEnvironmentName(name string) bool {
	return environmentNamePattern.MatchString(name)
}

// IsCredentialKeyName says whether a key name is one of CredentialKeySuffixes, or ends with "_" and one of
// them, after lower-casing and turning "-" and "." into "_". So "github-token" counts and "tokens_used" does not.
func IsCredentialKeyName(key string) bool {
	normalised := strings.ToLower(key)
	normalised = strings.ReplaceAll(normalised, "-", credentialKeySeparator)
	normalised = strings.ReplaceAll(normalised, ".", credentialKeySeparator)
	for _, suffix := range strings.Fields(CredentialKeySuffixes) {
		if normalised == suffix || strings.HasSuffix(normalised, credentialKeySeparator+suffix) {
			return true
		}
	}
	return false
}
