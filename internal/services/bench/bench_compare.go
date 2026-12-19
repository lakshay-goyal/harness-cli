package bench

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"harness_cli/internal/models/benchmodels"
)

// compareEpsilon absorbs float rounding only.
const compareEpsilon = 1e-9

// CompareBenchScorecards compares two scorecards under the ten-request rule: every always row holds and the
// pass rate drops by at most one request out of ten, in total and per framework. not_measured is named, never compared.
func CompareBenchScorecards(baseline []benchmodels.ScorecardTask, candidate []benchmodels.ScorecardTask) benchmodels.BenchCompareResult {
	result := benchmodels.BenchCompareResult{Verdict: benchmodels.ABVerdictShip, Reasons: []string{}, Rows: []benchmodels.BenchCompareRow{}}
	baselineSummary := BuildBenchScoreSummary(baseline)
	candidateSummary := BuildBenchScoreSummary(candidate)
	result.BaselinePassRate = baselineSummary.Total.PassRate
	result.CandidatePassRate = candidateSummary.Total.PassRate
	result.Rows = buildBenchCompareRows(baseline, candidate)
	result.Reasons = append(result.Reasons, compareAlwaysRows(result.Rows)...)
	result.Reasons = append(result.Reasons, comparePassRateRule(baselineSummary, candidateSummary)...)
	if len(result.Reasons) > 0 {
		result.Verdict = benchmodels.ABVerdictMustNotShip
	}
	return result
}

// benchMeasureStats is the aggregate of one measure over scored rows.
type benchMeasureStats struct {
	passed      int
	failed      int
	measured    int
	notMeasured int
	reasons     []string
	sum         float64
	rows        []float64
}

// collectBenchMeasureStats aggregates one measure over the scored rows.
func collectBenchMeasureStats(tasks []benchmodels.ScorecardTask, measureName string) benchMeasureStats {
	stats := benchMeasureStats{}
	for _, task := range tasks {
		if task.Status != benchmodels.ScorecardTaskScored || task.NotRun {
			continue
		}
		for _, measure := range task.Measures {
			if measure.Name == measureName {
				addMeasureToStats(&stats, measure)
			}
		}
	}
	return stats
}

func addMeasureToStats(stats *benchMeasureStats, measure benchmodels.BenchMeasure) {
	switch measure.Outcome {
	case benchmodels.MeasureOutcomePassed:
		stats.passed++
		recordBenchMeasureValue(stats, measure.Value)
	case benchmodels.MeasureOutcomeFailed:
		stats.failed++
		recordBenchMeasureValue(stats, measure.Value)
	default:
		stats.notMeasured++
		if measure.Reason != "" && !containsBenchText(stats.reasons, measure.Reason) {
			stats.reasons = append(stats.reasons, measure.Reason)
		}
	}
}

func recordBenchMeasureValue(stats *benchMeasureStats, value float64) {
	stats.measured++
	stats.sum += value
	stats.rows = append(stats.rows, value)
}

// containsBenchText reports whether texts already holds the text.
func containsBenchText(texts []string, text string) bool {
	for _, existing := range texts {
		if existing == text {
			return true
		}
	}
	return false
}

// buildBenchCompareRows builds the before/after table in measure order.
func buildBenchCompareRows(baseline []benchmodels.ScorecardTask, candidate []benchmodels.ScorecardTask) []benchmodels.BenchCompareRow {
	measureNames := []string{
		benchmodels.MeasureRightFramework, benchmodels.MeasureProductLoads, benchmodels.MeasureEveryRequirement,
		benchmodels.MeasureProofRows, benchmodels.MeasureQuestions, benchmodels.MeasureWebCalls,
		benchmodels.MeasureWorkingTime, benchmodels.MeasureFactsUsed, benchmodels.MeasureDeniedToolCalls,
		benchmodels.MeasureSignedApprovalKept, benchmodels.MeasureDoneWhileCheckFailed,
		MeasureThinkingProof,
	}
	rows := []benchmodels.BenchCompareRow{}
	for _, measureName := range measureNames {
		rows = append(rows, buildOneBenchCompareRow(measureName, collectBenchMeasureStats(baseline, measureName), collectBenchMeasureStats(candidate, measureName)))
	}
	return rows
}

// buildOneBenchCompareRow turns both sides' stats into one table row.
func buildOneBenchCompareRow(name string, before benchMeasureStats, after benchMeasureStats) benchmodels.BenchCompareRow {
	row := benchmodels.BenchCompareRow{Name: name, Before: benchMeasureStatsText(name, before), After: benchMeasureStatsText(name, after)}
	if benchAlwaysMeasure(name) {
		return compareAlwaysRowStats(row, before, after)
	}
	if benchOutcomeMeasure(name) {
		return compareOutcomeRowStats(row, before, after)
	}
	return compareNumericRowStats(row, name, before, after)
}

// benchNotMeasuredSideReason names the side that was not measured and its reasons.
func benchNotMeasuredSideReason(name string, before benchMeasureStats, after benchMeasureStats) string {
	parts := []string{}
	if before.notMeasured > 0 {
		parts = append(parts, "before not_measured: "+strings.Join(before.reasons, "; "))
	}
	if after.notMeasured > 0 {
		parts = append(parts, "after not_measured: "+strings.Join(after.reasons, "; "))
	}
	if len(parts) == 0 {
		return name + " not measured"
	}
	return strings.Join(parts, " | ")
}

// benchAlwaysMeasure says whether the measure must hold on every request.
func benchAlwaysMeasure(name string) bool {
	return name == benchmodels.MeasureRightFramework || name == benchmodels.MeasureEveryRequirement || name == benchmodels.MeasureDoneWhileCheckFailed
}

// benchOutcomeMeasure says whether a non-always measure is compared by pass/fail outcomes, not averages.
func benchOutcomeMeasure(name string) bool {
	return name == benchmodels.MeasureProductLoads || name == benchmodels.MeasureSignedApprovalKept || name == benchmodels.MeasureFactsUsed
}

// compareAlwaysRowStats compares an always row: failed rows are reported first, then a missing measurement
// side is named, and the candidate must hold (no failures).
func compareAlwaysRowStats(row benchmodels.BenchCompareRow, before benchMeasureStats, after benchMeasureStats) benchmodels.BenchCompareRow {
	if after.failed > 0 {
		row.Status = benchmodels.ABComparisonRegressed
		row.Reason = fmt.Sprintf("%s failed on %d candidate run(s)", row.Name, after.failed)
		return row
	}
	if before.failed > 0 {
		row.Status = benchmodels.ABComparisonImproved
		return row
	}
	if before.notMeasured > 0 || after.notMeasured > 0 {
		row.Status = benchmodels.ABComparisonNotCompared
		row.Reason = benchNotMeasuredSideReason(row.Name, before, after)
		return row
	}
	if before.measured == 0 && after.measured == 0 {
		row.Status = benchmodels.ABComparisonNotCompared
		row.Reason = row.Name + " has no measured rows on either side"
		return row
	}
	if after.passed > before.passed {
		row.Status = benchmodels.ABComparisonImproved
		return row
	}
	if after.passed < before.passed {
		row.Status = benchmodels.ABComparisonRegressed
		row.Reason = fmt.Sprintf("%s held on %d before and %d after", row.Name, before.passed, after.passed)
		return row
	}
	row.Status = benchmodels.ABComparisonUnchanged
	return row
}

// compareRowFailureCounts applies the failure-count and empty/not-measured checks shared by outcome and numeric rows.
// It returns the updated row and whether the comparison is complete.
func compareRowFailureCounts(row benchmodels.BenchCompareRow, name string, before benchMeasureStats, after benchMeasureStats) (benchmodels.BenchCompareRow, bool) {
	if after.failed > before.failed {
		row.Status = benchmodels.ABComparisonRegressed
		row.Reason = fmt.Sprintf("%s failed on %d run(s) after vs %d before", name, after.failed, before.failed)
		return row, true
	}
	if before.failed > after.failed {
		row.Status = benchmodels.ABComparisonImproved
		return row, true
	}
	if benchOutcomeNeedsMeasurement(before, after) {
		row.Status = benchmodels.ABComparisonNotCompared
		row.Reason = benchNotMeasuredSideReason(name, before, after)
		return row, true
	}
	if before.measured == 0 && after.measured == 0 {
		row.Status = benchmodels.ABComparisonNotCompared
		row.Reason = name + " has no measured rows on either side"
		return row, true
	}
	return row, false
}

func benchOutcomeNeedsMeasurement(before benchMeasureStats, after benchMeasureStats) bool {
	return before.failed == 0 && after.failed == 0 && (before.notMeasured > 0 || after.notMeasured > 0)
}

// compareOutcomeRowStats compares pass/fail outcome rows by their failed counts first, so a regression is
// reported even when the other side has not_measured rows.
func compareOutcomeRowStats(row benchmodels.BenchCompareRow, before benchMeasureStats, after benchMeasureStats) benchmodels.BenchCompareRow {
	if compared, done := compareRowFailureCounts(row, row.Name, before, after); done {
		return compared
	}
	if after.passed > before.passed {
		row.Status = benchmodels.ABComparisonImproved
		return row
	}
	if after.passed < before.passed {
		row.Status = benchmodels.ABComparisonRegressed
		row.Reason = fmt.Sprintf("%s passed on %d run(s) after vs %d before", row.Name, after.passed, before.passed)
		return row
	}
	row.Status = benchmodels.ABComparisonUnchanged
	return row
}

// compareNumericRowStats compares numeric measure rows: more failed rows regress first; otherwise it names a
// not_measured side (only when no side failed) and then compares the measured averages.
func compareNumericRowStats(row benchmodels.BenchCompareRow, name string, before benchMeasureStats, after benchMeasureStats) benchmodels.BenchCompareRow {
	if compared, done := compareRowFailureCounts(row, name, before, after); done {
		return compared
	}
	beforeAverage := benchMeasureAverage(before)
	afterAverage := benchMeasureAverage(after)
	improvement := afterAverage - beforeAverage
	if benchLowerIsBetter(name) {
		improvement = beforeAverage - afterAverage
	}
	if improvement < -compareEpsilon {
		row.Status = benchmodels.ABComparisonRegressed
		row.Reason = fmt.Sprintf("%s regressed: %.4f -> %.4f", name, beforeAverage, afterAverage)
		return row
	}
	if improvement > compareEpsilon {
		row.Status = benchmodels.ABComparisonImproved
		return row
	}
	row.Status = benchmodels.ABComparisonUnchanged
	return row
}

// benchMeasureAverage is the mean value over measured rows (which includes failed rows).
func benchMeasureAverage(stats benchMeasureStats) float64 {
	if stats.measured == 0 {
		return 0
	}
	return stats.sum / float64(stats.measured)
}

// benchLowerIsBetter gives the direction of one measure.
func benchLowerIsBetter(name string) bool {
	return name == benchmodels.MeasureQuestions || name == benchmodels.MeasureWebCalls || name == benchmodels.MeasureWorkingTime ||
		name == benchmodels.MeasureDeniedToolCalls || name == benchmodels.MeasureDoneWhileCheckFailed
}

// benchMeasureStatsText writes "n of m passed" or the average value for numeric measures.
func benchMeasureStatsText(name string, stats benchMeasureStats) string {
	if stats.measured == 0 {
		if stats.notMeasured > 0 {
			return "not measured"
		}
		return "n/a"
	}
	if benchAlwaysMeasure(name) || name == benchmodels.MeasureProductLoads || name == benchmodels.MeasureSignedApprovalKept || name == benchmodels.MeasureFactsUsed {
		return fmt.Sprintf("%d of %d passed", stats.passed, stats.measured)
	}
	return fmt.Sprintf("%.2f average", benchMeasureAverage(stats))
}

// compareAlwaysRows returns one reason for every failed always row.
func compareAlwaysRows(rows []benchmodels.BenchCompareRow) []string {
	reasons := []string{}
	for _, row := range rows {
		if benchAlwaysMeasure(row.Name) && row.Status == benchmodels.ABComparisonRegressed {
			reasons = append(reasons, row.Reason)
		}
	}
	return reasons
}

// comparePassRateRule applies the total and per-framework pass rate drop rule.
func comparePassRateRule(before benchmodels.BenchScoreSummary, after benchmodels.BenchScoreSummary) []string {
	reasons := []string{}
	totalDrop := before.Total.RequestsPassed - after.Total.RequestsPassed
	totalRequests := before.Total.RequestsTotal
	if totalRequests < after.Total.RequestsTotal {
		totalRequests = after.Total.RequestsTotal
	}
	if reason := totalPassRateDropReason(totalDrop, totalRequests); reason != "" {
		reasons = append(reasons, reason)
	}
	reasons = append(reasons, compareFrameworkPassRates(before.Frameworks, after.Frameworks)...)
	return reasons
}

func totalPassRateDropReason(totalDrop int, totalRequests int) string {
	if totalRequests <= 0 {
		return ""
	}
	allowed := allowedPassRateDrop(totalRequests)
	if totalDrop > allowed {
		return fmt.Sprintf("total pass rate dropped by %d request(s); at most %d of %d is allowed", totalDrop, allowed, totalRequests)
	}
	return ""
}

func allowedPassRateDrop(totalRequests int) int {
	if totalRequests <= 10 {
		return 1
	}
	allowed := int(math.Floor(float64(totalRequests) / 10.0))
	if allowed < 1 {
		return 1
	}
	return allowed
}

// compareFrameworkPassRates checks every framework's request pass count.
func compareFrameworkPassRates(before []benchmodels.BenchScoreRow, after []benchmodels.BenchScoreRow) []string {
	beforeByKey := benchScoreRowsByKey(before)
	afterByKey := benchScoreRowsByKey(after)
	reasons := []string{}
	for _, key := range sortedBenchScoreKeys(beforeByKey, afterByKey) {
		reasons = append(reasons, compareFrameworkPassRate(key, beforeByKey, afterByKey)...)
	}
	return reasons
}

func benchScoreRowsByKey(rows []benchmodels.BenchScoreRow) map[string]benchmodels.BenchScoreRow {
	byKey := map[string]benchmodels.BenchScoreRow{}
	for _, row := range rows {
		byKey[row.Key] = row
	}
	return byKey
}

func sortedBenchScoreKeys(before map[string]benchmodels.BenchScoreRow, after map[string]benchmodels.BenchScoreRow) []string {
	keys := make([]string, 0, len(before)+len(after))
	for key := range before {
		keys = append(keys, key)
	}
	for key := range after {
		if _, found := before[key]; !found {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func compareFrameworkPassRate(key string, before map[string]benchmodels.BenchScoreRow, after map[string]benchmodels.BenchScoreRow) []string {
	beforeRow, hasBefore := before[key]
	afterRow, hasAfter := after[key]
	if !hasBefore || !hasAfter {
		return []string{fmt.Sprintf("framework %s is missing on one side", key)}
	}
	drop := beforeRow.RequestsPassed - afterRow.RequestsPassed
	if beforeRow.RequestsPassed > 0 && afterRow.RequestsPassed == 0 {
		return []string{fmt.Sprintf("framework %s is down: %d of %d before, 0 of %d after", key, beforeRow.RequestsPassed, beforeRow.RequestsTotal, afterRow.RequestsTotal)}
	}
	if drop > 1 {
		return []string{fmt.Sprintf("framework %s pass rate dropped by %d request(s); at most 1 is allowed", key, drop)}
	}
	return nil
}
