package sharedmodels

import "encoding/json"

// CurrentToolCatalogSchemaVersion is the only tool catalog format version Forge reads.
const CurrentToolCatalogSchemaVersion = 1

// Effect classes, weakest first.
const (
	EffectRead          = "read"
	EffectWrite         = "write"
	EffectExternalWrite = "external_write"
	EffectUnknown       = "unknown"
)

// Decision rules: the stable reason code of every ToolCallDecision.
const (
	RuleAllowed                   = "allowed"
	RuleInvalidRequest            = "invalid_request"
	RuleGateMisconfigured         = "gate_misconfigured"
	RuleCatalogUnavailable        = "catalog_unavailable"
	RuleUnknownProfile            = "unknown_profile"
	RuleProfileUnavailable        = "profile_unavailable"
	RuleToolNotInCatalog          = "tool_not_in_catalog"
	RuleToolNotAllowed            = "tool_not_allowed"
	RuleExternalWriteDenied       = "external_write_denied"
	RuleExternalWriteCaptured     = "external_write_captured"
	RuleInvalidInput              = "invalid_input"
	RuleMissingTargetPath         = "missing_target_path"
	RuleTargetPathMismatch        = "target_path_mismatch"
	RulePathOutsideProject        = "path_outside_project"
	RulePathThroughSymlink        = "path_through_symlink"
	RulePathUnresolvable          = "path_unresolvable"
	RulePatternEscapes            = "pattern_escapes"
	RuleReadDenied                = "read_denied"
	RuleReadNotAllowlisted        = "read_not_allowlisted"
	RuleReadonlyModeWrite         = "readonly_mode_write"
	RuleProtectedPath             = "protected_path"
	RulePlanModeWriteOutsideForge = "plan_mode_write_outside_forge"
	RuleWriteNotAllowlisted       = "write_not_allowlisted"
	RuleStructuredOutput          = "structured_output" // the SDK tool that returns a run's output schema answer
	RuleToolBudgetRepeat          = "tool_budget_repeat"
	RuleToolBudgetFailedBefore    = "tool_budget_failed_before"
	RuleToolBudgetSimilarSearch   = "tool_budget_similar_search"
	RuleToolBudgetLimit           = "tool_budget_limit"
	RuleToolBudgetRefusedTwice    = "tool_budget_refused_twice"
	RuleToolBudgetNoUsefulText    = "tool_budget_no_new_useful_text"
)

// ToolCallRequest is one tool call an agent wants to make, sent by the sidecar (gate.decide_tool_call).
type ToolCallRequest struct {
	Phase         string          `json:"phase"`
	ProfileName   string          `json:"profile_name"`
	ToolName      string          `json:"tool_name"`
	InputJSON     json.RawMessage `json:"input_json"`               // the tool input object exactly as the model wrote it
	TargetPath    string          `json:"target_path,omitempty"`    // optional; must agree with the input's path field
	EffectClass   string          `json:"effect_class,omitempty"`   // optional; can only make the effect stronger
	ReadAllowlist []string        `json:"read_allowlist,omitempty"` // optional per-request read allowlist patterns
}

// ToolCallDecision is the gate's answer. Capture is only ever true with Allow false.
type ToolCallDecision struct {
	Allow   bool   `json:"allow"`
	Capture bool   `json:"capture"`
	Rule    string `json:"rule"`
	Reason  string `json:"reason"`
}

// ToolDefinition is one tool in the catalog: its SDK name, effect, and where its path lives in the input.
type ToolDefinition struct {
	Name          string   `yaml:"name" json:"name"`
	Effect        string   `yaml:"effect" json:"effect"`
	PathField     string   `yaml:"path_field" json:"path_field"`         // "" = the tool takes no path
	PathOptional  bool     `yaml:"path_optional" json:"path_optional"`   // missing path means the project folder
	PatternFields []string `yaml:"pattern_fields" json:"pattern_fields"` // relative glob inputs checked for escapes
}

// ToolCatalog is the list of tools any profile may name.
type ToolCatalog struct {
	SchemaVersion int              `yaml:"schema_version" json:"schema_version"`
	Tools         []ToolDefinition `yaml:"tools" json:"tools"`
}
