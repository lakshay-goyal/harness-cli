package shared

import (
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
)

// FindAblation returns the ablation with exactly this name, and false when there is none.
func FindAblation(name string) (benchmodels.Ablation, bool) {
	for _, ablation := range benchmodels.Ablations {
		if ablation.Name == name {
			return ablation, true
		}
	}
	return benchmodels.Ablation{}, false
}

// AblationNameList returns "no-research, l1-only" for messages.
func AblationNameList() string {
	names := []string{}
	for _, ablation := range benchmodels.Ablations {
		names = append(names, ablation.Name)
	}
	return strings.Join(names, ", ")
}

// CheckAblationName returns nil for "" or a known name, else ErrInvalidInput field "ablation".
func CheckAblationName(name string) error {
	if name == "" {
		return nil
	}
	if _, found := FindAblation(name); found {
		return nil
	}
	return NewErrUnknownAblation()
}

// NewErrUnknownAblation is the exit-2 error every unknown ablation name gets (S75 R02, D15).
func NewErrUnknownAblation() error {
	return sharederrors.NewErrInvalidInput("ablation", "must be one of "+AblationNameList())
}
