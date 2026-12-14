package config

import "os"

// InternalCommandsEnvName is the environment switch the harness sets when it runs one of its own commands
// (the scheduler running `runs start`, a bench task running `exec`). Without it the CLI exposes only the agent
// session and `forge login`; the phase and scripting commands are not registered for users.
const (
	InternalCommandsEnvName  = "FORGE_INTERNAL_COMMANDS"
	InternalCommandsEnvValue = "1"
)

// InternalCommandsEnabled reports whether this process was started by the harness itself and may use the
// internal pipeline and scripting commands.
func InternalCommandsEnabled() bool {
	return os.Getenv(InternalCommandsEnvName) == InternalCommandsEnvValue
}
