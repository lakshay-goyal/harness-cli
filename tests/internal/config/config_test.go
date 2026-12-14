package config_test

import (
	"errors"
	"testing"
	"time"

	config "harness_cli/internal/config"

	"harness_cli/internal/apperrors/sharederrors"
)

func TestLoadUsesDefaultsWhenNothingIsSet(t *testing.T) {
	t.Setenv(config.ForgeDirectoryEnvName, "")
	t.Setenv(config.LogLevelEnvName, "")

	appConfig, err := config.Load()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if appConfig.ForgeDirectory != config.DefaultForgeDirectory {
		t.Errorf("expected forge directory %q, got %q", config.DefaultForgeDirectory, appConfig.ForgeDirectory)
	}
	if appConfig.LogLevel != config.DefaultLogLevel {
		t.Errorf("expected log level %q, got %q", config.DefaultLogLevel, appConfig.LogLevel)
	}
}

func TestLoadReadsEnvironmentVariables(t *testing.T) {
	t.Setenv(config.ForgeDirectoryEnvName, "/tmp/my-forge")
	t.Setenv(config.LogLevelEnvName, "debug")

	appConfig, err := config.Load()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if appConfig.ForgeDirectory != "/tmp/my-forge" {
		t.Errorf("expected forge directory from env, got %q", appConfig.ForgeDirectory)
	}
	if appConfig.LogLevel != "debug" {
		t.Errorf("expected log level from env, got %q", appConfig.LogLevel)
	}
}

func TestLoadRejectsUnknownLogLevel(t *testing.T) {
	t.Setenv(config.LogLevelEnvName, "loud")

	_, err := config.Load()

	if err == nil {
		t.Fatal("expected an error for an unknown log level, got nil")
	}
}

// T25 (R15, E22, edge case E38): FORGE_PROJECT_DIR defaults to "." and is otherwise taken as given.
func TestLoadReadsTheProjectDirectory(t *testing.T) {
	testCases := []struct {
		name                     string
		environmentValue         string
		expectedProjectDirectory string
	}{
		{name: "unset or empty gives the default", environmentValue: "", expectedProjectDirectory: config.DefaultProjectDirectory},
		{name: "relative folder", environmentValue: "out/project", expectedProjectDirectory: "out/project"},
		{name: "absolute folder with a space", environmentValue: "/tmp/my project", expectedProjectDirectory: "/tmp/my project"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(config.ForgeDirectoryEnvName, "")
			t.Setenv(config.LogLevelEnvName, "")
			t.Setenv(config.ProjectDirectoryEnvName, testCase.environmentValue)

			appConfig, err := config.Load()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if appConfig.ProjectDirectory != testCase.expectedProjectDirectory {
				t.Errorf("expected project directory %q, got %q", testCase.expectedProjectDirectory, appConfig.ProjectDirectory)
			}
			if appConfig.ForgeDirectory != config.DefaultForgeDirectory {
				t.Errorf("expected FORGE_DIR to stay %q, got %q", config.DefaultForgeDirectory, appConfig.ForgeDirectory)
			}
		})
	}
	if config.DefaultProjectDirectory != "." || config.ProjectDirectoryEnvName != "FORGE_PROJECT_DIR" {
		t.Errorf("expected default \".\" and name FORGE_PROJECT_DIR, got %q and %q", config.DefaultProjectDirectory, config.ProjectDirectoryEnvName)
	}
}

// Test-only variable names, so these tests never collide with a real Forge setting.
const (
	testIntEnvName      = "FORGE_TEST_WORKER_LIMIT"
	testDurationEnvName = "FORGE_SIDECAR_TIMEOUT"
	testChoiceEnvName   = "FORGE_TEST_CORE"
)

// testChoices is the allowed list used by the choice reader tests.
var testChoices = []string{"sidecar-ts", "sidecar-py", "scripted"}

// T26 (R16): each shared reader returns its default when unset and parses a good value.
func TestSharedEnvReadersReturnDefaultsAndParseValues(t *testing.T) {
	t.Run("int", func(t *testing.T) {
		t.Setenv(testIntEnvName, "")
		defaultValue, defaultError := config.ReadIntEnvOrDefault(testIntEnvName, 4)
		t.Setenv(testIntEnvName, "12")

		parsedValue, parseError := config.ReadIntEnvOrDefault(testIntEnvName, 4)

		if defaultError != nil || defaultValue != 4 {
			t.Errorf("expected default 4, got %d and %v", defaultValue, defaultError)
		}
		if parseError != nil || parsedValue != 12 {
			t.Errorf("expected 12, got %d and %v", parsedValue, parseError)
		}
	})

	t.Run("duration", func(t *testing.T) {
		t.Setenv(testDurationEnvName, "")
		defaultValue, defaultError := config.ReadDurationEnvOrDefault(testDurationEnvName, 30*time.Second)
		t.Setenv(testDurationEnvName, "90s")

		parsedValue, parseError := config.ReadDurationEnvOrDefault(testDurationEnvName, 30*time.Second)

		if defaultError != nil || defaultValue != 30*time.Second {
			t.Errorf("expected default 30s, got %v and %v", defaultValue, defaultError)
		}
		if parseError != nil || parsedValue != 90*time.Second {
			t.Errorf("expected 90s, got %v and %v", parsedValue, parseError)
		}
	})

	t.Run("choice", func(t *testing.T) {
		t.Setenv(testChoiceEnvName, "")
		defaultValue, defaultError := config.ReadChoiceEnvOrDefault(testChoiceEnvName, "sidecar-ts", testChoices)
		t.Setenv(testChoiceEnvName, "scripted")

		parsedValue, parseError := config.ReadChoiceEnvOrDefault(testChoiceEnvName, "sidecar-ts", testChoices)

		if defaultError != nil || defaultValue != "sidecar-ts" {
			t.Errorf("expected default sidecar-ts, got %q and %v", defaultValue, defaultError)
		}
		if parseError != nil || parsedValue != "scripted" {
			t.Errorf("expected scripted, got %q and %v", parsedValue, parseError)
		}
	})
}

// readAnyEnvReader calls the reader named by readerKind and returns only its error.
func readAnyEnvReader(readerKind string, variableName string) error {
	switch readerKind {
	case "int":
		_, err := config.ReadIntEnvOrDefault(variableName, 4)
		return err
	case "duration":
		_, err := config.ReadDurationEnvOrDefault(variableName, 30*time.Second)
		return err
	default:
		_, err := config.ReadChoiceEnvOrDefault(variableName, "sidecar-ts", testChoices)
		return err
	}
}

// envReaderErrorCase is one bad value for one shared reader.
type envReaderErrorCase struct {
	name           string
	readerKind     string
	variableName   string
	value          string
	expectedReason string
}

// expectInvalidInputForVariable checks the error is ErrInvalidInput for the variable, with exit code 2.
func expectInvalidInputForVariable(t *testing.T, err error, testCase envReaderErrorCase) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != testCase.variableName {
		t.Errorf("expected field %q, got %q", testCase.variableName, invalidInputError.Field)
	}
	if invalidInputError.Reason != testCase.expectedReason {
		t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidInputError.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
	}
}

const (
	wholeNumberReason      = "must be a whole number"
	positiveDurationReason = "must be a positive duration such as 30s"
	testChoiceReason       = "must be one of sidecar-ts, sidecar-py, scripted"
)

// T27 (R16, E23-E25): a bad value returns ErrInvalidInput naming the variable, exit 2.
func TestSharedEnvReadersRejectBadValuesNamingTheVariable(t *testing.T) {
	testCases := []envReaderErrorCase{
		{name: "duration not parseable", readerKind: "duration", variableName: testDurationEnvName, value: "abc", expectedReason: positiveDurationReason},
		{name: "duration zero", readerKind: "duration", variableName: testDurationEnvName, value: "0s", expectedReason: positiveDurationReason},
		{name: "int with a fraction", readerKind: "int", variableName: testIntEnvName, value: "3.5", expectedReason: wholeNumberReason},
		{name: "choice not allowed", readerKind: "choice", variableName: testChoiceEnvName, value: "sidecar-go", expectedReason: testChoiceReason},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(testCase.variableName, testCase.value)

			err := readAnyEnvReader(testCase.readerKind, testCase.variableName)

			expectInvalidInputForVariable(t, err, testCase)
		})
	}
}

// T48 (R16, edge case E40): values are not trimmed or case-folded, negative durations and overflowing ints are rejected.
func TestSharedEnvReadersRejectBoundaryValues(t *testing.T) {
	testCases := []envReaderErrorCase{
		{name: "int that overflows", readerKind: "int", variableName: testIntEnvName, value: "99999999999999999999", expectedReason: wholeNumberReason},
		{name: "int of spaces", readerKind: "int", variableName: testIntEnvName, value: " ", expectedReason: wholeNumberReason},
		{name: "negative duration", readerKind: "duration", variableName: testDurationEnvName, value: "-5s", expectedReason: positiveDurationReason},
		{name: "duration of spaces", readerKind: "duration", variableName: testDurationEnvName, value: " ", expectedReason: positiveDurationReason},
		{name: "choice in upper case", readerKind: "choice", variableName: testChoiceEnvName, value: "SCRIPTED", expectedReason: testChoiceReason},
		{name: "choice with spaces around", readerKind: "choice", variableName: testChoiceEnvName, value: " scripted ", expectedReason: testChoiceReason},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(testCase.variableName, testCase.value)

			err := readAnyEnvReader(testCase.readerKind, testCase.variableName)

			expectInvalidInputForVariable(t, err, testCase)
		})
	}
}

// T28 (R16): FORGE_LOG_LEVEL keeps its exact message after moving to readChoiceEnvOrDefault.
func TestLoadWithBadLogLevelKeepsItsMessage(t *testing.T) {
	t.Setenv(config.LogLevelEnvName, "loud")

	_, err := config.Load()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if err.Error() != "invalid FORGE_LOG_LEVEL: must be one of debug, info, warn, error" {
		t.Errorf("expected the message to stay the same, got %q", err.Error())
	}
}
