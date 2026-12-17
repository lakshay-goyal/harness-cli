package deploymodels

import "time"

// CurrentDeploymentSchemaVersion is the version of the deploy/deployment.json format this Forge reads and writes.
const CurrentDeploymentSchemaVersion = 1

// The deploy targets, deployment statuses and schedule modes (S51).
const (
	// DeployTargetLocalCron is the only target in v1: the local crontab or launchd.
	DeployTargetLocalCron = "local-cron"

	DeploymentStatusCanary     = "canary"     // installed; the first runs are counted
	DeploymentStatusLive       = "live"       // the canary passed
	DeploymentStatusUndeployed = "undeployed" // the scheduler entry was removed

	ScheduleModeCalendar   = "calendar"    // the scheduler fires at the schedule's own times
	ScheduleModeMinuteTick = "minute_tick" // the scheduler fires every minute and Forge filters the times
)

// Deployment is the saved deploy/deployment.json: what was installed, where, and how far the canary got.
type Deployment struct {
	SchemaVersion      int        `json:"schema_version"`
	Target             string     `json:"target"`    // local-cron
	Scheduler          string     `json:"scheduler"` // crontab | launchd | fake
	EntryID            string     `json:"entry_id"`  // forge-<12 hex>
	Status             string     `json:"status"`
	SpecHash           string     `json:"spec_hash"`   // 64 lowercase hex (S05 SpecHash)
	IntentHash         string     `json:"intent_hash"` // S04 IntentHash
	Autonomy           string     `json:"autonomy"`    // L0..L3
	CanaryRunsRequired int        `json:"canary_runs_required"`
	GoodCanaryRuns     int        `json:"good_canary_runs"`
	Schedule           string     `json:"schedule"` // the parsed text, e.g. "0 9,13,18 * * 1-5"
	TimeZone           string     `json:"time_zone"`
	ScheduleMode       string     `json:"schedule_mode"`      // calendar | minute_tick
	InstalledSchedule  string     `json:"installed_schedule"` // crontab fields actually installed
	Command            []string   `json:"command"`
	DeployedAt         time.Time  `json:"deployed_at"`
	LiveAt             *time.Time `json:"live_at,omitempty"`
	UndeployedAt       *time.Time `json:"undeployed_at,omitempty"`
	LastFireAt         *time.Time `json:"last_fire_at,omitempty"`
	RequiredSecrets    []string   `json:"required_secrets"`    // env names only, never values
	Framework          string     `json:"framework,omitempty"` // what each run starts (D1671); "" = typescript
	// PythonPath is the python every run of a Python export starts. "" in an older file: FORGE_PYTHON_COMMAND as before.
	PythonPath string `json:"python_path,omitempty"`
}
