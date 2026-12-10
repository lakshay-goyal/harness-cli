package cron

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// T07
func TestParseDailyAndWeekdayShorthands(t *testing.T) {
	testCases := []struct {
		name           string
		expression     string
		wantExpression string
		wantForm       string
		wantCanonical  string
		wantMinutes    []int
		wantHours      []int
		wantDaysOfWeek []int
	}{
		{"daily two digit hour", "daily 08:00", "daily 08:00", FormDaily, "0 8 * * *", []int{0}, []int{8}, integersBetween(0, 6)},
		{"daily one digit hour", "Daily 7:05", "Daily 7:05", FormDaily, "5 7 * * *", []int{5}, []int{7}, integersBetween(0, 6)},
		{"daily upper case", "DAILY 9:00", "DAILY 9:00", FormDaily, "0 9 * * *", []int{0}, []int{9}, integersBetween(0, 6)},
		{"weekday", "weekday 08:00", "weekday 08:00", FormWeekday, "0 8 * * 1-5", []int{0}, []int{8}, integersBetween(1, 5)},
		{"weekday upper case last minute", "WEEKDAY 23:59", "WEEKDAY 23:59", FormWeekday, "59 23 * * 1-5", []int{59}, []int{23}, integersBetween(1, 5)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if schedule.Form != testCase.wantForm {
				t.Errorf("expected form %q, got %q", testCase.wantForm, schedule.Form)
			}
			if schedule.Expression != testCase.wantExpression {
				t.Errorf("expected expression %q, got %q", testCase.wantExpression, schedule.Expression)
			}
			if schedule.Canonical != testCase.wantCanonical {
				t.Errorf("expected canonical %q, got %q", testCase.wantCanonical, schedule.Canonical)
			}
			requireIntegers(t, "minutes", schedule.Minutes, testCase.wantMinutes)
			requireIntegers(t, "hours", schedule.Hours, testCase.wantHours)
			requireIntegers(t, "days of week", schedule.DaysOfWeek, testCase.wantDaysOfWeek)
		})
	}
}

// everyValues returns 0, step, 2*step ... below limit.
func everyValues(step int, limit int) []int {
	values := []int{}
	for value := 0; value < limit; value += step {
		values = append(values, value)
	}
	return values
}

// T08 (also E08 keyword case and E11 singular and plural units)
func TestParseEveryShorthandForEveryAllowedInterval(t *testing.T) {
	allowedMinutes := []int{1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30}
	for _, interval := range allowedMinutes {
		for _, unit := range []string{"minute", "minutes", "MINUTES"} {
			expression := fmt.Sprintf("every %d %s", interval, unit)
			t.Run(expression, func(t *testing.T) {
				wantCanonical := fmt.Sprintf("*/%d * * * *", interval)
				if interval == 1 {
					wantCanonical = "* * * * *"
				}

				schedule, err := Parse(expression)

				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				if schedule.Form != FormEveryMinutes {
					t.Errorf("expected form %q, got %q", FormEveryMinutes, schedule.Form)
				}
				if schedule.Canonical != wantCanonical {
					t.Errorf("expected canonical %q, got %q", wantCanonical, schedule.Canonical)
				}
				requireIntegers(t, "minutes", schedule.Minutes, everyValues(interval, 60))
				requireIntegers(t, "hours", schedule.Hours, integersBetween(0, 23))
			})
		}
	}

	allowedHours := []int{1, 2, 3, 4, 6, 8, 12}
	for _, interval := range allowedHours {
		for _, unit := range []string{"hour", "hours", "Hour"} {
			expression := fmt.Sprintf("Every %d %s", interval, unit)
			t.Run(expression, func(t *testing.T) {
				wantCanonical := fmt.Sprintf("0 */%d * * *", interval)
				if interval == 1 {
					wantCanonical = "0 * * * *"
				}

				schedule, err := Parse(expression)

				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				if schedule.Form != FormEveryHours {
					t.Errorf("expected form %q, got %q", FormEveryHours, schedule.Form)
				}
				if schedule.Canonical != wantCanonical {
					t.Errorf("expected canonical %q, got %q", wantCanonical, schedule.Canonical)
				}
				requireIntegers(t, "minutes", schedule.Minutes, []int{0})
				requireIntegers(t, "hours", schedule.Hours, everyValues(interval, 24))
			})
		}
	}
}

// T09 (also E14 time zone words and E09 odd time spellings)
func TestParseRejectsMalformedAndUnevenShorthands(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		wantField  string
		wantKind   string
	}{
		{"daily without a time", "daily", FieldTime, KindSyntax},
		{"weekday without a time", "weekday", FieldTime, KindSyntax},
		{"daily with pm", "daily 08:00 pm", FieldTime, KindSyntax},
		{"daily with a time zone word", "daily 08:00 UTC", FieldTime, KindSyntax},
		{"daily with attached pm", "daily 8:00 pm", FieldTime, KindSyntax},
		{"hour 24", "daily 24:00", FieldTime, KindOutOfRange},
		{"minute 60", "daily 08:60", FieldTime, KindOutOfRange},
		{"one digit minute", "daily 8:5", FieldTime, KindSyntax},
		{"dot instead of colon", "weekday 8.00", FieldTime, KindSyntax},
		{"three digit hour", "daily 007:05", FieldTime, KindSyntax},
		{"seconds", "daily 08:00:00", FieldTime, KindSyntax},
		{"negative hour", "daily -1:00", FieldTime, KindSyntax},
		{"signed hour", "daily +8:00", FieldTime, KindSyntax},
		{"every without a unit", "every 5", FieldInterval, KindSyntax},
		{"every with a word number", "every five minutes", FieldInterval, KindSyntax},
		{"every zero", "every 0 minutes", FieldInterval, KindOutOfRange},
		{"every with a day unit", "every 5 days", FieldInterval, KindSyntax},
		{"seven minutes", "every 7 minutes", FieldInterval, KindUnevenInterval},
		{"forty five minutes", "every 45 minutes", FieldInterval, KindUnevenInterval},
		{"sixty minutes", "every 60 minutes", FieldInterval, KindUnevenInterval},
		{"five hours", "every 5 hours", FieldInterval, KindUnevenInterval},
		{"twenty four hours", "every 24 hours", FieldInterval, KindUnevenInterval},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := Parse(testCase.expression)

			requireScheduleError(t, err, testCase.wantField, testCase.wantKind)
		})
	}
}

// T09 (R08: the uneven interval reason lists the allowed values)
func TestParseUnevenIntervalReasonListsTheAllowedValues(t *testing.T) {
	testCases := []struct {
		expression   string
		wantContains []string
	}{
		{"every 7 minutes", []string{"1", "5", "15", "30"}},
		{"every 5 hours", []string{"1", "6", "8", "12"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.expression, func(t *testing.T) {
			_, err := Parse(testCase.expression)

			var scheduleError *sharederrors.ErrInvalidSchedule
			if !errors.As(err, &scheduleError) {
				t.Fatalf("expected ErrInvalidSchedule, got %v", err)
			}
			for _, allowedValue := range testCase.wantContains {
				if !strings.Contains(scheduleError.Reason, allowedValue) {
					t.Errorf("expected reason %q to list %q", scheduleError.Reason, allowedValue)
				}
			}
		})
	}
}

// T30 (edge cases E15, E16, E17: a keyword wins over the field count)
func TestParseSendsKeywordExpressionsToTheShorthandErrors(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		wantField  string
	}{
		{"every with five words", "every * * * *", FieldInterval},
		{"daily with five words", "daily * * * *", FieldTime},
		{"weekday with five words", "weekday * * * *", FieldTime},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := Parse(testCase.expression)

			requireScheduleError(t, err, testCase.wantField, KindSyntax)
		})
	}
}

// T47 (edge case E10: odd numbers after every never panic or wrap around)
func TestParseRejectsOddIntervalNumbers(t *testing.T) {
	expressions := []string{
		"every +5 minutes",
		"every -5 minutes",
		"every 5.0 minutes",
		"every ５ minutes",
	}
	for _, expression := range expressions {
		t.Run(expression, func(t *testing.T) {
			_, err := Parse(expression)

			var scheduleError *sharederrors.ErrInvalidSchedule
			if !errors.As(err, &scheduleError) {
				t.Fatalf("expected ErrInvalidSchedule, got %v", err)
			}
			if scheduleError.Field != FieldInterval {
				t.Errorf("expected field %q, got %q", FieldInterval, scheduleError.Field)
			}
			if scheduleError.Kind != KindSyntax && scheduleError.Kind != KindOutOfRange {
				t.Errorf("expected syntax or out_of_range, got %q", scheduleError.Kind)
			}
		})
	}
}

// TestParseCallsHugeIntervalUneven checks that a positive whole number too big for an int is uneven_interval (R08).
func TestParseCallsHugeIntervalUneven(t *testing.T) {
	_, err := Parse("every 99999999999999999999 minutes")

	requireScheduleError(t, err, FieldInterval, KindUnevenInterval)
	if !strings.Contains(err.Error(), "allowed values") {
		t.Errorf("expected the reason to list allowed values, got %v", err)
	}
}
