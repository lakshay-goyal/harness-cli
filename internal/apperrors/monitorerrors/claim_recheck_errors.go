package monitorerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// claimIDSeparator joins claim ids in messages: "C9, C12".
const claimIDSeparator = ", "

// ErrClaimsUnconfirmed means some research claims could not be confirmed again and stay marked stale.
type ErrClaimsUnconfirmed struct {
	ClaimIDs []string
}

// NewErrClaimsUnconfirmed creates an ErrClaimsUnconfirmed.
func NewErrClaimsUnconfirmed(claimIDs []string) error {
	return &ErrClaimsUnconfirmed{ClaimIDs: claimIDs}
}

func (e *ErrClaimsUnconfirmed) Error() string {
	return fmt.Sprintf("research claims %s could not be confirmed and stay marked stale; check their sources or re-run \"forge research\", then run \"forge claims recheck\"",
		strings.Join(e.ClaimIDs, claimIDSeparator))
}

func (e *ErrClaimsUnconfirmed) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrClaimsUnconfirmed) ErrorCode() string { return "claims_unconfirmed" }

// ErrClaimsBlockDeploy means a deploy must wait: a bound claim changed or a claim could not be confirmed.
type ErrClaimsBlockDeploy struct {
	ChangedClaimIDs     []string
	UnconfirmedClaimIDs []string
}

// NewErrClaimsBlockDeploy creates an ErrClaimsBlockDeploy.
func NewErrClaimsBlockDeploy(changedClaimIDs []string, unconfirmedClaimIDs []string) error {
	return &ErrClaimsBlockDeploy{ChangedClaimIDs: changedClaimIDs, UnconfirmedClaimIDs: unconfirmedClaimIDs}
}

// Error names each non-empty list and the command that fixes it.
func (e *ErrClaimsBlockDeploy) Error() string {
	problems := []string{}
	fixes := []string{}
	if len(e.ChangedClaimIDs) > 0 {
		problems = append(problems, "changed since the last verification ("+strings.Join(e.ChangedClaimIDs, claimIDSeparator)+")")
		fixes = append(fixes, "\"forge update\" for changes")
	}
	if len(e.UnconfirmedClaimIDs) > 0 {
		problems = append(problems, "could not be confirmed ("+strings.Join(e.UnconfirmedClaimIDs, claimIDSeparator)+")")
		fixes = append(fixes, "\"forge claims recheck\" for unconfirmed claims")
	}
	return "deploy stopped: research claims " + strings.Join(problems, " or ") + "; run " + strings.Join(fixes, " and ")
}

func (e *ErrClaimsBlockDeploy) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrClaimsBlockDeploy) ErrorCode() string { return "claims_block_deploy" }

// ErrClaimRecheckCancelled means the user or a deadline stopped a claim re-check; nothing was saved.
type ErrClaimRecheckCancelled struct {
	Err error
}

// NewErrClaimRecheckCancelled creates an ErrClaimRecheckCancelled.
func NewErrClaimRecheckCancelled(err error) error {
	return &ErrClaimRecheckCancelled{Err: err}
}

func (e *ErrClaimRecheckCancelled) Error() string {
	return "claim re-check cancelled; nothing was saved"
}

func (e *ErrClaimRecheckCancelled) Unwrap() error     { return e.Err }
func (e *ErrClaimRecheckCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrClaimRecheckCancelled) ErrorCode() string { return "claim_recheck_cancelled" }

// ErrClaimRecheckInternal means the re-check hit a failure that is not the user's doing.
type ErrClaimRecheckInternal struct {
	Reason string
	Err    error
}

// NewErrClaimRecheckInternal creates an ErrClaimRecheckInternal.
func NewErrClaimRecheckInternal(reason string, err error) error {
	return &ErrClaimRecheckInternal{Reason: reason, Err: err}
}

func (e *ErrClaimRecheckInternal) Error() string {
	return fmt.Sprintf("claim re-check failed (%s): %v", e.Reason, e.Err)
}

func (e *ErrClaimRecheckInternal) Unwrap() error     { return e.Err }
func (e *ErrClaimRecheckInternal) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrClaimRecheckInternal) ErrorCode() string { return "claim_recheck_internal" }
