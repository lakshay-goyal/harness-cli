package build

import (
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/validators"
)

// guardSecretNames refuses a spec whose secrets hold anything but environment names. A value written into
// secrets by mistake would otherwise land in .env.example, which is safe to commit, and in the printed output.
// Blank entries are skipped: the spec check already reports them (W12).
func guardSecretNames(rawNames []string) error {
	for index, rawName := range rawNames {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		if !validators.IsEnvironmentName(name) {
			return builderrors.NewErrInvalidSecretName(index + 1)
		}
	}
	return nil
}
