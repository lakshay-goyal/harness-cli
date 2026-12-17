package designerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrPlanMissesRequirement means the short plan does not serve one requirement of the request.
// RequirementID is the R id (for example R1) and RequirementText is the user's own words.
type ErrPlanMissesRequirement struct {
	RequirementID   string
	RequirementText string
	Reason          string
	Problems        []string
}

// NewErrPlanMissesRequirement creates an ErrPlanMissesRequirement naming the requirement and its text.
func NewErrPlanMissesRequirement(requirementID string, requirementText string, reason string, problems []string) error {
	return &ErrPlanMissesRequirement{RequirementID: requirementID, RequirementText: requirementText, Reason: reason, Problems: problems}
}

func (e *ErrPlanMissesRequirement) Error() string {
	text := strings.TrimSpace(e.RequirementText)
	reason := strings.TrimSpace(e.Reason)
	if reason == "" {
		reason = "no plan step serves it"
	}
	message := fmt.Sprintf("the plan misses requirement %s %q: %s", e.RequirementID, text, reason)
	if len(e.Problems) > 1 {
		message += fmt.Sprintf(" (and %d more failed points)", len(e.Problems)-1)
	}
	return message
}

func (e *ErrPlanMissesRequirement) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrPlanMissesRequirement) ErrorCode() string { return "plan_misses_requirement" }

// ErrPlanInvalid means the short plan JSON breaks its shape or a because is longer than 15 words.
type ErrPlanInvalid struct {
	Problems []string
}

// NewErrPlanInvalid creates an ErrPlanInvalid with the failed points.
func NewErrPlanInvalid(problems []string) error {
	return &ErrPlanInvalid{Problems: problems}
}

func (e *ErrPlanInvalid) Error() string {
	if len(e.Problems) == 0 {
		return "the plan is not valid"
	}
	return "the plan is not valid: " + e.Problems[0]
}

func (e *ErrPlanInvalid) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrPlanInvalid) ErrorCode() string { return "plan_invalid" }

// ErrPlanMissingIntent means a custom-code plan check was called without the signed intent.
type ErrPlanMissingIntent struct{}

// NewErrPlanMissingIntent creates an ErrPlanMissingIntent.
func NewErrPlanMissingIntent() error { return &ErrPlanMissingIntent{} }

func (e *ErrPlanMissingIntent) Error() string {
	return "the plan cannot be checked without the signed intent"
}

func (e *ErrPlanMissingIntent) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrPlanMissingIntent) ErrorCode() string { return "plan_missing_intent" }
