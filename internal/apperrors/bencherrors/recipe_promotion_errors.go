package bencherrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrPromotionSourceNotProject means a folder scanned by `forge recipes promote` has no Forge project.
type ErrPromotionSourceNotProject struct {
	Directory string
}

// NewErrPromotionSourceNotProject creates an ErrPromotionSourceNotProject.
func NewErrPromotionSourceNotProject(directory string) error {
	return &ErrPromotionSourceNotProject{Directory: directory}
}

func (e *ErrPromotionSourceNotProject) Error() string {
	return fmt.Sprintf("%q is not a Forge project (no state.json in its Forge folder)", e.Directory)
}

func (e *ErrPromotionSourceNotProject) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrPromotionSourceNotProject) ErrorCode() string { return "promotion_source_not_project" }

// ErrLoadingPromotionEvidence wraps a failure while reading the claims or forge.lock of one project.
type ErrLoadingPromotionEvidence struct {
	Directory string
	Err       error
}

// NewErrLoadingPromotionEvidence creates an ErrLoadingPromotionEvidence.
func NewErrLoadingPromotionEvidence(directory string, err error) error {
	return &ErrLoadingPromotionEvidence{Directory: directory, Err: err}
}

func (e *ErrLoadingPromotionEvidence) Error() string {
	return fmt.Sprintf("could not read research evidence in %q: %v", e.Directory, e.Err)
}

func (e *ErrLoadingPromotionEvidence) Unwrap() error     { return e.Err }
func (e *ErrLoadingPromotionEvidence) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingPromotionEvidence) ErrorCode() string { return "loading_promotion_evidence_failed" }

// ErrRecipeProposalInvalid means a proposal file cannot be used.
type ErrRecipeProposalInvalid struct {
	Path   string
	Reason string
}

// NewErrRecipeProposalInvalid creates an ErrRecipeProposalInvalid.
func NewErrRecipeProposalInvalid(path string, reason string) error {
	return &ErrRecipeProposalInvalid{Path: path, Reason: reason}
}

func (e *ErrRecipeProposalInvalid) Error() string {
	return fmt.Sprintf("recipe proposal %q is not usable: %s", e.Path, e.Reason)
}

func (e *ErrRecipeProposalInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrRecipeProposalInvalid) ErrorCode() string { return "recipe_proposal_invalid" }

// ErrLoadingRecipeProposals wraps a failure while listing or reading proposal files.
type ErrLoadingRecipeProposals struct {
	Err error
}

// NewErrLoadingRecipeProposals creates an ErrLoadingRecipeProposals.
func NewErrLoadingRecipeProposals(err error) error {
	return &ErrLoadingRecipeProposals{Err: err}
}

func (e *ErrLoadingRecipeProposals) Error() string {
	return fmt.Sprintf("could not read recipe proposals: %v", e.Err)
}

func (e *ErrLoadingRecipeProposals) Unwrap() error     { return e.Err }
func (e *ErrLoadingRecipeProposals) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingRecipeProposals) ErrorCode() string { return "loading_recipe_proposals_failed" }

// ErrSavingRecipeProposal wraps a failure while writing a proposal or an approved recipe file.
type ErrSavingRecipeProposal struct {
	Path string
	Err  error
}

// NewErrSavingRecipeProposal creates an ErrSavingRecipeProposal.
func NewErrSavingRecipeProposal(path string, err error) error {
	return &ErrSavingRecipeProposal{Path: path, Err: err}
}

func (e *ErrSavingRecipeProposal) Error() string {
	return fmt.Sprintf("could not save %q: %v", e.Path, e.Err)
}

func (e *ErrSavingRecipeProposal) Unwrap() error     { return e.Err }
func (e *ErrSavingRecipeProposal) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingRecipeProposal) ErrorCode() string { return "saving_recipe_proposal_failed" }
