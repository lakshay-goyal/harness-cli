package compiletarget

import (
	"runtime"
	"strings"
)

// PythonEnvironmentFolder is the folder of a Python export that holds its own Python and packages. Forge never lists,
// hashes or cleans it.
const PythonEnvironmentFolder = ".venv"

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
