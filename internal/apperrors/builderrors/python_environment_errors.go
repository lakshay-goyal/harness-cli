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

// ErrPythonInstallNotAllowed means the product's Python packages must be installed, and nobody said yes to that.
// Nothing was installed or changed.
type ErrPythonInstallNotAllowed struct {
	Framework            string
	EnvironmentDirectory string // for example exports/crewai/.venv
	QuestionID           string // the install question, as config.json records it
}

// NewErrPythonInstallNotAllowed creates an ErrPythonInstallNotAllowed.
func NewErrPythonInstallNotAllowed(framework string, environmentDirectory string, questionID string) error {
	return &ErrPythonInstallNotAllowed{Framework: framework, EnvironmentDirectory: environmentDirectory, QuestionID: questionID}
}

func (e *ErrPythonInstallNotAllowed) Error() string {
	return fmt.Sprintf("the Python packages of %s must be installed into %s, and nobody said yes to that, so nothing was changed. "+
		"Start the same command again in a terminal and answer yes, or without a person to ask add %s and start it again",
		e.Framework, e.EnvironmentDirectory, RecordedYesText(e.QuestionID))
}

func (e *ErrPythonInstallNotAllowed) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrPythonInstallNotAllowed) ErrorCode() string { return "python_install_not_allowed" }

// RecordedYesText is the exact way to record a yes to one question without a person to ask.
func RecordedYesText(questionID string) string {
	return fmt.Sprintf(`{"id":%q,"values":["yes"]} to "decisions" in .forge/config.json`, questionID)
}

// ErrBuiltNotRun means everything was written and loads, but the product cannot run yet. The build stays open: no gate
// is approved until a later build finds the product ready.
type ErrBuiltNotRun struct {
	Framework            string
	EnvironmentDirectory string // for example exports/crewai/.venv
	QuestionID           string // the install question, as config.json records it
	Reason               string // what is missing, for example "the install in exports/crewai/.venv never finished"
}

// NewErrBuiltNotRun creates an ErrBuiltNotRun.
func NewErrBuiltNotRun(framework string, environmentDirectory string, questionID string, reason string) error {
	return &ErrBuiltNotRun{Framework: framework, EnvironmentDirectory: environmentDirectory, QuestionID: questionID, Reason: reason}
}

func (e *ErrBuiltNotRun) Error() string {
	return fmt.Sprintf("built, not run: the %s product cannot run yet (%s), so the build is not finished. "+
		"To allow the install into %s, build again and answer yes, or without a person to ask add "+
		"%s and build again; finished parts are not paid for twice",
		e.Framework, printableCompileText(e.Reason), e.EnvironmentDirectory, RecordedYesText(e.QuestionID))
}

func (e *ErrBuiltNotRun) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrBuiltNotRun) ErrorCode() string { return "built_not_run" }
