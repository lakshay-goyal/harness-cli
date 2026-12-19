package researcherrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// researchShortHashLength is how many characters of an intent hash an error message shows.
const researchShortHashLength = 8

// ErrResearchIntentNotSigned means research was asked for an intent that is not signed (or changed since).
type ErrResearchIntentNotSigned struct {
	Reason string
}

// NewErrResearchIntentNotSigned creates an ErrResearchIntentNotSigned.
func NewErrResearchIntentNotSigned(reason string) error {
	return &ErrResearchIntentNotSigned{Reason: reason}
}

func (e *ErrResearchIntentNotSigned) Error() string {
	return fmt.Sprintf("research needs a signed intent contract (%s); sign the intent first (sign_intent)", e.Reason)
}

func (e *ErrResearchIntentNotSigned) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrResearchIntentNotSigned) ErrorCode() string { return "research_intent_not_signed" }

// ErrResearchProfileUnsafe means the researcher profile cannot search and fetch, could write outside
// .forge/research/, or has no token budget.
type ErrResearchProfileUnsafe struct {
	Problem string
}

// NewErrResearchProfileUnsafe creates an ErrResearchProfileUnsafe.
func NewErrResearchProfileUnsafe(problem string) error {
	return &ErrResearchProfileUnsafe{Problem: problem}
}

func (e *ErrResearchProfileUnsafe) Error() string {
	return fmt.Sprintf("the researcher profile cannot be used for research: %s", e.Problem)
}

func (e *ErrResearchProfileUnsafe) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrResearchProfileUnsafe) ErrorCode() string { return "research_profile_unsafe" }

// ErrFacetProgressForOtherIntent means research/facets.json was started for another signed intent.
type ErrFacetProgressForOtherIntent struct {
	ProgressHash string
	IntentHash   string
}

// NewErrFacetProgressForOtherIntent creates an ErrFacetProgressForOtherIntent.
func NewErrFacetProgressForOtherIntent(progressHash string, intentHash string) error {
	return &ErrFacetProgressForOtherIntent{ProgressHash: progressHash, IntentHash: intentHash}
}

func (e *ErrFacetProgressForOtherIntent) Error() string {
	return fmt.Sprintf("research/facets.json belongs to another intent (%s, signed intent is %s); run the research from scratch (run_research with from_scratch), which asks the person first",
		shortResearchHash(e.ProgressHash), shortResearchHash(e.IntentHash))
}

func (e *ErrFacetProgressForOtherIntent) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrFacetProgressForOtherIntent) ErrorCode() string { return "facet_progress_other_intent" }

// shortResearchHash returns the first characters of a hash, or the whole hash when it is shorter.
func shortResearchHash(hash string) string {
	if len(hash) <= researchShortHashLength {
		return hash
	}
	return hash[:researchShortHashLength]
}

// ErrResearchFacetsFailed means one or more facets failed; Facets and Reasons line up, in PRD order.
type ErrResearchFacetsFailed struct {
	Facets  []string
	Reasons []string
}

// NewErrResearchFacetsFailed creates an ErrResearchFacetsFailed with its own copies of the lists.
func NewErrResearchFacetsFailed(facets []string, reasons []string) error {
	return &ErrResearchFacetsFailed{
		Facets:  append([]string{}, facets...),
		Reasons: append([]string{}, reasons...),
	}
}

func (e *ErrResearchFacetsFailed) Error() string {
	parts := []string{}
	for index, facet := range e.Facets {
		reason := ""
		if index < len(e.Reasons) {
			reason = e.Reasons[index]
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", facet, reason))
	}
	return fmt.Sprintf("research facets failed: %s; run research again to retry only these facets", strings.Join(parts, ", "))
}

func (e *ErrResearchFacetsFailed) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrResearchFacetsFailed) ErrorCode() string { return "research_facets_failed" }

// ErrResearchCancelled means the user or a deadline stopped research; finished facets are kept.
type ErrResearchCancelled struct {
	Err error
}

// NewErrResearchCancelled creates an ErrResearchCancelled.
func NewErrResearchCancelled(err error) error {
	return &ErrResearchCancelled{Err: err}
}

func (e *ErrResearchCancelled) Error() string {
	return "research was cancelled; finished facets are kept and the rest run again next time"
}

func (e *ErrResearchCancelled) Unwrap() error     { return e.Err }
func (e *ErrResearchCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrResearchCancelled) ErrorCode() string { return "research_cancelled" }

// ErrFacetProgressCorrupt means research/facets.json or a staged facet output cannot be read.
type ErrFacetProgressCorrupt struct {
	FileName string
	Reason   string
	Err      error
}

// NewErrFacetProgressCorrupt creates an ErrFacetProgressCorrupt.
func NewErrFacetProgressCorrupt(fileName string, reason string, err error) error {
	return &ErrFacetProgressCorrupt{FileName: fileName, Reason: reason, Err: err}
}

func (e *ErrFacetProgressCorrupt) Error() string {
	return fmt.Sprintf("%s is corrupt: %s", e.FileName, e.Reason)
}

func (e *ErrFacetProgressCorrupt) Unwrap() error     { return e.Err }
func (e *ErrFacetProgressCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrFacetProgressCorrupt) ErrorCode() string { return "facet_progress_corrupt" }

// ErrUnsupportedFacetProgressVersion means a facet progress file was written by a newer forge.
type ErrUnsupportedFacetProgressVersion struct {
	FileName         string
	FoundVersion     int
	SupportedVersion int
}

// NewErrUnsupportedFacetProgressVersion creates an ErrUnsupportedFacetProgressVersion.
func NewErrUnsupportedFacetProgressVersion(fileName string, foundVersion int, supportedVersion int) error {
	return &ErrUnsupportedFacetProgressVersion{FileName: fileName, FoundVersion: foundVersion, SupportedVersion: supportedVersion}
}

func (e *ErrUnsupportedFacetProgressVersion) Error() string {
	return fmt.Sprintf("%s has schema_version %d, but this forge reads up to %d (upgrade forge)",
		e.FileName, e.FoundVersion, e.SupportedVersion)
}

func (e *ErrUnsupportedFacetProgressVersion) ExitCode() int {
	return sharederrors.ExitCodeInternalError
}
func (e *ErrUnsupportedFacetProgressVersion) ErrorCode() string {
	return "facet_progress_version_unsupported"
}

// ErrSavingFacetProgress wraps a lower-level failure while writing or deleting a facet progress file.
type ErrSavingFacetProgress struct {
	FileName string
	Err      error
}

// NewErrSavingFacetProgress creates an ErrSavingFacetProgress.
func NewErrSavingFacetProgress(fileName string, err error) error {
	return &ErrSavingFacetProgress{FileName: fileName, Err: err}
}

func (e *ErrSavingFacetProgress) Error() string {
	return fmt.Sprintf("could not save %s: %v", e.FileName, e.Err)
}

func (e *ErrSavingFacetProgress) Unwrap() error     { return e.Err }
func (e *ErrSavingFacetProgress) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingFacetProgress) ErrorCode() string { return "facet_progress_save_failed" }

// ErrLoadingFacetProgress wraps a lower-level failure while reading a facet progress file.
type ErrLoadingFacetProgress struct {
	FileName string
	Err      error
}

// NewErrLoadingFacetProgress creates an ErrLoadingFacetProgress.
func NewErrLoadingFacetProgress(fileName string, err error) error {
	return &ErrLoadingFacetProgress{FileName: fileName, Err: err}
}

func (e *ErrLoadingFacetProgress) Error() string {
	return fmt.Sprintf("could not load %s: %v", e.FileName, e.Err)
}

func (e *ErrLoadingFacetProgress) Unwrap() error     { return e.Err }
func (e *ErrLoadingFacetProgress) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingFacetProgress) ErrorCode() string { return "facet_progress_load_failed" }

// ErrResearchInternal means research failed for a reason that is a bug or an environment problem.
type ErrResearchInternal struct {
	Reason string
	Err    error
}

// NewErrResearchInternal creates an ErrResearchInternal.
func NewErrResearchInternal(reason string, err error) error {
	return &ErrResearchInternal{Reason: reason, Err: err}
}

func (e *ErrResearchInternal) Error() string {
	return fmt.Sprintf("research failed (%s): %v", e.Reason, e.Err)
}

func (e *ErrResearchInternal) Unwrap() error     { return e.Err }
func (e *ErrResearchInternal) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrResearchInternal) ErrorCode() string { return "research_internal_error" }

// ErrResearchForOtherFramework means the saved research was done for another framework than the signed intent names.
type ErrResearchForOtherFramework struct {
	ResearchFramework string // "" when the research names none
	SignedFramework   string
}

// NewErrResearchForOtherFramework creates an ErrResearchForOtherFramework.
func NewErrResearchForOtherFramework(researchFramework string, signedFramework string) error {
	return &ErrResearchForOtherFramework{ResearchFramework: researchFramework, SignedFramework: signedFramework}
}

func (e *ErrResearchForOtherFramework) Error() string {
	researchFramework := e.ResearchFramework
	if researchFramework == "" {
		researchFramework = "an unknown framework"
	}
	return fmt.Sprintf("the saved research is for %s, but the signed contract is for %s; run the research again",
		researchFramework, e.SignedFramework)
}

func (e *ErrResearchForOtherFramework) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrResearchForOtherFramework) ErrorCode() string { return "research_for_other_framework" }
