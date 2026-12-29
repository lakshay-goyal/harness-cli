package monitor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Limits and formats of the monitors (S55 §4.3, R05, R12, R14).
const (
	monitorOutputLimitBytes    = 16384 // longest output text stored in a fixture or shown to the judge
	monitorTruncatedTextSuffix = "…[truncated]"
	monitorDriftRunIDPrefix    = "drift-"
	monitorDriftRunIDHexLength = 12
	monitorAlertKeyDateLayout  = "2006-01-02"
	monitorFixturePathFormat   = "regressions/%s.json" // the path RegressionFixtureRepository saves to
	monitorRefusedRunsNote     = "runs refused before they started: %d; the last one is %s: %s"
	monitorMoreFailuresNote    = "%d more failed runs will be captured on the next check"
	monitorUnreadableTrace     = "could not read the trace of run %s: %v" // llm_cost (E15) and judge_drift
)

// The files named in ErrLoadingMonitorInput and ErrMonitorInputMissing.
const (
	monitorDeploymentArtifact = "deploy/deployment.json"
	monitorIntentArtifact     = "intent.yaml"
	monitorRunIndexArtifact   = "deploy/runs.jsonl"
	monitorAlertsArtifact     = "alerts.jsonl"
	monitorRunRecordFormat    = "runs/%s/run.json"
	monitorRunTraceFormat     = "runs/%s/trace.jsonl"
)

// monitorSpanSkipped is the status of a span of a node that did not run.
const monitorSpanSkipped = "skipped"

// The words llm_cost uses for the model whose price limits tokens without one (D40).
const (
	monitorWorkflowModelNote = ", the dearest model of the workflow"
	monitorLoginModelNote    = ", the model of your login"
	monitorDearestModelText  = "the dearest known model"
)

// The words llm_cost uses when a run of a product with AI steps wrote no span with a cost (D73).
const (
	monitorRunWithoutPricedSpanValue   = " + unknown (the cost of a run is not known)"
	monitorRunWithoutPricedSpanMessage = "the cost of a run of this month cannot be told, so this month's LLM spend is not known"
)

// The reasons a judge_drift check is unknown before any judge call (R11, R12).
const (
	monitorNoVerifyReportMessage = "no verify report to compare with"
	monitorNoBaselineMessage     = "the verify report has no decided L4 criterion"
	monitorNoCriteriaMessage     = "the intent has no success criteria to judge"
	monitorNoSampleMessage       = "no succeeded run left an output to sample"
	monitorInvalidVerdictPrefix  = "judge verdict invalid: " // E23
)

// DefaultMonitorThresholds returns the D04 values.
func DefaultMonitorThresholds() types.MonitorThresholds {
	return types.MonitorThresholds{
		MinimumSuccessRate:          0.95,
		WindowRuns:                  20,
		MinimumRunsForRates:         5,
		LatencyFractionOfRunTimeout: 0.8,
		CostWarningFraction:         0.8,
		AllowedDriftDrop:            0.10,
		DriftSamples:                5,
		MaxFixturesPerCheck:         20,
	}
}

type monitorService struct {
	deploymentRepository        types.DeploymentRepository
	runRepository               types.RunRepository
	intentRepository            types.IntentRepository
	reportRepository            types.ReportRepository
	alertRepository             types.AlertRepository
	regressionFixtureRepository types.RegressionFixtureRepository
	judgeAdapter                types.JudgeAdapter
	promptContext               types.JudgePromptContext
	secretScanner               types.SecretScanner
	clock                       func() time.Time
	specRepository              types.SpecRepository
	costService                 types.CostService
	logger                      *slog.Logger
	settings                    types.MonitorSettings
	thresholds                  types.MonitorThresholds
}

// NewMonitorService builds the service, or returns ErrMonitorMisconfigured naming a nil dependency or a
// threshold out of range (R22). The settings are not checked: a zero run timeout makes latency unknown.
func NewMonitorService(dependencies types.MonitorDependencies, settings types.MonitorSettings, thresholds types.MonitorThresholds) (types.MonitorService, error) {
	if err := guardMonitorDependencies(dependencies); err != nil {
		return nil, err
	}
	if err := guardMonitorThresholds(thresholds); err != nil {
		return nil, err
	}
	return &monitorService{
		deploymentRepository:        dependencies.DeploymentRepository,
		runRepository:               dependencies.RunRepository,
		intentRepository:            dependencies.IntentRepository,
		reportRepository:            dependencies.ReportRepository,
		alertRepository:             dependencies.AlertRepository,
		regressionFixtureRepository: dependencies.RegressionFixtureRepository,
		judgeAdapter:                dependencies.JudgeAdapter,
		promptContext:               dependencies.PromptContext,
		secretScanner:               dependencies.SecretScanner,
		clock:                       dependencies.Clock,
		specRepository:              dependencies.SpecRepository,
		costService:                 dependencies.CostService,
		logger:                      dependencies.Logger,
		settings:                    settings,
		thresholds:                  thresholds,
	}, nil
}

// CheckMonitors runs `forge monitor`: it captures every new failed run as a regression fixture, runs the five
// checks, writes one alert per new trip or failure, and returns the report.
func (service *monitorService) CheckMonitors(ctx context.Context) (monitormodels.MonitorReport, error) {
	// 1. Load the deployment and the intent. Without them there is nothing to monitor, and nothing is written.
	deployment, err := service.loadDeployment()
	if err != nil {
		return monitormodels.MonitorReport{}, err
	}
	intent, err := service.loadIntent()
	if err != nil {
		return monitormodels.MonitorReport{}, err
	}

	// 2. Read the runs of this deployment: one per run id, oldest first.
	runs, err := service.loadRunsSinceDeploy(deployment)
	if err != nil {
		return monitormodels.MonitorReport{}, err
	}

	// 3. Save a regression fixture for each new failed run, before any check or alert (R04). Each run's trace is
	// read at most once per call and kept here, so the fixture, the cost sum and the drift sample see the same spans.
	spansByRunID := map[string][]deploymodels.TraceSpan{}
	capture, err := service.captureRegressions(ctx, deployment, runs, spansByRunID)
	if err != nil {
		return monitormodels.MonitorReport{}, err
	}

	// 4. Run the five checks in report order. Only the drift check calls the judge.
	now := service.clock().UTC()
	finishedRuns := monitorFinishedRuns(runs)
	driftCheck, err := service.judgeDrift(ctx, intent, finishedRuns, spansByRunID)
	if err != nil {
		return monitormodels.MonitorReport{}, err
	}
	checks := []monitormodels.MonitorCheck{
		CheckSuccessRate(finishedRuns, service.thresholds),
		CheckLatency(finishedRuns, service.settings.RunTimeout, service.thresholds),
		service.checkLLMCost(runs, intent, now, spansByRunID),
		driftCheck,
		CheckAuth(finishedRuns),
	}

	// 5. A cancel stops the call before any alert is written (R17).
	if err := ctx.Err(); err != nil {
		return monitormodels.MonitorReport{}, service.cancelled(err)
	}

	// 6. Write one alert per tripped check and per captured failed run; keys already in the log are skipped.
	alertsWritten, err := service.writeAlerts(deployment, checks, capture.failures, now)
	if err != nil {
		return monitormodels.MonitorReport{}, err
	}

	// 7. Log the outcome and return the report, with ErrMonitorTripped when a check tripped (R16).
	report := monitormodels.MonitorReport{
		SpecHash:              deployment.SpecHash,
		DeploymentStatus:      deployment.Status,
		CheckedAt:             now,
		RunsSinceDeploy:       len(runs),
		Checks:                checks,
		NewRegressionFixtures: capture.newFixturePaths,
		AlertsWritten:         alertsWritten,
		Notes:                 append(capture.notes, refusedRunNotes(runs)...),
	}
	service.logReport(report)
	return report, monitorTrippedError(checks)
}

// refusedRunNotes is one note when runs were refused before they started, with the reason of the last one. No check
// counts them: the workflow itself did not fail.
func refusedRunNotes(runs []deploymodels.RunIndexEntry) []string {
	refusedCount := 0
	lastRefused := deploymodels.RunIndexEntry{}
	for _, run := range runs {
		if run.Status == deploymodels.RunStatusRefused {
			refusedCount++
			lastRefused = run
		}
	}
	if refusedCount == 0 {
		return []string{}
	}
	return []string{fmt.Sprintf(monitorRefusedRunsNote, refusedCount, lastRefused.RunID, lastRefused.Reason)}
}

// loadDeployment loads deploy/deployment.json and allows only a canary or live deployment (R01).
func (service *monitorService) loadDeployment() (*deploymodels.Deployment, error) {
	deployment, err := service.deploymentRepository.FindDeployment()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, monitorerrors.NewErrNothingDeployed("")
	}
	if err != nil {
		return nil, service.loadFailed(monitorDeploymentArtifact, err)
	}
	if err := guardDeploymentIsMonitored(deployment); err != nil {
		return nil, err
	}
	return deployment, nil
}

// loadIntent loads intent.yaml for the budget and the success criteria (R02).
func (service *monitorService) loadIntent() (*intakemodels.IntentContract, error) {
	intent, err := service.intentRepository.FindIntent()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, monitorerrors.NewErrMonitorInputMissing(monitorIntentArtifact)
	}
	if err != nil {
		return nil, service.loadFailed(monitorIntentArtifact, err)
	}
	return intent, nil
}

// loadRunsSinceDeploy reads the run index once, keeps the last line of each run id (file order), drops runs
// that started before the deployment, and orders the rest by start time, then run id (R03, D10).
func (service *monitorService) loadRunsSinceDeploy(deployment *deploymodels.Deployment) ([]deploymodels.RunIndexEntry, error) {
	entries, err := service.runRepository.ListRunIndexEntries()
	if err != nil {
		return nil, service.loadFailed(monitorRunIndexArtifact, err)
	}

	positionByRunID := map[string]int{}
	latestEntries := []deploymodels.RunIndexEntry{}
	for _, entry := range entries {
		position, seen := positionByRunID[entry.RunID]
		if seen {
			latestEntries[position] = entry
			continue
		}
		positionByRunID[entry.RunID] = len(latestEntries)
		latestEntries = append(latestEntries, entry)
	}

	runs := []deploymodels.RunIndexEntry{}
	for _, entry := range latestEntries {
		if !entry.StartedAt.Before(deployment.DeployedAt) {
			runs = append(runs, entry)
		}
	}
	sort.SliceStable(runs, func(left int, right int) bool { return monitorRunStartsBefore(runs[left], runs[right]) })
	return runs, nil
}

// monitorRunStartsBefore orders runs by start time, then by run id when they started at the same time.
func monitorRunStartsBefore(left deploymodels.RunIndexEntry, right deploymodels.RunIndexEntry) bool {
	if !left.StartedAt.Equal(right.StartedAt) {
		return left.StartedAt.Before(right.StartedAt)
	}
	return left.RunID < right.RunID
}

// monitorCapture is what regression capture did in one call.
type monitorCapture struct {
	newFixturePaths []string                 // saved in this call, oldest run first
	failures        []monitorCapturedFailure // every failed run that has a fixture now, oldest first
	notes           []string
}

// monitorCapturedFailure is one failed run and the path of its fixture.
type monitorCapturedFailure struct {
	entry       deploymodels.RunIndexEntry
	fixturePath string
}

// captureRegressions saves a fixture for each failed run that has none yet, oldest first and at most
// MaxFixturesPerCheck per call (R04, R06). An existing fixture is never rewritten. Any failure stops the call;
// fixtures already saved stay.
func (service *monitorService) captureRegressions(ctx context.Context, deployment *deploymodels.Deployment, runs []deploymodels.RunIndexEntry,
	spansByRunID map[string][]deploymodels.TraceSpan) (monitorCapture, error) {
	capture := monitorCapture{newFixturePaths: []string{}, failures: []monitorCapturedFailure{}, notes: []string{}}
	leftForNextCheck := 0
	for _, run := range runs {
		if run.Status != deploymodels.RunStatusFailed {
			continue
		}
		fixtureExists, err := service.regressionFixtureExists(run.RunID)
		if err != nil {
			return monitorCapture{}, err
		}
		if fixtureExists {
			capture.failures = append(capture.failures, monitorCapturedFailure{entry: run, fixturePath: fmt.Sprintf(monitorFixturePathFormat, run.RunID)})
			continue
		}
		if len(capture.newFixturePaths) >= service.thresholds.MaxFixturesPerCheck {
			leftForNextCheck++
			continue
		}
		fixturePath, err := service.saveRegressionFixture(ctx, deployment, run, spansByRunID)
		if err != nil {
			return monitorCapture{}, err
		}
		capture.newFixturePaths = append(capture.newFixturePaths, fixturePath)
		capture.failures = append(capture.failures, monitorCapturedFailure{entry: run, fixturePath: fixturePath})
	}
	if leftForNextCheck > 0 {
		capture.notes = append(capture.notes, fmt.Sprintf(monitorMoreFailuresNote, leftForNextCheck))
	}
	return capture, nil
}

// regressionFixtureExists reports whether the run already has a fixture. A fixture that cannot be read or is
// corrupt stops the call, so a failure is never captured twice or silently skipped.
func (service *monitorService) regressionFixtureExists(runID string) (bool, error) {
	_, err := service.regressionFixtureRepository.FindRegressionFixture(runID)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, service.loadFailed(fmt.Sprintf(monitorFixturePathFormat, runID), err)
}

// saveRegressionFixture reads the run's record and spans, builds the redacted fixture and saves it.
func (service *monitorService) saveRegressionFixture(ctx context.Context, deployment *deploymodels.Deployment, run deploymodels.RunIndexEntry,
	spansByRunID map[string][]deploymodels.TraceSpan) (string, error) {
	record, err := service.findRuntimeRunRecord(run.RunID)
	if err != nil {
		return "", err
	}
	spans, err := service.traceSpans(spansByRunID, run.RunID)
	if err != nil {
		return "", service.loadFailed(fmt.Sprintf(monitorRunTraceFormat, run.RunID), err)
	}

	if err := ctx.Err(); err != nil {
		return "", service.cancelled(err)
	}
	fixture := BuildRegressionFixture(run, record, spans, deployment.SpecHash, service.clock().UTC(), service.secretScanner)
	fixturePath, err := service.regressionFixtureRepository.SaveRegressionFixture(fixture)
	if err != nil {
		service.logger.Error("could not save a regression fixture", "run_id", run.RunID, "error", err)
		return "", monitorerrors.NewErrSavingRegressionFixture(run.RunID, err)
	}
	return fixturePath, nil
}

// findRuntimeRunRecord loads runs/<id>/run.json. A missing record is nil, not an error: the fixture then uses
// the deployment's spec hash (R05).
func (service *monitorService) findRuntimeRunRecord(runID string) (*deploymodels.RuntimeRunRecord, error) {
	record, err := service.runRepository.FindRuntimeRunRecord(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, service.loadFailed(fmt.Sprintf(monitorRunRecordFormat, runID), err)
	}
	return record, nil
}

// traceSpans returns the run's trace spans, reading runs/<id>/trace.jsonl only the first time in this call. A read
// error is returned and not remembered; each caller decides what it means (exit 1, or an unknown check).
func (service *monitorService) traceSpans(spansByRunID map[string][]deploymodels.TraceSpan, runID string) ([]deploymodels.TraceSpan, error) {
	if spans, alreadyRead := spansByRunID[runID]; alreadyRead {
		return spans, nil
	}
	spans, err := service.runRepository.FindTraceSpans(runID)
	if err != nil {
		return nil, err
	}
	spansByRunID[runID] = spans
	return spans, nil
}

// BuildRegressionFixture turns a failed run into its fixture (R05): the final index entry, the runtime record's
// version and spec hash (the deployment's hash when there is no record) and every trace span. Reasons and outputs
// are redacted, and each output is cut to 16384 bytes.
func BuildRegressionFixture(entry deploymodels.RunIndexEntry, record *deploymodels.RuntimeRunRecord, spans []deploymodels.TraceSpan,
	deploymentSpecHash string, capturedAt time.Time, scanner types.SecretScanner) *monitormodels.RegressionFixture {
	fixture := &monitormodels.RegressionFixture{
		SchemaVersion: monitormodels.CurrentRegressionFixtureSchemaVersion,
		RunID:         entry.RunID,
		SpecHash:      deploymentSpecHash,
		FailedNode:    entry.FailedNode,
		ErrorCode:     entry.ErrorCode,
		Reason:        shared.RedactText(entry.Reason, scanner),
		StartedAt:     entry.StartedAt,
		CapturedAt:    capturedAt,
		Spans:         []monitormodels.RegressionSpan{},
	}
	if entry.FinishedAt != nil {
		finishedAt := *entry.FinishedAt
		fixture.FinishedAt = &finishedAt
	}
	if record != nil && record.SpecHash != "" {
		fixture.SpecHash = record.SpecHash
	}
	if record != nil {
		fixture.Version = record.Version
	}
	for _, span := range spans {
		fixture.Spans = append(fixture.Spans, monitormodels.RegressionSpan{
			NodeID:     span.NodeID,
			Status:     span.Status,
			ErrorCode:  span.ErrorCode,
			LatencyMS:  span.LatencyMS,
			OutputText: monitorSafeOutputText(span.Output, scanner),
		})
	}
	return fixture
}

// monitorSafeOutputText is a span output as text, redacted first (so a cut never splits a secret out of
// sight of the scanner) and then cut to the output limit.
func monitorSafeOutputText(output json.RawMessage, scanner types.SecretScanner) string {
	return TruncateUTF8(shared.RedactText(string(output), scanner), monitorOutputLimitBytes)
}

// TruncateUTF8 returns text unchanged when it fits in maxBytes. Otherwise it cuts on a rune boundary at or
// below maxBytes and adds "…[truncated]".
func TruncateUTF8(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	cutAt := maxBytes
	if cutAt < 0 {
		cutAt = 0
	}
	for cutAt > 0 && !utf8.RuneStart(text[cutAt]) {
		cutAt--
	}
	return text[:cutAt] + monitorTruncatedTextSuffix
}

// monitorFinishedRuns keeps the runs whose final status is succeeded or failed (R03).
func monitorFinishedRuns(runs []deploymodels.RunIndexEntry) []deploymodels.RunIndexEntry {
	finishedRuns := []deploymodels.RunIndexEntry{}
	for _, run := range runs {
		if run.Status == deploymodels.RunStatusSucceeded || run.Status == deploymodels.RunStatusFailed {
			finishedRuns = append(finishedRuns, run)
		}
	}
	return finishedRuns
}

// checkLLMCost sums this month's LLM spend and compares it with the budget (R09). A span file that cannot be
// read makes the check unknown, naming the run, and the other checks go on.
func (service *monitorService) checkLLMCost(runs []deploymodels.RunIndexEntry, intent *intakemodels.IntentContract, now time.Time,
	spansByRunID map[string][]deploymodels.TraceSpan) monitormodels.MonitorCheck {
	monthCost, unreadableRunID, err := service.monthToDateCost(runs, now, spansByRunID)
	if err != nil {
		// Start from the budget check so the threshold text is the same, then say why there is no value.
		check := CheckLLMCost(0, intent.Budget.LLMUSDPerMonth, now, service.thresholds)
		check.Status = monitormodels.MonitorStatusUnknown
		check.Value = ""
		check.Message = fmt.Sprintf(monitorUnreadableTrace, unreadableRunID, err)
		return check
	}
	check := CheckLLMCost(monthCost.knownUSD, intent.Budget.LLMUSDPerMonth, now, service.thresholds)
	if monthCost.isEstimate && check.Value != "" {
		check.Value += sharedmappers.EstimateSuffix
	}
	if monthCost.unknownTokens > 0 || monthCost.hasCallsWithoutTokens {
		check = checkUnknownLLMCost(check, monthCost, intent.Budget.LLMUSDPerMonth, service.limitPriceOfUnpricedTokens(), service.thresholds.CostWarningFraction)
	}
	return markUnknownRuns(check, monthCost)
}

// markUnknownRuns makes an ok check unknown when the cost of some run cannot be told (D73). A tripped or warning
// check stays as it is, and the known dollars stay in its value.
func markUnknownRuns(check monitormodels.MonitorCheck, monthCost monitorMonthCost) monitormodels.MonitorCheck {
	if !monthCost.hasUnknownRun || check.Status != monitormodels.MonitorStatusOK {
		return check
	}
	check.Value += monitorRunWithoutPricedSpanValue
	check.Status = monitormodels.MonitorStatusUnknown
	check.Message = monitorRunWithoutPricedSpanMessage
	return check
}

// monitorMonthCost is this month's LLM spend: the known dollars, and the model calls nobody knows the price of.
type monitorMonthCost struct {
	knownUSD      float64
	unknownTokens int
	// hasCallsWithoutTokens is set when a framework reported neither a price nor a token count.
	hasCallsWithoutTokens bool
	// isEstimate is set when a part of knownUSD comes from a price list.
	isEstimate bool
	// hasUnknownRun is set when the cost of a run of this month cannot be told (answerRunCost).
	hasUnknownRun bool
}

// monitorLimitPrice is the price that limits tokens without a price of their own, and the words for its model.
type monitorLimitPrice struct {
	modelText     string
	perMillionUSD float64
}

// limitPriceOfUnpricedTokens picks the price that limits tokens without one (D40): the dearest model the workflow
// names, else the model of the login, else the dearest model of the whole list.
func (service *monitorService) limitPriceOfUnpricedTokens() monitorLimitPrice {
	dearest := monitorLimitPrice{}
	for _, model := range service.workflowModels() {
		price, isPriced := service.costService.FindModelPrice(model)
		if isPriced && shared.HighestPriceOf(price) > dearest.perMillionUSD {
			dearest = monitorLimitPrice{modelText: model + monitorWorkflowModelNote, perMillionUSD: shared.HighestPriceOf(price)}
		}
	}
	if dearest.perMillionUSD > 0 {
		return dearest
	}
	loginPrice, isPriced := service.costService.FindModelPrice(service.settings.LoginModel)
	if isPriced && shared.HighestPriceOf(loginPrice) > 0 {
		return monitorLimitPrice{modelText: service.settings.LoginModel + monitorLoginModelNote, perMillionUSD: shared.HighestPriceOf(loginPrice)}
	}
	return monitorLimitPrice{modelText: monitorDearestModelText, perMillionUSD: service.settings.HighestPricePerMillionUSD}
}

// workflowModels returns the models the nodes of the project's spec name. Without a readable spec there are none,
// and the limit falls back to the model of the login.
func (service *monitorService) workflowModels() []string {
	spec, err := service.specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			service.logger.Warn("the spec cannot be read; the token limit uses the model of the login", "error", err)
		}
		return nil
	}
	models := []string{}
	for _, node := range spec.Nodes {
		if model := shared.ModelIDOfStep(node); model != "" {
			models = append(models, model)
		}
	}
	return models
}

// monthToDateCost adds up the cost of every span of every run started in now's UTC month. The runs are already
// the runs since the deployment. A cost that is negative, NaN or infinite is ignored (E14). A span whose price is
// unknown adds its tokens, never $0. A run whose cost cannot be told sets hasUnknownRun (D73).
func (service *monitorService) monthToDateCost(runs []deploymodels.RunIndexEntry, now time.Time, spansByRunID map[string][]deploymodels.TraceSpan) (monitorMonthCost, string, error) {
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthCost := monitorMonthCost{}
	aiSteps := service.aiSteps()
	for _, run := range runs {
		if run.StartedAt.Before(monthStart) {
			continue
		}
		spans, err := service.traceSpans(spansByRunID, run.RunID)
		if err != nil {
			return monitorMonthCost{}, run.RunID, err
		}
		pricedSpans := []deploymodels.TraceSpan{}
		for _, span := range spans {
			pricedSpan := shared.PriceSpan(span, service.costService)
			pricedSpans = append(pricedSpans, pricedSpan)
			monthCost = addSpanCost(monthCost, pricedSpan)
		}
		if answerRunCost(run, aiSteps, pricedSpans) == runCostUnknown {
			monthCost.hasUnknownRun = true
		}
	}
	return monthCost, "", nil
}

// monitorAISteps says which nodes of the spec call a model. isKnown is false when the spec is missing or unreadable.
type monitorAISteps struct {
	isKnown bool
	nodeIDs map[string]bool
}

// aiSteps reads the spec and lists the nodes of kind llm or agent, whatever their model field says.
func (service *monitorService) aiSteps() monitorAISteps {
	spec, err := service.specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			service.logger.Warn("the spec cannot be read; the cost of the runs is unknown", "error", err)
		}
		return monitorAISteps{}
	}
	steps := monitorAISteps{isKnown: true, nodeIDs: map[string]bool{}}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent {
			steps.nodeIDs[node.ID] = true
		}
	}
	return steps
}

// spanHasAnyCost reports whether a span says anything about cost: dollars, a cost source, model calls or tokens.
func spanHasAnyCost(span deploymodels.TraceSpan) bool {
	return span.CostUSD > 0 || span.CostSource != "" || len(span.ModelCalls) > 0 || span.Tokens > 0
}

// spanHasCallWithoutTokens reports whether the span has no tokens at all, or a model call without a token count.
func spanHasCallWithoutTokens(span deploymodels.TraceSpan) bool {
	if span.Tokens <= 0 {
		return true
	}
	for _, modelCall := range span.ModelCalls {
		if modelCall.InputTokens+modelCall.OutputTokens <= 0 {
			return true
		}
	}
	return false
}

// addSpanCost adds one priced span to the month's cost. A span with an unknown part can also have known dollars.
func addSpanCost(monthCost monitorMonthCost, span deploymodels.TraceSpan) monitorMonthCost {
	if span.CostSource == types.CostSourceUnknown {
		monthCost.unknownTokens += max(0, span.Tokens)
		monthCost.hasCallsWithoutTokens = monthCost.hasCallsWithoutTokens || spanHasCallWithoutTokens(span)
	}
	if span.CostUSD >= 0 && !math.IsInf(span.CostUSD, 1) {
		monthCost.knownUSD += span.CostUSD
		monthCost.isEstimate = monthCost.isEstimate || (len(span.ModelCalls) > 0 && span.CostUSD > 0)
	}
	return monthCost
}

// monitorDriftSample is one sampled production output sent to the judge.
type monitorDriftSample struct {
	RunID  string `json:"run_id"`
	Output string `json:"output"`
}

// monitorDriftCriterion is one success criterion sent to the judge: only its id and text.
type monitorDriftCriterion struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// monitorDriftJudgeMaterials is everything the drift judge sees (D05): criteria and redacted samples only.
type monitorDriftJudgeMaterials struct {
	Criteria []monitorDriftCriterion `json:"criteria"`
	Samples  []monitorDriftSample    `json:"samples"`
}

// judgeDrift re-scores recent production outputs with the judge and compares the pass rate with the verify
// baseline (R11–R13). Every reason not to judge is an unknown check; only a cancel is an error.
func (service *monitorService) judgeDrift(ctx context.Context, intent *intakemodels.IntentContract, finishedRuns []deploymodels.RunIndexEntry,
	spansByRunID map[string][]deploymodels.TraceSpan) (monitormodels.MonitorCheck, error) {
	baseline, source, unknownMessage := service.driftBaseline()
	if unknownMessage != "" {
		return monitorUnknownDriftCheck(source, unknownMessage, service.thresholds), nil
	}
	materials, unknownMessage := service.collectDriftMaterials(intent, finishedRuns, spansByRunID)
	if unknownMessage != "" {
		return monitorUnknownDriftCheck(source, unknownMessage, service.thresholds), nil
	}

	if err := ctx.Err(); err != nil {
		return monitormodels.MonitorCheck{}, service.cancelled(err)
	}
	result, err := service.callDriftJudge(ctx, materials)
	if err != nil && (ctx.Err() != nil || errors.Is(err, context.Canceled)) {
		return monitormodels.MonitorCheck{}, service.cancelled(err)
	}
	if err != nil {
		return monitorUnknownDriftCheck(source, "the judge call failed: "+err.Error(), service.thresholds), nil //nolint:nilerr // a failed judge call becomes an unknown drift check
	}

	passed, decided, err := ScoreDriftVerdict(result.VerdictJSON, monitorSampleRunIDs(materials.Samples), monitorCriterionIDs(materials.Criteria))
	if err != nil {
		message := monitorWithFallbackNote(monitorInvalidVerdictMessage(err), result.FellBack)
		return monitorUnknownDriftCheck(source, message, service.thresholds), nil
	}
	check := CheckJudgeDrift(baseline, passed, decided, result.FellBack, service.thresholds)
	check.Source = source
	return check, nil
}

// collectDriftMaterials gathers the criteria and the samples the judge sees. It returns a message saying why
// there is nothing to judge, or "" when there is.
func (service *monitorService) collectDriftMaterials(intent *intakemodels.IntentContract, finishedRuns []deploymodels.RunIndexEntry,
	spansByRunID map[string][]deploymodels.TraceSpan) (monitorDriftJudgeMaterials, string) {
	criteria := monitorDriftCriteria(intent)
	if len(criteria) == 0 {
		return monitorDriftJudgeMaterials{}, monitorNoCriteriaMessage
	}
	samples, unreadableRunID, err := service.driftSamples(finishedRuns, spansByRunID)
	if err != nil {
		return monitorDriftJudgeMaterials{}, fmt.Sprintf(monitorUnreadableTrace, unreadableRunID, err)
	}
	if len(samples) == 0 {
		return monitorDriftJudgeMaterials{}, monitorNoSampleMessage
	}
	return monitorDriftJudgeMaterials{Criteria: criteria, Samples: samples}, ""
}

// driftBaseline loads the latest verify report and its L4 pass rate. It returns a message saying why there is
// no baseline, or "" when there is one.
func (service *monitorService) driftBaseline() (float64, string, string) {
	report, err := service.reportRepository.FindLatestReport()
	if errors.Is(err, fs.ErrNotExist) {
		return 0, monitorSourceVerifyReport, monitorNoVerifyReportMessage
	}
	if err != nil {
		return 0, monitorSourceVerifyReport, "could not read the latest verify report: " + err.Error()
	}
	source := monitorSourceVerifyReport + " " + monitorTimeText(report.CreatedAt)
	baseline, found := BaselinePassRate(report)
	if !found {
		return 0, source, monitorNoBaselineMessage
	}
	return baseline, source, ""
}

// monitorUnknownDriftCheck is a judge_drift check that could not be scored.
func monitorUnknownDriftCheck(source string, message string, thresholds types.MonitorThresholds) monitormodels.MonitorCheck {
	check := CheckJudgeDrift(0, 0, 0, false, thresholds)
	check.Source = source
	check.Message = message
	return check
}

// monitorDriftCriteria lists the intent's success criteria by id and text only.
func monitorDriftCriteria(intent *intakemodels.IntentContract) []monitorDriftCriterion {
	criteria := []monitorDriftCriterion{}
	for _, criterion := range intent.SuccessCriteria {
		criteria = append(criteria, monitorDriftCriterion{ID: criterion.ID, Text: criterion.Text})
	}
	return criteria
}

// driftSamples takes the last DriftSamples succeeded runs and, for each, the output of its last trace span,
// redacted and cut (R12). A run with no spans or an empty last output is skipped, not replaced. A trace that
// cannot be read stops the sampling and returns that run's id, so the check is unknown instead of judged on a
// silently smaller sample (fail closed, like E15).
func (service *monitorService) driftSamples(finishedRuns []deploymodels.RunIndexEntry, spansByRunID map[string][]deploymodels.TraceSpan) ([]monitorDriftSample, string, error) {
	succeededRuns := []deploymodels.RunIndexEntry{}
	for _, run := range finishedRuns {
		if run.Status == deploymodels.RunStatusSucceeded {
			succeededRuns = append(succeededRuns, run)
		}
	}

	samples := []monitorDriftSample{}
	for _, run := range monitorLastRuns(succeededRuns, service.thresholds.DriftSamples) {
		spans, err := service.traceSpans(spansByRunID, run.RunID)
		if err != nil {
			return nil, run.RunID, err
		}
		if len(spans) == 0 {
			continue
		}
		output := spans[len(spans)-1].Output
		if len(output) == 0 {
			continue
		}
		samples = append(samples, monitorDriftSample{RunID: run.RunID, Output: monitorSafeOutputText(output, service.secretScanner)})
	}
	return samples, "", nil
}

// callDriftJudge makes the one judge call of a monitor check, with the fixed drift rubric and verdict schema.
func (service *monitorService) callDriftJudge(ctx context.Context, materials monitorDriftJudgeMaterials) (types.JudgeResult, error) {
	materialsJSON, err := json.Marshal(materials)
	if err != nil {
		return types.JudgeResult{}, err
	}
	card, level := shared.JudgeCallPrompt(service.promptContext, shared.ThinkingTaskReviewDesign,
		"review_design: judge the monitor drift samples against the request", "Judge monitor drift.",
		"changing the request or the workflow", "too few samples to judge", "JSON with the drift verdict")
	request := types.JudgeRequest{
		RunID:            MonitorDriftRunID(monitorSampleRunIDs(materials.Samples)),
		RubricText:       assets.MonitorDriftRubricMarkdown,
		MaterialsJSON:    materialsJSON,
		OutputSchemaJSON: json.RawMessage(assets.MonitorDriftVerdictSchemaJSON),
		Model:            service.settings.JudgeModel,
		Role:             types.ModelRoleMonitor,
		TaskCard:         card,
		ThinkingLevel:    level,
	}
	return service.judgeAdapter.Judge(ctx, request)
}

// monitorInvalidVerdictMessage is "judge verdict invalid: <reason>" (E23). It uses only the typed error's reason,
// because the error's own text already says the verdict is unusable.
func monitorInvalidVerdictMessage(err error) string {
	var verdictInvalidError *verifyerrors.ErrJudgeVerdictInvalid
	if errors.As(err, &verdictInvalidError) {
		return monitorInvalidVerdictPrefix + verdictInvalidError.Reason
	}
	return monitorInvalidVerdictPrefix + err.Error()
}

// MonitorDriftRunID is "drift-" plus the first 12 hex of sha256 of the sorted sampled run ids joined by ",".
func MonitorDriftRunID(sampledRunIDs []string) string {
	sortedRunIDs := append([]string{}, sampledRunIDs...)
	sort.Strings(sortedRunIDs)
	digest := sha256.Sum256([]byte(strings.Join(sortedRunIDs, ",")))
	return monitorDriftRunIDPrefix + hex.EncodeToString(digest[:])[:monitorDriftRunIDHexLength]
}

// monitorSampleRunIDs lists the run ids of the samples, in sample order.
func monitorSampleRunIDs(samples []monitorDriftSample) []string {
	runIDs := []string{}
	for _, sample := range samples {
		runIDs = append(runIDs, sample.RunID)
	}
	return runIDs
}

// monitorCriterionIDs lists the ids of the criteria, in intent order.
func monitorCriterionIDs(criteria []monitorDriftCriterion) []string {
	criterionIDs := []string{}
	for _, criterion := range criteria {
		criterionIDs = append(criterionIDs, criterion.ID)
	}
	return criterionIDs
}

// writeAlerts appends one alert per captured failed run and per tripped check, skipping every key already in
// alerts.jsonl (R14, D08). It returns how many alerts it wrote.
func (service *monitorService) writeAlerts(deployment *deploymodels.Deployment, checks []monitormodels.MonitorCheck, failures []monitorCapturedFailure, now time.Time) (int, error) {
	existingAlerts, err := service.alertRepository.ListAlerts()
	if err != nil {
		return 0, service.loadFailed(monitorAlertsArtifact, err)
	}
	writtenKeys := map[string]bool{}
	for _, existingAlert := range existingAlerts {
		writtenKeys[existingAlert.Key] = true
	}

	alertsWritten := 0
	for _, alert := range monitorNewAlerts(deployment, checks, failures, now) {
		if writtenKeys[alert.Key] {
			continue
		}
		if err := service.alertRepository.AppendAlert(alert); err != nil {
			service.logger.Error("could not write an alert", "key", alert.Key, "error", err)
			return alertsWritten, monitorerrors.NewErrSavingAlert(err)
		}
		writtenKeys[alert.Key] = true
		alertsWritten++
	}
	return alertsWritten, nil
}

// monitorNewAlerts builds the alerts this call wants: one run_failure per captured failed run (oldest first),
// then one per tripped check, keyed by the UTC day of now.
func monitorNewAlerts(deployment *deploymodels.Deployment, checks []monitormodels.MonitorCheck, failures []monitorCapturedFailure, now time.Time) []monitormodels.Alert {
	alerts := []monitormodels.Alert{}
	for _, failure := range failures {
		alerts = append(alerts, monitormodels.Alert{
			SchemaVersion: monitormodels.CurrentAlertSchemaVersion,
			Key:           monitormodels.AlertCheckRunFailure + ":" + failure.entry.RunID,
			Check:         monitormodels.AlertCheckRunFailure,
			At:            now,
			SpecHash:      deployment.SpecHash,
			RunID:         failure.entry.RunID,
			FixturePath:   failure.fixturePath,
			Message:       monitorRunFailureMessage(failure.entry),
		})
	}
	for _, check := range checks {
		if check.Status != monitormodels.MonitorStatusTripped {
			continue
		}
		alerts = append(alerts, monitormodels.Alert{
			SchemaVersion: monitormodels.CurrentAlertSchemaVersion,
			Key:           check.Name + ":" + now.UTC().Format(monitorAlertKeyDateLayout),
			Check:         check.Name,
			At:            now,
			SpecHash:      deployment.SpecHash,
			Value:         check.Value,
			Threshold:     check.Threshold,
			Message:       check.Message,
		})
	}
	return alerts
}

// monitorRunFailureMessage is "run <id> failed at <node>: <error code>". The free-text reason is left out on
// purpose: it may hold production data, and the fixture keeps its redacted copy.
func monitorRunFailureMessage(entry deploymodels.RunIndexEntry) string {
	message := "run " + entry.RunID + " failed"
	if entry.FailedNode != "" {
		message += " at " + entry.FailedNode
	}
	if entry.ErrorCode != "" {
		message += ": " + entry.ErrorCode
	}
	return message
}

// logReport logs one info line with every status, and a warning per tripped or unknown check. Only check
// names, statuses and monitor messages are logged; never a run reason, an output text or a secret.
func (service *monitorService) logReport(report monitormodels.MonitorReport) {
	statusAttributes := []any{}
	for _, check := range report.Checks {
		statusAttributes = append(statusAttributes, check.Name, check.Status)
		if check.Status == monitormodels.MonitorStatusTripped {
			service.logger.Warn("monitor tripped", "check", check.Name, "value", check.Value, "threshold", check.Threshold)
		}
		if check.Status == monitormodels.MonitorStatusUnknown {
			service.logger.Warn("monitor unknown", "check", check.Name, "reason", check.Message)
		}
	}
	statusAttributes = append(statusAttributes, "new_fixtures", len(report.NewRegressionFixtures), "alerts_written", report.AlertsWritten)
	service.logger.Info("monitors checked", statusAttributes...)
}

// monitorTrippedError is ErrMonitorTripped naming the tripped checks in check order, or nil (R16).
func monitorTrippedError(checks []monitormodels.MonitorCheck) error {
	trippedChecks := []string{}
	for _, check := range checks {
		if check.Status == monitormodels.MonitorStatusTripped {
			trippedChecks = append(trippedChecks, check.Name)
		}
	}
	if len(trippedChecks) == 0 {
		return nil
	}
	return monitorerrors.NewErrMonitorTripped(trippedChecks)
}

// loadFailed logs and wraps a failure to read one of the monitor's files.
func (service *monitorService) loadFailed(artifact string, err error) error {
	service.logger.Error("could not load a monitor input", "artifact", artifact, "error", err)
	return monitorerrors.NewErrLoadingMonitorInput(artifact, err)
}

// cancelled logs and wraps a cancelled context.
func (service *monitorService) cancelled(err error) error {
	service.logger.Warn("monitor check cancelled", "error", err)
	return monitorerrors.NewErrMonitorCancelled(err)
}
