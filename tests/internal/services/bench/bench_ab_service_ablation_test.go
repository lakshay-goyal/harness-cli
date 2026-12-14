package bench_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// These tests cover the S75 ablation steps of bench_ab_service.go (there is no bench_ab_service_ablation.go; D39).

// ablationABCandidateLabel is the S67 label of an l1-only candidate arm (S75 R04).
const ablationABCandidateLabel = "ab-candidate-l1-only"

// ablationABReason is the reason an l1-only A/B run puts first (S75 R29).
const ablationABReason = `candidate ran with ablation "l1-only"; an ablated candidate is never shipped`

// ablationABRunnerCall is one recorded RunAblatedTasks call.
type ablationABRunnerCall struct {
	options  benchmodels.BenchRunOptions
	ablation string
	taskIDs  []string
}

// ablationFakeAblatedBenchRunner is S75's AblatedBenchRunnerService for the A/B tests: it records every call under a
// lock (pairs may run on several workers) and plays the same scripted arm steps as S70's fake runner.
type ablationFakeAblatedBenchRunner struct {
	mutex sync.Mutex
	steps map[string]benchABArmStep
	calls []ablationABRunnerCall
}

// RunAblatedTasks records the call and returns the scripted run of this arm and task.
func (runner *ablationFakeAblatedBenchRunner) RunAblatedTasks(ctx context.Context, options benchmodels.BenchRunOptions, ablation string, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
	taskIDs := []string{}
	for _, task := range tasks {
		taskIDs = append(taskIDs, task.ID)
	}
	runner.mutex.Lock()
	runner.calls = append(runner.calls, ablationABRunnerCall{options: options, ablation: ablation, taskIDs: taskIDs})
	step := runner.steps[benchABStepKey(options.Label, ablationFirstTaskIDOf(taskIDs))]
	runner.mutex.Unlock()
	if len(tasks) == 0 {
		return nil, bencherrors.NewErrNoBenchTasks(options.Filter, "embedded tasks")
	}
	if ctx.Err() != nil {
		return benchABCancelledRun(options, tasks[0].ID)
	}
	return benchABScriptedRun(options, tasks[0].ID, step)
}

// callCount returns how many calls were recorded.
func (runner *ablationFakeAblatedBenchRunner) callCount() int {
	runner.mutex.Lock()
	defer runner.mutex.Unlock()
	return len(runner.calls)
}

// ablationFirstTaskIDOf returns the first id, or "".
func ablationFirstTaskIDOf(taskIDs []string) string {
	if len(taskIDs) == 0 {
		return ""
	}
	return taskIDs[0]
}

// ablationNewABRunner is an ablated runner fake with no scripted steps (every arm completes).
func ablationNewABRunner() *ablationFakeAblatedBenchRunner {
	return &ablationFakeAblatedBenchRunner{steps: map[string]benchABArmStep{}}
}

// ablationNewABService builds the real A/B service on the world's fakes plus the ablated runner (nil = not wired).
func ablationNewABService(world *benchABTestWorld, ablatedRunner types.AblatedBenchRunnerService) types.BenchABService {
	return bench.NewBenchABService(types.BenchABDependencies{
		BenchRunner:        world.benchRunner,
		AblatedBenchRunner: ablatedRunner,
		ScorecardService:   world.scorecardService,
		ProcessRunner:      world.processRunner,
		ABResultRepository: benchrepositories.NewABResultRepository(world.resultStore),
		RandomSource:       world.randomSource,
		Logger:             world.logger,
		CurrentTime:        testutil.FixedClock(),
	})
}

// ablationABRequest is the fixture request with an ablation.
func ablationABRequest(ablation string) requests.BenchABRequest {
	request := benchABRequest()
	request.Ablation = ablation
	return request
}

// T30 (S75 R03, D15, E02, E10): RunAB checks the ablation before the preflight: an unknown name is exit 2 and a
// missing ablated runner is exit 1 (the name check wins when both apply); nothing is run, looked up or written.
func TestRunABChecksTheAblationBeforePreflight(t *testing.T) {
	testCases := []struct {
		name             string
		ablation         string
		wired            bool
		expectedExitCode int
	}{
		{name: "unknown name (E02)", ablation: "no-tests", wired: true, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "unknown name with no runner wired (E10)", ablation: "No-Research", wired: false, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "known name with no runner wired", ablation: "l1-only", wired: false, expectedExitCode: sharederrors.ExitCodeInternalError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a", "task-b")
			ablatedRunner := ablationNewABRunner()
			var wiredRunner types.AblatedBenchRunnerService
			if testCase.wired {
				wiredRunner = ablatedRunner
			}

			result, err := ablationNewABService(world, wiredRunner).RunAB(context.Background(), ablationABRequest(testCase.ablation))

			if result != nil {
				t.Errorf("expected no result, got %+v", result)
			}
			benchABRequireExitCode(t, err, testCase.expectedExitCode)
			if testCase.expectedExitCode == sharederrors.ExitCodeInvalidInput {
				ablationRequireInvalidAblation(t, err)
			} else {
				var notAvailableError *bencherrors.ErrAblationNotAvailable
				if !errors.As(err, &notAvailableError) || notAvailableError.Ablation != testCase.ablation {
					t.Errorf("expected ErrAblationNotAvailable naming %q, got %v", testCase.ablation, err)
				}
			}
			benchABRequireNothingRan(t, world)
			if ablatedRunner.callCount() != 0 || len(world.processRunner.requests) != 0 || len(world.processRunner.lookPathed) != 0 || len(world.benchRunner.loadCalls) != 0 {
				t.Errorf("expected no preflight, task load or arm, got lookups %v, loads %v", world.processRunner.lookPathed, world.benchRunner.loadCalls)
			}
		})
	}
}

// T31 (S75 R04, R28, D02, E08; finder E09, E14): with an ablation the baseline arms run through RunTasks with
// "ab-baseline" and the candidate arms through RunAblatedTasks with "ab-candidate-<name>" and the S70 options;
// ScoreRun gets the ablation for candidate runs only; with four workers no flag or label leaks into a baseline
// arm; without an ablation the ablated runner is never called, even when none is wired.
func TestRunABAppliesTheAblationToTheCandidateArmOnly(t *testing.T) {
	t.Run("one worker", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		ablatedRunner := ablationNewABRunner()

		result, _ := ablationNewABService(world, ablatedRunner).RunAB(context.Background(), ablationABRequest("l1-only"))

		benchABRequireResult(t, result)
		if result.Ablation != "l1-only" {
			t.Errorf("expected ABResult.Ablation l1-only, got %q", result.Ablation)
		}
		if len(world.benchRunner.calls) != 2 || ablatedRunner.callCount() != 2 {
			t.Fatalf("expected two baseline and two ablated calls, got %d and %d", len(world.benchRunner.calls), ablatedRunner.callCount())
		}
		for _, call := range world.benchRunner.calls {
			if call.options.Label != benchABBaselineLabel || call.options.BinaryPath != benchABBaselinePath {
				t.Errorf("expected only baseline arms through RunTasks, got %+v", call.options)
			}
		}
		for _, call := range ablatedRunner.calls {
			expectedOptions := benchmodels.BenchRunOptions{
				TasksDirectory: benchABTasksDirectory, Filter: benchABFilter, OutputDirectory: benchABOutputDirectory,
				Parallelism: 1, TaskTimeout: benchABTaskTimeout, BinaryPath: benchABCandidatePath, Label: ablationABCandidateLabel,
			}
			if call.options != expectedOptions || call.ablation != "l1-only" || len(call.taskIDs) != 1 {
				t.Errorf("expected the candidate options %+v with l1-only and one task, got %+v", expectedOptions, call)
			}
		}
		if len(world.scorecardService.requests) != 4 {
			t.Fatalf("expected four ScoreRun calls, got %d", len(world.scorecardService.requests))
		}
		for _, scoreRequest := range world.scorecardService.requests {
			isCandidate := strings.Contains(scoreRequest.RunDirectory, ablationABCandidateLabel)
			if isCandidate && scoreRequest.Ablation != "l1-only" {
				t.Errorf("expected the candidate run %s scored with l1-only, got %q", scoreRequest.RunDirectory, scoreRequest.Ablation)
			}
			if !isCandidate && scoreRequest.Ablation != "" {
				t.Errorf("expected the baseline run %s scored without an ablation, got %q", scoreRequest.RunDirectory, scoreRequest.Ablation)
			}
		}
	})

	t.Run("four workers keep the arms apart (E08)", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b", "task-c", "task-d")
		world.benchRunner.recordNothing = true
		world.scorecardService.recordNothing = true
		ablatedRunner := ablationNewABRunner()
		request := ablationABRequest("l1-only")
		request.Workers = 4

		result, _ := ablationNewABService(world, ablatedRunner).RunAB(context.Background(), request)

		benchABRequireResult(t, result)
		if ablatedRunner.callCount() != 4 {
			t.Fatalf("expected one ablated call per pair, got %d", ablatedRunner.callCount())
		}
		for _, call := range ablatedRunner.calls {
			if call.ablation != "l1-only" || call.options.Label != ablationABCandidateLabel || call.options.BinaryPath != benchABCandidatePath {
				t.Errorf("expected only candidate arms ablated, got %+v", call)
			}
		}
		for _, pair := range result.Pairs {
			if pair.Baseline.BenchRunID != benchABArmRunID(benchABBaselineLabel, pair.TaskID) || pair.Candidate.BenchRunID != benchABArmRunID(ablationABCandidateLabel, pair.TaskID) {
				t.Errorf("pair %d: expected baseline and ablated candidate runs, got %+v", pair.Index, pair)
			}
		}
	})

	t.Run("blank ablation never uses the ablated runner", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		ablatedRunner := ablationNewABRunner()

		result, err := ablationNewABService(world, ablatedRunner).RunAB(context.Background(), ablationABRequest(""))

		if err != nil {
			t.Fatalf("expected the S70 ship run, got %v", err)
		}
		if ablatedRunner.callCount() != 0 || len(world.benchRunner.calls) != 4 || result.Verdict != benchmodels.ABVerdictShip || result.Ablation != "" {
			t.Errorf("expected four RunTasks calls, a ship verdict and no ablation, got %d ablated calls, %+v", ablatedRunner.callCount(), result)
		}
		for _, call := range world.benchRunner.calls {
			if call.options.Label != benchABBaselineLabel && call.options.Label != benchABCandidateLabel {
				t.Errorf("expected the S70 labels, got %q", call.options.Label)
			}
		}
	})

	t.Run("blank ablation with no ablated runner wired (finder E09)", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")

		result, err := ablationNewABService(world, nil).RunAB(context.Background(), ablationABRequest(""))

		if err != nil || result == nil || result.Verdict != benchmodels.ABVerdictShip {
			t.Errorf("expected the S70 ship run without an ablated runner, got %+v %v", result, err)
		}
	})
}

// T32 (S75 R29, D12, E04): an ablated run that would ship or must not ship gets the verdict "ablated", the ablation
// reason first (then S70's regressed-metric reasons), keeps its headline, saves ablation and verdict, and returns
// ErrAblatedCandidateNotShippable (exit 6) naming the regressed metrics.
func TestRunABWithAblationNeverShips(t *testing.T) {
	testCases := []struct {
		name                string
		costIncrease        float64
		expectedMetrics     []string
		expectedReasonCount int
	}{
		{name: "would ship (E04)", costIncrease: 0, expectedMetrics: []string{}, expectedReasonCount: 1},
		{name: "must not ship", costIncrease: 0.01, expectedMetrics: []string{"total_cost_usd", "mean_cost_usd"}, expectedReasonCount: 3},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a", "task-b")
			world.scorecardService.candidateCostIncrease = testCase.costIncrease

			result, err := ablationNewABService(world, ablationNewABRunner()).RunAB(context.Background(), ablationABRequest("l1-only"))

			var notShippableError *bencherrors.ErrAblatedCandidateNotShippable
			if !errors.As(err, &notShippableError) {
				t.Fatalf("expected ErrAblatedCandidateNotShippable, got %v", err)
			}
			benchABRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
			if notShippableError.Ablation != "l1-only" || notShippableError.RunID != benchABRunID || notShippableError.ResultPath != benchABResultPath ||
				len(notShippableError.RegressedMetrics) != len(testCase.expectedMetrics) {
				t.Errorf("expected the error to name l1-only, the run and metrics %v, got %+v", testCase.expectedMetrics, notShippableError)
			}
			for index, metric := range testCase.expectedMetrics {
				if index < len(notShippableError.RegressedMetrics) && notShippableError.RegressedMetrics[index] != metric {
					t.Errorf("expected metric %d %q, got %v", index, metric, notShippableError.RegressedMetrics)
				}
			}
			benchABRequireResult(t, result)
			if result.Verdict != benchmodels.ABVerdictAblated || result.Ablation != "l1-only" || result.Headline == nil {
				t.Fatalf("expected verdict ablated with a headline, got %+v", result)
			}
			if len(result.Reasons) != testCase.expectedReasonCount || result.Reasons[0] != ablationABReason {
				t.Errorf("expected %d reasons starting with the ablation reason, got %q", testCase.expectedReasonCount, result.Reasons)
			}
			if testCase.expectedReasonCount == 3 && !strings.HasPrefix(result.Reasons[1], "total_cost_usd regressed: ") {
				t.Errorf("expected the S70 reasons after the ablation reason, got %q", result.Reasons)
			}
			savedResult := benchABReadSavedResult(t, world.resultStore)
			if savedResult.Verdict != "ablated" || savedResult.Ablation != "l1-only" || !reflect.DeepEqual(savedResult.Reasons, result.Reasons) {
				t.Errorf("expected the saved result to hold ablated, l1-only and the reasons, got %q %q %q", savedResult.Verdict, savedResult.Ablation, savedResult.Reasons)
			}
			if benchmodels.ABVerdictAblated != "ablated" {
				t.Errorf("expected the verdict constant ablated, got %q", benchmodels.ABVerdictAblated)
			}
		})
	}
}

// T33 (S75 R30, R34, E05, E06, E07; finder E11): an ablated run that is blocked, cancelled or fails scoring keeps
// the S70 verdict and error, with the ablation reason first in the saved result; an older candidate binary that
// rejects --ablation blocks the pair (no_headline, exit 6); a failed save is still ErrSavingABResult (exit 1).
func TestRunABWithAblationKeepsBlockedCancelledAndScoringVerdicts(t *testing.T) {
	testCases := []struct {
		name             string
		change           func(world *benchABTestWorld, ablatedRunner *ablationFakeAblatedBenchRunner, cancel context.CancelFunc)
		expectedVerdict  string
		expectedExitCode int
		checkError       func(t *testing.T, err error)
	}{
		{
			name: "blocked pair (E05)",
			change: func(world *benchABTestWorld, ablatedRunner *ablationFakeAblatedBenchRunner, cancel context.CancelFunc) {
				ablatedRunner.steps[benchABStepKey(ablationABCandidateLabel, "task-b")] = benchABArmStep{status: benchmodels.BenchTaskStatusErrorInfra, infraReason: benchmodels.BenchInfraReasonTimeout}
			},
			expectedVerdict: benchmodels.ABVerdictNoHeadline, expectedExitCode: sharederrors.ExitCodeCheckFailed,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var noHeadlineError *bencherrors.ErrABNoHeadline
				if !errors.As(err, &noHeadlineError) {
					t.Errorf("expected ErrABNoHeadline, got %v", err)
				}
			},
		},
		{
			name: "older candidate rejects --ablation and exits 1 (E07)",
			change: func(world *benchABTestWorld, ablatedRunner *ablationFakeAblatedBenchRunner, cancel context.CancelFunc) {
				for _, taskID := range []string{"task-a", "task-b"} {
					ablatedRunner.steps[benchABStepKey(ablationABCandidateLabel, taskID)] = benchABArmStep{status: benchmodels.BenchTaskStatusErrorInfra, infraReason: benchmodels.BenchInfraReasonInternalError}
				}
			},
			expectedVerdict: benchmodels.ABVerdictNoHeadline, expectedExitCode: sharederrors.ExitCodeCheckFailed,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var noHeadlineError *bencherrors.ErrABNoHeadline
				if !errors.As(err, &noHeadlineError) || len(noHeadlineError.BlockedTaskIDs) != 2 {
					t.Errorf("expected ErrABNoHeadline for both tasks, got %v", err)
				}
			},
		},
		{
			name: "cancelled (E06)",
			change: func(world *benchABTestWorld, ablatedRunner *ablationFakeAblatedBenchRunner, cancel context.CancelFunc) {
				world.benchRunner.cancelRunContext = cancel
				world.benchRunner.steps[benchABStepKey(benchABBaselineLabel, "task-a")] = benchABArmStep{cancelRun: true}
			},
			expectedVerdict: benchmodels.ABVerdictCancelled, expectedExitCode: sharederrors.ExitCodeCancelled,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var cancelledError *bencherrors.ErrBenchABCancelled
				if !errors.As(err, &cancelledError) {
					t.Errorf("expected ErrBenchABCancelled, got %v", err)
				}
			},
		},
		{
			name: "scoring fails (E06)",
			change: func(world *benchABTestWorld, ablatedRunner *ablationFakeAblatedBenchRunner, cancel context.CancelFunc) {
				world.scorecardService.failingRunFolders[benchABArmRunFolder(ablationABCandidateLabel, "task-a")] = errors.New("run.json is unreadable")
			},
			expectedVerdict: benchmodels.ABVerdictNoHeadline, expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var scoringError *bencherrors.ErrBenchABScoringFailed
				if !errors.As(err, &scoringError) {
					t.Errorf("expected ErrBenchABScoringFailed, got %v", err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newBenchABTestWorld("task-a", "task-b")
			ablatedRunner := ablationNewABRunner()
			runContext, cancelRunContext := context.WithCancel(context.Background())
			defer cancelRunContext()
			testCase.change(world, ablatedRunner, cancelRunContext)

			result, err := ablationNewABService(world, ablatedRunner).RunAB(runContext, ablationABRequest("l1-only"))

			testCase.checkError(t, err)
			benchABRequireExitCode(t, err, testCase.expectedExitCode)
			benchABRequireResult(t, result)
			if result.Verdict != testCase.expectedVerdict || result.Ablation != "l1-only" {
				t.Errorf("expected verdict %s with ablation l1-only, got %q %q", testCase.expectedVerdict, result.Verdict, result.Ablation)
			}
			if len(result.Reasons) == 0 || result.Reasons[0] != ablationABReason {
				t.Errorf("expected the ablation reason first, got %q", result.Reasons)
			}
			savedResult := benchABReadSavedResult(t, world.resultStore)
			if savedResult.Verdict != testCase.expectedVerdict || len(savedResult.Reasons) == 0 || savedResult.Reasons[0] != ablationABReason {
				t.Errorf("expected the saved result to keep the verdict and the reason first, got %q %q", savedResult.Verdict, savedResult.Reasons)
			}
		})
	}

	t.Run("saving fails", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		world.resultStore = testutil.FailingFileStore{}

		_, err := ablationNewABService(world, ablationNewABRunner()).RunAB(context.Background(), ablationABRequest("l1-only"))

		var savingError *bencherrors.ErrSavingABResult
		if !errors.As(err, &savingError) {
			t.Fatalf("expected ErrSavingABResult, got %v", err)
		}
		benchABRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	})
}

// T34 (S75 R31, E03): the start and verdict log lines carry ablation=<name>; without an ablation no line has an
// "ablation" key.
func TestRunABLogsTheAblationOnStartAndVerdict(t *testing.T) {
	t.Run("with an ablation", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		var logOutput bytes.Buffer
		world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))

		_, _ = ablationNewABService(world, ablationNewABRunner()).RunAB(context.Background(), ablationABRequest("l1-only"))

		ablationRequireLogLine(t, &logOutput, `msg="A/B run started"`, "ablation=l1-only")
		ablationRequireLogLine(t, &logOutput, `msg="A/B run finished"`, "verdict=ablated", "ablation=l1-only")
	})

	t.Run("without an ablation", func(t *testing.T) {
		world := newBenchABTestWorld("task-a", "task-b")
		var logOutput bytes.Buffer
		world.logger = slog.New(slog.NewTextHandler(&logOutput, nil))

		_, err := ablationNewABService(world, nil).RunAB(context.Background(), ablationABRequest(""))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if strings.Contains(logOutput.String(), "ablation") {
			t.Errorf("expected no ablation key in the log, got:\n%s", logOutput.String())
		}
	})
}

// T46 (S75 R33, D10; finder E15): an ab_result.json written before S75 (no "ablation" key) still loads with a
// blank ablation, and an unablated result encodes with no "ablation" key.
func TestABResultWithoutAblationKeepsTheS70Shape(t *testing.T) {
	oldFile := `{"schema_version":1,"run_id":"run-20261128T090000-a1b2c3","verdict":"ship","reasons":[]}`

	var decoded benchmodels.ABResult
	decodeError := json.Unmarshal([]byte(oldFile), &decoded)
	encoded, encodeError := json.Marshal(benchmodels.ABResult{SchemaVersion: 1, RunID: benchABRunID, Verdict: benchmodels.ABVerdictShip})

	if decodeError != nil || decoded.Ablation != "" || decoded.Verdict != benchmodels.ABVerdictShip {
		t.Errorf("expected the old file to load with a blank ablation, got %+v %v", decoded, decodeError)
	}
	if encodeError != nil || strings.Contains(string(encoded), `"ablation"`) {
		t.Errorf("expected no ablation key, got %s %v", encoded, encodeError)
	}
}
