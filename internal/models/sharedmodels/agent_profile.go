package sharedmodels

// CurrentAgentProfileSchemaVersion is the only profile format version Forge reads.
const CurrentAgentProfileSchemaVersion = 1

// The seven profile names. Every profile Forge runs is one of them.
const (
	ProfileInterviewer  = "interviewer"
	ProfileResearcher   = "researcher"
	ProfileArchitect    = "architect"
	ProfileBuilder      = "builder"
	ProfileVerifier     = "verifier"
	ProfileJudge        = "judge"
	ProfileSpecReviewer = "spec_reviewer"
)

// Profile modes.
const (
	ProfileModePlan     = "plan"     // writes only inside .forge/
	ProfileModeBuild    = "build"    // writes wherever the allowlist says
	ProfileModeReadonly = "readonly" // no writes at all
)

// External-write policies.
const (
	ExternalWritesDeny    = "deny"
	ExternalWritesCapture = "capture"
	ExternalWritesAllow   = "allow" // honoured only in the deploy phase
)

// Where a loaded profile came from.
const (
	ProfileSourceEmbedded = "embedded"
	ProfileSourceOverride = "override"
)

// AgentProfile is a named bundle of model, prompt, tools, permissions and budgets for one kind of agent.
type AgentProfile struct {
	SchemaVersion    int      `yaml:"schema_version" json:"schema_version"`
	Name             string   `yaml:"name" json:"name"`
	Model            string   `yaml:"model" json:"model"`
	SystemPromptFile string   `yaml:"system_prompt_file" json:"system_prompt_file"`
	Mode             string   `yaml:"mode" json:"mode"`
	AllowedTools     []string `yaml:"allowed_tools" json:"allowed_tools"`
	WriteAllowlist   []string `yaml:"write_allowlist" json:"write_allowlist"`
	ReadDenylist     []string `yaml:"read_denylist" json:"read_denylist"`
	MaxTurns         int      `yaml:"max_turns" json:"max_turns"`
	MaxToolCalls     int      `yaml:"max_tool_calls,omitempty" json:"max_tool_calls,omitempty"`
	MaxWebCalls      int      `yaml:"max_web_calls,omitempty" json:"max_web_calls,omitempty"`
	// MaxToolCallsSet and MaxWebCallsSet say whether the profile file named the field, so an explicit 0 lowers a
	// limit while a missing field keeps the code default. The repository fills them while reading the file.
	MaxToolCallsSet bool   `yaml:"-" json:"-"`
	MaxWebCallsSet  bool   `yaml:"-" json:"-"`
	TokenBudget     int    `yaml:"token_budget" json:"token_budget"`
	ExternalWrites  string `yaml:"external_writes" json:"external_writes"`
	Source          string `yaml:"-" json:"source"` // set by the repository, never read from the file
}

// AgentProfileNames returns the seven profile names, sorted by name. It returns a new list on every call.
func AgentProfileNames() []string {
	return []string{
		ProfileArchitect,
		ProfileBuilder,
		ProfileInterviewer,
		ProfileJudge,
		ProfileResearcher,
		ProfileSpecReviewer,
		ProfileVerifier,
	}
}
