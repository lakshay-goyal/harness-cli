// Package dtos holds the output shapes that commands print.
//
// A DTO is the "outbound boundary": commands never print a model directly,
// they map it to a DTO first (see the mappers package). This keeps what the
// user sees separate from how data is stored.
package dtos

// ProjectStatusDTO is what `forge init` and `forge status` show to the user.
type ProjectStatusDTO struct {
	Name         string            `json:"name"`
	Goal         string            `json:"goal"`
	Phase        string            `json:"phase"`
	CreatedAt    string            `json:"created_at"` // "2006-01-02 15:04 MST"
	UpdatedAt    string            `json:"updated_at"`
	BuildCostUSD float64           `json:"build_cost_usd"`
	Phases       []PhaseStatusDTO  `json:"phases"` // always 8, pipeline order
	Gates        []GateDecisionDTO `json:"gates"`  // every record, oldest first; [] when none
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
