package sharederrors

import (
	"fmt"
	"strings"
)

// frameworkNotProvenCode is the error code of a stage that cannot show which framework it works for.
const frameworkNotProvenCode = "framework_not_proven"

// FrameworkProblem is one piece of evidence that does not name the framework of the signed contract.
type FrameworkProblem struct {
	Stage    string
	Expected string
	Found    string // "" means: nothing was found
	Source   string // the file or folder that was looked at
	Reason   string // what exactly is wrong there; "" when the names already say it
}

// text is `build: expected crewai, found python in exports/crewai`. Control characters of a hand-edited file are
// replaced, so they cannot disturb the terminal.
func (problem FrameworkProblem) text() string {
	found := problem.Found
	if found == "" {
		found = "no proof"
	}
	line := fmt.Sprintf("%s: expected %s, found %s in %s", problem.Stage, problem.Expected, found, problem.Source)
	if problem.Reason != "" {
		line += " (" + problem.Reason + ")"
	}
	return printableGitText(line)
}

// frameworkProblemsText joins the text of every problem, so one error names them all.
func frameworkProblemsText(problems []FrameworkProblem) string {
	lines := []string{}
	for _, problem := range problems {
		lines = append(lines, problem.text())
	}
	return strings.Join(lines, "; ")
}

// ErrFrameworkEvidenceMismatch means the product, or a file Forge works from, is for another framework than the signed
// contract. It names every problem, not only the first.
type ErrFrameworkEvidenceMismatch struct {
	Problems []FrameworkProblem
}

// NewErrFrameworkEvidenceMismatch creates an ErrFrameworkEvidenceMismatch.
func NewErrFrameworkEvidenceMismatch(problems []FrameworkProblem) error {
	return &ErrFrameworkEvidenceMismatch{Problems: problems}
}

func (e *ErrFrameworkEvidenceMismatch) Error() string {
	return "the framework is not the one of the signed contract; nothing was changed. " + frameworkProblemsText(e.Problems) +
		". Ask Forge in the chat to make it again for the signed framework: the design (run_design) for spec.yaml, the build (run_build) for the product"
}

func (e *ErrFrameworkEvidenceMismatch) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrFrameworkEvidenceMismatch) ErrorCode() string { return frameworkMismatchCode }

// ErrFrameworkNotProven means nothing shows that the stage works for the signed framework. Missing proof is a failure,
// never "probably fine".
type ErrFrameworkNotProven struct {
	Problems []FrameworkProblem // empty when the stage had nothing to show at all
}

// NewErrFrameworkNotProven creates an ErrFrameworkNotProven.
func NewErrFrameworkNotProven(problems []FrameworkProblem) error {
	return &ErrFrameworkNotProven{Problems: problems}
}

func (e *ErrFrameworkNotProven) Error() string {
	if len(e.Problems) == 0 {
		return "the framework is not proven: there is nothing that names it; nothing was changed"
	}
	return "the framework is not proven; nothing was changed. " + frameworkProblemsText(e.Problems) +
		". Ask Forge in the chat to run the stage that makes this file again (run_design, run_build, run_simulation or run_verify)"
}

func (e *ErrFrameworkNotProven) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrFrameworkNotProven) ErrorCode() string { return frameworkNotProvenCode }

// ErrSavingFrameworkCheck means the result of a framework check could not be saved, so the stage does not go on.
type ErrSavingFrameworkCheck struct {
	Stage  string
	Moment string
	Err    error
}

// NewErrSavingFrameworkCheck creates an ErrSavingFrameworkCheck.
func NewErrSavingFrameworkCheck(stage string, moment string, err error) error {
	return &ErrSavingFrameworkCheck{Stage: stage, Moment: moment, Err: err}
}

func (e *ErrSavingFrameworkCheck) Error() string {
	return fmt.Sprintf("the result of the framework check at the %s of %s was not saved, so the stage stops: %s",
		e.Moment, e.Stage, DescribeCause(e.Err))
}

func (e *ErrSavingFrameworkCheck) Unwrap() error     { return e.Err }
func (e *ErrSavingFrameworkCheck) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingFrameworkCheck) ErrorCode() string { return "framework_check_not_saved" }
