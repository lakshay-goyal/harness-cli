// Package cron reads schedules ("0 9 * * 1-5", "weekday 08:00", "every 15 minutes")
// and lists when they fire. It is pure: no files, no logging, no real clock.
package cron

// Form says which way a schedule was written.
const (
	FormCron         = "cron"
	FormDaily        = "daily"
	FormWeekday      = "weekday"
	FormEveryMinutes = "every_minutes"
	FormEveryHours   = "every_hours"
)

// Field names that an ErrInvalidSchedule carries.
const (
	FieldExpression = "expression"
	FieldMinute     = "minute"
	FieldHour       = "hour"
	FieldDayOfMonth = "day_of_month"
	FieldMonth      = "month"
	FieldDayOfWeek  = "day_of_week"
	FieldTime       = "time"
	FieldInterval   = "interval"
)

// Kind names that an ErrInvalidSchedule carries.
const (
	KindEmpty          = "empty"
	KindTooLong        = "too_long"
	KindFieldCount     = "field_count"
	KindSyntax         = "syntax"
	KindOutOfRange     = "out_of_range"
	KindReversedRange  = "reversed_range"
	KindNeverFires     = "never_fires"
	KindUnevenInterval = "uneven_interval"
)

// maxExpressionLength is the longest expression (in bytes) that Parse accepts.
const maxExpressionLength = 256

// Schedule is a parsed schedule. Build it only with Parse; treat the fields as read-only.
type Schedule struct {
	Expression           string // the input, trimmed, words joined by single spaces
	Form                 string // one of the Form constants
	Canonical            string // always a valid 5-field crontab line, names upper-cased
	Minutes              []int  // sorted, unique, 0-59
	Hours                []int  // sorted, unique, 0-23
	DaysOfMonth          []int  // sorted, unique, 1-31
	Months               []int  // sorted, unique, 1-12
	DaysOfWeek           []int  // sorted, unique, 0-6 (7 is folded into 0)
	DayOfMonthRestricted bool   // day-of-month text does not start with "*"
	DayOfWeekRestricted  bool   // day-of-week text does not start with "*"
}
