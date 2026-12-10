// Package config loads the settings Forge needs to run.
//
// Settings come from environment variables with safe defaults, so the CLI
// works with zero setup.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
)

// Default values used when an environment variable is not set.
const (
	DefaultForgeDirectory = ".forge"
	DefaultLogLevel       = "warn"
	// DefaultProjectDirectory is the working folder: compiled output goes next to where forge runs.
	DefaultProjectDirectory = "."
)

// Environment variable names that override the defaults.
const (
	ForgeDirectoryEnvName = "FORGE_DIR"
	LogLevelEnvName       = "FORGE_LOG_LEVEL"
	// ProjectDirectoryEnvName names the folder for compiled output. Like FORGE_DIR it is
	// relative to the working folder; one is never placed inside the other.
	ProjectDirectoryEnvName = "FORGE_PROJECT_DIR"
)

// Reasons the shared readers give when a value cannot be used.
const (
	notAWholeNumberReason      = "must be a whole number"
	notAPositiveDurationReason = "must be a positive duration such as 30s"
	choiceReasonStart          = "must be one of "
)

// allowedLogLevels lists every value FORGE_LOG_LEVEL may have.
var allowedLogLevels = []string{"debug", "info", "warn", "error"}

// Config is every setting the application reads at startup.
type Config struct {
	// ForgeDirectory is the folder where Forge keeps its files (state.json, specs...).
	ForgeDirectory string
	// ProjectDirectory is the folder for compiled output (src/, tests/, package.json, forge.lock).
	ProjectDirectory string
	// LogLevel is one of: debug, info, warn, error.
	LogLevel string
}

// Load reads the configuration from environment variables.
func Load() (Config, error) {
	logLevel, err := readChoiceEnvOrDefault(LogLevelEnvName, DefaultLogLevel, allowedLogLevels)
	if err != nil {
		return Config{}, err
	}

	appConfig := Config{
		ForgeDirectory:   readEnvOrDefault(ForgeDirectoryEnvName, DefaultForgeDirectory),
		ProjectDirectory: readEnvOrDefault(ProjectDirectoryEnvName, DefaultProjectDirectory),
		LogLevel:         logLevel,
	}
	return appConfig, nil
}

// readEnvOrDefault returns the environment variable value, or the default when it is empty.
func readEnvOrDefault(name string, defaultValue string) string {
	value := os.Getenv(name)
	if value == "" {
		return defaultValue
	}
	return value
}

// readIntEnvOrDefault returns the variable as a whole number, or the default when it is empty.
// A value that is not a whole number is ErrInvalidInput naming the variable.
func readIntEnvOrDefault(name string, defaultValue int) (int, error) {
	value := os.Getenv(name)
	if value == "" {
		return defaultValue, nil
	}

	number, err := strconv.Atoi(value)
	if err != nil {
		return 0, sharederrors.NewErrInvalidInput(name, notAWholeNumberReason)
	}
	return number, nil
}

// readDurationEnvOrDefault returns the variable as a duration such as "30s", or the default
// when it is empty. A value that does not parse, or is zero or negative, is ErrInvalidInput.
func readDurationEnvOrDefault(name string, defaultValue time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return defaultValue, nil
	}

	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, sharederrors.NewErrInvalidInput(name, notAPositiveDurationReason)
	}
	return duration, nil
}

// readChoiceEnvOrDefault returns the variable when it is one of allowedValues, or the default
// when it is empty. Any other value (including other letter case or spaces) is ErrInvalidInput.
func readChoiceEnvOrDefault(name string, defaultValue string, allowedValues []string) (string, error) {
	value := readEnvOrDefault(name, defaultValue)

	if !isOneOf(value, allowedValues) {
		return "", sharederrors.NewErrInvalidInput(name, choiceReasonStart+strings.Join(allowedValues, ", "))
	}
	return value, nil
}

// isOneOf reports whether value is exactly one of allowedValues.
func isOneOf(value string, allowedValues []string) bool {
	for _, allowedValue := range allowedValues {
		if value == allowedValue {
			return true
		}
	}
	return false
}
