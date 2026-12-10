package verifymodels

import "time"

// CurrentBlockedReportSchemaVersion is the version of the reports/blocked-<UTC>.json file format.
const CurrentBlockedReportSchemaVersion = 1

// Why the fix loop stopped without a pass.
const (
	BlockedStopTriesExhausted       = "tries_exhausted"
	BlockedStopTokenBudgetExhausted = "token_budget_exhausted"
	BlockedStopRepeatedFix          = "repeated_fix"
	BlockedStopNotFixable           = "not_fixable"
)

// What one try ended with.
const (
	FixOutcomeStillFailing     = "still_failing"
	FixOutcomeMovedOn          = "moved_on"
	FixOutcomePassed           = "passed"
	FixOutcomeInvalidAnswer    = "invalid_answer"
	FixOutcomeBuilderTurnLimit = "builder_turn_limit"
	FixOutcomeBuilderBudget    = "builder_budget"
	FixOutcomeRepeatedFix      = "repeated_fix"
)

// BlockedReport is reports/blocked-<UTC>.json: the hand-over to a human when the fix loop gives up.
type BlockedReport struct {
	SchemaVersion        int          `json:"schema_version"`
	Workflow             string       `json:"workflow"`
	SpecHash             string       `json:"spec_hash"`
	CreatedAt            time.Time    `json:"created_at"`
	StopReason           string       `json:"stop_reason"`
	Reason               string       `json:"reason"` // one plain sentence
	NodeID               string       `json:"node_id,omitempty"`
	Layer                string       `json:"layer"`
	Assertion            string       `json:"assertion,omitempty"`
	Message              string       `json:"message,omitempty"`
	Attempts             []FixAttempt `json:"attempts"`
	TriesUsed            int          `json:"tries_used"`
	MaxTries             int          `json:"max_tries"`
	TokensUsed           int          `json:"tokens_used"`
	TokenBudget          int          `json:"token_budget"`
	LastVerifyReportPath string       `json:"last_verify_report_path"`
}

// FixAttempt is one try of the fix loop.
type FixAttempt struct {
	Number           int            `json:"number"` // 1-based
	NodeID           string         `json:"node_id"`
	Layer            string         `json:"layer"`
	Assertion        string         `json:"assertion"`
	RunID            string         `json:"run_id"`
	Outcome          string         `json:"outcome"`
	Tokens           int            `json:"tokens"`
	BodyHashBefore   string         `json:"body_hash_before"`
	BodyHashAfter    string         `json:"body_hash_after,omitempty"` // "" when nothing was written
	Diff             FixDiffSummary `json:"diff"`
	Problem          string         `json:"problem,omitempty"` // the answer problem for invalid_answer
	VerifyReportPath string         `json:"verify_report_path,omitempty"`
}

// FixDiffSummary says what a try changed.
type FixDiffSummary struct {
	Files        []string `json:"files"` // project-relative paths written
	LinesAdded   int      `json:"lines_added"`
	LinesRemoved int      `json:"lines_removed"`
}
