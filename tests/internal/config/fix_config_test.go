package config_test

import (
	"errors"
	"testing"

	config "harness_cli/internal/config"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
)

// fixConfigSetEnvironment sets both fix budget variables for one test (empty means "not set").
func fixConfigSetEnvironment(t *testing.T, maxTries string, tokenBudget string) {
	t.Helper()
	t.Setenv(config.FixMaxTriesEnvName, maxTries)
	t.Setenv(config.FixTokenBudgetEnvName, tokenBudget)
}

// fixConfigExpectInvalidInput fails the test unless err is ErrInvalidInput for the field with the reason (exit 2).
func fixConfigExpectInvalidInput(t *testing.T, err error, expectedField string, expectedReason string) {
	t.Helper()

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) {
		t.Fatalf("expected ErrInvalidInput for %s, got %v", expectedField, err)
	}
	if invalidInput.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInput.Field)
	}
	if invalidInput.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, invalidInput.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T01 (R24, spec E05): unset gives 3 tries and 200000 tokens; a value that is not a whole number or is out of
// range is ErrInvalidInput naming the variable.
func TestLoadFixConfigReadsDefaultsAndRejectsBadValues(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		fixConfigSetEnvironment(t, "", "")

		fixConfig, err := config.LoadFixConfig()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedConfig := types.FixConfig{MaxTries: 3, TokenBudget: 200000}
		if fixConfig != expectedConfig {
			t.Errorf("expected %+v, got %+v", expectedConfig, fixConfig)
		}
		if config.DefaultFixMaxTries != 3 || config.DefaultFixTokenBudget != 200000 || config.MaxFixTriesLimit != 10 || config.MinFixTokenBudget != 1000 || config.MaxFixTokenBudget != 10000000 {
			t.Errorf("unexpected limits %d %d %d %d %d", config.DefaultFixMaxTries, config.DefaultFixTokenBudget, config.MaxFixTriesLimit, config.MinFixTokenBudget, config.MaxFixTokenBudget)
		}
	})

	t.Run("set values", func(t *testing.T) {
		fixConfigSetEnvironment(t, "5", "50000")

		fixConfig, err := config.LoadFixConfig()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if fixConfig != (types.FixConfig{MaxTries: 5, TokenBudget: 50000}) {
			t.Errorf("expected 5 tries and 50000 tokens, got %+v", fixConfig)
		}
	})

	badValues := []struct {
		name           string
		maxTries       string
		tokenBudget    string
		expectedField  string
		expectedReason string
	}{
		{name: "tries not a number", maxTries: "abc", expectedField: "FORGE_FIX_MAX_TRIES", expectedReason: "must be a whole number"},
		{name: "tries above ten", maxTries: "11", expectedField: "FORGE_FIX_MAX_TRIES", expectedReason: "must be between 0 and 10"},
		{name: "tries below zero", maxTries: "-1", expectedField: "FORGE_FIX_MAX_TRIES", expectedReason: "must be between 0 and 10"},
		{name: "tokens below the minimum", tokenBudget: "999", expectedField: "FORGE_FIX_TOKEN_BUDGET", expectedReason: "must be between 1000 and 10000000"},
		{name: "tokens above the maximum", tokenBudget: "10000001", expectedField: "FORGE_FIX_TOKEN_BUDGET", expectedReason: "must be between 1000 and 10000000"},
		{name: "tokens not a number", tokenBudget: "abc", expectedField: "FORGE_FIX_TOKEN_BUDGET", expectedReason: "must be a whole number"},
	}
	for _, testCase := range badValues {
		t.Run(testCase.name, func(t *testing.T) {
			fixConfigSetEnvironment(t, testCase.maxTries, testCase.tokenBudget)

			_, err := config.LoadFixConfig()

			fixConfigExpectInvalidInput(t, err, testCase.expectedField, testCase.expectedReason)
		})
	}
}

// T39 (R24; edge cases E04, E05, E06): the range edges are accepted, blank means default, only plain whole numbers
// parse (as strconv.Atoi reads them), an overflowing number is ErrInvalidInput, and with both variables bad the
// tries variable is reported first.
func TestLoadFixConfigAcceptsBoundariesAndReadsOnlyWholeNumbers(t *testing.T) {
	goodValues := []struct {
		name           string
		maxTries       string
		tokenBudget    string
		expectedConfig types.FixConfig
	}{
		{name: "lowest values", maxTries: "0", tokenBudget: "1000", expectedConfig: types.FixConfig{MaxTries: 0, TokenBudget: 1000}},
		{name: "highest values", maxTries: "10", tokenBudget: "10000000", expectedConfig: types.FixConfig{MaxTries: 10, TokenBudget: 10000000}},
		{name: "a plus sign", maxTries: "+3", expectedConfig: types.FixConfig{MaxTries: 3, TokenBudget: 200000}},
		{name: "a leading zero", maxTries: "03", expectedConfig: types.FixConfig{MaxTries: 3, TokenBudget: 200000}},
	}
	for _, testCase := range goodValues {
		t.Run(testCase.name, func(t *testing.T) {
			fixConfigSetEnvironment(t, testCase.maxTries, testCase.tokenBudget)

			fixConfig, err := config.LoadFixConfig()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if fixConfig != testCase.expectedConfig {
				t.Errorf("expected %+v, got %+v", testCase.expectedConfig, fixConfig)
			}
		})
	}

	badValues := []struct {
		name           string
		maxTries       string
		tokenBudget    string
		expectedField  string
		expectedReason string
	}{
		{name: "tries with spaces", maxTries: " 3", expectedField: "FORGE_FIX_MAX_TRIES", expectedReason: "must be a whole number"},
		{name: "tries as a decimal", maxTries: "3.0", expectedField: "FORGE_FIX_MAX_TRIES", expectedReason: "must be a whole number"},
		{name: "tries only spaces", maxTries: "   ", expectedField: "FORGE_FIX_MAX_TRIES", expectedReason: "must be a whole number"},
		{name: "tokens overflow", tokenBudget: "99999999999999999999", expectedField: "FORGE_FIX_TOKEN_BUDGET", expectedReason: "must be a whole number"},
		{name: "both bad reports tries first", maxTries: "abc", tokenBudget: "abc", expectedField: "FORGE_FIX_MAX_TRIES", expectedReason: "must be a whole number"},
	}
	for _, testCase := range badValues {
		t.Run(testCase.name, func(t *testing.T) {
			fixConfigSetEnvironment(t, testCase.maxTries, testCase.tokenBudget)

			_, err := config.LoadFixConfig()

			fixConfigExpectInvalidInput(t, err, testCase.expectedField, testCase.expectedReason)
		})
	}
}
