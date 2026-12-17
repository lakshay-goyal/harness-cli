package bench

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// benchABNotRunReason is the infra reason of an arm a cancel kept from running.
const benchABNotRunReason = "cancelled"

// benchABMissingScorecardRowReason blocks an arm whose S66 scorecard has no row for its task (fail closed).
const benchABMissingScorecardRowReason = "scorecard has no row for the task"

// guardBenchABVersionAnswered refuses an arm whose `version` exited non-zero or printed a blank first line.
func guardBenchABVersionAnswered(arm string, absolutePath string, versionResult types.ProcessResult) error {
	if versionResult.ExitCode != 0 {
		reason := fmt.Sprintf("version exited %d", versionResult.ExitCode)
		return bencherrors.NewErrBenchArmUnavailable(arm, absolutePath, reason, nil)
	}
	if firstBenchABVersionLine(versionResult.Stdout) == "" {
		return bencherrors.NewErrBenchArmUnavailable(arm, absolutePath, "version printed nothing", nil)
	}
	return nil
}

// guardBenchABTasksSelected refuses an empty task list, so an A/B run with zero pairs can never ship.
func guardBenchABTasksSelected(tasks []benchmodels.BenchTask, request requests.BenchABRequest) error {
	if len(tasks) > 0 {
		return nil
	}
	source := request.TaskDirectory
	if source == "" {
		source = benchEmbeddedTaskSource
	}
	return bencherrors.NewErrNoBenchTasks(request.Filter, source)
}

// newNotRunABArmRun is an arm that has not run (yet), with its place in the pair's order.
func newNotRunABArmRun(order int) benchmodels.ABArmRun {
	return benchmodels.ABArmRun{Order: order, Status: benchmodels.ABArmStatusNotRun, InfraReason: benchABNotRunReason}
}

// isBenchABInvalidInput reports whether S67 refused the arm's options (R21).
func isBenchABInvalidInput(err error) bool {
	var invalidInputError *sharederrors.ErrInvalidInput
	return errors.As(err, &invalidInputError)
}

// firstBenchABInvalidInput returns the first refused-options error of the pair jobs, in pair order, or nil.
// Other job errors are the context error of pairs a cancel skipped; the cancel check handles those.
func firstBenchABInvalidInput(jobErrors []error) error {
	for _, jobError := range jobErrors {
		if isBenchABInvalidInput(jobError) {
			return jobError
		}
	}
	return nil
}

// classifyABArmRun turns what RunTasks returned into the arm's status (R07, R16). Every task run of the
// task (one per combination, model and repetition) must be completed and identified; anything else is
// error_infra, never a pass or a fail.
func classifyABArmRun(ctx context.Context, taskID string, benchRun *benchmodels.BenchRun, runError error) benchmodels.ABArmRun {
	if benchABArmWasCancelled(ctx, benchRun, runError) {
		return newNotRunABArmRun(0)
	}
	if benchRun == nil {
		return newErrorInfraABArmRun("", benchABRunErrorText(runError, "the bench runner returned no run"))
	}
	if len(benchRun.Tasks) == 0 {
		return newErrorInfraABArmRun(benchRun.RunID, "expected at least 1 task, got 0")
	}
	if len(benchRun.Tasks) > 1 {
		if reason := duplicateBenchABTaskRunReason(benchRun.Tasks); reason != "" {
			return newErrorInfraABArmRun(benchRun.RunID, reason)
		}
	}
	for _, taskRun := range benchRun.Tasks {
		if taskRun.TaskID != taskID {
			return newErrorInfraABArmRun(benchRun.RunID, fmt.Sprintf("expected task %s, got %s", taskID, taskRun.TaskID))
		}
		if taskRun.Status != benchmodels.BenchTaskStatusCompleted {
			armRun := newErrorInfraABArmRun(benchRun.RunID, benchABTaskInfraReason(taskRun, runError))
			armRun.TaskFolder = taskRun.TaskFolder
			return armRun
		}
	}
	taskFolder := ""
	if len(benchRun.Tasks) == 1 {
		taskFolder = benchRun.Tasks[0].TaskFolder
	}
	return benchmodels.ABArmRun{Status: string(benchmodels.BenchTaskStatusCompleted), BenchRunID: benchRun.RunID, TaskFolder: taskFolder}
}

// duplicateBenchABTaskRunReason refuses multiple task runs without distinct combination/folder identities,
// so a malformed run with duplicate rows cannot pass as several combinations.
func duplicateBenchABTaskRunReason(taskRuns []benchmodels.BenchTaskRun) string {
	seen := map[string]bool{}
	for _, taskRun := range taskRuns {
		identity := taskRun.TaskFolderName
		if identity == "" {
			identity = taskRun.CombinationID
		}
		if identity == "" {
			identity = taskRun.Framework
		}
		if identity == "" {
			return fmt.Sprintf("expected 1 task for a legacy run, got %d", len(taskRuns))
		}
		if seen[identity] {
			return fmt.Sprintf("task run %q appears twice", identity)
		}
		seen[identity] = true
	}
	return ""
}

// benchABArmWasCancelled reports whether the arm stopped because the run context is done:
// S67 said "cancelled" (error or task status) while the context is cancelled.
func benchABArmWasCancelled(ctx context.Context, benchRun *benchmodels.BenchRun, runError error) bool {
	if ctx.Err() == nil {
		return false
	}
	var runCancelledError *bencherrors.ErrBenchRunCancelled
	if errors.As(runError, &runCancelledError) || errors.Is(runError, ctx.Err()) {
		return true
	}
	return benchRun != nil && len(benchRun.Tasks) == 1 && benchRun.Tasks[0].Status == benchmodels.BenchTaskStatusCancelled
}

// newErrorInfraABArmRun is an arm blocked by infrastructure, with its reason.
func newErrorInfraABArmRun(benchRunID string, reason string) benchmodels.ABArmRun {
	return benchmodels.ABArmRun{Status: string(benchmodels.BenchTaskStatusErrorInfra), InfraReason: reason, BenchRunID: benchRunID}
}

// benchABTaskInfraReason is S67's infra reason, else the runner's error text, else the task's status.
func benchABTaskInfraReason(taskRun benchmodels.BenchTaskRun, runError error) string {
	if taskRun.InfraReason != benchmodels.BenchInfraReasonNone {
		return string(taskRun.InfraReason)
	}
	return benchABRunErrorText(runError, "task status "+string(taskRun.Status))
}

// benchABRunErrorText is the error's text, or the fallback when there is no error.
func benchABRunErrorText(runError error, fallback string) string {
	if runError == nil {
		return fallback
	}
	return runError.Error()
}

// findBlockedABPairs lists, in pair order, every pair with an arm that did not complete, and why.
func findBlockedABPairs(pairs []benchmodels.ABPair) (blockedTaskIDs []string, blockedReasons []string) {
	for _, pair := range pairs {
		blockedArmTexts := []string{}
		if pair.Baseline.Status != string(benchmodels.BenchTaskStatusCompleted) {
			blockedArmTexts = append(blockedArmTexts, benchABBlockedArmText(benchmodels.ABArmBaseline, pair.Baseline.Status, pair.Baseline.InfraReason))
		}
		if pair.Candidate.Status != string(benchmodels.BenchTaskStatusCompleted) {
			blockedArmTexts = append(blockedArmTexts, benchABBlockedArmText(benchmodels.ABArmCandidate, pair.Candidate.Status, pair.Candidate.InfraReason))
		}
		if len(blockedArmTexts) > 0 {
			blockedTaskIDs = append(blockedTaskIDs, pair.TaskID)
			blockedReasons = append(blockedReasons, benchABBlockedPairReason(pair, blockedArmTexts))
		}
	}
	return blockedTaskIDs, blockedReasons
}

// blockedScorecardArmTexts names each arm with any S66 row that is infra_blocked.
func blockedScorecardArmTexts(baselineRows []benchmodels.ScorecardTask, candidateRows []benchmodels.ScorecardTask) []string {
	blockedArmTexts := []string{}
	if row, isBlocked := firstBlockedScorecardRow(baselineRows); isBlocked {
		blockedArmTexts = append(blockedArmTexts, benchABBlockedArmText(benchmodels.ABArmBaseline, row.Status, row.BlockedReason))
	}
	if row, isBlocked := firstBlockedScorecardRow(candidateRows); isBlocked {
		blockedArmTexts = append(blockedArmTexts, benchABBlockedArmText(benchmodels.ABArmCandidate, row.Status, row.BlockedReason))
	}
	return blockedArmTexts
}

// firstBlockedScorecardRow returns the first infra_blocked row of the arm, if any.
func firstBlockedScorecardRow(rows []benchmodels.ScorecardTask) (benchmodels.ScorecardTask, bool) {
	for _, row := range rows {
		if row.Status == benchmodels.ScorecardTaskInfraBlocked {
			return row, true
		}
	}
	return benchmodels.ScorecardTask{}, false
}

// benchABBlockedArmText is "<arm> <status>: <reason>", e.g. "candidate error_infra: timeout".
func benchABBlockedArmText(arm string, status string, reason string) string {
	return arm + " " + status + ": " + reason
}

// benchABBlockedPairReason is "pair <i> (<task>) blocked: <arm texts joined by "; ">".
func benchABBlockedPairReason(pair benchmodels.ABPair, blockedArmTexts []string) string {
	return fmt.Sprintf("pair %d (%s) blocked: %s", pair.Index, pair.TaskID, strings.Join(blockedArmTexts, "; "))
}

// missingScorecardRowOfTask is the blocked row used when a scorecard has no row for the task at all.
func missingScorecardRowOfTask(taskID string) benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{TaskID: taskID, Status: benchmodels.ScorecardTaskInfraBlocked, BlockedReason: benchABMissingScorecardRowReason}
}

// markABRunNoHeadline withholds the headline because pairs are blocked (R08) and returns ErrABNoHeadline.
func markABRunNoHeadline(result *benchmodels.ABResult, blockedTaskIDs []string, blockedReasons []string) error {
	result.Verdict = benchmodels.ABVerdictNoHeadline
	result.Reasons = blockedReasons
	result.Headline = nil
	return bencherrors.NewErrABNoHeadline(result.RunID, result.ResultPath, blockedTaskIDs)
}

// markABRunScoringFailed withholds the headline because one arm could not be scored (R17).
func markABRunScoringFailed(result *benchmodels.ABResult, scoring benchABScoring) error {
	result.Verdict = benchmodels.ABVerdictNoHeadline
	result.Reasons = []string{fmt.Sprintf("scoring %s of pair %d failed: %v", scoring.failedArm, scoring.failedPairIndex, scoring.failure)}
	result.Headline = nil
	return bencherrors.NewErrBenchABScoringFailed(scoring.failedArm, result.ResultPath, scoring.failure)
}

// applyABShipRule builds one S66 headline per arm, compares them and returns ErrCandidateMustNotShip
// when any metric regressed (R13), or nil when the candidate may ship.
func applyABShipRule(result *benchmodels.ABResult, scoring benchABScoring) error {
	baselineHeadline := BuildScorecardHeadline(scoring.baselineRows)
	candidateHeadline := BuildScorecardHeadline(scoring.candidateRows)
	outcome := deploy.EvaluateShipRule(baselineHeadline, candidateHeadline)
	result.Headline = &benchmodels.ABHeadline{Baseline: baselineHeadline, Candidate: candidateHeadline, Comparisons: outcome.Comparisons}

	if benchScoringHasMeasures(scoring) {
		comparison := CompareBenchScorecards(scoring.baselineRows, scoring.candidateRows)
		result.TenComparison = &comparison
		result.Verdict = comparison.Verdict
		result.Reasons = comparison.Reasons
		if comparison.Verdict == benchmodels.ABVerdictShip {
			return nil
		}
		return bencherrors.NewErrCandidateMustNotShip(result.RunID, result.ResultPath, compareRegressedMetricNames(comparison.Rows))
	}

	result.Verdict = outcome.Verdict
	result.Reasons = outcome.Reasons
	if outcome.Verdict == benchmodels.ABVerdictShip {
		return nil
	}

	regressedMetrics := []string{}
	for _, comparison := range outcome.Comparisons {
		if comparison.Status == benchmodels.ABComparisonRegressed {
			regressedMetrics = append(regressedMetrics, comparison.Name)
		}
	}
	return bencherrors.NewErrCandidateMustNotShip(result.RunID, result.ResultPath, regressedMetrics)
}

// benchScoringHasMeasures reports whether either arm has the S08 measure rows.
func benchScoringHasMeasures(scoring benchABScoring) bool {
	for _, row := range scoring.baselineRows {
		if len(row.Measures) > 0 && (row.Framework != "" || row.CombinationID != "") {
			return true
		}
	}
	for _, row := range scoring.candidateRows {
		if len(row.Measures) > 0 && (row.Framework != "" || row.CombinationID != "") {
			return true
		}
	}
	return false
}

// compareRegressedMetricNames lists the regressed rows of the ten-request comparison.
func compareRegressedMetricNames(rows []benchmodels.BenchCompareRow) []string {
	names := []string{}
	for _, row := range rows {
		if row.Status == benchmodels.ABComparisonRegressed {
			names = append(names, row.Name)
		}
	}
	return names
}

// guardBenchABAblationWired refuses an unknown ablation (exit 2), then a known one this binary cannot run because
// no ablated bench runner is wired (exit 1). A blank ablation always passes (S75 R03).
func guardBenchABAblationWired(ablation string, ablatedBenchRunner types.AblatedBenchRunnerService) error {
	if err := shared.CheckAblationName(ablation); err != nil {
		return err
	}
	if ablation != "" && ablatedBenchRunner == nil {
		return bencherrors.NewErrAblationNotAvailable(ablation, "ablated bench runner")
	}
	return nil
}
