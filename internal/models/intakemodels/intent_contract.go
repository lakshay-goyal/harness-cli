package intakemodels

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// CurrentIntentSchemaVersion is the version of the intent.yaml file format this Forge reads.
const CurrentIntentSchemaVersion = 1

// AutonomyLevel says how much the deployed workflow may do without asking the user (PRD §14).
type AutonomyLevel string

// The four autonomy levels, from the most careful to the most automatic.
const (
	AutonomyDraftOnly        AutonomyLevel = "L0" // outputs go to a review folder
	AutonomyApproveEach      AutonomyLevel = "L1" // approve every external effect
	AutonomyApproveFirstRuns AutonomyLevel = "L2" // approve the first canary_runs runs, then auto
	AutonomyAutomatic        AutonomyLevel = "L3" // fully automatic with monitors and a kill switch
)

// The kinds of trigger that start a workflow run.
const (
	IntentTriggerSchedule = "schedule"
	IntentTriggerWebhook  = "webhook"
	IntentTriggerPoll     = "poll"
	IntentTriggerManual   = "manual"
)

// The ways a success criterion can be checked.
const (
	CriterionCheckDeterministic  = "deterministic"
	CriterionCheckJudge          = "judge"
	CriterionCheckSimulatedClock = "simulated-clock"
)

// IrreversibleActionsSlot is the assumption slot that records the user's answer about irreversible actions (S25).
const IrreversibleActionsSlot = "irreversible_actions"

// FrameworkSlot is the assumption slot that records which framework or service the workflow is built with.
const FrameworkSlot = "framework"

// PreviousSignedIntentFolder is where a signed contract is kept, inside the forge folder, when a change reopens it:
// intent/previous/<content hash>.yaml.
const PreviousSignedIntentFolder = "intent/previous"

// The frameworks the framework slot offers (the options in intent_slots.yaml). TypeScript is Forge's own runtime,
// which build, verify and simulate always use; every other choice is also exported to exports/<framework>/.
const (
	FrameworkTypeScript = "typescript"
	FrameworkPython     = "python"
	FrameworkN8n        = "n8n"
	FrameworkCrewAI     = "crewai"
	FrameworkLangGraph  = "langgraph"
	FrameworkAgentSDK   = "agent-sdk"
)

// FrameworkOptions lists every framework the framework slot offers, in the order intake and `forge login` show them.
func FrameworkOptions() []string {
	return []string{FrameworkTypeScript, FrameworkPython, FrameworkN8n, FrameworkCrewAI, FrameworkLangGraph, FrameworkAgentSDK}
}

// IntentContract is what Forge saves in .forge/intent.yaml: what the user wants automated and how success is measured.
type IntentContract struct {
	SchemaVersion       int                         `yaml:"schema_version" json:"schema_version"`
	Goal                string                      `yaml:"goal" json:"goal"`
	Target              *sharedmodels.ProductTarget `yaml:"target,omitempty" json:"target,omitempty"` // nil only in an intent signed before the framework was a field
	OwnerTimezone       string                      `yaml:"owner_timezone" json:"owner_timezone"`
	Trigger             IntentTrigger               `yaml:"trigger" json:"trigger"`
	Inputs              []NamedSource               `yaml:"-" json:"inputs,omitempty"`  // written by the repository in one-key form
	Outputs             []NamedSource               `yaml:"-" json:"outputs,omitempty"` // written by the repository in one-key form
	Autonomy            AutonomyLevel               `yaml:"autonomy" json:"autonomy"`
	CanaryRuns          int                         `yaml:"canary_runs,omitempty" json:"canary_runs,omitempty"`
	IrreversibleActions []IrreversibleAction        `yaml:"irreversible_actions,omitempty" json:"irreversible_actions,omitempty"`
	Constraints         []string                    `yaml:"constraints,omitempty" json:"constraints,omitempty"`
	SuccessCriteria     []SuccessCriterion          `yaml:"success_criteria" json:"success_criteria"`
	Budget              IntentBudget                `yaml:"budget" json:"budget"`
	FailurePolicy       FailurePolicy               `yaml:"failure_policy" json:"failure_policy"`
	Assumptions         []Assumption                `yaml:"assumptions,omitempty" json:"assumptions,omitempty"`
	RegulatedDomain     string                      `yaml:"regulated_domain,omitempty" json:"regulated_domain,omitempty"`
	RecipeID            string                      `yaml:"recipe_id,omitempty" json:"recipe_id,omitempty"`
	// DeepResearch is true only when a person's explicit goal says "deep research". Headless runs never set it.
	DeepResearch bool             `yaml:"deep_research,omitempty" json:"deep_research,omitempty"`
	Signature    *IntentSignature `yaml:"signature,omitempty" json:"signature,omitempty"`
}

// IntentTrigger says what starts a run: a schedule (every or cron), a webhook, polling (every) or the user.
type IntentTrigger struct {
	Type  string `yaml:"type" json:"type"`
	Every string `yaml:"every,omitempty" json:"every,omitempty"`
	Cron  string `yaml:"cron,omitempty" json:"cron,omitempty"`
}

// NamedSource is one input or output: a name plus either a text value (a URI or a description) or settings.
type NamedSource struct {
	Name     string         `yaml:"-" json:"name"`
	Value    string         `yaml:"-" json:"value,omitempty"`
	Settings map[string]any `yaml:"-" json:"settings,omitempty"` // values as yaml.v3 decodes them: text, numbers, booleans, lists, mappings
}

// IrreversibleAction is one effect the workflow cannot undo, and whether it moves money.
type IrreversibleAction struct {
	Action    string `yaml:"action" json:"action"`
	Financial bool   `yaml:"financial" json:"financial"`
}

// Criterion origin values: the user's own words or a Forge suggestion.
const (
	CriterionOriginUser  = "user"
	CriterionOriginForge = "forge"
)

// SuccessCriterion is one testable promise: deterministic, judged against a rubric, or checked on a simulated clock.
type SuccessCriterion struct {
	ID       string `yaml:"id" json:"id"`
	Text     string `yaml:"text" json:"text"`
	Check    string `yaml:"check" json:"check"`
	Rubric   string `yaml:"rubric,omitempty" json:"rubric,omitempty"`
	Origin   string `yaml:"origin,omitempty" json:"origin,omitempty"`
	Evidence string `yaml:"evidence,omitempty" json:"evidence,omitempty"`
	// Note is true for a Forge criterion kept as a note by an --answers run; notes never block signing.
	Note bool `yaml:"note,omitempty" json:"note,omitempty"`
}

// IntentBudget is how much the workflow may spend on LLM calls each month.
type IntentBudget struct {
	LLMUSDPerMonth float64 `yaml:"llm_usd_per_month" json:"llm_usd_per_month"`
}

// FailurePolicy says who is told when a run fails, and on which events.
type FailurePolicy struct {
	Notify string   `yaml:"notify" json:"notify"`
	On     []string `yaml:"on" json:"on"`
}

// Assumption is one interview slot's value, and whether Forge assumed it instead of the user answering.
type Assumption struct {
	Slot       string `yaml:"slot" json:"slot"`
	Value      string `yaml:"value" json:"value"`
	Assumed    bool   `yaml:"assumed" json:"assumed"`
	Unresolved bool   `yaml:"unresolved,omitempty" json:"unresolved,omitempty"`
}

// IntentSignature records who approved the contract, when, and the content hash they approved.
type IntentSignature struct {
	SignedBy    string    `yaml:"signed_by" json:"signed_by"`
	SignedAt    time.Time `yaml:"signed_at" json:"signed_at"`
	ContentHash string    `yaml:"content_hash" json:"content_hash"`
}

// IntentDescription is what `forge intent show` needs: the contract, where it lives and its content hash.
type IntentDescription struct {
	Intent           *IntentContract
	Location         string
	ContentHash      string
	SignatureMatches bool // true only when Signature is set and its ContentHash equals ContentHash
}

// IntentCheck is what `forge intent validate` needs from one read of intent.yaml: every problem found,
// and the content hash of that same contract (empty when there are problems).
type IntentCheck struct {
	Problems    []sharedmodels.ValidationProblem
	ContentHash string
}
