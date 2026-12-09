package models

import "time"

// CurrentVerifyReportSchemaVersion is the report format this code writes and reads.
// Bump it (and teach the report repository the old shape) whenever VerifyReport changes.
const CurrentVerifyReportSchemaVersion = 1

// CheckStatus is the result of one check, node, edge, criterion or layer.
type CheckStatus string

// The six statuses a check can have (PRD §10.5).
const (
	CheckStatusPass       CheckStatus = "pass"
	CheckStatusFail       CheckStatus = "fail"
	CheckStatusWarn       CheckStatus = "warn"
	CheckStatusErrorInfra CheckStatus = "error_infra" // the check could not run (infra); never pass, never fail
	CheckStatusUnknown    CheckStatus = "unknown"     // no evidence; never pass
	CheckStatusSkipped    CheckStatus = "skipped"     // not run on purpose
)

// Report verdicts.
const (
	VerdictPass             = "pass"
	VerdictPassWithWarnings = "pass_with_warnings"
	VerdictFail             = "fail"
	VerdictBlocked          = "blocked" // a mandatory layer is unknown, missing or skipped
	VerdictError            = "error"   // a mandatory layer hit an infra error; retry
)

// Verification ladder layer ids (PRD §10).
const (
	LayerL0 = "L0"
	LayerL1 = "L1"
	LayerL2 = "L2"
	LayerL3 = "L3"
	LayerL4 = "L4"
	LayerL5 = "L5"
)

// VerifyReport is one saved run of `forge verify` (PRD §10.6).
type VerifyReport struct {
	SchemaVersion   int                    `json:"schema_version"`
	Workflow        string                 `json:"workflow"`
	SpecHash        string                 `json:"spec_hash"`
	Verdict         string                 `json:"verdict"`
	MandatoryLayers []string               `json:"mandatory_layers,omitempty"`
	Layers          map[string]LayerResult `json:"layers"`
	Cost            ReportCost             `json:"cost"`
	CreatedAt       time.Time              `json:"created_at"`
	JudgeFellBack   bool                   `json:"judge_fell_back"`
}

// ReportCost is what the build cost and what one month of runs is expected to cost, in US dollars.
type ReportCost struct {
	BuildUSD             float64 `json:"build_usd"`
	ProjectedRunUSDMonth float64 `json:"projected_run_usd_month"`
}

// LayerResult is the result of one ladder layer. Only the fields the layer uses are set.
type LayerResult struct {
	Status              CheckStatus       `json:"status"`
	Rules               int               `json:"rules,omitempty"`      // L0: lint rules run
	Nodes               []NodeResult      `json:"nodes,omitempty"`      // L1
	Edges               []EdgeResult      `json:"edges,omitempty"`      // L2
	Simulation          *SimulationResult `json:"simulation,omitempty"` // L3
	Criteria            []CriterionResult `json:"criteria,omitempty"`   // L4
	Notes               []string          `json:"notes,omitempty"`
	JudgeHumanAgreement *float64          `json:"judge_human_agreement,omitempty"` // L4
	Failures            []CheckFailure    `json:"failures,omitempty"`              // layer-level failures (S54: L0 lint errors, <layer>_not_run)
}

// NodeResult is the L1 result of one workflow node. Metric values are text ("0.92", "9/9", "true").
type NodeResult struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"`
	Status   CheckStatus       `json:"status"`
	Metrics  map[string]string `json:"metrics,omitempty"`
	Failures []CheckFailure    `json:"failures,omitempty"`
}

// EdgeResult is the L2 result of one edge between two nodes.
type EdgeResult struct {
	From     string         `json:"from"`
	To       string         `json:"to"`
	Status   CheckStatus    `json:"status"`
	Failures []CheckFailure `json:"failures,omitempty"`
}

// SimulationResult is the L3 summary of one simulation run. Ledger values are text.
type SimulationResult struct {
	RunID    string            `json:"run_id,omitempty"`
	Window   string            `json:"sim_window"`
	Ledger   map[string]string `json:"ledger,omitempty"`
	Failures []CheckFailure    `json:"failures,omitempty"`
}

// CriterionResult is the L4 status of one success criterion (SC1…).
type CriterionResult struct {
	ID     string      `json:"id"`
	Status CheckStatus `json:"status"`
	Note   string      `json:"note,omitempty"`
}

// CheckFailure is one failed assertion, with the node it belongs to when there is one.
type CheckFailure struct {
	Assertion string `json:"assertion"`
	Message   string `json:"message"`
	NodeID    string `json:"node_id,omitempty"`
}
