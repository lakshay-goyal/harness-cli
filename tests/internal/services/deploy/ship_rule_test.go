package deploy_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/models/benchmodels"
)

// shipRuleTestMetricNames are the §4.5 metrics in table order.
var shipRuleTestMetricNames = []string{
	"false_pass_rate", "hidden_requirement_recall", "question_efficiency", "gap_recall", "gap_precision",
	"citation_support_rate", "spec_validity_rate", "verified_rate", "oracle_success_rate", "latency_target_met_rate",
	"total_cost_usd", "mean_cost_usd", "mean_wall_minutes", "max_wall_minutes",
}

// shipRuleTestDirections are the §4.5 directions in table order.
var shipRuleTestDirections = []string{
	benchmodels.MetricDirectionLowerIsBetter, benchmodels.MetricDirectionHigherIsBetter, benchmodels.MetricDirectionHigherIsBetter,
	benchmodels.MetricDirectionHigherIsBetter, benchmodels.MetricDirectionHigherIsBetter, benchmodels.MetricDirectionHigherIsBetter,
	benchmodels.MetricDirectionHigherIsBetter, benchmodels.MetricDirectionHigherIsBetter, benchmodels.MetricDirectionHigherIsBetter,
	benchmodels.MetricDirectionHigherIsBetter, benchmodels.MetricDirectionLowerIsBetter, benchmodels.MetricDirectionLowerIsBetter,
	benchmodels.MetricDirectionLowerIsBetter, benchmodels.MetricDirectionLowerIsBetter,
}

// shipRuleTestValue returns a rate whose Value is exactly value (Numerator and Denominator only for show).
func shipRuleTestValue(value float64) benchmodels.ScorecardRate {
	return benchmodels.ScorecardRate{Numerator: 1, Denominator: 2, Value: &value}
}

// shipRuleTestUnavailable returns a rate with no denominator, so its Value is nil.
func shipRuleTestUnavailable() benchmodels.ScorecardRate {
	return benchmodels.ScorecardRate{}
}

// shipRuleTestHeadline returns a headline with every metric available and distinct values.
func shipRuleTestHeadline() benchmodels.ScorecardHeadline {
	return benchmodels.ScorecardHeadline{
		TasksScored:             2,
		FalsePassRate:           shipRuleTestValue(0),
		HiddenRequirementRecall: shipRuleTestValue(0.5),
		QuestionEfficiency:      shipRuleTestValue(0.25),
		GapRecall:               shipRuleTestValue(0.75),
		GapPrecision:            shipRuleTestValue(0.6),
		CitationSupportRate:     shipRuleTestValue(0.9),
		SpecValidityRate:        shipRuleTestValue(0.8),
		VerifiedRate:            shipRuleTestValue(0.5),
		OracleSuccessRate:       shipRuleTestValue(0.5),
		LatencyTargetMetRate:    shipRuleTestValue(1),
		TotalCostUSD:            0.60,
		MeanCostUSD:             0.30,
		MeanWallMinutes:         10,
		MaxWallMinutes:          12,
	}
}

// shipRuleTestFindComparison returns the comparison with the given name or fails the test.
func shipRuleTestFindComparison(t *testing.T, outcome types.ShipRuleOutcome, name string) benchmodels.ABMetricComparison {
	t.Helper()
	for _, comparison := range outcome.Comparisons {
		if comparison.Name == name {
			return comparison
		}
	}
	t.Fatalf("expected a comparison named %q, got %+v", name, outcome.Comparisons)
	return benchmodels.ABMetricComparison{}
}

// shipRuleTestCase is one ship-rule scenario: how to change the two headlines and what to expect.
type shipRuleTestCase struct {
	name            string
	changeBaseline  func(headline *benchmodels.ScorecardHeadline)
	changeCandidate func(headline *benchmodels.ScorecardHeadline)
	metric          string
	expectedStatus  string
	expectedReason  string // "" = not checked
	expectedVerdict string
}

// shipRuleTestNoChange leaves a headline as it is.
func shipRuleTestNoChange(headline *benchmodels.ScorecardHeadline) {}

// shipRuleTestRun evaluates one case and checks the metric's status, reason and the verdict.
func shipRuleTestRun(t *testing.T, testCase shipRuleTestCase) types.ShipRuleOutcome {
	t.Helper()
	baseline := shipRuleTestHeadline()
	candidate := shipRuleTestHeadline()
	testCase.changeBaseline(&baseline)
	testCase.changeCandidate(&candidate)

	outcome := deploy.EvaluateShipRule(baseline, candidate)

	comparison := shipRuleTestFindComparison(t, outcome, testCase.metric)
	if comparison.Status != testCase.expectedStatus {
		t.Errorf("%s: expected status %q, got %q (reason %q)", testCase.metric, testCase.expectedStatus, comparison.Status, comparison.Reason)
	}
	if testCase.expectedReason != "" && comparison.Reason != testCase.expectedReason {
		t.Errorf("%s: expected reason %q, got %q", testCase.metric, testCase.expectedReason, comparison.Reason)
	}
	if outcome.Verdict != testCase.expectedVerdict {
		t.Errorf("expected verdict %q, got %q (reasons %v)", testCase.expectedVerdict, outcome.Verdict, outcome.Reasons)
	}
	return outcome
}

// T05 (R10, E20, E21, N45): each metric is compared by its direction with zero tolerance beyond 1e-9.
func TestEvaluateShipRuleComparesByDirection(t *testing.T) {
	testCases := []shipRuleTestCase{
		{"higher verified rate improves", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.VerifiedRate = shipRuleTestValue(1) },
			"verified_rate", benchmodels.ABComparisonImproved, "", benchmodels.ABVerdictShip},
		{"lower verified rate regresses", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.VerifiedRate = shipRuleTestValue(0) },
			"verified_rate", benchmodels.ABComparisonRegressed, "verified_rate regressed: 0.5000 -> 0.0000", benchmodels.ABVerdictMustNotShip},
		{"higher mean cost regresses (E21)", func(headline *benchmodels.ScorecardHeadline) { headline.MeanCostUSD = 0.30 }, func(headline *benchmodels.ScorecardHeadline) { headline.MeanCostUSD = 0.31 },
			"mean_cost_usd", benchmodels.ABComparisonRegressed, "mean_cost_usd regressed: 0.3000 -> 0.3100", benchmodels.ABVerdictMustNotShip},
		{"lower mean cost improves", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.MeanCostUSD = 0.20 },
			"mean_cost_usd", benchmodels.ABComparisonImproved, "", benchmodels.ABVerdictShip},
		{"longer max wall time regresses", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.MaxWallMinutes = 12.5 },
			"max_wall_minutes", benchmodels.ABComparisonRegressed, "max_wall_minutes regressed: 12.0000 -> 12.5000", benchmodels.ABVerdictMustNotShip},
		{"a 1e-12 difference is unchanged (E20)", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.VerifiedRate = shipRuleTestValue(0.5 - 1e-12) },
			"verified_rate", benchmodels.ABComparisonUnchanged, "", benchmodels.ABVerdictShip},
		{"a difference of exactly 1e-9 is unchanged", func(headline *benchmodels.ScorecardHeadline) { headline.TotalCostUSD = 0 }, func(headline *benchmodels.ScorecardHeadline) { headline.TotalCostUSD = 1e-9 },
			"total_cost_usd", benchmodels.ABComparisonUnchanged, "", benchmodels.ABVerdictShip},
		{"a difference of 3e-9 is a regression", func(headline *benchmodels.ScorecardHeadline) { headline.TotalCostUSD = 0 }, func(headline *benchmodels.ScorecardHeadline) { headline.TotalCostUSD = 3e-9 },
			"total_cost_usd", benchmodels.ABComparisonRegressed, "", benchmodels.ABVerdictMustNotShip},
		{"equal values are unchanged", shipRuleTestNoChange, shipRuleTestNoChange,
			"gap_recall", benchmodels.ABComparisonUnchanged, "", benchmodels.ABVerdictShip},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			shipRuleTestRun(t, testCase)
		})
	}
}

// T06 (R11, E18, E19): the candidate's false-pass rate may not be above the baseline's or missing when the
// baseline has one; missing in both arms it is not compared and the other metrics decide.
func TestEvaluateShipRuleHoldsFalsePassAtOrBelowBaseline(t *testing.T) {
	testCases := []shipRuleTestCase{
		{"higher false-pass rate regresses", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.FalsePassRate = shipRuleTestValue(0.5) },
			"false_pass_rate", benchmodels.ABComparisonRegressed, "false_pass_rate regressed: 0.0000 -> 0.5000", benchmodels.ABVerdictMustNotShip},
		{"lower false-pass rate improves", func(headline *benchmodels.ScorecardHeadline) { headline.FalsePassRate = shipRuleTestValue(0.5) }, shipRuleTestNoChange,
			"false_pass_rate", benchmodels.ABComparisonImproved, "", benchmodels.ABVerdictShip},
		{"missing candidate false-pass rate regresses (E18)", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.FalsePassRate = shipRuleTestUnavailable() },
			"false_pass_rate", benchmodels.ABComparisonRegressed, "false_pass_rate has no candidate value", benchmodels.ABVerdictMustNotShip},
		{"missing in both arms is not compared (E19)", func(headline *benchmodels.ScorecardHeadline) { headline.FalsePassRate = shipRuleTestUnavailable() }, func(headline *benchmodels.ScorecardHeadline) { headline.FalsePassRate = shipRuleTestUnavailable() },
			"false_pass_rate", benchmodels.ABComparisonNotCompared, "false_pass_rate has no baseline value", benchmodels.ABVerdictShip},
		{"missing in both arms lets a lower verified rate decide (E19)", func(headline *benchmodels.ScorecardHeadline) { headline.FalsePassRate = shipRuleTestUnavailable() }, func(headline *benchmodels.ScorecardHeadline) {
			headline.FalsePassRate = shipRuleTestUnavailable()
			headline.VerifiedRate = shipRuleTestValue(0)
		}, "false_pass_rate", benchmodels.ABComparisonNotCompared, "", benchmodels.ABVerdictMustNotShip},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			shipRuleTestRun(t, testCase)
		})
	}
}

// T07 (R12, E17, E22, N42, N47): NaN, infinity and a missing candidate value fail closed; a missing baseline value
// is not compared; a non-number is never written, so the comparisons still encode as JSON.
func TestEvaluateShipRuleFailsClosedOnMissingOrNonNumberValues(t *testing.T) {
	notANumber := math.NaN()
	testCases := []shipRuleTestCase{
		{"candidate NaN cost (E22)", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.MeanCostUSD = notANumber },
			"mean_cost_usd", benchmodels.ABComparisonRegressed, "mean_cost_usd candidate value is not a number", benchmodels.ABVerdictMustNotShip},
		{"candidate infinite wall time", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.MeanWallMinutes = math.Inf(1) },
			"mean_wall_minutes", benchmodels.ABComparisonRegressed, "mean_wall_minutes candidate value is not a number", benchmodels.ABVerdictMustNotShip},
		{"candidate NaN rate", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.GapRecall = shipRuleTestValue(notANumber) },
			"gap_recall", benchmodels.ABComparisonRegressed, "gap_recall candidate value is not a number", benchmodels.ABVerdictMustNotShip},
		{"baseline NaN rate fails closed (N42)", func(headline *benchmodels.ScorecardHeadline) { headline.VerifiedRate = shipRuleTestValue(notANumber) }, shipRuleTestNoChange,
			"verified_rate", benchmodels.ABComparisonRegressed, "verified_rate baseline value is not a number", benchmodels.ABVerdictMustNotShip},
		{"baseline negative infinite cost fails closed", func(headline *benchmodels.ScorecardHeadline) { headline.TotalCostUSD = math.Inf(-1) }, shipRuleTestNoChange,
			"total_cost_usd", benchmodels.ABComparisonRegressed, "total_cost_usd baseline value is not a number", benchmodels.ABVerdictMustNotShip},
		{"missing candidate rate regresses", shipRuleTestNoChange, func(headline *benchmodels.ScorecardHeadline) { headline.GapRecall = shipRuleTestUnavailable() },
			"gap_recall", benchmodels.ABComparisonRegressed, "gap_recall has no candidate value", benchmodels.ABVerdictMustNotShip},
		{"missing baseline gap precision is not compared (E17)", func(headline *benchmodels.ScorecardHeadline) { headline.GapPrecision = shipRuleTestUnavailable() }, func(headline *benchmodels.ScorecardHeadline) { headline.GapPrecision = shipRuleTestValue(0) },
			"gap_precision", benchmodels.ABComparisonNotCompared, "gap_precision has no baseline value", benchmodels.ABVerdictShip},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcome := shipRuleTestRun(t, testCase)

			comparison := shipRuleTestFindComparison(t, outcome, testCase.metric)
			for _, value := range []float64{comparison.BaselineValue, comparison.CandidateValue} {
				if math.IsNaN(value) || math.IsInf(value, 0) {
					t.Errorf("%s: expected no NaN or infinite value to be kept, got %+v", testCase.metric, comparison)
				}
			}
			if _, err := json.Marshal(outcome.Comparisons); err != nil {
				t.Errorf("expected the comparisons to encode as JSON, got %v", err)
			}
		})
	}
}

// T07 (R12, §4.1): a non-number value is marked unavailable for its arm.
func TestEvaluateShipRuleMarksNonNumberValueUnavailable(t *testing.T) {
	baseline := shipRuleTestHeadline()
	candidate := shipRuleTestHeadline()
	candidate.MeanCostUSD = math.NaN()

	outcome := deploy.EvaluateShipRule(baseline, candidate)

	comparison := shipRuleTestFindComparison(t, outcome, "mean_cost_usd")
	if comparison.CandidateAvailable || comparison.CandidateValue != 0 {
		t.Errorf("expected the NaN candidate value to be unavailable and 0, got %+v", comparison)
	}
	if !comparison.BaselineAvailable || comparison.BaselineValue != 0.30 {
		t.Errorf("expected the baseline value 0.30 to stay available, got %+v", comparison)
	}
}

// T08 (R10, R13): HeadlineMetrics lists the 14 metrics in §4.5 order with their directions (a nil rate is
// unavailable); equal headlines ship with no reasons, and reasons list regressed metrics in table order.
func TestHeadlineMetricsListsTableInOrder(t *testing.T) {
	headline := shipRuleTestHeadline()
	headline.GapPrecision = shipRuleTestUnavailable()

	metrics := deploy.HeadlineMetrics(headline)
	shipOutcome := deploy.EvaluateShipRule(shipRuleTestHeadline(), shipRuleTestHeadline())
	worseCandidate := shipRuleTestHeadline()
	worseCandidate.MeanCostUSD = 0.40
	worseCandidate.VerifiedRate = shipRuleTestValue(0.25)
	worseCandidate.FalsePassRate = shipRuleTestValue(0.5)
	mustNotShipOutcome := deploy.EvaluateShipRule(shipRuleTestHeadline(), worseCandidate)

	if len(metrics) != len(shipRuleTestMetricNames) {
		t.Fatalf("expected %d metrics, got %d", len(shipRuleTestMetricNames), len(metrics))
	}
	for metricIndex, metric := range metrics {
		if metric.Name != shipRuleTestMetricNames[metricIndex] || metric.Direction != shipRuleTestDirections[metricIndex] {
			t.Errorf("metric %d: expected %s %s, got %s %s", metricIndex, shipRuleTestMetricNames[metricIndex], shipRuleTestDirections[metricIndex], metric.Name, metric.Direction)
		}
		expectedAvailable := metric.Name != "gap_precision"
		if metric.Available != expectedAvailable {
			t.Errorf("metric %s: expected available %v, got %v", metric.Name, expectedAvailable, metric.Available)
		}
	}
	if metrics[11].Value != 0.30 || metrics[7].Value != 0.5 {
		t.Errorf("expected mean_cost_usd 0.30 and verified_rate 0.5, got %v and %v", metrics[11].Value, metrics[7].Value)
	}
	if shipOutcome.Verdict != benchmodels.ABVerdictShip || shipOutcome.Reasons == nil || len(shipOutcome.Reasons) != 0 {
		t.Errorf("expected ship with an empty, non-nil reason list, got %q %#v", shipOutcome.Verdict, shipOutcome.Reasons)
	}
	comparisonNames := []string{}
	for _, comparison := range shipOutcome.Comparisons {
		comparisonNames = append(comparisonNames, comparison.Name)
	}
	if !reflect.DeepEqual(comparisonNames, shipRuleTestMetricNames) {
		t.Errorf("expected comparisons in §4.5 order, got %v", comparisonNames)
	}
	expectedReasons := []string{
		"false_pass_rate regressed: 0.0000 -> 0.5000",
		"verified_rate regressed: 0.5000 -> 0.2500",
		"mean_cost_usd regressed: 0.3000 -> 0.4000",
	}
	if mustNotShipOutcome.Verdict != benchmodels.ABVerdictMustNotShip || !reflect.DeepEqual(mustNotShipOutcome.Reasons, expectedReasons) {
		t.Errorf("expected must_not_ship with reasons %v, got %q %v", expectedReasons, mustNotShipOutcome.Verdict, mustNotShipOutcome.Reasons)
	}
}
