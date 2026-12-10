package sharedmodels

// Policy decisions (06-contracts.md §5 S24).
const (
	PolicyDecisionAllow               = "allow"
	PolicyDecisionRefuse              = "refuse"
	PolicyDecisionAllowWithConditions = "allow_with_conditions"
)

// Policy categories. An allow verdict has an empty category.
const (
	PolicyCategorySpam                 = "spam"
	PolicyCategoryPlatformManipulation = "platform_manipulation"
	PolicyCategoryToSForbiddenScraping = "tos_forbidden_scraping"
	PolicyCategoryRegulatedDomain      = "regulated_domain"
)

// Regulated domains.
const (
	RegulatedDomainHealth  = "health"
	RegulatedDomainFinance = "finance"
	RegulatedDomainLegal   = "legal"
)

// Who decided a verdict.
const (
	PolicyDecidedByRules      = "rules"
	PolicyDecidedByClassifier = "classifier"
)

// PolicyForcedAutonomyRegulated is the highest autonomy a regulated intent may have.
const PolicyForcedAutonomyRegulated = "L1"

// CurrentUsePolicyRulesSchemaVersion is the only rule-file schema version this code reads.
const CurrentUsePolicyRulesSchemaVersion = 1

// PolicyVerdict is the use-policy answer for one goal. Fields up to RegulatedDomain are
// 06-contracts.md §5 S24; DecidedBy, RuleIDs and PolicyVersion are added by spec S24.
type PolicyVerdict struct {
	Decision        string   `json:"decision"`
	Category        string   `json:"category,omitempty"`
	Reasons         []string `json:"reasons,omitempty"`
	Alternatives    []string `json:"alternatives,omitempty"`
	ForcedAutonomy  string   `json:"forced_autonomy,omitempty"`
	RegulatedDomain string   `json:"regulated_domain,omitempty"`
	DecidedBy       string   `json:"decided_by"`
	RuleIDs         []string `json:"rule_ids,omitempty"`
	PolicyVersion   string   `json:"policy_version"`
}

// PolicyApplication says what ApplyVerdictToIntent changed.
type PolicyApplication struct {
	AutonomyLowered  bool   `json:"autonomy_lowered"`
	PreviousAutonomy string `json:"previous_autonomy"`
	Autonomy         string `json:"autonomy"`
	RegulatedDomain  string `json:"regulated_domain"`
}

// UsePolicyRuleSet is the decoded internal/assets/policy/use_policy.json.
type UsePolicyRuleSet struct {
	SchemaVersion     int                     `json:"schema_version"`
	Version           string                  `json:"version"`
	PermittedScope    string                  `json:"permitted_scope"`
	RefusalCategories []PolicyRefusalCategory `json:"refusal_categories"`
	RegulatedDomains  []RegulatedDomainRule   `json:"regulated_domains"`
}

// PolicyRefusalCategory is one category the policy refuses, with its rules and alternatives.
type PolicyRefusalCategory struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Definition   string       `json:"definition"`
	Alternatives []string     `json:"alternatives"`
	Rules        []PolicyRule `json:"rules"`
}

// PolicyRule matches when any phrase of AnyOf is in the goal and, if WithAnyOf is not
// empty, also any phrase of WithAnyOf.
type PolicyRule struct {
	ID        string   `json:"id"`
	AnyOf     []string `json:"any_of"`
	WithAnyOf []string `json:"with_any_of,omitempty"`
}

// RegulatedDomainRule flags one regulated domain when any phrase of AnyOf is in the goal.
type RegulatedDomainRule struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Definition string   `json:"definition"`
	AnyOf      []string `json:"any_of"`
}
