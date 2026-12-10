package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

// printIndentedJSON prints one value as JSON indented by two spaces, then a line break. Every `--json` output goes
// through it. The write error is returned, so a full disk or a closed pipe never ends a command with exit 0.
func printIndentedJSON(output io.Writer, value any) error {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", encoded)
	return err
}
