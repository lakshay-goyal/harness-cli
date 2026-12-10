package bench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/verify"
)

// benchABPreflightTimeout is how long `<binary> version` may take before the arm counts as broken.
const benchABPreflightTimeout = 30 * time.Second

// benchABVersionMaxBytes is the longest version text kept, and the longest text the A/B run logs.
const benchABVersionMaxBytes = 200

// benchABVersionOutputLimit caps what `<binary> version` may print.
const benchABVersionOutputLimit = 4096

// benchABVersionArgument is the sub-command every Forge build answers with its version.
const benchABVersionArgument = "version"

// benchABArmParallelism is the S67 parallelism of one arm's run: it holds exactly one task.
const benchABArmParallelism = 1

// benchABLabelPrefix starts the S67 run label of each arm: "ab-baseline", "ab-candidate".
const benchABLabelPrefix = "ab-"

// BenchABService runs a paired A/B comparison of two Forge builds on ForgeBench.
type BenchABService interface {
	// RunAB runs every selected task with both binaries and applies the ship rule.
	// The request must already be validated. On must_not_ship, no_headline, cancelled and scoring
	// failures it returns the saved result together with the typed error.
	RunAB(ctx context.Context, request requests.BenchABRequest) (*benchmodels.ABResult, error)
}

// BenchABDependencies are everything NewBenchABService needs.
type BenchABDependencies struct {
	BenchRunner        BenchRunnerService        // S67
	AblatedBenchRunner AblatedBenchRunnerService // S75: runs an ablated candidate arm; nil = ablation not wired
	ScorecardService   BenchScorecardService     // S66
	ProcessRunner      processadapters.ProcessRunner
	ABResultRepository benchrepositories.ABResultRepository
	RandomSource       io.Reader // crypto/rand.Reader in production
	Logger             *slog.Logger
	CurrentTime        func() time.Time
}

type benchABService struct {
	benchRunner        BenchRunnerService
	ablatedBenchRunner AblatedBenchRunnerService
	scorecardService   BenchScorecardService
	processRunner      processadapters.ProcessRunner
	abResultRepository benchrepositories.ABResultRepository
	randomSource       io.Reader
	logger             *slog.Logger
	currentTime        func() time.Time
}

// NewBenchABService is the factory for BenchABService.
func NewBenchABService(dependencies BenchABDependencies) BenchABService {
	return &benchABService{
		benchRunner:        dependencies.BenchRunner,
		ablatedBenchRunner: dependencies.AblatedBenchRunner,
		scorecardService:   dependencies.ScorecardService,
		processRunner:      dependencies.ProcessRunner,
		abResultRepository: dependencies.ABResultRepository,
		randomSource:       dependencies.RandomSource,
		logger:             dependencies.Logger,
		currentTime:        dependencies.CurrentTime,
	}
}

// benchABPairRuns holds the S67 runs of the two arms of one pair (nil when an arm did not run).
type benchABPairRuns struct {
	baselineRun  *benchmodels.BenchRun
	candidateRun *benchmodels.BenchRun
}

// RunAB runs every selected task with both Forge builds in counterbalanced order and applies the ship rule.
func (service *benchABService) RunAB(ctx context.Context, request requests.BenchABRequest) (*benchmodels.ABResult, error) {
	// 0. Check the ablation and that this binary can run it, before anything is looked up (S75 R03).
	if err := guardBenchABAblationWired(request.Ablation, service.ablatedBenchRunner); err != nil {
		return nil, service.logABFailure("", err)
	}

	// 1. Check that both Forge builds answer `version`, baseline first, before anything runs.
	baselineArm, candidateArm, err := service.preflightBothArms(ctx, request)
	if err != nil {
		return nil, service.logABFailure("", err)
	}

	// 2. Load the tasks once and sort them by id, so both arms get the very same tasks.
	tasks, err := service.loadSortedTasks(request)
	if err != nil {
		return nil, err
	}

	// 3. Make the A/B run id and the result, with one pair per task in counterbalanced order.
	result, err := service.newABResult(request, baselineArm, candidateArm, tasks)
	if err != nil {
		return nil, service.logABFailure("", err)
	}
	startAttributes := []any{shared.LogKeyRunID, result.RunID, "pairs", len(result.Pairs), "workers", request.Workers}
	service.logger.Info("A/B run started", withBenchABAblationAttribute(startAttributes, result.Ablation)...)

	// 4. Run the pairs, at most request.Workers at once; the two arms of a pair run one after the other.
	pairRuns, err := service.runAllPairs(ctx, request, result, tasks)
	if err != nil {
		return nil, err
	}

	// Steps 5 to 8 all end in finishABRun, which labels an ablated run first and never lets it ship:
	// a ship or must_not_ship verdict becomes "ablated" with exit 6 (S75 R29, R30).
	// 5. A cancelled run publishes nothing.
	if ctx.Err() != nil {
		result.Verdict = benchmodels.ABVerdictCancelled
		return service.finishABRun(result, bencherrors.NewErrBenchABCancelled(result.RunID, result.ResultPath))
	}

	// 6. A pair with an arm that did not complete blocks the headline (fail closed).
	blockedTaskIDs, blockedReasons := findBlockedABPairs(result.Pairs)
	if len(blockedTaskIDs) > 0 {
		return service.finishABRun(result, markABRunNoHeadline(result, blockedTaskIDs, blockedReasons))
	}

	// 7. Score every arm's one-task run; a failed or blocked score also withholds the headline.
	scoring := service.scoreAllArms(ctx, request, result.Pairs, pairRuns)
	if scoring.failure != nil {
		return service.finishABRun(result, markABRunScoringFailed(result, scoring))
	}
	if len(scoring.blockedTaskIDs) > 0 {
		return service.finishABRun(result, markABRunNoHeadline(result, scoring.blockedTaskIDs, scoring.blockedReasons))
	}

	// 8. Compare the two headlines with the ship rule, then save the result as the last file
	//    (an ablated candidate is refused here, never shipped).
	return service.finishABRun(result, applyABShipRule(result, scoring))
}

// preflightBothArms checks the baseline build first, then the candidate build.
func (service *benchABService) preflightBothArms(ctx context.Context, request requests.BenchABRequest) (benchmodels.ABArm, benchmodels.ABArm, error) {
	baselineArm, err := service.preflightArm(ctx, benchmodels.ABArmBaseline, request.BaselineBinary)
	if err != nil {
		return benchmodels.ABArm{}, benchmodels.ABArm{}, err
	}
	candidateArm, err := service.preflightArm(ctx, benchmodels.ABArmCandidate, request.CandidateBinary)
	if err != nil {
		return benchmodels.ABArm{}, benchmodels.ABArm{}, err
	}
	return baselineArm, candidateArm, nil
}

// preflightArm resolves one arm's binary to an absolute path and checks that `<binary> version` answers.
func (service *benchABService) preflightArm(ctx context.Context, arm string, binaryPath string) (benchmodels.ABArm, error) {
	resolvedPath, err := service.processRunner.LookPath(binaryPath)
	if err != nil {
		return benchmodels.ABArm{}, bencherrors.NewErrBenchArmUnavailable(arm, binaryPath, "not found: "+err.Error(), err)
	}
	absolutePath, err := filepath.Abs(resolvedPath)
	if err != nil {
		return benchmodels.ABArm{}, bencherrors.NewErrBenchArmUnavailable(arm, binaryPath, "cannot make the path absolute: "+err.Error(), err)
	}

	versionRequest := processadapters.ProcessRequest{
		Command:        []string{absolutePath, benchABVersionArgument},
		Timeout:        benchABPreflightTimeout,
		MaxOutputBytes: benchABVersionOutputLimit,
	}
	versionResult, err := service.processRunner.Run(ctx, versionRequest)
	// A user's cancel is not a broken binary: it gets the cancel exit code (10), not exit 9.
	if ctx.Err() != nil {
		return benchmodels.ABArm{}, bencherrors.NewErrBenchABCancelled("", "")
	}
	if err != nil {
		return benchmodels.ABArm{}, bencherrors.NewErrBenchArmUnavailable(arm, absolutePath, benchABVersionRunFailure(err), err)
	}
	if err := guardBenchABVersionAnswered(arm, absolutePath, versionResult); err != nil {
		return benchmodels.ABArm{}, err
	}
	return benchmodels.ABArm{BinaryPath: absolutePath, Version: firstBenchABVersionLine(versionResult.Stdout)}, nil
}

// loadSortedTasks loads the tasks with S67's rules and sorts a copy by id. S67's errors come back unchanged
// and are not logged again, because S67 already logged them; only the A/B run's own refusal is logged here.
func (service *benchABService) loadSortedTasks(request requests.BenchABRequest) ([]benchmodels.BenchTask, error) {
	loadedTasks, err := service.benchRunner.LoadBenchTasks(request.TaskDirectory, request.Filter)
	if err != nil {
		return nil, err
	}
	if err := guardBenchABTasksSelected(loadedTasks, request); err != nil {
		return nil, service.logABFailure("", err)
	}
	sortedTasks := append([]benchmodels.BenchTask{}, loadedTasks...)
	sort.Slice(sortedTasks, func(first int, second int) bool {
		return sortedTasks[first].ID < sortedTasks[second].ID
	})
	return sortedTasks, nil
}

// newABResult makes the run id and the result that every later step fills in.
// Every arm starts as not_run, so an arm a cancel never reached keeps that status.
func (service *benchABService) newABResult(request requests.BenchABRequest, baselineArm benchmodels.ABArm, candidateArm benchmodels.ABArm, tasks []benchmodels.BenchTask) (*benchmodels.ABResult, error) {
	startedAt := service.currentTime().UTC()
	runID, err := deploy.NewLiveRunID(startedAt, service.randomSource)
	if err != nil {
		return nil, bencherrors.NewErrPreparingABRun(err)
	}

	taskIDs := []string{}
	for _, task := range tasks {
		taskIDs = append(taskIDs, task.ID)
	}
	pairs := verify.PlanPairs(taskIDs)
	for pairIndex := range pairs {
		pairs[pairIndex].Baseline = newNotRunABArmRun(pairs[pairIndex].Baseline.Order)
		pairs[pairIndex].Candidate = newNotRunABArmRun(pairs[pairIndex].Candidate.Order)
	}
	baselineFirstCount, candidateFirstCount := verify.CountFirstArms(pairs)

	return &benchmodels.ABResult{
		SchemaVersion:       benchmodels.CurrentABResultSchemaVersion,
		RunID:               runID,
		ResultPath:          benchrepositories.ABResultPath(request.OutputDirectory, runID),
		StartedAt:           startedAt,
		Baseline:            baselineArm,
		Candidate:           candidateArm,
		Ablation:            request.Ablation,
		TaskDirectory:       request.TaskDirectory,
		Filter:              request.Filter,
		OutputDirectory:     request.OutputDirectory,
		TaskTimeoutSeconds:  int(request.TaskTimeout / time.Second),
		Workers:             request.Workers,
		BaselineFirstCount:  baselineFirstCount,
		CandidateFirstCount: candidateFirstCount,
		Pairs:               pairs,
		Reasons:             []string{},
	}, nil
}

// runAllPairs runs every pair through RunBounded. Each job writes only its own pair slot, so no lock is needed.
// It returns S67's ErrInvalidInput when any arm's options were refused (R21); S67 already logged it.
func (service *benchABService) runAllPairs(ctx context.Context, request requests.BenchABRequest, result *benchmodels.ABResult, tasks []benchmodels.BenchTask) ([]benchABPairRuns, error) {
	pairRuns := make([]benchABPairRuns, len(result.Pairs))
	jobs := []func(context.Context) error{}
	for index := range result.Pairs {
		pairIndex := index
		jobs = append(jobs, func(jobContext context.Context) error {
			return service.runPair(jobContext, request, result, tasks[pairIndex], &result.Pairs[pairIndex], &pairRuns[pairIndex])
		})
	}
	jobErrors := shared.RunBounded(ctx, jobs, request.Workers)
	return pairRuns, firstBenchABInvalidInput(jobErrors)
}

// runPair runs the two arms of one pair one after the other, in the pair's counterbalanced order.
// An arm is not started once the run is cancelled; it stays not_run.
func (service *benchABService) runPair(ctx context.Context, request requests.BenchABRequest, result *benchmodels.ABResult, task benchmodels.BenchTask, pair *benchmodels.ABPair, pairRuns *benchABPairRuns) error {
	for _, arm := range verify.ArmOrder(pair.Index) {
		if ctx.Err() != nil {
			return nil //nolint:nilerr // a cancelled run stops starting arms; the caller reports the cancellation
		}
		options := newBenchABArmOptions(request, arm, benchABArmBinaryPath(result, arm))
		benchRun, runError := service.runArm(ctx, request, arm, options, task)
		if isBenchABInvalidInput(runError) {
			return runError
		}

		armRun := classifyABArmRun(ctx, task.ID, benchRun, runError)
		if arm == benchmodels.ABArmBaseline {
			armRun.Order = pair.Baseline.Order
			pair.Baseline = armRun
			pairRuns.baselineRun = benchRun
		} else {
			armRun.Order = pair.Candidate.Order
			pair.Candidate = armRun
			pairRuns.candidateRun = benchRun
		}
		service.logger.Info("A/B arm finished", "run_id", result.RunID, "task_id", task.ID, "arm", arm,
			"status", armRun.Status, "infra_reason", cutBenchABLogText(armRun.InfraReason))
	}
	return nil
}

// runArm runs one arm's one-task run: an ablated candidate through the ablated runner, every other arm through
// S67's RunTasks (S75 R04). The baseline is never ablated.
func (service *benchABService) runArm(ctx context.Context, request requests.BenchABRequest, arm string, options benchmodels.BenchRunOptions, task benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
	tasks := []benchmodels.BenchTask{task}
	if arm == benchmodels.ABArmCandidate && request.Ablation != "" {
		return service.ablatedBenchRunner.RunAblatedTasks(ctx, options, request.Ablation, tasks)
	}
	return service.benchRunner.RunTasks(ctx, options, tasks)
}

// newBenchABArmOptions builds the S67 options of one arm's one-task run (R05). An ablated candidate's label
// names the ablation: "ab-candidate-<name>" (S75 R04).
func newBenchABArmOptions(request requests.BenchABRequest, arm string, binaryPath string) benchmodels.BenchRunOptions {
	label := benchABLabelPrefix + arm
	if arm == benchmodels.ABArmCandidate {
		label = ABCandidateLabel(request.Ablation)
	}
	return benchmodels.BenchRunOptions{
		TasksDirectory:  request.TaskDirectory,
		Filter:          request.Filter,
		OutputDirectory: request.OutputDirectory,
		Parallelism:     benchABArmParallelism,
		TaskTimeout:     request.TaskTimeout,
		BinaryPath:      binaryPath,
		Label:           label,
	}
}

// benchABArmBinaryPath is the absolute binary of the given arm.
func benchABArmBinaryPath(result *benchmodels.ABResult, arm string) string {
	if arm == benchmodels.ABArmBaseline {
		return result.Baseline.BinaryPath
	}
	return result.Candidate.BinaryPath
}

// benchABScoring collects the S66 rows of both arms in pair order, the pairs a score blocked,
// and the first scoring failure.
type benchABScoring struct {
	baselineRows    []benchmodels.ScorecardTask
	candidateRows   []benchmodels.ScorecardTask
	blockedTaskIDs  []string
	blockedReasons  []string
	failure         error
	failedArm       string
	failedPairIndex int
}

// scoreAllArms scores each arm of each pair, in pair order, and stops at the first ScoreRun failure.
func (service *benchABService) scoreAllArms(ctx context.Context, request requests.BenchABRequest, pairs []benchmodels.ABPair, pairRuns []benchABPairRuns) benchABScoring {
	scoring := benchABScoring{}
	for pairIndex, pair := range pairs {
		baselineRow, err := service.scoreArm(ctx, request, pair.TaskID, pairRuns[pairIndex].baselineRun, "")
		if err != nil {
			return recordBenchABScoringFailure(scoring, benchmodels.ABArmBaseline, pair.Index, err)
		}
		candidateRow, err := service.scoreArm(ctx, request, pair.TaskID, pairRuns[pairIndex].candidateRun, request.Ablation)
		if err != nil {
			return recordBenchABScoringFailure(scoring, benchmodels.ABArmCandidate, pair.Index, err)
		}
		scoring.baselineRows = append(scoring.baselineRows, baselineRow)
		scoring.candidateRows = append(scoring.candidateRows, candidateRow)
		blockedArmTexts := blockedScorecardArmTexts(baselineRow, candidateRow)
		if len(blockedArmTexts) > 0 {
			scoring.blockedTaskIDs = append(scoring.blockedTaskIDs, pair.TaskID)
			scoring.blockedReasons = append(scoring.blockedReasons, benchABBlockedPairReason(pair, blockedArmTexts))
		}
	}
	return scoring
}

// scoreArm scores one arm's one-task run with S66 and returns the task's row (R09). ablation is the one the arm
// ran with ("" for the baseline), so S66 can check the task's events against it (S75 R28).
func (service *benchABService) scoreArm(ctx context.Context, request requests.BenchABRequest, taskID string, benchRun *benchmodels.BenchRun, ablation string) (benchmodels.ScorecardTask, error) {
	scoreRequest := ScoreRunRequest{
		RunDirectory:      benchrepositories.BenchRunFolder(request.OutputDirectory, benchRun.RunID),
		TasksDirectory:    request.TaskDirectory,
		TaskIDs:           []string{taskID},
		InfraBlockedTasks: BenchInfraBlockedTasks(benchRun),
		Ablation:          ablation,
	}
	scorecard, err := service.scorecardService.ScoreRun(ctx, scoreRequest)
	if err != nil {
		return benchmodels.ScorecardTask{}, err
	}
	return findScorecardRowOfTask(scorecard, taskID), nil
}

// recordBenchABScoringFailure keeps which arm of which pair could not be scored.
func recordBenchABScoringFailure(scoring benchABScoring, arm string, pairIndex int, err error) benchABScoring {
	scoring.failure = err
	scoring.failedArm = arm
	scoring.failedPairIndex = pairIndex
	return scoring
}

// finishABRun sets the finish time, saves ab_result.json as the run's last file and returns the result with
// the verdict's error. When the save fails the result is not returned: its path would point at nothing.
// An ablated run is labelled first and never ships (S75 R29, R30).
func (service *benchABService) finishABRun(result *benchmodels.ABResult, verdictError error) (*benchmodels.ABResult, error) {
	verdictError = applyAblationToResult(result, result.Ablation, verdictError)
	result.FinishedAt = service.currentTime().UTC()
	if err := service.abResultRepository.SaveABResult(result.OutputDirectory, result); err != nil {
		return nil, service.logABFailure(result.RunID, bencherrors.NewErrSavingABResult(err))
	}
	finishAttributes := []any{"run_id", result.RunID, "verdict", result.Verdict, "reason_count", len(result.Reasons)}
	service.logger.Info("A/B run finished", withBenchABAblationAttribute(finishAttributes, result.Ablation)...)
	if verdictError == nil {
		return result, nil
	}
	return result, service.logABFailure(result.RunID, verdictError)
}

// applyAblationToResult puts the ablation reason first, and turns a ship or must_not_ship verdict into "ablated"
// with ErrAblatedCandidateNotShippable (exit 6). Other verdicts keep their S70 error (S75 R29, R30).
// A run without an ablation is returned unchanged.
func applyAblationToResult(result *benchmodels.ABResult, ablation string, verdictError error) error {
	if ablation == "" {
		return verdictError
	}
	result.Reasons = append([]string{ablationReason(ablation)}, result.Reasons...)
	if result.Verdict != benchmodels.ABVerdictShip && result.Verdict != benchmodels.ABVerdictMustNotShip {
		return verdictError
	}
	result.Verdict = benchmodels.ABVerdictAblated
	return bencherrors.NewErrAblatedCandidateNotShippable(result.RunID, result.ResultPath, ablation, regressedMetricsOf(verdictError))
}

// ablationReason is the first reason of every ablated A/B run.
func ablationReason(name string) string {
	return fmt.Sprintf("candidate ran with ablation %q; an ablated candidate is never shipped", name)
}

// regressedMetricsOf returns the metrics an ErrCandidateMustNotShip names, or none for any other error.
func regressedMetricsOf(verdictError error) []string {
	var mustNotShipError *bencherrors.ErrCandidateMustNotShip
	if errors.As(verdictError, &mustNotShipError) {
		return mustNotShipError.RegressedMetrics
	}
	return []string{}
}

// withBenchABAblationAttribute adds "ablation" to a log line's attributes, only when the run has one (S75 R31).
func withBenchABAblationAttribute(attributes []any, ablation string) []any {
	if ablation == "" {
		return attributes
	}
	return append(attributes, "ablation", ablation)
}

// logABFailure logs a failure once, cut to 200 bytes so no long reason reaches the log, and returns it.
func (service *benchABService) logABFailure(runID string, err error) error {
	service.logger.Error("A/B run failed", "run_id", runID, "error", cutBenchABLogText(err.Error()))
	return err
}

// benchABVersionRunFailure says why `<binary> version` could not run: a timeout, or the runner's error.
func benchABVersionRunFailure(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "version timed out after " + benchABPreflightTimeout.String()
	}
	return "version could not run: " + err.Error()
}

// firstBenchABVersionLine is the first line of the version output, trimmed and cut to 200 bytes.
func firstBenchABVersionLine(stdout []byte) string {
	firstLine, _, _ := strings.Cut(string(stdout), "\n")
	return cutBenchABText(strings.TrimSpace(firstLine), benchABVersionMaxBytes)
}

// cutBenchABLogText cuts a text to 200 bytes before it is logged (R18).
func cutBenchABLogText(text string) string {
	return cutBenchABText(text, benchABVersionMaxBytes)
}

// cutBenchABText keeps at most maxBytes bytes of the text.
func cutBenchABText(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	return text[:maxBytes]
}
