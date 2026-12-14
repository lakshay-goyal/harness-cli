package cron

import (
	"time"

	"harness_cli/internal/types"
)

// NextFireTimes lists every instant t with from < t <= until at which the schedule fires in location.
// The result is ascending, has no duplicates, and each time is on a whole minute and shown in location.
// A nil location means UTC. An empty window or an empty schedule gives an empty list.
func NextFireTimes(schedule types.Schedule, location *time.Location, from time.Time, until time.Time) []time.Time {
	// 1. Fill in the defaults and stop early when there is nothing to do.
	if location == nil {
		location = time.UTC
	}
	fireTimes := []time.Time{}
	if !until.After(from) || len(schedule.Minutes) == 0 || len(schedule.Hours) == 0 {
		return fireTimes
	}

	// 2. Walk each local calendar date of the window. Dates are held at noon UTC so a
	//    daylight saving change never touches the walk itself.
	firstLocal := from.In(location)
	lastLocal := until.In(location)
	date := time.Date(firstLocal.Year(), firstLocal.Month(), firstLocal.Day(), 12, 0, 0, 0, time.UTC)
	lastDate := time.Date(lastLocal.Year(), lastLocal.Month(), lastLocal.Day(), 12, 0, 0, 0, time.UTC)
	for !date.After(lastDate) {
		if dayMatches(schedule, date) {
			fireTimes = appendFireTimesOfDay(fireTimes, schedule, location, date, from, until)
		}
		date = date.AddDate(0, 0, 1)
	}
	return fireTimes
}

// CountFireTimes returns how many times the schedule fires in (from, until].
func CountFireTimes(schedule types.Schedule, location *time.Location, from, until time.Time) int {
	return len(NextFireTimes(schedule, location, from, until))
}

// appendFireTimesOfDay adds the fire times of one matching date that are inside the window.
func appendFireTimesOfDay(fireTimes []time.Time, schedule types.Schedule, location *time.Location, date time.Time, from time.Time, until time.Time) []time.Time {
	for _, hour := range schedule.Hours {
		for _, minute := range schedule.Minutes {
			instant := ResolveWallClock(date.Year(), date.Month(), date.Day(), hour, minute, location)
			if !instant.After(from) || instant.After(until) {
				continue
			}
			// Two matches inside a daylight saving gap land on the same instant; fire once.
			if len(fireTimes) > 0 && instant.Equal(fireTimes[len(fireTimes)-1]) {
				continue
			}
			fireTimes = append(fireTimes, instant)
		}
	}
	return fireTimes
}

// dayMatches says whether the schedule allows this calendar date (held at noon UTC).
// When both day fields are restricted, either one matching is enough. Otherwise both must match.
func dayMatches(schedule types.Schedule, day time.Time) bool {
	if !containsInteger(schedule.Months, int(day.Month())) {
		return false
	}
	dayOfMonthMatches := containsInteger(schedule.DaysOfMonth, day.Day())
	dayOfWeekMatches := containsInteger(schedule.DaysOfWeek, int(day.Weekday()))
	if schedule.DayOfMonthRestricted && schedule.DayOfWeekRestricted {
		return dayOfMonthMatches || dayOfWeekMatches
	}
	return dayOfMonthMatches && dayOfWeekMatches
}

// containsInteger says whether the list holds the wanted value.
func containsInteger(values []int, wanted int) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
