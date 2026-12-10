package designdtos

// LintReportDTO is what `forge lint` prints. Findings is always present (never null in JSON).
type LintReportDTO struct {
	SpecPath     string           `json:"spec_path"`
	Passed       bool             `json:"passed"`
	RulesRun     int              `json:"rules_run"`
	ErrorCount   int              `json:"error_count"`
	WarningCount int              `json:"warning_count"`
	Findings     []LintFindingDTO `json:"findings"`
}

// LintFindingDTO is one finding line of `forge lint`.
type LintFindingDTO struct {
	RuleID   string `json:"rule_id"`
	Severity string `json:"severity"`
	NodeID   string `json:"node_id"`
	Path     string `json:"path"`
	Message  string `json:"message"`
}
