package benchmodels

import "time"

// CurrentBenchRunSchemaVersion is the version of run.json and task.json.
const CurrentBenchRunSchemaVersion = 1

// BenchRunStatus is the state of a whole bench run.
type BenchRunStatus string

// The states of a bench run.
const (
	BenchRunStatusRunning    BenchRunStatus = "running"
	BenchRunStatusCompleted  BenchRunStatus = "completed"  // every task completed
	BenchRunStatusIncomplete BenchRunStatus = "incomplete" // at least one error_infra, none cancelled
	BenchRunStatusCancelled  BenchRunStatus = "cancelled"
)

// BenchTaskStatus is the state of one task in a run.
type BenchTaskStatus string

// The states of one bench task.
const (
	BenchTaskStatusPending    BenchTaskStatus = "pending"
	BenchTaskStatusCompleted  BenchTaskStatus = "completed"   // Forge finished with a scorable result
	BenchTaskStatusErrorInfra BenchTaskStatus = "error_infra" // never scored
	BenchTaskStatusCancelled  BenchTaskStatus = "cancelled"
	BenchTaskStatusNotRun     BenchTaskStatus = "not_run" // stopped before starting (for example the cost limit)
)

// BenchInfraReason says why a task is error_infra.
type BenchInfraReason string

// The reasons a bench task is error_infra.
const (
	BenchInfraReasonNone                  BenchInfraReason = ""
	BenchInfraReasonWorkspaceFailed       BenchInfraReason = "workspace_failed"
	BenchInfraReasonStartFailed           BenchInfraReason = "start_failed"
	BenchInfraReasonTimeout               BenchInfraReason = "timeout"
	BenchInfraReasonOutputTruncated       BenchInfraReason = "output_truncated"
	BenchInfraReasonMalformedOutput       BenchInfraReason = "malformed_output"
	BenchInfraReasonInternalError         BenchInfraReason = "internal_error"         // child exit 1
	BenchInfraReasonDependencyUnavailable BenchInfraReason = "dependency_unavailable" // child exit 9
	BenchInfraReasonHarnessError          BenchInfraReason = "harness_error"          // child exit 2, 3, 4
	BenchInfraReasonCrashed               BenchInfraReason = "crashed"                // -1 or an unknown code
	BenchInfraReasonCostLimit             BenchInfraReason = "cost_limit"             // max-cost reached before this run started
)

// BenchRunOptions are the inputs of one bench run (flags of forge bench run; S70 fills them per arm).
type BenchRunOptions struct {
	TasksDirectory  string        // "" = embedded seed tasks
	Filter          string        // comma list of task ids or categories; "" = all
	OutputDirectory string        // relative to the project folder; default ".forge-bench"
	Parallelism     int           // 1..8
	TaskTimeout     time.Duration // 1m..6h
	BinaryPath      string        // "" = the running forge binary
	Label           string        // optional, e.g. "baseline" (S70)
	Repetitions     int           // 1..5; 0 means the default 1
	Models          string        // optional comma list of model ids; one run per model
	MaxCostUSD      *float64      // stop starting new runs when known cost plus the unknown-cost allowance reaches this
}

// BenchTaskRun is one task's result, saved as task.json.
type BenchTaskRun struct {
	SchemaVersion  int              `json:"schema_version"`
	RunID          string           `json:"run_id"`
	TaskID         string           `json:"task_id"`
	Category       string           `json:"category"`
	Difficulty     string           `json:"difficulty"`
	CombinationID  string           `json:"combination_id,omitempty"`
	Framework      string           `json:"framework,omitempty"`
	Model          string           `json:"model,omitempty"`
	Repetition     int              `json:"repetition,omitempty"`
	Status         BenchTaskStatus  `json:"status"`
	InfraReason    BenchInfraReason `json:"infra_reason,omitempty"`
	ExitCode       int              `json:"exit_code"` // -1 when it never exited by itself
	StartedAt      *time.Time       `json:"started_at,omitempty"`
	FinishedAt     *time.Time       `json:"finished_at,omitempty"`
	WallSeconds    float64          `json:"wall_seconds"`
	EventLines     int              `json:"event_lines"`
	TaskFolder     string           `json:"task_folder"`                // slash path relative to the project folder
	TaskFolderName string           `json:"task_folder_name,omitempty"` // folder relative to the run folder for combination runs
	CostUSD        float64          `json:"cost_usd,omitempty"`
	UnknownCost    bool             `json:"unknown_cost,omitempty"`
}

// BenchRunCounts counts tasks by final status.
type BenchRunCounts struct {
	Completed  int `json:"completed"`
	ErrorInfra int `json:"error_infra"`
	Cancelled  int `json:"cancelled"`
	NotRun     int `json:"not_run,omitempty"`
}

// BenchRun is a whole run, saved as run.json (first with status running, last with the result).
type BenchRun struct {
	SchemaVersion      int            `json:"schema_version"`
	RunID              string         `json:"run_id"`
	Label              string         `json:"label,omitempty"`
	Status             BenchRunStatus `json:"status"`
	BinaryPath         string         `json:"binary_path"`
	TasksDirectory     string         `json:"tasks_directory"` // "" = embedded
	Filter             string         `json:"filter"`
	OutputDirectory    string         `json:"output_directory"`
	Parallelism        int            `json:"parallelism"`
	TaskTimeoutSeconds int            `json:"task_timeout_seconds"`
	Repetitions        int            `json:"repetitions,omitempty"`
	Models             []string       `json:"models,omitempty"`
	MaxCostUSD         *float64       `json:"max_cost_usd,omitempty"`
	StartedAt          time.Time      `json:"started_at"`
	FinishedAt         *time.Time     `json:"finished_at,omitempty"`
	Tasks              []BenchTaskRun `json:"tasks"`
	Counts             BenchRunCounts `json:"counts"`
}
