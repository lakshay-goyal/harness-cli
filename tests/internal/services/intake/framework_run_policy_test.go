package intake_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// oldLiveProject is a deployed typescript project from before the target existed: no target in the contract or spec.
func oldLiveProject(t *testing.T) *intakeTestHarness {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	intent := intakeSignableIntent()
	intent.Assumptions[0].Value = "typescript"
	harness.saveSignedIntent(t, intent)
	saveSpecForTarget(t, harness, nil)
	return harness
}

// F02, D62: an old later login changed config.json; a run of a contract without target compares the contract with the
// deployment only. The stages still ask.
func TestARunOfAContractWithoutATargetIgnoresADifferentConfig(t *testing.T) {
	harness := oldLiveProject(t)
	editFrameworkInConfig(t, harness, "python")
	configBefore := harness.fileBytes(t, "config.json")

	requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("typescript"), "the run check")

	if !bytes.Equal(configBefore, harness.fileBytes(t, "config.json")) {
		t.Error("the run changed config.json")
	}
	if err := newRunCheckService(harness).CheckFrameworkBeforeStage(context.Background(), nil); errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("the stage check: err = %v, want framework_mismatch", err)
	}
	if err := newRunCheckService(harness).CheckFrameworkBeforeRun("python"); errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("deployment for python, contract for typescript: err = %v, want framework_mismatch", err)
	}
}

// F05, D63: a config.json that cannot be read does not stop a run whose contract and deployment agree. The stage does.
func TestARunGoesOnWhenTheConfigCannotBeRead(t *testing.T) {
	harness := deployedN8nProject(t)
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(`{"schema_version":1,"framework":"n8n",}`)), "breaking config.json")

	requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"), "the run check")

	if err := newRunCheckService(harness).CheckFrameworkBeforeStage(context.Background(), nil); err == nil {
		t.Error("the stage check passed with a broken config.json")
	}
	if err := newRunCheckService(harness).CheckFrameworkBeforeRun("crewai"); errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("deployment differs: err = %v, want framework_mismatch", err)
	}
}

// writeFailingConfig is a config service that reads like the real one and cannot save.
type writeFailingConfig struct {
	types.ProjectConfigService
}

func (writeFailingConfig) SetPreferences(map[string]string) error { return testutil.ErrDiskFull }

// F06, D63: a run that cannot write the framework back goes on; a stage stops.
func TestARunGoesOnWhenTheFrameworkCannotBeWrittenBack(t *testing.T) {
	harness := deployedN8nProject(t)
	requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")
	service := intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intentService, IntentRepository: harness.intentRepository,
		EventSink: harness.sink, Config: writeFailingConfig{harness.config}, SpecRepository: designrepositories.NewSpecRepository(harness.memoryStore),
	}, testutil.DiscardLogger(), testutil.FixedClock())

	requireNoError(t, service.CheckFrameworkBeforeRun("n8n"), "the run check")

	if err := service.CheckFrameworkBeforeStage(context.Background(), nil); err == nil {
		t.Error("the stage check passed although the framework could not be written back")
	}
}

// F08: a missing check service is an error in every helper, never "no check".
func TestAMissingFrameworkCheckServiceIsAnError(t *testing.T) {
	if err := intake.CheckFramework(context.Background(), nil, nil); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("CheckFramework: err = %v, want framework_check_missing", err)
	}
	if err := intake.CheckFrameworkAndSpec(context.Background(), nil); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("CheckFrameworkAndSpec: err = %v, want framework_check_missing", err)
	}
	if err := intake.CheckFrameworkBeforeRun(nil, "n8n"); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("CheckFrameworkBeforeRun: err = %v, want framework_check_missing", err)
	}
	if _, err := intake.FrameworkToSign(nil, &intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: "n8n"}}); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("FrameworkToSign: err = %v, want framework_check_missing", err)
	}
}

// D62, D63: the notice for status is empty when config.json agrees or nothing is signed, and says what is wrong otherwise.
func TestTheFrameworkNoticeSaysWhenConfigDisagrees(t *testing.T) {
	harness := oldLiveProject(t)
	notice := func() string { return newRunCheckService(harness).FrameworkNotice() }

	editFrameworkInConfig(t, harness, "typescript")
	if got := notice(); got != "" {
		t.Errorf("agreeing: notice = %q, want none", got)
	}
	requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")
	if got := notice(); got != "" {
		t.Errorf("no framework in config.json: notice = %q, want none", got)
	}
	editFrameworkInConfig(t, harness, "python")
	if got := notice(); !strings.Contains(got, "Framework  typescript") || !strings.Contains(got, "config.json says python") {
		t.Errorf("different: notice = %q", got)
	}
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(`{"schema_version":1,`)), "breaking config.json")
	if got := notice(); !strings.Contains(got, "Framework  typescript") || !strings.Contains(got, "cannot be read") {
		t.Errorf("unreadable: notice = %q", got)
	}
	if got := newRunCheckService(newTestIntakeService(t, intakeTestOptions{withConfig: true})).FrameworkNotice(); got != "" {
		t.Errorf("nothing signed: notice = %q, want none", got)
	}
}

// R03, D75: a target edited by hand in a signed contract is never signed without a question, also when config.json is
// blank. Nothing is signed and intent.yaml stays as the user left it.
func TestSigningRefusesATargetEditedByHand(t *testing.T) {
	for _, configText := range []string{"", `{"schema_version":1,"framework":"typescript","answers":[],"decisions":[]}`} {
		harness := deployedN8nProject(t)
		harness.memoryStore.DeleteFile("config.json") //nolint:errcheck // the file may not matter for the test
		if configText != "" {
			requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(configText)), "writing config.json")
		}
		editIntent(t, harness, func(intent *intakemodels.IntentContract) {
			intent.Target.Framework = "crewai"
			intent.Assumptions[0].Value = "n8n"
		})
		before := harness.fileBytes(t, "intent.yaml")

		_, err := harness.signIntent()

		if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), "crewai") {
			t.Errorf("config %q: err = %v, want framework_mismatch naming the target", configText, err)
		}
		if !bytes.Equal(before, harness.fileBytes(t, "intent.yaml")) {
			t.Errorf("config %q: the refused signing changed intent.yaml", configText)
		}
	}
}
