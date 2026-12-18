package app_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// 012 slice 8, round 2: the wired lint of an update workspace checks a proposal before its build. The copied state
// still says "build and verify passed", but the old test files say nothing about a changed design, so the lint must
// not ask for tests of it; it must still report what the build refuses.
func TestTheUpdateWorkspaceLintsAProposalWithoutTheOldTests(t *testing.T) {
	live, _ := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, testutil.DiscardLogger())
	candidateForgeDirectory, _ := prepareCandidateFolders(t, live)
	candidateForgeStore := storage.NewLocalFileStore(candidateForgeDirectory)
	buildCheckSaveIntent(t, candidateForgeStore, intakemodels.FrameworkTypeScript)
	updateLintSaveBuiltState(t, candidateForgeDirectory)
	workspace := monitormodels.UpdateWorkspace{Name: "candidate", ForgeDirectory: forgeIndexCandidateForgePath, ProjectDirectory: forgeIndexCandidateProject}
	services, err := live.CandidateServicesFactory.OpenWorkspace(workspace, testutil.FixedClock())
	if err != nil || services.SpecLintService == nil {
		t.Fatalf("expected a workspace with a lint service, got %v", err)
	}

	for onFail, isRefused := range map[string]bool{"stop": false, "tell the owner": true} {
		spec := buildCheckSpec(t, testutil.SpecTestdata(t, "x_posting_valid.yaml"))
		spec.Nodes[1].OnFail = onFail
		buildCheckSaveSpec(t, candidateForgeStore, spec)

		report, _ := services.SpecLintService.LintSpec(designmodels.DefaultSpecPath) // a failed lint is an expected answer here

		foundRuleIDs := map[string]bool{}
		for _, finding := range report.Findings {
			foundRuleIDs[finding.RuleID] = true
		}
		if foundRuleIDs["L0-07"] {
			t.Errorf("on_fail %q: the old tests must not be asked about a proposal, got %+v", onFail, report.Findings)
		}
		if foundRuleIDs["L0-17"] != isRefused {
			t.Errorf("on_fail %q: expected refused=%t, got %+v", onFail, isRefused, report.Findings)
		}
	}
}

// updateLintSaveBuiltState marks build and verify as passed in the state of the workspace, like a deployed workflow.
func updateLintSaveBuiltState(t *testing.T, forgeDirectory string) {
	t.Helper()

	projectRepository := sharedrepositories.NewProjectRepository(storage.NewLocalFileStore(forgeDirectory))
	state, err := projectRepository.FindProjectState()
	if err != nil {
		t.Fatalf("could not read the state: %v", err)
	}
	for _, phaseName := range []sharedmodels.ProjectPhase{sharedmodels.PhaseBuild, sharedmodels.PhaseVerify} {
		phase := state.Phases[phaseName]
		phase.Status = sharedmodels.PhaseStatusPassed
		state.Phases[phaseName] = phase
	}
	state.Gates = append(state.Gates, sharedmodels.GateRecord{Gate: sharedmodels.GateBuildCompiled, Decision: sharedmodels.GateDecisionApproved, DecidedBy: "forge"})
	if err := projectRepository.SaveProjectState(state); err != nil {
		t.Fatalf("could not save the state: %v", err)
	}
}
