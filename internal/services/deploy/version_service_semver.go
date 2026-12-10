package deploy

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/design"
)

// The format a workflow version is written in.
const workflowVersionFormat = "v%d.%d.%d"

// ParseWorkflowVersion reads "v1.2.3" strictly (R01). Errors are ErrInvalidInput field "version".
// It uses the same parser as S52's NextVersion, so both specs agree on what a version is (D21).
func ParseWorkflowVersion(text string) (deploymodels.WorkflowVersionNumber, error) {
	versionParts, err := design.ParseVersionParts(text)
	if err != nil {
		return deploymodels.WorkflowVersionNumber{}, err
	}
	return deploymodels.WorkflowVersionNumber{Major: versionParts.Major, Minor: versionParts.Minor, Patch: versionParts.Patch}, nil
}

// FormatWorkflowVersion writes "v<major>.<minor>.<patch>".
func FormatWorkflowVersion(number deploymodels.WorkflowVersionNumber) string {
	return fmt.Sprintf(workflowVersionFormat, number.Major, number.Minor, number.Patch)
}

// CompareWorkflowVersions returns -1, 0 or 1 (R02): major first, then minor, then patch, as numbers.
func CompareWorkflowVersions(left deploymodels.WorkflowVersionNumber, right deploymodels.WorkflowVersionNumber) int {
	if left.Major != right.Major {
		return compareWorkflowVersionPart(left.Major, right.Major)
	}
	if left.Minor != right.Minor {
		return compareWorkflowVersionPart(left.Minor, right.Minor)
	}
	return compareWorkflowVersionPart(left.Patch, right.Patch)
}

// compareWorkflowVersionPart returns -1, 0 or 1 for two numbers.
func compareWorkflowVersionPart(left int, right int) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}

// NextWorkflowVersion applies a major, minor or patch bump through S52's NextVersion (R03, D21).
// Other bumps return ErrInvalidInput field "bump" without calling S52.
func NextWorkflowVersion(highest deploymodels.WorkflowVersionNumber, bump string) (deploymodels.WorkflowVersionNumber, error) {
	if !isWorkflowVersionBump(bump) {
		return deploymodels.WorkflowVersionNumber{}, sharederrors.NewErrInvalidInput("bump", "must be major, minor or patch")
	}
	nextText, err := design.NewSpecDiffService().NextVersion(FormatWorkflowVersion(highest), bump)
	if err != nil {
		return deploymodels.WorkflowVersionNumber{}, err
	}
	return ParseWorkflowVersion(nextText)
}

// isWorkflowVersionBump reports whether a bump is one that makes a new number after the first version.
func isWorkflowVersionBump(bump string) bool {
	switch bump {
	case deploymodels.WorkflowVersionBumpMajor, deploymodels.WorkflowVersionBumpMinor, deploymodels.WorkflowVersionBumpPatch:
		return true
	default:
		return false
	}
}
