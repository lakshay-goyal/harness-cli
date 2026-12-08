package cron

import "time"

// probeDistance is how far before and after a wall clock time we look for the zone's offset.
// Zone offsets run from -12 h to +14 h, so the true instant can lie up to 14 h before the
// wall clock read as UTC. 24 h is wider than that, so one probe always lands before a change.
const probeDistance = 24 * time.Hour

// resolveWallClock turns a local wall clock time into one instant, even at a daylight saving change.
// A time that happens twice gives the earlier instant. A time that never happens (a gap)
// gives the first instant after the gap.
func resolveWallClock(year int, month time.Month, day, hour, minute int, location *time.Location) time.Time {
	// The wall clock as if it were UTC. We subtract a zone offset from it to get a real instant.
	wallClockAsUTC := time.Date(year, month, day, hour, minute, 0, 0, time.UTC)

	offsetBefore := offsetInSecondsAt(wallClockAsUTC.Add(-probeDistance), location)
	offsetAfter := offsetInSecondsAt(wallClockAsUTC.Add(probeDistance), location)

	// Try both offsets, and keep the instants whose local reading is the wall clock.
	candidateOffsets := []int{offsetBefore}
	if offsetAfter != offsetBefore {
		candidateOffsets = append(candidateOffsets, offsetAfter)
	}
	foundMatch := false
	var earliestMatch time.Time
	for _, offsetInSeconds := range candidateOffsets {
		instant := wallClockAsUTC.Add(-time.Duration(offsetInSeconds) * time.Second)
		if !readsAsWallClock(instant, wallClockAsUTC, location) {
			continue
		}
		if !foundMatch || instant.Before(earliestMatch) {
			earliestMatch = instant
			foundMatch = true
		}
	}
	if foundMatch {
		return earliestMatch.In(location)
	}

	// No match means the clock jumped over this time. Use the start of the zone period after the gap.
	instantAfterGap := wallClockAsUTC.Add(-time.Duration(offsetBefore) * time.Second)
	periodStart, _ := instantAfterGap.In(location).ZoneBounds()
	if periodStart.IsZero() {
		return instantAfterGap.In(location)
	}
	return periodStart.In(location)
}

// offsetInSecondsAt returns the zone's offset from UTC at an instant.
func offsetInSecondsAt(instant time.Time, location *time.Location) int {
	_, offsetInSeconds := instant.In(location).Zone()
	return offsetInSeconds
}

// readsAsWallClock says whether the instant shows the wanted wall clock time in the zone.
func readsAsWallClock(instant time.Time, wallClockAsUTC time.Time, location *time.Location) bool {
	local := instant.In(location)
	return local.Year() == wallClockAsUTC.Year() && local.Month() == wallClockAsUTC.Month() &&
		local.Day() == wallClockAsUTC.Day() && local.Hour() == wallClockAsUTC.Hour() &&
		local.Minute() == wallClockAsUTC.Minute()
}
