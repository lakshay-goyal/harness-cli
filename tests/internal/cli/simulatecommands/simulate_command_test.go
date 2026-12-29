package simulatecommands_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	simulatecommands "harness_cli/internal/cli/simulatecommands"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/simulatedtos"
	"harness_cli/internal/mappers/simulatemappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
)

// simulateCommandRunID is the run id of every simulate command fixture.
const simulateCommandRunID = "run-20261128T090000-0a1b2c"

// simulateCommandFakeService returns a fixed run and error and remembers every request SimulatePhase got.
type simulateCommandFakeService struct {
	run              *verifymodels.SimulationRun
	err              error
	receivedRequests []requests.SimulateRequest
}

// Simulate is not used by the command.
func (service *simulateCommandFakeService) Simulate(ctx context.Context, request requests.SimulateRequest) (verifymodels.LayerResult, string, error) {
	return verifymodels.LayerResult{}, "", fmt.Errorf("Simulate must not be called by forge simulate")
}

// SimulatePhase remembers the request and returns the fixed run and error.
func (service *simulateCommandFakeService) SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	service.receivedRequests = append(service.receivedRequests, request)
	return service.run, service.err
}

// FindLatestSimulation is not used by the command.
func (service *simulateCommandFakeService) FindLatestSimulation() (*verifymodels.SimulationRun, error) {
	return nil, fmt.Errorf("FindLatestSimulation must not be called by forge simulate")
}

// simulateCommandPayloads are the posts of the §4.8 example, in order.
var simulateCommandPayloads = []string{`{"text":"Shipping notes for week 49"}`, `{"text":"Launch recap"}`, `{"text":"Friday thread"}`}

// simulateCommandPassingRun is a passing x-posting run with the given number of timeline entries.
func simulateCommandPassingRun(timelineEntries int) *verifymodels.SimulationRun {
	run := &verifymodels.SimulationRun{
		SchemaVersion: verifymodels.CurrentSimulationSchemaVersion,
		RunID:         simulateCommandRunID,
		Window:        "7d",
		TimeZone:      "Europe/London",
		Seed:          1,
		Layer: verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Simulation: &verifymodels.SimulationResult{RunID: simulateCommandRunID, Window: "7d", Ledger: map[string]string{
				"entries": "15", "external_writes": "15", "weekend_entries": "0", "duplicate_keys": "0", "entries_without_key": "0",
				"fires_planned": "15", "fires_succeeded": "15", "fires_failed": "0", "failures_notified": "0/0", "restarts": "0", "faults_injected": "",
			}},
			Notes: []string{"zone Europe/London · seed 1 · faults off"},
		},
		Assertions: []verifymodels.LedgerAssertionResult{
			{ID: verifymodels.AssertionNoDuplicateEffects, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass, Observed: "0 duplicate keys"},
			{ID: verifymodels.AssertionNoLostItems, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass, Observed: "15/15 fires finished"},
			{ID: verifymodels.AssertionFailuresNotified, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass, Observed: "0/0"},
			{ID: "SC1", Source: verifymodels.AssertionSourceCriterion, Text: "≤ 3 posts per weekday", Status: sharedmodels.CheckStatusPass, Observed: "max 3 per weekday"},
			{ID: "SC2", Source: verifymodels.AssertionSourceCriterion, Text: "exactly 15 posts on weekdays and 0 on weekends", Status: sharedmodels.CheckStatusPass, Observed: "15 on weekdays; 0 on weekends"},
		},
		Timeline:  []verifymodels.TimelineEntry{},
		CreatedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
	}
	for index := 0; index < timelineEntries; index++ {
		at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC).Add(time.Duration(index) * 4 * time.Hour)
		run.Timeline = append(run.Timeline, verifymodels.TimelineEntry{
			At: at, LocalTime: at.Format("Mon 02 Jan 15:04"), NodeID: "publish", Connector: "x", Operation: "posts.create",
			Effects: sharedmodels.EffectExternalWrite, PayloadPreview: simulateCommandPayloads[index%len(simulateCommandPayloads)],
		})
	}
	return run
}

// simulateCommandFailingRun is a run whose SC2 failed on a Saturday post, with a control character in a payload.
func simulateCommandFailingRun() *verifymodels.SimulationRun {
	run := simulateCommandPassingRun(2)
	run.Layer.Status = sharedmodels.CheckStatusFail
	run.Layer.Simulation.Ledger["weekend_entries"] = "1"
	run.Assertions[4] = verifymodels.LedgerAssertionResult{ID: "SC2", Source: verifymodels.AssertionSourceCriterion, Status: sharedmodels.CheckStatusFail,
		Observed: "15 on weekdays; 1 on weekends", Message: "Sat 05 Dec has 1 entry (expected 0)"}
	run.Timeline[1].PayloadPreview = "{\"text\":\"bad\x1bline\"}"
	return run
}

// simulateCommandNormalisedLine joins the words of a line with one space, so column padding does not matter.
func simulateCommandNormalisedLine(line string) string {
	return strings.Join(strings.Fields(line), " ")
}

// T28 (R34): with no flags the command sends 7d, faults off, seed 1, and prints the §4.8 text: header, counts,
// one line per timeline entry, the assertions, the L3 line and the next step; flags reach the request.
func TestSimulateCommandPrintsForecastAndAssertions(t *testing.T) {
	simulationService := &simulateCommandFakeService{run: simulateCommandPassingRun(3)}

	result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "")
	flagResult := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "", "--window", "36h", "--faults", "--seed", "42")

	if result.ExitCode != sharederrors.ExitCodeSuccess || flagResult.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d (%q) and %d (%q)", result.ExitCode, result.Stderr, flagResult.ExitCode, flagResult.Stderr)
	}
	expectedRequests := []requests.SimulateRequest{{Window: "7d", Faults: false, Seed: 1}, {Window: "36h", Faults: true, Seed: 42, ExplicitWindow: true}}
	if !reflect.DeepEqual(simulationService.receivedRequests, expectedRequests) {
		t.Errorf("expected requests %+v, got %+v", expectedRequests, simulationService.receivedRequests)
	}
	lines := strings.Split(strings.TrimSuffix(result.Stdout, "\n"), "\n")
	expectedStart := []string{
		"Simulation " + simulateCommandRunID + " · window 7d · zone Europe/London · seed 1 · faults off",
		"15 fires: 15 succeeded, 0 failed · 15 ledger entries · 0 duplicates · 0 on weekends",
		`On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {"text":"Shipping notes for week 49"}`,
		`On Mon 30 Nov 13:00 it would call x.posts.create (node publish): {"text":"Launch recap"}`,
		`On Mon 30 Nov 17:00 it would call x.posts.create (node publish): {"text":"Friday thread"}`,
		"Ledger assertions:",
	}
	if len(lines) != 13 || !reflect.DeepEqual(lines[:6], expectedStart) {
		t.Fatalf("expected the §4.8 text, got:\n%s", result.Stdout)
	}
	expectedAssertions := []string{
		"pass no_duplicate_effects 0 duplicate keys", "pass no_lost_items 15/15 fires finished", "pass failures_notified 0/0",
		"pass SC1 max 3 per weekday", "pass SC2 15 on weekdays; 0 on weekends",
	}
	for index, expectedAssertion := range expectedAssertions {
		line := lines[6+index]
		if !strings.HasPrefix(line, "  ") || simulateCommandNormalisedLine(line) != expectedAssertion {
			t.Errorf("expected assertion line %q, got %q", expectedAssertion, line)
		}
	}
	expectedEnd := []string{
		"L3 simulation: pass · files in .forge/sim/" + simulateCommandRunID + "/",
		`Next: review the outputs, then run "forge accept"`,
	}
	if !reflect.DeepEqual(lines[11:], expectedEnd) {
		t.Errorf("expected the last lines %q, got %q", expectedEnd, lines[11:])
	}
}

// T28 (R34, E31): text mode prints at most 50 timeline lines, then "… and <k> more in .forge/sim/<run-id>/ledger.jsonl".
func TestSimulateCommandCapsTheTimelineAtFiftyLines(t *testing.T) {
	simulationService := &simulateCommandFakeService{run: simulateCommandPassingRun(120)}

	result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and %q", result.ExitCode, result.Stderr)
	}
	timelineLines := 0
	for _, line := range strings.Split(result.Stdout, "\n") {
		if strings.HasPrefix(line, "On ") {
			timelineLines++
		}
	}
	if timelineLines != 50 {
		t.Errorf("expected 50 timeline lines, got %d", timelineLines)
	}
	expectedMore := "… and 70 more in .forge/sim/" + simulateCommandRunID + "/ledger.jsonl\n"
	if !strings.Contains(result.Stdout, expectedMore) {
		t.Errorf("expected %q, got:\n%s", expectedMore, result.Stdout)
	}
}

// T29 (R35, E31): --json prints one indented SimulationDTO with every timeline line and nothing else on stdout,
// also when the run failed.
func TestSimulateCommandWithJSONPrintsOneDTO(t *testing.T) {
	testCases := []struct {
		name             string
		run              *verifymodels.SimulationRun
		err              error
		expectedExitCode int
	}{
		{name: "passing run with 120 entries", run: simulateCommandPassingRun(120), expectedExitCode: sharederrors.ExitCodeSuccess},
		{name: "failing run", run: simulateCommandFailingRun(), err: &simulateerrors.ErrSimulationFailed{RunID: simulateCommandRunID, FailedAssertions: 1}, expectedExitCode: sharederrors.ExitCodeCheckFailed},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			simulationService := &simulateCommandFakeService{run: testCase.run, err: testCase.err}
			expectedJSON, err := json.MarshalIndent(simulatemappers.ToSimulationDTO(testCase.run), "", "  ")
			if err != nil {
				t.Fatalf("could not encode the expected DTO: %v", err)
			}

			result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "", "--json")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (%q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if strings.TrimRight(result.Stdout, "\n") != string(expectedJSON) {
				t.Errorf("expected:\n%s\ngot:\n%s", expectedJSON, result.Stdout)
			}
			var simulationDTO simulatedtos.SimulationDTO
			if err := json.Unmarshal([]byte(result.Stdout), &simulationDTO); err != nil {
				t.Fatalf("expected stdout to be one JSON value, got %v", err)
			}
			if len(simulationDTO.Timeline) != len(testCase.run.Timeline) {
				t.Errorf("expected all %d timeline lines, got %d", len(testCase.run.Timeline), len(simulationDTO.Timeline))
			}
		})
	}
}

// T30 (R02, R34, E01, E02): a window or seed that breaks the rules exits 2 naming the field, and the service is
// never called.
func TestSimulateCommandWithBadWindowExitsWithInvalidInput(t *testing.T) {
	testCases := []struct {
		name          string
		arguments     []string
		expectedField string
	}{
		{name: "0d", arguments: []string{"--window", "0d"}, expectedField: "window"},
		{name: "weeks", arguments: []string{"--window", "1w"}, expectedField: "window"},
		{name: "91d", arguments: []string{"--window", "91d"}, expectedField: "window"},
		{name: "seed -1", arguments: []string{"--seed", "-1"}, expectedField: "seed"},
		{name: "seed 4294967296", arguments: []string{"--seed", "4294967296"}, expectedField: "seed"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			simulationService := &simulateCommandFakeService{run: simulateCommandPassingRun(1)}

			result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", result.ExitCode)
			}
			if !strings.Contains(result.Stderr, testCase.expectedField) {
				t.Errorf("expected stderr to name %q, got %q", testCase.expectedField, result.Stderr)
			}
			if result.Stdout != "" || len(simulationService.receivedRequests) != 0 {
				t.Errorf("expected nothing printed and no service call, got %q and %d calls", result.Stdout, len(simulationService.receivedRequests))
			}
		})
	}
}

// T36 (R02; finder E02): a --seed that is not a number is rejected by flag parsing with exit 2 naming seed, not
// Cobra's exit 1, and the service is never called.
func TestSimulateCommandWithNonNumericSeedExitsWithInvalidInput(t *testing.T) {
	for _, seedArgument := range []string{"--seed=abc", "--seed="} {
		t.Run(seedArgument, func(t *testing.T) {
			simulationService := &simulateCommandFakeService{run: simulateCommandPassingRun(1)}

			result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(simulationService), "", seedArgument)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%q)", result.ExitCode, result.Stderr)
			}
			if !strings.Contains(result.Stderr, "seed") {
				t.Errorf("expected stderr to name seed, got %q", result.Stderr)
			}
			if len(simulationService.receivedRequests) != 0 {
				t.Errorf("expected no service call")
			}
		})
	}
}

// T36 (R02; review F07): a flag parse error names the request field (`seed` or `window`) in ErrInvalidInput, so
// --json consumers and errors.As callers see it; any other flag error keeps the field "flags".
func TestSimulateCommandFlagErrorNamesTheField(t *testing.T) {
	testCases := []struct {
		arguments     []string
		expectedField string
	}{
		{arguments: []string{"--seed=abc"}, expectedField: "seed"},
		{arguments: []string{"--window"}, expectedField: "window"},
		{arguments: []string{"--unknown"}, expectedField: "flags"},
	}
	for _, testCase := range testCases {
		t.Run(strings.Join(testCase.arguments, " "), func(t *testing.T) {
			simulationService := &simulateCommandFakeService{run: simulateCommandPassingRun(1)}
			simulateCommand := simulatecommands.NewSimulateCommand(simulationService)
			simulateCommand.SetArgs(testCase.arguments)
			simulateCommand.SetOut(io.Discard)
			simulateCommand.SetErr(io.Discard)

			err := simulateCommand.Execute()

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected ErrInvalidInput naming %q, got %#v", testCase.expectedField, err)
			}
			if len(simulationService.receivedRequests) != 0 {
				t.Errorf("expected no service call")
			}
		})
	}
}

// T31 (R36): a run returned with ErrSimulationFailed is printed first (failed messages indented four spaces,
// control characters as '?', no next-step line), then one error line, exit 6; an error without a run prints
// nothing on stdout.
func TestSimulateCommandPrintsRunThenReturnsFailure(t *testing.T) {
	failedService := &simulateCommandFakeService{run: simulateCommandFailingRun(), err: &simulateerrors.ErrSimulationFailed{RunID: simulateCommandRunID, FailedAssertions: 1}}
	notBuiltService := &simulateCommandFakeService{err: &simulateerrors.ErrSimulationNotBuilt{Path: "/tmp/my project/src/main.ts"}}

	failedResult := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(failedService), "")
	notBuiltResult := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(notBuiltService), "")

	if failedResult.ExitCode != sharederrors.ExitCodeCheckFailed {
		t.Errorf("expected exit 6, got %d", failedResult.ExitCode)
	}
	if !strings.HasPrefix(failedResult.Stdout, "Simulation "+simulateCommandRunID+" · window 7d") {
		t.Errorf("expected the forecast first, got:\n%s", failedResult.Stdout)
	}
	if !strings.Contains(failedResult.Stdout, "\n    Sat 05 Dec has 1 entry (expected 0)\n") {
		t.Errorf("expected the failed message indented four spaces, got:\n%s", failedResult.Stdout)
	}
	if !strings.Contains(failedResult.Stdout, `{"text":"bad?line"}`) || strings.ContainsRune(failedResult.Stdout, '\x1b') {
		t.Errorf("expected control characters replaced by '?', got:\n%q", failedResult.Stdout)
	}
	if strings.Contains(failedResult.Stdout, "Next:") {
		t.Errorf("expected no next-step line for a failed run")
	}
	if failedResult.Stderr != "Error: simulation "+simulateCommandRunID+" failed 1 ledger assertion(s)\n" {
		t.Errorf("expected one error line, got %q", failedResult.Stderr)
	}
	if notBuiltResult.ExitCode != sharederrors.ExitCodeGateNotPassed || notBuiltResult.Stdout != "" || !strings.Contains(notBuiltResult.Stderr, "build the workflow first (run_build)") {
		t.Errorf("expected exit 5, empty stdout and the build hint, got %d %q %q", notBuiltResult.ExitCode, notBuiltResult.Stdout, notBuiltResult.Stderr)
	}
}

// A note that the proof sheet and the layer both hold is printed once.
func TestSimulateCommandPrintsANoteOfTheProofSheetOnce(t *testing.T) {
	run := simulateCommandPassingRun(1)
	run.Proof = &verifymodels.ProofSheet{Product: "TypeScript project", Framework: "typescript", Notes: []string{"not tested: numbers"}}
	run.Layer.Notes = append(run.Layer.Notes, "not tested: numbers", "another note")

	result := clitest.RunCommand(t, simulatecommands.NewSimulateCommand(&simulateCommandFakeService{run: run}), "")

	if strings.Count(result.Stdout, "not tested: numbers") != 1 || !strings.Contains(result.Stdout, "Note: another note") {
		t.Errorf("expected each note once, got:\n%s", result.Stdout)
	}
}
