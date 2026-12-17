package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/types"
)

type benchScorecardService struct {
	dependencies types.BenchScorecardDependencies
	logger       *slog.Logger
	currentTime  func() time.Time
}

// NewBenchScorecardService builds the service.
func NewBenchScorecardService(dependencies types.BenchScorecardDependencies, logger *slog.Logger, currentTime func() time.Time) types.BenchScorecardService {
	return &benchScorecardService{dependencies: dependencies, logger: logger, currentTime: currentTime}
}

// scorecardVariantEvidence is what scoring needs to know about one emitted variant.
type scorecardVariantEvidence struct {
	attempts   int
	lintPassed bool
}

// scorecardTaskEvidence is everything read from one task's FORGE_DIR.
type scorecardTaskEvidence struct {
	state         *sharedmodels.ProjectState
	intent        *intakemodels.IntentContract
	intentFields  map[string]json.RawMessage
	events        []types.Event
	claims        []researchmodels.Claim
	forgeGaps     []researchmodels.Gap
	variants      []scorecardVariantEvidence
	report        *verifymodels.VerifyReport
	simulationRun *verifymodels.SimulationRun
	ledger        []verifymodels.LedgerEntry
	// simulationLocation is the run's time zone, set once the guards have checked that it loads.
	simulationLocation *time.Location
	// unreadableFileName and unreadableError say which artifact could not be read and why (for the log only).
	unreadableFileName string
	unreadableError    error
}

// scorecardVariantLetters are the variant letters Forge can emit.
var scorecardVariantLetters = []string{"a", "b", "c"}

// ScoreRun scores every requested task and builds the headline, or withholds it when any task is infra-blocked.
func (service *benchScorecardService) ScoreRun(ctx context.Context, request types.ScoreRunRequest) (*benchmodels.Scorecard, error) {
	// 1. Check the shape of the request. Nothing is read before this passes.
	if err := guardScoreRunRequest(request); err != nil {
		return nil, err
	}
	// 2. Open the task set and decide which task runs to score, in their saved order.
	taskRepository := service.dependencies.OpenBenchTasks(request.TasksDirectory)
	entries, err := service.resolveScorecardEntries(taskRepository, request)
	if err != nil {
		return nil, err
	}
	// 3. Score the task runs one by one. An infra problem blocks one run, not the whole scorecard.
	taskRows := []benchmodels.ScorecardTask{}
	for _, entry := range entries {
		if err := guardScorecardNotCancelled(ctx); err != nil {
			return nil, err
		}
		taskRow, err := service.scoreOneEntry(ctx, taskRepository, request, entry)
		if err != nil {
			return nil, err
		}
		taskRows = append(taskRows, taskRow)
	}
	AggregateBenchRequestMeasures(taskRows)
	// 4. Build the scorecard: the headline is published only when no task is blocked.
	scorecard := service.buildScorecard(request, taskRows)
	// 5. Save the model table when models were recorded and a writer is wired.
	if err := service.saveModelTable(request, taskRows); err != nil {
		return nil, err
	}
	// 6. Log one summary line (ids and counts only).
	service.logScorecard(scorecard)
	return scorecard, nil
}

// scorecardEntry is one task run to score: a saved combination, repetition or plain task.
type scorecardEntry struct {
	TaskID       string
	FolderName   string
	Framework    string
	Model        string
	Repetition   int
	RunnerReason string
}

// resolveScorecardEntries returns the explicit task ids, the saved run's task runs, or the whole task set (R02).
func (service *benchScorecardService) resolveScorecardEntries(taskRepository types.BenchTaskRepository, request types.ScoreRunRequest) ([]scorecardEntry, error) {
	if len(request.TaskIDs) > 0 {
		entries := []scorecardEntry{}
		for _, taskID := range request.TaskIDs {
			entries = append(entries, scorecardEntry{TaskID: taskID, FolderName: request.TaskFolderName, Framework: request.Framework,
				Model: request.Model, Repetition: request.Repetition})
		}
		return entries, nil
	}
	entries, found, err := service.savedRunEntries(request)
	if err != nil {
		return nil, err
	}
	if found {
		return entries, nil
	}
	taskIDs, err := taskRepository.ListTaskIDs()
	if err != nil {
		service.logger.Error("scoring failed", "reason", "list_tasks", "error", err)
		return nil, bencherrors.NewErrScorecardInternal("list_tasks", err)
	}
	entries = []scorecardEntry{}
	for _, taskID := range taskIDs {
		entries = append(entries, scorecardEntry{TaskID: taskID})
	}
	return entries, nil
}

// savedRunEntries reads run.json for combination and repetition task runs. A missing run.json falls back to
// the task list; a run.json that exists but cannot be read or is invalid returns a typed error.
func (service *benchScorecardService) savedRunEntries(request types.ScoreRunRequest) ([]scorecardEntry, bool, error) {
	if service.dependencies.ReadBenchRun == nil {
		return nil, false, nil
	}
	run, err := service.dependencies.ReadBenchRun(request.RunDirectory)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		service.logger.Error("scoring failed", "reason", "read_run", "error", err)
		return nil, false, bencherrors.NewErrScorecardInternal("read_run", err)
	}
	if run == nil || len(run.Tasks) == 0 {
		return nil, false, nil
	}
	entries := []scorecardEntry{}
	for _, taskRun := range run.Tasks {
		folderName := taskRun.TaskFolderName
		if folderName == "" && taskRun.CombinationID != "" {
			folderName = taskRun.CombinationID
		}
		runnerReason := ""
		if taskRun.Status != benchmodels.BenchTaskStatusCompleted && taskRun.Status != benchmodels.BenchTaskStatusPending {
			runnerReason = string(taskRun.Status) + ":" + string(taskRun.InfraReason)
		}
		entries = append(entries, scorecardEntry{TaskID: taskRun.TaskID, FolderName: folderName, Framework: taskRun.Framework,
			Model: taskRun.Model, Repetition: taskRun.Repetition, RunnerReason: runnerReason})
	}
	return entries, true, nil
}

// scoreOneEntry loads one task, reads its artifacts, and returns its row: scored or infra-blocked.
func (service *benchScorecardService) scoreOneEntry(ctx context.Context, taskRepository types.BenchTaskRepository, request types.ScoreRunRequest, entry scorecardEntry) (benchmodels.ScorecardTask, error) {
	// 1. Load the task definition.
	task, err := taskRepository.FindTask(entry.TaskID)
	if err != nil {
		return benchmodels.ScorecardTask{}, service.logTaskLoadError(entry.TaskID, err)
	}
	entryRequest := request
	entryRequest.TaskFolderName = entry.FolderName
	entryRequest.Framework = entry.Framework
	entryRequest.Model = entry.Model
	entryRequest.Repetition = entry.Repetition
	// 2. The runner's own report of an infra problem wins; the artifacts are not even opened.
	runnerReason := entry.RunnerReason
	if runnerReason == "" {
		runnerReason = findRunnerBlockedReason(request, entry.TaskID, entry.FolderName)
	} else if !strings.HasPrefix(runnerReason, "runner:") {
		runnerReason = ScorecardBlockedRunnerPrefix + runnerReason
	}
	if runnerReason != "" {
		blockedRow := newScorecardRow(task, benchmodels.ScorecardTaskInfraBlocked, runnerReason)
		blockedRow.NotRun = isBenchNotRunReason(runnerReason)
		fillScorecardRowIdentity(&blockedRow, entryRequest, task)
		return service.logTaskRow(blockedRow), nil
	}
	// 3. Read the artifacts of the task.
	folderName := entryRequest.TaskFolderName
	if folderName == "" {
		folderName = entry.TaskID
	}
	forgeDirectory := scorecardForgeDirectoryInFolder(request.RunDirectory, folderName)
	evidence, blockedReason := service.loadTaskEvidence(service.dependencies.OpenTaskArtifacts(forgeDirectory))
	service.logUnreadableArtifact(task.ID, evidence)
	// 4. Look for an infra problem in what was read.
	if blockedReason == "" {
		blockedReason = findEvidenceBlockedReason(task, evidence, request.Ablation)
	}
	if blockedReason != "" {
		blockedRow := newScorecardRow(task, benchmodels.ScorecardTaskInfraBlocked, blockedReason)
		fillScorecardRowIdentity(&blockedRow, entryRequest, task)
		return service.logTaskRow(blockedRow), nil
	}
	// 5. Score the task.
	taskRow, err := service.scoreTask(ctx, entryRequest, task, evidence)
	if err != nil {
		return benchmodels.ScorecardTask{}, err
	}
	return service.logTaskRow(taskRow), nil
}

// logTaskLoadError maps the error of FindTask to its typed error, and logs it when it is not the user's fault.
func (service *benchScorecardService) logTaskLoadError(taskID string, loadError error) error {
	typedError := scorecardTaskLoadError(taskID, loadError)
	var internalError *bencherrors.ErrScorecardInternal
	if errors.As(typedError, &internalError) {
		service.logger.Error("scoring failed", "reason", "load_task", "task_id", taskID, "error", loadError)
	}
	return typedError
}

// logUnreadableArtifact logs one warning for the artifact that could not be read (task id, file label and error; no file contents).
func (service *benchScorecardService) logUnreadableArtifact(taskID string, evidence *scorecardTaskEvidence) {
	if evidence.unreadableError == nil {
		return
	}
	service.logger.Warn("unreadable artifact", "task_id", taskID, "file", evidence.unreadableFileName, "error", evidence.unreadableError)
}

// newScorecardRow is a row with the task's identity, a status and no metrics yet.
func newScorecardRow(task *benchmodels.BenchTask, status string, blockedReason string) benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{
		TaskID:                 task.ID,
		Category:               task.Category,
		Difficulty:             task.Difficulty,
		Status:                 status,
		BlockedReason:          blockedReason,
		RecalledRequirementIDs: []string{},
		FoundGapIDs:            []string{},
		OracleFailedCheckIDs:   []string{},
	}
}

// logTaskRow logs the one info line of a task (R18) and returns the row unchanged.
func (service *benchScorecardService) logTaskRow(taskRow benchmodels.ScorecardTask) benchmodels.ScorecardTask {
	service.logger.Info("scored task", "task_id", taskRow.TaskID, "status", taskRow.Status, "blocked_reason", taskRow.BlockedReason)
	return taskRow
}

// buildScorecard puts the rows together and decides whether the headline is published (R15, R16).
func (service *benchScorecardService) buildScorecard(request types.ScoreRunRequest, taskRows []benchmodels.ScorecardTask) *benchmodels.Scorecard {
	scorecard := &benchmodels.Scorecard{
		SchemaVersion:  benchmodels.CurrentScorecardSchemaVersion,
		RunDirectory:   request.RunDirectory,
		CreatedAt:      service.currentTime().UTC(),
		CitationCheck:  benchmodels.ScorecardCitationCheckRun,
		Tasks:          taskRows,
		BlockedTaskIDs: []string{},
	}
	if request.SkipCitationCheck {
		scorecard.CitationCheck = benchmodels.ScorecardCitationCheckSkipped
	}
	for _, taskRow := range taskRows {
		if taskRow.Status == benchmodels.ScorecardTaskInfraBlocked && !taskRow.NotRun {
			scorecard.BlockedTaskIDs = append(scorecard.BlockedTaskIDs, taskRow.TaskID)
		}
	}
	scorecard.Ablation = CommonAblation(taskRows)
	summary := BuildBenchScoreSummary(taskRows)
	scorecard.Summary = &summary
	if len(scorecard.BlockedTaskIDs) == 0 {
		headline := BuildScorecardHeadline(taskRows)
		scorecard.HeadlinePublished = true
		scorecard.Headline = &headline
	}
	return scorecard
}

// logScorecard logs the summary line (R18): counts only.
func (service *benchScorecardService) logScorecard(scorecard *benchmodels.Scorecard) {
	blockedCount := len(scorecard.BlockedTaskIDs)
	service.logger.Info("scored run", "scored", len(scorecard.Tasks)-blockedCount, "blocked", blockedCount,
		"headline_published", scorecard.HeadlinePublished)
}

// loadTaskEvidence reads every artifact of one task. It returns a blocked reason when one is missing or unreadable (R05).
// The evidence is never nil: when an artifact is unreadable it says which one and why.
func (service *benchScorecardService) loadTaskEvidence(artifacts types.ScorecardTaskArtifacts) (*scorecardTaskEvidence, string) {
	evidence := &scorecardTaskEvidence{}
	if blockedReason := loadStateEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	if blockedReason := loadIntentEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	if blockedReason := loadEventEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	if blockedReason := loadGapEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	if blockedReason := loadClaimEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	if blockedReason := loadVariantEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	if blockedReason := loadReportEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	if blockedReason := loadSimulationEvidence(artifacts, evidence); blockedReason != "" {
		return evidence, blockedReason
	}
	return evidence, ""
}

// scorecardUnreadableReason builds the blocked reason of a file that exists but cannot be read.
// It keeps the file label and the cause on the evidence so the caller can log them.
func scorecardUnreadableReason(evidence *scorecardTaskEvidence, fileName string, readError error) string {
	evidence.unreadableFileName = fileName
	evidence.unreadableError = readError
	return ScorecardBlockedUnreadablePrefix + fileName
}

// loadStateEvidence reads state.json. A missing file means the task never started.
func loadStateEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	stateExists, err := artifacts.ProjectRepository.ProjectStateExists()
	if err != nil {
		return scorecardUnreadableReason(evidence, "state.json", err)
	}
	if !stateExists {
		return ScorecardBlockedNoProjectState
	}
	state, err := artifacts.ProjectRepository.FindProjectState()
	if err != nil {
		return scorecardUnreadableReason(evidence, "state.json", err)
	}
	evidence.state = state
	return ""
}

// loadIntentEvidence reads intent.yaml and splits it into the fields recall looks at. A missing intent recalls nothing.
func loadIntentEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	intent, err := artifacts.IntentRepository.FindIntent()
	if errors.Is(err, fs.ErrNotExist) {
		intent = nil
	} else if err != nil {
		return scorecardUnreadableReason(evidence, "intent.yaml", err)
	}
	intentFields, err := IntentFieldsForRecall(intent)
	if err != nil {
		return scorecardUnreadableReason(evidence, "intent.yaml", err)
	}
	evidence.intent = intent
	evidence.intentFields = intentFields
	return ""
}

// loadEventEvidence reads events.jsonl. It is strict, because a score on a log with a missing line proves nothing.
func loadEventEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	events, err := artifacts.EventRepository.ListEvents()
	if err != nil {
		return scorecardUnreadableReason(evidence, "events.jsonl", err)
	}
	evidence.events = events
	return ""
}

// loadGapEvidence reads research/gaps.json. A missing file means no Forge gaps.
func loadGapEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	gapList, err := artifacts.ResearchRepository.FindGaps()
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		return scorecardUnreadableReason(evidence, "research/gaps.json", err)
	}
	evidence.forgeGaps = gapList.Gaps
	return ""
}

// loadClaimEvidence reads research/claims.jsonl.
func loadClaimEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	claims, err := artifacts.ResearchRepository.FindClaims()
	if err != nil {
		return scorecardUnreadableReason(evidence, "research/claims.jsonl", err)
	}
	evidence.claims = claims
	return ""
}

// loadVariantEvidence reads variants a, b and c. A variant without variant.json was never emitted.
func loadVariantEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	for _, letter := range scorecardVariantLetters {
		variantEvidence, isEmitted, err := scorecardLoadOneVariant(artifacts.VariantRepository, letter)
		if err != nil {
			return scorecardUnreadableReason(evidence, "variants/"+letter, err)
		}
		if isEmitted {
			evidence.variants = append(evidence.variants, variantEvidence)
		}
	}
	return ""
}

// scorecardLoadOneVariant reads variant.json and lint.json of one letter. A missing lint.json means the lint did not pass.
func scorecardLoadOneVariant(variantRepository types.VariantRepository, letter string) (scorecardVariantEvidence, bool, error) {
	record, err := variantRepository.FindVariantRecord(letter)
	if errors.Is(err, fs.ErrNotExist) {
		return scorecardVariantEvidence{}, false, nil
	}
	if err != nil {
		return scorecardVariantEvidence{}, false, err
	}
	lint, err := variantRepository.FindVariantLint(letter)
	if errors.Is(err, fs.ErrNotExist) {
		return scorecardVariantEvidence{attempts: record.Attempts}, true, nil
	}
	if err != nil {
		return scorecardVariantEvidence{}, false, err
	}
	return scorecardVariantEvidence{attempts: record.Attempts, lintPassed: lint.Passed}, true, nil
}

// loadReportEvidence reads the latest verify report. A missing report means Forge never got to verify.
func loadReportEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	report, err := artifacts.ReportRepository.FindLatestReport()
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		return scorecardUnreadableReason(evidence, "reports", err)
	}
	evidence.report = report
	return ""
}

// loadSimulationEvidence reads the latest simulation run and its ledger. A missing run means Forge never simulated.
func loadSimulationEvidence(artifacts types.ScorecardTaskArtifacts, evidence *scorecardTaskEvidence) string {
	run, err := artifacts.SimulationRepository.FindLatestRun()
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		return scorecardUnreadableReason(evidence, "sim", err)
	}
	outputs, err := artifacts.SimulationRepository.FindOutputs(run.RunID)
	if err != nil {
		return scorecardUnreadableReason(evidence, "sim", err)
	}
	evidence.simulationRun = run
	evidence.ledger = outputs.Ledger
	return ""
}

// scorecardForgeDirectory is the task's FORGE_DIR inside the run directory (§4.4).
func scorecardForgeDirectory(runDirectory string, taskID string) string {
	return scorecardForgeDirectoryInFolder(runDirectory, taskID)
}

// scorecardForgeDirectoryInFolder is the FORGE_DIR of a task folder under the run directory.
func scorecardForgeDirectoryInFolder(runDirectory string, folderName string) string {
	return filepath.Join(runDirectory, folderName, "workspace", ".forge")
}

// isBenchNotRunReason says whether a runner blocked reason is a not-run job, never passed or failed.
func isBenchNotRunReason(reason string) bool {
	return strings.Contains(reason, "runner:"+string(benchmodels.BenchTaskStatusNotRun)+":")
}

// fillScorecardRowIdentity copies the optional combination identity from the request or task onto a row.
func fillScorecardRowIdentity(row *benchmodels.ScorecardTask, request types.ScoreRunRequest, task *benchmodels.BenchTask) {
	row.Framework = request.Framework
	if row.Framework == "" && task != nil && len(task.Targets) > 0 {
		row.Framework = task.Targets[0]
	}
	row.Model = request.Model
	row.Repetition = request.Repetition
	if row.Framework != "" && task != nil && len(task.Targets) > 0 {
		row.CombinationID = task.ID + "--" + row.Framework
	}
}

// scoreTask fills every metric of one task whose evidence is complete (R06-R14).
func (service *benchScorecardService) scoreTask(ctx context.Context, request types.ScoreRunRequest, task *benchmodels.BenchTask, evidence *scorecardTaskEvidence) (benchmodels.ScorecardTask, error) {
	// 1. Identity and the simple counts.
	taskRow := newScorecardRow(task, benchmodels.ScorecardTaskScored, "")
	fillScorecardRowIdentity(&taskRow, request, task)
	taskRow.QuestionsAsked = CountQuestionEvents(evidence.events)
	taskRow.MustAskMissed, taskRow.MustNotAskAsked = MustAskFindings(task, evidence.events)
	taskRow.CostUSD = evidence.state.BuildCostUSD
	taskRow.UnknownCostTokens = evidence.state.UnknownCostTokens
	taskRow.CostQuality = evidence.state.CostQuality
	taskRow.LegacyCostUSD = evidence.state.LegacyBuildCostUSD
	// 2. What the persona hoped for, and what Forge's gaps caught.
	scoreRecall(&taskRow, task, evidence)
	scoreGaps(&taskRow, task, evidence)
	scoreSpecValidity(&taskRow, evidence)
	// 3. Citations: re-check the claims, unless the user skipped it.
	if !request.SkipCitationCheck {
		citationRate, err := service.checkCitations(ctx, evidence.claims)
		if err != nil {
			return benchmodels.ScorecardTask{}, err
		}
		taskRow.CitationSupport = citationRate
	}
	// 4. Did Forge verify (on its own mandatory layers under l1-only, S75 R26), and does the real ledger agree?
	taskRow.VerifyVerdict = scorecardVerdictOfReport(evidence.report)
	// An unknown or conflicting ablation already blocked the task in findEvidenceBlockedReason, so only the name is used.
	taskRow.Ablation, _ = TaskAblationFromEvents(evidence.events)
	taskRow.Verified, taskRow.VerifiedBasis = IsForgeVerifiedForAblation(evidence.report, taskRow.Ablation)
	if err := scoreOracle(&taskRow, task, evidence); err != nil {
		return benchmodels.ScorecardTask{}, err
	}
	taskRow.FalsePass = taskRow.Verified && len(task.StateOracle.Checks) > 0 && !taskRow.OracleSuccess
	// 5. Wall time against the 15 minute target.
	wallTime, _ := EventWallTime(evidence.events)
	taskRow.WallSeconds = wallTime.Seconds()
	taskRow.WithinLatencyTarget = wallTime < latencyTarget
	// 6. The S08 measures and the request's pass/fail result.
	service.scoreTaskMeasures(request, task, evidence, &taskRow)
	return taskRow, nil
}

// scorecardVerdictOfReport returns the verdict of a report, or "" when there is none.
func scorecardVerdictOfReport(report *verifymodels.VerifyReport) string {
	if report == nil {
		return ""
	}
	return report.Verdict
}

// scoreRecall counts the hidden requirements the intent recalls, in persona order (R06).
func scoreRecall(taskRow *benchmodels.ScorecardTask, task *benchmodels.BenchTask, evidence *scorecardTaskEvidence) {
	hiddenRequirements := []sharedmodels.HiddenRequirement{}
	if task.Persona != nil {
		hiddenRequirements = task.Persona.HiddenRequirements
	}
	for _, requirement := range hiddenRequirements {
		if HiddenRequirementRecalled(requirement, evidence.intentFields) {
			taskRow.RecalledRequirementIDs = append(taskRow.RecalledRequirementIDs, requirement.ID)
		}
	}
	taskRow.HiddenRequirementRecall = NewScorecardRate(len(taskRow.RecalledRequirementIDs), len(hiddenRequirements))
}

// scoreGaps counts the must-catch gaps found (recall) and the Forge must gaps that matched one (precision) (R08).
func scoreGaps(taskRow *benchmodels.ScorecardTask, task *benchmodels.BenchTask, evidence *scorecardTaskEvidence) {
	for _, mustCatchGap := range task.MustCatchGaps {
		if MustCatchGapFound(mustCatchGap, evidence.forgeGaps) {
			taskRow.FoundGapIDs = append(taskRow.FoundGapIDs, mustCatchGap.ID)
		}
	}
	taskRow.GapRecall = NewScorecardRate(len(taskRow.FoundGapIDs), len(task.MustCatchGaps))
	forgeMustGapCount := 0
	matchedGapCount := 0
	for _, forgeGap := range evidence.forgeGaps {
		if forgeGap.Severity != researchmodels.GapSeverityMust {
			continue
		}
		forgeMustGapCount++
		if ForgeGapMatchesAny(forgeGap, task.MustCatchGaps) {
			matchedGapCount++
		}
	}
	taskRow.GapPrecision = NewScorecardRate(matchedGapCount, forgeMustGapCount)
}

// scoreSpecValidity counts variants that were valid on the first emit (R10).
func scoreSpecValidity(taskRow *benchmodels.ScorecardTask, evidence *scorecardTaskEvidence) {
	validCount := 0
	for _, variant := range evidence.variants {
		if variant.attempts == scorecardFirstEmitAttempts && variant.lintPassed {
			validCount++
		}
	}
	taskRow.SpecValidity = NewScorecardRate(validCount, len(evidence.variants))
}

// checkCitations re-checks the first verified claims and counts those a source supports (R09).
// A verifier error is returned unchanged.
func (service *benchScorecardService) checkCitations(ctx context.Context, claims []researchmodels.Claim) (benchmodels.ScorecardRate, error) {
	checkedCount := 0
	supportedCount := 0
	for _, claim := range claims {
		if claim.Status != researchmodels.ClaimStatusVerified {
			continue
		}
		if checkedCount == maxCitationChecksPerTask {
			break
		}
		claimCheck, err := service.dependencies.QuoteVerifierService.CheckClaim(ctx, claim)
		if err != nil {
			return benchmodels.ScorecardRate{}, err
		}
		checkedCount++
		if scorecardAnySourceSupports(claimCheck.Sources) {
			supportedCount++
		}
	}
	return NewScorecardRate(supportedCount, checkedCount), nil
}

// scorecardAnySourceSupports reports whether at least one source has the outcome "supported".
func scorecardAnySourceSupports(sources []types.SourceCheck) bool {
	for _, source := range sources {
		if source.Outcome == research.SourceOutcomeSupported {
			return true
		}
	}
	return false
}

// scoreOracle evaluates every oracle check on the simulation ledger (R12).
// Without a simulation run, or when its layer did not pass, every check counts as failed.
func scoreOracle(taskRow *benchmodels.ScorecardTask, task *benchmodels.BenchTask, evidence *scorecardTaskEvidence) error {
	checks := task.StateOracle.Checks
	passedCount := 0
	for _, check := range checks {
		hasPassed, err := oracleCheckPasses(task.ID, check, evidence)
		if err != nil {
			return err
		}
		if hasPassed {
			passedCount++
		} else {
			taskRow.OracleFailedCheckIDs = append(taskRow.OracleFailedCheckIDs, check.ID)
		}
	}
	taskRow.OracleChecks = NewScorecardRate(passedCount, len(checks))
	taskRow.OracleSuccess = len(checks) > 0 && passedCount == len(checks)
	if len(checks) > 0 && evidence.simulationRun != nil && !simulationLayerPassed(evidence.simulationRun) {
		taskRow.OracleReason = fmt.Sprintf("the simulation layer did not pass (%s), so its ledger proves nothing", evidence.simulationRun.Layer.Status)
	}
	return nil
}

// oracleCheckPasses parses one rule and evaluates it over the ledger entries of its connector and operation.
func oracleCheckPasses(taskID string, check benchmodels.BenchOracleCheck, evidence *scorecardTaskEvidence) (bool, error) {
	rules, isRecognised := simulate.ParseLedgerRules(check.Rule)
	if !isRecognised {
		return false, bencherrors.NewErrScorecardOracleRuleInvalid(taskID, check.ID, check.Rule)
	}
	run := evidence.simulationRun
	if run == nil || !simulationLayerPassed(run) {
		return false, nil
	}
	// The guards already blocked every task whose time zone does not load, so the location is set here.
	location := evidence.simulationLocation
	window := types.SimulationWindow{Start: run.Start, End: run.End, Location: location}
	outcome := simulate.EvaluateLedgerRules(rules, scorecardLedgerEntriesOf(evidence.ledger, check), window)
	return outcome.Status == sharedmodels.CheckStatusPass, nil
}

// simulationLayerPassed reports whether the ledger of a run can be trusted: a run that failed may have an empty ledger,
// on which rules such as "no emails on weekends" hold without any proof (feature 012, D35).
func simulationLayerPassed(run *verifymodels.SimulationRun) bool {
	return run.Layer.Status == sharedmodels.CheckStatusPass
}

// scorecardLedgerEntriesOf keeps the ledger entries of the check's connector and operation.
func scorecardLedgerEntriesOf(ledger []verifymodels.LedgerEntry, check benchmodels.BenchOracleCheck) []verifymodels.LedgerEntry {
	entries := []verifymodels.LedgerEntry{}
	for _, entry := range ledger {
		if entry.Connector == check.Connector && entry.Operation == check.Operation {
			entries = append(entries, entry)
		}
	}
	return entries
}

// saveModelTable writes model_table.json when any scored row names a model and the dependency is wired.
func (service *benchScorecardService) saveModelTable(request types.ScoreRunRequest, taskRows []benchmodels.ScorecardTask) error {
	if service.dependencies.SaveModelTable == nil {
		return nil
	}
	hasModel := false
	for _, row := range taskRows {
		if row.Model != "" {
			hasModel = true
			break
		}
	}
	if !hasModel {
		return nil
	}
	table := BuildBenchModelTable(request.RunDirectory, taskRows)
	if err := service.dependencies.SaveModelTable(request.RunDirectory, table); err != nil {
		service.logger.Error("saving the model table failed", "reason", "save_model_table", "error", err)
		return bencherrors.NewErrScorecardInternal("save_model_table", err)
	}
	return nil
}
