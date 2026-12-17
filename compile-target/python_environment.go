package compiletarget

import (
	"runtime"
	"strings"

	"harness_cli/internal/models/intakemodels"
)

// PythonEnvironmentFolder is the folder of a Python export that holds its own Python and packages. Forge never lists,
// hashes or cleans it.
const PythonEnvironmentFolder = ".venv"

// pythonReadyMarkFile is written last into an environment. Without it the environment was never finished: an install
// failed, or Forge was stopped half way. It holds the packages that were installed.
const pythonReadyMarkFile = "forge-ready.txt"

// pythonOwnerMarkFile is written into every environment folder that Forge may empty: it made that folder, or a person
// said yes to emptying it. It is there also while an install runs and after one that failed.
const pythonOwnerMarkFile = "forge-made.txt"

// CrewAIStorageFolder is the folder of a CrewAI export that CrewAI writes its own files into. Without it CrewAI
// writes into the user's home folder (D87).
const CrewAIStorageFolder = ".crewai"

// CrewAIStorageDirectory is that folder, relative to the Forge project folder.
const CrewAIStorageDirectory = ExportsFolder + "/" + intakemodels.FrameworkCrewAI + "/" + CrewAIStorageFolder

// Where an environment keeps its python program, inside PythonEnvironmentFolder.
const (
	pythonEnvironmentProgram        = "bin/python"
	pythonEnvironmentProgramWindows = "Scripts/python.exe"
	windowsSystemName               = "windows"
)

// Variables of the user's shell that can load packages from outside the environment.
const (
	pythonPathVariable         = "PYTHONPATH"
	virtualEnvironmentVariable = "VIRTUAL_ENV"
)

// crewAIStorageVariable moves CrewAI's own files. CrewAI uses a full path as it is.
const crewAIStorageVariable = "CREWAI_STORAGE_DIR"

// quietPythonVariables keep a start that only loads packages quiet: no telemetry, no tracing and no .env of the user.
var quietPythonVariables = []string{
	"CREWAI_DISABLE_TELEMETRY=true", "CREWAI_TRACING_ENABLED=false", "OTEL_SDK_DISABLED=true",
	"LANGCHAIN_TRACING_V2=false", "LANGSMITH_TRACING=false", "PYTHON_DOTENV_DISABLED=1",
}

// environmentNameEnd ends the name in a NAME=value entry.
const environmentNameEnd = "="

// PythonEnvironmentProgramPath is the python of an export's environment, relative to the export's folder:
// .venv/bin/python, or .venv/Scripts/python.exe on Windows.
func PythonEnvironmentProgramPath() string {
	if runtime.GOOS == windowsSystemName {
		return PythonEnvironmentFolder + "/" + pythonEnvironmentProgramWindows
	}
	return PythonEnvironmentFolder + "/" + pythonEnvironmentProgram
}

// PythonEnvironmentDirectoryOf is "exports/<framework>/.venv", relative to the project folder.
func PythonEnvironmentDirectoryOf(framework string) string {
	return ExportDirectoryOf(framework) + "/" + PythonEnvironmentFolder
}

// PythonEnvironmentProgramOf is the python of a framework's environment, relative to the project folder.
func PythonEnvironmentProgramOf(framework string) string {
	return ExportDirectoryOf(framework) + "/" + PythonEnvironmentProgramPath()
}

// PythonReadyMarkOf is the ready mark of a framework's environment, relative to the project folder.
func PythonReadyMarkOf(framework string) string {
	return PythonEnvironmentDirectoryOf(framework) + "/" + pythonReadyMarkFile
}

// PythonOwnerMarkOf is the owner mark of a framework's environment, relative to the project folder.
func PythonOwnerMarkOf(framework string) string {
	return PythonEnvironmentDirectoryOf(framework) + "/" + pythonOwnerMarkFile
}

// WithoutForeignPythonVariables returns the environment without PYTHONPATH and VIRTUAL_ENV. It never returns nil,
// because a nil environment would hand a child all of Forge's variables.
func WithoutForeignPythonVariables(environment []string) []string {
	cleaned := []string{}
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, environmentNameEnd)
		if name != pythonPathVariable && name != virtualEnvironmentVariable {
			cleaned = append(cleaned, entry)
		}
	}
	return cleaned
}

// QuietPythonEnvironment is the environment of a start that only loads the product's packages.
func QuietPythonEnvironment(environment []string, crewAIStorageDirectory string) []string {
	quietEnvironment := append(WithoutForeignPythonVariables(environment), quietPythonVariables...)
	return append(quietEnvironment, crewAIStorageVariable+environmentNameEnd+crewAIStorageDirectory)
}

// WithCrewAIStorage sets the folder CrewAI writes its own files into, unless the person set one.
func WithCrewAIStorage(environment []string, crewAIStorageDirectory string) []string {
	for _, entry := range environment {
		if strings.HasPrefix(entry, crewAIStorageVariable+environmentNameEnd) {
			return environment
		}
	}
	return append(environment, crewAIStorageVariable+environmentNameEnd+crewAIStorageDirectory)
}
