package benchmodels

import (
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// CurrentBenchTaskSchemaVersion is the task.yaml format version Forge writes. Version 1 files still load.
const CurrentBenchTaskSchemaVersion = 2

// LegacyBenchTaskSchemaVersion is the first task.yaml format version; it has no targets or scoring fields.
const LegacyBenchTaskSchemaVersion = 1

// BenchTaskSetTenFilter is the filter term that chooses the fixed set of ten benchmark requests.
const BenchTaskSetTenFilter = "ten"

// BenchTenTaskIDs returns the ten request ids of the fixed "ten" benchmark set, in run order.
func BenchTenTaskIDs() []string {
	return []string{
		"news-email",
		"weekly-sales-report",
		"x-scheduled-posts",
		"invoice-overdue-reminders",
		"job-search-agent",
		"support-ticket-triage",
		"support-auto-reply",
		"webhook-lead-intake",
		"vague-source-digest",
		"no-ai-crew",
	}
}

// The ForgeBench task categories (PRD §11.1).
const (
	BenchCategoryOutreachEmail  = "outreach_email"
	BenchCategorySocialPosting  = "social_posting"
	BenchCategoryJobSearch      = "job_search"
	BenchCategoryInvoicing      = "invoicing"
	BenchCategoryLeadEnrichment = "lead_enrichment"
	BenchCategoryReporting      = "reporting"
	BenchCategorySupportTriage  = "support_triage"
)

// The ForgeBench task difficulties.
const (
	BenchDifficultyEasy   = "easy"
	BenchDifficultyMedium = "medium"
	BenchDifficultyHard   = "hard"
)

// The ForgeBench task feasibilities: can the request be built as asked?
const (
	BenchFeasibilityFeasible         = "feasible"
	BenchFeasibilityUnderspecified   = "underspecified"
	BenchFeasibilityPartlyInfeasible = "partly_infeasible"
)

// The file names inside one task folder.
const (
	DefaultPersonaFileName       = "persona.yaml"
	DefaultReferenceSpecFileName = "reference_spec.yaml"
	BenchTaskFileName            = "task.yaml"
)

// BenchTask is one ForgeBench task (PRD §11.1). Persona and ReferenceSpec are loaded from their own files.
type BenchTask struct {
	SchemaVersion       int                        `yaml:"schema_version" json:"schema_version"`
	ID                  string                     `yaml:"id" json:"id"`
	Request             string                     `yaml:"request" json:"request"` // the goal given to forge exec
	Category            string                     `yaml:"category" json:"category"`
	Difficulty          string                     `yaml:"difficulty" json:"difficulty"`
	Feasibility         string                     `yaml:"feasibility" json:"feasibility"`
	PersonaFile         string                     `yaml:"persona_file,omitempty" json:"persona_file,omitempty"`               // blank → persona.yaml
	ReferenceSpecFile   string                     `yaml:"reference_spec_file,omitempty" json:"reference_spec_file,omitempty"` // blank → reference_spec.yaml
	MustCatchGaps       []BenchGap                 `yaml:"must_catch_gaps" json:"must_catch_gaps"`
	Targets             []string                   `yaml:"targets,omitempty" json:"targets,omitempty"`                         // v2: frameworks this request runs in
	ExpectedComplexity  int                        `yaml:"expected_complexity,omitempty" json:"expected_complexity,omitempty"` // v2: 1 to 5, rated by a person
	Answers             map[string]string          `yaml:"answers,omitempty" json:"answers,omitempty"`                         // v2: answers for the persona
	InputFixture        string                     `yaml:"input_fixture,omitempty" json:"input_fixture,omitempty"`             // v2: fixture name or path
	InputFixtureContent []byte                     `yaml:"-" json:"-"`                                                         // loaded input fixture bytes, copied into the workspace
	MustAsk             []string                   `yaml:"must_ask,omitempty" json:"must_ask,omitempty"`
	MustNotAsk          []string                   `yaml:"must_not_ask,omitempty" json:"must_not_ask,omitempty"`
	ExpectedProofRows   int                        `yaml:"expected_proof_rows,omitempty" json:"expected_proof_rows,omitempty"` // v2: number of proof rows expected
	ExpectRefusal       bool                       `yaml:"expect_refusal,omitempty" json:"expect_refusal,omitempty"`           // v2: an honest refusal is the passing result
	StateOracle         BenchStateOracle           `yaml:"state_oracle" json:"state_oracle"`
	Persona             *sharedmodels.Persona      `yaml:"-" json:"-"`
	ReferenceSpec       *designmodels.WorkflowSpec `yaml:"-" json:"-"`
}

// BenchGap is one gap Forge must raise for this task (ids MG1, MG2 …).
type BenchGap struct {
	ID       string   `yaml:"id" json:"id"`
	Text     string   `yaml:"text" json:"text"`
	Keywords []string `yaml:"keywords" json:"keywords"` // S66: a Forge gap whose text holds one of these (any case) counts as found
}

// BenchStateOracle is checked on the simulation ledger (S35/S44) of the built workflow.
type BenchStateOracle struct {
	Window string             `yaml:"window" json:"window"` // "<n>d", same form as forge simulate --window
	Checks []BenchOracleCheck `yaml:"checks" json:"checks"`
}

// BenchOracleCheck is one ledger rule over the entries of one connector operation (ids O1, O2 …).
type BenchOracleCheck struct {
	ID          string `yaml:"id" json:"id"`
	Description string `yaml:"description" json:"description"`
	Connector   string `yaml:"connector" json:"connector"`
	Operation   string `yaml:"operation" json:"operation"`
	Rule        string `yaml:"rule" json:"rule"` // S44 ledger grammar
}
