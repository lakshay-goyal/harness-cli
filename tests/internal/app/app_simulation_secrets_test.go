package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	app "harness_cli/internal/app"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// simulationSecretText is the .env value the simulated workflow wrote into its files.
const simulationSecretText = "plain-looking-value-4711"

// simulationSecretRunID is the simulation of these tests.
const simulationSecretRunID = "run-20261130T090000-a1b2c3"

// errSimulationSecretStop ends a test as soon as the text was seen.
var errSimulationSecretStop = errors.New("seen")

// simulationSecretJudge keeps the materials it was asked to judge.
type simulationSecretJudge struct {
	materials string
}

// Judge keeps the materials and gives no verdict.
func (judge *simulationSecretJudge) Judge(_ context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	judge.materials = string(request.MaterialsJSON)
	return types.JudgeResult{}, errSimulationSecretStop
}

// simulationSecretPrompter keeps the first question it was asked.
type simulationSecretPrompter struct {
	shownText string
}

// Ask keeps the question and stops.
func (prompter *simulationSecretPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.shownText = question.Text + question.Why
	return sharedmodels.Answer{}, errSimulationSecretStop
}

// newSimulationSecretApplication builds the real application over a project whose simulation files hold a .env value.
func newSimulationSecretApplication(t *testing.T, judge types.JudgeAdapter) *app.App {
	t.Helper()

	forgeStore, projectStore := storage.NewMemoryFileStore(), storage.NewMemoryFileStore()
	runFolder := "sim/" + simulationSecretRunID + "/"
	summary := `{"schema_version":1,"run_id":"` + simulationSecretRunID + `","status":"completed","start":"2026-11-30T09:00:00Z","end":"2026-12-07T09:00:00Z","time_zone":"UTC","fires":{"planned":2,"succeeded":1,"failed":1},"failures":[{"fire":2,"reason":"workflow_failed","message":"refused ` + simulationSecretText + `"}]}`
	ledger := `{"schema_version":1,"at":"2026-11-30T09:00:00Z","run_id":"run-20261130T090000-f00001","node_id":"publish","connector":"blog","operation":"post","effects":"write","payload":{"text":"` + simulationSecretText + `"},"idempotency_key":"k1"}` + "\n"
	for path, content := range map[string]string{runFolder + "summary.json": summary, runFolder + "ledger.jsonl": ledger} {
		if err := forgeStore.WriteFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := projectStore.WriteFile(".env", []byte("BLOG_KEY="+simulationSecretText+"\n")); err != nil {
		t.Fatal(err)
	}
	intent := &intakemodels.IntentContract{SchemaVersion: intakemodels.CurrentIntentSchemaVersion, Goal: "post",
		SuccessCriteria: []intakemodels.SuccessCriterion{{ID: "SC1", Text: "good tone", Check: intakemodels.CriterionCheckJudge}}}
	if err := intakerepositories.NewIntentRepository(forgeStore).SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
	state := &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "blog", Phase: sharedmodels.PhaseSimulate,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{sharedmodels.PhaseSimulate: {Status: sharedmodels.PhaseStatusRunning}}}
	if err := sharedrepositories.NewProjectRepository(forgeStore).SaveProjectState(state); err != nil {
		t.Fatal(err)
	}
	config := types.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}
	live, err := app.NewApplication(config, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the live application: %v", err)
	}
	adapters := &types.AgentAdapters{ProcessRunner: live.ProcessRunner, CoreAdapter: live.CoreAdapter, JudgeAdapter: judge,
		LoginService: live.LoginService, CredentialsDirectory: live.CredentialsDirectory}
	application, err := app.NewApplication(config, forgeStore, projectStore, testutil.DiscardLogger(), adapters, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	return application
}

// requireHiddenSimulationSecret checks that text holds the marker and not the .env value.
func requireHiddenSimulationSecret(t *testing.T, name string, text string) {
	t.Helper()

	if strings.Contains(text, simulationSecretText) || !strings.Contains(text, sharedmodels.SecretRedactionMarker) {
		t.Errorf("expected the .env value hidden in %s, got %q", name, text)
	}
}

// Feature 012 slice 3: the holistic judge is a model, so the .env values in the simulation files never reach it.
func TestHolisticJudgeNeverSeesEnvValuesOfTheSimulation(t *testing.T) {
	judge := &simulationSecretJudge{}
	application := newSimulationSecretApplication(t, judge)

	_, _ = application.HolisticJudgeService.JudgeSimulation(context.Background(), simulationSecretRunID)

	requireHiddenSimulationSecret(t, "the judge materials", judge.materials)
}

// Feature 012 slice 3: acceptance shows the samples and saves them as labels, so they hold no .env value either.
func TestAcceptanceSamplesHoldNoEnvValuesOfTheSimulation(t *testing.T) {
	application := newSimulationSecretApplication(t, &simulationSecretJudge{})
	prompter := &simulationSecretPrompter{}

	_, err := application.AcceptanceService.CollectAcceptance(context.Background(), simulationSecretRunID, prompter)

	if !errors.Is(err, errSimulationSecretStop) {
		t.Fatalf("expected the first question to be asked, got %v", err)
	}
	requireHiddenSimulationSecret(t, "the first question", prompter.shownText)
}
