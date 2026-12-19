package designerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrVariantNotFound means a file of a design variant is missing, so the variant is not complete.
type ErrVariantNotFound struct {
	Letter string
	Path   string
}

// NewErrVariantNotFound creates an ErrVariantNotFound naming the missing file.
func NewErrVariantNotFound(letter string, path string) error {
	return &ErrVariantNotFound{Letter: letter, Path: path}
}

func (e *ErrVariantNotFound) Error() string {
	return fmt.Sprintf("variant %q not found (%s is missing); run the design first (run_design)", e.Letter, e.Path)
}

func (e *ErrVariantNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrVariantNotFound) ErrorCode() string { return "variant_not_found" }

// ErrVariantFileCorrupt means a variant file exists but cannot be used (bad JSON, unknown field, other version).
type ErrVariantFileCorrupt struct {
	Path   string
	Reason string
	Err    error
}

// NewErrVariantFileCorrupt creates an ErrVariantFileCorrupt. err may be nil.
func NewErrVariantFileCorrupt(path string, reason string, err error) error {
	return &ErrVariantFileCorrupt{Path: path, Reason: reason, Err: err}
}

func (e *ErrVariantFileCorrupt) Error() string {
	return fmt.Sprintf("%s cannot be used: %s; run the design again (run_design)", e.Path, e.Reason)
}

func (e *ErrVariantFileCorrupt) Unwrap() error     { return e.Err }
func (e *ErrVariantFileCorrupt) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrVariantFileCorrupt) ErrorCode() string { return "variant_file_corrupt" }

// ErrVariantChanged means a variant's spec no longer matches the hash that was checked at design time.
type ErrVariantChanged struct {
	Letter string
	Path   string
}

// NewErrVariantChanged creates an ErrVariantChanged.
func NewErrVariantChanged(letter string, path string) error {
	return &ErrVariantChanged{Letter: letter, Path: path}
}

func (e *ErrVariantChanged) Error() string {
	return fmt.Sprintf("variant %q changed after it was checked (%s no longer matches its record); run the design again (run_design)", e.Letter, e.Path)
}

func (e *ErrVariantChanged) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrVariantChanged) ErrorCode() string { return "variant_changed" }

// ErrVariantNotPickable means the variant failed lint, so it cannot become the project's spec.
type ErrVariantNotPickable struct {
	Letter     string
	LintErrors int
}

// NewErrVariantNotPickable creates an ErrVariantNotPickable.
func NewErrVariantNotPickable(letter string, lintErrors int) error {
	return &ErrVariantNotPickable{Letter: letter, LintErrors: lintErrors}
}

func (e *ErrVariantNotPickable) Error() string {
	noun := "errors"
	if e.LintErrors == 1 {
		noun = "error"
	}
	return fmt.Sprintf("variant %q cannot be picked: it failed lint with %d %s (see variants/%s/lint.json)", e.Letter, e.LintErrors, noun, e.Letter)
}

func (e *ErrVariantNotPickable) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrVariantNotPickable) ErrorCode() string { return "variant_not_pickable" }

// ErrDesignWithoutAIStep means no step of the design uses a model, while the signed framework only runs such steps.
type ErrDesignWithoutAIStep struct {
	Framework string
}

// NewErrDesignWithoutAIStep creates an ErrDesignWithoutAIStep.
func NewErrDesignWithoutAIStep(framework string) error {
	return &ErrDesignWithoutAIStep{Framework: framework}
}

func (e *ErrDesignWithoutAIStep) Error() string {
	return fmt.Sprintf("this design has no AI step, so %s would do nothing in it; nothing was picked. Sign the project for python or typescript instead, or ask for a design with an AI step", e.Framework)
}

func (e *ErrDesignWithoutAIStep) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrDesignWithoutAIStep) ErrorCode() string { return "design_without_ai_step" }

// ErrNoPickableVariant means no variant of the design run passed lint. Problems are the first lint errors left.
type ErrNoPickableVariant struct {
	Letters  []string
	Problems []string
}

// NewErrNoPickableVariant creates an ErrNoPickableVariant listing every letter of the run and the lint errors left.
func NewErrNoPickableVariant(letters []string, problems []string) error {
	return &ErrNoPickableVariant{Letters: letters, Problems: problems}
}

func (e *ErrNoPickableVariant) Error() string {
	message := fmt.Sprintf("no design variant passed lint (%s)", strings.Join(e.Letters, ", "))
	if len(e.Problems) > 0 {
		message += ": " + strings.Join(e.Problems, "; ")
	}
	return message + ". Run the design again (run_design) with guidance that fixes these problems; research does not need to run again. Only when a problem is about what the person asked for, change it first (start_project with change_answers)"
}

func (e *ErrNoPickableVariant) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrNoPickableVariant) ErrorCode() string { return "no_pickable_variant" }

// ErrVariantProposalInvalid means the architect gave no usable proposal for a variant, even after one repair.
type ErrVariantProposalInvalid struct {
	Letter   string
	Style    string
	Problems []string
}

// NewErrVariantProposalInvalid creates an ErrVariantProposalInvalid with the problems of the last attempt.
func NewErrVariantProposalInvalid(letter string, style string, problems []string) error {
	return &ErrVariantProposalInvalid{Letter: letter, Style: style, Problems: problems}
}

func (e *ErrVariantProposalInvalid) Error() string {
	firstProblem := "no problem was recorded"
	if len(e.Problems) > 0 {
		firstProblem = e.Problems[0]
	}
	message := fmt.Sprintf("the architect gave no usable proposal for variant %q (%s) after its repairs: %s", e.Letter, e.Style, firstProblem)
	if len(e.Problems) > 1 {
		message += fmt.Sprintf(" (and %d more)", len(e.Problems)-1)
	}
	return message
}

func (e *ErrVariantProposalInvalid) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrVariantProposalInvalid) ErrorCode() string { return "variant_proposal_invalid" }

// ErrDesignAgentStopped means the architect's run did not complete, so the design cannot go on.
type ErrDesignAgentStopped struct {
	Stage      string
	StopReason string
}

// NewErrDesignAgentStopped creates an ErrDesignAgentStopped.
func NewErrDesignAgentStopped(stage string, stopReason string) error {
	return &ErrDesignAgentStopped{Stage: stage, StopReason: stopReason}
}

func (e *ErrDesignAgentStopped) Error() string {
	return fmt.Sprintf("the architect stopped during the %s (stop reason: %s)", e.Stage, e.StopReason)
}

func (e *ErrDesignAgentStopped) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrDesignAgentStopped) ErrorCode() string { return "design_agent_stopped" }

// ErrLoadingDesignInput wraps a failure to read one input file of the design (claims, reference, gaps).
type ErrLoadingDesignInput struct {
	File string
	Err  error
}

// NewErrLoadingDesignInput creates an ErrLoadingDesignInput.
func NewErrLoadingDesignInput(file string, err error) error {
	return &ErrLoadingDesignInput{File: file, Err: err}
}

func (e *ErrLoadingDesignInput) Error() string {
	return fmt.Sprintf("cannot read %s for the design: %v", e.File, e.Err)
}

func (e *ErrLoadingDesignInput) Unwrap() error     { return e.Err }
func (e *ErrLoadingDesignInput) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingDesignInput) ErrorCode() string { return "design_input_load_failed" }

// ErrLoadingVariant wraps a failure to read one file of a saved variant.
type ErrLoadingVariant struct {
	Letter string
	Path   string
	Err    error
}

// NewErrLoadingVariant creates an ErrLoadingVariant.
func NewErrLoadingVariant(letter string, path string, err error) error {
	return &ErrLoadingVariant{Letter: letter, Path: path, Err: err}
}

func (e *ErrLoadingVariant) Error() string {
	return fmt.Sprintf("cannot read %s: %v", e.Path, e.Err)
}

func (e *ErrLoadingVariant) Unwrap() error     { return e.Err }
func (e *ErrLoadingVariant) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingVariant) ErrorCode() string { return "variant_load_failed" }

// ErrSavingVariant wraps a failure to write or delete a variant file, or spec.yaml at pick time.
type ErrSavingVariant struct {
	Letter string
	Path   string
	Err    error
}

// NewErrSavingVariant creates an ErrSavingVariant.
func NewErrSavingVariant(letter string, path string, err error) error {
	return &ErrSavingVariant{Letter: letter, Path: path, Err: err}
}

func (e *ErrSavingVariant) Error() string {
	return fmt.Sprintf("cannot save %s: %v", e.Path, e.Err)
}

func (e *ErrSavingVariant) Unwrap() error     { return e.Err }
func (e *ErrSavingVariant) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingVariant) ErrorCode() string { return "variant_save_failed" }

// ErrDesignInternal means the design failed inside Forge itself (for example no random bytes for the run id).
type ErrDesignInternal struct {
	Reason string
	Err    error
}

// NewErrDesignInternal creates an ErrDesignInternal.
func NewErrDesignInternal(reason string, err error) error {
	return &ErrDesignInternal{Reason: reason, Err: err}
}

func (e *ErrDesignInternal) Error() string {
	return fmt.Sprintf("the design failed inside Forge (%s): %v", e.Reason, e.Err)
}

func (e *ErrDesignInternal) Unwrap() error     { return e.Err }
func (e *ErrDesignInternal) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrDesignInternal) ErrorCode() string { return "design_internal" }
