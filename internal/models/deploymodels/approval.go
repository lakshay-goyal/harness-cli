package deploymodels

import "encoding/json"

// CurrentApprovalFileSchemaVersion is the version of approvals/<run-id>.json (S27 §4.6) this Forge reads.
const CurrentApprovalFileSchemaVersion = 1

// Approval statuses and who decided them (S27 §4.6, S51).
const (
	ApprovalStatusPending  = "pending"
	ApprovalStatusApproved = "approved"
	ApprovalStatusRejected = "rejected"
	ApprovalStatusTimedOut = "timed_out"

	ApprovalDeciderCLI      = "cli"      // the user ran forge approve or forge reject
	ApprovalDeciderAutonomy = "autonomy" // Forge decided after the canary (L2, L3)
)

// ApprovalTimeLayout is the time format Forge writes into approval files: UTC with milliseconds, as S27 writes it.
const ApprovalTimeLayout = "2006-01-02T15:04:05.000Z07:00"

// ApprovalFile is approvals/<run-id>.json: every human approval one run asked for.
type ApprovalFile struct {
	SchemaVersion int             `json:"schema_version"`
	RunID         string          `json:"run_id"`
	Entries       []ApprovalEntry `json:"entries"` // sorted by node_id
}

// ApprovalEntry is one human node's request and, once decided, the decision.
type ApprovalEntry struct {
	NodeID      string          `json:"node_id"`
	Status      string          `json:"status"`
	Channel     string          `json:"channel"`
	Summary     string          `json:"summary"`
	Payload     json.RawMessage `json:"payload"`
	RequestedAt string          `json:"requested_at"` // RFC 3339 with milliseconds, as S27 writes it
	TimeoutAt   string          `json:"timeout_at"`
	DecidedAt   string          `json:"decided_at,omitempty"`
	DecidedBy   string          `json:"decided_by,omitempty"`
	Reason      string          `json:"reason,omitempty"`
}

// ApprovalDecision is the input of approve and reject.
type ApprovalDecision struct {
	RunID, NodeID string
	Decision      string // approved | rejected
	DecidedBy     string
	Reason        string
}

// PendingApproval is one row of `forge approvals`.
type PendingApproval struct {
	RunID   string
	Entry   ApprovalEntry
	Expired bool
}
