package config

import (
	"os"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// PythonCommandEnvName names the variable that says which program runs exported Python projects
// (python, crewai and langgraph exports).
const PythonCommandEnvName = "FORGE_PYTHON_COMMAND"

// DefaultPythonCommand is the program used when FORGE_PYTHON_COMMAND is blank.
const DefaultPythonCommand = "python3"

// pythonCheckPassedVariables are the only variables of Forge's environment the export's load check gets. The check
// imports builder-ported Python that has not been tested yet, so it must not see API keys or other secrets.
var pythonCheckPassedVariables = []string{"PATH", "HOME", "LANG", "TMPDIR", "VIRTUAL_ENV", "PYTHONPATH"}

// pythonCheckFixedVariables are always set for the load check: no .pyc files land in the export.
var pythonCheckFixedVariables = []string{"PYTHONDONTWRITEBYTECODE=1"}

// LoadPythonConfig reads FORGE_PYTHON_COMMAND (blank → "python3").
func LoadPythonConfig() (types.PythonConfig, error) {
	commandValue := os.Getenv(PythonCommandEnvName)
	if strings.TrimSpace(commandValue) == "" {
		return types.PythonConfig{Command: DefaultPythonCommand, CheckEnvironment: pythonCheckEnvironment()}, nil
	}
	if strings.ContainsAny(commandValue, "\x00\r\n") {
		return types.PythonConfig{}, sharederrors.NewErrInvalidInput(PythonCommandEnvName, nodeCommandLineBreakReason)
	}
	return types.PythonConfig{Command: commandValue, CheckEnvironment: pythonCheckEnvironment()}, nil
}

// pythonCheckEnvironment copies the passed variables that are set, then adds the fixed ones.
func pythonCheckEnvironment() []string {
	environment := []string{}
	for _, name := range pythonCheckPassedVariables {
		if value, isSet := os.LookupEnv(name); isSet {
			environment = append(environment, name+"="+value)
		}
	}
	return append(environment, pythonCheckFixedVariables...)
}
