package cron

import (
	"fmt"
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// minutesInHour and hoursInDay are what an "every N" interval has to divide evenly.
const (
	minutesInHour = 60
	hoursInDay    = 24
)

// timeShorthandWordCount is the words in "daily HH:MM"; everyShorthandWordCount is the words in "every N minutes".
const (
	timeShorthandWordCount  = 2
	everyShorthandWordCount = 3
)

// timePartsCount is the number of parts in "H:MM" (hour and minute).
const timePartsCount = 2

// allowedMinuteIntervals and allowedHourIntervals are the N values that divide 60 and 24.
// They are read-only: never change them and never return them to a caller.
var allowedMinuteIntervals = []int{1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30}
var allowedHourIntervals = []int{1, 2, 3, 4, 6, 8, 12}

// parseDailyOrWeekday reads "daily H:MM" or "weekday H:MM" (the words slice is the whole expression).
func parseDailyOrWeekday(expression string, words []string) (types.Schedule, error) {
	if len(words) != timeShorthandWordCount {
		reason := fmt.Sprintf("expected %q followed by one time like 08:00", words[0])
		return types.Schedule{}, sharederrors.NewErrInvalidSchedule(expression, FieldTime, KindSyntax, reason)
	}

	hour, minute, err := parseTimeOfDay(expression, words[1])
	if err != nil {
		return types.Schedule{}, err
	}

	schedule := types.Schedule{
		Expression:  expression,
		Form:        FormDaily,
		Canonical:   fmt.Sprintf("%d %d * * *", minute, hour),
		Minutes:     []int{minute},
		Hours:       []int{hour},
		DaysOfMonth: integerRange(1, 31),
		Months:      integerRange(1, 12),
		DaysOfWeek:  integerRange(0, 6),
	}
	if strings.EqualFold(words[0], keywordWeekday) {
		schedule.Form = FormWeekday
		schedule.Canonical = fmt.Sprintf("%d %d * * 1-5", minute, hour)
		schedule.DaysOfWeek = integerRange(1, 5)
		schedule.DayOfWeekRestricted = true
	}
	return schedule, nil
}

// parseTimeOfDay reads "H:MM" or "HH:MM" into an hour and a minute.
func parseTimeOfDay(expression string, text string) (int, int, error) {
	parts := strings.Split(text, ":")
	if len(parts) != timePartsCount || !isShortNumber(parts[0]) || len(parts[1]) != 2 || !isShortNumber(parts[1]) {
		reason := fmt.Sprintf("%q is not a time like 8:00 or 08:00", text)
		return 0, 0, sharederrors.NewErrInvalidSchedule(expression, FieldTime, KindSyntax, reason)
	}

	hour, hourErr := strconv.Atoi(parts[0])
	minute, minuteErr := strconv.Atoi(parts[1])
	if hourErr != nil || minuteErr != nil {
		return 0, 0, sharederrors.NewErrInvalidSchedule(expression, FieldTime, KindSyntax, "the time is not made of numbers")
	}
	if hour > hourBounds.maximum || minute > minuteBounds.maximum {
		reason := fmt.Sprintf("%q is outside 00:00-23:59", text)
		return 0, 0, sharederrors.NewErrInvalidSchedule(expression, FieldTime, KindOutOfRange, reason)
	}
	return hour, minute, nil
}

// parseEvery reads "every N minutes" or "every N hours" (the words slice is the whole expression).
func parseEvery(expression string, words []string) (types.Schedule, error) {
	if len(words) != everyShorthandWordCount {
		reason := `expected "every N minutes" or "every N hours"`
		return types.Schedule{}, sharederrors.NewErrInvalidSchedule(expression, FieldInterval, KindSyntax, reason)
	}

	unit := strings.ToLower(words[2])
	isMinutes := unit == "minute" || unit == "minutes"
	isHours := unit == "hour" || unit == "hours"
	if !isMinutes && !isHours {
		reason := fmt.Sprintf("unit %q must be minutes or hours", words[2])
		return types.Schedule{}, sharederrors.NewErrInvalidSchedule(expression, FieldInterval, KindSyntax, reason)
	}

	interval, err := parseInterval(expression, words[1])
	if err != nil {
		return types.Schedule{}, err
	}
	if isMinutes {
		return buildEveryMinutes(expression, interval)
	}
	return buildEveryHours(expression, interval)
}

// tooLargeInterval stands for a positive N too big for an int; guardIntervalIsAllowed rejects it.
const tooLargeInterval = -1

// parseInterval reads the N of "every N ..." as a whole number of 1 or more.
func parseInterval(expression string, text string) (int, error) {
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			reason := fmt.Sprintf("%q is not a whole number", text)
			return 0, sharederrors.NewErrInvalidSchedule(expression, FieldInterval, KindSyntax, reason)
		}
	}
	interval, err := strconv.Atoi(text)
	if err != nil && strings.Trim(text, "0") != "" {
		// A positive number too big for an int is never an allowed interval.
		return tooLargeInterval, nil
	}
	if err != nil || interval == 0 {
		reason := fmt.Sprintf("%q must be a whole number of 1 or more", text)
		return 0, sharederrors.NewErrInvalidSchedule(expression, FieldInterval, KindOutOfRange, reason)
	}
	return interval, nil
}

// buildEveryMinutes makes the schedule for "every N minutes".
func buildEveryMinutes(expression string, interval int) (types.Schedule, error) {
	if err := guardIntervalIsAllowed(expression, interval, "minutes", allowedMinuteIntervals); err != nil {
		return types.Schedule{}, err
	}
	canonical := fmt.Sprintf("*/%d * * * *", interval)
	if interval == 1 {
		canonical = "* * * * *"
	}
	return types.Schedule{
		Expression:  expression,
		Form:        FormEveryMinutes,
		Canonical:   canonical,
		Minutes:     integerSteps(interval, minutesInHour),
		Hours:       integerRange(0, 23),
		DaysOfMonth: integerRange(1, 31),
		Months:      integerRange(1, 12),
		DaysOfWeek:  integerRange(0, 6),
	}, nil
}

// buildEveryHours makes the schedule for "every N hours".
func buildEveryHours(expression string, interval int) (types.Schedule, error) {
	if err := guardIntervalIsAllowed(expression, interval, "hours", allowedHourIntervals); err != nil {
		return types.Schedule{}, err
	}
	canonical := fmt.Sprintf("0 */%d * * *", interval)
	if interval == 1 {
		canonical = "0 * * * *"
	}
	return types.Schedule{
		Expression:  expression,
		Form:        FormEveryHours,
		Canonical:   canonical,
		Minutes:     []int{0},
		Hours:       integerSteps(interval, hoursInDay),
		DaysOfMonth: integerRange(1, 31),
		Months:      integerRange(1, 12),
		DaysOfWeek:  integerRange(0, 6),
	}, nil
}

// guardIntervalIsAllowed rejects an N that does not divide 60 (minutes) or 24 (hours).
func guardIntervalIsAllowed(expression string, interval int, unit string, allowedIntervals []int) error {
	for _, allowedInterval := range allowedIntervals {
		if interval == allowedInterval {
			return nil
		}
	}
	reason := fmt.Sprintf("every %d %s does not divide evenly; allowed values are %v", interval, unit, allowedIntervals)
	if interval == tooLargeInterval {
		reason = fmt.Sprintf("that many %s does not divide evenly; allowed values are %v", unit, allowedIntervals)
	}
	return sharederrors.NewErrInvalidSchedule(expression, FieldInterval, KindUnevenInterval, reason)
}

// integerRange returns lowest, lowest+1, ... highest.
func integerRange(lowest int, highest int) []int {
	values := []int{}
	for value := lowest; value <= highest; value++ {
		values = append(values, value)
	}
	return values
}

// integerSteps returns 0, step, 2*step ... below limit.
func integerSteps(step int, limit int) []int {
	values := []int{}
	for value := 0; value < limit; value += step {
		values = append(values, value)
	}
	return values
}
