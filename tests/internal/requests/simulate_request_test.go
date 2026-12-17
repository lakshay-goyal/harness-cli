package requests_test

import (
	"errors"
	"testing"
	"time"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

// simulateRequestRequireField fails unless err is ErrInvalidInput for the field (exit 2).
func simulateRequestRequireField(t *testing.T, err error, field string) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput for %q, got %v", field, err)
	}
	if invalidInputError.Field != field {
		t.Errorf("expected field %q, got %q", field, invalidInputError.Field)
	}
	if invalidInputError.Reason == "" {
		t.Errorf("expected a reason naming the rule for %q", field)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T01 (R01, R02, E01, E02; finder E01): the window is <n>h or <n>d (no sign, spaces, leading zero or other unit)
// between 1 hour and 90 days, the seed is 0…4294967295; an overlong digit string is rejected, never a panic.
func TestSimulateRequestValidateChecksWindowAndSeed(t *testing.T) {
	testCases := []struct {
		name          string
		request       requests.SimulateRequest
		expectedField string // "" means the request is valid
	}{
		{name: "7d", request: requests.SimulateRequest{Window: "7d", Seed: 1}},
		{name: "36h", request: requests.SimulateRequest{Window: "36h", Seed: 1}},
		{name: "90d", request: requests.SimulateRequest{Window: "90d", Seed: 1}},
		{name: "2160h", request: requests.SimulateRequest{Window: "2160h", Seed: 1}},
		{name: "1h", request: requests.SimulateRequest{Window: "1h", Seed: 1}},
		{name: "1d", request: requests.SimulateRequest{Window: "1d", Seed: 1, Faults: true}},
		{name: "seed 0", request: requests.SimulateRequest{Window: "7d", Seed: 0}},
		{name: "seed 4294967295", request: requests.SimulateRequest{Window: "7d", Seed: 4294967295}},
		{name: "0d", request: requests.SimulateRequest{Window: "0d", Seed: 1}, expectedField: "window"},
		{name: "0h", request: requests.SimulateRequest{Window: "0h", Seed: 1}, expectedField: "window"},
		{name: "91d", request: requests.SimulateRequest{Window: "91d", Seed: 1}, expectedField: "window"},
		{name: "2161h", request: requests.SimulateRequest{Window: "2161h", Seed: 1}, expectedField: "window"},
		{name: "no unit", request: requests.SimulateRequest{Window: "7", Seed: 1}, expectedField: "window"},
		{name: "weeks", request: requests.SimulateRequest{Window: "1w", Seed: 1}, expectedField: "window"},
		{name: "leading space", request: requests.SimulateRequest{Window: " 7d", Seed: 1}, expectedField: "window"},
		{name: "trailing space", request: requests.SimulateRequest{Window: "7d ", Seed: 1}, expectedField: "window"},
		{name: "leading zero", request: requests.SimulateRequest{Window: "07d", Seed: 1}, expectedField: "window"},
		{name: "plus sign", request: requests.SimulateRequest{Window: "+7d", Seed: 1}, expectedField: "window"},
		{name: "minus sign", request: requests.SimulateRequest{Window: "-7d", Seed: 1}, expectedField: "window"},
		{name: "upper case unit", request: requests.SimulateRequest{Window: "7D", Seed: 1}, expectedField: "window"},
		{name: "empty", request: requests.SimulateRequest{Window: "", Seed: 1}, expectedField: "window"},
		{name: "overflowing digits", request: requests.SimulateRequest{Window: "99999999999999999999d", Seed: 1}, expectedField: "window"},
		{name: "seed -1", request: requests.SimulateRequest{Window: "7d", Seed: -1}, expectedField: "seed"},
		{name: "seed 4294967296", request: requests.SimulateRequest{Window: "7d", Seed: 4294967296}, expectedField: "seed"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			if testCase.expectedField == "" {
				if err != nil {
					t.Errorf("expected a valid request, got %v", err)
				}
				return
			}
			simulateRequestRequireField(t, err, testCase.expectedField)
		})
	}

	durationCases := []struct {
		window           string
		expectedDuration time.Duration
	}{
		{window: "7d", expectedDuration: 7 * 24 * time.Hour},
		{window: "36h", expectedDuration: 36 * time.Hour},
		{window: "90d", expectedDuration: 90 * 24 * time.Hour},
		{window: "1h", expectedDuration: time.Hour},
	}
	for _, durationCase := range durationCases {
		duration := requests.SimulateRequest{Window: durationCase.window, Seed: 1}.WindowDuration()
		if duration != durationCase.expectedDuration {
			t.Errorf("expected %q to last %v, got %v", durationCase.window, durationCase.expectedDuration, duration)
		}
	}
	if requests.DefaultSimulationWindow != "7d" {
		t.Errorf("expected the default window 7d, got %q", requests.DefaultSimulationWindow)
	}
}

// T35 (R29): only run-<yyyymmddThhmmss>-<6 lowercase hex> is a run id; anything else is ErrInvalidInput naming run_id.
func TestValidateSimulationRunIDAcceptsOnlyTheRunIDFormat(t *testing.T) {
	testCases := []struct {
		runID       string
		expectValid bool
	}{
		{runID: "run-20261128T090000-0a1b2c", expectValid: true},
		{runID: "run-20261202T130000-9a41d2", expectValid: true},
		{runID: "../../etc", expectValid: false},
		{runID: "run-2026-x", expectValid: false},
		{runID: "run-20261128T090000-0A1B2C", expectValid: false},
		{runID: "", expectValid: false},
		{runID: " run-20261128T090000-0a1b2c", expectValid: false},
		{runID: "run-20261128T090000-0a1b2c/../x", expectValid: false},
		{runID: "run-20261128T0900-0a1b2c", expectValid: false},
		{runID: "run-20261128T090000-0a1b2", expectValid: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.runID, func(t *testing.T) {
			err := requests.ValidateSimulationRunID(testCase.runID)

			if testCase.expectValid {
				if err != nil {
					t.Errorf("expected %q to be valid, got %v", testCase.runID, err)
				}
				return
			}
			simulateRequestRequireField(t, err, "run_id")
		})
	}
}

// D58: a request is for the default window unless the user chose a window; the default is a week.
func TestSimulateRequestIsForTheDefaultWindowUnlessTheUserChoseOne(t *testing.T) {
	request := requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Seed: 1}

	if err := request.Validate(); err != nil {
		t.Fatalf("expected the default window to be valid, got %v", err)
	}
	if request.ExplicitWindow || request.WindowDuration() != 7*24*time.Hour {
		t.Errorf("expected a default window of a week, got explicit %v and %v", request.ExplicitWindow, request.WindowDuration())
	}
}
