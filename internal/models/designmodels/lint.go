package designmodels

// The severities a lint finding can have. Only errors make a lint run fail.
const (
	LintSeverityError   = "error"
	LintSeverityWarning = "warning"
)

// LintFinding is one problem a lint rule found in a workflow spec.
type LintFinding struct {
	RuleID   string `json:"rule_id"`  // L0-01 …
	Severity string `json:"severity"` // error | warning
	NodeID   string `json:"node_id"`  // "" when the problem is not about one node
	Path     string `json:"path"`     // nodes[4].in.link, edges[5], nodes, edges
	Message  string `json:"message"`
}

// LintReport is the result of linting one spec.
type LintReport struct {
	SpecPath string        `json:"spec_path"`
	Findings []LintFinding `json:"findings"`
	RulesRun int           `json:"rules_run"`
	Passed   bool          `json:"passed"`
}
