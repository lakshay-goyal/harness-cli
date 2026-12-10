package designmodels

import "harness_cli/internal/models/sharedmodels"

// CurrentTraceabilitySchemaVersion is the traceability.json format this code writes and reads.
const CurrentTraceabilitySchemaVersion = 1

// Kinds of evidence a criterion can point at.
const (
	CoverKindTest  = "test"
	CoverKindJudge = "judge"
	CoverKindNode  = "node" // the node exists; not evidence that the criterion is met
)

// TraceabilityMatrix maps every success criterion to the tests and judges covering it (PRD §10.4).
type TraceabilityMatrix struct {
	SchemaVersion int               `json:"schema_version"`
	Criteria      []TracedCriterion `json:"criteria"`
}

// TracedCriterion is one success criterion with its evidence and its status.
type TracedCriterion struct {
	ID     string                   `json:"id"`
	Text   string                   `json:"text"`
	Covers []CoverRef               `json:"covers"`
	Status sharedmodels.CheckStatus `json:"status"`
}

// CoverRef points at one test, judge or node that covers a criterion.
type CoverRef struct {
	Kind   string                   `json:"kind"`
	ID     string                   `json:"id"`
	Status sharedmodels.CheckStatus `json:"status"`
}
