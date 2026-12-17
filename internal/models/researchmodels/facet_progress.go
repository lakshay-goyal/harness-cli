package researchmodels

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// CurrentFacetProgressSchemaVersion is the version of research/facets.json.
// Bump it and add an up-migration when the shape changes.
const CurrentFacetProgressSchemaVersion = 1

// CurrentFacetOutputSchemaVersion is the version of a staged facet output (research/facet_outputs/<facet>.json).
// Version 2 uses the fact/meaning claim shape (slice 13).
const CurrentFacetOutputSchemaVersion = 2

// Facet run states in research/facets.json.
const (
	FacetStatusPending   = "pending"
	FacetStatusRunning   = "running"
	FacetStatusStaged    = "staged"    // output saved in research/facet_outputs/<facet>.json
	FacetStatusAppending = "appending" // planned ids written, AppendClaims in progress
	FacetStatusAppended  = "appended"
	FacetStatusFailed    = "failed"
)

// ResearchFacetNames returns a new slice of the six facets in PRD §9.1 order (the ClaimFacet… constants).
// A function, not a package variable, so no caller can change the list (like PipelinePhases).
func ResearchFacetNames() []string {
	return []string{
		ClaimFacetBestPractice,
		ClaimFacetPlatform,
		ClaimFacetLegal,
		ClaimFacetFailureModes,
		ClaimFacetPriorArt,
		ClaimFacetBenchmarks,
	}
}

// FacetStatuses returns a new slice of every valid facet status.
func FacetStatuses() []string {
	return []string{
		FacetStatusPending,
		FacetStatusRunning,
		FacetStatusStaged,
		FacetStatusAppending,
		FacetStatusAppended,
		FacetStatusFailed,
	}
}

// FacetProgress is research/facets.json: how far each facet of one research run got.
type FacetProgress struct {
	SchemaVersion int                         `json:"schema_version"`
	IntentHash    string                      `json:"intent_hash"`
	Target        *sharedmodels.ProductTarget `json:"target,omitempty"` // copied from the signed intent
	CreatedAt     time.Time                   `json:"created_at"`
	UpdatedAt     time.Time                   `json:"updated_at"`
	Facets        []FacetRecord               `json:"facets"` // always six, in ResearchFacetNames order
}

// FacetRecord is the progress of one facet.
type FacetRecord struct {
	Facet                    string         `json:"facet"`
	Status                   string         `json:"status"`
	Attempts                 int            `json:"attempts"`
	RunID                    string         `json:"run_id,omitempty"`
	SessionID                string         `json:"session_id,omitempty"`
	StartedAt                *time.Time     `json:"started_at,omitempty"`
	FinishedAt               *time.Time     `json:"finished_at,omitempty"`
	ClaimCount               int            `json:"claim_count"`
	PlannedClaimIDs          []string       `json:"planned_claim_ids,omitempty"`
	CostUSD                  float64        `json:"cost_usd"`
	UnknownCostTokens        int            `json:"unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality                // of CostUSD
	FailureCode              string         `json:"failure_code,omitempty"`
	FailureReason            string         `json:"failure_reason,omitempty"`
	WebCallsUsed             int            `json:"web_calls_used,omitempty"`
	ToolCallsUsed            int            `json:"tool_calls_used,omitempty"`
	ToolCallsRefused         int            `json:"tool_calls_refused,omitempty"`
	ToolCallsRepeated        int            `json:"tool_calls_repeated,omitempty"`
	ToolCallsByTool          map[string]int `json:"tool_calls_by_tool,omitempty"`
	ToolLimitReached         bool           `json:"tool_limit_reached,omitempty"`
}

// FacetOutput is research/facet_outputs/<facet>.json: the accepted claims of one facet run, before ids are given.
type FacetOutput struct {
	SchemaVersion int     `json:"schema_version"`
	Facet         string  `json:"facet"`
	RunID         string  `json:"run_id"`
	Claims        []Claim `json:"claims"` // ID empty; other fields set by the research facet service
}
