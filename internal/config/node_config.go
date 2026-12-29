package config

import (
	"os"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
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

// nodeCheckPassedVariables are the only variables of Forge's environment a run gets that tests generated TypeScript. A
// model has just written that code, so it must not see API keys or other secrets of the user's shell. FORGE_DIR is only
// a folder name; without it the run would write its state somewhere else.
var nodeCheckPassedVariables = append(append([]string{}, pythonStartPassedVariables...), ForgeDirectoryEnvName)

// LoadNodeConfig reads FORGE_NODE_COMMAND (blank → "node").
func LoadNodeConfig() (types.NodeConfig, error) {
	nodeConfig := types.NodeConfig{Command: DefaultNodeCommand, CheckEnvironment: passedVariables(nodeCheckPassedVariables)}
	commandValue := os.Getenv(NodeCommandEnvName)
	if strings.TrimSpace(commandValue) == "" {
		return nodeConfig, nil
	}
	if strings.ContainsAny(commandValue, "\x00\r\n") {
		return types.NodeConfig{}, sharederrors.NewErrInvalidInput(NodeCommandEnvName, nodeCommandLineBreakReason)
	}
	nodeConfig.Command = commandValue
	return nodeConfig, nil
}
