package intake

import (
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
)

// The two moments of a stage at which the framework is checked.
const (
	FrameworkCheckStart = "start"
	FrameworkCheckEnd   = "end"
)

// The stages the framework check runs at.
const (
	FrameworkStageSign       = "sign"
	FrameworkStageResearch   = "research"
	FrameworkStageDesign     = "design"
	FrameworkStageBuild      = "build"
	FrameworkStageVerify     = "verify"
	FrameworkStageSimulate   = "simulate"
	FrameworkStageAcceptance = "acceptance"
	FrameworkStageDeploy     = "deploy"
	FrameworkStageRun        = "run"
	FrameworkStageReport     = "report"
)

// Words that say how far a framework was tested.
const (
	FrameworkTested             = "tested"
	FrameworkConvertedNotTested = "converted, not tested"
)

// The places a running product reports its framework from, as an error names them.
const (
	frameworkPrintedSource  = "the name the running product prints"
	frameworkStepsSource    = "framework_steps"
	frameworkNoStepsProblem = "no step of the run used the framework"
)

// FrameworkEvidence is one place that says which framework is in use.
type FrameworkEvidence struct {
	Stage     string // login | research | design | build | verify | simulate | deploy | run | report
	Source    string // "config.json", "spec.yaml", "exports/crewai/forge_workflow.json" ...
	Framework string // "" means: nothing was found
	Reason    string // why it is not proof, for the error text; "" when the names already say it
}

// FrameworkEvidenceBatch is what a stage can show about the framework at one moment.
type FrameworkEvidenceBatch struct {
	Evidence []FrameworkEvidence
	Warnings []string // missing evidence of an older product that is tolerated (D104)
}

// FrameworkEvidenceSource collects the evidence of a stage from the product itself.
type FrameworkEvidenceSource interface {
	CollectFrameworkEvidence(stage string, moment string) (FrameworkEvidenceBatch, error)
}

// FrameworkRunProof is what a running product reports: the framework it prints and how many steps used it.
type FrameworkRunProof struct {
	PrintedFramework string
	FrameworkSteps   int  // 0 or missing: not proven
	AllowZeroSteps   bool // a non-full scenario may rightly run no AI step
}

// FrameworkStages lists every stage the framework check runs at, in pipeline order.
func FrameworkStages() []string {
	return []string{FrameworkStageSign, FrameworkStageResearch, FrameworkStageDesign, FrameworkStageBuild, FrameworkStageVerify,
		FrameworkStageSimulate, FrameworkStageAcceptance, FrameworkStageDeploy, FrameworkStageRun, FrameworkStageReport}
}

// FrameworkStageOfPhase names the stage of a pipeline phase; "" for a phase that has no stage.
func FrameworkStageOfPhase(phase sharedmodels.ProjectPhase) string {
	stageOfPhase := map[sharedmodels.ProjectPhase]string{
		sharedmodels.PhaseIntake:   FrameworkStageSign,
		sharedmodels.PhaseResearch: FrameworkStageResearch,
		sharedmodels.PhaseDesign:   FrameworkStageDesign,
		sharedmodels.PhaseBuild:    FrameworkStageBuild,
		sharedmodels.PhaseVerify:   FrameworkStageVerify,
		sharedmodels.PhaseSimulate: FrameworkStageSimulate,
		sharedmodels.PhaseDeploy:   FrameworkStageDeploy,
		sharedmodels.PhaseMonitor:  FrameworkStageRun,
	}
	return stageOfPhase[phase]
}

// CheckFrameworkMatch returns an error unless every piece of evidence names the framework of the signed intent. It
// reads no file and asks no model, so the same input always gives the same answer.
func CheckFrameworkMatch(intent *intakemodels.IntentContract, evidence []FrameworkEvidence) error {
	// 1. The contract must name a framework Forge knows.
	signedFramework, err := FrameworkOf(intent)
	if err != nil {
		return err
	}
	// 2. No evidence at all is a failure: a stage cannot pass because it forgot to collect some.
	if len(evidence) == 0 {
		return sharederrors.NewErrFrameworkNotProven(nil)
	}
	// 3. Compare the exact names and collect every problem, so one error names them all.
	problems, hasMismatch := findFrameworkProblems(signedFramework, evidence)
	if len(problems) == 0 {
		return nil
	}
	if hasMismatch {
		return sharederrors.NewErrFrameworkEvidenceMismatch(problems)
	}
	return sharederrors.NewErrFrameworkNotProven(problems)
}

// findFrameworkProblems returns every piece of evidence that does not name the signed framework, and whether one of
// them names another framework. Evidence that names nothing is a problem too.
func findFrameworkProblems(signedFramework string, evidence []FrameworkEvidence) ([]sharederrors.FrameworkProblem, bool) {
	problems := []sharederrors.FrameworkProblem{}
	hasMismatch := false
	for _, piece := range evidence {
		if piece.Framework == signedFramework {
			continue
		}
		if piece.Framework != "" {
			hasMismatch = true
		}
		problems = append(problems, sharederrors.FrameworkProblem{
			Stage: piece.Stage, Expected: signedFramework, Found: piece.Framework, Source: piece.Source, Reason: piece.Reason,
		})
	}
	return problems, hasMismatch
}

// CheckFrameworkRunProof refuses a run that printed another framework, or none, or used the framework in no step. The
// runners fill the proof in from slice 17 on.
func CheckFrameworkRunProof(intent *intakemodels.IntentContract, proof FrameworkRunProof) error {
	printed := FrameworkEvidence{Stage: FrameworkStageRun, Source: frameworkPrintedSource, Framework: strings.TrimSpace(proof.PrintedFramework)}
	if err := CheckFrameworkMatch(intent, []FrameworkEvidence{printed}); err != nil {
		return err
	}
	if !frameworkMustBeUsedByAStep(printed.Framework) || proof.FrameworkSteps > 0 || proof.AllowZeroSteps {
		return nil
	}
	return sharederrors.NewErrFrameworkNotProven([]sharederrors.FrameworkProblem{
		{Stage: FrameworkStageRun, Expected: printed.Framework, Source: frameworkStepsSource, Reason: frameworkNoStepsProblem},
	})
}

// frameworkMustBeUsedByAStep reports whether the framework runs the steps itself, so a run without one proves nothing.
func frameworkMustBeUsedByAStep(framework string) bool {
	return shared.IsOneOf(framework, []string{intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph, intakemodels.FrameworkAgentSDK})
}

// FrameworkTestNotes is the note that verify and simulate add to their result: "crewai: converted, not tested". There
// is none for a framework whose own product was tested.
func FrameworkTestNotes(intent *intakemodels.IntentContract) []string {
	framework, err := FrameworkOf(intent)
	if err != nil || FrameworkTestStatus(framework) == FrameworkTested {
		return nil // an unknown framework stops the stage before any result is made
	}
	return []string{framework + ": " + FrameworkTestStatus(framework)}
}

// FrameworkTestStatus says whether verify and simulate really tested the product of a framework. ProductProgramFor
// knows which frameworks are built directly (TypeScript and Python in slice 17); the rest keep today's TypeScript
// test product until slices 18 to 22 build them directly.
func FrameworkTestStatus(framework string) string {
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
	if err == nil && program.Status == shared.TestStatusTested {
		return FrameworkTested
	}
	return FrameworkConvertedNotTested
}
