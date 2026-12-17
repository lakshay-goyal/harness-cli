package requests

import (
	"regexp"
	"strconv"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
)

// Limits and defaults of `forge simulate`.
const (
	// DefaultSimulationWindow is the window used when `forge simulate` gets no --window flag.
	DefaultSimulationWindow        = "7d"
	maxSimulationWindowHours       = 90 * 24
	maxSimulationSeed        int64 = 4294967295
	hoursPerDay                    = 24
)

// simulationWindowPattern is a whole number without sign or leading zero, then "h" or "d".
// The number has at most 6 digits so it can never overflow; the hour limit rejects big values anyway.
var simulationWindowPattern = regexp.MustCompile(`^([1-9][0-9]{0,5})([hd])$`)

// simulationRunIDPattern is the run id format: run-<UTC yyyymmddThhmmss>-<6 lowercase hex>.
var simulationRunIDPattern = regexp.MustCompile(`^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`)

// SimulateRequest is the input of `forge simulate`.
type SimulateRequest struct {
	Window string // "7d", "36h"
	Faults bool
	Seed   int64
	// ExplicitWindow is true when the user chose Window. Otherwise Window is the default and may move to the next
	// planned run, so that a schedule without a run in it is still simulated once (D58).
	ExplicitWindow bool
}

// Validate checks that the window is <n>h or <n>d between 1 hour and 90 days and the seed is 0…4294967295.
func (request SimulateRequest) Validate() error {
	if simulationWindowHours(request.Window) == 0 {
		return sharederrors.NewErrInvalidInput("window", "must be <n>h or <n>d (a whole number without sign or leading zero) between 1h and 90d")
	}
	if request.Seed < 0 || request.Seed > maxSimulationSeed {
		return sharederrors.NewErrInvalidInput("seed", "must be a whole number from 0 to 4294967295")
	}
	return nil
}

// WindowDuration returns how long the window is. Call it on valid requests only.
func (request SimulateRequest) WindowDuration() time.Duration {
	return time.Duration(simulationWindowHours(request.Window)) * time.Hour
}

// ValidateSimulationRunID returns ErrInvalidInput naming run_id unless runID has the run id format.
func ValidateSimulationRunID(runID string) error {
	if !simulationRunIDPattern.MatchString(runID) {
		return sharederrors.NewErrInvalidInput("run_id", "must look like run-<yyyymmddThhmmss>-<6 lowercase hex>")
	}
	return nil
}

// simulationWindowHours returns the window in whole hours, or 0 when the window is not valid.
func simulationWindowHours(window string) int {
	parts := simulationWindowPattern.FindStringSubmatch(window)
	if parts == nil {
		return 0
	}
	number, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0
	}
	hours := number
	if parts[2] == "d" {
		hours = number * hoursPerDay
	}
	if hours > maxSimulationWindowHours {
		return 0
	}
	return hours
}
