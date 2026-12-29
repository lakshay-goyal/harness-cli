package verify_test

import (
	"bytes"
	"context"
	"testing"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// bodyMarkPhaseService accepts every phase step of a build.
type bodyMarkPhaseService struct{ types.PhaseService }

// StartPhase accepts the phase.
func (bodyMarkPhaseService) StartPhase(sharedmodels.ProjectPhase) error { return nil }

// RecordGate accepts the gate.
func (bodyMarkPhaseService) RecordGate(sharedmodels.GateRecord) error { return nil }

// CompletePhase accepts the end of the phase.
func (bodyMarkPhaseService) CompletePhase(sharedmodels.ProjectPhase) error { return nil }

// CurrentState returns a minimal state, read for the thinking level.
func (bodyMarkPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo"}, nil
}

// bodyMarkCompileService compiles nothing and names the hash of the whole design, as a real compile does.
type bodyMarkCompileService struct{ types.CompileService }

// Compile returns the hash of the whole design.
func (bodyMarkCompileService) Compile(context.Context, string, string) (buildmodels.CompileResult, error) {
	return buildmodels.CompileResult{SpecHash: fixLoopSpecHash}, nil
}

// bodyMarkTestGenerator writes no tests.
type bodyMarkTestGenerator struct{ types.TestGenerationService }

// GenerateNodeTests writes nothing.
func (bodyMarkTestGenerator) GenerateNodeTests(*designmodels.WorkflowSpec, types.FileStore) ([]string, error) {
	return []string{}, nil
}

// bodyMarkL1Runner passes the tests of every step.
type bodyMarkL1Runner struct{ types.L1RunnerService }

// RunNodeTests passes the one step it is asked for.
func (bodyMarkL1Runner) RunNodeTests(_ context.Context, nodeIDs []string) (verifymodels.LayerResult, error) {
	return verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusPass,
		Nodes:  []verifymodels.NodeResult{{ID: nodeIDs[0], Status: sharedmodels.CheckStatusPass}},
	}, nil
}

// bodyMarkExportService has nothing to export for typescript.
type bodyMarkExportService struct{ types.FrameworkExportService }

// CheckFrameworkCanExport accepts the design.
func (bodyMarkExportService) CheckFrameworkCanExport(*designmodels.WorkflowSpec, *intakemodels.IntentContract) error {
	return nil
}

// ExportFramework exports nothing.
func (bodyMarkExportService) ExportFramework(context.Context, *designmodels.WorkflowSpec, *intakemodels.IntentContract) (buildmodels.FrameworkExport, error) {
	return buildmodels.FrameworkExport{Framework: "typescript"}, nil
}

// bodyMarkNodeRunner passes every run of the whole workflow.
type bodyMarkNodeRunner struct{ types.NodeRunner }

// Run ends with exit code 0.
func (bodyMarkNodeRunner) Run(context.Context, types.NodeRunRequest) (types.NodeRunResult, error) {
	return types.NodeRunResult{}, nil
}

// buildWithFixLoopFakes runs one real build on the files, the design and the builder answers of the fixture.
func buildWithFixLoopFakes(t *testing.T, fixture *fixLoopFixture) buildmodels.BuildResult {
	t.Helper()
	buildService := build.NewBuildService(types.BuildDependencies{
		PhaseService: bodyMarkPhaseService{}, SpecService: fixture.specService, IntentService: fixture.intentService,
		ProfileService: fixture.profileService, CompileService: bodyMarkCompileService{},
		TestGenerationService: bodyMarkTestGenerator{}, L1RunnerService: bodyMarkL1Runner{},
		CoreAdapter: fixture.coreAdapter, EventSink: fixture.eventSink, ProjectFileStore: fixture.projectStore,
		DeploymentRepository: fixture.dependencies().DeploymentRepository, ExportService: bodyMarkExportService{},
		NodeRunner: bodyMarkNodeRunner{},
	}, types.BuildSettings{ProjectDirectory: fixLoopProjectDirectory, RandomSource: bytes.NewReader(fixLoopRandomBytes)},
		testutil.DiscardLogger(), testutil.FixedClock())

	result, err := buildService.Build(fixture.ctx)

	if err != nil {
		t.Fatalf("expected the build to pass, got %v", err)
	}
	return result
}

// PQ-6: a step that verify repaired carries the same mark as a step the build wrote, so the next build reuses the
// repaired code and pays for no builder call.
func TestBuildReusesAStepThatVerifyRepaired(t *testing.T) {
	fixture := newFixLoopFixture(t)
	shapeStep := designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform, Covers: []string{"SC1"}}
	fixture.specService.spec = &designmodels.WorkflowSpec{Version: 1, ID: "one-step", Intent: ".forge/intent.yaml", Nodes: []designmodels.SpecNode{shapeStep}}
	firstBody := "export async function run(input) { return input; }\n"
	repairedBody := "export async function run(input) { return { ok: true }; }\n"
	fixture.queueBuilder(fixLoopAnswer(t, "shape", firstBody, ""), fixLoopAnswer(t, "shape", repairedBody, ""))
	fixture.queueVerify(
		fixLoopNodeFailAnswer(fixLoopFirstReportPath, "shape", designmodels.NodeKindTransform, "out.ok", "false"),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
	)
	buildWithFixLoopFakes(t, fixture)
	if _, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries); err != nil {
		t.Fatalf("expected verify to repair the step, got %v", err)
	}

	secondBuild := buildWithFixLoopFakes(t, fixture)

	if secondBuild.BuilderRuns != 0 || len(fixture.coreAdapter.requests) != 2 {
		t.Errorf("expected no builder call in the second build, got %d runs and %d calls in all", secondBuild.BuilderRuns, len(fixture.coreAdapter.requests))
	}
	if secondBuild.Nodes[0].Action != buildmodels.NodeBuildReused {
		t.Errorf("expected the repaired step reused, got %q", secondBuild.Nodes[0].Action)
	}
	expectedFile := build.BuilderMarkerLine("shape", build.NodeSpecHash(fixture.specService.spec, shapeStep)) + "\n" + repairedBody
	if fixture.projectFile("src/nodes/shape/body.ts") != expectedFile {
		t.Errorf("expected the repaired body with the mark of a build, got %q", fixture.projectFile("src/nodes/shape/body.ts"))
	}
}
