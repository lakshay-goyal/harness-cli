package deploy

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/design"
)

// promotionRateMetricPrefix starts every consistency metric name: consistency_k3, consistency_k5 …
const promotionRateMetricPrefix = "consistency_k"

// promotionFractionMetricName is the one compared metric written as a fraction "a/b" (0 <= a <= b, b > 0).
const promotionFractionMetricName = "tests"

// The metric texts that mean "nothing was measured", and how values are read.
const (
	promotionMetricNotApplicable = "n/a"
	promotionMetricEmptyFraction = "0/0"
	promotionFractionSeparator   = "/"
	promotionFractionPartCount   = 2
	promotionRateBitSize         = 64
	promotionNumberBase          = 10
)

// CanPromote decides whether a candidate may replace the live version (PRD §8.2). Pure: no I/O, no clock.
// live is nil when nothing is live yet; then only the candidate and evidence rules run.
// Every failing rule adds one reason, in the order of spec §4.5, so the caller can show them all.
func CanPromote(candidate deploymodels.PromotionCandidate, live *verifymodels.VerifyReport) deploymodels.PromotionDecision {
	reasons := []deploymodels.PromotionReason{}

	// Rules 1–6: the candidate's report, and how it compares with the live report.
	reasons = append(reasons, promotionReportReasons(candidate.Report, live)...)

	// Rules 7–8: the regression tests.
	reasons = append(reasons, promotionRegressionReasons(candidate.Evidence)...)

	// Rules 9–11: the canary runs and the monitors.
	reasons = append(reasons, promotionCanaryReasons(candidate.Evidence)...)

	return deploymodels.PromotionDecision{Allowed: len(reasons) == 0, Reasons: reasons}
}

// isPromotionRateMetric reports whether a metric is a rate in [0, 1] that the rule compares:
// schema_valid, rubric_pass, downstream_fit, held_out_rubric_pass, allowlist_ok, step_cap_ok,
// no_repeated_calls, outcome_pass, useful_steps, and every name starting with "consistency_k".
// Counts and costs (cases, tool_calls, judge_cost_usd …) are not quality and are never compared (D10).
func isPromotionRateMetric(metricName string) bool {
	switch metricName {
	case "schema_valid", "rubric_pass", "downstream_fit", "held_out_rubric_pass",
		"allowlist_ok", "step_cap_ok", "no_repeated_calls", "outcome_pass", "useful_steps":
		return true
	default:
		return strings.HasPrefix(metricName, promotionRateMetricPrefix)
	}
}

// promotionReportReasons runs rules 1–6. A missing report skips the verdict, metric and criterion rules.
func promotionReportReasons(candidateReport *verifymodels.VerifyReport, liveReport *verifymodels.VerifyReport) []deploymodels.PromotionReason {
	if candidateReport == nil {
		return []deploymodels.PromotionReason{{Rule: deploymodels.PromotionRuleCandidateReportMissing, Detail: "the candidate has no verify report"}}
	}
	reasons := []deploymodels.PromotionReason{}
	if candidateReport.Verdict != verifymodels.VerdictPass && candidateReport.Verdict != verifymodels.VerdictPassWithWarnings {
		reasons = append(reasons, deploymodels.PromotionReason{Rule: deploymodels.PromotionRuleCandidateNotVerified, Detail: "verdict " + candidateReport.Verdict})
	}
	if liveReport == nil {
		return reasons
	}
	reasons = append(reasons, promotionMetricReasons(candidateReport, liveReport)...)
	reasons = append(reasons, promotionCriterionReasons(candidateReport, liveReport)...)
	return reasons
}

// promotionMetricReasons runs rules 3–5 for every L1 node in both reports, in node id order.
// A node only one report has is not compared (D11).
func promotionMetricReasons(candidateReport *verifymodels.VerifyReport, liveReport *verifymodels.VerifyReport) []deploymodels.PromotionReason {
	candidateNodes := promotionNodesByID(candidateReport.Layers[verifymodels.LayerL1].Nodes)
	liveNodes := promotionNodesByID(liveReport.Layers[verifymodels.LayerL1].Nodes)

	reasons := []deploymodels.PromotionReason{}
	for _, nodeID := range promotionSortedKeys(liveNodes) {
		candidateNode, found := candidateNodes[nodeID]
		if !found {
			continue
		}
		reasons = append(reasons, promotionNodeMetricReasons(nodeID, liveNodes[nodeID].Metrics, candidateNode.Metrics)...)
	}
	return reasons
}

// promotionNodeMetricReasons compares every quality metric of one live node with the candidate, in name order.
func promotionNodeMetricReasons(nodeID string, liveMetrics map[string]string, candidateMetrics map[string]string) []deploymodels.PromotionReason {
	metricNames := []string{}
	for metricName := range liveMetrics {
		if isPromotionRateMetric(metricName) || metricName == promotionFractionMetricName {
			metricNames = append(metricNames, metricName)
		}
	}
	sort.Strings(metricNames)

	reasons := []deploymodels.PromotionReason{}
	for _, metricName := range metricNames {
		candidateValue, candidateHasValue := candidateMetrics[metricName]
		reason, failed := promotionCompareMetric(nodeID, metricName, liveMetrics[metricName], candidateValue, candidateHasValue)
		if failed {
			reasons = append(reasons, reason)
		}
	}
	return reasons
}

// promotionCompareMetric applies rules 3–5 to one metric. It returns the failing reason, or false when it passes.
func promotionCompareMetric(nodeID string, metricName string, liveValue string, candidateValue string, candidateHasValue bool) (deploymodels.PromotionReason, bool) {
	reason := deploymodels.PromotionReason{NodeID: nodeID, Metric: metricName}
	if isPromotionEmptyMetric(liveValue) {
		return reason, false
	}
	if !candidateHasValue || isPromotionEmptyMetric(candidateValue) {
		reason.Rule = deploymodels.PromotionRuleMetricMissing
		reason.Detail = fmt.Sprintf("candidate has no value, live %s", liveValue)
		return reason, true
	}
	comparison, isComparable := promotionCompareValues(metricName, candidateValue, liveValue)
	if !isComparable {
		reason.Rule = deploymodels.PromotionRuleMetricNotComparable
		reason.Detail = fmt.Sprintf("candidate %s, live %s", candidateValue, liveValue)
		return reason, true
	}
	if comparison < 0 {
		reason.Rule = deploymodels.PromotionRuleMetricRegressed
		reason.Detail = fmt.Sprintf("candidate %s < live %s", candidateValue, liveValue)
		return reason, true
	}
	return reason, false
}

// isPromotionEmptyMetric reports whether a metric value means nothing was measured.
func isPromotionEmptyMetric(value string) bool {
	return value == promotionMetricNotApplicable || value == promotionMetricEmptyFraction
}

// promotionCompareValues compares the candidate with the live value in the metric's form: -1 when the
// candidate is lower, 0 when equal, 1 when higher. It returns false when either value does not parse.
func promotionCompareValues(metricName string, candidateValue string, liveValue string) (int, bool) {
	if metricName == promotionFractionMetricName {
		return promotionCompareFractions(candidateValue, liveValue)
	}
	return promotionCompareRates(candidateValue, liveValue)
}

// promotionCompareRates compares two rates in [0, 1].
func promotionCompareRates(candidateValue string, liveValue string) (int, bool) {
	candidateRate, candidateIsRate := promotionParseRate(candidateValue)
	liveRate, liveIsRate := promotionParseRate(liveValue)
	if !candidateIsRate || !liveIsRate {
		return 0, false
	}
	if candidateRate < liveRate {
		return -1, true
	}
	if candidateRate > liveRate {
		return 1, true
	}
	return 0, true
}

// promotionParseRate reads a finite number between 0 and 1.
func promotionParseRate(value string) (float64, bool) {
	rate, err := strconv.ParseFloat(value, promotionRateBitSize)
	if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, false
	}
	if rate < 0 || rate > 1 {
		return 0, false
	}
	return rate, true
}

// promotionCompareFractions compares two fractions exactly by cross-multiplication (D12).
// Big integers are used so even huge counts never overflow.
func promotionCompareFractions(candidateValue string, liveValue string) (int, bool) {
	candidateNumerator, candidateDenominator, candidateIsFraction := promotionParseFraction(candidateValue)
	liveNumerator, liveDenominator, liveIsFraction := promotionParseFraction(liveValue)
	if !candidateIsFraction || !liveIsFraction {
		return 0, false
	}
	candidateSide := new(big.Int).Mul(candidateNumerator, liveDenominator)
	liveSide := new(big.Int).Mul(liveNumerator, candidateDenominator)
	return candidateSide.Cmp(liveSide), true
}

// promotionParseFraction reads "a/b" with two non-negative integers, a <= b and b > 0.
func promotionParseFraction(value string) (*big.Int, *big.Int, bool) {
	parts := strings.Split(value, promotionFractionSeparator)
	if len(parts) != promotionFractionPartCount || !design.IsDigitsOnly(parts[0]) || !design.IsDigitsOnly(parts[1]) {
		return nil, nil, false
	}
	numerator, numeratorParsed := new(big.Int).SetString(parts[0], promotionNumberBase)
	denominator, denominatorParsed := new(big.Int).SetString(parts[1], promotionNumberBase)
	if !numeratorParsed || !denominatorParsed {
		return nil, nil, false
	}
	if denominator.Sign() == 0 || numerator.Cmp(denominator) > 0 {
		return nil, nil, false
	}
	return numerator, denominator, true
}

// promotionCriterionReasons runs rule 6: every L4 criterion that passed live must still pass, in id order.
// The status match is exact, and a missing candidate criterion counts as not passing.
func promotionCriterionReasons(candidateReport *verifymodels.VerifyReport, liveReport *verifymodels.VerifyReport) []deploymodels.PromotionReason {
	candidateStatuses := map[string]sharedmodels.CheckStatus{}
	for _, criterion := range candidateReport.Layers[verifymodels.LayerL4].Criteria {
		candidateStatuses[criterion.ID] = criterion.Status
	}
	liveStatuses := map[string]sharedmodels.CheckStatus{}
	for _, criterion := range liveReport.Layers[verifymodels.LayerL4].Criteria {
		liveStatuses[criterion.ID] = criterion.Status
	}

	reasons := []deploymodels.PromotionReason{}
	for _, criterionID := range promotionSortedStatusKeys(liveStatuses) {
		if liveStatuses[criterionID] != sharedmodels.CheckStatusPass {
			continue
		}
		candidateStatus, found := candidateStatuses[criterionID]
		if found && candidateStatus == sharedmodels.CheckStatusPass {
			continue
		}
		detail := fmt.Sprintf("candidate %s, live pass", candidateStatus)
		if !found {
			detail = "candidate has no result, live pass"
		}
		reasons = append(reasons, deploymodels.PromotionReason{Rule: deploymodels.PromotionRuleCriterionRegressed, Metric: criterionID, Detail: detail})
	}
	return reasons
}

// promotionRegressionReasons runs rules 7–8. Invalid counts skip rule 8.
func promotionRegressionReasons(evidence deploymodels.PromotionEvidence) []deploymodels.PromotionReason {
	run := evidence.RegressionTestsRun
	passed := evidence.RegressionTestsPassed
	if run < 0 || passed < 0 || passed > run {
		return []deploymodels.PromotionReason{{Rule: deploymodels.PromotionRuleRegressionEvidenceInvalid, Detail: fmt.Sprintf("passed %d of %d", passed, run)}}
	}
	if passed < run {
		return []deploymodels.PromotionReason{{Rule: deploymodels.PromotionRuleRegressionTestsFailed, Detail: fmt.Sprintf("passed %d of %d", passed, run)}}
	}
	return []deploymodels.PromotionReason{}
}

// promotionCanaryReasons runs rules 9–11. Fewer than one required run skips rule 11 (D13).
func promotionCanaryReasons(evidence deploymodels.PromotionEvidence) []deploymodels.PromotionReason {
	reasons := []deploymodels.PromotionReason{}
	canaryConfigured := evidence.CanaryRunsRequired >= 1
	if !canaryConfigured {
		reasons = append(reasons, deploymodels.PromotionReason{Rule: deploymodels.PromotionRuleCanaryNotConfigured, Detail: fmt.Sprintf("%d canary runs required", evidence.CanaryRunsRequired)})
	}
	if evidence.MonitorTripped {
		reasons = append(reasons, deploymodels.PromotionReason{Rule: deploymodels.PromotionRuleCanaryMonitorTripped, Detail: "a monitor tripped during the canary"})
	}
	if canaryConfigured && evidence.CanaryRunsSucceeded < evidence.CanaryRunsRequired {
		reasons = append(reasons, deploymodels.PromotionReason{Rule: deploymodels.PromotionRuleCanaryIncomplete,
			Detail: fmt.Sprintf("%d of %d canary runs succeeded", evidence.CanaryRunsSucceeded, evidence.CanaryRunsRequired)})
	}
	return reasons
}

// promotionNodesByID puts L1 node results in a map by node id.
func promotionNodesByID(nodes []verifymodels.NodeResult) map[string]verifymodels.NodeResult {
	nodesByID := map[string]verifymodels.NodeResult{}
	for _, node := range nodes {
		nodesByID[node.ID] = node
	}
	return nodesByID
}

// promotionSortedKeys lists the node ids of a map in sorted order.
func promotionSortedKeys(nodesByID map[string]verifymodels.NodeResult) []string {
	nodeIDs := []string{}
	for nodeID := range nodesByID {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Strings(nodeIDs)
	return nodeIDs
}

// promotionSortedStatusKeys lists the criterion ids of a map in sorted order.
func promotionSortedStatusKeys(statusesByID map[string]sharedmodels.CheckStatus) []string {
	criterionIDs := []string{}
	for criterionID := range statusesByID {
		criterionIDs = append(criterionIDs, criterionID)
	}
	sort.Strings(criterionIDs)
	return criterionIDs
}
