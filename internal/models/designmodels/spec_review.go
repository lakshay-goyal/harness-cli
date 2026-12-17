package designmodels

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// Constants of a spec review record.
const (
	SpecReviewSchemaVersion = 1
	SpecReviewTag           = "spec_review"
	SpecReviewVerdictPass   = "pass"
	SpecReviewVerdictFix    = "fix"
	SpecReviewSeverityBlock = "block"
	SpecReviewSeverityMajor = "major"
	SpecReviewSeverityMinor = "minor"
	// Finding categories set by the reviewer. Only approval_rule findings can never be overridden.
	SpecReviewCategoryApprovalRule = "approval_rule"
	SpecReviewCategorySafety       = "safety"
	SpecReviewCategoryCorrectness  = "correctness"
	SpecReviewCategoryClarity      = "clarity"
)

// SpecReview is the tagged record of one spec review. S38 saves it as variants/<x>/review.json.
type SpecReview struct {
	SchemaVersion            int                 `json:"schema_version"`
	Tag                      string              `json:"tag"`
	Reviewer                 string              `json:"reviewer"`
	SpecPath                 string              `json:"spec_path"`
	SpecHash                 string              `json:"spec_hash"`
	Verdict                  string              `json:"verdict"`
	Findings                 []SpecReviewFinding `json:"findings"`
	RunID                    string              `json:"run_id"`
	ModelFamily              string              `json:"model_family"`
	FellBack                 bool                `json:"fell_back"`
	RubricHash               string              `json:"rubric_hash"`
	InputTokens              int                 `json:"input_tokens"`
	OutputTokens             int                 `json:"output_tokens"`
	CostUSD                  float64             `json:"cost_usd"`
	UnknownCostTokens        int                 `json:"unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality                     // of CostUSD
	ReviewedAt               time.Time           `json:"reviewed_at"`
	OverrideReason           string              `json:"override_reason,omitempty"`
	OverriddenAt             *time.Time          `json:"overridden_at,omitempty"`
}

// SpecReviewFinding is one problem the reviewer found.
type SpecReviewFinding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Category string `json:"category,omitempty"`
	Node     string `json:"node"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix"`
	Evidence string `json:"evidence,omitempty"`
}
