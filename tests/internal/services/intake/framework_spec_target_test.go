package intake_test

import (
	"bytes"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// newSpecCheckingPhaseService is the checked phase service of a project with a spec.yaml.
func newSpecCheckingPhaseService(harness *intakeTestHarness) types.PhaseService {
	changeService := intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intentService, IntentRepository: harness.intentRepository,
		EventSink: harness.sink, Config: harness.config, SpecRepository: designrepositories.NewSpecRepository(harness.memoryStore),
	}, testutil.DiscardLogger(), testutil.FixedClock())
	return intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService)
}

// saveSpecForTarget writes a spec.yaml that names the target.
func saveSpecForTarget(t *testing.T, harness *intakeTestHarness, target *sharedmodels.ProductTarget) {
	t.Helper()
	spec := testutil.LintLinearSpec()
	spec.Target = target
	requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec(designmodels.DefaultSpecPath, spec), "saving spec.yaml")
}

// m7: a spec whose target is not the signed one stops every stage that works from the spec, and the message names it.
func TestAStageAfterDesignRefusesASpecForAnotherTarget(t *testing.T) {
	targets := map[string]*sharedmodels.ProductTarget{
		"another framework": {Framework: "crewai", Hosting: sharedmodels.HostingThisComputer},
		"another place":     {Framework: "n8n", Hosting: sharedmodels.HostingN8nCloud},
		"no target":         nil,
	}
	stages := []sharedmodels.ProjectPhase{sharedmodels.PhaseBuild, sharedmodels.PhaseVerify, sharedmodels.PhaseSimulate, sharedmodels.PhaseDeploy}
	for name, target := range targets {
		for _, stage := range stages {
			t.Run(name+" "+string(stage), func(t *testing.T) {
				harness, _ := signedN8nProject(t)
				saveSpecForTarget(t, harness, target)
				stateBefore := harness.fileBytes(t, "state.json")

				err := newSpecCheckingPhaseService(harness).StartPhase(stage)

				if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), ".forge/spec.yaml") {
					t.Fatalf("err = %v, want framework_mismatch naming .forge/spec.yaml", err)
				}
				requireExitCode(t, err, 6)
				if !bytes.Equal(stateBefore, harness.fileBytes(t, "state.json")) {
					t.Error("state.json changed")
				}
			})
		}
	}
}

// Research and design run before the new spec exists, so an old spec.yaml never stops them.
func TestResearchAndDesignIgnoreTheOldSpec(t *testing.T) {
	harness, _ := signedN8nProject(t)
	saveSpecForTarget(t, harness, &sharedmodels.ProductTarget{Framework: "crewai"})

	err := newSpecCheckingPhaseService(harness).StartPhase(sharedmodels.PhaseResearch)

	requireNoError(t, err, "starting research")
}

// The spec check says nothing about a spec for the signed target, an old project without any target, a missing spec
// and a broken one: the stage itself reports the last two.
func TestTheSpecTargetCheckPasses(t *testing.T) {
	signedTarget := &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	testCases := map[string]func(t *testing.T) *intakeTestHarness{
		"the signed target": func(t *testing.T) *intakeTestHarness {
			t.Helper()
			harness, _ := signedN8nProject(t)
			saveSpecForTarget(t, harness, signedTarget)
			return harness
		},
		// D96: after a Forge update the pin may have moved between design and signing; only the framework and the place count.
		"another version": func(t *testing.T) *intakeTestHarness {
			t.Helper()
			harness, _ := signedN8nProject(t)
			saveSpecForTarget(t, harness, &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted, Version: "9.9.9"})
			return harness
		},
		"an old project": func(t *testing.T) *intakeTestHarness {
			t.Helper()
			harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
			intent := intakeSignableIntent()
			intent.Assumptions = nil
			harness.saveSignedIntent(t, intent)
			saveSpecForTarget(t, harness, nil)
			return harness
		},
		"no spec": func(t *testing.T) *intakeTestHarness {
			t.Helper()
			harness, _ := signedN8nProject(t)
			return harness
		},
		"a broken spec": func(t *testing.T) *intakeTestHarness {
			t.Helper()
			harness, _ := signedN8nProject(t)
			requireNoError(t, harness.memoryStore.WriteFile(designmodels.DefaultSpecPath, []byte(": not yaml [")), "breaking spec.yaml")
			return harness
		},
	}
	for name, arrange := range testCases {
		t.Run(name, func(t *testing.T) {
			harness := arrange(t)
			changeService := intake.NewFrameworkChangeService(types.IntakeDependencies{
				IntentService: harness.intentService, SpecRepository: designrepositories.NewSpecRepository(harness.memoryStore),
			}, testutil.DiscardLogger(), testutil.FixedClock())

			requireNoError(t, changeService.CheckSpecTarget(), "CheckSpecTarget")
		})
	}
}
