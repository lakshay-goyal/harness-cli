package verifymodels

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// CurrentVerifyReportSchemaVersion is the report format this code writes and reads.
// Bump it (and teach the report repository the old shape) whenever VerifyReport changes.
const CurrentVerifyReportSchemaVersion = 1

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
	SchemaVersion   int                         `json:"schema_version"`
	Workflow        string                      `json:"workflow"`
	SpecHash        string                      `json:"spec_hash"`
	Target          *sharedmodels.ProductTarget `json:"target,omitempty"` // copied from the signed intent
	Verdict         string                      `json:"verdict"`
	MandatoryLayers []string                    `json:"mandatory_layers,omitempty"`
	Layers          map[string]LayerResult      `json:"layers"`
	Cost            ReportCost                  `json:"cost"`
	CreatedAt       time.Time                   `json:"created_at"`
	JudgeFellBack   bool                        `json:"judge_fell_back"`
	// TestedFolder and TestStatus say which product was tested: "tested" or "converted, not tested".
	TestedFolder string `json:"tested_folder,omitempty"`
	TestStatus   string `json:"test_status,omitempty"`
}

// ReportCost is what the build cost and what one month of runs is expected to cost, in US dollars.
type ReportCost struct {
	BuildUSD                 float64 `json:"build_usd"`                           // the known costs only
	BuildUnknownCostTokens   int     `json:"build_unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality         // of BuildUSD
	LegacyBuildUSD           float64 `json:"legacy_build_usd,omitempty"` // recorded by an older Forge; not in BuildUSD
	ProjectedRunUSDMonth     float64 `json:"projected_run_usd_month"`
}

// LayerResult is the result of one ladder layer. Only the fields the layer uses are set.
type LayerResult struct {
	Status              sharedmodels.CheckStatus    `json:"status"`
	Rules               int                         `json:"rules,omitempty"`      // L0: lint rules run
	Nodes               []NodeResult                `json:"nodes,omitempty"`      // L1
	Edges               []EdgeResult                `json:"edges,omitempty"`      // L2
	Simulation          *SimulationResult           `json:"simulation,omitempty"` // L3
	Criteria            []CriterionResult           `json:"criteria,omitempty"`   // L4
	Notes               []string                    `json:"notes,omitempty"`
	JudgeHumanAgreement *float64                    `json:"judge_human_agreement,omitempty"` // L4
	Failures            []sharedmodels.CheckFailure `json:"failures,omitempty"`              // layer-level failures (S54: L0 lint errors, <layer>_not_run)
}

// NodeResult is the L1 result of one workflow node. Metric values are text ("0.92", "9/9", "true").
type NodeResult struct {
	ID       string                      `json:"id"`
	Kind     string                      `json:"kind"`
	Status   sharedmodels.CheckStatus    `json:"status"`
	Metrics  map[string]string           `json:"metrics,omitempty"`
	Failures []sharedmodels.CheckFailure `json:"failures,omitempty"`
	// SkipReason is why a test of the step skipped itself.
	SkipReason string `json:"skip_reason,omitempty"`
}

// EdgeResult is the L2 result of one edge between two nodes.
type EdgeResult struct {
	From     string                      `json:"from"`
	To       string                      `json:"to"`
	Status   sharedmodels.CheckStatus    `json:"status"`
	Failures []sharedmodels.CheckFailure `json:"failures,omitempty"`
}

// SimulationResult is the L3 summary of one simulation run. Ledger values are text.
type SimulationResult struct {
	RunID    string                      `json:"run_id,omitempty"`
	Target   *sharedmodels.ProductTarget `json:"target,omitempty"` // copied from the simulation run
	Window   string                      `json:"sim_window"`
	Ledger   map[string]string           `json:"ledger,omitempty"`
	Failures []sharedmodels.CheckFailure `json:"failures,omitempty"`
	Proof    *ProofSheet                 `json:"proof,omitempty"`
}

// CriterionResult is the L4 status of one success criterion (SC1…).
type CriterionResult struct {
	ID     string                   `json:"id"`
	Status sharedmodels.CheckStatus `json:"status"`
	Note   string                   `json:"note,omitempty"`
}
