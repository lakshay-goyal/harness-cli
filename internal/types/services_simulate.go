package types

import (
	"context"
	"io"
	"time"

	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
)

// ShadowSide is one version's simulation services.
type ShadowSide struct {
	SimulationService    SimulationService
	SimulationRepository SimulationRepository
}

// ShadowRunRequest asks for one paired simulation.
type ShadowRunRequest struct {
	Baseline        ShadowSide
	Candidate       ShadowSide
	ExpectedNodeIDs []string
}

// ShadowRunService runs the candidate beside the live version and compares their effects.
type ShadowRunService interface {
	RunShadow(ctx context.Context, request ShadowRunRequest) (monitormodels.ShadowComparison, error)
}

// SimulationService runs the L3 simulation: the generated project's harness on a virtual clock, then the
// ledger assertions over what it wrote.
type SimulationService interface {
	// Simulate runs one simulation and returns its L3 layer and run id. It never touches the phase (D01).
	Simulate(ctx context.Context, request requests.SimulateRequest) (verifymodels.LayerResult, string, error)
	// SimulatePhase is `forge simulate`: it starts the simulate phase, simulates and blocks the phase on fail or unknown.
	SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error)
	// FindLatestSimulation returns the newest saved simulation run.
	FindLatestSimulation() (*verifymodels.SimulationRun, error)
}

// ProofService runs the S06 fixed proof scenarios against the built product and builds its proof sheet.
type ProofService interface {
	RunProof(ctx context.Context) (*verifymodels.ProofSheet, error)
}

// ProofDependencies are the services and adapter the proof service calls.
type ProofDependencies struct {
	SpecService               SpecService
	IntentService             IntentService
	NodeRunner                NodeRunner
	ProductEnvironmentChecker ProductEnvironmentChecker
	ProjectFileStore          FileStore          // reads the built n8n product for its proof runner
	N8nContainer              N8nContainerRunner // optional temporary n8n import/test-copy check runner
}

// ProofSettings are the folders and limit of a proof run.
type ProofSettings struct {
	ProjectDirectory string        // absolute FORGE_PROJECT_DIR
	Timeout          time.Duration // <= 0 uses the default proof run timeout
	PythonProgram    string        // overrides the product's own Python when set
}

// SimulationDependencies are the services, repository and adapter the simulation service calls.
type SimulationDependencies struct {
	PhaseService           PhaseService
	SpecService            SpecService
	IntentService          IntentService
	SimulationRepository   SimulationRepository
	NodeRunner             NodeRunner
	SecretEnvFileService   SecretEnvFileService   // feature 006; the harness gets the filled .env values; nil skips
	FrameworkChangeService FrameworkChangeService // required: nil makes every check an error
	EventSink              EventSink              // S07 EventLogService; progress events (feature 012)
	EventRunID             func() string          // run id of progress events; nil skips them
	// ProductEnvironmentChecker says which Python runs a python-family product; nil uses its environment path.
	ProductEnvironmentChecker ProductEnvironmentChecker
	// ProofService runs the S06 proof sheet after the harness run; nil skips the proof sheet.
	ProofService ProofService
	// ProjectFileStore reads the built n8n product for the S02 import/test-copy check; nil makes n8n not checked.
	ProjectFileStore FileStore
	// N8nContainer is the optional pinned temporary n8n container runner used by the S02 check; nil is not checked.
	N8nContainer N8nContainerRunner
	// RunProofRepository saves the proof sheet as runs/<run-id>/proof.json; nil skips saving it there.
	RunProofRepository RunProofRepository
}

// LedgerRule is one recognised clause of a ledger assertion.
type LedgerRule struct {
	Kind   string // one of the LedgerRule* constants
	Count  int
	Hour   int // LedgerRuleByLocalTime only
	Minute int
}

// SimulationWindow is the simulated span and the zone used for day buckets.
type SimulationWindow struct {
	Start, End time.Time
	Location   *time.Location
	// MovedToNextRun is true when the default window held no planned run, so it starts just before the next one (D58).
	MovedToNextRun bool
}

// LedgerRuleOutcome is the result of all rules of one assertion over its entries.
type LedgerRuleOutcome struct {
	Status   sharedmodels.CheckStatus
	Observed string // "max 3 per weekday", "15 on weekdays", "0 on weekends", "latest 18:00"
	Message  string // first violation: "Sat 05 Dec has 1 entry (expected 0)"
}

// SimulationSettings are the folders, limits and random source of a simulation.
type SimulationSettings struct {
	ProjectDirectory string        // absolute FORGE_PROJECT_DIR
	StateDirectory   string        // absolute FORGE_DIR; must be <ProjectDirectory>/.forge
	HarnessTimeout   time.Duration // ≤ 0 → DefaultSimulationHarnessTimeout
	RandomSource     io.Reader     // crypto/rand.Reader in wiring; a fixed reader in tests
	NodeCommand      string        // FORGE_NODE_COMMAND, used only in node error messages; blank → "node"
	// PythonProgram overrides the Python product's program; "" uses the product's environment.
	PythonProgram string
	// FallbackPythonProgram is used when the product has no ready own environment, such as a shadow baseline
	// workspace; "" uses no fallback.
	FallbackPythonProgram string
}

// N8nImageService offers, once per call, to download the pinned n8n image that verify and simulate check an n8n
// workflow in, when it is missing and a person can answer.
type N8nImageService interface {
	OfferImageDownload(ctx context.Context, prompter Prompter) error
}
