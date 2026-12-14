package cron

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// longestDaysInMonth is read-only: never change it. It lists the most days each month can have; February counts 29.
var longestDaysInMonth = [13]int{0, 31, 29, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

// GuardScheduleCanFire rejects a schedule whose day of month never exists in its months (like 30 February).
// It only checks when day of month is restricted and day of week is not, because otherwise the either-day rule applies.
func GuardScheduleCanFire(schedule types.Schedule) error {
	if !schedule.DayOfMonthRestricted || schedule.DayOfWeekRestricted {
		return nil
	}
	for _, month := range schedule.Months {
		for _, day := range schedule.DaysOfMonth {
			if day <= longestDaysInMonth[month] {
				return nil
			}
		}
	}
	reason := fmt.Sprintf("no selected month has the selected day of month %v", schedule.DaysOfMonth)
	return sharederrors.NewErrInvalidSchedule(schedule.Expression, FieldDayOfMonth, KindNeverFires, reason)
}
