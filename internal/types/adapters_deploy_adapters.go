package types

import (
	"context"
)

// RunLock is the one-live-run lock file. It holds no staleness rule: the service decides what is stale.
type RunLock interface {
	// TryAcquire creates the lock with content; false means it is already held.
	TryAcquire(content []byte) (bool, error)
	// ReadHolder returns the lock content; fs.ErrNotExist when the lock is free.
	ReadHolder() ([]byte, error)
	// Release removes the lock; a missing lock is not an error.
	Release() error
	// ReplaceStale takes <lockPath>.takeover (exclusive create; held → false), re-reads the lock, and only when it is
	// byte-equal to expectedHolder removes it and exclusive-creates it with content. The takeover file it made is
	// removed on every path.
	ReplaceStale(expectedHolder, content []byte) (bool, error)
}

// SchedulerEntry is one thing the OS scheduler runs.
type SchedulerEntry struct {
	ID                string             `json:"id"`
	Schedule          string             `json:"schedule"` // 5 crontab fields; "* * * * *" for minute_tick
	ScheduleMode      string             `json:"schedule_mode"`
	CalendarIntervals []CalendarInterval `json:"calendar_intervals"` // launchd, calendar mode only
	Command           []string           `json:"command"`
	Environment       []string           `json:"environment"` // KEY=VALUE, sorted
	WorkingDirectory  string             `json:"working_directory"`
	LogPath           string             `json:"log_path"`
}

// CalendarInterval is one launchd StartCalendarInterval dict; nil means any value.
type CalendarInterval struct {
	Month   *int `json:"month,omitempty"`
	Day     *int `json:"day,omitempty"`
	Weekday *int `json:"weekday,omitempty"`
	Hour    *int `json:"hour,omitempty"`
	Minute  *int `json:"minute,omitempty"`
}

// Deployer installs and removes scheduler entries. It holds no business rules.
type Deployer interface {
	// Name is the scheduler: crontab, launchd or fake.
	Name() string
	// Install adds the entry, replacing an entry with the same ID.
	Install(ctx context.Context, entry SchedulerEntry) error
	// Uninstall removes the entry; a missing entry is not an error.
	Uninstall(ctx context.Context, entryID string) error
}
