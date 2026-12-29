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

// pythonCheckPassedVariables are, with the system folders of Windows, the only variables of Forge's environment that the
// load check, the step tests and the sample runs of a Python product get. They run builder-written Python that has not
// been tested yet, so it must not see API keys or other secrets. PYTHONPATH and VIRTUAL_ENV are left out too, because
// they can load packages from outside the export's own environment.
var pythonCheckPassedVariables = []string{"PATH", "HOME", "LANG", "TMPDIR"}

// pythonWindowsPassedVariables are the system folders Windows needs to start a program; they are not network settings.
var pythonWindowsPassedVariables = []string{"SYSTEMROOT", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "PATHEXT", "TEMP", "TMP"}

// pythonCheckFixedVariables are always set for those runs: no .pyc files land in the export.
var pythonCheckFixedVariables = []string{"PYTHONDONTWRITEBYTECODE=1"}

// pythonStartPassedVariables are the variables of the short start: the harmless check variables and the system folders
// of Windows, without PYTHONDONTWRITEBYTECODE (the next start is faster) and without any network setting.
var pythonStartPassedVariables = append(append([]string{}, pythonCheckPassedVariables...), pythonWindowsPassedVariables...)

// pythonInstallPassedVariables are passed on top when Forge looks for a Python or installs packages: where the user's
// proxy, certificates, package index and uv folders are. Installed packages can run code, so API keys stay out, and
// so do settings such as PIP_USER and PIP_TARGET that would send the packages somewhere else.
var pythonInstallPassedVariables = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "REQUESTS_CA_BUNDLE", "PIP_CERT", "PIP_INDEX_URL", "PIP_CONFIG_FILE",
	"UV_DEFAULT_INDEX", "UV_INDEX_URL", "UV_CONFIG_FILE", "UV_CACHE_DIR", "UV_PYTHON_INSTALL_DIR", "UV_NATIVE_TLS",
	"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME",
	"SYSTEMROOT", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "PATHEXT", "TEMP", "TMP",
}

// LoadPythonConfig reads FORGE_PYTHON_COMMAND (blank → "python3", and no forced command).
func LoadPythonConfig() (types.PythonConfig, error) {
	pythonConfig := types.PythonConfig{
		Command:            DefaultPythonCommand,
		CheckEnvironment:   append(passedVariables(pythonStartPassedVariables), pythonCheckFixedVariables...),
		InstallEnvironment: append(passedVariables(pythonCheckPassedVariables), passedVariables(pythonInstallPassedVariables)...),
		StartEnvironment:   passedVariables(pythonStartPassedVariables),
	}
	commandValue := os.Getenv(PythonCommandEnvName)
	if strings.TrimSpace(commandValue) == "" {
		return pythonConfig, nil
	}
	if strings.ContainsAny(commandValue, "\x00\r\n") {
		return types.PythonConfig{}, sharederrors.NewErrInvalidInput(PythonCommandEnvName, nodeCommandLineBreakReason)
	}
	pythonConfig.Command = commandValue
	pythonConfig.ForcedCommand = commandValue
	return pythonConfig, nil
}

// passedVariables copies the named variables that are set in Forge's own environment.
func passedVariables(names []string) []string {
	environment := []string{}
	for _, name := range names {
		if value, isSet := os.LookupEnv(name); isSet {
			environment = append(environment, name+"="+value)
		}
	}
	return environment
}
