package monitor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Fixed numbers of the monitor checks (S55 §4.3, D04).
const (
	monitorProjectionMonthHours = 720  // the month length of the cost projection, as in S22's L0-08 rule
	monitorMinimumElapsedHours  = 1.0  // the projection never divides by less than one hour
	monitorTokensPerPricedUnit  = 1e6  // list prices are per million tokens
	monitorFloatTolerance       = 1e-9 // keeps float noise (0.92 - 0.82) from tripping an exact limit
	monitorNearestRankBase      = 1    // nearest-rank percentiles count ranks from 1
)

// The largest allowed value of each whole-number threshold (§4.3 MonitorThresholds ranges).
const (
	monitorMaximumWindowRuns       = 1000 // WindowRuns: 1..1000
	monitorMaximumDriftSamples     = 20   // DriftSamples: 1..20
	monitorMaximumFixturesPerCheck = 100  // MaxFixturesPerCheck: 1..100
)

// monitorUnauthorizedErrorCode is the runtime's error code for a connector or LLM answer with HTTP 401 or 403.
const monitorUnauthorizedErrorCode = "unauthorized"

// Where each check's threshold comes from (§4.3 Sources).
const (
	monitorSourceDefaults     = "default (D04)"
	monitorSourceRunTimeout   = "deploy run timeout"
	monitorSourceBudget       = "intent.budget.llm_usd_per_month"
	monitorSourceVerifyReport = "verify report"
	monitorSourceErrorCodes   = "run error codes"
)

// The fixed texts of the checks.
const (
	monitorThresholdNotSet       = "not set"
	monitorAuthThreshold         = "a success after the last auth failure"
	monitorAuthTrippedMessage    = "credentials stopped working; re-authenticate the connector"
	monitorJudgeFellBackSuffix   = " (judge fell back)"
	monitorDriftVerdictPass      = "pass"
	monitorDriftVerdictFail      = "fail"
	monitorDriftVerdictUnknown   = "unknown"
	MonitorDriftSamplesMissing   = "samples is missing"
	monitorDriftTrailingData     = "there is text after the verdict object"
	monitorDriftVerdictOutOfEnum = "verdict %q is not pass, fail or unknown"
	monitorDriftJudgeName        = "drift"
)

// guardMonitorDependencies refuses a nil dependency, naming its field (R22).
func guardMonitorDependencies(dependencies types.MonitorDependencies) error {
	checks := []struct {
		name      string
		isMissing bool
	}{
		{"DeploymentRepository", dependencies.DeploymentRepository == nil},
		{"RunRepository", dependencies.RunRepository == nil},
		{"IntentRepository", dependencies.IntentRepository == nil},
		{"ReportRepository", dependencies.ReportRepository == nil},
		{"AlertRepository", dependencies.AlertRepository == nil},
		{"RegressionFixtureRepository", dependencies.RegressionFixtureRepository == nil},
		{"JudgeAdapter", dependencies.JudgeAdapter == nil},
		{"SecretScanner", dependencies.SecretScanner == nil},
		{"SpecRepository", dependencies.SpecRepository == nil},
		{"CostService", dependencies.CostService == nil},
		{"Clock", dependencies.Clock == nil},
		{shared.DependencyNameLogger, dependencies.Logger == nil},
	}
	for _, check := range checks {
		if check.isMissing {
			return monitorerrors.NewErrMonitorMisconfigured(check.name)
		}
	}
	return nil
}

// guardMonitorThresholds refuses a threshold outside its §4.3 range, naming its field (R22). Every float test is
// written so that NaN fails it.
func guardMonitorThresholds(thresholds types.MonitorThresholds) error {
	checks := []struct {
		name    string
		isValid bool
	}{
		{"MinimumSuccessRate", isAboveZeroUpToOne(thresholds.MinimumSuccessRate)},
		{"WindowRuns", isWholeInRange(thresholds.WindowRuns, monitorMaximumWindowRuns)},
		{"MinimumRunsForRates", isWholeInRange(thresholds.MinimumRunsForRates, thresholds.WindowRuns)},
		{"LatencyFractionOfRunTimeout", isAboveZeroUpToOne(thresholds.LatencyFractionOfRunTimeout)},
		{"CostWarningFraction", isAboveZeroBelowOne(thresholds.CostWarningFraction)},
		{"AllowedDriftDrop", isZeroUpToBelowOne(thresholds.AllowedDriftDrop)},
		{"DriftSamples", isWholeInRange(thresholds.DriftSamples, monitorMaximumDriftSamples)},
		{"MaxFixturesPerCheck", isWholeInRange(thresholds.MaxFixturesPerCheck, monitorMaximumFixturesPerCheck)},
	}
	for _, check := range checks {
		if !check.isValid {
			return monitorerrors.NewErrMonitorMisconfigured(check.name)
		}
	}
	return nil
}

// isAboveZeroUpToOne is true for 0 < value <= 1; NaN is false.
func isAboveZeroUpToOne(value float64) bool {
	return value > 0 && value <= 1
}

// isAboveZeroBelowOne is true for 0 < value < 1; NaN is false.
func isAboveZeroBelowOne(value float64) bool {
	return value > 0 && value < 1
}

// isZeroUpToBelowOne is true for 0 <= value < 1; NaN is false.
func isZeroUpToBelowOne(value float64) bool {
	return value >= 0 && value < 1
}

// isWholeInRange is true for 1 <= value <= highest.
func isWholeInRange(value int, highest int) bool {
	return value >= 1 && value <= highest
}

// guardDeploymentIsMonitored allows only a canary or live deployment to be monitored (R01).
func guardDeploymentIsMonitored(deployment *deploymodels.Deployment) error {
	if deployment.Status == deploymodels.DeploymentStatusCanary || deployment.Status == deploymodels.DeploymentStatusLive {
		return nil
	}
	return monitorerrors.NewErrNothingDeployed(deployment.Status)
}

// IsAuthFailureErrorCode reports whether a run error code means a credential was refused (R10):
// "unauthorized" (runtime, HTTP 401/403) and "secret_missing" (S51 R39). No other code counts.
func IsAuthFailureErrorCode(errorCode string) bool {
	switch errorCode {
	case monitorUnauthorizedErrorCode, deploy.LiveRunErrorSecretMissing:
		return true
	default:
		return false
	}
}

// CheckSuccessRate compares succeeded ÷ finished over the last WindowRuns finished runs with the minimum (R07).
// Fewer than MinimumRunsForRates runs is unknown, never tripped (D03).
func CheckSuccessRate(finishedRuns []deploymodels.RunIndexEntry, thresholds types.MonitorThresholds) monitormodels.MonitorCheck {
	check := monitormodels.MonitorCheck{
		Name:      monitormodels.MonitorCheckSuccessRate,
		Threshold: fmt.Sprintf(">= %.2f", thresholds.MinimumSuccessRate),
		Source:    monitorSourceDefaults,
	}
	windowRuns := monitorLastRuns(finishedRuns, thresholds.WindowRuns)
	if len(windowRuns) < thresholds.MinimumRunsForRates {
		check.Status = monitormodels.MonitorStatusUnknown
		check.Message = fmt.Sprintf("only %d finished runs (need %d)", len(windowRuns), thresholds.MinimumRunsForRates)
		return check
	}

	succeeded := 0
	for _, run := range windowRuns {
		if run.Status == deploymodels.RunStatusSucceeded {
			succeeded++
		}
	}
	rate := float64(succeeded) / float64(len(windowRuns))
	check.Value = fmt.Sprintf("%.2f (%d/%d)", rate, succeeded, len(windowRuns))
	check.Message = fmt.Sprintf("%d of the last %d finished runs succeeded", succeeded, len(windowRuns))
	check.Status = monitormodels.MonitorStatusOK
	if rate < thresholds.MinimumSuccessRate-monitorFloatTolerance {
		check.Status = monitormodels.MonitorStatusTripped
	}
	return check
}

// CheckLatency compares the nearest-rank p95 of the run durations in the window with a fraction of the run
// timeout (R08). Missing or negative durations are skipped; too few durations or no timeout is unknown.
func CheckLatency(finishedRuns []deploymodels.RunIndexEntry, runTimeout time.Duration, thresholds types.MonitorThresholds) monitormodels.MonitorCheck {
	check := monitormodels.MonitorCheck{Name: monitormodels.MonitorCheckLatency, Threshold: monitorThresholdNotSet, Source: monitorSourceRunTimeout}
	if runTimeout <= 0 {
		check.Status = monitormodels.MonitorStatusUnknown
		check.Message = "no run timeout is set, so there is no latency limit"
		return check
	}
	latencyLimit := time.Duration(float64(runTimeout) * thresholds.LatencyFractionOfRunTimeout)
	check.Threshold = "<= " + latencyLimit.String()

	durations := monitorRunDurations(monitorLastRuns(finishedRuns, thresholds.WindowRuns))
	if len(durations) < thresholds.MinimumRunsForRates {
		check.Status = monitormodels.MonitorStatusUnknown
		check.Message = fmt.Sprintf("only %d run durations (need %d)", len(durations), thresholds.MinimumRunsForRates)
		return check
	}

	p95 := PercentileNearestRank(durations, 0.95)
	check.Value = "p95 " + p95.String()
	check.Status = monitormodels.MonitorStatusOK
	check.Message = "p95 is within the limit"
	if p95 > latencyLimit {
		check.Status = monitormodels.MonitorStatusTripped
		check.Message = "p95 is above the limit"
	}
	return check
}

// monitorRunDurations returns FinishedAt − StartedAt of every run that has a finish time not before its start,
// sorted from short to long.
func monitorRunDurations(runs []deploymodels.RunIndexEntry) []time.Duration {
	durations := []time.Duration{}
	for _, run := range runs {
		if run.FinishedAt == nil {
			continue
		}
		duration := run.FinishedAt.Sub(run.StartedAt)
		if duration < 0 {
			continue
		}
		durations = append(durations, duration)
	}
	sort.Slice(durations, func(left int, right int) bool { return durations[left] < durations[right] })
	return durations
}

// PercentileNearestRank returns the nearest-rank percentile (0 < percentile ≤ 1) of sorted values; no values is 0.
func PercentileNearestRank(sortedValues []time.Duration, percentile float64) time.Duration {
	if len(sortedValues) == 0 {
		return 0
	}
	rank := int(math.Ceil(percentile*float64(len(sortedValues)) - monitorFloatTolerance))
	if rank < monitorNearestRankBase {
		rank = monitorNearestRankBase
	}
	if rank > len(sortedValues) {
		rank = len(sortedValues)
	}
	return sortedValues[rank-monitorNearestRankBase]
}

// CheckLLMCost compares the month-to-date LLM spend, and its projection over a 720-hour month, with the intent
// budget (R09): above the budget trips; above the warning fraction or a projection above the budget warns.
func CheckLLMCost(monthToDateUSD float64, budgetUSD float64, now time.Time, thresholds types.MonitorThresholds) monitormodels.MonitorCheck {
	check := monitormodels.MonitorCheck{Name: monitormodels.MonitorCheckLLMCost, Threshold: monitorThresholdNotSet, Source: monitorSourceBudget}
	if !(budgetUSD > 0) {
		check.Status = monitormodels.MonitorStatusUnknown
		check.Message = "the intent has no LLM budget (budget.llm_usd_per_month is not above 0)"
		return check
	}
	check.Threshold = fmt.Sprintf("<= $%.2f", budgetUSD)

	projectedUSD := monthToDateUSD * monitorProjectionMonthHours / monitorHoursElapsedInMonth(now)
	check.Value = fmt.Sprintf("%s of $%.2f (projected %s)", sharedmappers.DollarText(monthToDateUSD), budgetUSD, sharedmappers.DollarText(projectedUSD))
	switch {
	case monthToDateUSD > budgetUSD+monitorFloatTolerance:
		check.Status = monitormodels.MonitorStatusTripped
		check.Message = "this month's LLM spend is above the budget"
	case monthToDateUSD > budgetUSD*thresholds.CostWarningFraction+monitorFloatTolerance:
		check.Status = monitormodels.MonitorStatusWarn
		check.Message = fmt.Sprintf("this month's LLM spend is above %.0f%% of the budget", thresholds.CostWarningFraction*100)
	case projectedUSD > budgetUSD+monitorFloatTolerance:
		check.Status = monitormodels.MonitorStatusWarn
		check.Message = "the projected month spend is above the budget"
	default:
		check.Status = monitormodels.MonitorStatusOK
		check.Message = "LLM spend is within the budget"
	}
	return check
}

// What answerRunCost says about one run.
const (
	runCostNoAI    = "no_ai_step_ran" // a real $0
	runCostPriced  = "priced"
	runCostUnknown = "unknown"
)

// answerRunCost is the one rule for the cost of a run (D73): no AI step ran (a real $0), the AI steps that ran have a
// cost, or the cost cannot be told. A step that was skipped, not reached or still running costs nothing. A finished
// run without any span, or an AI step that ran without a cost source, is unknown. Without a readable spec the run is
// only priced when its spans say a cost.
func answerRunCost(run deploymodels.RunIndexEntry, steps monitorAISteps, spans []deploymodels.TraceSpan) string {
	if !steps.isKnown {
		return answerRunCostWithoutSpec(spans)
	}
	if len(steps.nodeIDs) == 0 {
		return runCostNoAI
	}
	if len(spans) == 0 {
		if run.Status == deploymodels.RunStatusSucceeded || run.Status == deploymodels.RunStatusFailed {
			return runCostUnknown
		}
		return runCostNoAI
	}
	answer := runCostNoAI
	for _, span := range spans {
		if !steps.nodeIDs[span.NodeID] || span.Status == monitorSpanSkipped {
			continue
		}
		if !spanHasAnyCost(span) {
			return runCostUnknown
		}
		answer = runCostPriced
	}
	return answer
}

// answerRunCostWithoutSpec answers for a product whose spec cannot be read.
func answerRunCostWithoutSpec(spans []deploymodels.TraceSpan) string {
	for _, span := range spans {
		if spanHasAnyCost(span) {
			return runCostPriced
		}
	}
	return runCostUnknown
}

// checkUnknownLLMCost adds the tokens without a known price to the spend check. They are limited to the budget divided
// by the limit price (D40), so a model without a price can never spend without a limit. A check that
// already tripped stays tripped; without a budget, a price or a token count nothing can be promised, so the check
// is unknown.
func checkUnknownLLMCost(check monitormodels.MonitorCheck, monthCost monitorMonthCost, budgetUSD float64, limitPrice monitorLimitPrice, warningFraction float64) monitormodels.MonitorCheck {
	check.Value = valueWithUnknownTokens(check.Value, monthCost)
	if check.Status == monitormodels.MonitorStatusTripped || !(budgetUSD > 0) {
		return check
	}

	tokenLimit := 0.0
	if limitPrice.perMillionUSD > 0 {
		tokenLimit = budgetUSD / limitPrice.perMillionUSD * monitorTokensPerPricedUnit
	}
	// Both shares count against one limit (D74): known dollars of the budget, plus unpriced tokens of the token limit.
	combinedShare := combinedCostShare(monthCost, budgetUSD, tokenLimit)
	if combinedShare > 1+monitorFloatTolerance {
		check.Status = monitormodels.MonitorStatusTripped
		check.Message = fmt.Sprintf("the known spend and the tokens without a known price are together above the budget; the tokens are limited to %.0f, the budget at the price of %s ($%.2f per million)", tokenLimit, limitPrice.modelText, limitPrice.perMillionUSD)
		return check
	}
	if combinedShare > warningFraction+monitorFloatTolerance && check.Status == monitormodels.MonitorStatusOK {
		check.Status = monitormodels.MonitorStatusWarn
		check.Message = fmt.Sprintf("the known spend and the tokens without a known price are together above %.0f%% of the budget", warningFraction*100)
	}
	if tokenLimit <= 0 || monthCost.hasCallsWithoutTokens {
		check.Status = monitormodels.MonitorStatusUnknown
		check.Message = "some model calls have no known price or no token count, so this month's LLM spend is not known"
	}
	return check
}

// valueWithUnknownTokens writes the unknown tokens next to the known dollars. It never shows "$0.00" for a spend
// nobody knows.
func valueWithUnknownTokens(value string, monthCost monitorMonthCost) string {
	unknownText := sharedmappers.UnknownCostText(monthCost.unknownTokens)
	if value == "" || monthCost.knownUSD <= 0 {
		return unknownText
	}
	return value + " + " + unknownText
}

// combinedCostShare adds the share of the dollar budget the known dollars use and the share of the token limit the
// unpriced tokens use (D74). Without a token limit it is 0, and the caller makes the check unknown.
func combinedCostShare(monthCost monitorMonthCost, budgetUSD float64, tokenLimit float64) float64 {
	if tokenLimit <= 0 {
		return 0
	}
	return monthCost.knownUSD/budgetUSD + float64(monthCost.unknownTokens)/tokenLimit
}

// monitorHoursElapsedInMonth is the hours since the start of now's UTC month, at least one hour.
func monitorHoursElapsedInMonth(now time.Time) float64 {
	utcNow := now.UTC()
	monthStart := time.Date(utcNow.Year(), utcNow.Month(), 1, 0, 0, 0, 0, time.UTC)
	return math.Max(utcNow.Sub(monthStart).Hours(), monitorMinimumElapsedHours)
}

// CheckAuth trips when the newest finished run with an auth error code started after the newest succeeded run
// (R10, D06). Runs are dated by StartedAt; equal start times are not "newer".
func CheckAuth(finishedRuns []deploymodels.RunIndexEntry) monitormodels.MonitorCheck {
	check := monitormodels.MonitorCheck{Name: monitormodels.MonitorCheckAuth, Threshold: monitorAuthThreshold, Source: monitorSourceErrorCodes}
	if len(finishedRuns) == 0 {
		check.Status = monitormodels.MonitorStatusUnknown
		check.Message = "no finished runs yet"
		return check
	}
	latestAuthFailure, latestSuccess := monitorLatestAuthFailureAndSuccess(finishedRuns)

	authFailureIsNewer := latestAuthFailure != nil && (latestSuccess == nil || latestAuthFailure.StartedAt.After(latestSuccess.StartedAt))
	if authFailureIsNewer {
		check.Status = monitormodels.MonitorStatusTripped
		check.Value = latestAuthFailure.ErrorCode + " at " + monitorTimeText(latestAuthFailure.StartedAt)
		check.Message = monitorAuthTrippedMessage
		return check
	}
	check.Status = monitormodels.MonitorStatusOK
	if latestSuccess == nil {
		check.Message = "no run failed on credentials"
		return check
	}
	check.Value = "success at " + monitorTimeText(latestSuccess.StartedAt)
	check.Message = "credentials worked at " + monitorTimeText(latestSuccess.StartedAt)
	return check
}

// monitorLatestAuthFailureAndSuccess returns the latest-started failed run with an auth error code and the
// latest-started succeeded run; either is nil when there is none.
func monitorLatestAuthFailureAndSuccess(finishedRuns []deploymodels.RunIndexEntry) (*deploymodels.RunIndexEntry, *deploymodels.RunIndexEntry) {
	var latestAuthFailure *deploymodels.RunIndexEntry
	var latestSuccess *deploymodels.RunIndexEntry
	for index := range finishedRuns {
		run := &finishedRuns[index]
		isAuthFailure := run.Status == deploymodels.RunStatusFailed && IsAuthFailureErrorCode(run.ErrorCode)
		if isAuthFailure && (latestAuthFailure == nil || !run.StartedAt.Before(latestAuthFailure.StartedAt)) {
			latestAuthFailure = run
		}
		if run.Status == deploymodels.RunStatusSucceeded && (latestSuccess == nil || !run.StartedAt.Before(latestSuccess.StartedAt)) {
			latestSuccess = run
		}
	}
	return latestAuthFailure, latestSuccess
}

// BaselinePassRate is pass ÷ (pass + fail) of the L4 criteria of a verify report (R11). It is not ok when there
// is no report, no L4 layer or no decided criterion.
func BaselinePassRate(report *verifymodels.VerifyReport) (float64, bool) {
	if report == nil {
		return 0, false
	}
	layer, found := report.Layers[verifymodels.LayerL4]
	if !found {
		return 0, false
	}
	passed := 0
	decided := 0
	for _, criterion := range layer.Criteria {
		if criterion.Status == sharedmodels.CheckStatusPass {
			passed++
		}
		if criterion.Status == sharedmodels.CheckStatusPass || criterion.Status == sharedmodels.CheckStatusFail {
			decided++
		}
	}
	if decided == 0 {
		return 0, false
	}
	return float64(passed) / float64(decided), true
}

// monitorDriftVerdict is the §4.3 verdict. Samples is a pointer so a missing key can be told from an empty list.
type monitorDriftVerdict struct {
	Samples *[]monitorDriftSampleVerdict `json:"samples"`
}

// monitorDriftSampleVerdict is the judge's answer for one sampled run.
type monitorDriftSampleVerdict struct {
	RunID    string                         `json:"run_id"`
	Criteria []monitorDriftCriterionVerdict `json:"criteria"`
}

// monitorDriftCriterionVerdict is the judge's answer for one criterion of one sampled run.
type monitorDriftCriterionVerdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Note    string `json:"note"`
}

// ScoreDriftVerdict decodes the judge's verdict strictly and counts pass and decided (pass or fail) answers over
// the run and criterion ids that were sent (R13). Unknown ids are ignored; a repeated pair counts once.
func ScoreDriftVerdict(verdictJSON []byte, sentRunIDs []string, sentCriterionIDs []string) (passed int, decided int, err error) {
	verdict, err := monitorDecodeDriftVerdict(verdictJSON)
	if err != nil {
		return 0, 0, err
	}
	sentRuns := monitorStringSet(sentRunIDs)
	sentCriteria := monitorStringSet(sentCriterionIDs)
	scoredPairs := map[string]bool{}
	for _, sample := range *verdict.Samples {
		for _, criterion := range sample.Criteria {
			pairKey := sample.RunID + "\x00" + criterion.ID
			if !sentRuns[sample.RunID] || !sentCriteria[criterion.ID] || scoredPairs[pairKey] {
				continue
			}
			scoredPairs[pairKey] = true
			if criterion.Verdict == monitorDriftVerdictPass {
				passed++
			}
			if criterion.Verdict == monitorDriftVerdictPass || criterion.Verdict == monitorDriftVerdictFail {
				decided++
			}
		}
	}
	return passed, decided, nil
}

// monitorDecodeDriftVerdict reads exactly one verdict object with no unknown key, a samples list, and only
// pass, fail or unknown as verdict values.
func monitorDecodeDriftVerdict(verdictJSON []byte) (monitorDriftVerdict, error) {
	decoder := json.NewDecoder(bytes.NewReader(verdictJSON))
	decoder.DisallowUnknownFields()
	var verdict monitorDriftVerdict
	if err := decoder.Decode(&verdict); err != nil {
		return monitorDriftVerdict{}, verifyerrors.NewErrJudgeVerdictInvalid(monitorDriftJudgeName, err.Error())
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return monitorDriftVerdict{}, verifyerrors.NewErrJudgeVerdictInvalid(monitorDriftJudgeName, monitorDriftTrailingData)
	}
	if verdict.Samples == nil {
		return monitorDriftVerdict{}, verifyerrors.NewErrJudgeVerdictInvalid(monitorDriftJudgeName, MonitorDriftSamplesMissing)
	}
	for _, sample := range *verdict.Samples {
		for _, criterion := range sample.Criteria {
			if !monitorIsDriftVerdictValue(criterion.Verdict) {
				reason := fmt.Sprintf(monitorDriftVerdictOutOfEnum, criterion.Verdict)
				return monitorDriftVerdict{}, verifyerrors.NewErrJudgeVerdictInvalid(monitorDriftJudgeName, reason)
			}
		}
	}
	return verdict, nil
}

// monitorIsDriftVerdictValue reports whether a verdict value is one the schema allows.
func monitorIsDriftVerdictValue(value string) bool {
	return value == monitorDriftVerdictPass || value == monitorDriftVerdictFail || value == monitorDriftVerdictUnknown
}

// CheckJudgeDrift trips when the judged pass rate fell more than AllowedDriftDrop below the baseline (R13).
// Nothing decided is unknown. A judge fallback is named at the end of the message (E24).
func CheckJudgeDrift(baseline float64, passed int, decided int, fellBack bool, thresholds types.MonitorThresholds) monitormodels.MonitorCheck {
	check := monitormodels.MonitorCheck{Name: monitormodels.MonitorCheckJudgeDrift, Threshold: fmt.Sprintf("drop <= %.2f", thresholds.AllowedDriftDrop)}
	if decided == 0 {
		check.Status = monitormodels.MonitorStatusUnknown
		check.Message = monitorWithFallbackNote("the judge decided no criterion of any sample", fellBack)
		return check
	}

	score := float64(passed) / float64(decided)
	drop := baseline - score
	check.Value = fmt.Sprintf("%.2f vs baseline %.2f", score, baseline)
	check.Status = monitormodels.MonitorStatusOK
	check.Message = fmt.Sprintf("judged outputs pass %d of %d criteria", passed, decided)
	if drop > thresholds.AllowedDriftDrop+monitorFloatTolerance {
		check.Status = monitormodels.MonitorStatusTripped
		check.Message = fmt.Sprintf("judged outputs dropped %.2f below the verify baseline", drop)
	}
	check.Message = monitorWithFallbackNote(check.Message, fellBack)
	return check
}

// monitorWithFallbackNote adds " (judge fell back)" when the judge used its fallback model.
func monitorWithFallbackNote(message string, fellBack bool) string {
	if !fellBack {
		return message
	}
	return message + monitorJudgeFellBackSuffix
}

// monitorLastRuns returns the last count runs (all of them when there are fewer).
func monitorLastRuns(runs []deploymodels.RunIndexEntry, count int) []deploymodels.RunIndexEntry {
	if len(runs) <= count {
		return runs
	}
	return runs[len(runs)-count:]
}

// monitorStringSet turns a list into a set for lookups.
func monitorStringSet(values []string) map[string]bool {
	set := map[string]bool{}
	for _, value := range values {
		set[value] = true
	}
	return set
}

// monitorTimeText is a time as RFC 3339 UTC, the way every monitor text shows times.
func monitorTimeText(moment time.Time) string {
	return moment.UTC().Format(time.RFC3339)
}
