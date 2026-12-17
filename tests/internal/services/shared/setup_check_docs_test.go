package shared_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// T9: the Makefile has a setup target that runs npm ci in sidecars/typescript.
func TestMakefileHasSetupTarget(t *testing.T) {
	root := setupRepoRoot(t)
	content, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	text := string(content)
	if !strings.Contains(text, "setup:") || !strings.Contains(text, "sidecars/typescript") || !strings.Contains(text, "npm ci") {
		t.Errorf("Makefile lacks the setup target with npm ci in sidecars/typescript:\n%s", text)
	}
	if !strings.Contains(text, ".PHONY:") || !strings.Contains(text, "setup") {
		t.Error("Makefile .PHONY does not name setup")
	}
}

// T9: the README lists the requirements and the setup step, and says what Python is for.
func TestReadmeListsRequirementsAndSetupSteps(t *testing.T) {
	root := setupRepoRoot(t)
	content, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	text := string(content)
	for _, want := range []string{"Go", "Node 22.18", "Python", "make setup", "FORGE_CORE=sidecar-py", "finished workflow", "not possible"} {
		if !strings.Contains(text, want) {
			t.Errorf("README.md does not mention %q", want)
		}
	}
	if strings.Contains(text, "does not support agent.run") {
		t.Error("README.md still contains the old agent.run error")
	}
}

// T7: no shipped text says "does not support agent.run".
func TestNoShippedTextSaysDoesNotSupportAgentRun(t *testing.T) {
	root := setupRepoRoot(t)
	for _, path := range []string{
		filepath.Join(root, "internal", "apperrors", "sharederrors", "sidecar_errors.go"),
		filepath.Join(root, "internal", "assets", "agent", "system_prompt.md"),
	} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if strings.Contains(string(content), "does not support agent.run") {
			t.Errorf("%s contains does not support agent.run", path)
		}
	}
	content, err := os.ReadFile(filepath.Join(root, "internal", "assets", "agent", "system_prompt.md"))
	if err != nil {
		t.Fatalf("read system prompt: %v", err)
	}
	for _, want := range []string{"purpose", "Your OpenRouter key is already saved", "Forge uses this key for its own work"} {
		if !strings.Contains(string(content), want) {
			t.Errorf("system_prompt.md does not contain %q", want)
		}
	}
}

func setupRepoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot find this test file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "..", ".."))
}
