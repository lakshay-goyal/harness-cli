package config

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// Environment variable names, defaults and limits of the fix loop budget.
const (
	FixMaxTriesEnvName    = "FORGE_FIX_MAX_TRIES"
	FixTokenBudgetEnvName = "FORGE_FIX_TOKEN_BUDGET"
	DefaultFixMaxTries    = 3
	DefaultFixTokenBudget = 200000
	MaxFixTriesLimit      = 10
	MinFixTokenBudget     = 1000
	MaxFixTokenBudget     = 10000000
)

// minFixTries is the smallest tries value: 0 turns the fix loop off.
const minFixTries = 0

// FixConfig is the fix loop budget read from the environment.
type FixConfig struct {
	// MaxTries is how many times the builder may try to repair a failing node (0–10).
	MaxTries int
	// TokenBudget is how many builder tokens the whole loop may spend (1000–10000000).
	TokenBudget int
}

// LoadFixConfig reads the fix budget from the environment and checks the ranges.
// The tries variable is checked before the token variable.
func LoadFixConfig() (FixConfig, error) {
	maxTries, err := readIntEnvInRange(FixMaxTriesEnvName, DefaultFixMaxTries, minFixTries, MaxFixTriesLimit)
	if err != nil {
		return FixConfig{}, err
	}

	tokenBudget, err := readIntEnvInRange(FixTokenBudgetEnvName, DefaultFixTokenBudget, MinFixTokenBudget, MaxFixTokenBudget)
	if err != nil {
		return FixConfig{}, err
	}

	return FixConfig{MaxTries: maxTries, TokenBudget: tokenBudget}, nil
}

// readIntEnvInRange reads a whole number variable (or its default) and rejects a value outside lowest..highest.
func readIntEnvInRange(name string, defaultValue int, lowest int, highest int) (int, error) {
	number, err := ReadIntEnvOrDefault(name, defaultValue)
	if err != nil {
		return 0, err
	}
	if number < lowest || number > highest {
		return 0, sharederrors.NewErrInvalidInput(name, fmt.Sprintf("must be between %d and %d", lowest, highest))
	}
	return number, nil
}
