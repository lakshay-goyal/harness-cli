package cron

import (
	"fmt"
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// fieldBounds describes one of the five cron fields.
type fieldBounds struct {
	name    string
	minimum int
	maximum int
	names   []string // names[i] means the value minimum+i
}

// The bounds below are read-only: never change them and never return them to a caller.
var minuteBounds = fieldBounds{name: FieldMinute, minimum: 0, maximum: 59}
var hourBounds = fieldBounds{name: FieldHour, minimum: 0, maximum: 23}
var dayOfMonthBounds = fieldBounds{name: FieldDayOfMonth, minimum: 1, maximum: 31}
var monthBounds = fieldBounds{
	name: FieldMonth, minimum: 1, maximum: 12,
	names: []string{"JAN", "FEB", "MAR", "APR", "MAY", "JUN", "JUL", "AUG", "SEP", "OCT", "NOV", "DEC"},
}
var dayOfWeekBounds = fieldBounds{
	name: FieldDayOfWeek, minimum: 0, maximum: 7,
	names: []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"},
}

// maxDigitsInNumber is how many digits a value or a step may have.
const maxDigitsInNumber = 2

// parseCronFields reads the five fields of a classic cron expression.
// The words slice must hold exactly five words.
func parseCronFields(expression string, words []string) (types.Schedule, error) {
	minutes, err := parseField(expression, words[0], minuteBounds)
	if err != nil {
		return types.Schedule{}, err
	}
	hours, err := parseField(expression, words[1], hourBounds)
	if err != nil {
		return types.Schedule{}, err
	}
	daysOfMonth, err := parseField(expression, words[2], dayOfMonthBounds)
	if err != nil {
		return types.Schedule{}, err
	}
	months, err := parseField(expression, words[3], monthBounds)
	if err != nil {
		return types.Schedule{}, err
	}
	daysOfWeek, err := parseField(expression, words[4], dayOfWeekBounds)
	if err != nil {
		return types.Schedule{}, err
	}

	schedule := types.Schedule{
		Expression:           expression,
		Form:                 FormCron,
		Canonical:            strings.ToUpper(strings.Join(words, " ")),
		Minutes:              minutes,
		Hours:                hours,
		DaysOfMonth:          daysOfMonth,
		Months:               months,
		DaysOfWeek:           foldSundaySevenIntoZero(daysOfWeek),
		DayOfMonthRestricted: !strings.HasPrefix(words[2], "*"),
		DayOfWeekRestricted:  !strings.HasPrefix(words[4], "*"),
	}
	if err := GuardScheduleCanFire(schedule); err != nil {
		return types.Schedule{}, err
	}
	return schedule, nil
}

// parseField reads one whole field: a comma list of items. It returns sorted unique values.
func parseField(expression string, text string, bounds fieldBounds) ([]int, error) {
	isWanted := make([]bool, bounds.maximum+1)
	for _, part := range strings.Split(text, ",") {
		values, err := parseFieldPart(expression, part, bounds)
		if err != nil {
			return nil, err
		}
		for _, value := range values {
			isWanted[value] = true
		}
	}

	sortedValues := []int{}
	for value := bounds.minimum; value <= bounds.maximum; value++ {
		if isWanted[value] {
			sortedValues = append(sortedValues, value)
		}
	}
	return sortedValues, nil
}

// parseFieldPart reads one list item: *, n, a-b, */n or a-b/n.
func parseFieldPart(expression string, part string, bounds fieldBounds) ([]int, error) {
	baseText, stepText, hasStep := strings.Cut(part, "/")
	step := 1
	if hasStep {
		parsedStep, err := parseStep(expression, stepText, bounds)
		if err != nil {
			return nil, err
		}
		step = parsedStep
	}

	low, high, err := parseRangeEnds(expression, baseText, hasStep, bounds)
	if err != nil {
		return nil, err
	}

	values := []int{}
	for value := low; value <= high; value += step {
		values = append(values, value)
	}
	return values, nil
}

// parseRangeEnds turns the part before the "/" into its first and last value.
func parseRangeEnds(expression string, baseText string, hasStep bool, bounds fieldBounds) (int, int, error) {
	if baseText == "*" {
		return bounds.minimum, bounds.maximum, nil
	}

	lowText, highText, isRange := strings.Cut(baseText, "-")
	if !isRange {
		if hasStep {
			return 0, 0, newFieldError(expression, bounds, KindSyntax, "a step needs * or a range before the /")
		}
		value, err := parseFieldValue(expression, baseText, bounds)
		return value, value, err
	}

	low, err := parseFieldValue(expression, lowText, bounds)
	if err != nil {
		return 0, 0, err
	}
	high, err := parseFieldValue(expression, highText, bounds)
	if err != nil {
		return 0, 0, err
	}
	if low > high {
		reason := fmt.Sprintf("range %q starts after it ends", baseText)
		return 0, 0, newFieldError(expression, bounds, KindReversedRange, reason)
	}
	return low, high, nil
}

// parseStep reads the number after a "/". It must be 1 or more and not larger than the field span.
func parseStep(expression string, stepText string, bounds fieldBounds) (int, error) {
	if !isShortNumber(stepText) {
		reason := fmt.Sprintf("step %q is not a number of 1 or 2 digits", stepText)
		return 0, newFieldError(expression, bounds, KindSyntax, reason)
	}
	step, err := strconv.Atoi(stepText)
	if err != nil || step == 0 {
		return 0, newFieldError(expression, bounds, KindSyntax, "a step must be 1 or more")
	}
	fieldSpan := bounds.maximum - bounds.minimum + 1
	if step > fieldSpan {
		reason := fmt.Sprintf("step %d is larger than the field span %d", step, fieldSpan)
		return 0, newFieldError(expression, bounds, KindOutOfRange, reason)
	}
	return step, nil
}

// parseFieldValue reads one value: 1 or 2 digits, or a three-letter name.
func parseFieldValue(expression string, text string, bounds fieldBounds) (int, error) {
	if isShortNumber(text) {
		value, err := strconv.Atoi(text)
		if err != nil {
			return 0, newFieldError(expression, bounds, KindSyntax, fmt.Sprintf("%q is not a number", text))
		}
		if value < bounds.minimum || value > bounds.maximum {
			reason := fmt.Sprintf("%d is outside %d-%d", value, bounds.minimum, bounds.maximum)
			return 0, newFieldError(expression, bounds, KindOutOfRange, reason)
		}
		return value, nil
	}

	upperText := strings.ToUpper(text)
	for index, name := range bounds.names {
		if name == upperText {
			return bounds.minimum + index, nil
		}
	}
	reason := fmt.Sprintf("%q is not a number (1-2 digits) or a three-letter name", text)
	return 0, newFieldError(expression, bounds, KindSyntax, reason)
}

// isShortNumber says whether the text is 1 or 2 ASCII digits and nothing else.
func isShortNumber(text string) bool {
	if text == "" || len(text) > maxDigitsInNumber {
		return false
	}
	for index := 0; index < len(text); index++ {
		if text[index] < '0' || text[index] > '9' {
			return false
		}
	}
	return true
}

// foldSundaySevenIntoZero makes day 7 mean day 0, then sorts and removes duplicates.
func foldSundaySevenIntoZero(daysOfWeek []int) []int {
	isWanted := make([]bool, 7)
	for _, day := range daysOfWeek {
		isWanted[day%7] = true
	}
	foldedDays := []int{}
	for day := 0; day < 7; day++ {
		if isWanted[day] {
			foldedDays = append(foldedDays, day)
		}
	}
	return foldedDays
}

// newFieldError builds the typed error for one bad field.
func newFieldError(expression string, bounds fieldBounds, kind string, reason string) error {
	return sharederrors.NewErrInvalidSchedule(expression, bounds.name, kind, reason)
}
