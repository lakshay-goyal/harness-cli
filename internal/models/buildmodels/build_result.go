package buildmodels

import "harness_cli/internal/models/sharedmodels"

// Build outcome statuses (S46). The status follows the exit code of the error the build returned.
const (
	BuildStatusBuilt     = "built"     // every node passed, gate approved
	BuildStatusFailed    = "failed"    // a node failed L1, or the final load check failed (exit 6)
	BuildStatusBlocked   = "blocked"   // unknown L1 result, a builder stop that needs a human, or built but not run (exit 7)
	BuildStatusError     = "error"     // infra or dependency problem; retry
	BuildStatusCancelled = "cancelled" // Ctrl-C, an aborted run or a spent budget (exit 10)
)

// What happened to one node during a build.
const (
	NodeBuildTemplated  = "templated"   // no body; template only
	NodeBuildBuilt      = "built"       // the builder wrote the body (and prompt)
	NodeBuildReused     = "reused"      // marked body for this spec still passes
	NodeBuildRebuilt    = "rebuilt"     // marked body failed and was written again
	NodeBuildNotStarted = "not_started" // after the first failure
)

// BuildResult is what one `forge build` did. It is printed, not stored.
type BuildResult struct {
	Workflow          string                      `json:"workflow"`
	SpecHash          string                      `json:"spec_hash"`
	Target            *sharedmodels.ProductTarget `json:"target,omitempty"` // copied from the signed intent
	Status            string                      `json:"status"`
	Nodes             []NodeBuildRecord           `json:"nodes"`
	FailedNodeID      string                      `json:"failed_node_id,omitempty"`
	TemplatedFiles    int                         `json:"templated_files"`
	LLMFiles          int                         `json:"llm_files"`
	TestFiles         []string                    `json:"test_files"`
	BuilderRuns       int                         `json:"builder_runs"`
	CostUSD           float64                     `json:"cost_usd"`                      // the known costs only
	UnknownCostTokens int                         `json:"unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality
	GateApproved bool            `json:"gate_approved"`
	Export       FrameworkExport `json:"export"`             // the framework picked in intake (D1671)
	Secrets      SecretEnvFiles  `json:"secrets"`            // the .env files the user fills in (feature 006)
	Warnings     []string        `json:"warnings,omitempty"` // build check warnings the user must read; the build went on
	// Failure is the diagnosis of the step that stopped the build, when there is one (S07 step 3).
	Failure *FailureDiagnosis `json:"failure,omitempty"`
	// TestedFolder and TestStatus say which product was tested and whether it was "tested" or "converted, not tested".
	TestedFolder string `json:"tested_folder,omitempty"`
	TestStatus   string `json:"test_status,omitempty"`
}

// NodeBuildRecord is one node's line in the build result.
type NodeBuildRecord struct {
	NodeID            string  `json:"node_id"`
	Kind              string  `json:"kind"`
	Action            string  `json:"action"`
	BuilderRuns       int     `json:"builder_runs"`
	CostUSD           float64 `json:"cost_usd"`
	UnknownCostTokens int     `json:"unknown_cost_tokens,omitempty"`
	sharedmodels.CostQuality
	L1Status sharedmodels.CheckStatus    `json:"l1_status,omitempty"`
	Failures []sharedmodels.CheckFailure `json:"failures,omitempty"`
	Files    []string                    `json:"files,omitempty"`    // paths written by the builder in this run
	Problems []NodeProblem               `json:"problems,omitempty"` // verified or reported builder problem hints
	Warnings []string                    `json:"warnings,omitempty"` // for example a hiding error that stayed
}

// NodeBodyOutput is the builder's strict JSON answer (internal/assets/schemas/node_body.schema.json).
type NodeBodyOutput struct {
	NodeID   string        `json:"node_id"`
	BodyTS   string        `json:"body_ts"`
	PromptMD string        `json:"prompt_md"`
	Notes    string        `json:"notes"`
	Unknown  string        `json:"unknown,omitempty"`
	Problems []NodeProblem `json:"problems,omitempty"`
	PlanJSON []byte        `json:"-"`
}

// NodeProblem is one optional problem the builder reports as a hint (S07 step 5). Forge verifies it before acting.
type NodeProblem struct {
	Kind   string `json:"kind"` // missing_file | unclear_rule | impossible_input | other
	Detail string `json:"detail"`
}

// FrameworkExport is what the build made for the framework the user picked in intake (D1671). Forge always builds,
// verifies and simulates its TypeScript project; any other framework is also exported to Directory.
type FrameworkExport struct {
	Framework         string   `json:"framework"`
	Exported          bool     `json:"exported"`            // false for typescript, which needs no export
	Directory         string   `json:"directory,omitempty"` // relative to the project, e.g. exports/python
	Files             int      `json:"files"`
	Checked           bool     `json:"checked"`                  // the export's own load check passed
	BuiltNotRun       bool     `json:"built_not_run,omitempty"`  // it loads, but it cannot run yet
	NotRunReason      string   `json:"not_run_reason,omitempty"` // why, for example "pydantic is not installed"
	PortedNodes       []string `json:"ported_nodes,omitempty"`   // bodies ported from TypeScript, in this build or an earlier one, in spec order
	TestedFolder      string   `json:"tested_folder,omitempty"`  // folder whose product was tested
	TestStatus        string   `json:"test_status,omitempty"`    // "tested" or "converted, not tested"
	BuilderRuns       int      `json:"builder_runs"`
	CostUSD           float64  `json:"cost_usd"`
	UnknownCostTokens int      `json:"unknown_cost_tokens,omitempty"`
	sharedmodels.CostQuality
}

// PythonBodyOutput is the builder's strict JSON answer when it writes a Python body
// (internal/assets/schemas/python_body.schema.json).
type PythonBodyOutput struct {
	NodeID   string        `json:"node_id"`
	BodyPy   string        `json:"body_py"`
	PromptMD string        `json:"prompt_md,omitempty"`
	Notes    string        `json:"notes"`
	Unknown  string        `json:"unknown,omitempty"` // why the body cannot be written; every other field is then empty
	Problems []NodeProblem `json:"problems,omitempty"`
}
