package config_test

import (
	"errors"
	"strings"
	"testing"

	config "harness_cli/internal/config"

	"harness_cli/internal/apperrors/sharederrors"
)

func TestLoadPythonConfigReadsTheCommandOrDefaultsToPython3(t *testing.T) {
	testCases := []struct {
		name        string
		value       string
		wantCommand string
		wantInvalid bool
	}{
		{name: "blank means python3", value: "  ", wantCommand: "python3"},
		{name: "a path is kept as one word", value: "/opt/my python/bin/python3.12", wantCommand: "/opt/my python/bin/python3.12"},
		{name: "a line break is refused", value: "python3\nrm", wantInvalid: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(config.PythonCommandEnvName, testCase.value)

			pythonConfig, err := config.LoadPythonConfig()

			var invalidInput *sharederrors.ErrInvalidInput
			if testCase.wantInvalid {
				if !errors.As(err, &invalidInput) || invalidInput.Field != config.PythonCommandEnvName {
					t.Fatalf("want ErrInvalidInput on %s, got %v", config.PythonCommandEnvName, err)
				}
				return
			}
			if err != nil || pythonConfig.Command != testCase.wantCommand {
				t.Errorf("got %q, %v; want %q", pythonConfig.Command, err, testCase.wantCommand)
			}
		})
	}
}

// Review F12: the load check environment carries the harmless variables that are set, never a secret.
func TestLoadPythonConfigPassesOnlyHarmlessVariablesToTheCheck(t *testing.T) {
	t.Setenv("PATH", "/usr/bin")
	t.Setenv("OPENROUTER_API_KEY", "secret-value")
	t.Setenv(config.PythonCommandEnvName, "")

	pythonConfig, err := config.LoadPythonConfig()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	joined := strings.Join(pythonConfig.CheckEnvironment, "\n")
	if !strings.Contains(joined, "PATH=/usr/bin") || !strings.Contains(joined, "PYTHONDONTWRITEBYTECODE=1") {
		t.Errorf("expected PATH and PYTHONDONTWRITEBYTECODE, got %q", pythonConfig.CheckEnvironment)
	}
	if strings.Contains(joined, "secret-value") || strings.Contains(joined, "OPENROUTER_API_KEY") {
		t.Errorf("expected no secret in the check environment, got %q", pythonConfig.CheckEnvironment)
	}
}
