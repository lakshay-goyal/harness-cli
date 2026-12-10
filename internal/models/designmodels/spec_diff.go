package designmodels

// CurrentSpecDiffSchemaVersion is the version of the SpecDiff and ReverifyPlan shapes.
const CurrentSpecDiffSchemaVersion = 1

// NodeSummary is what the planner needs to know about one node.
type NodeSummary struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Effects string `json:"effects"` // "none" when blank
}

// FieldChange is one changed field; Old and New are JSON text, "" when the field is absent.
type FieldChange struct {
	Path string `json:"path"` // e.g. "prompt", "trigger.cron", "schemas.PostRow"
	Old  string `json:"old"`
	New  string `json:"new"`
}

// NodeChange is one node that exists in both specs with at least one changed field.
type NodeChange struct {
	NodeID     string        `json:"node_id"`
	OldKind    string        `json:"old_kind"`
	NewKind    string        `json:"new_kind"`
	OldEffects string        `json:"old_effects"`
	NewEffects string        `json:"new_effects"`
	Fields     []FieldChange `json:"fields"`
}

// PromptChange is a changed prompt reference, split into path and version.
type PromptChange struct {
	NodeID     string `json:"node_id"`
	OldPath    string `json:"old_path"`
	NewPath    string `json:"new_path"`
	OldVersion int    `json:"old_version"`
	NewVersion int    `json:"new_version"`
}

// ModelChange is a changed model of one node.
type ModelChange struct {
	NodeID string `json:"node_id"`
	Old    string `json:"old"`
	New    string `json:"new"`
}

// ConnectorChange is a changed `uses` of one node, with the connector names on both sides.
type ConnectorChange struct {
	NodeID       string `json:"node_id"`
	OldUses      string `json:"old_uses"`
	NewUses      string `json:"new_uses"`
	OldConnector string `json:"old_connector"`
	NewConnector string `json:"new_connector"`
}

// ValueChange is one value that went from Old to New.
type ValueChange struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// SpecDiff is everything that changed between two workflow specs. Every list is non-nil.
type SpecDiff struct {
	SchemaVersion    int               `json:"schema_version"`
	AddedNodes       []NodeSummary     `json:"added_nodes"`
	RemovedNodes     []NodeSummary     `json:"removed_nodes"`
	ChangedNodes     []NodeChange      `json:"changed_nodes"`
	AddedEdges       [][2]string       `json:"added_edges"`
	RemovedEdges     [][2]string       `json:"removed_edges"`
	ChangedSchemas   []string          `json:"changed_schemas"` // added, removed or changed, sorted
	SpecChanges      []FieldChange     `json:"spec_changes"`
	PromptChanges    []PromptChange    `json:"prompt_changes"`
	ModelChanges     []ModelChange     `json:"model_changes"`
	ConnectorChanges []ConnectorChange `json:"connector_changes"`
	AutonomyChange   *ValueChange      `json:"autonomy_change,omitempty"` // set by the caller (S63)
	ChangedClaims    []string          `json:"changed_claims,omitempty"`  // set by the caller (S63, S65)
}

// ChangedNode is one node a diff touched, with the reasons it counts as changed.
type ChangedNode struct {
	NodeID  string   `json:"node_id"`
	Reasons []string `json:"reasons"` // e.g. "prompt", "added", "input from removed node draft"
}

// ImpactAnalysis says which nodes and edges of a spec a diff touches, directly or downstream.
type ImpactAnalysis struct {
	ChangedNodes    []ChangedNode `json:"changed_nodes"`    // spec order
	DownstreamNodes []string      `json:"downstream_nodes"` // spec order
	ImpactedNodes   []string      `json:"impacted_nodes"`   // changed ∪ downstream, spec order
	ImpactedEdges   [][2]string   `json:"impacted_edges"`   // spec edge order
	RemovedNodes    []NodeSummary `json:"removed_nodes"`
	SpecNodes       []NodeSummary `json:"spec_nodes"` // every node of the spec, spec order
	SpecEdges       [][2]string   `json:"spec_edges"` // every edge, spec order, duplicates dropped
}

// The classes of change, most severe first (PRD §8.2 table, §8.3).
const (
	ChangeClassAutonomy       = "autonomy_change"
	ChangeClassExternalEffect = "new_external_effect"
	ChangeClassModelSwap      = "model_swap"
	ChangeClassPrompt         = "prompt_change"
	ChangeClassConnector      = "connector_change"
	ChangeClassStaleClaim     = "stale_claim"
	ChangeClassLogic          = "logic_change"
	ChangeClassConfigTuning   = "config_tuning"
)

// The semver bumps a change can need.
const (
	VersionBumpNone  = "none"
	VersionBumpPatch = "patch"
	VersionBumpMinor = "minor"
	VersionBumpMajor = "major"
)

// When the user must accept a changed workflow again.
const (
	ReacceptNever            = "never"
	ReacceptIfOutputsChange  = "if_outputs_change"
	ReacceptIfLimitTightened = "if_limit_tightened"
	ReacceptAlways           = "always"
)

// How much of one verify layer runs again.
const (
	LayerScopeFull   = "full"
	LayerScopeScoped = "scoped"
	LayerScopeSkip   = "skip"
)

// The extra checks a re-verify plan can ask for, in plan order.
const (
	ExtraCheckRegressionTests       = "regression_tests"
	ExtraCheckShadowRun             = "shadow_run"
	ExtraCheckCanary                = "canary"
	ExtraCheckTriggerFakeClockTests = "trigger_fake_clock_tests"
	ExtraCheckCompareWithPrevious   = "compare_with_previous_scores"
	ExtraCheckLiveReadProbe         = "live_read_probe"
	ExtraCheckReResearchClaims      = "re_research_claims"
)

// ChangeFinding is one classified change.
type ChangeFinding struct {
	Class  string `json:"class"`
	NodeID string `json:"node_id,omitempty"` // "" for spec-level changes
	Path   string `json:"path"`              // field path, "added", "removed", "edge", "autonomy", "claim"
	Detail string `json:"detail"`            // e.g. "prompts/draft.md@3 → prompts/draft.md@4"
}

// LayerPlan says how much of one verify layer (L0 … L4) runs again.
type LayerPlan struct {
	Layer   string      `json:"layer"` // L0 L1 L2 L3 L4
	Scope   string      `json:"scope"`
	NodeIDs []string    `json:"node_ids"` // L1 only, spec order
	Edges   [][2]string `json:"edges"`    // L2 only, spec edge order
}

// ReverifyPlan is what must be verified again after a change, the version bump and the re-accept rule.
type ReverifyPlan struct {
	SchemaVersion   int             `json:"schema_version"`
	NoChanges       bool            `json:"no_changes"`
	Findings        []ChangeFinding `json:"findings"`
	Classes         []string        `json:"classes"` // distinct classes, most severe first
	Bump            string          `json:"bump"`
	Reaccept        string          `json:"reaccept"`
	Layers          []LayerPlan     `json:"layers"`       // always 5 entries, L0..L4
	ExtraChecks     []string        `json:"extra_checks"` // order of the ExtraCheck consts
	ClaimsToRecheck []string        `json:"claims_to_recheck"`
}
