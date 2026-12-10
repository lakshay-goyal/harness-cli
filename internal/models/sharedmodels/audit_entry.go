package sharedmodels

import "time"

// CurrentAuditEntrySchemaVersion is the version of one line of audit.jsonl.
const CurrentAuditEntrySchemaVersion = 1

// The audit kinds the phase state machine writes. Later specs add their own kinds.
const (
	AuditKindGateDecision      = "gate_decision"
	AuditKindPhasesMarkedStale = "phases_marked_stale"
	AuditKindPhaseBlocked      = "phase_blocked"
)

// AuditEntry is one line of .forge/audit.jsonl: a decision someone or something made.
type AuditEntry struct {
	SchemaVersion int       `json:"schema_version"`
	At            time.Time `json:"at"`
	Kind          string    `json:"kind"`    // gate_decision | phases_marked_stale | phase_blocked | kinds added by later specs
	Subject       string    `json:"subject"` // the gate or phase it is about
	Detail        string    `json:"detail"`
	By            string    `json:"by"` // user | verifier | forge
}
