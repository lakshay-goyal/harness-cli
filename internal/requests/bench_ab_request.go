package requests

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/validators"
)

// Limits and defaults for BenchABRequest fields.
const (
	maxBenchABPathLength  = 4096
	minBenchABWorkers     = 1
	maxBenchABWorkers     = 8
	defaultBenchABWorkers = 1
	maxBenchABRepetitions = 5
	maxBenchABModelLength = 200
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
	Ablation        string   // "" = none; applied to the candidate arm only; rule 6 (S75)
	Repetitions     int      // 0 = default 1; 1 to 5 (S67 rule)
	Models          string   // S67 rule: comma list of model ids
	MaxCostUSD      *float64 // S67 rule; required when a paid model may be used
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
	if request.Repetitions < 0 || request.Repetitions > maxBenchABRepetitions {
		return sharederrors.NewErrInvalidInput("repetitions", fmt.Sprintf("must be between 1 and %d", maxBenchABRepetitions))
	}
	if err := validateBenchABModels(request.Models); err != nil {
		return err
	}
	if err := validateBenchABMaxCost(request.MaxCostUSD, request.Models); err != nil {
		return err
	}
	return requireKnownAblation("ablation", request.Ablation)
}

// validateBenchABModels checks each model id is a short printable token without spaces.
func validateBenchABModels(modelsText string) error {
	for _, part := range strings.Split(modelsText, ",") {
		model := strings.TrimSpace(part)
		if model == "" {
			continue
		}
		if len(model) > maxBenchABModelLength {
			return sharederrors.NewErrInvalidInput("models", fmt.Sprintf("each model id must be at most %d bytes", maxBenchABModelLength))
		}
		for _, character := range model {
			if unicode.IsSpace(character) || !unicode.IsPrint(character) {
				return sharederrors.NewErrInvalidInput("models", "model ids must not hold spaces or control characters")
			}
		}
	}
	return nil
}

// validateBenchABMaxCost requires a positive limit when models are named and refuses non-positive limits.
func validateBenchABMaxCost(maxCostUSD *float64, modelsText string) error {
	if maxCostUSD == nil {
		if len(benchABModelList(modelsText)) > 0 {
			return sharederrors.NewErrInvalidInput("max-cost", "is required when a paid model may be used")
		}
		return nil
	}
	if math.IsNaN(*maxCostUSD) || math.IsInf(*maxCostUSD, 0) || *maxCostUSD <= 0 {
		return sharederrors.NewErrInvalidInput("max-cost", "must be a positive amount in US dollars")
	}
	return nil
}

// benchABModelList returns the non-blank trimmed model ids.
func benchABModelList(modelsText string) []string {
	models := []string{}
	for _, part := range strings.Split(modelsText, ",") {
		if model := strings.TrimSpace(part); model != "" {
			models = append(models, model)
		}
	}
	return models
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
