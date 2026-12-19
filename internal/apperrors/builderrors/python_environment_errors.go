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

// The ways to be asked about an install again, for ErrPythonInstallNotAllowed.AgainRoute: a build asks it again, while
// a deployed product gets its packages from an update, and a build must never be offered for it (D87).
const (
	InstallAgainByBuildRoute  = "Ask Forge in the chat to build again (run_build) and answer yes when it asks"
	InstallAgainByUpdateRoute = "The workflow is deployed, so its packages are installed by an update of it, which is not " +
		"available from the chat yet; start that update again and answer yes"
)

// ErrPythonInstallNotAllowed means the product's Python packages must be installed, and nobody said yes to that.
// Nothing was installed or changed.
type ErrPythonInstallNotAllowed struct {
	Framework            string
	EnvironmentDirectory string // for example exports/crewai/.venv
	QuestionID           string // the install question, as config.json records it
	AgainRoute           string // how the person runs the step that asked again, so they can answer yes there
}

// NewErrPythonInstallNotAllowed creates an ErrPythonInstallNotAllowed. againRoute names the step that asked: a build
// says to build again, while the update of a deployed product must never say so, because a deployed product refuses
// a build (D87).
func NewErrPythonInstallNotAllowed(framework string, environmentDirectory string, questionID string, againRoute string) error {
	return &ErrPythonInstallNotAllowed{Framework: framework, EnvironmentDirectory: environmentDirectory, QuestionID: questionID,
		AgainRoute: againRoute}
}

func (e *ErrPythonInstallNotAllowed) Error() string {
	return fmt.Sprintf("the Python packages of %s must be installed into %s, and nobody said yes to that, so nothing was changed. "+
		"%s; %s", e.Framework, e.EnvironmentDirectory, e.AgainRoute, HeadlessYesText(e.QuestionID))
}

func (e *ErrPythonInstallNotAllowed) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrPythonInstallNotAllowed) ErrorCode() string { return "python_install_not_allowed" }

// ErrPythonEnvironmentIsLink means the packages must be installed, and a folder on the way to them is a link. An install
// empties its folder first, so Forge would delete files it does not own. Nothing was asked or changed.
type ErrPythonEnvironmentIsLink struct {
	Framework            string
	EnvironmentDirectory string // for example exports/crewai/.venv
	LinkPath             string // the folder that is a link: the environment or a folder above it
	Reason               string // why an install is needed, for example "the install never finished"
}

// NewErrPythonEnvironmentIsLink creates an ErrPythonEnvironmentIsLink.
func NewErrPythonEnvironmentIsLink(framework string, environmentDirectory string, linkPath string, reason string) error {
	return &ErrPythonEnvironmentIsLink{Framework: framework, EnvironmentDirectory: environmentDirectory, LinkPath: linkPath, Reason: reason}
}

func (e *ErrPythonEnvironmentIsLink) Error() string {
	advice := "Remove the link, not the folder it points to, then ask Forge in the chat to build again (run_build)"
	if e.LinkPath != e.EnvironmentDirectory {
		advice = "Move the link away and put the real folder in its place, because the product's files may live in it, " +
			"then ask Forge in the chat to build again (run_build)"
	}
	return fmt.Sprintf("the Python packages of %s must be installed into %s (%s), but %s is a link, and Forge never empties or writes "+
		"a folder through a link, so nothing was changed. %s", e.Framework, e.EnvironmentDirectory,
		printableCompileText(e.Reason), e.LinkPath, advice)
}

func (e *ErrPythonEnvironmentIsLink) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrPythonEnvironmentIsLink) ErrorCode() string { return "python_environment_is_link" }

// ErrPythonInstallRunning means another Forge installs Python packages into this project now.
type ErrPythonInstallRunning struct {
	Framework string
	ProcessID int // the Forge that installs; 0 when it is not known
}

// NewErrPythonInstallRunning creates an ErrPythonInstallRunning.
func NewErrPythonInstallRunning(framework string, processID int) error {
	return &ErrPythonInstallRunning{Framework: framework, ProcessID: processID}
}

func (e *ErrPythonInstallRunning) Error() string {
	holder := ""
	if e.ProcessID > 0 {
		holder = fmt.Sprintf(" (process %d)", e.ProcessID)
	}
	return fmt.Sprintf("Forge already installs Python packages into this project%s, so the install for %s did not start; try again when it ends",
		holder, e.Framework)
}

func (e *ErrPythonInstallRunning) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrPythonInstallRunning) ErrorCode() string { return "python_install_running" }

// RecordedYesText is the exact way to record a yes to one question without a person to ask.
func RecordedYesText(questionID string) string {
	return fmt.Sprintf(`{"id":%q,"values":["yes"]} in "decisions" of .forge/config.json`, questionID)
}

// HeadlessYesText says where a run without a person to ask (a harness-started forge) finds the yes. A person never
// needs it: the chat asks them.
func HeadlessYesText(questionID string) string {
	return "a run with no person to ask reads the yes from " + RecordedYesText(questionID)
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
	install := "the install into " + e.EnvironmentDirectory
	if e.Framework == "agent-sdk" {
		install = "npm ci in " + e.EnvironmentDirectory
	}
	return fmt.Sprintf("built, not run: the %s product cannot run yet (%s), so the build is not finished. "+
		"To allow %s, ask Forge in the chat to build again (run_build) and answer yes when it asks; %s. "+
		"Finished parts are not paid for twice",
		e.Framework, printableCompileText(e.Reason), install, HeadlessYesText(e.QuestionID))
}

func (e *ErrBuiltNotRun) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrBuiltNotRun) ErrorCode() string { return "built_not_run" }

// ErrPythonEnvironmentNotForges means exports/<framework>/.venv is there, but Forge did not make it. An install empties
// that folder first, so only a person can say yes to it, and nobody did. Nothing was changed.
type ErrPythonEnvironmentNotForges struct {
	Framework            string
	EnvironmentDirectory string // for example exports/crewai/.venv
}

// NewErrPythonEnvironmentNotForges creates an ErrPythonEnvironmentNotForges.
func NewErrPythonEnvironmentNotForges(framework string, environmentDirectory string) error {
	return &ErrPythonEnvironmentNotForges{Framework: framework, EnvironmentDirectory: environmentDirectory}
}

func (e *ErrPythonEnvironmentNotForges) Error() string {
	return fmt.Sprintf("the Python packages of %s must be installed into %s, but Forge did not make that folder, and an install empties it "+
		"first. Nobody said yes to that, so nothing was changed. Move the folder away and ask Forge in the chat to build again "+
		"(run_build), or ask Forge to build again and answer yes when it asks to empty it", e.Framework, e.EnvironmentDirectory)
}

func (e *ErrPythonEnvironmentNotForges) ExitCode() int { return sharederrors.ExitCodeBlocked }
func (e *ErrPythonEnvironmentNotForges) ErrorCode() string {
	return "python_environment_not_made_by_forge"
}

// ErrPythonInstallLockLeft means a Forge was killed while it took over the lock of another killed install. The file it
// left behind stops every install until somebody deletes it.
type ErrPythonInstallLockLeft struct {
	Framework    string
	ProcessID    int    // the process that the old lock names; 0 when it names none
	TakeoverFile string // the file that may be deleted
}

// NewErrPythonInstallLockLeft creates an ErrPythonInstallLockLeft.
func NewErrPythonInstallLockLeft(framework string, processID int, takeoverFile string) error {
	return &ErrPythonInstallLockLeft{Framework: framework, ProcessID: processID, TakeoverFile: takeoverFile}
}

func (e *ErrPythonInstallLockLeft) Error() string {
	holder := "an install that was killed"
	if e.ProcessID > 0 {
		holder = fmt.Sprintf("process %d", e.ProcessID)
	}
	return fmt.Sprintf("another Forge takes over the install lock that %s left behind, so the install for %s did not start; "+
		"ask Forge in the chat to build again (run_build). If this message comes again, that Forge was killed too, and nothing in "+
		"the chat can clear its lock: check that %s is gone and that no other Forge installs into this project, then delete %s "+
		"yourself (it is only a lock) and ask Forge to build again", holder, e.Framework, holder, e.TakeoverFile)
}

func (e *ErrPythonInstallLockLeft) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrPythonInstallLockLeft) ErrorCode() string { return "python_install_lock_left" }

// ErrPythonRequirementInvalid means a requirements.txt holds a line that is no "name==version". The lines go to the
// installer, so a line of another form could be read as one of its options.
type ErrPythonRequirementInvalid struct {
	FilePath string // for example exports/crewai/requirements.txt
	Line     string
}

// NewErrPythonRequirementInvalid creates an ErrPythonRequirementInvalid.
func NewErrPythonRequirementInvalid(filePath string, line string) error {
	return &ErrPythonRequirementInvalid{FilePath: filePath, Line: line}
}

func (e *ErrPythonRequirementInvalid) Error() string {
	return fmt.Sprintf("%s has a line that is not name==version: %q; Forge installs only exact versions, so correct or remove that line",
		e.FilePath, e.Line)
}

func (e *ErrPythonRequirementInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrPythonRequirementInvalid) ErrorCode() string { return "python_requirement_invalid" }

// ErrPythonPackagesNotAdded means a repair could not add a missing package to an environment that works. Its folder was
// not emptied, so the deployed product goes on.
type ErrPythonPackagesNotAdded struct {
	Framework            string
	EnvironmentDirectory string // for example exports/crewai/.venv
	Detail               string // what the installer said, or what still does not load
	Err                  error  // nil when the installer ran and failed
}

// NewErrPythonPackagesNotAdded creates an ErrPythonPackagesNotAdded.
func NewErrPythonPackagesNotAdded(framework string, environmentDirectory string, detail string, err error) error {
	return &ErrPythonPackagesNotAdded{Framework: framework, EnvironmentDirectory: environmentDirectory, Detail: detail, Err: err}
}

func (e *ErrPythonPackagesNotAdded) Error() string {
	return fmt.Sprintf("could not add the missing packages of %s to %s: %s; the folder was not emptied, so the deployed product runs as before. "+
		"Ask Forge in the chat to build again (run_build), or delete that folder first to let Forge make it new",
		e.Framework, e.EnvironmentDirectory, printableCompileText(e.Detail))
}

func (e *ErrPythonPackagesNotAdded) Unwrap() error     { return e.Err }
func (e *ErrPythonPackagesNotAdded) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrPythonPackagesNotAdded) ErrorCode() string { return "python_packages_not_added" }
