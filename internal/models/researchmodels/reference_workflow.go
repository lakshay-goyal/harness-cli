package researchmodels

// CurrentReferenceWorkflowSchemaVersion is the version of research/reference.json.
const CurrentReferenceWorkflowSchemaVersion = 1

// ReferenceWorkflow is the expert-grade process research drafts, as ordered steps (PRD §9.3).
type ReferenceWorkflow struct {
	SchemaVersion int             `json:"schema_version"`
	Steps         []ReferenceStep `json:"steps"`
}

// ReferenceStep is one step of the reference workflow and the claims behind it.
type ReferenceStep struct {
	Order    int      `json:"order"`
	Text     string   `json:"text"`
	ClaimIDs []string `json:"claim_ids"`
}
