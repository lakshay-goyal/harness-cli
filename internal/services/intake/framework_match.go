package intake

import (
	"log/slog"
	"time"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// STUBS for the red tests of slice 5 (S01 step 2). Every function returns a zero value; the slice replaces them.

// The two moments of a stage at which the framework is checked.
const (
	FrameworkCheckStart = "start"
	FrameworkCheckEnd   = "end"
)

// FrameworkEvidence is one place that says which framework is in use.
type FrameworkEvidence struct {
	Stage     string // login | research | design | build | verify | simulate | deploy | run | report
	Source    string // "config.json", "spec.yaml", "exports/crewai/forge_workflow.json" ...
	Framework string // "" means: nothing was found
}

// CheckFrameworkMatch returns an error unless every piece of evidence names the framework of the signed intent.
func CheckFrameworkMatch(_ *intakemodels.IntentContract, _ []FrameworkEvidence) error { return nil }

// FrameworkStages lists every stage the framework check runs at, in pipeline order.
func FrameworkStages() []string { return nil }

// FrameworkStageOfPhase names the stage of a pipeline phase; "" when the phase is not checked.
func FrameworkStageOfPhase(_ sharedmodels.ProjectPhase) string { return "" }

// FrameworkEvidenceBatch is what a stage can show about the framework at one moment.
type FrameworkEvidenceBatch struct {
	Evidence []FrameworkEvidence
	Warnings []string // missing evidence of an older product that is tolerated (D104)
}

// FrameworkEvidenceSource collects the evidence of a stage from the product itself.
type FrameworkEvidenceSource interface {
	CollectFrameworkEvidence(stage string, moment string) (FrameworkEvidenceBatch, error)
}

// NewFrameworkChangeServiceWithEvidence builds the change service whose guard also compares the evidence source.
func NewFrameworkChangeServiceWithEvidence(dependencies types.IntakeDependencies, logger *slog.Logger,
	currentTime func() time.Time, _ FrameworkEvidenceSource) types.FrameworkChangeService {
	return NewFrameworkChangeService(dependencies, logger, currentTime)
}

// FrameworkRunProof is what a running product reports: the framework it prints and how many steps used it.
type FrameworkRunProof struct {
	PrintedFramework string
	FrameworkSteps   int // 0 or missing: not proven
}

// CheckFrameworkRunProof refuses a run that printed another framework, or none, or used the framework in no step.
func CheckFrameworkRunProof(_ *intakemodels.IntentContract, _ FrameworkRunProof) error { return nil }

// FrameworkChainReport is the chain of Part A: one line per stage, built from saved framework_check events.
type FrameworkChainReport struct {
	Text   string
	IsDone bool
}

// BuildFrameworkChain prints one line per stage; a stage without a saved event shows as missing.
func BuildFrameworkChain(_ string, _ []string, _ []types.FrameworkCheckData) FrameworkChainReport {
	return FrameworkChainReport{}
}

// Words that say how far a framework was tested.
const (
	FrameworkTested             = "tested"
	FrameworkConvertedNotTested = "converted, not tested"
)

// FrameworkTestStatus says whether verify and simulate really tested the product of a framework: only TypeScript
// until slices 17 to 22 build the others directly.
func FrameworkTestStatus(_ string) string { return "" }
