package bench

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"time"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/types"
)

// Reasons a task is infra-blocked, checked in this order.
const (
	ScorecardBlockedRunnerPrefix      = "runner:"          // + the runner's reason
	ScorecardBlockedNoProjectState    = "no_project_state" // no state.json
	ScorecardBlockedUnreadablePrefix  = "unreadable:"      // + state.json | intent.yaml | events.jsonl | research/gaps.json | research/claims.jsonl | variants/<x> | reports | sim
	ScorecardBlockedInterruptedPrefix = "interrupted:"     // + the phase whose status is running
	ScorecardBlockedNoEvents          = "no_events"        // events.jsonl is empty
	// S75 R25: the ablation checks run right after no_events.
	ScorecardBlockedAblationMismatchPrefix = "ablation_mismatch:"     // + "<want>/<found>", found "none" when no event
	ScorecardBlockedUnknownAblationPrefix  = "unknown_ablation:"      // + the name, or "undecodable", or "conflicting"
	ScorecardBlockedVerifyInfraError       = "verify_infra_error"     // latest report verdict "error"
	ScorecardBlockedSimulationInfraError   = "simulation_infra_error" // latest sim run layer status error_infra
	ScorecardBlockedNoSimulationRun        = "no_simulation_run"      // verified, oracle checks exist, no sim run
	ScorecardBlockedOracleWindowMismatch   = "oracle_window_mismatch" // oracle window set and different from the run window
	ScorecardBlockedSimulationTimeZone     = "simulation_time_zone"   // run time zone does not load
)

// guardScoreRunRequest checks the shape of the request (R01). It reads nothing.
func guardScoreRunRequest(request types.ScoreRunRequest) error {
	if strings.TrimSpace(request.RunDirectory) == "" {
		return sharederrors.NewErrInvalidInput("run_directory", "must not be blank")
	}
	seenTaskIDs := map[string]bool{}
	for _, taskID := range request.TaskIDs {
		if strings.TrimSpace(taskID) == "" {
			return sharederrors.NewErrInvalidInput("task", "must not be blank")
		}
		if seenTaskIDs[taskID] {
			return sharederrors.NewErrInvalidInput("task", "is given twice: "+taskID)
		}
		seenTaskIDs[taskID] = true
	}
	return nil
}

// guardScorecardNotCancelled returns ErrScorecardCancelled when the context is done (R17).
func guardScorecardNotCancelled(ctx context.Context) error {
	if ctx.Err() != nil {
		return bencherrors.NewErrScorecardCancelled(ctx.Err())
	}
	return nil
}

// scorecardTaskLoadError turns an error of FindTask into the typed error of R03.
func scorecardTaskLoadError(taskID string, loadError error) error {
	if errors.Is(loadError, fs.ErrNotExist) {
		return bencherrors.NewErrScorecardTaskNotFound(taskID)
	}
	var invalidTaskFile *bencherrors.ErrBenchTaskFileInvalid
	if errors.As(loadError, &invalidTaskFile) {
		return bencherrors.NewErrScorecardTaskInvalid(taskID, loadError)
	}
	return bencherrors.NewErrScorecardInternal("load_task", loadError)
}

// findRunnerBlockedReason returns the runner's reason for a task folder (or combination) as a blocked reason,
// falling back to the task id for legacy single-folder runs.
func findRunnerBlockedReason(request types.ScoreRunRequest, taskID string, folderName string) string {
	key := taskID
	if folderName != "" {
		key = folderName
	}
	runnerReason, isBlocked := request.InfraBlockedTasks[key]
	if !isBlocked && key != taskID {
		runnerReason, isBlocked = request.InfraBlockedTasks[taskID]
	}
	if !isBlocked {
		return ""
	}
	return ScorecardBlockedRunnerPrefix + runnerReason
}

// findEvidenceBlockedReason returns the first infra reason found in the evidence of a task, or "" when the task can be scored (R05).
// requestAblation is the ablation the runner applied ("" = read it from the events only).
func findEvidenceBlockedReason(task *benchmodels.BenchTask, evidence *scorecardTaskEvidence, requestAblation string) string {
	if runningPhase := findRunningPhase(evidence.state); runningPhase != "" {
		return ScorecardBlockedInterruptedPrefix + runningPhase
	}
	if len(evidence.events) == 0 {
		return ScorecardBlockedNoEvents
	}
	if ablationBlockedReason := findAblationBlockedReason(requestAblation, evidence.events); ablationBlockedReason != "" {
		return ablationBlockedReason
	}
	if evidence.report != nil && evidence.report.Verdict == verifymodels.VerdictError {
		return ScorecardBlockedVerifyInfraError
	}
	if evidence.simulationRun == nil {
		return findMissingSimulationReason(task, evidence)
	}
	return findSimulationBlockedReason(task, evidence)
}

// findAblationBlockedReason blocks a task whose events name an unknown or conflicting ablation, or whose ablation
// differs from the one the runner applied (S75 R25, D11: fail closed). It returns "" when the task can be scored.
func findAblationBlockedReason(requestAblation string, events []types.Event) string {
	taskAblation, problem := TaskAblationFromEvents(events)
	if problem != "" {
		return ScorecardBlockedUnknownAblationPrefix + problem
	}
	if requestAblation == "" || requestAblation == taskAblation {
		return ""
	}
	foundText := taskAblation
	if foundText == "" {
		foundText = scorecardAblationNoneFound
	}
	return ScorecardBlockedAblationMismatchPrefix + requestAblation + "/" + foundText
}

// findRunningPhase returns the first pipeline phase whose status is running, or "".
func findRunningPhase(state *sharedmodels.ProjectState) string {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if state.Phases[phaseGate.Phase].Status == sharedmodels.PhaseStatusRunning {
			return string(phaseGate.Phase)
		}
	}
	return ""
}

// findMissingSimulationReason says "no_simulation_run" when Forge passed the task and it has oracle checks to evaluate.
func findMissingSimulationReason(task *benchmodels.BenchTask, evidence *scorecardTaskEvidence) string {
	hasOracleChecks := len(task.StateOracle.Checks) > 0
	taskAblation, _ := TaskAblationFromEvents(evidence.events)
	verified, _ := IsForgeVerifiedForAblation(evidence.report, taskAblation)
	if hasOracleChecks && verified {
		return ScorecardBlockedNoSimulationRun
	}
	return ""
}

// findSimulationBlockedReason checks the latest simulation run: infra error, window and time zone.
// When the task has oracle checks and the time zone loads, it keeps the location on the evidence for scoring.
func findSimulationBlockedReason(task *benchmodels.BenchTask, evidence *scorecardTaskEvidence) string {
	run := evidence.simulationRun
	if run.Layer.Status == sharedmodels.CheckStatusErrorInfra {
		return ScorecardBlockedSimulationInfraError
	}
	if len(task.StateOracle.Checks) == 0 {
		return ""
	}
	if task.StateOracle.Window != "" && task.StateOracle.Window != run.Window {
		return ScorecardBlockedOracleWindowMismatch
	}
	location, err := time.LoadLocation(run.TimeZone)
	if err != nil {
		return ScorecardBlockedSimulationTimeZone
	}
	evidence.simulationLocation = location
	return ""
}
