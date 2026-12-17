package config_test

import (
	"strings"
	"testing"

	config "harness_cli/internal/config"
)

// T5 (S01-103, S01-149): PYTHONPATH and VIRTUAL_ENV of the user's shell can load other packages, so the load check
// never gets them, even when they are set.
func TestLoadPythonConfigNeverPassesPythonPathOrVirtualEnv(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("PYTHONPATH", "/users/stuff")
	t.Setenv("VIRTUAL_ENV", "/users/venv")
	t.Setenv(config.PythonCommandEnvName, "")

	pythonConfig, err := config.LoadPythonConfig()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, entry := range pythonConfig.CheckEnvironment {
		if strings.HasPrefix(entry, "PYTHONPATH=") || strings.HasPrefix(entry, "VIRTUAL_ENV=") {
			t.Errorf("the check environment must not hold %q", entry)
		}
	}
}
