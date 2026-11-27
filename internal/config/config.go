// Package config loads the settings Forge needs to run.
//
// Settings come from environment variables with safe defaults, so the CLI
// works with zero setup.
package config

import (
	"os"

	"harness_cli/internal/apperrors"
)

// Default values used when an environment variable is not set.
const (
	DefaultForgeDirectory = ".forge"
	DefaultLogLevel       = "warn"
)

// Environment variable names that override the defaults.
const (
	ForgeDirectoryEnvName = "FORGE_DIR"
	LogLevelEnvName       = "FORGE_LOG_LEVEL"
)

// allowedLogLevels lists every value FORGE_LOG_LEVEL may have.
var allowedLogLevels = []string{"debug", "info", "warn", "error"}

// Config is every setting the application reads at startup.
type Config struct {
	// ForgeDirectory is the folder where Forge keeps its files (state.json, specs...).
	ForgeDirectory string
	// LogLevel is one of: debug, info, warn, error.
	LogLevel string
}

// Load reads the configuration from environment variables.
func Load() (Config, error) {
	appConfig := Config{
		ForgeDirectory: readEnvOrDefault(ForgeDirectoryEnvName, DefaultForgeDirectory),
		LogLevel:       readEnvOrDefault(LogLevelEnvName, DefaultLogLevel),
	}

	if !isAllowedLogLevel(appConfig.LogLevel) {
		return Config{}, apperrors.NewErrInvalidInput(LogLevelEnvName, "must be one of debug, info, warn, error")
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

// isAllowedLogLevel reports whether the level is one Forge understands.
func isAllowedLogLevel(level string) bool {
	for _, allowedLevel := range allowedLogLevels {
		if level == allowedLevel {
			return true
		}
	}
	return false
}
