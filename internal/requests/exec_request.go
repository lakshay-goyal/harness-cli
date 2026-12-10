package requests

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors"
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
}

// Validate checks the shape of the request, rule by rule in the order of spec S72 §4.2.
func (request ExecRequest) Validate() error {
	if !request.JSON {
		return apperrors.NewErrInvalidInput("json", "forge exec needs --json (it is the only output mode)")
	}
	if err := validators.RequireNotBlank("goal", request.Goal); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("goal", request.Goal, maxExecGoalRunes); err != nil {
		return err
	}
	if request.AnswersPath != "" && request.PersonaPath != "" {
		return apperrors.NewErrInvalidInput("answers", "use --answers or --persona, not both")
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
	return validateExecStopAfter(request.StopAfter)
}

// validateExecPath checks one optional file path: at most 4096 bytes and no NUL byte.
func validateExecPath(field string, path string) error {
	if len(path) > maxExecPathLength {
		reason := fmt.Sprintf("must be at most %d bytes", maxExecPathLength)
		return apperrors.NewErrInvalidInput(field, reason)
	}
	if strings.Contains(path, "\x00") {
		return apperrors.NewErrInvalidInput(field, "must not contain a NUL byte")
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
	return apperrors.NewErrInvalidInput("stop-after", reason)
}
