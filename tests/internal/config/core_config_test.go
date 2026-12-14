package config_test

import (
	"errors"
	"testing"

	config "harness_cli/internal/config"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
)

// setCoreEnvironment sets the four core variables for one test (empty means "not set").
func setCoreEnvironment(t *testing.T, core string, scriptPath string, builderModel string, helperModel string) {
	t.Helper()
	t.Setenv(config.CoreEnvName, core)
	t.Setenv(config.CoreScriptEnvName, scriptPath)
	t.Setenv(config.BuilderModelEnvName, builderModel)
	t.Setenv(config.HelperModelEnvName, helperModel)
}

// T05 (R02, edge cases E17, E31): unset or empty values take the defaults; set values come back unchanged.
func TestLoadCoreConfigUsesDefaultsForUnsetOrEmptyValues(t *testing.T) {
	testCases := []struct {
		name           string
		core           string
		scriptPath     string
		builderModel   string
		helperModel    string
		expectedConfig types.CoreConfig
	}{
		{
			name:           "nothing set gives every default",
			expectedConfig: types.CoreConfig{Core: "sidecar-ts", ScriptPath: "", BuilderModel: "claude-opus-5-5", HelperModel: "claude-haiku-5-5"},
		},
		{
			name:           "an empty builder model gives the default (E17)",
			core:           "sidecar-py",
			helperModel:    "claude-x-helper",
			expectedConfig: types.CoreConfig{Core: "sidecar-py", ScriptPath: "", BuilderModel: config.DefaultBuilderModel, HelperModel: "claude-x-helper"},
		},
		{
			name:           "set values come back unchanged",
			core:           "scripted",
			scriptPath:     "testdata/my script.json",
			builderModel:   "claude-x",
			helperModel:    "claude-y",
			expectedConfig: types.CoreConfig{Core: config.CoreScripted, ScriptPath: "testdata/my script.json", BuilderModel: "claude-x", HelperModel: "claude-y"},
		},
		{
			name:           "models are not trimmed (E31)",
			builderModel:   " claude-x ",
			helperModel:    "claude-y ",
			expectedConfig: types.CoreConfig{Core: config.DefaultCore, ScriptPath: "", BuilderModel: " claude-x ", HelperModel: "claude-y "},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setCoreEnvironment(t, testCase.core, testCase.scriptPath, testCase.builderModel, testCase.helperModel)

			coreConfig, err := config.LoadCoreConfig()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if coreConfig != testCase.expectedConfig {
				t.Errorf("expected %+v, got %+v", testCase.expectedConfig, coreConfig)
			}
		})
	}
}

// T06 (R03, edge cases E15, E16): a bad core name or a blank script for the scripted core is ErrInvalidInput.
func TestLoadCoreConfigRejectsBadCoreSettings(t *testing.T) {
	const coreReason = "must be one of sidecar-ts, sidecar-py, scripted"
	const scriptReason = "is required when FORGE_CORE is scripted"
	testCases := []struct {
		name           string
		core           string
		scriptPath     string
		expectedField  string
		expectedReason string
	}{
		{name: "other letter case (E15)", core: "Scripted", scriptPath: "x.json", expectedField: "FORGE_CORE", expectedReason: coreReason},
		{name: "leading space is not trimmed (E15)", core: " scripted", scriptPath: "x.json", expectedField: "FORGE_CORE", expectedReason: coreReason},
		{name: "unknown core", core: "node", expectedField: "FORGE_CORE", expectedReason: coreReason},
		{name: "scripted with an empty script", core: "scripted", scriptPath: "", expectedField: "FORGE_CORE_SCRIPT", expectedReason: scriptReason},
		{name: "scripted with a spaces-only script (E16)", core: "scripted", scriptPath: "  ", expectedField: "FORGE_CORE_SCRIPT", expectedReason: scriptReason},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setCoreEnvironment(t, testCase.core, testCase.scriptPath, "", "")

			_, err := config.LoadCoreConfig()

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q", testCase.expectedField, invalidInputError.Field)
			}
			if invalidInputError.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidInputError.Reason)
			}
		})
	}
}

// T46 (R03, edge case E32): the script setting matters only for the scripted core, and the file is not read here.
func TestLoadCoreConfigIgnoresTheScriptUnlessCoreIsScripted(t *testing.T) {
	testCases := []struct {
		name       string
		core       string
		scriptPath string
	}{
		{name: "sidecar-ts with a spaces-only script", core: config.CoreSidecarTypeScript, scriptPath: "  "},
		{name: "sidecar-py with a script that does not exist", core: config.CoreSidecarPython, scriptPath: "/no/such/script.json"},
		{name: "scripted with a script that does not exist", core: config.CoreScripted, scriptPath: "/no/such/script.json"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setCoreEnvironment(t, testCase.core, testCase.scriptPath, "", "")

			coreConfig, err := config.LoadCoreConfig()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if coreConfig.Core != testCase.core || coreConfig.ScriptPath != testCase.scriptPath {
				t.Errorf("expected core %q and script %q, got %+v", testCase.core, testCase.scriptPath, coreConfig)
			}
		})
	}
}
