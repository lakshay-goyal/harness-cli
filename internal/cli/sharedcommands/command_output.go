package sharedcommands

import (
	"encoding/json"
	"fmt"
	"io"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/shared"
)

// PrintIndentedJSON prints one value as JSON indented by two spaces, then a line break. Every `--json` output goes
// through it. The write error is returned, so a full disk or a closed pipe never ends a command with exit 0.
func PrintIndentedJSON(output io.Writer, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", encoded)
	return err
}

// PrintErrorAndGetExitCode is the single place where errors reach the user. Secrets are redacted.
func PrintErrorAndGetExitCode(errorOutput io.Writer, err error) int {
	fmt.Fprintf(errorOutput, "Error: %s\n", shared.RedactText(err.Error(), nil))
	return sharederrors.ExitCodeFor(err)
}
