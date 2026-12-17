package types

import (
	"context"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// RenderedFile is one output file of a compile, still in memory.
type RenderedFile struct {
	Path     string // output path, relative to the output root
	Content  []byte
	LLMOwned bool   // written only when absent (from a .stub.tmpl)
	Source   string // the template or runtime file it came from
}

// PythonCheckSettings say how the compile check starts Python for python-family exports.
type PythonCheckSettings struct {
	ProcessRunner ProcessRunner
	Command       string   // FORGE_PYTHON_COMMAND, "python3" by default
	Environment   []string // the check's whole environment: never Forge's own, which may hold API keys
	// EnvironmentChecker says whether the product can run, and with which Python. nil means that nobody knows, so every
	// Python product counts as built, not run.
	EnvironmentChecker ProductEnvironmentChecker
}

// FrameworkVersions is internal/assets/frameworks/versions.json: one entry per framework, the mcp package and the
// two helper SDK pins (agent-sdk for the TypeScript helper, agent-sdk-python for the Python helper).
type FrameworkVersions struct {
	SchemaVersion int                         `json:"schema_version"`
	Frameworks    map[string]FrameworkVersion `json:"frameworks"`
}

// FrameworkVersion is the one version Forge builds for and the Python or Node range it needs.
type FrameworkVersion struct {
	Package string `json:"package"` // "" for plain python, which needs no framework package
	// Module is what a short start imports to see that a Python package works, for example "langgraph.graph".
	Module string `json:"module,omitempty"`
	// LatePackages are what the AI step of the product imports only when it runs, so importing Module does not find that
	// one is missing. CrewAI loads the OpenAI client that way; LangGraph and the MCP client load nothing late.
	LatePackages     []string `json:"late_packages,omitempty"`
	InstallMegabytes int      `json:"install_megabytes,omitempty"` // about how big a new environment with it is
	Version          string   `json:"version"`
	PythonMin        string   `json:"python_min,omitempty"`   // the oldest Python that works, for example "3.11"
	PythonBelow      string   `json:"python_below,omitempty"` // the first Python that does not work; "" = no upper limit
	NodeMin          string   `json:"node_min,omitempty"`     // for packages that run on Node
}

// CompileTarget turns a workflow spec into a runnable project inside one file store.
type CompileTarget interface {
	// Name is the --target name, for example "typescript".
	Name() string
	// CheckSpec lists every part of the spec this target cannot build, in a fixed order; empty means it can.
	// It writes nothing and starts nothing. Compile calls it first, so lint and build always agree.
	CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem
	// Compile writes the project of the spec into out and says what it wrote.
	Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out FileStore) (buildmodels.CompileResult, error)
}

// UnsupportedSpecPart is one part of a spec a compile target cannot build.
type UnsupportedSpecPart struct {
	Path    string // where it is in the spec, for example "nodes[2].on_fail"
	Refusal error  // the error Compile returns for it
	Warning bool   // true: the build accepts the spec in spite of it (a rule new in slice 8 meeting a spec without a target)
}

// SpecBuildChecker says whether Forge can build a spec for a framework, without building it. Lint rule L0-17 uses it.
type SpecBuildChecker interface {
	// CheckSpecForFramework lists every part of the spec a build for this framework would refuse; empty means none.
	// A framework Forge cannot check is an error, never an empty list.
	CheckSpecForFramework(framework string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) ([]designmodels.SpecValidationProblem, error)
}

// CheckingCompileService is what NewCompileService returns: one value that builds a spec and checks it, so both use
// the same targets.
type CheckingCompileService interface {
	CompileService
	SpecBuildChecker
}

// CompileService is `forge compile`: it turns spec.yaml into a project and checks that the project loads.
type CompileService interface {
	// Compile compiles spec.yaml with one target. targetName "" means typescript; outDirectory "" means the project store.
	Compile(ctx context.Context, targetName string, outDirectory string) (buildmodels.CompileResult, error)
	// TargetNames returns the registered target names in byte order.
	TargetNames() []string
	// CheckTargetCanCompile compiles the spec with one target into memory, writing nothing, so a target that
	// cannot map the spec is refused before a build pays for any builder run.
	CheckTargetCanCompile(targetName string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error
}

// AgentSDKTemplateData is what every agent-sdk template may use.
type AgentSDKTemplateData struct {
	SpecIDJSON            string
	TargetJSON            string // the compile target name as a JSON string
	SpecHashJSON          string
	VersionJSON           string
	DefinitionJSON        string
	PromptStub            string // the spec prompt, or "Write the prompt for <id> here."
	ConnectorsExampleJSON string
}

// AgentDefinition is written as canonical JSON into src/agent.ts; the field order is the JSON key order.
type AgentDefinition struct {
	ID               string                       `json:"id"`
	SpecID           string                       `json:"spec_id"`
	SpecHash         string                       `json:"spec_hash"`
	Version          string                       `json:"version"`
	Model            string                       `json:"model,omitempty"`
	PromptFile       string                       `json:"prompt_file"`
	BuiltinTools     []string                     `json:"builtin_tools"`
	AllowedTools     []string                     `json:"allowed_tools"`
	SpecTools        []string                     `json:"spec_tools"`
	MCPConnectors    []string                     `json:"mcp_connectors"`
	StepCap          int                          `json:"step_cap"`
	MaxTurns         int                          `json:"max_turns"`
	TimeoutMS        int64                        `json:"timeout_ms,omitempty"`
	Effects          string                       `json:"effects"`
	OutputSchemaName string                       `json:"output_schema_name,omitempty"`
	OutputSchema     map[string]any               `json:"output_schema,omitempty"`
	Inputs           map[string]AgentInputBinding `json:"inputs"`
	DataEgress       []string                     `json:"data_egress"`
	Secrets          []string                     `json:"secrets"`
	Covers           []string                     `json:"covers"`
	Trigger          AgentTriggerDefinition       `json:"trigger"`
}

// AgentToolSet is what the agent's tool list maps to.
type AgentToolSet struct {
	BuiltinTools  []string
	AllowedTools  []string
	SpecTools     []string
	MCPConnectors []string
}

// AgentInputBinding names the trigger node's output, or one field of it.
type AgentInputBinding struct {
	Node  string `json:"node"`
	Field string `json:"field,omitempty"`
}

// AgentTriggerDefinition is the trigger the compiled agent documents.
type AgentTriggerDefinition struct {
	Type     string `json:"type"`
	Cron     string `json:"cron,omitempty"`
	Every    string `json:"every,omitempty"`
	TimeZone string `json:"time_zone,omitempty"`
}

// ProjectTemplateData is what every project template may use.
type ProjectTemplateData struct {
	SpecID                string
	SpecIDJSON            string
	TargetJSON            string // the compile target name as a JSON string
	SpecHash              string
	SpecHashJSON          string // SpecHash as a JSON string, so templates never paste raw text into code (D19)
	Version               string // "spec-" + the first 12 hex of the spec hash
	VersionJSON           string // Version as a JSON string
	NodeCount             int
	Nodes                 []NodeTemplateData // in run order
	TriggerJSON           string
	OrderJSON             string // node ids in run order, as a JSON list
	EdgesJSON             string // the spec's edges, in spec order, as a JSON list of pairs
	SchemaTypes           string
	SchemasJSON           string
	ConnectorsExampleJSON string // connectors.example.json: one empty entry per connector used
	NotifyTargetJSON      string // where a failed run is reported, e.g. "slack:#ops", as a JSON string ("" for none)
	SecretsJSON           string // the spec's secret variable names, as a JSON string array
}

// TypeScriptJSONSchema is one schema written as JSON Schema; every object is closed with additionalProperties false.
type TypeScriptJSONSchema struct {
	Type                 string                          `json:"type"`
	Description          string                          `json:"description,omitempty"`
	Properties           map[string]TypeScriptJSONSchema `json:"properties,omitempty"`
	Required             []string                        `json:"required,omitempty"`
	Items                *TypeScriptJSONSchema           `json:"items,omitempty"`
	Enum                 []string                        `json:"enum,omitempty"`
	Format               string                          `json:"format,omitempty"`
	MinLength            *int                            `json:"minLength,omitempty"`
	MaxLength            *int                            `json:"maxLength,omitempty"`
	AdditionalProperties *bool                           `json:"additionalProperties,omitempty"`
}

// NodeTemplateData is what every node template may use.
type NodeTemplateData struct {
	ID             string
	Kind           string
	DefinitionJSON string
	PromptFile     string
	PromptText     string // the llm prompt stub's text
	HasBody        bool
}
