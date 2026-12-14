package deploy_test

import (
	"reflect"
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// promotionGoodEvidence is evidence that passes every rule: all regression tests pass and every canary run succeeded.
func promotionGoodEvidence() deploymodels.PromotionEvidence {
	return deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: 3, CanaryRunsSucceeded: 3}
}

// promotionReport builds a verify report with the given verdict, L1 nodes and L4 criteria.
// A nil node list or criteria list leaves that layer out.
func promotionReport(verdict string, nodes []verifymodels.NodeResult, criteria []verifymodels.CriterionResult) *verifymodels.VerifyReport {
	layers := map[string]verifymodels.LayerResult{}
	if nodes != nil {
		layers[verifymodels.LayerL1] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Nodes: nodes}
	}
	if criteria != nil {
		layers[verifymodels.LayerL4] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Criteria: criteria}
	}
	return &verifymodels.VerifyReport{SchemaVersion: 1, Workflow: "x-scheduled-posts", Verdict: verdict, Layers: layers}
}

// promotionDraftReport is a passing report whose only L1 node "draft" has the given metrics.
func promotionDraftReport(metrics map[string]string) *verifymodels.VerifyReport {
	return promotionReport(verifymodels.VerdictPass, []verifymodels.NodeResult{{ID: "draft", Kind: "llm", Status: sharedmodels.CheckStatusPass, Metrics: metrics}}, nil)
}

// promotionReasonRules lists the rule of every reason, in order.
func promotionReasonRules(decision deploymodels.PromotionDecision) []string {
	rules := []string{}
	for _, reason := range decision.Reasons {
		rules = append(rules, reason.Rule)
	}
	return rules
}

// promotionRequireDecision checks the rule list and that Allowed is true exactly when there is no reason.
func promotionRequireDecision(t *testing.T, decision deploymodels.PromotionDecision, wantRules []string) {
	t.Helper()

	gotRules := promotionReasonRules(decision)
	if !reflect.DeepEqual(gotRules, wantRules) {
		t.Errorf("expected rules %v, got %v (%+v)", wantRules, gotRules, decision.Reasons)
	}
	if decision.Allowed != (len(decision.Reasons) == 0) {
		t.Errorf("expected Allowed to be %v with %d reasons", len(decision.Reasons) == 0, len(decision.Reasons))
	}
}

// T04 (R16, R19, §4.5 rules 7–11; E30, E31; finder E44): the evidence rules fail in a fixed order, rule 7 skips 8
// and rule 9 skips 11.
func TestCanPromoteChecksEvidenceRules(t *testing.T) {
	testCases := []struct {
		name      string
		evidence  deploymodels.PromotionEvidence
		wantRules []string
	}{
		{name: "all good", evidence: promotionGoodEvidence(), wantRules: []string{}},
		{name: "a regression test failed", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 9, CanaryRunsRequired: 3, CanaryRunsSucceeded: 3},
			wantRules: []string{deploymodels.PromotionRuleRegressionTestsFailed}},
		{name: "E31 passed above run", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 3, RegressionTestsPassed: 5, CanaryRunsRequired: 3, CanaryRunsSucceeded: 3},
			wantRules: []string{deploymodels.PromotionRuleRegressionEvidenceInvalid}},
		{name: "negative run", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: -1, RegressionTestsPassed: -1, CanaryRunsRequired: 3, CanaryRunsSucceeded: 3},
			wantRules: []string{deploymodels.PromotionRuleRegressionEvidenceInvalid}},
		{name: "negative passed", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 3, RegressionTestsPassed: -1, CanaryRunsRequired: 3, CanaryRunsSucceeded: 3},
			wantRules: []string{deploymodels.PromotionRuleRegressionEvidenceInvalid}},
		{name: "E30 no canary required", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: 0, CanaryRunsSucceeded: 0},
			wantRules: []string{deploymodels.PromotionRuleCanaryNotConfigured}},
		{name: "negative canary required", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: -1, CanaryRunsSucceeded: -5},
			wantRules: []string{deploymodels.PromotionRuleCanaryNotConfigured}},
		{name: "monitor tripped", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: 3, CanaryRunsSucceeded: 3, MonitorTripped: true},
			wantRules: []string{deploymodels.PromotionRuleCanaryMonitorTripped}},
		{name: "canary incomplete", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: 3, CanaryRunsSucceeded: 2},
			wantRules: []string{deploymodels.PromotionRuleCanaryIncomplete}},
		{name: "more canary runs succeeded than required", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: 3, CanaryRunsSucceeded: 5},
			wantRules: []string{}},
		{name: "monitor tripped and incomplete", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: 3, CanaryRunsSucceeded: 1, MonitorTripped: true},
			wantRules: []string{deploymodels.PromotionRuleCanaryMonitorTripped, deploymodels.PromotionRuleCanaryIncomplete}},
		{name: "not configured still checks the monitor", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 10, RegressionTestsPassed: 10, CanaryRunsRequired: 0, MonitorTripped: true},
			wantRules: []string{deploymodels.PromotionRuleCanaryNotConfigured, deploymodels.PromotionRuleCanaryMonitorTripped}},
		{name: "everything fails in rule order", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 2, RegressionTestsPassed: 1, CanaryRunsRequired: 0, MonitorTripped: true},
			wantRules: []string{deploymodels.PromotionRuleRegressionTestsFailed, deploymodels.PromotionRuleCanaryNotConfigured, deploymodels.PromotionRuleCanaryMonitorTripped}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := deploymodels.PromotionCandidate{Version: "v1.1.0", Report: promotionReport(verifymodels.VerdictPass, nil, nil), Evidence: testCase.evidence}

			decision := deploy.CanPromote(candidate, nil)

			promotionRequireDecision(t, decision, testCase.wantRules)
		})
	}
}

// T05 (R16, R17, D10–D12; E24–E29; finder E39, E40, E41, E42): only quality metrics of nodes in both reports are
// compared, higher is better, equal passes, and the reasons are sorted by node id and then metric name.
func TestCanPromoteComparesQualityMetricsOnly(t *testing.T) {
	testCases := []struct {
		name             string
		liveMetrics      map[string]string
		candidateMetrics map[string]string
		wantRules        []string
	}{
		{name: "E24 equal rate passes", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "0.92"}, wantRules: []string{}},
		{name: "equal rate in another format passes", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "0.9200"}, wantRules: []string{}},
		{name: "higher rate passes", liveMetrics: map[string]string{"schema_valid": "0.90"}, candidateMetrics: map[string]string{"schema_valid": "1"}, wantRules: []string{}},
		{name: "lower rate regresses", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "0.88"}, wantRules: []string{deploymodels.PromotionRuleMetricRegressed}},
		{name: "exponent form is a rate", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "1e-1"}, wantRules: []string{deploymodels.PromotionRuleMetricRegressed}},
		{name: "E25 fraction compared by cross-multiplication", liveMetrics: map[string]string{"tests": "5/6"}, candidateMetrics: map[string]string{"tests": "6/7"}, wantRules: []string{}},
		{name: "lower fraction regresses", liveMetrics: map[string]string{"tests": "5/6"}, candidateMetrics: map[string]string{"tests": "4/6"}, wantRules: []string{deploymodels.PromotionRuleMetricRegressed}},
		{name: "huge fractions compare exactly", liveMetrics: map[string]string{"tests": "1/2"}, candidateMetrics: map[string]string{"tests": "5000000000000000000/9000000000000000000"}, wantRules: []string{}},
		{name: "E26 candidate n/a is missing", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "n/a"}, wantRules: []string{deploymodels.PromotionRuleMetricMissing}},
		{name: "candidate without the metric is missing", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"schema_valid": "1"}, wantRules: []string{deploymodels.PromotionRuleMetricMissing}},
		{name: "candidate node without metrics is missing", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: nil, wantRules: []string{deploymodels.PromotionRuleMetricMissing}},
		{name: "candidate 0/0 is missing", liveMetrics: map[string]string{"tests": "5/6"}, candidateMetrics: map[string]string{"tests": "0/0"}, wantRules: []string{deploymodels.PromotionRuleMetricMissing}},
		{name: "live n/a is skipped", liveMetrics: map[string]string{"rubric_pass": "n/a"}, candidateMetrics: map[string]string{}, wantRules: []string{}},
		{name: "live 0/0 is skipped", liveMetrics: map[string]string{"tests": "0/0"}, candidateMetrics: map[string]string{"tests": "0/3"}, wantRules: []string{}},
		{name: "E27 live value does not parse", liveMetrics: map[string]string{"rubric_pass": "ninety"}, candidateMetrics: map[string]string{"rubric_pass": "0.92"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "NaN is not comparable", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "NaN"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "infinity is not comparable", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "+Inf"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "negative rate is not comparable", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "-0.1"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "rate above one is not comparable", liveMetrics: map[string]string{"rubric_pass": "0.92"}, candidateMetrics: map[string]string{"rubric_pass": "1.5"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "fraction over zero is not comparable", liveMetrics: map[string]string{"tests": "5/6"}, candidateMetrics: map[string]string{"tests": "5/0"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "fraction above one is not comparable", liveMetrics: map[string]string{"tests": "5/6"}, candidateMetrics: map[string]string{"tests": "7/6"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "negative fraction is not comparable", liveMetrics: map[string]string{"tests": "5/6"}, candidateMetrics: map[string]string{"tests": "-1/3"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "three part fraction is not comparable", liveMetrics: map[string]string{"tests": "5/6"}, candidateMetrics: map[string]string{"tests": "1/2/3"}, wantRules: []string{deploymodels.PromotionRuleMetricNotComparable}},
		{name: "E28 costs and counts are ignored", liveMetrics: map[string]string{"judge_cost_usd": "0.01", "cases": "12", "tool_calls": "3", "waste_steps": "0"},
			candidateMetrics: map[string]string{"judge_cost_usd": "0.50", "cases": "4", "tool_calls": "9", "waste_steps": "5"}, wantRules: []string{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			candidate := deploymodels.PromotionCandidate{Version: "v1.1.0", Report: promotionDraftReport(testCase.candidateMetrics), Evidence: promotionGoodEvidence()}

			decision := deploy.CanPromote(candidate, promotionDraftReport(testCase.liveMetrics))

			promotionRequireDecision(t, decision, testCase.wantRules)
		})
	}

	t.Run("E29 node only in the live report is not compared", func(t *testing.T) {
		live := promotionDraftReport(map[string]string{"rubric_pass": "0.92"})
		candidateReport := promotionReport(verifymodels.VerdictPass, []verifymodels.NodeResult{{ID: "publish", Kind: "action", Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"outcome_pass": "1"}}}, nil)

		decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: candidateReport, Evidence: promotionGoodEvidence()}, live)

		promotionRequireDecision(t, decision, []string{})
	})

	t.Run("no L1 layer in the candidate", func(t *testing.T) {
		live := promotionDraftReport(map[string]string{"rubric_pass": "0.92"})

		decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: promotionReport(verifymodels.VerdictPass, nil, nil), Evidence: promotionGoodEvidence()}, live)

		promotionRequireDecision(t, decision, []string{})
	})

	t.Run("reasons sorted by node then metric with detail", func(t *testing.T) {
		live := promotionReport(verifymodels.VerdictPass, []verifymodels.NodeResult{
			{ID: "publish", Kind: "action", Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"outcome_pass": "1"}},
			{ID: "draft", Kind: "llm", Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"rubric_pass": "0.92", "consistency_k5": "0.86", "cases": "12"}},
		}, nil)
		candidateReport := promotionReport(verifymodels.VerdictPass, []verifymodels.NodeResult{
			{ID: "draft", Kind: "llm", Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"rubric_pass": "0.88", "consistency_k5": "0.80", "cases": "3"}},
			{ID: "publish", Kind: "action", Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"outcome_pass": "0.5"}},
		}, nil)

		decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: candidateReport, Evidence: promotionGoodEvidence()}, live)

		promotionRequireDecision(t, decision, []string{deploymodels.PromotionRuleMetricRegressed, deploymodels.PromotionRuleMetricRegressed, deploymodels.PromotionRuleMetricRegressed})
		if len(decision.Reasons) != 3 {
			t.Fatalf("expected three reasons, got %+v", decision.Reasons)
		}
		wantNodesAndMetrics := [][2]string{{"draft", "consistency_k5"}, {"draft", "rubric_pass"}, {"publish", "outcome_pass"}}
		for index, want := range wantNodesAndMetrics {
			if decision.Reasons[index].NodeID != want[0] || decision.Reasons[index].Metric != want[1] {
				t.Errorf("reason %d: expected %v, got %+v", index, want, decision.Reasons[index])
			}
		}
		if decision.Reasons[0].Detail != "candidate 0.80 < live 0.86" {
			t.Errorf("expected detail `candidate 0.80 < live 0.86`, got %q", decision.Reasons[0].Detail)
		}
	})
}

// T06 (R16, R18; finder E43): a criterion that passed live and does not pass in the candidate is reported in id
// order; the status match is exact, and a criterion that was not passing live is not checked.
func TestCanPromoteFlagsCriterionThatStoppedPassing(t *testing.T) {
	live := promotionReport(verifymodels.VerdictPass, nil, []verifymodels.CriterionResult{
		{ID: "SC4", Status: sharedmodels.CheckStatusPass},
		{ID: "SC1", Status: sharedmodels.CheckStatusPass},
		{ID: "SC3", Status: sharedmodels.CheckStatusPass},
		{ID: "SC2", Status: sharedmodels.CheckStatusWarn},
		{ID: "SC5", Status: sharedmodels.CheckStatusPass},
	})
	candidateReport := promotionReport(verifymodels.VerdictPass, nil, []verifymodels.CriterionResult{
		{ID: "SC1", Status: sharedmodels.CheckStatusPass},
		{ID: "SC2", Status: sharedmodels.CheckStatusFail},
		{ID: "SC3", Status: sharedmodels.CheckStatusWarn},
		{ID: "SC5", Status: sharedmodels.CheckStatus("PASS")},
	})

	decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: candidateReport, Evidence: promotionGoodEvidence()}, live)

	promotionRequireDecision(t, decision, []string{deploymodels.PromotionRuleCriterionRegressed, deploymodels.PromotionRuleCriterionRegressed, deploymodels.PromotionRuleCriterionRegressed})
	criterionIdentifiers := []string{}
	for _, reason := range decision.Reasons {
		criterionIdentifiers = append(criterionIdentifiers, reason.Metric)
	}
	if !reflect.DeepEqual(criterionIdentifiers, []string{"SC3", "SC4", "SC5"}) {
		t.Errorf("expected SC3, SC4, SC5 in id order, got %v", criterionIdentifiers)
	}
}

// T07 (R16, D09): a missing candidate report skips the report rules but still checks the evidence; a verdict that
// did not pass is refused; the service method gives the same answer as the pure function.
func TestCanPromoteRefusesMissingOrUnverifiedReport(t *testing.T) {
	live := promotionDraftReport(map[string]string{"rubric_pass": "0.92"})

	t.Run("missing report", func(t *testing.T) {
		evidence := promotionGoodEvidence()
		evidence.MonitorTripped = true

		decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: nil, Evidence: evidence}, live)

		promotionRequireDecision(t, decision, []string{deploymodels.PromotionRuleCandidateReportMissing, deploymodels.PromotionRuleCanaryMonitorTripped})
	})

	for _, verdict := range []string{verifymodels.VerdictBlocked, verifymodels.VerdictFail, verifymodels.VerdictError} {
		t.Run("verdict "+verdict, func(t *testing.T) {
			candidateReport := promotionDraftReport(map[string]string{"rubric_pass": "0.95"})
			candidateReport.Verdict = verdict

			decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: candidateReport, Evidence: promotionGoodEvidence()}, live)

			promotionRequireDecision(t, decision, []string{deploymodels.PromotionRuleCandidateNotVerified})
		})
	}

	t.Run("unverified and regressed both reported", func(t *testing.T) {
		candidateReport := promotionDraftReport(map[string]string{"rubric_pass": "0.50"})
		candidateReport.Verdict = verifymodels.VerdictBlocked

		decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: candidateReport, Evidence: promotionGoodEvidence()}, live)

		promotionRequireDecision(t, decision, []string{deploymodels.PromotionRuleCandidateNotVerified, deploymodels.PromotionRuleMetricRegressed})
	})

	t.Run("pass with warnings is allowed", func(t *testing.T) {
		candidateReport := promotionDraftReport(map[string]string{"rubric_pass": "0.95"})
		candidateReport.Verdict = verifymodels.VerdictPassWithWarnings

		decision := deploy.CanPromote(deploymodels.PromotionCandidate{Version: "v1.1.0", Report: candidateReport, Evidence: promotionGoodEvidence()}, live)

		promotionRequireDecision(t, decision, []string{})
	})

	t.Run("service delegates to the rule", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		candidate := deploymodels.PromotionCandidate{Version: "v1.1.0", Report: promotionDraftReport(map[string]string{"rubric_pass": "0.50"}), Evidence: promotionGoodEvidence()}

		serviceDecision := harness.service.CanPromote(candidate, live)

		if !reflect.DeepEqual(serviceDecision, deploy.CanPromote(candidate, live)) {
			t.Errorf("expected the service to return CanPromote's decision, got %+v", serviceDecision)
		}
	})
}
