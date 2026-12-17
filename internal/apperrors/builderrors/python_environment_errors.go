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

// ErrBuiltNotRun means everything was written and loads, but the product never ran, because nobody allowed Forge to
// install its framework. The build stays open: no gate is approved until a later build finds the framework.
type ErrBuiltNotRun struct {
	Framework            string
	EnvironmentDirectory string // for example exports/crewai/.venv
	QuestionID           string // the install question, as config.json records it
}

// NewErrBuiltNotRun creates an ErrBuiltNotRun.
func NewErrBuiltNotRun(framework string, environmentDirectory string, questionID string) error {
	return &ErrBuiltNotRun{Framework: framework, EnvironmentDirectory: environmentDirectory, QuestionID: questionID}
}

func (e *ErrBuiltNotRun) Error() string {
	return fmt.Sprintf("built, not run: the %s version it needs is not installed in %s, so the build is not finished. "+
		"To allow the install, build again and answer yes, or without a person to ask add "+
		`{"id":"%s","values":["yes"]} to "decisions" in .forge/config.json and build again; finished parts are not paid for twice`,
		e.Framework, e.EnvironmentDirectory, e.QuestionID)
}

func (e *ErrBuiltNotRun) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrBuiltNotRun) ErrorCode() string { return "built_not_run" }
