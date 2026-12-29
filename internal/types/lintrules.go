package types

import (
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// LintInput is everything a rule may look at. The lint service builds it once per run.
type LintInput struct {
	Spec                    *designmodels.WorkflowSpec
	Intent                  *intakemodels.IntentContract // nil when intent.yaml does not exist
	Claims                  []researchmodels.Claim       // empty when claims.jsonl does not exist
	Now                     time.Time
	ProjectedMonthlyCostUSD float64
	CostKnown               bool
	TestIndex               map[string][]string // SC id → test ids; empty before build
}

// MonthlyCostProjector projects a spec's monthly run cost and knows which models have a price. services.CostService
// satisfies it.
type MonthlyCostProjector interface {
	ModelPriceLookup
	ProjectMonthlyCost(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (sharedmodels.CostProjection, error)
}

// Rule is one L0 lint rule. Check must be pure: no I/O, no logging, no panics.
type Rule interface {
	// ID is the rule's id, for example "L0-01".
	ID() string
	// Title is the rule's short name, for example "dag-acyclic-and-reachable".
	Title() string
	// Check returns every problem the rule finds in the input, always in the same order.
	Check(input LintInput) []designmodels.LintFinding
}
