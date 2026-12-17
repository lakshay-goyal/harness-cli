package builderrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrPythonEnvironmentFailed means a step that makes exports/<framework>/.venv failed. The environment is not marked
// ready, so the next build makes it again.
type ErrPythonEnvironmentFailed struct {
	Framework string
	Step      string // for example "install the packages"
	Detail    string // what the program said
	Err       error  // nil when the program ran and failed
}

// NewErrPythonEnvironmentFailed creates an ErrPythonEnvironmentFailed.
func NewErrPythonEnvironmentFailed(framework string, step string, detail string, err error) error {
	return &ErrPythonEnvironmentFailed{Framework: framework, Step: step, Detail: detail, Err: err}
}

func (e *ErrPythonEnvironmentFailed) Error() string {
	return fmt.Sprintf("could not %s for %s: %s; nothing was marked ready, so the next build tries again",
		e.Step, e.Framework, printableCompileText(e.Detail))
}

func (e *ErrPythonEnvironmentFailed) Unwrap() error { return e.Err }
func (e *ErrPythonEnvironmentFailed) ExitCode() int {
	return sharederrors.ExitCodeDependencyUnavailable
}
func (e *ErrPythonEnvironmentFailed) ErrorCode() string { return "python_environment_failed" }
