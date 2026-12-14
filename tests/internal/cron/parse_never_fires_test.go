package cron_test

import (
	"testing"

	cron "harness_cli/internal/cron"
	"harness_cli/internal/types"
)

// T10 (also E25, E26, E27)
func TestParseRejectsSchedulesThatCanNeverFire(t *testing.T) {
	for _, expression := range []string{"0 0 30 2 *", "0 0 31 4,6,9,11 *", "0 0 31 2 *", "0 0 30,31 2 *"} {
		t.Run("never "+expression, func(t *testing.T) {
			_, err := cron.Parse(expression)

			requireScheduleError(t, err, cron.FieldDayOfMonth, cron.KindNeverFires)
		})
	}

	validExpressions := []string{
		"0 0 31 2 1",   // both day fields restricted: Mondays in February
		"0 0 30 2 1",   // same rule
		"0 0 30 2,3 *", // March has day 30
		"0 0 29 2 *",   // leap day still parses
		"0 0 31 * *",   // some months have 31 days
		"0 0 31 */2 *", // not restricted by text; odd months have day 31
		"0 0 */31 4 *", // not restricted by text; day 1
		"0 0 30 2 1,2", // day of week restricted
	}
	for _, expression := range validExpressions {
		t.Run("valid "+expression, func(t *testing.T) {
			_, err := cron.Parse(expression)

			if err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}

// T10 (E26: the guard applies only when day of month is restricted and day of week is not)
func TestGuardScheduleCanFireOnlyChecksWhenOnlyDayOfMonthIsRestricted(t *testing.T) {
	neverFiring := types.Schedule{
		DaysOfMonth: []int{30}, Months: []int{2}, DaysOfWeek: integersBetween(0, 6),
		DayOfMonthRestricted: true, DayOfWeekRestricted: false,
	}
	requireScheduleError(t, cron.GuardScheduleCanFire(neverFiring), cron.FieldDayOfMonth, cron.KindNeverFires)

	bothRestricted := neverFiring
	bothRestricted.DayOfWeekRestricted = true
	if err := cron.GuardScheduleCanFire(bothRestricted); err != nil {
		t.Errorf("expected no error when both day fields are restricted, got %v", err)
	}

	notRestricted := neverFiring
	notRestricted.DayOfMonthRestricted = false
	if err := cron.GuardScheduleCanFire(notRestricted); err != nil {
		t.Errorf("expected no error when day of month is not restricted, got %v", err)
	}
}
