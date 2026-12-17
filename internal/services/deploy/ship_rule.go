package deploy

import (
	"fmt"
	"math"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/types"
)

// shipRuleFloatEpsilon absorbs float rounding only; it is not a tolerance.
const shipRuleFloatEpsilon = 1e-9

// HeadlineMetrics lists the 14 compared metrics of one S66 headline in ship-rule table order
// (a rate with a nil Value is unavailable). tasks_scored is not compared: both arms score the same tasks.
func HeadlineMetrics(headline benchmodels.ScorecardHeadline) []types.ShipRuleMetric {
	return []types.ShipRuleMetric{
		shipRuleRateMetric("false_pass_rate", benchmodels.MetricDirectionLowerIsBetter, headline.FalsePassRate),
		shipRuleRateMetric("hidden_requirement_recall", benchmodels.MetricDirectionHigherIsBetter, headline.HiddenRequirementRecall),
		shipRuleRateMetric("question_efficiency", benchmodels.MetricDirectionHigherIsBetter, headline.QuestionEfficiency),
		shipRuleRateMetric("gap_recall", benchmodels.MetricDirectionHigherIsBetter, headline.GapRecall),
		shipRuleRateMetric("gap_precision", benchmodels.MetricDirectionHigherIsBetter, headline.GapPrecision),
		shipRuleRateMetric("citation_support_rate", benchmodels.MetricDirectionHigherIsBetter, headline.CitationSupportRate),
		shipRuleRateMetric("spec_validity_rate", benchmodels.MetricDirectionHigherIsBetter, headline.SpecValidityRate),
		shipRuleRateMetric("verified_rate", benchmodels.MetricDirectionHigherIsBetter, headline.VerifiedRate),
		shipRuleRateMetric("oracle_success_rate", benchmodels.MetricDirectionHigherIsBetter, headline.OracleSuccessRate),
		shipRuleRateMetric("latency_target_met_rate", benchmodels.MetricDirectionHigherIsBetter, headline.LatencyTargetMetRate),
		shipRuleCostMetric("total_cost_usd", headline.TotalCostUSD, headline),
		shipRuleCostMetric("mean_cost_usd", headline.MeanCostUSD, headline),
		shipRuleNumberMetric("mean_wall_minutes", headline.MeanWallMinutes),
		shipRuleNumberMetric("max_wall_minutes", headline.MaxWallMinutes),
	}
}

// EvaluateShipRule compares two headlines metric by metric (no I/O, no clock).
// The candidate ships only when no metric regressed.
func EvaluateShipRule(baseline benchmodels.ScorecardHeadline, candidate benchmodels.ScorecardHeadline) types.ShipRuleOutcome {
	baselineMetrics := HeadlineMetrics(baseline)
	candidateMetrics := HeadlineMetrics(candidate)

	outcome := types.ShipRuleOutcome{Verdict: benchmodels.ABVerdictShip, Reasons: []string{}, Comparisons: []benchmodels.ABMetricComparison{}}
	for metricIndex := range baselineMetrics {
		comparison := compareShipRuleMetric(baselineMetrics[metricIndex], candidateMetrics[metricIndex])
		outcome.Comparisons = append(outcome.Comparisons, comparison)
		if comparison.Status == benchmodels.ABComparisonRegressed {
			outcome.Verdict = benchmodels.ABVerdictMustNotShip
			outcome.Reasons = append(outcome.Reasons, comparison.Reason)
		}
	}
	return outcome
}

// shipRuleRateMetric turns an S66 rate into a metric; a nil Value means "no denominator", so unavailable.
func shipRuleRateMetric(name string, direction string, rate benchmodels.ScorecardRate) types.ShipRuleMetric {
	if rate.Value == nil {
		return types.ShipRuleMetric{Name: name, Direction: direction, Available: false}
	}
	return types.ShipRuleMetric{Name: name, Direction: direction, Available: true, Value: *rate.Value}
}

// shipRuleNumberMetric turns a plain S66 number (wall time, a fully known cost) into a lower-is-better metric; it is always available.
func shipRuleNumberMetric(name string, value float64) types.ShipRuleMetric {
	return types.ShipRuleMetric{Name: name, Direction: benchmodels.MetricDirectionLowerIsBetter, Available: true, Value: value}
}

// shipRuleCostMetric is a lower-is-better cost. It is unavailable when part of the spend has no known price or was
// recorded by an older Forge: the known part alone would look cheaper than the run was.
func shipRuleCostMetric(name string, value float64, headline benchmodels.ScorecardHeadline) types.ShipRuleMetric {
	metric := shipRuleNumberMetric(name, value)
	metric.Available = headline.UnknownCostTokens == 0 && !headline.HasUnknownCost && headline.LegacyCostUSD == 0
	return metric
}

// compareShipRuleMetric applies the case table to one metric; the first matching case wins.
func compareShipRuleMetric(baseline types.ShipRuleMetric, candidate types.ShipRuleMetric) benchmodels.ABMetricComparison {
	comparison := newShipRuleComparison(baseline, candidate)

	if isShipRuleNonNumber(baseline) {
		return markShipRuleRegressed(comparison, fmt.Sprintf("%s baseline value is not a number", baseline.Name))
	}
	if isShipRuleNonNumber(candidate) {
		return markShipRuleRegressed(comparison, fmt.Sprintf("%s candidate value is not a number", baseline.Name))
	}
	if !baseline.Available {
		comparison.Status = benchmodels.ABComparisonNotCompared
		comparison.Reason = fmt.Sprintf("%s has no baseline value", baseline.Name)
		return comparison
	}
	if !candidate.Available {
		return markShipRuleRegressed(comparison, fmt.Sprintf("%s has no candidate value", baseline.Name))
	}

	improvement := shipRuleImprovement(baseline.Direction, baseline.Value, candidate.Value)
	if improvement < -shipRuleFloatEpsilon {
		reason := fmt.Sprintf("%s regressed: %.4f -> %.4f", baseline.Name, baseline.Value, candidate.Value)
		return markShipRuleRegressed(comparison, reason)
	}
	if improvement > shipRuleFloatEpsilon {
		comparison.Status = benchmodels.ABComparisonImproved
		return comparison
	}
	comparison.Status = benchmodels.ABComparisonUnchanged
	return comparison
}

// newShipRuleComparison fills the name, direction and values; a NaN or infinite value is kept
// unavailable and 0, so encoding/json never fails on it.
func newShipRuleComparison(baseline types.ShipRuleMetric, candidate types.ShipRuleMetric) benchmodels.ABMetricComparison {
	comparison := benchmodels.ABMetricComparison{Name: baseline.Name, Direction: baseline.Direction}
	if baseline.Available && !isShipRuleNonNumber(baseline) {
		comparison.BaselineAvailable = true
		comparison.BaselineValue = baseline.Value
	}
	if candidate.Available && !isShipRuleNonNumber(candidate) {
		comparison.CandidateAvailable = true
		comparison.CandidateValue = candidate.Value
	}
	return comparison
}

// isShipRuleNonNumber reports whether an available value is NaN or infinite.
func isShipRuleNonNumber(metric types.ShipRuleMetric) bool {
	return metric.Available && (math.IsNaN(metric.Value) || math.IsInf(metric.Value, 0))
}

// markShipRuleRegressed sets the regressed status and its reason.
func markShipRuleRegressed(comparison benchmodels.ABMetricComparison, reason string) benchmodels.ABMetricComparison {
	comparison.Status = benchmodels.ABComparisonRegressed
	comparison.Reason = reason
	return comparison
}

// shipRuleImprovement is how much better the candidate is: positive = better, negative = worse.
func shipRuleImprovement(direction string, baselineValue float64, candidateValue float64) float64 {
	if direction == benchmodels.MetricDirectionLowerIsBetter {
		return baselineValue - candidateValue
	}
	return candidateValue - baselineValue
}
