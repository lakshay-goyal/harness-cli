package build_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// designChangingRepair is a spec repair that saves the change after a yes the way the design service does: it runs the
// design phase again, which makes the running build phase out of date.
type designChangingRepair struct {
	phaseService types.PhaseService
	specService  *buildServiceFakeSpecService
	compile      *buildServiceFakeCompileService
	newSpec      func() *designmodels.WorkflowSpec // the design before any change
	applied      int
}

// RepairSpec asks the person, then changes the guard step's rules and finishes the design phase.
func (repair *designChangingRepair) RepairSpec(ctx context.Context, request types.SpecRepairRequest, prompter types.Prompter) (designmodels.SpecRepairOutcome, error) {
	answer, err := prompter.Ask(sharedmodels.Question{ID: "design.repair_spec", Kind: sharedmodels.QuestionKindConfirm, Text: "Save this design change?"})
	if err != nil || answer.Values[0] != sharedmodels.ConfirmAnswerYes {
		return designmodels.SpecRepairOutcome{Suggestion: "change the design?"}, err
	}
	if err := repair.phaseService.StartPhase(sharedmodels.PhaseDesign); err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	repair.applied++
	changed := repair.newSpec()
	for count := 0; count < repair.applied; count++ {
		changed.Nodes[2].Rules = append(changed.Nodes[2].Rules, "a missing subject is allowed")
	}
	repair.specService.spec = changed
	repair.compile.spec = changed
	repair.compile.warnings = nil // the new design gives no warning any more
	gate := sharedmodels.GateRecord{Gate: sharedmodels.GateSpecRepaired, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
	if err := repair.phaseService.RecordGate(gate); err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	return designmodels.SpecRepairOutcome{Applied: true}, repair.phaseService.CompletePhase(sharedmodels.PhaseDesign)
}

// phaseServiceReadyToBuild is the real phase service of a project whose design passed.
func phaseServiceReadyToBuild(t *testing.T) types.PhaseService {
	t.Helper()

	passed := sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPassed, Attempts: 1}
	fileStore := storage.NewMemoryFileStore()
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	err := projectRepository.SaveProjectState(&sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Goal: "post to X", Phase: sharedmodels.PhaseDesign,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseIntake: passed, sharedmodels.PhaseResearch: passed, sharedmodels.PhaseDesign: passed,
		},
		CreatedAt: testutil.FixedTime, UpdatedAt: testutil.FixedTime,
	})
	if err != nil {
		t.Fatalf("could not save the project state: %v", err)
	}
	return shared.NewPhaseService(projectRepository, sharedrepositories.NewAuditRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
}

// designChangeBuild is one build whose guard step fails with a design problem as often as given.
type designChangeBuild struct {
	fixture      *buildServiceFixture
	phaseService types.PhaseService
	repair       *designChangingRepair
	dependencies types.BuildDependencies
}

// newDesignChangeBuild sets up the build of one framework; answer is what the person says to the design change.
func newDesignChangeBuild(t *testing.T, framework string, guardFailures int, answer string) designChangeBuild {
	t.Helper()

	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 20))
	for count := 0; count < guardFailures; count++ {
		fixture.l1Runner.resultsByNode["guard"] = append(fixture.l1Runner.resultsByNode["guard"], slice30GuardFailure("missing_input: subject"))
	}
	fixture.l1Runner.resultsByNode["guard"] = append(fixture.l1Runner.resultsByNode["guard"], verifymodels.NodeResult{ID: "guard", Status: sharedmodels.CheckStatusPass})
	pythonRunner := &directBuildFakePythonRunner{failTestNodeOnce: map[string]int{"guard": guardFailures}, stderr: "missing_input: subject"}

	phaseService := phaseServiceReadyToBuild(t)
	repair := &designChangingRepair{phaseService: phaseService, specService: fixture.specService, compile: fixture.compileService, newSpec: buildServiceXPostingSpec}
	dependencies := directBuildDependencies(fixture, nil, pythonRunner)
	dependencies.PhaseService = phaseService
	dependencies.SpecRepairService = repair
	dependencies.RepairPrompter = &slice30AskingPrompter{answer: answer}
	return designChangeBuild{fixture: fixture, phaseService: phaseService, repair: repair, dependencies: dependencies}
}

// PQ-7: after a yes to a design change the build starts again by itself with the new design and ends passed. Only the
// changed step is written again.
func TestBuildStartsAgainAfterADesignChange(t *testing.T) {
	for _, framework := range []string{"typescript", "agent-sdk", "python"} {
		t.Run(framework, func(t *testing.T) {
			setup := newDesignChangeBuild(t, framework, 1, sharedmodels.ConfirmAnswerYes)
			setup.fixture.compileService.warnings = []string{"a warning of the first try"}

			result, err := directBuildRun(setup.fixture, setup.dependencies)

			if err != nil {
				t.Fatalf("expected the build to start again and pass, got %v", err)
			}
			if len(result.Warnings) != 1 || result.Warnings[0] != "a warning of the first try" {
				t.Errorf("expected the warning of the first try once, got %v", result.Warnings)
			}
			if len(builderCallsFor(setup.fixture, "draft")) != 1 || len(builderCallsFor(setup.fixture, "guard")) != 2 {
				t.Errorf("expected only guard written again, got %v", setup.fixture.coreAdapter.requestNodeIDs)
			}
			state, stateError := setup.phaseService.CurrentState()
			if stateError != nil || state.Phases[sharedmodels.PhaseBuild].Status != sharedmodels.PhaseStatusPassed {
				t.Errorf("expected the build phase passed, got %+v %v", state, stateError)
			}
			if result.Status != buildmodels.BuildStatusBuilt || !result.GateApproved || result.FailedNodeID != "" {
				t.Errorf("expected a built result, got %+v", result)
			}
			if buildServiceNodeRecord(t, result, "draft").Action != buildmodels.NodeBuildReused {
				t.Errorf("expected draft reused, got %+v", buildServiceNodeRecord(t, result, "draft"))
			}
			if result.BuilderRuns != 3 || !buildServiceAlmostEqual(result.CostUSD, 0.42+0.31+0.31) {
				t.Errorf("expected the runs and cost of both tries, got %d runs and %v USD", result.BuilderRuns, result.CostUSD)
			}
		})
	}
}

// PQ-7: a design change that does not help is not repeated without end: the limit of two repairs per step also counts
// the design changes made before the build started again.
func TestDesignChangesCountAgainstTheRepairLimit(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			setup := newDesignChangeBuild(t, framework, 10, sharedmodels.ConfirmAnswerYes)

			_, err := directBuildRun(setup.fixture, setup.dependencies)

			var nodeFailed *builderrors.ErrBuildNodeFailed
			if !errors.As(err, &nodeFailed) || nodeFailed.NodeID != "guard" {
				t.Fatalf("expected the failed step, got %v", err)
			}
			if setup.repair.applied != 2 {
				t.Errorf("expected two design changes at most, got %d", setup.repair.applied)
			}
			state, stateError := setup.phaseService.CurrentState()
			if stateError != nil || state.Phases[sharedmodels.PhaseBuild].Status != sharedmodels.PhaseStatusBlocked {
				t.Errorf("expected the build phase blocked, got %+v %v", state, stateError)
			}
		})
	}
}

// PQ-7: a no stops the build as before.
func TestBuildStopsWhenTheDesignChangeIsRefused(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			setup := newDesignChangeBuild(t, framework, 1, sharedmodels.ConfirmAnswerNo)

			_, err := directBuildRun(setup.fixture, setup.dependencies)

			var nodeFailed *builderrors.ErrBuildNodeFailed
			if !errors.As(err, &nodeFailed) || nodeFailed.Assertion != "spec repair needs your yes" {
				t.Fatalf("expected the build to stop for the missing yes, got %v", err)
			}
			if len(builderCallsFor(setup.fixture, "guard")) != 1 || setup.repair.applied != 0 {
				t.Errorf("expected no new builder call, got %v", setup.fixture.coreAdapter.requestNodeIDs)
			}
		})
	}
}

// fourChecksSpec is the x_posting workflow with three more check steps.
func fourChecksSpec() *designmodels.WorkflowSpec {
	spec := buildServiceXPostingSpec()
	for _, nodeID := range []string{"guard_two", "guard_three", "guard_four"} {
		check := spec.Nodes[2]
		check.ID = nodeID
		spec.Nodes = append(spec.Nodes, check)
		spec.Edges = append(spec.Edges, [2]string{"guard", nodeID})
	}
	return spec
}

// designProblemRunner fails each check with a design problem until the design was changed often enough for it.
type designProblemRunner struct {
	repair        *designChangingRepair
	changesNeeded map[string]int
}

// RunNodeTests fails or passes the one step asked for.
func (runner *designProblemRunner) RunNodeTests(ctx context.Context, nodeIDs []string) (verifymodels.LayerResult, error) {
	nodeResult := verifymodels.NodeResult{ID: nodeIDs[0], Status: sharedmodels.CheckStatusPass}
	if runner.repair.applied < runner.changesNeeded[nodeIDs[0]] {
		nodeResult = slice30GuardFailure("missing_input: subject")
		nodeResult.ID = nodeIDs[0]
	}
	return verifymodels.LayerResult{Status: nodeResult.Status, Nodes: []verifymodels.NodeResult{nodeResult}}, nil
}

// PQ-7: the limit of six repairs holds for the whole build, also when every design change starts the build again.
func TestDesignChangesOfSeveralStepsStopAtSixRepairs(t *testing.T) {
	setup := newDesignChangeBuild(t, "typescript", 0, sharedmodels.ConfirmAnswerYes)
	setup.repair.newSpec = fourChecksSpec
	setup.fixture.specService.spec = fourChecksSpec()
	setup.fixture.compileService.spec = fourChecksSpec()
	for _, nodeID := range []string{"guard_two", "guard_three", "guard_four"} {
		setup.fixture.coreAdapter.kindsByNode[nodeID] = designmodels.NodeKindCheck
	}
	setup.fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 40))
	setup.dependencies.L1RunnerService = &designProblemRunner{repair: setup.repair,
		changesNeeded: map[string]int{"guard": 2, "guard_two": 4, "guard_three": 6, "guard_four": 8}}

	_, err := directBuildRun(setup.fixture, setup.dependencies)

	var nodeFailed *builderrors.ErrBuildNodeFailed
	if !errors.As(err, &nodeFailed) || nodeFailed.NodeID != "guard_four" {
		t.Fatalf("expected the fourth check to stop the build, got %v", err)
	}
	if setup.repair.applied != build.MaxRepairsPerBuild {
		t.Errorf("expected %d design changes at most, got %d", build.MaxRepairsPerBuild, setup.repair.applied)
	}
}
