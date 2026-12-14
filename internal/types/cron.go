package types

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
