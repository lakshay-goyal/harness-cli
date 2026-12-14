package cron_test

import (
	"errors"
	"testing"
	"time"

	cron "harness_cli/internal/cron"

	"harness_cli/internal/apperrors/sharederrors"
)

// T19
func TestLoadZoneAcceptsIANANamesAndUTC(t *testing.T) {
	for _, name := range []string{"America/New_York", "Australia/Lord_Howe", "UTC"} {
		t.Run(name, func(t *testing.T) {
			location, err := cron.LoadZone(name)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if location == nil || location.String() != name {
				t.Errorf("expected location %q, got %v", name, location)
			}
		})
	}

	newYork := mustLoadZone(t, "America/New_York")
	_, offsetInSeconds := time.Date(2026, time.July, 1, 12, 0, 0, 0, newYork).Zone()
	if offsetInSeconds != -4*60*60 {
		t.Errorf("expected New York summer offset -4h, got %d seconds", offsetInSeconds)
	}
}

// T20
func TestLoadZoneRejectsBlankLocalAndUnknownNames(t *testing.T) {
	testCases := []struct {
		name          string
		zoneName      string
		wantKeptCause bool
	}{
		{"empty name", "", false},
		{"Local", "Local", false},
		{"unknown name", "Mars/Base", true},
		{"path escape", "../etc/passwd", true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			location, err := cron.LoadZone(testCase.zoneName)

			var zoneError *sharederrors.ErrInvalidTimeZone
			if !errors.As(err, &zoneError) {
				t.Fatalf("expected ErrInvalidTimeZone, got %v", err)
			}
			if location != nil {
				t.Errorf("expected a nil location, got %v", location)
			}
			if zoneError.ExitCode() != 2 {
				t.Errorf("expected exit code 2, got %d", zoneError.ExitCode())
			}
			if zoneError.ErrorCode() != "invalid_time_zone" {
				t.Errorf("expected error code invalid_time_zone, got %q", zoneError.ErrorCode())
			}
			if testCase.wantKeptCause && errors.Unwrap(err) == nil {
				t.Error("expected the loading error to be kept as the cause")
			}
		})
	}
}

// T43 (edge case E35: odd names are rejected, never loaded from the host)
func TestLoadZoneRejectsOddNames(t *testing.T) {
	for _, name := range []string{"   ", " UTC ", "UTC+5", "/etc/passwd", "Ελλάδα/Αθήνα"} {
		t.Run(name, func(t *testing.T) {
			location, err := cron.LoadZone(name)

			var zoneError *sharederrors.ErrInvalidTimeZone
			if !errors.As(err, &zoneError) {
				t.Fatalf("expected ErrInvalidTimeZone, got %v", err)
			}
			if location != nil {
				t.Errorf("expected a nil location, got %v", location)
			}
		})
	}
}
