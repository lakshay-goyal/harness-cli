package adoptmodels

import (
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// AdoptFinding is one part of the source that was not imported as written.
type AdoptFinding struct {
	Part   string `json:"part"`   // for example `node "Format" (n8n-nodes-base.code)` or `connection "Format" → "Send"`
	Reason string `json:"reason"` // for example "the code body is not imported"
}

// AdoptPrompt is one prompt file to write.
type AdoptPrompt struct {
	NodeID string
	Path   string // "prompts/<id>.md"
	Text   string // already redacted
}

// AdoptedWorkflow is a built spec before it is saved.
type AdoptedWorkflow struct {
	Spec        *designmodels.WorkflowSpec
	Prompts     []AdoptPrompt
	Assumptions []intakemodels.Assumption // spec.* slots, in node order
	NotImported []AdoptFinding
	SourceName  string
	Timezone    string // "" when the file has none or it does not load
	Goal        string // script only; "" for n8n
}

// AdoptOutcome is the result of one adoption (never saved).
type AdoptOutcome struct {
	SourcePath    string
	Kind          string // n8n | script
	SourceName    string // n8n workflow name or file name
	SpecID        string
	NodeCount     int
	EdgeCount     int
	Assumptions   []intakemodels.Assumption
	NotImported   []AdoptFinding
	WrittenFiles  []string // "prompts/<id>.md" (project), "intent.yaml", "spec.yaml" (Forge)
	VerifyVerdict string   // S54 outcome's Report.Verdict; "" when L0 returned no outcome
	ReportPath    string   // S54 outcome's ReportPath; "" when L0 returned no outcome
}
