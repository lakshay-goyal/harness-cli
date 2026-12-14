package types

import (
	"harness_cli/internal/models/sharedmodels"
)

// LiteralSecretFinder finds literal secrets in text. services.SecretScanner satisfies it.
// This package never imports services, so the finder is declared here (an import cycle otherwise).
type LiteralSecretFinder interface {
	FindLiteralSecrets(text string) []sharedmodels.SecretMatch
}
