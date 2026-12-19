package monitordtos

import "time"

// UpdateResultDTO is what `forge update` prints; `--json` prints it with these snake_case keys (S63 D16).
type UpdateResultDTO struct {
	UpdateID           string               `json:"update_id"`
	Status             string               `json:"status"`
	LiveVersion        string               `json:"live_version"`
	CandidateVersion   string               `json:"candidate_version"`
	Bump               string               `json:"bump"`
	ChangedNodeIDs     []string             `json:"changed_node_ids"`
	ScopedNodeIDs      []string             `json:"scoped_node_ids"`
	ReportPath         string               `json:"report_path"`
	Shadow             *ShadowComparisonDTO `json:"shadow"`
	CanaryRunsRequired int                  `json:"canary_runs_required"`
	GoodCanaryRuns     int                  `json:"good_canary_runs"`
	Cause              string               `json:"cause"`
	Reasons            []string             `json:"reasons"`
	Warning            string               `json:"warning,omitempty"`     // the restored version cannot run yet, and what repairs it
	SchemaNote         string               `json:"schema_note,omitempty"` // which schema names Forge corrected
	Warnings           []string             `json:"warnings,omitempty"`    // lint warnings of the proposal
}

// ShadowComparisonDTO is the result of the update's shadow run; nil when no shadow ran.
type ShadowComparisonDTO struct {
	BaselineRunID         string                `json:"baseline_run_id"`
	CandidateRunID        string                `json:"candidate_run_id"`
	BaselineStatus        string                `json:"baseline_status"`
	CandidateStatus       string                `json:"candidate_status"`
	BaselineEffects       int                   `json:"baseline_effects"`
	CandidateEffects      int                   `json:"candidate_effects"`
	ExpectedDifferences   int                   `json:"expected_differences"`
	UnexpectedDifferences int                   `json:"unexpected_differences"`
	Differences           []ShadowDifferenceDTO `json:"differences"`
	Passed                bool                  `json:"passed"`
}

// ShadowDifferenceDTO is one effect count that differs between the live and the candidate shadow run.
type ShadowDifferenceDTO struct {
	At             time.Time `json:"at"`
	NodeID         string    `json:"node_id"`
	Connector      string    `json:"connector"`
	Operation      string    `json:"operation"`
	BaselineCount  int       `json:"baseline_count"`
	CandidateCount int       `json:"candidate_count"`
	Expected       bool      `json:"expected"`
}
