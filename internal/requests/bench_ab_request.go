package requests

import (
	"fmt"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/validators"
)

// Limits and defaults for BenchABRequest fields.
const (
	maxBenchABPathLength  = 4096
	minBenchABWorkers     = 1
	maxBenchABWorkers     = 8
	defaultBenchABWorkers = 1
)

// DefaultBenchABWorkers is the --workers default of `forge bench ab`.
const DefaultBenchABWorkers = defaultBenchABWorkers

// BenchABRequest is the input of `forge bench ab`.
type BenchABRequest struct {
	BaselineBinary  string
	CandidateBinary string
	TaskDirectory   string        // "" = embedded tasks (S67 rule)
	Filter          string        // S67 rule: comma list of ids or categories; "" = every task
	OutputDirectory string        // S67 rule; default models.DefaultBenchOutputDirectory
	TaskTimeout     time.Duration // S67 rule; default 30m
	Workers         int
	Ablation        string // "" = none; applied to the candidate arm only; rule 6 (S75)
}

// Validate checks the shape of the request: both binaries given and sane, 1 to 8 workers, and a known ablation.
// The task folder, filter, output folder and timeout are checked by the S67 bench runner.
func (request BenchABRequest) Validate() error {
	if err := validateBenchABBinary("baseline", request.BaselineBinary); err != nil {
		return err
	}
	if err := validateBenchABBinary("candidate", request.CandidateBinary); err != nil {
		return err
	}
	if request.Workers < minBenchABWorkers || request.Workers > maxBenchABWorkers {
		reason := fmt.Sprintf("must be between %d and %d", minBenchABWorkers, maxBenchABWorkers)
		return sharederrors.NewErrInvalidInput("workers", reason)
	}
	return requireKnownAblation("ablation", request.Ablation)
}

// validateBenchABBinary checks one arm's binary path: not blank, at most 4096 bytes, no NUL byte.
func validateBenchABBinary(field string, binaryPath string) error {
	if err := validators.RequireNotBlank(field, binaryPath); err != nil {
		return err
	}
	if len(binaryPath) > maxBenchABPathLength {
		reason := fmt.Sprintf("must be at most %d bytes", maxBenchABPathLength)
		return sharederrors.NewErrInvalidInput(field, reason)
	}
	if strings.Contains(binaryPath, "\x00") {
		return sharederrors.NewErrInvalidInput(field, "must not contain a NUL byte")
	}
	return nil
}
