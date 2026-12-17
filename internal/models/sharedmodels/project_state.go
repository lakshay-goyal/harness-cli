package sharedmodels

import "time"

// CurrentProjectStateSchemaVersion is the version of the state.json file format.
// Bump it (and add a migration) whenever the shape of ProjectState changes.
const CurrentProjectStateSchemaVersion = 3

// ProjectPhase is the step of the Forge pipeline a project is in.
type ProjectPhase string

// The phases of the Forge pipeline, in order (see docs/reference/architecture.html §08).
const (
	PhaseIntake   ProjectPhase = "intake"
	PhaseResearch ProjectPhase = "research"
	PhaseDesign   ProjectPhase = "design"
	PhaseBuild    ProjectPhase = "build"
	PhaseVerify   ProjectPhase = "verify"
	PhaseSimulate ProjectPhase = "simulate"
	PhaseDeploy   ProjectPhase = "deploy"
	PhaseMonitor  ProjectPhase = "monitor" // new in schema version 2
)

// PhaseStatus is where one phase stands.
type PhaseStatus string

// The statuses a phase can have.
const (
	PhaseStatusPending PhaseStatus = "pending"
	PhaseStatusRunning PhaseStatus = "running"
	PhaseStatusPassed  PhaseStatus = "passed"
	PhaseStatusBlocked PhaseStatus = "blocked"
	PhaseStatusStale   PhaseStatus = "stale"
)

// GateName names the check that must be approved before a phase can pass.
type GateName string

// The gates of the pipeline, one per phase except monitor.
const (
	GateIntentSigned       GateName = "intent_signed"
	GateGapsAcknowledged   GateName = "gaps_acknowledged"
	GateVariantPicked      GateName = "variant_picked"
	GateBuildCompiled      GateName = "build_compiled"
	GateVerifyThresholds   GateName = "verify_thresholds"
	GateSimulationAccepted GateName = "simulation_accepted"
	GateCanarySLO          GateName = "canary_slo"
	// GateSpecRepaired records a design change made by the chat repair_spec tool or after a hand edit.
	GateSpecRepaired GateName = "spec_repaired"
	// GateReviewBlockOverride records a user who chose to continue despite a remaining reviewer block.
	GateReviewBlockOverride GateName = "review_block_override"
)

// The decisions a gate can get, and who can make them.
const (
	GateDecisionApproved = "approved"
	GateDecisionRejected = "rejected"
	GateDeciderUser      = "user"
	GateDeciderVerifier  = "verifier"
)

// PhaseGate pairs a phase with the gate that must be approved before the phase can pass.
// Gate is "" for a phase without a gate (monitor).
type PhaseGate struct {
	Phase ProjectPhase
	Gate  GateName
}

// PipelinePhases lists every phase in pipeline order with its gate.
// It is a function, not a variable, so no caller can change the shared table.
func PipelinePhases() []PhaseGate {
	return []PhaseGate{
		{Phase: PhaseIntake, Gate: GateIntentSigned},
		{Phase: PhaseResearch, Gate: GateGapsAcknowledged},
		{Phase: PhaseDesign, Gate: GateVariantPicked},
		{Phase: PhaseBuild, Gate: GateBuildCompiled},
		{Phase: PhaseVerify, Gate: GateVerifyThresholds},
		{Phase: PhaseSimulate, Gate: GateSimulationAccepted},
		{Phase: PhaseDeploy, Gate: GateCanarySLO},
		{Phase: PhaseMonitor, Gate: ""},
	}
}

// ProjectState is what Forge saves in .forge/state.json.
type ProjectState struct {
	SchemaVersion int                          `json:"schema_version"`
	Name          string                       `json:"name"`
	Goal          string                       `json:"goal"`
	Phase         ProjectPhase                 `json:"phase"` // the phase started most recently (intake for a new project)
	Phases        map[ProjectPhase]PhaseRecord `json:"phases"`
	Gates         []GateRecord                 `json:"gates"` // every decision ever recorded, oldest first
	BuildCostUSD  float64                      `json:"build_cost_usd"`
	// LegacyBuildCostUSD is the build cost an older Forge recorded from the Agent SDK's own figure, which is wrong
	// for models that are not Claude. It is shown on its own line and never added to BuildCostUSD (schema version 3).
	LegacyBuildCostUSD float64 `json:"legacy_build_cost_usd"`
	// UnknownCostTokens are the tokens of runs whose price is unknown, so they are not in BuildCostUSD.
	UnknownCostTokens int `json:"unknown_cost_tokens"`
	// UnknownCostRuns counts the runs whose cost is unknown, also those without a counted token. A pipeline phase
	// compares it before and after the phase. Absent in a state saved by an older Forge (0).
	UnknownCostRuns int `json:"unknown_cost_runs,omitempty"`
	// CodexCalls and CodexTokens count the calls of the Codex judge. They have no price, so they are in no cost and
	// do not make the build cost unknown. Absent in a state saved by an older Forge (0).
	CodexCalls  int `json:"codex_calls,omitempty"`
	CodexTokens int `json:"codex_tokens,omitempty"`
	CostQuality
	// Difficulty is the request's number from 1 to 5 and why Forge chose it. Absent in a state saved before the number existed (uses 3).
	Difficulty *ComplexityScore `json:"difficulty,omitempty"`
	// ThinkingFallbacks remembers the lowest thinking level a model accepted when it refused off, per model id.
	ThinkingFallbacks map[string]string `json:"thinking_fallbacks,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
}

// PhaseRecord is the status of one phase.
type PhaseRecord struct {
	Status        PhaseStatus `json:"status"`
	Attempts      int         `json:"attempts"`              // how many times StartPhase ran for it
	StartedAt     *time.Time  `json:"started_at,omitempty"`  // start of the current run
	ResumedAt     *time.Time  `json:"resumed_at,omitempty"`  // last resume of a running phase
	FinishedAt    *time.Time  `json:"finished_at,omitempty"` // when it passed or was blocked
	BlockedReason string      `json:"blocked_reason,omitempty"`
}

// GateRecord is one gate decision.
type GateRecord struct {
	Gate      GateName  `json:"gate"`
	Decision  string    `json:"decision"`   // approved | rejected
	DecidedBy string    `json:"decided_by"` // user | verifier
	DecidedAt time.Time `json:"decided_at"`
	Note      string    `json:"note,omitempty"`
}

// ComplexityScore is the request's difficulty number from 1 to 5, the points counted by Go and the reasons shown to the user.
type ComplexityScore struct {
	Number  int                `json:"number"`
	Points  int                `json:"points"`
	Reasons []ComplexityReason `json:"reasons"`
	SetBy   string             `json:"set_by"` // forge or user
}

// ComplexityReason is one counted fact behind the difficulty number.
type ComplexityReason struct {
	Fact   string `json:"fact"`
	Value  string `json:"value"`
	Points int    `json:"points"`
	Quote  string `json:"quote,omitempty"`
}

// The two values of ComplexityScore.SetBy.
const (
	ComplexitySetByForge = "forge"
	ComplexitySetByUser  = "user"
)
