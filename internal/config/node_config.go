package config

import (
	"os"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
)

// NodeCommandEnvName names the variable that says which program runs generated TypeScript.
const NodeCommandEnvName = "FORGE_NODE_COMMAND"

// DefaultNodeCommand is the program used when FORGE_NODE_COMMAND is blank.
const DefaultNodeCommand = "node"

// NodeCheckTimeout is how long `node src/main.ts --check` may run after a compile.
// It is not an environment variable on purpose: 06-contracts §4 lists none for it.
const NodeCheckTimeout = 60 * time.Second

// nodeCommandLineBreakReason is the reason given when FORGE_NODE_COMMAND holds a NUL byte or a line break.
const nodeCommandLineBreakReason = "must not contain a NUL byte or a line break"

// NodeConfig says which program runs generated TypeScript.
type NodeConfig struct {
	// Command is the program name or path, used as one word (never split on spaces).
	Command string
}

// LoadNodeConfig reads FORGE_NODE_COMMAND (blank → "node").
func LoadNodeConfig() (NodeConfig, error) {
	commandValue := os.Getenv(NodeCommandEnvName)
	if strings.TrimSpace(commandValue) == "" {
		return NodeConfig{Command: DefaultNodeCommand}, nil
	}
	if strings.ContainsAny(commandValue, "\x00\r\n") {
		return NodeConfig{}, sharederrors.NewErrInvalidInput(NodeCommandEnvName, nodeCommandLineBreakReason)
	}
	return NodeConfig{Command: commandValue}, nil
}
