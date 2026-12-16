package builderrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrPythonNotInstalled means the program that runs exported Python projects cannot be found or started.
type ErrPythonNotInstalled struct {
	Command string
	Err     error
}

// NewErrPythonNotInstalled creates an ErrPythonNotInstalled.
func NewErrPythonNotInstalled(command string, err error) error {
	return &ErrPythonNotInstalled{Command: command, Err: err}
}

func (e *ErrPythonNotInstalled) Error() string {
	return fmt.Sprintf("python is not installed or cannot start (%q); install Python 3.11 or newer, or set FORGE_PYTHON_COMMAND", printableCompileText(e.Command))
}

func (e *ErrPythonNotInstalled) Unwrap() error     { return e.Err }
func (e *ErrPythonNotInstalled) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrPythonNotInstalled) ErrorCode() string { return "python_not_installed" }

// ErrPythonCheckFailed means `python3 main.py --check` ran but the exported project did not load.
//
// The field is called ExitCode (python's exit code), so, like ErrCompileCheckFailed, the type unwraps to a value
// that carries Forge's exit code 6.
type ErrPythonCheckFailed struct {
	Framework string
	ExitCode  int
	Detail    string // at most 200 characters
}

// NewErrPythonCheckFailed creates an ErrPythonCheckFailed.
func NewErrPythonCheckFailed(framework string, exitCode int, detail string) error {
	return &ErrPythonCheckFailed{Framework: framework, ExitCode: exitCode, Detail: detail}
}

func (e *ErrPythonCheckFailed) Error() string {
	return fmt.Sprintf("the exported %s project does not load (python exit %d): %s", e.Framework, e.ExitCode, printableCompileText(e.Detail))
}

func (e *ErrPythonCheckFailed) Unwrap() error     { return compileCheckFailedProcessExit{} }
func (e *ErrPythonCheckFailed) ErrorCode() string { return "python_check_failed" }
