package cron

import (
	"strings"
	"time"

	// The blank import puts the tz database inside the binary, so zones load on any machine.
	_ "time/tzdata"

	"harness_cli/internal/apperrors/sharederrors"
)

// LoadZone returns the location for an IANA time-zone name (or "UTC").
// Blank names and "Local" are refused because they depend on the host machine.
func LoadZone(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return nil, sharederrors.NewErrInvalidTimeZone(name, "the time zone name is blank", nil)
	}
	if name == "Local" {
		return nil, sharederrors.NewErrInvalidTimeZone(name, "Local depends on the host; use an IANA name like Europe/Berlin", nil)
	}

	location, err := time.LoadLocation(name)
	if err != nil {
		return nil, sharederrors.NewErrInvalidTimeZone(name, "unknown time zone", err)
	}
	return location, nil
}
