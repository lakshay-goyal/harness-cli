package intake_test

import (
	"bytes"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// newRunCheckService is the framework check of a project with a spec.yaml.
func newRunCheckService(harness *intakeTestHarness) types.FrameworkChangeService {
	return intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intentService, IntentRepository: harness.intentRepository,
		EventSink: harness.sink, Config: harness.config, SpecRepository: designrepositories.NewSpecRepository(harness.memoryStore),
	}, testutil.DiscardLogger(), testutil.FixedClock())
}

// deployedN8nProject is a signed n8n project whose spec.yaml has the signed target.
func deployedN8nProject(t *testing.T) *intakeTestHarness {
	t.Helper()
	harness, _ := signedN8nProject(t)
	saveSpecForTarget(t, harness, harness.savedIntent(t).Target)
	return harness
}

// editIntent changes the saved contract by hand: its signature stays the old one.
func editIntent(t *testing.T, harness *intakeTestHarness, change func(intent *intakemodels.IntentContract)) {
	t.Helper()
	intent := harness.savedIntent(t)
	change(intent)
	harness.saveIntent(t, intent)
}

// D43: a hand edit of a field that is not the framework never stops a live workflow, also in an old project whose
// contract and spec have no target.
func TestARunGoesOnAfterAnEditOfAnotherField(t *testing.T) {
	changeFailurePolicy := func(intent *intakemodels.IntentContract) { intent.FailurePolicy.On = []string{"budget_80pct"} }

	t.Run("contract with a target", func(t *testing.T) {
		harness := deployedN8nProject(t)
		editIntent(t, harness, changeFailurePolicy)

		requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"), "the run check")
	})

	t.Run("old project without any target", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
		intent := intakeSignableIntent()
		intent.Assumptions[0].Value = "python"
		harness.saveSignedIntent(t, intent)
		saveSpecForTarget(t, harness, nil)
		editFrameworkInConfig(t, harness, "python")
		editIntent(t, harness, changeFailurePolicy)

		requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("python"), "the run check")
	})
}

// D43: config.json, the signed contract and the deployment record must name one framework. Each difference stops the
// run with exit 6, also when the contract was edited, and nothing is written.
func TestARunStopsWhenAFrameworkIsDifferent(t *testing.T) {
	testCases := map[string]struct {
		deployedFramework string
		edit              func(t *testing.T, harness *intakeTestHarness)
		wantText          string
	}{
		"config.json": {"n8n", func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			editFrameworkInConfig(t, harness, "crewai")
		}, "crewai"},
		"deployment record":                     {"crewai", func(*testing.T, *intakeTestHarness) {}, "the deployed workflow runs on crewai"},
		"deployment record without a framework": {"", func(*testing.T, *intakeTestHarness) {}, "the deployed workflow runs on typescript"},
		"edited target and config.json": {"n8n", func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			editFrameworkInConfig(t, harness, "crewai")
			editIntent(t, harness, func(intent *intakemodels.IntentContract) { intent.Target.Framework = "crewai" })
		}, "the deployed workflow runs on n8n"},
		"deleted target, every name agrees": {"n8n", func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			editIntent(t, harness, func(intent *intakemodels.IntentContract) { intent.Target = nil })
		}, "names no target"},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			harness := deployedN8nProject(t)
			testCase.edit(t, harness)
			intentBefore := harness.fileBytes(t, "intent.yaml")
			configBefore := harness.fileBytes(t, "config.json")

			err := newRunCheckService(harness).CheckFrameworkBeforeRun(testCase.deployedFramework)

			if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), testCase.wantText) {
				t.Fatalf("err = %v, want framework_mismatch with %q", err, testCase.wantText)
			}
			requireExitCode(t, err, 6)
			if !bytes.Equal(intentBefore, harness.fileBytes(t, "intent.yaml")) || !bytes.Equal(configBefore, harness.fileBytes(t, "config.json")) {
				t.Error("the stopped run changed a file")
			}
		})
	}
}

// D38: a run goes on with the signed framework when config.json names none, and writes it back. An unknown name stops.
func TestARunWithoutAFrameworkInTheConfigWritesItBack(t *testing.T) {
	harness := deployedN8nProject(t)
	requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")

	requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"), "the run check")

	if config := configProjectOf(t, harness); config.Framework != "n8n" {
		t.Errorf("config framework = %q, want n8n written back", config.Framework)
	}
	editFrameworkInConfig(t, harness, "cobol")
	if err := newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"); errorCodeOf(err) != "unknown_framework" {
		t.Errorf("err = %v, want unknown_framework", err)
	}
}

// A project without a signed contract has nothing to compare: the run itself says what is missing.
func TestARunWithoutASignedContractIsNotCompared(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})

	requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"), "the run check")
}

// A spec.yaml whose target is missing or another one is never set back by hand (spec.yaml is not a file a person
// edits): both messages say to run the design again in the chat.
func TestASpecWithoutATargetMustBeDesignedAgain(t *testing.T) {
	harness, _ := signedN8nProject(t)
	saveSpecForTarget(t, harness, nil)

	err := newRunCheckService(harness).CheckSpecTarget()

	if err == nil || !strings.Contains(err.Error(), "run the design again (run_design)") || strings.Contains(err.Error(), "Set the target") {
		t.Errorf("err = %v, want only the advice to run the design again", err)
	}
	saveSpecForTarget(t, harness, &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer})
	err = newRunCheckService(harness).CheckSpecTarget()
	if err == nil || !strings.Contains(err.Error(), "run the design again (run_design)") || strings.Contains(err.Error(), "Set the target") {
		t.Errorf("err = %v, want only the advice to run the design again", err)
	}
}

// Steps that start no phase use one helper: it checks the contract, config.json and the spec; a nil service is an error (F08).
func TestTheStepCheckComparesTheContractAndTheSpec(t *testing.T) {
	harness := deployedN8nProject(t)
	requireNoError(t, intake.CheckFrameworkAndSpec(t.Context(), newRunCheckService(harness)), "the step check")
	if err := intake.CheckFrameworkAndSpec(t.Context(), nil); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("without a service: err = %v, want framework_check_missing", err)
	}

	saveSpecForTarget(t, harness, &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer})
	if err := intake.CheckFrameworkAndSpec(t.Context(), newRunCheckService(harness)); errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("edited spec: err = %v, want framework_mismatch", err)
	}
	saveSpecForTarget(t, harness, harness.savedIntent(t).Target)
	editIntent(t, harness, func(intent *intakemodels.IntentContract) { intent.FailurePolicy.Notify = "slack" })
	if err := intake.CheckFrameworkAndSpec(t.Context(), newRunCheckService(harness)); err == nil {
		t.Error("an edited contract passed; a step that makes something new needs the whole contract unchanged")
	}
}
