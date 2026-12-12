package builderrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrUnknownFramework means intent.yaml names a framework Forge cannot build, usually after a hand edit.
type ErrUnknownFramework struct {
	Framework string
	Known     []string
}

// NewErrUnknownFramework creates an ErrUnknownFramework.
func NewErrUnknownFramework(framework string, known []string) error {
	return &ErrUnknownFramework{Framework: framework, Known: known}
}

func (e *ErrUnknownFramework) Error() string {
	return fmt.Sprintf("intent.yaml picks framework %q, which Forge cannot build; pick one of %s and run forge intake again",
		printableCompileText(e.Framework), strings.Join(e.Known, ", "))
}

func (e *ErrUnknownFramework) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrUnknownFramework) ErrorCode() string { return "unknown_framework" }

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
