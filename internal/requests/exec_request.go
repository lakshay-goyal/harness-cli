package requests

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/validators"
)

// Limits for ExecRequest fields.
const (
	maxExecGoalRunes  = 500 // S69 R01
	maxExecPathLength = 4096
)

// ExecStopAfterPhases are the phases --stop-after accepts (S69 R01).
var ExecStopAfterPhases = []string{"intake", "research", "design", "build", "verify", "simulate"}

// ExecRequest is the input of `forge exec`.
type ExecRequest struct {
	Goal             string
	JSON             bool
	AnswersPath      string
	PersonaPath      string
	OutputSchemaPath string
	StopAfter        string // "" = simulate (S69)
	Ablation         string // "" = none; rule 7 (S75)
}

// Validate checks the shape of the request, rule by rule in the order of spec S72 §4.2.
func (request ExecRequest) Validate() error {
	if !request.JSON {
		return sharederrors.NewErrInvalidInput("json", "forge exec needs --json (it is the only output mode)")
	}
	if err := validators.RequireNotBlank("goal", request.Goal); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("goal", request.Goal, maxExecGoalRunes); err != nil {
		return err
	}
	if request.AnswersPath != "" && request.PersonaPath != "" {
		return sharederrors.NewErrInvalidInput("answers", "use --answers or --persona, not both")
	}
	if err := validateExecPath("answers", request.AnswersPath); err != nil {
		return err
	}
	if err := validateExecPath("persona", request.PersonaPath); err != nil {
		return err
	}
	if err := validateExecPath("output-schema", request.OutputSchemaPath); err != nil {
		return err
	}
	if err := validateExecStopAfter(request.StopAfter); err != nil {
		return err
	}
	return requireKnownAblation("ablation", request.Ablation)
}

// validateExecPath checks one optional file path: at most 4096 bytes and no NUL byte.
func validateExecPath(field string, path string) error {
	if len(path) > maxExecPathLength {
		reason := fmt.Sprintf("must be at most %d bytes", maxExecPathLength)
		return sharederrors.NewErrInvalidInput(field, reason)
	}
	if strings.Contains(path, "\x00") {
		return sharederrors.NewErrInvalidInput(field, "must not contain a NUL byte")
	}
	return nil
}

// validateExecStopAfter accepts a blank phase (run to simulate) or one of ExecStopAfterPhases, matched exactly.
func validateExecStopAfter(stopAfter string) error {
	if stopAfter == "" {
		return nil
	}
	for _, phase := range ExecStopAfterPhases {
		if stopAfter == phase {
			return nil
		}
	}
	reason := "must be one of " + strings.Join(ExecStopAfterPhases, ", ")
	return sharederrors.NewErrInvalidInput("stop-after", reason)
}

// requireKnownAblation accepts a blank name or one that is exactly a name in models.Ablations (S75 R02).
// It is written once here and used by every request that takes --ablation.
func requireKnownAblation(field string, name string) error {
	if name == "" {
		return nil
	}
	knownNames := []string{}
	for _, ablation := range benchmodels.Ablations {
		if name == ablation.Name {
			return nil
		}
		knownNames = append(knownNames, ablation.Name)
	}
	reason := "must be one of " + strings.Join(knownNames, ", ")
	return sharederrors.NewErrInvalidInput(field, reason)
}
