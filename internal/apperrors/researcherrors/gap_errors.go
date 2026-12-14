package researcherrors

import (
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// ErrNoVerifiedClaims means research has no verified, fresh claim to build the reference workflow from.
// ClaimsJudgeCouldNotCheck counts the claims left unverified because the judge failed (0 when none).
type ErrNoVerifiedClaims struct {
	ClaimsJudgeCouldNotCheck int
}

// NewErrNoVerifiedClaims creates an ErrNoVerifiedClaims when the judge failed for no claim.
func NewErrNoVerifiedClaims() error {
	return &ErrNoVerifiedClaims{}
}

// NewErrNoVerifiedClaimsAfterJudgeFailures creates an ErrNoVerifiedClaims that says the judge could not check
// that many claims, so the user fixes the judge or retries instead of starting research over.
func NewErrNoVerifiedClaimsAfterJudgeFailures(claimsJudgeCouldNotCheck int) error {
	return &ErrNoVerifiedClaims{ClaimsJudgeCouldNotCheck: claimsJudgeCouldNotCheck}
}

func (e *ErrNoVerifiedClaims) Error() string {
	if e.ClaimsJudgeCouldNotCheck > 0 {
		return fmt.Sprintf("no verified claims to build the reference workflow from: the judge could not check %d claims; "+
			"fix the judge (codex, or FORGE_JUDGE) or retry later in forge (run_research without from_scratch) instead of starting research over",
			e.ClaimsJudgeCouldNotCheck)
	}
	return `no verified claims to build the reference workflow from; run "forge research" again`
}

func (e *ErrNoVerifiedClaims) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrNoVerifiedClaims) ErrorCode() string { return "no_verified_claims" }

// ErrGapAnalysisFailed means the researcher call of the gap analysis failed or did not complete.
type ErrGapAnalysisFailed struct {
	Reason string
	Err    error
}

// NewErrGapAnalysisFailed creates an ErrGapAnalysisFailed. The reason or the cause may be empty.
func NewErrGapAnalysisFailed(reason string, err error) error {
	return &ErrGapAnalysisFailed{Reason: reason, Err: err}
}

func (e *ErrGapAnalysisFailed) Error() string {
	if e.Reason != "" && e.Err != nil {
		return fmt.Sprintf("gap analysis failed: %s: %v", e.Reason, e.Err)
	}
	if e.Reason != "" {
		return "gap analysis failed: " + e.Reason
	}
	if e.Err != nil {
		return fmt.Sprintf("gap analysis failed: %v", e.Err)
	}
	return "gap analysis failed: no cause was given"
}

func (e *ErrGapAnalysisFailed) Unwrap() error { return e.Err }

// ExitCode returns the exit code of the wrapped error when it has one, else 1.
// ExitCodeFor stops at the outermost error, so this error asks its cause itself.
func (e *ErrGapAnalysisFailed) ExitCode() int {
	var innerExitCoder types.ExitCoder
	if errors.As(e.Err, &innerExitCoder) {
		return innerExitCoder.ExitCode()
	}
	return sharederrors.ExitCodeInternalError
}

func (e *ErrGapAnalysisFailed) ErrorCode() string { return "gap_analysis_failed" }

// ErrGapOutputInvalid means the researcher's structured output broke a rule of the gap output schema.
type ErrGapOutputInvalid struct {
	Path   string
	Reason string
	Err    error
}

// NewErrGapOutputInvalid creates an ErrGapOutputInvalid. The path is empty when the whole output is wrong.
func NewErrGapOutputInvalid(path, reason string, err error) error {
	return &ErrGapOutputInvalid{Path: path, Reason: reason, Err: err}
}

func (e *ErrGapOutputInvalid) Error() string {
	if e.Path == "" {
		return "the researcher returned invalid gap output: " + e.Reason
	}
	return fmt.Sprintf("the researcher returned invalid gap output: %s: %s", e.Path, e.Reason)
}

func (e *ErrGapOutputInvalid) Unwrap() error     { return e.Err }
func (e *ErrGapOutputInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrGapOutputInvalid) ErrorCode() string { return "gap_output_invalid" }

// ErrMustGapRejected means the user rejected one or more must gaps without an override.
type ErrMustGapRejected struct {
	GapIDs []string
}

// NewErrMustGapRejected creates an ErrMustGapRejected with a copy of the gap ids.
func NewErrMustGapRejected(gapIDs []string) error {
	copiedGapIDs := make([]string, len(gapIDs))
	copy(copiedGapIDs, gapIDs)
	return &ErrMustGapRejected{GapIDs: copiedGapIDs}
}

func (e *ErrMustGapRejected) Error() string {
	const tail = `rejected without an override; the build stays blocked (run "forge gaps decide" to change it)`
	if len(e.GapIDs) == 1 {
		return fmt.Sprintf("must gap %s was %s", e.GapIDs[0], tail)
	}
	return fmt.Sprintf("must gaps %s were %s", strings.Join(e.GapIDs, ", "), tail)
}

func (e *ErrMustGapRejected) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrMustGapRejected) ErrorCode() string { return "must_gap_rejected" }

// ErrGapsAlreadyDecided means every gap is decided and research has passed, so there is nothing to ask.
type ErrGapsAlreadyDecided struct{}

// NewErrGapsAlreadyDecided creates an ErrGapsAlreadyDecided.
func NewErrGapsAlreadyDecided() error {
	return &ErrGapsAlreadyDecided{}
}

func (e *ErrGapsAlreadyDecided) Error() string {
	return `every gap is decided and research has passed; run "forge gaps --refresh" to analyse again`
}

func (e *ErrGapsAlreadyDecided) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrGapsAlreadyDecided) ErrorCode() string { return "gaps_already_decided" }
