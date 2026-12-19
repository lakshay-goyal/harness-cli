package shareddtos

// ProjectStatusDTO is what `forge init` and `forge status` show to the user.
type ProjectStatusDTO struct {
	Name               string            `json:"name"`
	Goal               string            `json:"goal"`
	Phase              string            `json:"phase"`
	CreatedAt          string            `json:"created_at"` // "2006-01-02 15:04 MST"
	UpdatedAt          string            `json:"updated_at"`
	BuildCostUSD       float64           `json:"build_cost_usd"`             // the known costs only
	LegacyBuildCostUSD float64           `json:"legacy_build_cost_usd"`      // recorded by an older Forge; never part of build_cost_usd
	UnknownCostTokens  int               `json:"unknown_cost_tokens"`        // tokens without a known price
	HasUnknownCost     bool              `json:"has_unknown_cost"`           // some run has an unknown cost, even with 0 counted tokens
	CostIsEstimate     bool              `json:"cost_is_estimate"`           // some part of build_cost_usd comes from a price list
	CodexCalls         int               `json:"codex_calls"`                // calls of the Codex judge, which has no price
	CodexTokens        int               `json:"codex_tokens"`               // their tokens; never part of unknown_cost_tokens
	Phases             []PhaseStatusDTO  `json:"phases"`                     // always 8, pipeline order
	Gates              []GateDecisionDTO `json:"gates"`                      // every record, oldest first; [] when none
	StoppedRun         *StoppedRunDTO    `json:"stopped_run,omitempty"`      // the last run, only when it was stopped before it started
	FrameworkLine      string            `json:"framework_line,omitempty"`   // "Framework   crewai = crewai, ok"; only with a signed contract
	FrameworkNotice    string            `json:"framework_notice,omitempty"` // only when config.json disagrees with the signed framework
	RunsError          string            `json:"runs_error,omitempty"`       // why the runs could not be read; then StoppedRun says nothing
}

// StoppedRunDTO is a run of the deployed workflow that Forge stopped before it started.
type StoppedRunDTO struct {
	RunID     string `json:"run_id"`
	StartedAt string `json:"started_at"` // display format
	Reason    string `json:"reason"`
}

// PhaseStatusDTO is one row of the phase table.
type PhaseStatusDTO struct {
	Phase          string `json:"phase"`
	Status         string `json:"status"`
	Attempts       int    `json:"attempts"`
	Gate           string `json:"gate"`            // "" for monitor
	LatestDecision string `json:"latest_decision"` // "approved by user" | "rejected by verifier" | "none"; "" for monitor
	StartedAt      string `json:"started_at"`      // display format, "" when unset
	ResumedAt      string `json:"resumed_at"`
	FinishedAt     string `json:"finished_at"`
	BlockedReason  string `json:"blocked_reason"`
}

// GateDecisionDTO is one recorded gate decision.
type GateDecisionDTO struct {
	Gate      string `json:"gate"`
	Decision  string `json:"decision"`
	DecidedBy string `json:"decided_by"`
	DecidedAt string `json:"decided_at"`
	Note      string `json:"note"`
}
