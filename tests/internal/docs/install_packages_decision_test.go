package docs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T-ADR (S01-151): installing packages in the project folder is a new thing for Forge, so an ADR records it. It
// covers the Python environment, and `npm ci` for the helper and the Agent SDK.
func TestDecisionRecordForInstallingPackagesInTheProjectExists(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "decisions", "0010-install-packages-in-the-project.md")

	content, err := os.ReadFile(path)

	if err != nil {
		t.Fatalf("the ADR is missing: %v", err)
	}
	text := string(content)
	for _, wanted := range []string{".venv", "npm ci", "uv"} {
		if !strings.Contains(text, wanted) {
			t.Errorf("the ADR does not mention %q", wanted)
		}
	}
}
