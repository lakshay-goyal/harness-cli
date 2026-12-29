package designmodels

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// CurrentVariantRecordSchemaVersion is the version of variants/<x>/variant.json.
const CurrentVariantRecordSchemaVersion = 1

// CurrentVariantLintSchemaVersion is the version of variants/<x>/lint.json.
const CurrentVariantLintSchemaVersion = 1

// CurrentVariantProposalSchemaVersion is the schema_version a proposal must carry.
const CurrentVariantProposalSchemaVersion = 1

// Variant letters and styles (06-contracts.md §8: variants a|b|c). Several variants vary the design goal.
const (
	VariantLetterA       = "a"
	VariantLetterB       = "b"
	VariantLetterC       = "c"
	VariantStyleSimplest = "simplest"
	VariantStyleCheapest = "cheapest"
	VariantStyleCareful  = "careful"
)

// VariantProposal is what the architect returns for one variant (strict JSON, see variant_proposal.schema.json).
type VariantProposal struct {
	SchemaVersion int           `json:"schema_version"`
	Variant       string        `json:"variant"`
	Style         string        `json:"style"`
	Title         string        `json:"title"`
	Summary       string        `json:"summary"`
	Tradeoffs     []string      `json:"tradeoffs"`
	Spec          *WorkflowSpec `json:"spec"`
	TitleFull     string        `json:"-"`
	SummaryFull   string        `json:"-"`
	TradeoffsFull []string      `json:"-"`
}

// VariantRecord is variants/<x>/variant.json: what Forge knows about one saved variant.
type VariantRecord struct {
	SchemaVersion             int                          `json:"schema_version"`
	Letter                    string                       `json:"letter"`
	Style                     string                       `json:"style"`
	Title                     string                       `json:"title"`
	TitleFull                 string                       `json:"title_full,omitempty"` // original text when Title was cut at a sentence end
	Summary                   string                       `json:"summary"`
	SummaryFull               string                       `json:"summary_full,omitempty"` // original text when Summary was cut at a sentence end
	Tradeoffs                 []string                     `json:"tradeoffs"`
	TradeoffsFull             []string                     `json:"tradeoffs_full,omitempty"` // original text when a trade-off was cut at a sentence end
	DesignRunID               string                       `json:"design_run_id"`
	SessionID                 string                       `json:"session_id"`                             // the forked session (builder side only)
	SpecPath                  string                       `json:"spec_path"`                              // "variants/b/spec.yaml"
	SpecHash                  string                       `json:"spec_hash"`                              // S05 SpecHash, 64 lowercase hex
	Attempts                  int                          `json:"attempts"`                               // 1, or 2 after a repair
	ProposalCostUSD           float64                      `json:"proposal_cost_usd"`                      // the forked runs of this variant
	ProposalUnknownCostTokens int                          `json:"proposal_unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality                               // of ProposalCostUSD
	CostProjection            *sharedmodels.CostProjection `json:"cost_projection"` // null when unknown
	CostUnknownReason         string                       `json:"cost_unknown_reason"`
	CreatedAt                 time.Time                    `json:"created_at"`
}

// VariantLint is variants/<x>/lint.json.
type VariantLint struct {
	SchemaVersion int        `json:"schema_version"`
	Passed        bool       `json:"passed"`
	ErrorCount    int        `json:"error_count"`
	WarningCount  int        `json:"warning_count"`
	Report        LintReport `json:"report"`
}

// DesignVariant is one variant with everything that was checked about it.
type DesignVariant struct {
	Record VariantRecord `json:"record"`
	Spec   *WorkflowSpec `json:"spec"`
	Lint   VariantLint   `json:"lint"`
	Review SpecReview    `json:"review"`
	Score  DesignScore   `json:"score"`
	// SchemaNote tells the user which schema names Forge corrected in this run; "" for none. It is not saved.
	SchemaNote string `json:"schema_note,omitempty"`
	// Blocked is true when the review has a block finding that no override cleared; not saved.
	Blocked bool `json:"blocked,omitempty"`
	// OverrideReason is the typed reason the user gave to continue; not saved.
	OverrideReason string `json:"override_reason,omitempty"`
}

// DesignOutcome is the result of forge design.
type DesignOutcome struct {
	DesignRunID  string          `json:"design_run_id"`
	Variants     []DesignVariant `json:"variants"`
	Recommended  string          `json:"recommended"` // "" when no variant can be picked
	Picked       string          `json:"picked"`      // "" when nothing was picked
	Framework    string          `json:"framework,omitempty"`
	ApprovalRule string          `json:"approval_rule,omitempty"`
	Warnings     []string        `json:"warnings,omitempty"` // what the person must know before the build, in plain words
}

// VariantDiff compares two saved variants.
type VariantDiff struct {
	Left             DesignVariant     `json:"left"`
	Right            DesignVariant     `json:"right"`
	NodesOnlyInLeft  []string          `json:"nodes_only_in_left"`  // never nil
	NodesOnlyInRight []string          `json:"nodes_only_in_right"` // never nil
	ChangedNodes     []NodeFieldChange `json:"changed_nodes"`       // never nil, left spec order
	EdgesOnlyInLeft  []string          `json:"edges_only_in_left"`  // "from->to", never nil
	EdgesOnlyInRight []string          `json:"edges_only_in_right"` // never nil
}

// NodeFieldChange names the fields of one node that differ between two variants.
type NodeFieldChange struct {
	NodeID string   `json:"node_id"`
	Fields []string `json:"fields"` // JSON field names, sorted
}
