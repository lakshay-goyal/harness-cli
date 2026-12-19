package build_test

import (
	"fmt"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// stageEvidence holds the files of a project that has no product yet: the contract, the research and the design.
type stageEvidence struct {
	store          *storage.MemoryFileStore
	signed         string // the framework of the contract
	compileTargets []string
	buildProblems  []designmodels.SpecValidationProblem
	checkedFor     []string
}

// CheckSpecForFramework answers for the shared build check and records the framework it was asked about.
func (project *stageEvidence) CheckSpecForFramework(framework string, _ *designmodels.WorkflowSpec, _ *intakemodels.IntentContract) ([]designmodels.SpecValidationProblem, error) {
	project.checkedFor = append(project.checkedFor, framework)
	return project.buildProblems, nil
}

// signedTarget is the target of a contract for one framework.
func signedTarget(framework string) *sharedmodels.ProductTarget {
	return &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
}

// newStageEvidence saves a contract and a spec for crewai and registers every compile target.
func newStageEvidence(t *testing.T) *stageEvidence {
	t.Helper()
	project := &stageEvidence{store: storage.NewMemoryFileStore(), signed: "crewai", compileTargets: everyFramework()}
	project.saveIntent(t, signedTarget("crewai"))
	if err := designrepositories.NewSpecRepository(project.store).SaveSpec(designmodels.DefaultSpecPath, testutil.LintLinearSpec()); err != nil {
		t.Fatal(err)
	}
	return project
}

func (project *stageEvidence) saveIntent(t *testing.T, target *sharedmodels.ProductTarget) {
	t.Helper()
	intent := testutil.NewXPostingIntent()
	intent.Target = target
	if err := intakerepositories.NewIntentRepository(project.store).SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
}

// saveResearch saves the three research files; a nil target is a file from before the target existed.
func (project *stageEvidence) saveResearch(t *testing.T, plan *sharedmodels.ProductTarget, reference *sharedmodels.ProductTarget, gaps *sharedmodels.ProductTarget) {
	t.Helper()
	progress := &researchmodels.FacetProgress{SchemaVersion: researchmodels.CurrentFacetProgressSchemaVersion, Target: plan}
	for _, facet := range researchmodels.ResearchFacetNames() {
		progress.Facets = append(progress.Facets, researchmodels.FacetRecord{Facet: facet, Status: researchmodels.FacetStatusAppended})
	}
	repository := researchrepositories.NewResearchRepository(project.store)
	errs := []error{
		researchrepositories.NewFacetProgressRepository(project.store).SaveFacetProgress(progress),
		repository.SaveReference(&researchmodels.ReferenceWorkflow{SchemaVersion: researchmodels.CurrentReferenceWorkflowSchemaVersion, Target: reference}),
		repository.SaveGaps(&researchmodels.GapList{SchemaVersion: researchmodels.CurrentGapListSchemaVersion, Gaps: []researchmodels.Gap{}, Target: gaps}),
	}
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// check collects the evidence of one stage and gives it to the validator.
func (project *stageEvidence) check(t *testing.T, stage string, moment string) error {
	t.Helper()
	source := compiletarget.NewFrameworkEvidenceSource(compiletarget.FrameworkEvidenceDependencies{
		ProjectStore:            project.store,
		SignedFramework:         func() (string, error) { return project.signed, nil },
		SpecHash:                func() (string, error) { return typeScriptTargetTestHash, nil },
		DeploymentRepository:    &fakeDeploymentRepository{},
		IntentRepository:        intakerepositories.NewIntentRepository(project.store),
		SpecRepository:          designrepositories.NewSpecRepository(project.store),
		ResearchRepository:      researchrepositories.NewResearchRepository(project.store),
		FacetProgressRepository: researchrepositories.NewFacetProgressRepository(project.store),
		CompileTargetNames:      func() []string { return project.compileTargets },
		SpecBuildChecker:        func() types.SpecBuildChecker { return project },
	})
	batch := collect(t, source, stage, moment)
	if len(batch.Warnings) != 0 {
		t.Errorf("warnings = %v; %s tolerates no missing evidence", batch.Warnings, stage)
	}
	return intake.CheckFrameworkMatch(signedIntentFor(project.signed), batch.Evidence)
}

// requireErrorNaming fails unless the error has the code and names every word.
func requireErrorNaming(t *testing.T, err error, code string, words ...string) {
	t.Helper()
	if errorCodeOf(err) != code {
		t.Fatalf("err = %v, want %s", err, code)
	}
	for _, word := range words {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("error %q does not name %q", err.Error(), word)
		}
	}
}

// S01-064: the research stage ends only when its plan and its saved result are for the signed framework.
func TestTheResearchEndComparesThePlanAndTheSavedResult(t *testing.T) {
	crewai, python := signedTarget("crewai"), signedTarget("python")
	project := newStageEvidence(t)
	project.saveResearch(t, crewai, crewai, crewai)
	if err := project.check(t, "research", intake.FrameworkCheckEnd); err != nil {
		t.Fatalf("research for the signed framework was refused: %v", err)
	}

	cases := []struct {
		file                   string
		plan, reference, saved *sharedmodels.ProductTarget
	}{
		{"facets.json", python, crewai, crewai},
		{"reference.json", crewai, python, crewai},
		{"gaps.json", crewai, crewai, python},
	}
	for _, testCase := range cases {
		t.Run(testCase.file, func(t *testing.T) {
			project.saveResearch(t, testCase.plan, testCase.reference, testCase.saved)
			requireErrorNaming(t, project.check(t, "research", intake.FrameworkCheckEnd), "framework_mismatch", testCase.file, "python", "crewai")
		})
	}
}

// S01-064: a research file from before the target existed names no framework. It is no silent pass: the stage stops
// and the text says what to do.
func TestResearchFromBeforeTheTargetIsMissingEvidenceThatSaysWhatToDo(t *testing.T) {
	crewai := signedTarget("crewai")
	cases := []struct {
		file                   string
		plan, reference, saved *sharedmodels.ProductTarget
	}{
		{"facets.json", nil, crewai, crewai},
		{"reference.json", crewai, nil, crewai},
		{"gaps.json", crewai, crewai, nil},
	}
	for _, testCase := range cases {
		t.Run(testCase.file, func(t *testing.T) {
			project := newStageEvidence(t)
			project.saveResearch(t, testCase.plan, testCase.reference, testCase.saved)
			requireErrorNaming(t, project.check(t, "research", intake.FrameworkCheckEnd), "framework_not_proven", testCase.file, "start the research again from scratch")
		})
	}
}

// A research stage without a saved result has nothing to show.
func TestTheResearchEndWithoutASavedResultIsNotProven(t *testing.T) {
	requireErrorNaming(t, newStageEvidence(t).check(t, "research", intake.FrameworkCheckEnd), "framework_not_proven", "reference.json", "gaps.json")
}

// A contract from before the target existed is for TypeScript and for its own old research, so that research counts.
func TestOldResearchCountsForAContractWithoutATarget(t *testing.T) {
	project := newStageEvidence(t)
	project.saveIntent(t, nil)
	project.signed = "typescript"
	project.saveResearch(t, nil, nil, nil)

	if err := project.check(t, "research", intake.FrameworkCheckEnd); err != nil {
		t.Errorf("the research of an old contract was refused: %v", err)
	}
}

// S01-065: the design stage ends only when the shared build check finds a version of every step for the framework.
func TestTheDesignEndRefusesAStepTheFrameworkCannotBuild(t *testing.T) {
	project := newStageEvidence(t)
	if err := project.check(t, "design", intake.FrameworkCheckEnd); err != nil {
		t.Fatalf("a design that can be built was refused: %v", err)
	}
	project.buildProblems = []designmodels.SpecValidationProblem{{Path: "nodes[2].kind", Message: "CrewAI has no version of human_gate"}}

	err := project.check(t, "design", intake.FrameworkCheckEnd)

	requireErrorNaming(t, err, "framework_not_proven", "spec.yaml", "nodes[2].kind", "CrewAI has no version of human_gate")
	if fmt.Sprint(project.checkedFor) != "[crewai crewai]" {
		t.Errorf("checked for %v, want the signed framework each time", project.checkedFor)
	}
}

// A warning of the build check is no refusal: the build accepts such a design.
func TestTheDesignEndAcceptsAWarningOfTheBuildCheck(t *testing.T) {
	project := newStageEvidence(t)
	project.buildProblems = []designmodels.SpecValidationProblem{{Path: "name", Message: "an older form", Warning: true}}

	if err := project.check(t, "design", intake.FrameworkCheckEnd); err != nil {
		t.Errorf("a warning stopped the design: %v", err)
	}
}

// S01-066: before the build, the compile target of the signed framework is looked up by its name. A missing one stops
// the stage; TypeScript never takes its place.
func TestTheBuildStartNamesTheCompileTargetAndNeverFallsBackToTypeScript(t *testing.T) {
	project := newStageEvidence(t)
	if err := project.check(t, "build", intake.FrameworkCheckStart); err != nil {
		t.Fatalf("a registered compile target was refused: %v", err)
	}
	project.compileTargets = []string{"langgraph", "n8n", "python", "typescript"}

	err := project.check(t, "build", intake.FrameworkCheckStart)

	requireErrorNaming(t, err, "framework_not_proven", "compile target", "crewai")
	if strings.Contains(err.Error(), "found typescript") {
		t.Errorf("error %q offers typescript instead", err.Error())
	}
}

// The real compile service has a target for every framework a contract can name, under exactly that name.
func TestEveryFrameworkHasACompileTargetOfItsOwnName(t *testing.T) {
	for _, framework := range everyFramework() {
		if name := newFrameworkTarget(t, framework).Name(); name != framework {
			t.Errorf("the target of %s is named %s", framework, name)
		}
	}
}

// D104: a deployment.json from before Forge saved the spec hash is missing proof, not proof of another product: the run
// goes on with a warning.
func TestARunOfADeploymentWithoutASpecHashContinuesWithAWarning(t *testing.T) {
	product := compileFrameworkProduct(t, "python")
	deployed := deployedFrom(product)
	deployed.SpecHash = ""

	batch := collect(t, evidenceSourceFor(product, typeScriptTargetTestHash, deployed), "run", intake.FrameworkCheckStart)

	requireEvidenceNames(t, batch, "python")
	if len(batch.Warnings) != 1 {
		t.Errorf("warnings = %v, want one for the missing hash", batch.Warnings)
	}
}

// m3: a missing required evidence dependency is a not-proven problem, never a silent pass.
func TestMissingEvidenceDependenciesAreNotProof(t *testing.T) {
	store := storage.NewMemoryFileStore()
	source := compiletarget.NewFrameworkEvidenceSource(compiletarget.FrameworkEvidenceDependencies{
		ProjectStore:         store,
		SignedFramework:      func() (string, error) { return "crewai", nil },
		SpecHash:             func() (string, error) { return typeScriptTargetTestHash, nil },
		DeploymentRepository: &fakeDeploymentRepository{},
	})
	for _, testCase := range []struct{ stage, moment string }{
		{"research", intake.FrameworkCheckEnd},
		{"design", intake.FrameworkCheckEnd},
	} {
		t.Run(testCase.stage, func(t *testing.T) {
			batch := collect(t, source, testCase.stage, testCase.moment)
			if len(batch.Evidence) == 0 {
				t.Fatal("no evidence for the missing dependency")
			}
			requireErrorNaming(t, intake.CheckFrameworkMatch(signedIntentFor("crewai"), batch.Evidence), "framework_not_proven", "not wired")
		})
	}
}

// m4: report evidence includes the design build check and the build compile target.
func TestTheReportEvidenceIncludesTheDesignCheckAndTheCompileTarget(t *testing.T) {
	project := newStageEvidence(t)
	target := signedTarget("crewai")
	project.saveResearch(t, target, target, target)
	product := compileFrameworkProduct(t, "crewai")
	source := compiletarget.NewFrameworkEvidenceSource(compiletarget.FrameworkEvidenceDependencies{
		ProjectStore:            product.store,
		SignedFramework:         func() (string, error) { return "crewai", nil },
		SpecHash:                func() (string, error) { return typeScriptTargetTestHash, nil },
		DeploymentRepository:    &fakeDeploymentRepository{},
		IntentRepository:        intakerepositories.NewIntentRepository(project.store),
		SpecRepository:          designrepositories.NewSpecRepository(project.store),
		ResearchRepository:      researchrepositories.NewResearchRepository(project.store),
		FacetProgressRepository: researchrepositories.NewFacetProgressRepository(project.store),
		CompileTargetNames:      func() []string { return project.compileTargets },
		SpecBuildChecker:        func() types.SpecBuildChecker { return project },
	})

	batch := collect(t, source, "report", intake.FrameworkCheckStart)

	requireEvidenceNames(t, batch, "crewai")
	sources := []string{}
	for _, evidence := range batch.Evidence {
		sources = append(sources, evidence.Source)
	}
	joined := strings.Join(sources, "\n")
	for _, want := range []string{"the build check of spec.yaml", "the compile target"} {
		if !strings.Contains(joined, want) {
			t.Errorf("sources = %q, want %q", joined, want)
		}
	}
}
