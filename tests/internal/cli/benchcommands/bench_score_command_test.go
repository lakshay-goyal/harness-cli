package benchcommands_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	benchcommands "harness_cli/internal/cli/benchcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/benchmodels"
)

// benchScoreCommandFakeService is a BenchScorecardService that returns a fixed scorecard and remembers the requests.
type benchScoreCommandFakeService struct {
	scorecard *benchmodels.Scorecard
	err       error
	requests  []types.ScoreRunRequest
}

// ScoreRun remembers the request and returns the fixed answer.
func (service *benchScoreCommandFakeService) ScoreRun(ctx context.Context, request types.ScoreRunRequest) (*benchmodels.Scorecard, error) {
	service.requests = append(service.requests, request)
	return service.scorecard, service.err
}

// benchScoreCommandRate builds a rate with its value, or a nil value for a zero denominator.
func benchScoreCommandRate(numerator int, denominator int) benchmodels.ScorecardRate {
	if denominator == 0 {
		return benchmodels.ScorecardRate{Numerator: numerator, Denominator: denominator}
	}
	value := float64(numerator) / float64(denominator)
	return benchmodels.ScorecardRate{Numerator: numerator, Denominator: denominator, Value: &value}
}

// benchScoreCommandSocialRow is the first §4.6 example row.
func benchScoreCommandSocialRow() benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{
		TaskID: "social-posting-x", Status: benchmodels.ScorecardTaskScored,
		HiddenRequirementRecall: benchScoreCommandRate(2, 3), QuestionsAsked: 4, GapRecall: benchScoreCommandRate(1, 1),
		GapPrecision: benchScoreCommandRate(1, 2), CitationSupport: benchScoreCommandRate(9, 10), SpecValidity: benchScoreCommandRate(2, 3),
		Verified: true, OracleChecks: benchScoreCommandRate(2, 2), OracleSuccess: true, CostUSD: 1.42, WallSeconds: 690, WithinLatencyTarget: true,
	}
}

// benchScoreCommandInvoicingRow is the second §4.6 example row: a false pass that ran over 15 minutes.
func benchScoreCommandInvoicingRow() benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{
		TaskID: "invoicing-monthly", Status: benchmodels.ScorecardTaskScored,
		HiddenRequirementRecall: benchScoreCommandRate(1, 1), QuestionsAsked: 0, GapRecall: benchScoreCommandRate(0, 0),
		GapPrecision: benchScoreCommandRate(0, 0), CitationSupport: benchScoreCommandRate(4, 4), SpecValidity: benchScoreCommandRate(3, 3),
		Verified: true, OracleChecks: benchScoreCommandRate(1, 2), OracleFailedCheckIDs: []string{"O2"}, FalsePass: true,
		CostUSD: 0.98, WallSeconds: 960,
	}
}

// benchScoreCommandExampleScorecard is the §4.6 example scorecard with a published headline.
func benchScoreCommandExampleScorecard() *benchmodels.Scorecard {
	return &benchmodels.Scorecard{
		SchemaVersion: benchmodels.CurrentScorecardSchemaVersion, RunDirectory: ".forge-bench/runs/run-20261128T090000-ab12cd",
		CitationCheck: benchmodels.ScorecardCitationCheckRun, Tasks: []benchmodels.ScorecardTask{benchScoreCommandSocialRow(), benchScoreCommandInvoicingRow()},
		BlockedTaskIDs: []string{}, HeadlinePublished: true,
		Headline: &benchmodels.ScorecardHeadline{
			TasksScored: 2, HiddenRequirementRecall: benchScoreCommandRate(3, 4), QuestionEfficiency: benchScoreCommandRate(3, 4),
			GapRecall: benchScoreCommandRate(1, 1), GapPrecision: benchScoreCommandRate(1, 2), CitationSupportRate: benchScoreCommandRate(13, 14),
			SpecValidityRate: benchScoreCommandRate(5, 6), VerifiedRate: benchScoreCommandRate(2, 2), OracleSuccessRate: benchScoreCommandRate(1, 2),
			FalsePassRate: benchScoreCommandRate(1, 2), TotalCostUSD: 2.40, MeanCostUSD: 1.20, MeanWallMinutes: 13.75, MaxWallMinutes: 16,
			LatencyTargetMetRate: benchScoreCommandRate(0, 0),
		},
	}
}

// benchScoreCommandExpectedRows are the two task lines of §4.6.
const benchScoreCommandExpectedRows = `social-posting-x: recall 2/3 · questions 4 · gaps found 1/1 · gap precision 1/2 · citations 9/10 · spec valid 2/3 · verified yes · oracle 2/2 pass · false pass no · $1.42 · 11.5 min
invoicing-monthly: recall 1/1 · questions 0 · gaps found 0/0 · gap precision 0/0 · citations 4/4 · spec valid 3/3 · verified yes · oracle 1/2 fail (O2) · false pass YES · $0.98 · 16.0 min (over 15 min)
`

// benchScoreCommandExpectedExample is the whole §4.6 example output.
const benchScoreCommandExpectedExample = `ForgeBench scorecard: .forge-bench/runs/run-20261128T090000-ab12cd (2 tasks: 2 scored, 0 blocked)
` + benchScoreCommandExpectedRows + `Hidden-requirement recall: 0.75 (3/4)
Question efficiency: 0.75 (3/4)
Gap recall: 1.00 (1/1)
Gap precision: 0.50 (1/2)
Citation support: 0.93 (13/14)
Spec validity on first emit: 0.83 (5/6)
Verified rate: 1.00 (2/2)
Oracle success: 0.50 (1/2)
False-pass rate: 0.50 (1/2)
Cost: $2.40 total, $1.20 per task
Wall time: 13.8 min mean, 16.0 min max
Under 15 min (easy tasks): n/a (0/0)
`

// T19 (R19, §4.6): the command prints the scorecard exactly, and the flags reach the request.
func TestBenchScoreCommandPrintsScorecard(t *testing.T) {
	t.Run("prints the example scorecard", func(t *testing.T) {
		fakeService := &benchScoreCommandFakeService{scorecard: benchScoreCommandExampleScorecard()}

		result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", ".forge-bench/runs/run-20261128T090000-ab12cd")

		if result.ExitCode != 0 || result.Stderr != "" {
			t.Fatalf("expected exit 0 and no error output, got %d and %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != benchScoreCommandExpectedExample {
			t.Errorf("expected:\n%s\ngot:\n%s", benchScoreCommandExpectedExample, result.Stdout)
		}
		expectedRequest := types.ScoreRunRequest{RunDirectory: ".forge-bench/runs/run-20261128T090000-ab12cd"}
		if len(fakeService.requests) != 1 || !reflect.DeepEqual(fakeService.requests[0], expectedRequest) {
			t.Errorf("expected one request %+v, got %+v", expectedRequest, fakeService.requests)
		}
	})
	t.Run("says why no oracle check is met", func(t *testing.T) {
		scorecard := benchScoreCommandExampleScorecard()
		scorecard.Tasks[1].OracleFailedCheckIDs = []string{"O1", "O2"}
		scorecard.Tasks[1].OracleChecks = benchScoreCommandRate(0, 2)
		scorecard.Tasks[1].OracleReason = "the simulation layer did not pass (fail)"
		fakeService := &benchScoreCommandFakeService{scorecard: scorecard}

		result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", "runs/r1")

		if !strings.Contains(result.Stdout, "oracle 0/2 fail (O1, O2: the simulation layer did not pass (fail)) · false pass YES") {
			t.Errorf("expected the reason next to the failed checks, got:\n%s", result.Stdout)
		}
	})
	t.Run("flags reach the request and a skipped check is printed as such", func(t *testing.T) {
		scorecard := benchScoreCommandExampleScorecard()
		scorecard.CitationCheck = benchmodels.ScorecardCitationCheckSkipped
		scorecard.Headline.CitationSupportRate = benchScoreCommandRate(0, 0)
		scorecard.Tasks[0].CitationSupport = benchScoreCommandRate(0, 0)
		fakeService := &benchScoreCommandFakeService{scorecard: scorecard}

		result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", "my runs/r1", "--tasks", "my tasks", "--task", "a", "--task", "b", "--skip-citation-check")

		if result.ExitCode != 0 {
			t.Fatalf("expected exit 0, got %d (%s)", result.ExitCode, result.Stderr)
		}
		expectedRequest := types.ScoreRunRequest{RunDirectory: "my runs/r1", TasksDirectory: "my tasks", TaskIDs: []string{"a", "b"}, SkipCitationCheck: true}
		if len(fakeService.requests) != 1 || !reflect.DeepEqual(fakeService.requests[0], expectedRequest) {
			t.Errorf("expected one request %+v, got %+v", expectedRequest, fakeService.requests)
		}
		if !strings.Contains(result.Stdout, "social-posting-x: recall 2/3 · questions 4 · gaps found 1/1 · gap precision 1/2 · citations skipped · spec valid 2/3") {
			t.Errorf("expected the task row to read 'citations skipped', got:\n%s", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "Citation support: not run\n") {
			t.Errorf("expected 'Citation support: not run', got:\n%s", result.Stdout)
		}
	})
	t.Run("a task without oracle checks prints oracle n/a", func(t *testing.T) {
		scorecard := benchScoreCommandExampleScorecard()
		scorecard.Tasks[0].OracleChecks = benchScoreCommandRate(0, 0)
		scorecard.Tasks[0].OracleSuccess = false
		fakeService := &benchScoreCommandFakeService{scorecard: scorecard}

		result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", "runs/r1")

		if result.ExitCode != 0 {
			t.Fatalf("expected exit 0, got %d (%s)", result.ExitCode, result.Stderr)
		}
		if !strings.Contains(result.Stdout, "verified yes · oracle n/a · false pass no") {
			t.Errorf("expected 'oracle n/a' for a task without checks, got:\n%s", result.Stdout)
		}
	})
	t.Run("a service error is returned with its exit code and nothing is printed", func(t *testing.T) {
		fakeService := &benchScoreCommandFakeService{err: bencherrors.NewErrScorecardTaskNotFound("ghost")}

		result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", "runs/r1", "--task", "ghost")

		if result.ExitCode != sharederrors.ExitCodeNotFound || result.Stdout != "" || strings.Count(result.Stderr, "Error:") != 1 {
			t.Errorf("expected exit 3, empty stdout and one error line, got %d, %q, %q", result.ExitCode, result.Stdout, result.Stderr)
		}
	})
}

// T20 (R19, E01, E05, D16): a withheld headline prints the rows and the withheld line, then exits 7; bad arguments exit 2.
func TestBenchScoreCommandWithheldHeadlineExitsBlocked(t *testing.T) {
	t.Run("withheld headline", func(t *testing.T) {
		scorecard := &benchmodels.Scorecard{
			SchemaVersion: benchmodels.CurrentScorecardSchemaVersion, RunDirectory: "runs/r1", CitationCheck: benchmodels.ScorecardCitationCheckRun,
			Tasks: []benchmodels.ScorecardTask{
				benchScoreCommandSocialRow(),
				{TaskID: "invoicing-monthly", Status: benchmodels.ScorecardTaskInfraBlocked, BlockedReason: "no_project_state"},
			},
			BlockedTaskIDs: []string{"invoicing-monthly"},
		}
		fakeService := &benchScoreCommandFakeService{scorecard: scorecard}
		expectedStdout := "ForgeBench scorecard: runs/r1 (2 tasks: 1 scored, 1 blocked)\n" +
			"social-posting-x: recall 2/3 · questions 4 · gaps found 1/1 · gap precision 1/2 · citations 9/10 · spec valid 2/3 · verified yes · oracle 2/2 pass · false pass no · $1.42 · 11.5 min\n" +
			"invoicing-monthly: BLOCKED (no_project_state)\n" +
			"Headline withheld: 1 task blocked by infrastructure (fail-closed).\n"

		result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", "runs/r1")

		if result.ExitCode != sharederrors.ExitCodeBlocked {
			t.Errorf("expected exit 7, got %d", result.ExitCode)
		}
		if result.Stdout != expectedStdout {
			t.Errorf("expected:\n%s\ngot:\n%s", expectedStdout, result.Stdout)
		}
		if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, "no headline published") {
			t.Errorf("expected one Error: line naming the blocked task, got %q", result.Stderr)
		}
	})
	t.Run("two blocked tasks use the plural form", func(t *testing.T) {
		scorecard := &benchmodels.Scorecard{
			SchemaVersion: benchmodels.CurrentScorecardSchemaVersion, RunDirectory: "runs/r1", CitationCheck: benchmodels.ScorecardCitationCheckRun,
			Tasks: []benchmodels.ScorecardTask{
				{TaskID: "task-a", Status: benchmodels.ScorecardTaskInfraBlocked, BlockedReason: "no_events"},
				{TaskID: "task-b", Status: benchmodels.ScorecardTaskInfraBlocked, BlockedReason: "no_project_state"},
			},
			BlockedTaskIDs: []string{"task-a", "task-b"},
		}
		fakeService := &benchScoreCommandFakeService{scorecard: scorecard}

		result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", "runs/r1")

		if result.ExitCode != sharederrors.ExitCodeBlocked {
			t.Errorf("expected exit 7, got %d", result.ExitCode)
		}
		if !strings.Contains(result.Stdout, "Headline withheld: 2 tasks blocked by infrastructure (fail-closed).\n") {
			t.Errorf("expected the plural withheld line, got:\n%s", result.Stdout)
		}
	})
	t.Run("the wrong number of arguments", func(t *testing.T) {
		for _, arguments := range [][]string{{}, {"runs/r1", "runs/r2"}} {
			fakeService := &benchScoreCommandFakeService{scorecard: benchScoreCommandExampleScorecard()}

			result := clitest.RunCommand(t, benchcommands.NewBenchScoreCommand(fakeService), "", arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, "invalid arguments") {
				t.Errorf("expected exit 2 and 'invalid arguments' for %v, got %d and %q", arguments, result.ExitCode, result.Stderr)
			}
			if len(fakeService.requests) != 0 || result.Stdout != "" {
				t.Errorf("the service must not be called and nothing printed for %v", arguments)
			}
		}
	})
}
