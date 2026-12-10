package verifymodels

import "time"

// AcceptanceLabelsFile is the Forge-store path of the labels file.
const AcceptanceLabelsFile = "acceptance/labels.jsonl"

// CurrentAcceptanceLabelSchemaVersion is the schema version of one labels line.
const CurrentAcceptanceLabelSchemaVersion = 1

// Sample kinds.
const (
	AcceptanceSampleKindRepresentative = "representative"
	AcceptanceSampleKindEdge           = "edge"
)

// Why an edge sample was chosen (in the order the rules are tried).
const (
	AcceptanceEdgeReasonFailedFire     = "failed_fire"
	AcceptanceEdgeReasonDuplicateKey   = "duplicate_key"
	AcceptanceEdgeReasonMissingKey     = "missing_key"
	AcceptanceEdgeReasonFaultedFire    = "faulted_fire"
	AcceptanceEdgeReasonLargestOutput  = "largest_output"
	AcceptanceEdgeReasonSmallestOutput = "smallest_output"
)

// Verdicts and decisions.
const (
	AcceptanceVerdictPass      = "pass"
	AcceptanceVerdictFail      = "fail"
	AcceptanceLabeledByUser    = "user"
	AcceptanceDecisionApproved = "approved"
	AcceptanceDecisionRejected = "rejected"
)

// AcceptanceSample is one output shown to the user (not saved as is).
type AcceptanceSample struct {
	ID          string // S01, S02 ... in presentation order
	OutputID    string // ledger:<LedgerIndex+1> or failure:<FireRunID>
	Kind        string
	EdgeReason  string
	LedgerIndex int // 0-based ledger position; -1 for a failed fire
	Fire        int // failed fire number; 0 for a ledger entry
	FireRunID   string
	NodeID      string
	Connector   string
	Operation   string
	At          time.Time
	Output      string // redacted compact payload, capped; "" for a failed fire
	Shown       string // the "would happen" line
}

// AcceptanceLabel is one line of acceptance/labels.jsonl.
type AcceptanceLabel struct {
	SchemaVersion   int       `json:"schema_version"`
	SimulationRunID string    `json:"simulation_run_id"`
	Session         int       `json:"session"`
	Workflow        string    `json:"workflow"`
	WorkflowVersion string    `json:"workflow_version"`
	SampleID        string    `json:"sample_id"`
	OutputID        string    `json:"output_id"` // ledger:<1-based line> | failure:<fire_run_id>
	Kind            string    `json:"kind"`
	EdgeReason      string    `json:"edge_reason,omitempty"`
	FireRunID       string    `json:"fire_run_id,omitempty"`
	NodeID          string    `json:"node_id,omitempty"`
	Connector       string    `json:"connector,omitempty"`
	Operation       string    `json:"operation,omitempty"`
	At              time.Time `json:"at"`
	Output          string    `json:"output,omitempty"`
	Shown           string    `json:"shown"`
	Verdict         string    `json:"verdict"`  // pass | fail
	Accepted        bool      `json:"accepted"` // true exactly when Verdict is pass
	Reason          string    `json:"reason"`   // trimmed, redacted
	LabeledAt       time.Time `json:"labeled_at"`
	LabeledBy       string    `json:"labeled_by"` // user
}

// AcceptanceResult is what CollectAcceptance returns.
type AcceptanceResult struct {
	SimulationRunID     string
	Session             int
	Decision            string // approved | rejected
	RepresentativeCount int
	EdgeCount           int
	PassedCount         int
	FailedCount         int
	LabelsPath          string // AcceptanceLabelsFile
}
