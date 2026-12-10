package verifymodels

import (
	"encoding/json"
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// CurrentEvalCaseSchemaVersion is the version of one line of cases.jsonl and held_out.jsonl.
const CurrentEvalCaseSchemaVersion = 1

// CurrentEvalResultsSchemaVersion is the version of evals/<node-id>/results.json.
const CurrentEvalResultsSchemaVersion = 1

// Eval case categories: golden cases come from the core, the others are adversarial.
const (
	EvalCategoryGolden       = "golden"
	EvalCategoryEmpty        = "empty"
	EvalCategoryOversized    = "oversized"
	EvalCategoryOffTopic     = "off_topic"
	EvalCategoryInjection    = "injection"
	EvalCategoryMultilingual = "multilingual"
	EvalCategoryBoundary     = "boundary"
)

// Where an eval case came from.
const (
	EvalSourceClaim       = "claim"        // golden, synthesized from research claims
	EvalSourceIntent      = "intent"       // golden, synthesized from the intent only
	EvalSourceUserExample = "user_example" // a row the user added to the visible file
	EvalSourceAdversarial = "adversarial"
)

// Criterion scales and the verdicts a judge may give.
const (
	CriterionScaleBinary     = "binary"      // pass | fail
	CriterionScaleThreeLevel = "three_level" // pass | partial | fail
	CriterionVerdictPass     = "pass"
	CriterionVerdictPartial  = "partial"
	CriterionVerdictFail     = "fail"
)

// EvalCase is one input an llm node is evaluated on: one line of an eval set file.
type EvalCase struct {
	SchemaVersion int             `json:"schema_version"`
	ID            string          `json:"id"` // golden-01, injection-01 …
	NodeID        string          `json:"node_id"`
	Category      string          `json:"category"`
	Source        string          `json:"source"`
	ClaimIDs      []string        `json:"claim_ids,omitempty"`
	Input         json.RawMessage `json:"input"`                 // object: node input name → value
	Expectation   string          `json:"expectation,omitempty"` // what a good output does, shown to the judge
	CanaryToken   string          `json:"canary_token,omitempty"`
	AllowedLinks  []string        `json:"allowed_links,omitempty"`
	HeldOut       bool            `json:"held_out,omitempty"`
	Label         *EvalCaseLabel  `json:"label,omitempty"` // set only on cases made from acceptance labels (S79)
	Line          int             `json:"-"`               // 1-based line in the file it was read from; never saved
}

// EvalSet is the visible and the held-out cases of one node.
type EvalSet struct {
	NodeID  string
	Visible []EvalCase
	HeldOut []EvalCase
}

// EvalCriterion is one rubric criterion the judge answers.
type EvalCriterion struct {
	ID         string `json:"id"` // SC3, C15, faithful_to_input …
	Text       string `json:"text"`
	Scale      string `json:"scale"`
	Definition string `json:"definition"`
}

// CriterionVerdict is the judge's answer for one criterion.
type CriterionVerdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// EvalSample is one run of the node on one case.
type EvalSample struct {
	Index         int                         `json:"index"`            // 1..k
	Status        sharedmodels.CheckStatus    `json:"status"`           // pass | fail | error_infra
	Output        json.RawMessage             `json:"output,omitempty"` // left out for held-out cases
	Failures      []sharedmodels.CheckFailure `json:"failures,omitempty"`
	Verdicts      []CriterionVerdict          `json:"verdicts,omitempty"`
	JudgeFellBack bool                        `json:"judge_fell_back,omitempty"`
	InfraReason   string                      `json:"infra_reason,omitempty"`
}

// EvalCaseResult is every sample of one case.
type EvalCaseResult struct {
	CaseID   string       `json:"case_id"`
	Category string       `json:"category"`
	HeldOut  bool         `json:"held_out,omitempty"`
	Samples  []EvalSample `json:"samples"`
}

// EvalResults is the file evals/<node-id>/results.json in the Forge folder.
type EvalResults struct {
	SchemaVersion int                         `json:"schema_version"`
	NodeID        string                      `json:"node_id"`
	SpecHash      string                      `json:"spec_hash"`
	K             int                         `json:"k"`
	Status        sharedmodels.CheckStatus    `json:"status"`
	Metrics       map[string]string           `json:"metrics"`
	Criteria      []EvalCriterion             `json:"criteria"`
	Cases         []EvalCaseResult            `json:"cases"`
	Failures      []sharedmodels.CheckFailure `json:"failures,omitempty"`
	CreatedAt     time.Time                   `json:"created_at"`
}

// AcceptanceEvalCaseIDPrefix starts the id of every case made from an acceptance label.
const AcceptanceEvalCaseIDPrefix = "acceptance-"

// EvalCaseLabel links a case made from a user's acceptance label back to that label.
type EvalCaseLabel struct {
	SimulationRunID string    `json:"simulation_run_id"`
	Session         int       `json:"session"`
	SampleID        string    `json:"sample_id"`
	OutputID        string    `json:"output_id"` // ledger:<line>
	FireRunID       string    `json:"fire_run_id"`
	ProducerNodeID  string    `json:"producer_node_id"` // the ledger node, e.g. publish
	Verdict         string    `json:"verdict"`          // pass | fail
	Reason          string    `json:"reason"`           // redacted
	LabeledAt       time.Time `json:"labeled_at"`
}

// Why a label did not become a case.
const (
	LabelSkipNoOutput         = "no_output"
	LabelSkipInvalidLabel     = "invalid_label"
	LabelSkipInvalidRunID     = "invalid_run_id"
	LabelSkipNodeNotInSpec    = "node_not_in_spec"
	LabelSkipNoLLMNode        = "no_llm_node"
	LabelSkipAmbiguousLLMNode = "ambiguous_llm_node"
	LabelSkipNoRecordedInput  = "no_recorded_input"
	LabelSkipAmbiguousInput   = "ambiguous_input"
	LabelSkipInputUnavailable = "input_unavailable"
	LabelSkipInputNotObject   = "input_not_object"
	LabelSkipSuperseded       = "superseded"
	LabelSkipNoEvalSet        = "no_eval_set"
	LabelSkipDuplicateInput   = "duplicate_input"
)

// LabelEvalCaseSkip is one label that did not become a case.
type LabelEvalCaseSkip struct {
	SimulationRunID string
	SampleID        string
	Reason          string
}

// LabelEvalCaseNodeChange counts what changed in one node's eval set.
type LabelEvalCaseNodeChange struct {
	NodeID         string
	VisiblePath    string // project-store path, e.g. evals/draft/cases.jsonl
	VisibleAdded   int
	VisibleUpdated int
	HeldOutAdded   int
	HeldOutUpdated int
}

// LabelEvalCaseResult is what ExtendEvalSets returns.
type LabelEvalCaseResult struct {
	LabelsRead   int
	LabelsUsed   int // labels of each run's highest session
	Added        int
	AddedHeldOut int // part of Added
	Updated      int
	Unchanged    int
	Skipped      []LabelEvalCaseSkip
	Nodes        []LabelEvalCaseNodeChange
}
