package intakedtos

// IntentDTO is what `forge intent show` prints. Lists are never nil, so JSON shows [] and not null.
type IntentDTO struct {
	Location          string                `json:"location"`
	Goal              string                `json:"goal"`
	OwnerTimezone     string                `json:"owner_timezone"`
	TriggerType       string                `json:"trigger_type"`
	TriggerEvery      string                `json:"trigger_every"`
	TriggerCron       string                `json:"trigger_cron"`
	Autonomy          string                `json:"autonomy"`
	CanaryRuns        int                   `json:"canary_runs"`
	Inputs            []string              `json:"inputs"`  // names only
	Outputs           []string              `json:"outputs"` // names only
	Constraints       []string              `json:"constraints"`
	BudgetUSDPerMonth float64               `json:"budget_llm_usd_per_month"`
	SuccessCriteria   []SuccessCriterionDTO `json:"success_criteria"`
	Signed            bool                  `json:"signed"`
	SignedBy          string                `json:"signed_by"`
	SignedAt          string                `json:"signed_at"` // RFC 3339 UTC, "" when unsigned
	SignatureMatches  bool                  `json:"signature_matches"`
	ContentHash       string                `json:"content_hash"`
}

// SuccessCriterionDTO is one success criterion as the user sees it.
type SuccessCriterionDTO struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Check    string `json:"check"`
	Rubric   string `json:"rubric"`
	Origin   string `json:"origin,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// ValidationProblemDTO is one broken rule as `forge intent validate` prints it.
type ValidationProblemDTO struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}
