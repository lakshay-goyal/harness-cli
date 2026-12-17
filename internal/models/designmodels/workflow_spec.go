package designmodels

import "harness_cli/internal/models/sharedmodels"

// CurrentWorkflowSpecVersion is the only spec.yaml format version this Forge reads.
const CurrentWorkflowSpecVersion = 1

// DefaultSpecPath is where the workflow spec lives inside the forge folder.
const DefaultSpecPath = "spec.yaml"

// The kinds of node a workflow spec may hold.
const (
	NodeKindTrigger   = "trigger"
	NodeKindAction    = "action"
	NodeKindLLM       = "llm"
	NodeKindAgent     = "agent"
	NodeKindTransform = "transform"
	NodeKindCheck     = "check"
	NodeKindBranch    = "branch"
	NodeKindMap       = "map"
	NodeKindWait      = "wait"
	NodeKindHuman     = "human"
	NodeKindStore     = "store"
)

// The side effects a node may have on the outside world.
const (
	NodeEffectNone          = "none"
	NodeEffectRead          = "read"
	NodeEffectWrite         = "write"
	NodeEffectExternalWrite = "external_write"
)

// Whether a node may run again with the same input.
const (
	NodeReplaySafe   = "safe"
	NodeReplayUnsafe = "unsafe"
)

// How a node waits between retries.
const (
	RetryBackoffExponential = "exponential"
	RetryBackoffFixed       = "fixed"
	RetryBackoffNone        = "none"
)

// What starts a workflow run.
const (
	SpecTriggerSchedule = "schedule"
	SpecTriggerWebhook  = "webhook"
	SpecTriggerPoll     = "poll"
	SpecTriggerManual   = "manual"
)

// WorkflowSpec is the spec.yaml file: a typed graph of nodes that build, verify and deploy follow.
type WorkflowSpec struct {
	Version int                         `yaml:"version" json:"version"`
	ID      string                      `yaml:"id" json:"id"`
	Intent  string                      `yaml:"intent" json:"intent"`
	Target  *sharedmodels.ProductTarget `yaml:"target,omitempty" json:"target,omitempty"` // copied from the signed intent by Go
	Trigger SpecTrigger                 `yaml:"trigger" json:"trigger"`
	Schemas map[string]JSONSchemaSubset `yaml:"schemas,omitempty" json:"schemas,omitempty"`
	Secrets []string                    `yaml:"secrets,omitempty" json:"secrets,omitempty"` // env names only (PRD §14)
	Nodes   []SpecNode                  `yaml:"nodes" json:"nodes"`
	Edges   [][2]string                 `yaml:"edges,omitempty" json:"edges,omitempty"` // [from, to]
	OnError *SpecErrorPolicy            `yaml:"on_error,omitempty" json:"on_error,omitempty"`
}

// SpecTrigger says what starts a run: a schedule, a webhook, a poll or a person.
type SpecTrigger struct {
	Type     string `yaml:"type" json:"type"`
	Cron     string `yaml:"cron,omitempty" json:"cron,omitempty"`
	Every    string `yaml:"every,omitempty" json:"every,omitempty"`
	Timezone string `yaml:"tz,omitempty" json:"tz,omitempty"`
}

// SpecErrorPolicy says who hears about a failed run.
type SpecErrorPolicy struct {
	Notify string `yaml:"notify,omitempty" json:"notify,omitempty"`
}

// SpecNode is one step of the workflow, with its contract, effects, reliability policy and verify block.
type SpecNode struct {
	ID             string            `yaml:"id" json:"id"`
	Kind           string            `yaml:"kind" json:"kind"`
	Block          string            `yaml:"block,omitempty" json:"block,omitempty"`
	Settings       map[string]any    `yaml:"settings,omitempty" json:"settings,omitempty"`
	Role           string            `yaml:"role,omitempty" json:"role,omitempty"`           // CrewAI agent role; default by block
	Goal           string            `yaml:"goal,omitempty" json:"goal,omitempty"`           // CrewAI agent goal; default by block
	Backstory      string            `yaml:"backstory,omitempty" json:"backstory,omitempty"` // CrewAI agent backstory; default by block
	Uses           string            `yaml:"uses,omitempty" json:"uses,omitempty"`
	Effects        string            `yaml:"effects,omitempty" json:"effects,omitempty"`
	Model          string            `yaml:"model,omitempty" json:"model,omitempty"`
	Prompt         string            `yaml:"prompt,omitempty" json:"prompt,omitempty"`
	In             map[string]string `yaml:"in,omitempty" json:"in,omitempty"` // input → "node.out" or "node.out.field"
	Out            NodeOutput        `yaml:"out,omitempty" json:"out,omitempty"`
	Rules          []string          `yaml:"rules,omitempty" json:"rules,omitempty"`
	OnFail         string            `yaml:"on_fail,omitempty" json:"on_fail,omitempty"`
	Human          *HumanGate        `yaml:"human,omitempty" json:"human,omitempty"`
	IdempotencyKey string            `yaml:"idempotency_key,omitempty" json:"idempotency_key,omitempty"`
	Replay         string            `yaml:"replay,omitempty" json:"replay,omitempty"`
	Retry          *RetryPolicy      `yaml:"retry,omitempty" json:"retry,omitempty"`
	RateLimit      string            `yaml:"rate_limit,omitempty" json:"rate_limit,omitempty"` // research://claims/Cnn
	Timeout        string            `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Tools          []string          `yaml:"tools,omitempty" json:"tools,omitempty"`
	StepCap        int               `yaml:"step_cap,omitempty" json:"step_cap,omitempty"`
	DataEgress     []string          `yaml:"data_egress,omitempty" json:"data_egress,omitempty"`
	Covers         []string          `yaml:"covers,omitempty" json:"covers,omitempty"` // success criteria ids (SC1 …)
	Verify         NodeVerify        `yaml:"verify,omitempty" json:"verify,omitempty"`
}

// NodeOutput names the schema a node's output must match.
type NodeOutput struct {
	Schema string `yaml:"schema,omitempty" json:"schema,omitempty"`
}

// HumanGate says when a person must approve, how they are asked, and how long Forge waits.
type HumanGate struct {
	When    string   `yaml:"when,omitempty" json:"when,omitempty"`
	Channel string   `yaml:"channel,omitempty" json:"channel,omitempty"`
	Timeout string   `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Policy  string   `yaml:"policy,omitempty" json:"policy,omitempty"` // every_run | first_runs
	Shows   []string `yaml:"shows,omitempty" json:"shows,omitempty"`   // what the person sees, e.g. "compose.out.email"
}

// The approval policies of a human gate.
const (
	HumanGatePolicyEveryRun  = "every_run"
	HumanGatePolicyFirstRuns = "first_runs"
)

// RetryPolicy says which failures are retried, how often and how long to wait.
type RetryPolicy struct {
	On                []string `yaml:"on,omitempty" json:"on,omitempty"` // "429", "5xx", "timeout"
	Max               int      `yaml:"max,omitempty" json:"max,omitempty"`
	Backoff           string   `yaml:"backoff,omitempty" json:"backoff,omitempty"`
	RespectRetryAfter bool     `yaml:"respect_retry_after,omitempty" json:"respect_retry_after,omitempty"`
}

// NodeVerify lists how a node is tested: fixtures, asserts, evals, contract tests and mutants.
type NodeVerify struct {
	Fixtures      []string           `yaml:"fixtures,omitempty" json:"fixtures,omitempty"`
	Assert        []string           `yaml:"assert,omitempty" json:"assert,omitempty"`
	Evals         string             `yaml:"eval_set,omitempty" json:"eval_set,omitempty"`
	Rubric        string             `yaml:"rubric,omitempty" json:"rubric,omitempty"`
	Thresholds    map[string]float64 `yaml:"thresholds,omitempty" json:"thresholds,omitempty"`
	ContractTests []string           `yaml:"contract_tests,omitempty" json:"contract_tests,omitempty"`
	Mutants       []string           `yaml:"mutants,omitempty" json:"mutants,omitempty"`
	K             int                `yaml:"k,omitempty" json:"k,omitempty"`
}

// JSONSchemaSubset is the part of JSON Schema a node contract may use.
type JSONSchemaSubset struct {
	Type        string                      `yaml:"type" json:"type"` // object array string number integer boolean null
	Description string                      `yaml:"description,omitempty" json:"description,omitempty"`
	Properties  map[string]JSONSchemaSubset `yaml:"properties,omitempty" json:"properties,omitempty"`
	Required    []string                    `yaml:"required,omitempty" json:"required,omitempty"`
	Items       *JSONSchemaSubset           `yaml:"items,omitempty" json:"items,omitempty"`
	Enum        []string                    `yaml:"enum,omitempty" json:"enum,omitempty"`
	Format      string                      `yaml:"format,omitempty" json:"format,omitempty"`
	MinLength   *int                        `yaml:"minLength,omitempty" json:"minLength,omitempty"`
	MaxLength   *int                        `yaml:"maxLength,omitempty" json:"maxLength,omitempty"`
}

// SpecDescription is what `forge spec show` needs: the spec, where it is, and its content hash.
type SpecDescription struct {
	Spec        *WorkflowSpec
	Path        string
	Location    string
	ContentHash string
}

// SpecCheck is what `forge spec validate` needs: the path it checked, the problems it found, and
// the content hash of that same spec (empty when there are problems).
type SpecCheck struct {
	Path        string
	Problems    []SpecValidationProblem
	ContentHash string
}
