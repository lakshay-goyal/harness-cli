package simulate_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/types"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// simulationFakeSecretService returns a fixed environment or error.
type simulationFakeSecretService struct {
	types.SecretEnvFileService
	environment buildmodels.SecretEnvironment
	err         error
}

// SecretEnvironment returns the fixed environment or error.
func (service *simulationFakeSecretService) SecretEnvironment() (buildmodels.SecretEnvironment, error) {
	return service.environment, service.err
}

func TestSimulateGivesTheHarnessTheFilledSecretValues(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	environment := []string{"PATH=/bin", "SMTP_PASSWORD=filled-in"}
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{Variables: environment, SecretValues: []string{"filled-in"}}}

	_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected a simulation, got %v", err)
	}
	if len(fixture.nodeRunner.runRequests) != 1 || !reflect.DeepEqual(fixture.nodeRunner.runRequests[0].Environment, environment) {
		t.Fatalf("expected the harness to get the secret environment, got %+v", fixture.nodeRunner.runRequests)
	}
}

func TestSimulateWithoutSecretServiceUsesForgesOwnEnvironment(t *testing.T) {
	fixture := newSimulationServiceFixture(t)

	_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil || fixture.nodeRunner.runRequests[0].Environment != nil {
		t.Fatalf("expected a nil environment, got %v (err %v)", fixture.nodeRunner.runRequests[0].Environment, err)
	}
}

func TestSimulateStopsBeforeTheHarnessWhenSecretsCannotBeRead(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	readError := errors.New("cannot read .env")
	fixture.secretService = &simulationFakeSecretService{err: readError}

	_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if !errors.Is(err, readError) {
		t.Fatalf("expected the read error, got %v", err)
	}
	if len(fixture.nodeRunner.runRequests) != 0 {
		t.Fatalf("expected no harness run, got %d", len(fixture.nodeRunner.runRequests))
	}
}

func TestSimulateHidesSecretValuesTheHarnessPrinted(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.nodeRunner.exitCode = simulate.HarnessExitAborted
	fixture.nodeRunner.stderr = "401 from smtp: bad password hunter22 for me@example.com\n"
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"SMTP_PASSWORD=hunter22"}, SecretValues: []string{"hunter22", "me@example.com", "ab"},
	}}

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected a judged run, got %v", err)
	}
	saved := fixture.savedRun(t, runID)
	for _, text := range []string{strings.Join(layer.Notes, "\n"), strings.Join(saved.Layer.Notes, "\n")} {
		if strings.Contains(text, "hunter22") || strings.Contains(text, "me@example.com") {
			t.Errorf("expected the secret values hidden, got %q", text)
		}
		if !strings.Contains(text, "[REDACTED]") || !strings.Contains(text, "bad password") {
			t.Errorf("expected the redacted stderr line, got %q", text)
		}
	}
}

// Feature 012 slice 3: the first failed run's text is printed and saved, so .env values in it are hidden too.
func TestSimulateHidesSecretValuesInTheFirstProblem(t *testing.T) {
	fixture := honestFailedFixture(t, func(int) honestFailureCause {
		return honestFailureCause{step: "fetch_news", code: "http_401", text: "bad key hunter22"}
	})
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"NEWS_KEY=hunter22"}, SecretValues: []string{"hunter22"},
	}}

	_, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err == nil || strings.Contains(err.Error(), "hunter22") || !strings.Contains(err.Error(), "http_401: bad key [REDACTED]") {
		t.Errorf("expected the secret value hidden in the error, got %v", err)
	}
}

// honestSecretText is a fake key that is also the value of a filled .env line in the tests below.
const honestSecretText = "sk-live-0123456789abcdef"

// secretsLeakingFixture is a run whose 24 planned runs fail and whose every failure text and ledger text holds the key.
func secretsLeakingFixture(t *testing.T) *simulationServiceFixture {
	t.Helper()

	fixture := honestFailedFixture(t, honestSameCause)
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"NEWS_KEY=" + honestSecretText}, SecretValues: []string{honestSecretText, "quote\"and\\slash"},
	}}
	outputs := fixture.nodeRunner.outputs
	for index := range outputs.summary.Failures {
		failure := &outputs.summary.Failures[index]
		failure.Reason = "bad reason " + honestSecretText
		failure.ErrorCode = "bad key " + honestSecretText
		failure.NodeID = "fetch_" + honestSecretText
		failure.Message = "no answer for " + honestSecretText
		failure.Fault = &verifymodels.SimulationFailureFault{
			Kind: verifymodels.FaultKindKill, Connector: "c_" + honestSecretText, Operation: "o_" + honestSecretText,
			Message: honestSecretText, IdempotencyKey: "k:" + honestSecretText,
		}
	}
	outputs.summary.Error = "0 of 24 runs worked: " + honestSecretText
	entry := simulationNotifyEntry(outputs.summary.Failures[0].FireRunID, "slack")
	// The key starts before the 120 character cut of the preview and ends after it.
	entry.Payload = json.RawMessage(`{"text":"` + strings.Repeat("a", 95) + " " + honestSecretText + `"}`)
	shortEntry := simulationNotifyEntry(outputs.summary.Failures[1].FireRunID, "slack")
	shortEntry.Payload = json.RawMessage(`{"text":"bad key quote\"and\\slash"}`)
	shortEntry.Operation = "send " + honestSecretText
	shortEntry.IdempotencyKey = entry.IdempotencyKey + honestSecretText
	repeatedEntry := shortEntry
	outputs.ledger = []verifymodels.LedgerEntry{entry, shortEntry, repeatedEntry}
	return fixture
}

// Feature 012: a .env value is hidden in every text of a failure, in the timeline and in every assertion, so it reaches
// neither the output, nor the error (state.json and audit.jsonl), nor result.json.
func TestSimulateHidesSecretValuesInEveryFailureAndTimelineText(t *testing.T) {
	fixture := secretsLeakingFixture(t)

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err == nil || run == nil {
		t.Fatalf("expected a failed phase with its run, got %v and %v", run, err)
	}
	savedBytes, readError := fixture.forgeStore.ReadFile("sim/" + run.RunID + "/result.json")
	if readError != nil {
		t.Fatalf("expected a saved run, got %v", readError)
	}
	if len(run.Timeline) != 3 {
		t.Fatalf("expected three timeline lines, got %+v", run.Timeline)
	}
	texts := map[string]string{"the error": err.Error(), "the block reason": strings.Join(fixture.phaseService.blockReasons, " "), "result.json": string(savedBytes)}
	for name, text := range texts {
		for _, secretPart := range []string{"sk-live", "quote"} {
			if strings.Contains(text, secretPart) {
				t.Errorf("%s still holds %q: %s", name, secretPart, text)
			}
		}
		if !strings.Contains(text, sharedmodels.SecretRedactionMarker) {
			t.Errorf("expected the marker in %s, got %s", name, text)
		}
	}
}

// The harness cuts a failure message after 300 characters and a notification text after 500, so a key can end up as its
// first characters only. That start is hidden too.
func TestSimulateHidesTheStartOfASecretValueThatAWorkflowTextWasCutAt(t *testing.T) {
	fixture := honestFailedFixture(t, func(int) honestFailureCause {
		return honestFailureCause{step: "fetch_news", code: "http_401", text: "bad key " + honestSecretText[:9]}
	})
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"NEWS_KEY=" + honestSecretText}, SecretValues: []string{honestSecretText},
	}}
	entry := simulationNotifyEntry(fixture.nodeRunner.outputs.summary.Failures[0].FireRunID, "slack")
	entry.Payload = json.RawMessage(`{"text":"` + strings.Repeat("b", 90) + " " + honestSecretText[:12] + `"}`)
	fixture.nodeRunner.outputs.ledger = []verifymodels.LedgerEntry{entry}

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err == nil || run == nil {
		t.Fatalf("expected a failed phase with its run, got %v and %v", run, err)
	}
	savedBytes, readError := fixture.forgeStore.ReadFile("sim/" + run.RunID + "/result.json")
	if readError != nil {
		t.Fatalf("expected a saved run, got %v", readError)
	}
	texts := map[string]string{"the error": err.Error(), "result.json": string(savedBytes), "the preview": run.Timeline[0].PayloadPreview}
	for name, text := range texts {
		if strings.Contains(text, "sk-live-0") {
			t.Errorf("%s still holds the start of the key: %s", name, text)
		}
	}
	if !strings.Contains(err.Error(), "http_401: bad key [REDACTED]") {
		t.Errorf("expected the start hidden in the error, got %v", err)
	}
}

// Review N01 (D72): names are complete text. A step named like the start of a value keeps its name on the screen, in the
// assertion's NodeID and in the failure the fix loop reads.
func TestSimulateKeepsAStepNameThatLooksLikeTheStartOfASecretValue(t *testing.T) {
	fixture := honestFailedFixture(t, func(int) honestFailureCause {
		return honestFailureCause{step: "read_sheets", code: "http_401", text: "no access"}
	})
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"SHEETS_KEY=read_sheets_key_Ab12"}, SecretValues: []string{"read_sheets_key_Ab12"},
	}}

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err == nil || run == nil || !strings.Contains(err.Error(), "step `read_sheets`") {
		t.Fatalf("expected the step name on screen, got %v", err)
	}
	assertion := simulationFindAssertion(t, run, verifymodels.AssertionRunsSucceed)
	if assertion.NodeID != "read_sheets" {
		t.Errorf("expected the assertion's NodeID read_sheets, got %q", assertion.NodeID)
	}
	if run.Layer.Simulation == nil || len(run.Layer.Simulation.Failures) == 0 || run.Layer.Simulation.Failures[0].NodeID != "read_sheets" {
		t.Errorf("expected the fix loop to find step read_sheets, got %+v", run.Layer.Simulation)
	}
}

// Review P02: a key that is a .env value is hidden whole first and shortened after, so no start of it is left in the
// message of no_duplicate_effects.
func TestSimulateHidesAKeyThatIsAnEnvValueBeforeShorteningIt(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"NEWS_KEY=" + honestSecretText}, SecretValues: []string{honestSecretText},
	}}
	fixture.nodeRunner.outputs.ledger[1].IdempotencyKey = honestSecretText
	fixture.nodeRunner.outputs.ledger[2].IdempotencyKey = honestSecretText

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionNoDuplicateEffects)
	if assertion.Status != sharedmodels.CheckStatusFail || strings.Contains(assertion.Message, "sk-live") || !strings.Contains(assertion.Message, sharedmodels.SecretRedactionMarker) {
		t.Errorf("expected the duplicate key hidden whole, got %s %q", assertion.Status, assertion.Message)
	}
}

// Review P01: the timeline names are complete texts too, so a name like the start of a value stays.
func TestSimulateKeepsTimelineNamesThatLookLikeTheStartOfASecretValue(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"SHEETS_KEY=google-sheets-key-Ab12"}, SecretValues: []string{"google-sheets-key-Ab12"},
	}}
	entry := &fixture.nodeRunner.outputs.ledger[0]
	entry.NodeID, entry.Connector, entry.Operation = "google-sheets", "google-sheets", "google-sheets"

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if run == nil || len(run.Timeline) == 0 {
		t.Fatalf("expected a timeline, got %v (%v)", run, err)
	}
	line := run.Timeline[0]
	for name, value := range map[string]string{"node": line.NodeID, "connector": line.Connector, "operation": line.Operation} {
		if value != "google-sheets" {
			t.Errorf("expected the timeline %s to stay google-sheets, got %q", name, value)
		}
	}
}
