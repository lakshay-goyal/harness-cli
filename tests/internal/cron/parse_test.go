package cron_test

import (
	"errors"
	"strings"
	"testing"

	cron "harness_cli/internal/cron"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
)

// requireScheduleError checks that err is an ErrInvalidSchedule with the given field and kind, exit code 2.
func requireScheduleError(t *testing.T, err error, wantField string, wantKind string) {
	t.Helper()
	var scheduleError *sharederrors.ErrInvalidSchedule
	if !errors.As(err, &scheduleError) {
		t.Fatalf("expected ErrInvalidSchedule, got %v", err)
	}
	if scheduleError.Field != wantField {
		t.Errorf("expected field %q, got %q (error: %v)", wantField, scheduleError.Field, err)
	}
	if scheduleError.Kind != wantKind {
		t.Errorf("expected kind %q, got %q (error: %v)", wantKind, scheduleError.Kind, err)
	}
	if scheduleError.ExitCode() != 2 {
		t.Errorf("expected exit code 2, got %d", scheduleError.ExitCode())
	}
	if scheduleError.ErrorCode() != "invalid_schedule" {
		t.Errorf("expected error code invalid_schedule, got %q", scheduleError.ErrorCode())
	}
}

// integersBetween returns lowest, lowest+1, ... highest.
func integersBetween(lowest int, highest int) []int {
	values := []int{}
	for value := lowest; value <= highest; value++ {
		values = append(values, value)
	}
	return values
}

// sameIntegers says whether two lists hold the same values in the same order.
func sameIntegers(left []int, right []int) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// requireIntegers fails the test when the list is not the wanted one.
func requireIntegers(t *testing.T, listName string, got []int, want []int) {
	t.Helper()
	if !sameIntegers(got, want) {
		t.Errorf("%s: expected %v, got %v", listName, want, got)
	}
}

// T01
func TestParseRejectsBlankTooLongAndWrongFieldCount(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		wantKind   string
	}{
		{"empty string", "", cron.KindEmpty},
		{"spaces only", "   ", cron.KindEmpty},
		{"tab only", "\t", cron.KindEmpty},
		{"newline only", "\n", cron.KindEmpty},
		{"300 characters", strings.Repeat("1,", 150) + "1 * * * *", cron.KindTooLong},
		{"six fields", "0 0 0 * * *", cron.KindFieldCount},
		{"three fields", "0 0 *", cron.KindFieldCount},
		{"first word looks like a keyword but is not", "dailyx 9:00", cron.KindFieldCount},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			requireScheduleError(t, err, cron.FieldExpression, testCase.wantKind)
			if schedule.Canonical != "" {
				t.Errorf("expected the zero Schedule on error, got %+v", schedule)
			}
		})
	}
}

// T02
func TestParseRejectsUnsupportedSyntaxNamingTheField(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		wantField  string
	}{
		{"step of zero", "*/0 * * * *", cron.FieldMinute},
		{"step on a single value", "5/15 * * * *", cron.FieldMinute},
		{"empty list item", "1,,2 * * * *", cron.FieldMinute},
		{"trailing comma", "0 1, * * *", cron.FieldHour},
		{"leading comma", ",1 * * * *", cron.FieldMinute},
		{"only commas", "0 ,,, * * *", cron.FieldHour},
		{"plus sign", "+5 * * * *", cron.FieldMinute},
		{"three digits", "005 * * * *", cron.FieldMinute},
		{"full day name", "0 0 * * MONDAY", cron.FieldDayOfWeek},
		{"L in day of month", "0 0 L * *", cron.FieldDayOfMonth},
		{"hash in day of week", "0 0 * * 1#2", cron.FieldDayOfWeek},
		{"question mark", "0 0 ? * *", cron.FieldDayOfMonth},
		{"macro", "@daily", cron.FieldExpression},
		{"reboot macro", "@reboot", cron.FieldExpression},
		{"macro with five words", "@daily * * * *", cron.FieldExpression},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := cron.Parse(testCase.expression)

			requireScheduleError(t, err, testCase.wantField, cron.KindSyntax)
		})
	}
}

// T03
func TestParseRejectsOutOfRangeValuesAndReversedRanges(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		wantField  string
		wantKind   string
	}{
		{"minute 60", "60 * * * *", cron.FieldMinute, cron.KindOutOfRange},
		{"hour 24", "* 24 * * *", cron.FieldHour, cron.KindOutOfRange},
		{"day of month 0", "* * 0 * *", cron.FieldDayOfMonth, cron.KindOutOfRange},
		{"day of month 32", "* * 32 * *", cron.FieldDayOfMonth, cron.KindOutOfRange},
		{"month 13", "* * * 13 *", cron.FieldMonth, cron.KindOutOfRange},
		{"day of week 8", "* * * * 8", cron.FieldDayOfWeek, cron.KindOutOfRange},
		{"step larger than the span", "*/61 * * * *", cron.FieldMinute, cron.KindOutOfRange},
		{"reversed minute range", "5-1 * * * *", cron.FieldMinute, cron.KindReversedRange},
		{"reversed day name range", "0 0 * * FRI-MON", cron.FieldDayOfWeek, cron.KindReversedRange},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := cron.Parse(testCase.expression)

			requireScheduleError(t, err, testCase.wantField, testCase.wantKind)
		})
	}
}

// T04
func TestParseExpandsCronFieldsIntoSortedUniqueValues(t *testing.T) {
	testCases := []struct {
		name            string
		expression      string
		wantMinutes     []int
		wantHours       []int
		wantDaysOfMonth []int
		wantMonths      []int
		wantDaysOfWeek  []int
	}{
		{
			"every field is a star", "* * * * *",
			integersBetween(0, 59), integersBetween(0, 23), integersBetween(1, 31), integersBetween(1, 12), integersBetween(0, 6),
		},
		{
			"duplicates collapse", "1,1,1 * * * *",
			[]int{1}, integersBetween(0, 23), integersBetween(1, 31), integersBetween(1, 12), integersBetween(0, 6),
		},
		{
			"unsorted list is sorted", "3,1,2 * * * *",
			[]int{1, 2, 3}, integersBetween(0, 23), integersBetween(1, 31), integersBetween(1, 12), integersBetween(0, 6),
		},
		{
			"the PRD trigger", "0 9,13,18 * * 1-5",
			[]int{0}, []int{9, 13, 18}, integersBetween(1, 31), integersBetween(1, 12), integersBetween(1, 5),
		},
		{
			"steps in every field", "*/15 */6 1-10/3 */4 *",
			[]int{0, 15, 30, 45}, []int{0, 6, 12, 18}, []int{1, 4, 7, 10}, []int{1, 5, 9}, integersBetween(0, 6),
		},
		{
			"range with a step", "10-20/5 * * * *",
			[]int{10, 15, 20}, integersBetween(0, 23), integersBetween(1, 31), integersBetween(1, 12), integersBetween(0, 6),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if schedule.Form != cron.FormCron {
				t.Errorf("expected form %q, got %q", cron.FormCron, schedule.Form)
			}
			if schedule.Canonical != testCase.expression {
				t.Errorf("expected canonical %q, got %q", testCase.expression, schedule.Canonical)
			}
			requireIntegers(t, "minutes", schedule.Minutes, testCase.wantMinutes)
			requireIntegers(t, "hours", schedule.Hours, testCase.wantHours)
			requireIntegers(t, "days of month", schedule.DaysOfMonth, testCase.wantDaysOfMonth)
			requireIntegers(t, "months", schedule.Months, testCase.wantMonths)
			requireIntegers(t, "days of week", schedule.DaysOfWeek, testCase.wantDaysOfWeek)
		})
	}
}

// T05
func TestParseAcceptsMonthAndDayNamesInAnyCase(t *testing.T) {
	testCases := []struct {
		name           string
		expression     string
		wantCanonical  string
		wantMonths     []int
		wantDaysOfWeek []int
	}{
		{"names in ranges", "0 9 * jan-Mar mon-fri", "0 9 * JAN-MAR MON-FRI", []int{1, 2, 3}, integersBetween(1, 5)},
		{"names in a list", "0 9 * * SUN,sat", "0 9 * * SUN,SAT", integersBetween(1, 12), []int{0, 6}},
		{"mixed case month", "0 9 * Dec *", "0 9 * DEC *", []int{12}, integersBetween(0, 6)},
		{"whole name ranges", "0 0 * JAN-DEC SUN-SAT", "0 0 * JAN-DEC SUN-SAT", integersBetween(1, 12), integersBetween(0, 6)},
		{"day names in a list", "0 0 * * Mon,Tue", "0 0 * * MON,TUE", integersBetween(1, 12), []int{1, 2}},
		{"name next to number", "0 0 * * sun-7", "0 0 * * SUN-7", integersBetween(1, 12), integersBetween(0, 6)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if schedule.Canonical != testCase.wantCanonical {
				t.Errorf("expected canonical %q, got %q", testCase.wantCanonical, schedule.Canonical)
			}
			requireIntegers(t, "months", schedule.Months, testCase.wantMonths)
			requireIntegers(t, "days of week", schedule.DaysOfWeek, testCase.wantDaysOfWeek)
		})
	}
}

// T06
func TestParseFoldsSundaySevenAndRecordsRestriction(t *testing.T) {
	testCases := []struct {
		name                     string
		expression               string
		wantDaysOfWeek           []int
		wantDayOfMonthRestricted bool
		wantDayOfWeekRestricted  bool
	}{
		{"seven is sunday", "0 9 * * 7", []int{0}, false, true},
		{"zero to seven", "0 9 * * 0-7", integersBetween(0, 6), false, true},
		{"star step is not restricted", "0 9 * * */2", []int{0, 2, 4, 6}, false, false},
		{"day of month is restricted", "0 9 1 * *", integersBetween(0, 6), true, false},
		{"both stars", "0 9 * * *", integersBetween(0, 6), false, false},
		{"day of month star step and a weekday", "0 9 */2 * 1", []int{1}, false, true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			requireIntegers(t, "days of week", schedule.DaysOfWeek, testCase.wantDaysOfWeek)
			if schedule.DayOfMonthRestricted != testCase.wantDayOfMonthRestricted {
				t.Errorf("DayOfMonthRestricted: expected %v, got %v", testCase.wantDayOfMonthRestricted, schedule.DayOfMonthRestricted)
			}
			if schedule.DayOfWeekRestricted != testCase.wantDayOfWeekRestricted {
				t.Errorf("DayOfWeekRestricted: expected %v, got %v", testCase.wantDayOfWeekRestricted, schedule.DayOfWeekRestricted)
			}
		})
	}
}

// T24 (edge case E02: the 256 limit is a boundary)
func TestParseAcceptsExactly256BytesAndRejects257(t *testing.T) {
	exactlyAtLimit := "00" + strings.Repeat(",0", 123) + " * * * *"
	oneOverLimit := "0" + strings.Repeat(",0", 124) + " * * * *"
	if len(exactlyAtLimit) != 256 || len(oneOverLimit) != 257 {
		t.Fatalf("test setup is wrong: %d and %d bytes", len(exactlyAtLimit), len(oneOverLimit))
	}

	schedule, err := cron.Parse(exactlyAtLimit)
	if err != nil {
		t.Fatalf("expected 256 bytes to be accepted, got %v", err)
	}
	requireIntegers(t, "minutes", schedule.Minutes, []int{0})

	_, err = cron.Parse(oneOverLimit)
	requireScheduleError(t, err, cron.FieldExpression, cron.KindTooLong)
}

// T25 (edge case E03: the length check counts bytes)
func TestParseCountsLengthInBytesNotCharacters(t *testing.T) {
	_, err := cron.Parse(strings.Repeat("é", 128))
	requireScheduleError(t, err, cron.FieldExpression, cron.KindFieldCount)

	_, err = cron.Parse(strings.Repeat("é", 129))
	requireScheduleError(t, err, cron.FieldExpression, cron.KindTooLong)
}

// T26 (edge case E03: non-ASCII text is a syntax error that names the field)
func TestParseRejectsNonASCIIFieldsAsSyntaxErrors(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		wantField  string
	}{
		{"cjk day name", "0 9 * * 月", cron.FieldDayOfWeek},
		{"emoji", "0 9 * * 😀", cron.FieldDayOfWeek},
		{"cjk minute", "月 9 * * *", cron.FieldMinute},
		{"escape byte in a field", "0 9 * * \x1b", cron.FieldDayOfWeek},
		{"nul byte in a field", "0 9 * * *\x00", cron.FieldDayOfWeek},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := cron.Parse(testCase.expression)

			requireScheduleError(t, err, testCase.wantField, cron.KindSyntax)
		})
	}
}

// T28 (edge cases E05, E06: only spaces and tabs separate words)
func TestParseRejectsOtherWhitespaceInsideTheExpression(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
	}{
		{"newline between fields", "0 9 * *\n1"},
		{"carriage return between fields", "0 9 * *\r1"},
		{"non-breaking space", "0 9 * * *"},
		{"ideographic space", "0　9 * * *"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := cron.Parse(testCase.expression)

			requireScheduleError(t, err, cron.FieldExpression, cron.KindSyntax)
		})
	}
}

// T29 (edge case E07: Expression and Canonical do not depend on whitespace)
func TestParseTrimsAndJoinsWordsWithSingleSpaces(t *testing.T) {
	testCases := []struct {
		name           string
		expression     string
		wantExpression string
		wantCanonical  string
	}{
		{"tabs and extra spaces", "  0\t9  *  * 1-5\t", "0 9 * * 1-5", "0 9 * * 1-5"},
		{"shorthand with extra spaces", "\tdaily    9:00 ", "daily 9:00", "0 9 * * *"},
		{"already clean", "0 9 * * 1-5", "0 9 * * 1-5", "0 9 * * 1-5"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if schedule.Expression != testCase.wantExpression {
				t.Errorf("expected expression %q, got %q", testCase.wantExpression, schedule.Expression)
			}
			if schedule.Canonical != testCase.wantCanonical {
				t.Errorf("expected canonical %q, got %q", testCase.wantCanonical, schedule.Canonical)
			}
		})
	}
}

// T31 (edge cases E18, E19: step rules in every field)
func TestParseStepsUseTheFieldSpan(t *testing.T) {
	validCases := []struct {
		name       string
		expression string
		listName   string
		pickList   func(schedule types.Schedule) []int
		want       []int
	}{
		{"minute star over 60", "*/60 * * * *", "minutes", func(s types.Schedule) []int { return s.Minutes }, []int{0}},
		{"minute star over 59", "*/59 * * * *", "minutes", func(s types.Schedule) []int { return s.Minutes }, []int{0, 59}},
		{"minute star over 1", "*/1 * * * *", "minutes", func(s types.Schedule) []int { return s.Minutes }, integersBetween(0, 59)},
		{"range step bigger than range", "1-5/10 * * * *", "minutes", func(s types.Schedule) []int { return s.Minutes }, []int{1}},
		{"hour star over 24", "0 */24 * * *", "hours", func(s types.Schedule) []int { return s.Hours }, []int{0}},
		{"day of month star over 31", "0 0 */31 * *", "days of month", func(s types.Schedule) []int { return s.DaysOfMonth }, []int{1}},
		{"month star over 12", "0 0 * */12 *", "months", func(s types.Schedule) []int { return s.Months }, []int{1}},
		{"day of week star over 3", "0 0 * * */3", "days of week", func(s types.Schedule) []int { return s.DaysOfWeek }, []int{0, 3, 6}},
		{"day of week star over 7 folds seven", "0 0 * * */7", "days of week", func(s types.Schedule) []int { return s.DaysOfWeek }, []int{0}},
		{"day of week star over 8", "0 0 * * */8", "days of week", func(s types.Schedule) []int { return s.DaysOfWeek }, []int{0}},
	}
	for _, testCase := range validCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			requireIntegers(t, testCase.listName, testCase.pickList(schedule), testCase.want)
		})
	}

	errorCases := []struct {
		name       string
		expression string
		wantField  string
		wantKind   string
	}{
		{"range step of zero", "1-5/0 * * * *", cron.FieldMinute, cron.KindSyntax},
		{"empty step after a range", "5-10/ * * * *", cron.FieldMinute, cron.KindSyntax},
		{"empty step after a star", "*/ * * * *", cron.FieldMinute, cron.KindSyntax},
		{"hour step over the span", "0 */25 * * *", cron.FieldHour, cron.KindOutOfRange},
		{"day of month step over the span", "0 0 */32 * *", cron.FieldDayOfMonth, cron.KindOutOfRange},
		{"month step over the span", "0 0 * */13 *", cron.FieldMonth, cron.KindOutOfRange},
		{"day of week step over the span", "0 0 * * */9", cron.FieldDayOfWeek, cron.KindOutOfRange},
	}
	for _, testCase := range errorCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := cron.Parse(testCase.expression)

			requireScheduleError(t, err, testCase.wantField, testCase.wantKind)
		})
	}
}

// T32 (edge case E20: day-of-week ranges that include 7)
func TestParseFoldsSevenInDayOfWeekRanges(t *testing.T) {
	validCases := []struct {
		expression string
		want       []int
	}{
		{"0 0 * * 5-7", []int{0, 5, 6}},
		{"0 0 * * 7-7", []int{0}},
		{"0 0 * * 0-7/7", []int{0}},
		{"0 0 * * 7,0", []int{0}},
		{"0 0 * * sun-7", integersBetween(0, 6)},
	}
	for _, testCase := range validCases {
		t.Run(testCase.expression, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			requireIntegers(t, "days of week", schedule.DaysOfWeek, testCase.want)
		})
	}

	for _, expression := range []string{"0 0 * * 6-0", "0 0 * * SAT-SUN"} {
		t.Run(expression, func(t *testing.T) {
			_, err := cron.Parse(expression)

			requireScheduleError(t, err, cron.FieldDayOfWeek, cron.KindReversedRange)
		})
	}
}

// T33 (edge case E21: names with steps, in the wrong field, or reversed)
func TestParseRejectsMisusedNames(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		wantField  string
		wantKind   string
	}{
		{"month name with a step", "0 0 * JAN/2 *", cron.FieldMonth, cron.KindSyntax},
		{"star step with a name", "0 0 * */MON *", cron.FieldMonth, cron.KindSyntax},
		{"day name with a step", "0 0 * * MON/2", cron.FieldDayOfWeek, cron.KindSyntax},
		{"reversed month names", "0 0 * FEB-jan *", cron.FieldMonth, cron.KindReversedRange},
		{"full month name", "0 0 * JANUARY *", cron.FieldMonth, cron.KindSyntax},
		{"day name in the month field", "0 0 * SUN *", cron.FieldMonth, cron.KindSyntax},
		{"month name in the day field", "0 0 * * JAN", cron.FieldDayOfWeek, cron.KindSyntax},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := cron.Parse(testCase.expression)

			requireScheduleError(t, err, testCase.wantField, testCase.wantKind)
		})
	}
}

// T34 (edge case E22: one or two digits only)
func TestParseAcceptsOnlyOneOrTwoDigits(t *testing.T) {
	schedule, err := cron.Parse("00 09 * * 0")
	if err != nil {
		t.Fatalf("expected no error for two-digit values, got %v", err)
	}
	requireIntegers(t, "minutes", schedule.Minutes, []int{0})
	requireIntegers(t, "hours", schedule.Hours, []int{9})
	requireIntegers(t, "days of week", schedule.DaysOfWeek, []int{0})

	for _, expression := range []string{"007 * * * *", "0x5 * * * *"} {
		t.Run(expression, func(t *testing.T) {
			_, err := cron.Parse(expression)

			requireScheduleError(t, err, cron.FieldMinute, cron.KindSyntax)
		})
	}
}

// T35 (edge case E23: overlapping and star lists)
func TestParseMergesOverlappingListItems(t *testing.T) {
	schedule, err := cron.Parse("1-5,3-7 * * * *")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	requireIntegers(t, "minutes", schedule.Minutes, integersBetween(1, 7))

	schedule, err = cron.Parse("0 0 *,5 * *")
	if err != nil {
		t.Fatalf("expected no error for a list with a star, got %v", err)
	}
	requireIntegers(t, "days of month", schedule.DaysOfMonth, integersBetween(1, 31))
	if schedule.DayOfMonthRestricted {
		t.Error("expected a day-of-month text starting with * to be not restricted")
	}
}

// T36 (edge case E24: restricted follows the text, not the values)
func TestParseRestrictionFollowsTheTextNotTheValues(t *testing.T) {
	testCases := []struct {
		name                     string
		expression               string
		wantDayOfMonthRestricted bool
		wantDayOfWeekRestricted  bool
	}{
		{"zero to six matches every day but is restricted", "0 0 * * 0-6", false, true},
		{"list that ends in a star", "0 0 1,* * *", true, false},
		{"list that starts with a star", "0 0 *,1 * *", false, false},
		{"star step", "0 0 */2 * */2", false, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			schedule, err := cron.Parse(testCase.expression)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if schedule.DayOfMonthRestricted != testCase.wantDayOfMonthRestricted {
				t.Errorf("DayOfMonthRestricted: expected %v, got %v", testCase.wantDayOfMonthRestricted, schedule.DayOfMonthRestricted)
			}
			if schedule.DayOfWeekRestricted != testCase.wantDayOfWeekRestricted {
				t.Errorf("DayOfWeekRestricted: expected %v, got %v", testCase.wantDayOfWeekRestricted, schedule.DayOfWeekRestricted)
			}
		})
	}
}

// T44 (edge case E38: Parse is repeatable and returns fresh slices)
func TestParseReturnsEqualValuesAndFreshSlicesOnEveryCall(t *testing.T) {
	first, err := cron.Parse("*/15 9 * * 1-5")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	first.Minutes[0] = 59
	first.DaysOfWeek = append(first.DaysOfWeek[:0], 3)

	second, err := cron.Parse("*/15 9 * * 1-5")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	requireIntegers(t, "minutes", second.Minutes, []int{0, 15, 30, 45})
	requireIntegers(t, "days of week", second.DaysOfWeek, integersBetween(1, 5))
	third, _ := cron.Parse("*/15 9 * * 1-5")
	if second.Canonical != third.Canonical || !sameIntegers(second.Minutes, third.Minutes) {
		t.Error("expected two calls with the same input to give equal schedules")
	}
}
