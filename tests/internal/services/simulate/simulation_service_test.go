package simulate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf8"

	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// simulationDefaultRequest is the request `forge simulate` sends with no flags.
func simulationDefaultRequest() requests.SimulateRequest {
	return requests.SimulateRequest{Window: "7d", Seed: 1}
}

// simulationErrorCodeOf returns the machine-readable code of the outermost typed error, or "".
func simulationErrorCodeOf(err error) string {
	var errorCoder types.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return ""
}

// simulationNoteWithPrefix returns the first layer note that starts with prefix, or "".
func simulationNoteWithPrefix(notes []string, prefix string) string {
	for _, note := range notes {
		if strings.HasPrefix(note, prefix) {
			return note
		}
	}
	return ""
}

// simulationExpectedArguments are the §4.5 harness arguments for the fixture's default run.
func simulationExpectedArguments() []string {
	return []string{
		"src/main.ts", "--simulate", "--window", "7d", "--start", "2026-11-28T09:00:00Z",
		"--run-id", simulationTestRunID, "--seed", "1", "--project", simulationTestProjectDirectory,
	}
}

// simulationExpectedPlanPath is the absolute --faults path of the fixture's run.
const simulationExpectedPlanPath = simulationTestStateDirectory + "/sim/fault-plans/" + simulationTestRunID + ".json"

// T10 (R04, R07, R09, R10, R22, R25, R26, R27, R28; E34): the PRD §12 check. The x-posting week passes with 15
// external writes and none on weekends, SC1 and SC2 pass, SC3 (judge) is not an L3 criterion, node gets exactly the
// §4.5 arguments, the timeline starts on Mon 30 Nov 09:00, and result.json and latest.json are saved.
func TestSimulateXPostingWeekForecastsFifteenWeekdayPostsAndNoWeekendPosts(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	simulationService := fixture.build()

	layer, runID, err := simulationService.Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if runID != simulationTestRunID {
		t.Errorf("expected run id %s, got %s", simulationTestRunID, runID)
	}
	if layer.Status != sharedmodels.CheckStatusPass {
		t.Fatalf("expected the layer to pass, got %s (notes %v)", layer.Status, layer.Notes)
	}
	simulationExpectXPostingMetrics(t, layer)
	simulationExpectXPostingCriteria(t, layer)
	simulationExpectXPostingHarnessRequest(t, fixture)
	simulationExpectXPostingSavedRun(t, fixture)
	if !reflect.DeepEqual(fixture.specService.getSpecPaths, []string{""}) {
		t.Errorf("expected GetSpec(\"\") once, got %v", fixture.specService.getSpecPaths)
	}
	if len(fixture.phaseService.startedPhases) != 0 || len(fixture.phaseService.blockedPhases) != 0 {
		t.Errorf("expected Simulate never to touch the phase (D01)")
	}
	logText := fixture.logOutput.String()
	if !strings.Contains(logText, `"level":"INFO"`) || !strings.Contains(logText, simulationTestRunID) || !strings.Contains(logText, "pass") {
		t.Errorf("expected one info line with the run id and status, got %s", logText)
	}
}

// simulationExpectXPostingMetrics checks the §4.6 metrics of the passing x-posting week.
func simulationExpectXPostingMetrics(t *testing.T, layer verifymodels.LayerResult) {
	t.Helper()

	if layer.Simulation == nil {
		t.Fatalf("expected a simulation result in the layer")
	}
	if layer.Simulation.RunID != simulationTestRunID || layer.Simulation.Window != "7d" {
		t.Errorf("expected run id and window 7d, got %q and %q", layer.Simulation.RunID, layer.Simulation.Window)
	}
	expectedMetrics := map[string]string{
		"entries": "15", "external_writes": "15", "weekend_entries": "0", "duplicate_keys": "0",
		"entries_without_key": "0", "fires_planned": "15", "fires_succeeded": "15", "fires_failed": "0",
		"failures_notified": "0/0", "restarts": "0", "faults_injected": "",
	}
	for key, expectedValue := range expectedMetrics {
		value, found := layer.Simulation.Ledger[key]
		if !found || value != expectedValue {
			t.Errorf("expected metric %s = %q, got %q (present %v)", key, expectedValue, value, found)
		}
	}
	if len(layer.Simulation.Failures) != 0 {
		t.Errorf("expected no failures, got %+v", layer.Simulation.Failures)
	}
	if len(layer.Notes) == 0 || !strings.HasPrefix(layer.Notes[0], "zone Europe/London · seed 1 · faults off") {
		t.Errorf("expected the first note to name zone, seed and faults, got %v", layer.Notes)
	}
}

// simulationExpectXPostingCriteria checks SC1 and SC2 pass and SC3 (a judge criterion) is absent.
func simulationExpectXPostingCriteria(t *testing.T, layer verifymodels.LayerResult) {
	t.Helper()

	for _, criterionID := range []string{"SC1", "SC2"} {
		criterion, found := simulationFindCriterion(layer, criterionID)
		if !found || criterion.Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected %s to pass, got %+v (found %v)", criterionID, criterion, found)
		}
	}
	if _, found := simulationFindCriterion(layer, "SC3"); found {
		t.Errorf("expected SC3 (judge) not to be an L3 criterion")
	}
}

// simulationExpectXPostingHarnessRequest checks the one node run: folder, timeout, environment and §4.5 arguments.
func simulationExpectXPostingHarnessRequest(t *testing.T, fixture *simulationServiceFixture) {
	t.Helper()

	if len(fixture.nodeRunner.runRequests) != 1 {
		t.Fatalf("expected one harness run, got %d", len(fixture.nodeRunner.runRequests))
	}
	runRequest := fixture.nodeRunner.runRequests[0]
	if runRequest.Directory != simulationTestProjectDirectory {
		t.Errorf("expected the project directory, got %q", runRequest.Directory)
	}
	if runRequest.Timeout != 10*time.Minute || simulate.DefaultSimulationHarnessTimeout != 10*time.Minute {
		t.Errorf("expected the 10 minute default timeout, got %v", runRequest.Timeout)
	}
	if runRequest.Environment != nil {
		t.Errorf("expected the runner's default environment, got %v", runRequest.Environment)
	}
	if !reflect.DeepEqual(runRequest.Arguments, simulationExpectedArguments()) {
		t.Errorf("expected arguments %q, got %q", simulationExpectedArguments(), runRequest.Arguments)
	}
}

// simulationExpectXPostingSavedRun checks result.json, latest.json, the assertions and the timeline.
func simulationExpectXPostingSavedRun(t *testing.T, fixture *simulationServiceFixture) {
	t.Helper()

	run := fixture.savedRun(t, simulationTestRunID)
	if run.SchemaVersion != 1 || run.Window != "7d" || run.TimeZone != "Europe/London" || run.Seed != 1 || run.Faults {
		t.Errorf("unexpected saved run header %+v", run)
	}
	if !run.Start.Equal(testutil.FixedTime) || !run.End.Equal(testutil.FixedTime.Add(7*24*time.Hour)) || !run.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected start, end and creation from the fixed clock, got %v %v %v", run.Start, run.End, run.CreatedAt)
	}
	if run.HarnessExitCode != 0 || run.Layer.Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected exit 0 and a passing layer, got %d and %s", run.HarnessExitCode, run.Layer.Status)
	}
	expectedObserved := map[string]string{
		verifymodels.AssertionNoDuplicateEffects: "0 duplicate keys",
		verifymodels.AssertionNoLostItems:        "15/15 fires finished",
		verifymodels.AssertionFailuresNotified:   "0/0",
		"SC1":                                    "max 3 per weekday",
		"SC2":                                    "15 on weekdays; 0 on weekends",
	}
	for assertionID, observed := range expectedObserved {
		assertion := simulationFindAssertion(t, run, assertionID)
		if assertion.Status != sharedmodels.CheckStatusPass || assertion.Observed != observed {
			t.Errorf("expected %s pass with %q, got %s with %q", assertionID, observed, assertion.Status, assertion.Observed)
		}
	}
	if len(run.Timeline) != 15 {
		t.Fatalf("expected 15 timeline entries, got %d", len(run.Timeline))
	}
	firstEntry := run.Timeline[0]
	if firstEntry.LocalTime != "Mon 30 Nov 09:00" || firstEntry.NodeID != "publish" || firstEntry.Connector != "x" ||
		firstEntry.Operation != "posts.create" || firstEntry.PayloadPreview != `{"text":"Post number 1"}` {
		t.Errorf("unexpected first timeline entry %+v", firstEntry)
	}
	latestRun, err := simulaterepositories.NewSimulationOutputReader(fixture.forgeStore).FindLatestRun()
	if err != nil || latestRun.RunID != simulationTestRunID {
		t.Errorf("expected latest.json to point at the run, got %v", err)
	}
}

// T11 (R08, R10, E32; finder E10): the run id comes from the fixed clock and the bytes 0a 1b 2c, the start is the
// clock in UTC, and the same request, clock and bytes twice give the same run id, plan bytes and arguments, the
// second run overwriting the first plan file.
func TestSimulateMakesRunIDFromClockAndRandomSource(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	request := requests.SimulateRequest{Window: "7d", Faults: true, Seed: 1}

	_, firstRunID, firstError := fixture.build().Simulate(context.Background(), request)
	firstPlan, firstPlanError := fixture.forgeStore.ReadFile("sim/fault-plans/" + simulationTestRunID + ".json")
	fixture.settings.RandomSource = bytes.NewReader(simulationTestRandomBytes)
	_, secondRunID, secondError := fixture.build().Simulate(context.Background(), request)
	secondPlan, secondPlanError := fixture.forgeStore.ReadFile("sim/fault-plans/" + simulationTestRunID + ".json")

	if firstError != nil || secondError != nil || firstPlanError != nil || secondPlanError != nil {
		t.Fatalf("expected no errors, got %v %v %v %v", firstError, secondError, firstPlanError, secondPlanError)
	}
	if firstRunID != simulationTestRunID || secondRunID != simulationTestRunID {
		t.Errorf("expected %s twice, got %s and %s", simulationTestRunID, firstRunID, secondRunID)
	}
	if !bytes.Equal(firstPlan, secondPlan) {
		t.Errorf("expected the same plan bytes, got\n%s\nand\n%s", firstPlan, secondPlan)
	}
	runRequests := fixture.nodeRunner.runRequests
	if len(runRequests) != 2 || !reflect.DeepEqual(runRequests[0].Arguments, runRequests[1].Arguments) {
		t.Fatalf("expected two runs with the same arguments, got %+v", runRequests)
	}
	if simulationArgumentAfter(runRequests[0].Arguments, "--start") != "2026-11-28T09:00:00Z" {
		t.Errorf("expected the start 2026-11-28T09:00:00Z, got %q", simulationArgumentAfter(runRequests[0].Arguments, "--start"))
	}
	if !fixture.savedRun(t, simulationTestRunID).Start.Equal(testutil.FixedTime) {
		t.Errorf("expected the saved start to be the fixed clock")
	}
}

// T40 (R08; finder E11): a clock that is not UTC and not on a whole minute gives a UTC run id with its seconds and a
// start cut to the whole minute in UTC.
func TestSimulateUsesUTCAndCutsTheStartToTheMinute(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	berlinTime := time.Date(2026, 11, 28, 10, 0, 59, 900000000, time.FixedZone("CET", 3600))
	fixture.clock = func() time.Time { return berlinTime }

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if runID != "run-20261128T090059-0a1b2c" {
		t.Errorf("expected run-20261128T090059-0a1b2c, got %s", runID)
	}
	if len(fixture.nodeRunner.runRequests) != 1 {
		t.Fatalf("expected one harness run, got %d", len(fixture.nodeRunner.runRequests))
	}
	start := simulationArgumentAfter(fixture.nodeRunner.runRequests[0].Arguments, "--start")
	if start != "2026-11-28T09:00:00Z" {
		t.Errorf("expected the start 2026-11-28T09:00:00Z, got %q", start)
	}
}

// T12 (R11, R12; finder E13): with faults on the plan is saved before the harness starts and passed as an absolute
// --faults path; the kill rule comes from the spec's planned fires (15 for the x-posting week) and is absent for a
// webhook trigger or a cron that does not parse.
func TestSimulateWithFaultsWritesSeededPlanAndPassesItToTheHarness(t *testing.T) {
	testCases := []struct {
		name         string
		trigger      designmodels.SpecTrigger
		plannedFires int
	}{
		{name: "x-posting cron", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"}, plannedFires: 15},
		{name: "webhook", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook, Timezone: "Europe/London"}, plannedFires: 0},
		{name: "cron that does not parse", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "every tuesday", Timezone: "Europe/London"}, plannedFires: 0},
		{name: "every weekday shorthand", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Every: "weekday 09:00", Timezone: "Europe/London"}, plannedFires: 5},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.specService.spec.Trigger = testCase.trigger

			_, runID, err := fixture.build().Simulate(context.Background(), requests.SimulateRequest{Window: "7d", Faults: true, Seed: 1})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			runRequests := fixture.nodeRunner.runRequests
			if len(runRequests) != 1 {
				t.Fatalf("expected one harness run, got %d", len(runRequests))
			}
			expectedArguments := append(simulationExpectedArguments(), "--faults", simulationExpectedPlanPath)
			if !reflect.DeepEqual(runRequests[0].Arguments, expectedArguments) {
				t.Errorf("expected arguments %q, got %q", expectedArguments, runRequests[0].Arguments)
			}
			if !reflect.DeepEqual(fixture.nodeRunner.planExistedRun, []bool{true}) {
				t.Errorf("expected the plan to exist when the harness started, got %v", fixture.nodeRunner.planExistedRun)
			}
			simulationExpectSavedPlan(t, fixture.forgeStore, runID, simulate.BuildFaultPlan(1, testCase.plannedFires))
			run := fixture.savedRun(t, runID)
			if !run.Faults || run.FaultPlanPath == "" || !strings.Contains(run.Layer.Notes[0], "faults on") {
				t.Errorf("expected the run to record faults on and the plan path, got %+v", run)
			}
		})
	}
}

// simulationExpectSavedPlan checks the saved plan file decodes to the expected plan.
func simulationExpectSavedPlan(t *testing.T, forgeStore types.FileStore, runID string, expectedPlan verifymodels.FaultPlan) {
	t.Helper()

	planBytes, err := forgeStore.ReadFile("sim/fault-plans/" + runID + ".json")
	if err != nil {
		t.Fatalf("expected a saved plan, got %v", err)
	}
	var savedPlan verifymodels.FaultPlan
	if err := json.Unmarshal(planBytes, &savedPlan); err != nil {
		t.Fatalf("the plan is not JSON: %v", err)
	}
	if !reflect.DeepEqual(savedPlan, expectedPlan) {
		t.Errorf("expected plan %+v, got %+v", expectedPlan, savedPlan)
	}
}

// T37 (R03; finder E03): FORGE_DIR is compared after filepath.Clean, so a trailing slash or a "." segment is accepted
// and the --faults path is clean.
func TestSimulateAcceptsStateDirectoryThatCleansToProjectForge(t *testing.T) {
	for _, stateDirectory := range []string{simulationTestStateDirectory + "/", simulationTestProjectDirectory + "/./.forge"} {
		t.Run(stateDirectory, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.settings.StateDirectory = stateDirectory

			_, _, err := fixture.build().Simulate(context.Background(), requests.SimulateRequest{Window: "7d", Faults: true, Seed: 1})

			if err != nil {
				t.Fatalf("expected %q to be accepted, got %v", stateDirectory, err)
			}
			if len(fixture.nodeRunner.runRequests) != 1 {
				t.Fatalf("expected one harness run, got %d", len(fixture.nodeRunner.runRequests))
			}
			planPath := simulationArgumentAfter(fixture.nodeRunner.runRequests[0].Arguments, "--faults")
			if planPath != simulationExpectedPlanPath {
				t.Errorf("expected the clean plan path %q, got %q", simulationExpectedPlanPath, planPath)
			}
		})
	}
}

// T13 (R17, E15, E16; finder E25): a key on two entries (a replay-safe repeat included), a blank or whitespace key,
// or duplicates or keyless entries reported only by the summary fail no_duplicate_effects; a very long key keeps the
// message short.
func TestSimulateDuplicateIdempotencyKeyFailsNoDuplicateEffects(t *testing.T) {
	longKey := strings.Repeat("5f0c", 200)
	testCases := []struct {
		name            string
		changeOutputs   func(outputs *simulationHarnessOutputs)
		expectedMessage string
	}{
		{name: "E15 replay-safe repeat after a kill", changeOutputs: simulationRepeatLedgerEntry(4), expectedMessage: "appears 2 times"},
		{name: "E16 blank key", changeOutputs: simulationSetLedgerKey(2, ""), expectedMessage: "1 entry without an idempotency key"},
		{name: "whitespace key", changeOutputs: simulationSetLedgerKey(2, "   "), expectedMessage: "1 entry without an idempotency key"},
		{name: "summary duplicate keys only", changeOutputs: simulationSetSummaryDuplicateKeys([]string{"post-3"}), expectedMessage: ""},
		{name: "summary entries without key only", changeOutputs: simulationSetSummaryEntriesWithoutKey(1), expectedMessage: ""},
		{name: "very long key", changeOutputs: simulationLongDuplicateKey(longKey), expectedMessage: "appears 2 times"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.changeOutputs(fixture.nodeRunner.outputs)

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if layer.Status != sharedmodels.CheckStatusFail {
				t.Errorf("expected the layer to fail, got %s", layer.Status)
			}
			assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionNoDuplicateEffects)
			if assertion.Status != sharedmodels.CheckStatusFail || !strings.Contains(assertion.Message, testCase.expectedMessage) {
				t.Errorf("expected fail with %q, got %s with %q", testCase.expectedMessage, assertion.Status, assertion.Message)
			}
			if assertion.Message == "" || utf8.RuneCountInString(assertion.Message) > 200 {
				t.Errorf("expected a short message naming the problem, got %d characters", utf8.RuneCountInString(assertion.Message))
			}
			if !simulationHasFailure(layer, verifymodels.AssertionNoDuplicateEffects) {
				t.Errorf("expected a CheckFailure for no_duplicate_effects, got %+v", layer.Simulation)
			}
		})
	}
}

// simulationRepeatLedgerEntry returns a change that writes ledger entry n (1-based) a second time, later, same key.
func simulationRepeatLedgerEntry(entryNumber int) func(outputs *simulationHarnessOutputs) {
	return func(outputs *simulationHarnessOutputs) {
		repeatedEntry := outputs.ledger[entryNumber-1]
		repeatedEntry.At = repeatedEntry.At.Add(time.Minute)
		outputs.ledger = append(outputs.ledger, repeatedEntry)
		outputs.summary.Ledger.Entries++
	}
}

// simulationSetLedgerKey returns a change that sets the key of ledger entry n (1-based).
func simulationSetLedgerKey(entryNumber int, key string) func(outputs *simulationHarnessOutputs) {
	return func(outputs *simulationHarnessOutputs) {
		outputs.ledger[entryNumber-1].IdempotencyKey = key
	}
}

// simulationSetSummaryDuplicateKeys returns a change that sets summary.ledger.duplicate_keys.
func simulationSetSummaryDuplicateKeys(keys []string) func(outputs *simulationHarnessOutputs) {
	return func(outputs *simulationHarnessOutputs) {
		outputs.summary.Ledger.DuplicateKeys = keys
	}
}

// simulationSetSummaryEntriesWithoutKey returns a change that sets summary.ledger.entries_without_key.
func simulationSetSummaryEntriesWithoutKey(count int) func(outputs *simulationHarnessOutputs) {
	return func(outputs *simulationHarnessOutputs) {
		outputs.summary.Ledger.EntriesWithoutKey = count
	}
}

// simulationLongDuplicateKey returns a change that gives entries 1 and 2 the same very long key.
func simulationLongDuplicateKey(key string) func(outputs *simulationHarnessOutputs) {
	return func(outputs *simulationHarnessOutputs) {
		outputs.ledger[0].IdempotencyKey = key
		outputs.ledger[1].IdempotencyKey = key
	}
}

// simulationHasFailure says whether the layer's simulation result lists a failure of that assertion.
func simulationHasFailure(layer verifymodels.LayerResult, assertionID string) bool {
	if layer.Simulation == nil {
		return false
	}
	for _, failure := range layer.Simulation.Failures {
		if failure.Assertion == assertionID {
			return true
		}
	}
	return false
}

// T14 (R18, E17): a fire with no fire_finished event, or planned ≠ succeeded + failed, fails no_lost_items.
func TestSimulateMissingFireFinishedFailsNoLostItems(t *testing.T) {
	testCases := []struct {
		name            string
		changeOutputs   func(outputs *simulationHarnessOutputs)
		expectedMessage string
	}{
		{name: "E17 fire 7 has no finished event", changeOutputs: simulationDropFireFinished(7), expectedMessage: "fire 7 has no finished event"},
		{name: "planned is not succeeded plus failed", changeOutputs: simulationSetPlannedFires(16), expectedMessage: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.changeOutputs(fixture.nodeRunner.outputs)

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if layer.Status != sharedmodels.CheckStatusFail {
				t.Errorf("expected the layer to fail, got %s", layer.Status)
			}
			assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionNoLostItems)
			if assertion.Status != sharedmodels.CheckStatusFail || assertion.Message == "" || !strings.Contains(assertion.Message, testCase.expectedMessage) {
				t.Errorf("expected fail with %q, got %s with %q", testCase.expectedMessage, assertion.Status, assertion.Message)
			}
		})
	}
}

// simulationDropFireFinished returns a change that removes the fire_finished event of fire n.
func simulationDropFireFinished(fire int) func(outputs *simulationHarnessOutputs) {
	return func(outputs *simulationHarnessOutputs) {
		keptEvents := []verifymodels.TranscriptEvent{}
		for index, event := range outputs.transcript {
			if index != fire-1 {
				keptEvents = append(keptEvents, event)
			}
		}
		outputs.transcript = keptEvents
	}
}

// simulationSetPlannedFires returns a change that sets summary.fires.planned.
func simulationSetPlannedFires(planned int) func(outputs *simulationHarnessOutputs) {
	return func(outputs *simulationHarnessOutputs) {
		outputs.summary.Fires.Planned = planned
	}
}

// T44 (R18; finder E26): a run with 0 planned fires has nothing lost, a retried fire with several fire_finished
// events counts once, and a fire_finished event whose data cannot be read does not count as finished.
func TestSimulateNoLostItemsHandlesRetriesAndEmptyRuns(t *testing.T) {
	testCases := []struct {
		name             string
		request          requests.SimulateRequest
		outputs          func() *simulationHarnessOutputs
		expectedStatus   sharedmodels.CheckStatus
		expectedObserved string
		expectedMessage  string
	}{
		{name: "no planned fires", request: requests.SimulateRequest{Window: "1h", ExplicitWindow: true, Seed: 1}, outputs: simulationEmptyRunOutputs, expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "0/0 fires finished"},
		{name: "retried fire", request: simulationDefaultRequest(), outputs: simulationRetriedFireOutputs, expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "15/15 fires finished"},
		{name: "unreadable fire_finished data", request: simulationDefaultRequest(), outputs: simulationUnreadableFireDataOutputs, expectedStatus: sharedmodels.CheckStatusFail, expectedMessage: "fire 3"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.nodeRunner.outputs = testCase.outputs()

			_, runID, err := fixture.build().Simulate(context.Background(), testCase.request)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionNoLostItems)
			if assertion.Status != testCase.expectedStatus {
				t.Fatalf("expected %s, got %s (%q)", testCase.expectedStatus, assertion.Status, assertion.Message)
			}
			if testCase.expectedObserved != "" && assertion.Observed != testCase.expectedObserved {
				t.Errorf("expected observed %q, got %q", testCase.expectedObserved, assertion.Observed)
			}
			if !strings.Contains(assertion.Message, testCase.expectedMessage) {
				t.Errorf("expected the message to contain %q, got %q", testCase.expectedMessage, assertion.Message)
			}
		})
	}
}

// simulationEmptyRunOutputs is a completed run with no fires and an empty ledger.
func simulationEmptyRunOutputs() *simulationHarnessOutputs {
	return simulationOutputsForTimes([]time.Time{})
}

// simulationRetriedFireOutputs is the x-posting week where fire 4 failed once and succeeded on attempt 2.
func simulationRetriedFireOutputs() *simulationHarnessOutputs {
	outputs := simulationXPostingOutputs()
	at := outputs.ledger[3].At
	failedAttempt := simulationFireFinished(4, 4, at, 1, verifymodels.FireStatusFailed)
	outputs.transcript[3] = simulationFireFinished(4, 4, at, 2, verifymodels.FireStatusSucceeded)
	outputs.transcript = append(outputs.transcript[:3], append([]verifymodels.TranscriptEvent{failedAttempt}, outputs.transcript[3:]...)...)
	return outputs
}

// simulationUnreadableFireDataOutputs is the x-posting week where fire 3's fire_finished data is not an object.
func simulationUnreadableFireDataOutputs() *simulationHarnessOutputs {
	outputs := simulationXPostingOutputs()
	outputs.transcript[2].Data = json.RawMessage(`"oops"`)
	return outputs
}

// T15 (R19, R20, E18, E19, E20; finder E27, E28): every failure needs a ledger entry on the notify connector with
// the failure's fire run id; no failures pass as 0/0; no usable connector is unknown; the intent's notify is used
// when the spec has none; a blank fire run id never matches a blank ledger run id.
func TestSimulateChecksEveryFailureWasNotified(t *testing.T) {
	testCases := []struct {
		name             string
		specNotify       *designmodels.SpecErrorPolicy
		intentNotify     string
		failFire         bool
		notifyConnector  string // "" means no notify entry
		blankFireRunID   bool
		expectedStatus   sharedmodels.CheckStatus
		expectedObserved string
	}{
		{name: "E18 notified on slack", specNotify: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}, failFire: true, notifyConnector: "slack", expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "1/1"},
		{name: "E19 nothing sent", specNotify: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}, failFire: true, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "E20 no scheme", specNotify: &designmodels.SpecErrorPolicy{Notify: "me@example.com"}, failFire: true, notifyConnector: "slack", expectedStatus: sharedmodels.CheckStatusUnknown},
		{name: "upper case scheme", specNotify: &designmodels.SpecErrorPolicy{Notify: "Slack:#ops"}, failFire: true, notifyConnector: "slack", expectedStatus: sharedmodels.CheckStatusUnknown},
		{name: "spaces around the scheme", specNotify: &designmodels.SpecErrorPolicy{Notify: " slack :#ops"}, failFire: true, notifyConnector: "slack", expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "1/1"},
		{name: "no colon uses the whole text", specNotify: &designmodels.SpecErrorPolicy{Notify: "slack"}, failFire: true, notifyConnector: "slack", expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "1/1"},
		{name: "no failures", specNotify: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}, expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "0/0"},
		{name: "intent notify when the spec has none", intentNotify: "slack:#alerts", failFire: true, notifyConnector: "slack", expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "1/1"},
		{name: "a design that refers to the contract's notice", specNotify: &designmodels.SpecErrorPolicy{Notify: "intent.failure_policy"}, intentNotify: "slack:#alerts", failFire: true, notifyConnector: "slack", expectedStatus: sharedmodels.CheckStatusPass, expectedObserved: "1/1"},
		{name: "a design that refers to a contract notice without a colon", specNotify: &designmodels.SpecErrorPolicy{Notify: "intent.failure_policy"}, intentNotify: "email", failFire: true, expectedStatus: sharedmodels.CheckStatusFail},
		{name: "blank fire run id", specNotify: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}, failFire: true, notifyConnector: "slack", blankFireRunID: true, expectedStatus: sharedmodels.CheckStatusFail},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.specService.spec.OnError = testCase.specNotify
			fixture.intentService.intent.FailurePolicy.Notify = testCase.intentNotify
			fireRunID := simulationPrepareNotifyCase(fixture.nodeRunner.outputs, testCase.failFire, testCase.notifyConnector, testCase.blankFireRunID)

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			// Slice 3 (S06 Part 2): a run that failed without an injected fault fails the layer, notified or not.
			expectedLayerStatus := testCase.expectedStatus
			if testCase.failFire {
				expectedLayerStatus = sharedmodels.CheckStatusFail
			}
			if layer.Status != expectedLayerStatus {
				t.Errorf("expected the layer %s, got %s (notes %v)", expectedLayerStatus, layer.Status, layer.Notes)
			}
			assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), verifymodels.AssertionFailuresNotified)
			if assertion.Status != testCase.expectedStatus {
				t.Fatalf("expected failures_notified %s, got %s (%q)", testCase.expectedStatus, assertion.Status, assertion.Message)
			}
			if testCase.expectedObserved != "" && assertion.Observed != testCase.expectedObserved {
				t.Errorf("expected observed %q, got %q", testCase.expectedObserved, assertion.Observed)
			}
			if testCase.name == "E19 nothing sent" {
				expectedMessage := "fire 7 (" + fireRunID + ") failed with retry_exhausted and nothing was sent to slack"
				if assertion.Message != expectedMessage {
					t.Errorf("expected %q, got %q", expectedMessage, assertion.Message)
				}
			}
		})
	}
}

// simulationPrepareNotifyCase fails fire 7 when asked, adds a notify entry on the connector, and returns the fire run id.
func simulationPrepareNotifyCase(outputs *simulationHarnessOutputs, failFire bool, notifyConnector string, blankFireRunID bool) string {
	if !failFire {
		return ""
	}
	fireRunID := simulationFailFire(outputs, 7, "retry_exhausted")
	if blankFireRunID {
		fireRunID = ""
		outputs.summary.Failures[0].FireRunID = ""
	}
	if notifyConnector != "" {
		outputs.ledger = append(outputs.ledger, simulationNotifyEntry(fireRunID, notifyConnector))
		outputs.summary.Ledger.Entries++
	}
	return fireRunID
}

// T16 (R22, E21, E22): a simulated-clock criterion whose text is not recognised is unknown with the note
// "not a recognised ledger assertion", and so is the layer.
func TestSimulateUnrecognisedSimulatedClockCriterionIsUnknown(t *testing.T) {
	testCases := []struct {
		name string
		text string
	}{
		{name: "E21 free text", text: "replies feel human"},
		{name: "E22 second clause unknown", text: "exactly 15 posts on weekdays and maybe more"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.intentService.intent.SuccessCriteria = append(fixture.intentService.intent.SuccessCriteria,
				intakemodels.SuccessCriterion{ID: "SC4", Text: testCase.text, Check: intakemodels.CriterionCheckSimulatedClock})

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if layer.Status != sharedmodels.CheckStatusUnknown {
				t.Errorf("expected the layer unknown, got %s", layer.Status)
			}
			criterion, found := simulationFindCriterion(layer, "SC4")
			if !found || criterion.Status != sharedmodels.CheckStatusUnknown || criterion.Note != "not a recognised ledger assertion" {
				t.Errorf("expected SC4 unknown with the note, got %+v (found %v)", criterion, found)
			}
			assertion := simulationFindAssertion(t, fixture.savedRun(t, runID), "SC4")
			if assertion.Status != sharedmodels.CheckStatusUnknown || assertion.Source != verifymodels.AssertionSourceCriterion {
				t.Errorf("expected the SC4 assertion unknown from a criterion, got %+v", assertion)
			}
		})
	}
}

// T17 (R22, R26, E23): with a daily cron the week holds Saturday posts, so SC2 "… and 0 on weekends" fails with the
// first weekend day, and the failure names node publish.
func TestSimulateWeekendPostsFailTheNoWeekendCriterion(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec.Trigger.Cron = "0 9,13,18 * * *"
	fixture.nodeRunner.outputs = simulationOutputsForTimes(simulationDailyPostTimes())

	layer, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusFail {
		t.Fatalf("expected the layer to fail, got %s", layer.Status)
	}
	criterion, found := simulationFindCriterion(layer, "SC2")
	if !found || criterion.Status != sharedmodels.CheckStatusFail {
		t.Errorf("expected SC2 to fail, got %+v", criterion)
	}
	expectedFailure := sharedmodels.CheckFailure{Assertion: "SC2", Message: "Sat 28 Nov has 2 entries (expected 0)", NodeID: "publish"}
	if layer.Simulation == nil {
		t.Fatalf("expected a simulation result in the layer")
	}
	if !simulationContainsFailure(layer.Simulation.Failures, expectedFailure) {
		t.Errorf("expected the failure %+v, got %+v", expectedFailure, layer.Simulation.Failures)
	}
	if layer.Simulation.Ledger["weekend_entries"] != "6" {
		t.Errorf("expected 6 weekend entries, got %q", layer.Simulation.Ledger["weekend_entries"])
	}
}

// simulationDailyPostTimes is every 09:00, 13:00 and 18:00 UTC in (Sat 28 Nov 09:00, Sat 05 Dec 09:00].
func simulationDailyPostTimes() []time.Time {
	times := []time.Time{}
	for day := 28; day <= 35; day++ {
		for _, hour := range []int{9, 13, 18} {
			at := time.Date(2026, 11, day, hour, 0, 0, 0, time.UTC)
			if at.After(testutil.FixedTime) && !at.After(testutil.FixedTime.Add(7*24*time.Hour)) {
				times = append(times, at)
			}
		}
	}
	return times
}

// simulationContainsFailure says whether the failures hold exactly that failure.
func simulationContainsFailure(failures []sharedmodels.CheckFailure, expectedFailure sharedmodels.CheckFailure) bool {
	for _, failure := range failures {
		if failure == expectedFailure {
			return true
		}
	}
	return false
}

// T18 (R23, R24, E33): a recognised constraint adds constraint_1, an unrecognised one adds nothing; a `ledger:`
// verify entry adds node_<id>_<n> over that node's entries, and an unrecognised one is unknown.
func TestSimulateAddsConstraintAndVerifyBlockAssertions(t *testing.T) {
	testCases := []struct {
		name               string
		verifyAssert       []string
		expectedNodeStatus sharedmodels.CheckStatus
		expectedLayer      sharedmodels.CheckStatus
	}{
		{name: "recognised ledger entry", verifyAssert: []string{"ledger: at most 3 per day", "status is 200"}, expectedNodeStatus: sharedmodels.CheckStatusPass, expectedLayer: sharedmodels.CheckStatusPass},
		{name: "unrecognised ledger entry", verifyAssert: []string{"ledger: replies feel human"}, expectedNodeStatus: sharedmodels.CheckStatusUnknown, expectedLayer: sharedmodels.CheckStatusUnknown},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.intentService.intent.Constraints = []string{"never post on weekends", "no scraping"}
			fixture.specService.spec.Nodes[1].Verify.Assert = testCase.verifyAssert

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if layer.Status != testCase.expectedLayer {
				t.Errorf("expected the layer %s, got %s", testCase.expectedLayer, layer.Status)
			}
			run := fixture.savedRun(t, runID)
			constraintAssertion := simulationFindAssertion(t, run, "constraint_1")
			if constraintAssertion.Status != sharedmodels.CheckStatusPass || constraintAssertion.Source != verifymodels.AssertionSourceConstraint {
				t.Errorf("expected constraint_1 to pass from a constraint, got %+v", constraintAssertion)
			}
			nodeAssertion := simulationFindAssertion(t, run, "node_publish_1")
			if nodeAssertion.Status != testCase.expectedNodeStatus || nodeAssertion.Source != verifymodels.AssertionSourceNodeVerify || nodeAssertion.NodeID != "publish" {
				t.Errorf("expected node_publish_1 %s from node publish, got %+v", testCase.expectedNodeStatus, nodeAssertion)
			}
			if simulationHasAssertion(run, "constraint_2") || simulationHasAssertion(run, "node_publish_2") {
				t.Errorf("expected no assertion for \"no scraping\" or a non-ledger entry, got %+v", run.Assertions)
			}
			if simulationNotesContain(layer.Notes, "scraping") {
				t.Errorf("expected no note about the unrecognised constraint, got %v", layer.Notes)
			}
		})
	}
}

// T19 (R13, R14, R15, R16, E10–E14; finder E18, E20, E21, E23): harness problems are layer statuses, not errors:
// a runner error or timeout, exit 1, exit 3 or a signal, a missing or unreadable output, and an aborted summary are
// error_infra; exit 2 is unknown. No assertion runs, and the result is still saved with the exit code.
func TestSimulateHarnessProblemsBecomeErrorInfraOrUnknown(t *testing.T) {
	badLedger := `{"schema_version":1}` + "\n" + `{"schema_version":1}` + "\nnot json\n"
	testCases := []struct {
		name             string
		runError         error
		exitCode         int
		stderr           string
		omitFile         string
		overrideFile     string
		overrideContent  string
		changeOutputs    func(outputs *simulationHarnessOutputs)
		expectedStatus   sharedmodels.CheckStatus
		expectedNotePart string
	}{
		{name: "runner error", runError: errors.New("process crashed"), expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "process crashed"},
		{name: "runner timeout", runError: context.DeadlineExceeded, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "deadline"},
		{name: "exit 1", exitCode: 1, stderr: "starting\nboom: connector x failed\n", expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "simulation aborted: boom: connector x failed"},
		{name: "E11 exit 2", exitCode: 2, stderr: "no_fire_times: the trigger has no fire times\n", expectedStatus: sharedmodels.CheckStatusUnknown, expectedNotePart: "the harness refused the input: no_fire_times: the trigger has no fire times"},
		{name: "exit 3", exitCode: 3, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "3"},
		{name: "killed by a signal", exitCode: -1, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "-1"},
		{name: "E12 summary missing", omitFile: verifymodels.SimulationSummaryFileName, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "summary.json"},
		{name: "E12 ledger line 3", overrideFile: verifymodels.SimulationLedgerFileName, overrideContent: badLedger, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "cannot read ledger.jsonl line 3"},
		{name: "E13 summary version 2", changeOutputs: func(outputs *simulationHarnessOutputs) { outputs.summary.SchemaVersion = 2 }, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "summary.json"},
		{name: "E14 aborted summary", changeOutputs: simulationAbortSummary, expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedNotePart: "simulation aborted: restart_limit reached"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.nodeRunner.runError = testCase.runError
			fixture.nodeRunner.exitCode = testCase.exitCode
			fixture.nodeRunner.stderr = testCase.stderr
			fixture.nodeRunner.omitFiles = map[string]bool{testCase.omitFile: true}
			if testCase.overrideFile != "" {
				fixture.nodeRunner.overrideFiles = map[string]string{testCase.overrideFile: testCase.overrideContent}
			}
			if testCase.changeOutputs != nil {
				testCase.changeOutputs(fixture.nodeRunner.outputs)
			}

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected the problem in the layer, not an error, got %v", err)
			}
			if layer.Status != testCase.expectedStatus {
				t.Errorf("expected %s, got %s (notes %v)", testCase.expectedStatus, layer.Status, layer.Notes)
			}
			if !simulationNotesContain(layer.Notes, testCase.expectedNotePart) {
				t.Errorf("expected a note containing %q, got %v", testCase.expectedNotePart, layer.Notes)
			}
			run := fixture.savedRun(t, runID)
			if len(run.Assertions) != 0 {
				t.Errorf("expected no assertion to run, got %+v", run.Assertions)
			}
			if run.HarnessExitCode != testCase.exitCode || run.Layer.Status != testCase.expectedStatus {
				t.Errorf("expected the saved run to record exit %d and %s, got %d and %s", testCase.exitCode, testCase.expectedStatus, run.HarnessExitCode, run.Layer.Status)
			}
		})
	}
}

// simulationAbortSummary marks the summary aborted with an error, as S35 does when it gives up.
func simulationAbortSummary(outputs *simulationHarnessOutputs) {
	outputs.summary.Status = verifymodels.SimulationStatusAborted
	outputs.summary.Error = "restart_limit reached"
}

// T42 (R14; finder E19): the exit-1 note is the last non-empty stderr line with control characters replaced by '?',
// at most 200 characters and cut on a rune boundary; an empty stderr still gives the aborted note.
func TestSimulateHarnessStderrNoteIsLastLineCleanedAndCut(t *testing.T) {
	testCases := []struct {
		name         string
		stderr       string
		expectedNote string // "" means only the prefix and the length are checked
	}{
		{name: "trailing blank lines", stderr: "line one\nline two\n\n\n", expectedNote: "simulation aborted: line two"},
		{name: "control characters", stderr: "bad\x1b[31mred\x07\n", expectedNote: "simulation aborted: bad?[31mred?"},
		{name: "long unicode line", stderr: strings.Repeat("é", 300) + "\n"},
		{name: "empty stderr", stderr: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.nodeRunner.exitCode = 1
			fixture.nodeRunner.stderr = testCase.stderr

			layer, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil || layer.Status != sharedmodels.CheckStatusErrorInfra {
				t.Fatalf("expected error_infra and no error, got %s and %v", layer.Status, err)
			}
			note := simulationNoteWithPrefix(layer.Notes, "simulation aborted")
			if note == "" {
				t.Fatalf("expected a note starting with \"simulation aborted\", got %v", layer.Notes)
			}
			if testCase.expectedNote != "" && note != testCase.expectedNote {
				t.Errorf("expected %q, got %q", testCase.expectedNote, note)
			}
			stderrPart := strings.TrimPrefix(note, "simulation aborted: ")
			if !utf8.ValidString(note) || utf8.RuneCountInString(stderrPart) > 200 {
				t.Errorf("expected valid UTF-8 and at most 200 characters of stderr, got %d", utf8.RuneCountInString(stderrPart))
			}
		})
	}
}

// T44 (R16, R36; review F02): text from outside Forge (summary.error, a runner error) reaches the note and the single
// `Error:` line with control characters written as '?', so it cannot move or retitle the terminal.
func TestSimulateHarnessErrorTextIsCleanedInNoteAndError(t *testing.T) {
	testCases := []struct {
		name         string
		change       func(fixture *simulationServiceFixture)
		expectedNote string
	}{
		{name: "aborted summary error", change: func(fixture *simulationServiceFixture) {
			fixture.nodeRunner.outputs.summary.Status = verifymodels.SimulationStatusAborted
			fixture.nodeRunner.outputs.summary.Error = "api said \x1b]0;owned\x07\x1b[2J\nbye"
		}, expectedNote: "simulation aborted: api said ?]0;owned??[2J?bye"},
		{name: "runner error", change: func(fixture *simulationServiceFixture) {
			fixture.nodeRunner.runError = errors.New("crashed \x1b[2J\nnow")
		}, expectedNote: "the harness could not run: crashed ?[2J?now"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.change(fixture)

			run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

			if run == nil || run.Layer.Status != sharedmodels.CheckStatusErrorInfra {
				t.Fatalf("expected an error_infra run, got %+v", run)
			}
			if !simulationNotesContain(run.Layer.Notes, testCase.expectedNote) {
				t.Errorf("expected the note %q, got %q", testCase.expectedNote, run.Layer.Notes)
			}
			var infrastructureError *simulateerrors.ErrSimulationInfrastructure
			if !errors.As(err, &infrastructureError) || !strings.Contains(err.Error(), testCase.expectedNote) {
				t.Errorf("expected ErrSimulationInfrastructure with %q, got %q", testCase.expectedNote, err)
			}
		})
	}
}

// T43 (R15; finder E24): a summary.json whose run id is not the run Forge started is foreign output: error_infra
// naming summary.json, and no assertion runs.
func TestSimulateSummaryOfAnotherRunIsErrorInfra(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.nodeRunner.outputs.summary.RunID = "run-20261127T090000-ffffff"

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusErrorInfra || !simulationNotesContain(layer.Notes, "summary.json") {
		t.Errorf("expected error_infra naming summary.json, got %s %v", layer.Status, layer.Notes)
	}
	if len(fixture.savedRun(t, runID).Assertions) != 0 {
		t.Errorf("expected no assertion to run")
	}
}

// T20 (R13, E09; finder E17): when the context is cancelled before or during the run and node returns an error,
// Simulate returns ErrSimulationCancelled (exit 10) with the cause, and saves nothing.
func TestSimulateCancelledContextReturnsCancelled(t *testing.T) {
	testCases := []struct {
		name          string
		cancelBefore  bool
		cancelDuring  bool
		runnerFailure error
	}{
		{name: "cancelled during the run", cancelDuring: true, runnerFailure: context.Canceled},
		{name: "cancelled before the run", cancelBefore: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if testCase.cancelDuring {
				fixture.nodeRunner.cancelInRun = cancel
			}
			if testCase.cancelBefore {
				cancel()
			}
			fixture.nodeRunner.runError = testCase.runnerFailure

			_, _, err := fixture.build().Simulate(ctx, simulationDefaultRequest())

			var cancelledError *simulateerrors.ErrSimulationCancelled
			if !errors.As(err, &cancelledError) {
				t.Fatalf("expected ErrSimulationCancelled, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || !errors.Is(err, context.Canceled) {
				t.Errorf("expected exit 10 keeping context.Canceled, got %d and %v", sharederrors.ExitCodeFor(err), err)
			}
			simulationExpectNothingSaved(t, fixture.forgeStore, simulationTestRunID)
		})
	}
}

// T41 (R13; finder E17): a cancel that arrives after node finished successfully does not throw the result away.
func TestSimulateCancelAfterHarnessFinishedKeepsTheResult(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture.nodeRunner.cancelInRun = cancel

	layer, runID, err := fixture.build().Simulate(ctx, simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error after a successful run, got %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected the layer to pass, got %s", layer.Status)
	}
	fixture.savedRun(t, runID)
}

// T21 (R03, R05, R06, R07, R08, E03–E05, E07, E08; finder E04, E06, E09): each broken precondition returns its typed
// error and exit code before node runs, and nothing is saved.
func TestSimulatePreconditionsStopBeforeTheHarness(t *testing.T) {
	testCases := []struct {
		name              string
		change            func(fixture *simulationServiceFixture)
		expectedErrorCode string
		expectedExitCode  int
		expectedText      string
		expectErrorLog    bool
	}{
		{name: "E03 relative FORGE_DIR", change: simulationSetStateDirectory(".forge"), expectedErrorCode: "simulation_misconfigured", expectedExitCode: 2, expectedText: "FORGE_DIR"},
		{name: "E03 FORGE_DIR outside the project", change: simulationSetStateDirectory("/tmp/my project/state"), expectedErrorCode: "simulation_misconfigured", expectedExitCode: 2, expectedText: "FORGE_DIR"},
		{name: "relative project directory", change: simulationSetProjectDirectories("my project", "my project/.forge"), expectedErrorCode: "simulation_misconfigured", expectedExitCode: 2},
		{name: "nil random source", change: simulationSetRandomSource(nil), expectedErrorCode: "simulation_misconfigured", expectedExitCode: 2},
		{name: "E04 not built", change: simulationRemoveCompiledEntry, expectedErrorCode: "simulation_not_built", expectedExitCode: 5, expectedText: "build the workflow first (run_build)"},
		{name: "E05 node missing", change: simulationSetNodeVersion("", errors.New(`exec: "node": executable file not found in $PATH`)), expectedErrorCode: "node_not_installed", expectedExitCode: 9, expectErrorLog: true},
		{name: "E05 node too old", change: simulationSetNodeVersion("v20.11.1", nil), expectedErrorCode: "node_too_old", expectedExitCode: 9},
		{name: "node version unreadable from the runner", change: simulationSetNodeVersion("", builderrors.NewErrNodeVersionUnreadable("node", "garbage")), expectedErrorCode: "node_version_unreadable", expectedExitCode: 9, expectErrorLog: true},
		{name: "node version text unparseable", change: simulationSetNodeVersion("banana", nil), expectedErrorCode: "node_version_unreadable", expectedExitCode: 9},
		{name: "E07 bad zone", change: simulationSetSpecZone("Mars/Base"), expectedErrorCode: "simulation_misconfigured", expectedExitCode: 2, expectedText: "time_zone"},
		{name: "E08 random source fails", change: simulationSetRandomSource(iotest.ErrReader(errors.New("entropy gone"))), expectedErrorCode: "simulation_prepare_failed", expectedExitCode: 1, expectedText: "entropy gone"},
		{name: "short random read", change: simulationSetRandomSource(bytes.NewReader([]byte{0x0a, 0x1b})), expectedErrorCode: "simulation_prepare_failed", expectedExitCode: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.change(fixture)

			_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if simulationErrorCodeOf(err) != testCase.expectedErrorCode {
				t.Fatalf("expected %s, got %v", testCase.expectedErrorCode, err)
			}
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(err))
			}
			if !strings.Contains(err.Error(), testCase.expectedText) {
				t.Errorf("expected the message to contain %q, got %q", testCase.expectedText, err.Error())
			}
			if testCase.expectErrorLog && !strings.Contains(fixture.logOutput.String(), `"level":"ERROR"`) {
				t.Errorf("expected an error log line, got %s", fixture.logOutput.String())
			}
			simulationExpectHarnessNotStarted(t, fixture)
			simulationExpectNothingSaved(t, fixture.forgeStore, simulationTestRunID)
		})
	}
}

// simulationSetStateDirectory returns a change that sets FORGE_DIR.
func simulationSetStateDirectory(stateDirectory string) func(fixture *simulationServiceFixture) {
	return func(fixture *simulationServiceFixture) {
		fixture.settings.StateDirectory = stateDirectory
	}
}

// simulationSetProjectDirectories returns a change that sets the project folder and FORGE_DIR.
func simulationSetProjectDirectories(projectDirectory string, stateDirectory string) func(fixture *simulationServiceFixture) {
	return func(fixture *simulationServiceFixture) {
		fixture.settings.ProjectDirectory = projectDirectory
		fixture.settings.StateDirectory = stateDirectory
	}
}

// simulationSetRandomSource returns a change that sets the random source.
func simulationSetRandomSource(randomSource io.Reader) func(fixture *simulationServiceFixture) {
	return func(fixture *simulationServiceFixture) {
		fixture.settings.RandomSource = randomSource
	}
}

// simulationRemoveCompiledEntry leaves the project store without src/main.ts.
func simulationRemoveCompiledEntry(fixture *simulationServiceFixture) {
	fixture.projectStore = storage.NewMemoryFileStore()
}

// simulationSetNodeVersion returns a change that sets what `node --version` answers.
func simulationSetNodeVersion(version string, versionError error) func(fixture *simulationServiceFixture) {
	return func(fixture *simulationServiceFixture) {
		fixture.nodeRunner.version = version
		fixture.nodeRunner.versionError = versionError
	}
}

// simulationSetSpecZone returns a change that sets the spec trigger's tz.
func simulationSetSpecZone(zoneName string) func(fixture *simulationServiceFixture) {
	return func(fixture *simulationServiceFixture) {
		fixture.specService.spec.Trigger.Timezone = zoneName
	}
}

// T21 (R06, E05): S34's node errors keep their cause, and an ErrNodeVersionUnreadable from the runner comes back as
// the very same error; with the project not built, node is not even asked for its version.
func TestSimulateNodeErrorsKeepTheirCause(t *testing.T) {
	notFoundCause := errors.New(`exec: "node": executable file not found in $PATH`)
	unreadableError := builderrors.NewErrNodeVersionUnreadable("node", "garbage")
	missingFixture := newSimulationServiceFixture(t)
	missingFixture.nodeRunner.versionError = notFoundCause
	unreadableFixture := newSimulationServiceFixture(t)
	unreadableFixture.nodeRunner.versionError = unreadableError
	unbuiltFixture := newSimulationServiceFixture(t)
	unbuiltFixture.projectStore = storage.NewMemoryFileStore()

	_, _, missingError := missingFixture.build().Simulate(context.Background(), simulationDefaultRequest())
	_, _, unreadableResult := unreadableFixture.build().Simulate(context.Background(), simulationDefaultRequest())
	_, _, unbuiltError := unbuiltFixture.build().Simulate(context.Background(), simulationDefaultRequest())

	var notInstalledError *builderrors.ErrNodeNotInstalled
	if !errors.As(missingError, &notInstalledError) || !errors.Is(missingError, notFoundCause) {
		t.Errorf("expected ErrNodeNotInstalled keeping the cause, got %v", missingError)
	}
	if !errors.Is(unreadableResult, unreadableError) {
		t.Errorf("expected the runner's ErrNodeVersionUnreadable unchanged, got %v", unreadableResult)
	}
	var notBuiltError *simulateerrors.ErrSimulationNotBuilt
	if !errors.As(unbuiltError, &notBuiltError) || !strings.Contains(notBuiltError.Path, "src/main.ts") {
		t.Errorf("expected ErrSimulationNotBuilt naming src/main.ts, got %v", unbuiltError)
	}
	if unbuiltFixture.nodeRunner.versionCalls != 0 {
		t.Errorf("expected no node call for an unbuilt project, got %d", unbuiltFixture.nodeRunner.versionCalls)
	}
}

// T38 (R05, R11; finder E05, E16): a project store that cannot tell whether src/main.ts exists, or a plan that
// cannot be saved, stops with ErrPreparingSimulation (exit 1) keeping the cause, before node runs.
func TestSimulateStorageErrorsBeforeTheHarnessArePreparingErrors(t *testing.T) {
	testCases := []struct {
		name   string
		change func(fixture *simulationServiceFixture)
	}{
		{name: "compiled entry check fails", change: simulationFailCompiledEntryCheck},
		{name: "fault plan save fails", change: simulationFailFaultPlanSave},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.change(fixture)

			_, _, err := fixture.build().Simulate(context.Background(), requests.SimulateRequest{Window: "7d", Faults: true, Seed: 1})

			var preparingError *simulateerrors.ErrPreparingSimulation
			if !errors.As(err, &preparingError) {
				t.Fatalf("expected ErrPreparingSimulation, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected exit 1 keeping the cause, got %d and %v", sharederrors.ExitCodeFor(err), err)
			}
			simulationExpectHarnessNotStarted(t, fixture)
			simulationExpectNothingSaved(t, fixture.forgeStore, simulationTestRunID)
		})
	}
}

// simulationFailCompiledEntryCheck gives the fixture a project store whose FileExists fails.
func simulationFailCompiledEntryCheck(fixture *simulationServiceFixture) {
	fixture.projectStore = &simulationExistsFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
}

// simulationFailFaultPlanSave gives the fixture a forge store whose plan writes fail.
func simulationFailFaultPlanSave(fixture *simulationServiceFixture) {
	fixture.forgeStore = &simulationPathFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore(), failingPart: "fault-plans"}
}

// T39 (R07, E07; finder E08): the zone is the spec's tz, else the intent's owner_timezone, else UTC; a tz of only
// spaces counts as blank.
func TestSimulateChoosesTimeZoneFromSpecThenIntentThenUTC(t *testing.T) {
	testCases := []struct {
		name         string
		specZone     string
		ownerZone    string
		expectedZone string
	}{
		{name: "spec tz", specZone: "Asia/Tokyo", ownerZone: "Europe/London", expectedZone: "Asia/Tokyo"},
		{name: "owner time zone", specZone: "", ownerZone: "Europe/London", expectedZone: "Europe/London"},
		{name: "both blank", specZone: "", ownerZone: "", expectedZone: "UTC"},
		{name: "spec tz of spaces", specZone: "   ", ownerZone: "Europe/London", expectedZone: "Europe/London"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.specService.spec.Trigger.Timezone = testCase.specZone
			fixture.intentService.intent.OwnerTimezone = testCase.ownerZone

			layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if fixture.savedRun(t, runID).TimeZone != testCase.expectedZone {
				t.Errorf("expected zone %s, got %s", testCase.expectedZone, fixture.savedRun(t, runID).TimeZone)
			}
			if len(layer.Notes) == 0 || !strings.HasPrefix(layer.Notes[0], "zone "+testCase.expectedZone+" ·") {
				t.Errorf("expected the first note to name zone %s, got %v", testCase.expectedZone, layer.Notes)
			}
		})
	}
}

// T45 (R27; finder E35): the payload preview is compact JSON cut after 120 characters (runes, not bytes) with "…",
// a payload of exactly 120 characters is kept whole, and null stays "null".
func TestSimulateTimelinePayloadPreviewIsCompactAndCutByRune(t *testing.T) {
	longCompactPayload := `{"text":"` + strings.Repeat("é", 300) + `"}`
	exactPayload := `{"text":"` + strings.Repeat("a", 120-len(`{"text":""}`)) + `"}`
	fixture := newSimulationServiceFixture(t)
	outputs := fixture.nodeRunner.outputs
	outputs.ledger[0].Payload = json.RawMessage("{\n  \"text\": \"" + strings.Repeat("é", 300) + "\"\n}")
	outputs.ledger[1].Payload = json.RawMessage(exactPayload)
	outputs.ledger[2].Payload = json.RawMessage("null")

	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	timeline := fixture.savedRun(t, runID).Timeline
	expectedPreviews := []string{string([]rune(longCompactPayload)[:120]) + "…", exactPayload, "null"}
	for index, expectedPreview := range expectedPreviews {
		if timeline[index].PayloadPreview != expectedPreview {
			t.Errorf("expected preview %d to be %q, got %q", index+1, expectedPreview, timeline[index].PayloadPreview)
		}
	}
}

// T22 (R04, E06): a missing spec or intent returns S05's or S04's error unchanged, exit 3, before node runs.
func TestSimulatePassesSpecAndIntentErrorsThrough(t *testing.T) {
	specError := designerrors.NewErrSpecNotFound("spec.yaml")
	intentError := intakeerrors.NewErrIntentNotFound(".forge/intent.yaml")
	specFixture := newSimulationServiceFixture(t)
	specFixture.specService.spec = nil
	specFixture.specService.getError = specError
	intentFixture := newSimulationServiceFixture(t)
	intentFixture.intentService.intent = nil
	intentFixture.intentService.getError = intentError

	_, _, specResult := specFixture.build().Simulate(context.Background(), simulationDefaultRequest())
	_, _, intentResult := intentFixture.build().Simulate(context.Background(), simulationDefaultRequest())

	var specNotFound *designerrors.ErrSpecNotFound
	if !errors.As(specResult, &specNotFound) || sharederrors.ExitCodeFor(specResult) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected ErrSpecNotFound with exit 3, got %v", specResult)
	}
	var intentNotFound *intakeerrors.ErrIntentNotFound
	if !errors.As(intentResult, &intentNotFound) || sharederrors.ExitCodeFor(intentResult) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected ErrIntentNotFound with exit 3, got %v", intentResult)
	}
	simulationExpectHarnessNotStarted(t, specFixture)
	simulationExpectHarnessNotStarted(t, intentFixture)
}

// T23 (R28, E29; finder E37): when result.json or latest.json cannot be written, Simulate logs an error and returns
// ErrSavingSimulation (exit 1) keeping the cause; when result.json fails, latest.json is not written.
func TestSimulateReturnsSavingErrorWhenStorageFails(t *testing.T) {
	for _, failingPart := range []string{"result.json", "latest.json"} {
		t.Run(failingPart, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.forgeStore = &simulationPathFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore(), failingPart: failingPart}

			_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			var savingError *simulateerrors.ErrSavingSimulation
			if !errors.As(err, &savingError) {
				t.Fatalf("expected ErrSavingSimulation, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected exit 1 keeping the cause, got %d and %v", sharederrors.ExitCodeFor(err), err)
			}
			if !strings.Contains(fixture.logOutput.String(), `"level":"ERROR"`) {
				t.Errorf("expected an error log line, got %s", fixture.logOutput.String())
			}
			latestExists, _ := fixture.forgeStore.FileExists(verifymodels.SimulationLatestFile)
			if latestExists {
				t.Errorf("expected latest.json not to be written")
			}
		})
	}
}

// T24 (R30, E30): SimulatePhase starts the simulate phase first and passes its error through unchanged, before
// the spec is read or node runs.
func TestSimulatePhaseStartsThePhaseFirst(t *testing.T) {
	outOfOrderError := sharederrors.NewErrPhaseOutOfOrder("simulate", "verify", "passed")
	fixture := newSimulationServiceFixture(t)
	fixture.phaseService.startError = outOfOrderError

	run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if !errors.Is(err, outOfOrderError) {
		t.Errorf("expected the phase error unchanged, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
		t.Errorf("expected exit 5, got %d", sharederrors.ExitCodeFor(err))
	}
	if run != nil {
		t.Errorf("expected no run, got %+v", run)
	}
	if !reflect.DeepEqual(fixture.phaseService.startedPhases, []sharedmodels.ProjectPhase{sharedmodels.PhaseSimulate}) {
		t.Errorf("expected StartPhase(simulate), got %v", fixture.phaseService.startedPhases)
	}
	if len(fixture.specService.getSpecPaths) != 0 || fixture.nodeRunner.versionCalls != 0 {
		t.Errorf("expected nothing else to run")
	}
	simulationExpectHarnessNotStarted(t, fixture)
}

// T25 (R31, R32, R33): SimulatePhase maps the layer status: pass → no error, no block; fail → block + exit 6;
// unknown → block with the explaining note + exit 7; error_infra → exit 9, no block; a BlockPhase error is
// returned unchanged. The run comes back in every row.
func TestSimulatePhaseMapsLayerStatusToPhaseAndError(t *testing.T) {
	blockFailure := errors.New("could not save state.json")
	testCases := []struct {
		name                string
		change              func(fixture *simulationServiceFixture)
		blockError          error
		expectedErrorCode   string
		expectedExitCode    int
		expectedBlockReason string // "" means the phase is not blocked
	}{
		{name: "pass", change: func(*simulationServiceFixture) {}, expectedExitCode: 0},
		{name: "fail", change: simulationLoseFireSeven, expectedErrorCode: "simulation_failed", expectedExitCode: 6, expectedBlockReason: "L3 simulation failed: 1 assertion(s)"},
		{name: "unknown", change: simulationHarnessRefuses, expectedErrorCode: "simulation_inconclusive", expectedExitCode: 7, expectedBlockReason: "the harness refused the input: no_fire_times"},
		{name: "error_infra", change: simulationHarnessAborts, expectedErrorCode: "simulation_infra_error", expectedExitCode: 9},
		{name: "block fails", change: simulationLoseFireSeven, blockError: blockFailure, expectedExitCode: 1, expectedBlockReason: "L3 simulation failed: 1 assertion(s)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			testCase.change(fixture)
			fixture.phaseService.blockError = testCase.blockError

			run, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

			if run == nil || run.RunID != simulationTestRunID {
				t.Fatalf("expected the run back, got %+v", run)
			}
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (%v)", testCase.expectedExitCode, sharederrors.ExitCodeFor(err), err)
			}
			if testCase.blockError != nil && !errors.Is(err, testCase.blockError) {
				t.Errorf("expected the BlockPhase error unchanged, got %v", err)
			}
			if testCase.blockError == nil && simulationErrorCodeOf(err) != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, err)
			}
			simulationExpectBlock(t, fixture.phaseService, testCase.expectedBlockReason)
		})
	}
}

// simulationExpectBlock checks BlockPhase(simulate, reason) was called once with a reason containing the text, or
// not at all when expectedReason is "".
func simulationExpectBlock(t *testing.T, phaseService *simulationFakePhaseService, expectedReason string) {
	t.Helper()

	if expectedReason == "" {
		if len(phaseService.blockedPhases) != 0 {
			t.Errorf("expected no block, got %v", phaseService.blockReasons)
		}
		return
	}
	if !reflect.DeepEqual(phaseService.blockedPhases, []sharedmodels.ProjectPhase{sharedmodels.PhaseSimulate}) {
		t.Fatalf("expected one BlockPhase(simulate), got %v", phaseService.blockedPhases)
	}
	if !strings.Contains(phaseService.blockReasons[0], expectedReason) {
		t.Errorf("expected the block reason to contain %q, got %q", expectedReason, phaseService.blockReasons[0])
	}
}

// simulationLoseFireSeven makes only no_lost_items fail.
func simulationLoseFireSeven(fixture *simulationServiceFixture) {
	simulationDropFireFinished(7)(fixture.nodeRunner.outputs)
}

// simulationHarnessRefuses makes the harness exit 2 (layer unknown).
func simulationHarnessRefuses(fixture *simulationServiceFixture) {
	fixture.nodeRunner.exitCode = 2
	fixture.nodeRunner.stderr = "no_fire_times: the trigger has no fire times\n"
}

// simulationHarnessAborts makes the harness exit 1 (layer error_infra).
func simulationHarnessAborts(fixture *simulationServiceFixture) {
	fixture.nodeRunner.exitCode = 1
	fixture.nodeRunner.stderr = "boom\n"
}

// T26 (R29): FindLatestSimulation returns ErrSimulationNotFound (exit 3) before any run, ErrLoadingSimulation
// (exit 1) for a corrupt latest.json, and the newest run after a simulation.
func TestFindLatestSimulationReturnsNotFoundOrLoadingError(t *testing.T) {
	emptyFixture := newSimulationServiceFixture(t)
	corruptFixture := newSimulationServiceFixture(t)
	if err := corruptFixture.forgeStore.WriteFile(verifymodels.SimulationLatestFile, []byte("{")); err != nil {
		t.Fatalf("could not write latest.json: %v", err)
	}
	savedFixture := newSimulationServiceFixture(t)
	savedService := savedFixture.build()
	if _, _, err := savedService.Simulate(context.Background(), simulationDefaultRequest()); err != nil {
		t.Fatalf("could not simulate: %v", err)
	}

	_, emptyError := emptyFixture.build().FindLatestSimulation()
	_, corruptError := corruptFixture.build().FindLatestSimulation()
	latestRun, savedError := savedService.FindLatestSimulation()

	var notFoundError *simulateerrors.ErrSimulationNotFound
	if !errors.As(emptyError, &notFoundError) || sharederrors.ExitCodeFor(emptyError) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected ErrSimulationNotFound with exit 3, got %v", emptyError)
	}
	var loadingError *simulateerrors.ErrLoadingSimulation
	if !errors.As(corruptError, &loadingError) || sharederrors.ExitCodeFor(corruptError) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected ErrLoadingSimulation with exit 1, got %v", corruptError)
	}
	if savedError != nil || latestRun == nil || latestRun.RunID != simulationTestRunID {
		t.Errorf("expected the saved run, got %+v and %v", latestRun, savedError)
	}
}

// T46 (R29; finder E38): a latest.json that names a run without result.json, or a run id that is not a run id
// (such as ../../etc), is a loading error (exit 1), never a run read from outside sim/.
func TestFindLatestSimulationRejectsDanglingOrHostilePointer(t *testing.T) {
	for _, runID := range []string{"run-20261128T090000-ffffff", "../../etc"} {
		t.Run(runID, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			pointer := `{"schema_version":1,"run_id":"` + runID + `","created_at":"2026-11-28T09:00:00Z"}` + "\n"
			if err := fixture.forgeStore.WriteFile(verifymodels.SimulationLatestFile, []byte(pointer)); err != nil {
				t.Fatalf("could not write latest.json: %v", err)
			}

			run, err := fixture.build().FindLatestSimulation()

			var loadingError *simulateerrors.ErrLoadingSimulation
			if !errors.As(err, &loadingError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected ErrLoadingSimulation with exit 1, got %v", err)
			}
			if run != nil {
				t.Errorf("expected no run, got %+v", run)
			}
		})
	}
}

// The run and its layer result carry the target of the signed contract.
func TestSimulateCopiesTheSignedTarget(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}
	if err := fixture.projectStore.WriteFile("exports/agent-sdk/src/main.ts", []byte("// main\n")); err != nil {
		t.Fatal(err)
	}

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected a simulation, got %v", err)
	}
	run := fixture.savedRun(t, runID)
	if run.Target == nil || run.Target.Framework != "agent-sdk" || layer.Simulation.Target == nil || layer.Simulation.Target.Framework != "agent-sdk" {
		t.Errorf("run target = %+v, layer target = %+v; want agent-sdk in both", run.Target, layer.Simulation.Target)
	}
}
