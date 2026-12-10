package buildmodels

import "harness_cli/internal/models/sharedmodels"

// Build outcome statuses (S46). The status follows the exit code of the error the build returned.
const (
	BuildStatusBuilt     = "built"     // every node passed, gate approved
	BuildStatusFailed    = "failed"    // a node failed L1, or the final load check failed (exit 6)
	BuildStatusBlocked   = "blocked"   // unknown L1 result or a builder stop that needs a human (exit 7)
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
	Workflow       string            `json:"workflow"`
	SpecHash       string            `json:"spec_hash"`
	Status         string            `json:"status"`
	Nodes          []NodeBuildRecord `json:"nodes"`
	FailedNodeID   string            `json:"failed_node_id,omitempty"`
	TemplatedFiles int               `json:"templated_files"`
	LLMFiles       int               `json:"llm_files"`
	TestFiles      []string          `json:"test_files"`
	BuilderRuns    int               `json:"builder_runs"`
	CostUSD        float64           `json:"cost_usd"`
	GateApproved   bool              `json:"gate_approved"`
}

// NodeBuildRecord is one node's line in the build result.
type NodeBuildRecord struct {
	NodeID      string                      `json:"node_id"`
	Kind        string                      `json:"kind"`
	Action      string                      `json:"action"`
	BuilderRuns int                         `json:"builder_runs"`
	CostUSD     float64                     `json:"cost_usd"`
	L1Status    sharedmodels.CheckStatus    `json:"l1_status,omitempty"`
	Failures    []sharedmodels.CheckFailure `json:"failures,omitempty"`
	Files       []string                    `json:"files,omitempty"` // paths written by the builder in this run
}

// NodeBodyOutput is the builder's strict JSON answer (internal/assets/schemas/node_body.schema.json).
type NodeBodyOutput struct {
	NodeID   string `json:"node_id"`
	BodyTS   string `json:"body_ts"`
	PromptMD string `json:"prompt_md"`
	Notes    string `json:"notes"`
}
