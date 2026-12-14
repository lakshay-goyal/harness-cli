package design_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// newScoringTestSpec builds the worked example spec of the S33 spec, section 4.3.
func newScoringTestSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: designmodels.CurrentWorkflowSpecVersion,
		ID:      "job-search",
		Nodes: []designmodels.SpecNode{
			{ID: "fetch", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead, Retry: &designmodels.RetryPolicy{Max: 3}},
			{ID: "score", Kind: designmodels.NodeKindLLM, Out: designmodels.NodeOutput{Schema: "Score"}, Covers: []string{"SC1"},
				Verify: designmodels.NodeVerify{Evals: "evals/score"}},
			{ID: "draft", Kind: designmodels.NodeKindLLM, Covers: []string{"SC2"}},
			{ID: "review", Kind: designmodels.NodeKindHuman},
			{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite,
				IdempotencyKey: "{{run_id}}", Retry: &designmodels.RetryPolicy{Max: 2}, RateLimit: "research://claims/C14"},
		},
		Edges:   [][2]string{{"fetch", "score"}, {"score", "draft"}, {"draft", "review"}, {"review", "send"}},
		OnError: &designmodels.SpecErrorPolicy{Notify: "email:owner"},
	}
}

// newScoringTestIntent builds the intent of the worked example.
func newScoringTestIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		Autonomy:   intakemodels.AutonomyApproveFirstRuns,
		CanaryRuns: 10,
		Budget:     intakemodels.IntentBudget{LLMUSDPerMonth: 5.00},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1"}, {ID: "SC2"}, {ID: "SC3"},
		},
	}
}

// newScoringTestClaims builds the claims of the worked example.
func newScoringTestClaims() []researchmodels.Claim {
	return []researchmodels.Claim{
		{ID: "C14", Facet: researchmodels.ClaimFacetPlatform, Level: researchmodels.ClaimLevelMust, Status: researchmodels.ClaimStatusVerified},
		{ID: "C15", Facet: researchmodels.ClaimFacetLegal, Level: researchmodels.ClaimLevelMust, Status: researchmodels.ClaimStatusVerified},
		{ID: "C3", Facet: researchmodels.ClaimFacetBestPractice, Level: researchmodels.ClaimLevelShould, Status: researchmodels.ClaimStatusVerified},
	}
}

// newScoringTestCost builds the cost projection of the worked example.
func newScoringTestCost() *sharedmodels.CostProjection {
	return &sharedmodels.CostProjection{RunsPerMonth: 30, TotalUSDPerMonth: 2.10}
}

// scoringTestDefaultService builds the service with the PRD weights.
func scoringTestDefaultService(t *testing.T) types.DesignScoringService {
	t.Helper()
	return scoringTestServiceWithWeights(t, design.DefaultDesignWeights())
}

// scoringTestServiceWithWeights builds the service and fails the test when the weights are refused.
func scoringTestServiceWithWeights(t *testing.T, weights designmodels.DesignWeights) types.DesignScoringService {
	t.Helper()
	service, err := design.NewDesignScoringService(weights)
	if err != nil {
		t.Fatalf("expected the weights to be accepted, got %v", err)
	}
	return service
}

// scoringTestCriterion returns the criterion with the given name, or fails the test.
func scoringTestCriterion(t *testing.T, score designmodels.DesignScore, name string) designmodels.DesignCriterionScore {
	t.Helper()
	for _, criterion := range score.Criteria {
		if criterion.Criterion == name {
			return criterion
		}
	}
	t.Fatalf("criterion %q is missing from %v", name, score.Criteria)
	return designmodels.DesignCriterionScore{}
}

// scoringTestHasNote tells whether the criterion carries exactly this note.
func scoringTestHasNote(criterion designmodels.DesignCriterionScore, note string) bool {
	for _, existingNote := range criterion.Notes {
		if existingNote == note {
			return true
		}
	}
	return false
}

// scoringTestSpecWith builds a small spec from nodes and edges, with a failure notification.
func scoringTestSpecWith(nodes []designmodels.SpecNode, edges [][2]string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		ID:      "scoring-test",
		Nodes:   nodes,
		Edges:   edges,
		OnError: &designmodels.SpecErrorPolicy{Notify: "email:owner"},
	}
}

// scoringTestJSON encodes a score the way score.json will be written.
func scoringTestJSON(t *testing.T, score designmodels.DesignScore) []byte {
	t.Helper()
	encoded, err := json.Marshal(score)
	if err != nil {
		t.Fatalf("expected the score to encode, got %v", err)
	}
	return encoded
}

// T01
func TestDefaultDesignWeightsMatchThePRDTable(t *testing.T) {
	weights := design.DefaultDesignWeights()

	want := designmodels.DesignWeights{IntentCoverage: 30, Reliability: 20, BestPractice: 15, RiskCompliance: 15, RunCost: 10, HumanEffort: 10}
	if weights != want {
		t.Errorf("expected %+v, got %+v", want, weights)
	}
	sum := weights.IntentCoverage + weights.Reliability + weights.BestPractice +
		weights.RiskCompliance + weights.RunCost + weights.HumanEffort
	if sum != 100 {
		t.Errorf("expected the weights to add up to 100, got %d", sum)
	}
}

// T02 (E01, E02, E03, E04)
func TestNewDesignScoringServiceChecksWeights(t *testing.T) {
	testCases := []struct {
		name       string
		weights    designmodels.DesignWeights
		wantReason string
	}{
		{"default weights are accepted", design.DefaultDesignWeights(), ""},
		{"all weight on coverage is accepted", designmodels.DesignWeights{IntentCoverage: 100}, ""},
		{"sum 95", designmodels.DesignWeights{IntentCoverage: 30, Reliability: 20, BestPractice: 15, RiskCompliance: 15, RunCost: 10, HumanEffort: 5},
			"weights must add up to 100, got 95"},
		{"negative weight with sum 100", designmodels.DesignWeights{IntentCoverage: 60, Reliability: -10, BestPractice: 15, RiskCompliance: 15, RunCost: 10, HumanEffort: 10},
			"weight for reliability must not be negative, got -10"},
		{"all zero", designmodels.DesignWeights{}, "weights must add up to 100, got 0"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, err := design.NewDesignScoringService(testCase.weights)

			if testCase.wantReason == "" {
				if err != nil || service == nil {
					t.Fatalf("expected a service and no error, got %v, %v", service, err)
				}
				return
			}
			if service != nil {
				t.Errorf("expected a nil service, got %v", service)
			}
			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != "design weights" || invalidInputError.Reason != testCase.wantReason {
				t.Errorf("expected design weights / %q, got %q / %q", testCase.wantReason, invalidInputError.Field, invalidInputError.Reason)
			}
			if invalidInputError.ExitCode() != 2 {
				t.Errorf("expected exit code 2, got %d", invalidInputError.ExitCode())
			}
		})
	}
}

// T22 (E05, E06): the negative check runs first and names the first negative in criteria order; sums above 100 are refused.
func TestNewDesignScoringServiceReportsTheFirstNegativeAndSumsAboveOneHundred(t *testing.T) {
	testCases := []struct {
		name       string
		weights    designmodels.DesignWeights
		wantReason string
	}{
		{"two negatives name the first in criteria order",
			designmodels.DesignWeights{IntentCoverage: 115, Reliability: -10, BestPractice: -5},
			"weight for reliability must not be negative, got -10"},
		{"a negative plus a bad sum reports the negative",
			designmodels.DesignWeights{IntentCoverage: 50, Reliability: 20, BestPractice: 15, RiskCompliance: -5, RunCost: 10, HumanEffort: 5},
			"weight for risk_compliance must not be negative, got -5"},
		{"sum 110",
			designmodels.DesignWeights{IntentCoverage: 30, Reliability: 20, BestPractice: 15, RiskCompliance: 15, RunCost: 10, HumanEffort: 20},
			"weights must add up to 100, got 110"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, err := design.NewDesignScoringService(testCase.weights)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Reason != testCase.wantReason {
				t.Errorf("expected reason %q, got %q", testCase.wantReason, invalidInputError.Reason)
			}
			if service != nil {
				t.Errorf("expected a nil service, got %v", service)
			}
		})
	}
}

// T03
func TestScoreVariantReportsSixCriteriaInRubricOrder(t *testing.T) {
	service := scoringTestDefaultService(t)

	score := service.ScoreVariant(newScoringTestSpec(), newScoringTestIntent(), newScoringTestClaims(), newScoringTestCost())

	wantOrder := []string{
		designmodels.DesignCriterionIntentCoverage, designmodels.DesignCriterionReliability, designmodels.DesignCriterionBestPractice,
		designmodels.DesignCriterionRiskCompliance, designmodels.DesignCriterionRunCost, designmodels.DesignCriterionHumanEffort,
	}
	wantWeights := []int{30, 20, 15, 15, 10, 10}
	if score.SchemaVersion != 1 || score.SpecID != "job-search" {
		t.Errorf("expected schema 1 and spec id job-search, got %d and %q", score.SchemaVersion, score.SpecID)
	}
	if score.Weights != design.DefaultDesignWeights() {
		t.Errorf("expected the default weights, got %+v", score.Weights)
	}
	if len(score.Criteria) != 6 {
		t.Fatalf("expected six criteria, got %d", len(score.Criteria))
	}
	for position, criterion := range score.Criteria {
		if criterion.Criterion != wantOrder[position] || criterion.Weight != wantWeights[position] {
			t.Errorf("position %d: expected %s with weight %d, got %s with weight %d",
				position, wantOrder[position], wantWeights[position], criterion.Criterion, criterion.Weight)
		}
		if criterion.Score != float64(criterion.Points)/10000 {
			t.Errorf("%s: expected score %v, got %v", criterion.Criterion, float64(criterion.Points)/10000, criterion.Score)
		}
		if criterion.Notes == nil {
			t.Errorf("%s: expected non-nil notes", criterion.Criterion)
		}
		if criterion.Measured == "" {
			t.Errorf("%s: expected a measured text", criterion.Criterion)
		}
	}
}

// T04
func TestScoreVariantTotalIsTheWeightedSumOfPoints(t *testing.T) {
	spec, intent, claims, cost := newScoringTestSpec(), newScoringTestIntent(), newScoringTestClaims(), newScoringTestCost()

	coverageOnly := scoringTestServiceWithWeights(t, designmodels.DesignWeights{IntentCoverage: 100}).ScoreVariant(spec, intent, claims, cost)
	coverage := scoringTestCriterion(t, coverageOnly, designmodels.DesignCriterionIntentCoverage)
	if coverageOnly.Total != coverage.Score {
		t.Errorf("expected the total to equal the coverage score %v, got %v", coverage.Score, coverageOnly.Total)
	}
	reliability := scoringTestCriterion(t, coverageOnly, designmodels.DesignCriterionReliability)
	if reliability.Weight != 0 || reliability.Points != 7500 {
		t.Errorf("expected the zero-weight reliability to be reported with 7500 points, got weight %d points %d", reliability.Weight, reliability.Points)
	}

	defaults := scoringTestDefaultService(t).ScoreVariant(spec, intent, claims, cost)
	weightedSum := 0
	for _, criterion := range defaults.Criteria {
		weightedSum += criterion.Weight * criterion.Points
	}
	if defaults.Total != float64(weightedSum)/1000000 {
		t.Errorf("expected total %v, got %v", float64(weightedSum)/1000000, defaults.Total)
	}
}

// T05 (E29)
func TestScoreVariantWithNilSpecScoresZeroOnEveryCriterion(t *testing.T) {
	service := scoringTestDefaultService(t)

	score := service.ScoreVariant(nil, newScoringTestIntent(), newScoringTestClaims(), newScoringTestCost())

	if len(score.Criteria) != 6 {
		t.Fatalf("expected six criteria, got %d", len(score.Criteria))
	}
	for _, criterion := range score.Criteria {
		if criterion.Points != 0 || !scoringTestHasNote(criterion, "no spec to score") {
			t.Errorf("%s: expected 0 points and the note, got %d and %v", criterion.Criterion, criterion.Points, criterion.Notes)
		}
	}
	if score.Total != 0 {
		t.Errorf("expected total 0, got %v", score.Total)
	}
	if score.UncoveredCriteria == nil || score.UnimplementedMustClaims == nil || score.UngatedExternalWrites == nil {
		t.Errorf("expected non-nil lists, got %+v", score)
	}
}

// T16 (E30)
func TestScoreVariantWithNilIntentScoresAgainstAnEmptyIntent(t *testing.T) {
	service := scoringTestDefaultService(t)

	score := service.ScoreVariant(newScoringTestSpec(), nil, newScoringTestClaims(), newScoringTestCost())

	for _, name := range []string{designmodels.DesignCriterionIntentCoverage, designmodels.DesignCriterionRunCost, designmodels.DesignCriterionHumanEffort} {
		criterion := scoringTestCriterion(t, score, name)
		if !scoringTestHasNote(criterion, "no intent to score against") {
			t.Errorf("%s: expected the note no intent to score against, got %v", name, criterion.Notes)
		}
	}
	if scoringTestCriterion(t, score, designmodels.DesignCriterionIntentCoverage).Points != 0 {
		t.Errorf("expected 0 coverage points for an empty intent")
	}
}

// T17 (E32)
func TestScoreVariantIsDeterministicAndLeavesInputsUnchanged(t *testing.T) {
	service := scoringTestDefaultService(t)
	spec, intent, claims, cost := newScoringTestSpec(), newScoringTestIntent(), newScoringTestClaims(), newScoringTestCost()

	first := service.ScoreVariant(spec, intent, claims, cost)
	second := service.ScoreVariant(spec, intent, claims, cost)

	if !bytes.Equal(scoringTestJSON(t, first), scoringTestJSON(t, second)) {
		t.Errorf("expected byte-identical JSON on two calls")
	}
	if !reflect.DeepEqual(spec, newScoringTestSpec()) || !reflect.DeepEqual(intent, newScoringTestIntent()) ||
		!reflect.DeepEqual(claims, newScoringTestClaims()) || !reflect.DeepEqual(cost, newScoringTestCost()) {
		t.Errorf("expected the inputs to stay unchanged")
	}
}

// T18
func TestScoreVariantNeverReturnsNilLists(t *testing.T) {
	service := scoringTestDefaultService(t)
	testCases := map[string]*designmodels.WorkflowSpec{"nil spec": nil, "empty spec": {}}
	for name, spec := range testCases {
		t.Run(name, func(t *testing.T) {
			score := service.ScoreVariant(spec, nil, nil, nil)

			encoded := string(scoringTestJSON(t, score))
			if strings.Contains(encoded, "null") {
				t.Errorf("expected no null in %s", encoded)
			}
			for _, field := range []string{`"uncovered_criteria":[]`, `"unimplemented_must_claims":[]`, `"ungated_external_writes":[]`} {
				if !strings.Contains(encoded, field) {
					t.Errorf("expected %s in %s", field, encoded)
				}
			}
		})
	}
}

// T19
func TestScoreVariantMatchesTheWorkedExample(t *testing.T) {
	service := scoringTestDefaultService(t)
	want := `{
  "schema_version": 1,
  "spec_id": "job-search",
  "total": 0.58149,
  "weights": {"intent_coverage": 30, "reliability": 20, "best_practice": 15, "risk_compliance": 15, "run_cost": 10, "human_effort": 10},
  "criteria": [
    {"criterion": "intent_coverage", "weight": 30, "points": 3333, "score": 0.3333, "weighted_score": 0.09999,
     "measured": "1 of 3 success criteria have a covering node with a planned test", "notes": []},
    {"criterion": "reliability", "weight": 20, "points": 7500, "score": 0.75, "weighted_score": 0.15,
     "measured": "retries 2/4 · idempotency keys 1/1 · failure notification yes · checked outputs 1/2",
     "notes": ["no retry: score, draft", "unchecked output: draft"]},
    {"criterion": "best_practice", "weight": 15, "points": 5000, "score": 0.5, "weighted_score": 0.075,
     "measured": "1 of 2 must claims are cited by the spec", "notes": []},
    {"criterion": "risk_compliance", "weight": 15, "points": 7500, "score": 0.75, "weighted_score": 0.1125,
     "measured": "1 of 1 external writes gated · 1 of 2 legal and platform must claims cited", "notes": []},
    {"criterion": "run_cost", "weight": 10, "points": 7900, "score": 0.79, "weighted_score": 0.079,
     "measured": "$2.10 per month against a $5.00 budget", "notes": []},
    {"criterion": "human_effort", "weight": 10, "points": 6500, "score": 0.65, "weighted_score": 0.065,
     "measured": "7.00 approvals per week", "notes": []}
  ],
  "cost_known": true,
  "monthly_cost_usd": 2.1,
  "approvals_known": true,
  "approvals_per_week": 7,
  "one_time_approvals": 0,
  "uncovered_criteria": ["SC2", "SC3"],
  "unimplemented_must_claims": ["C15"],
  "ungated_external_writes": []
}`
	var wantCompact bytes.Buffer
	if err := json.Compact(&wantCompact, []byte(want)); err != nil {
		t.Fatalf("expected the worked example to be valid JSON, got %v", err)
	}

	score := service.ScoreVariant(newScoringTestSpec(), newScoringTestIntent(), newScoringTestClaims(), newScoringTestCost())

	if got := string(scoringTestJSON(t, score)); got != wantCompact.String() {
		t.Errorf("worked example differs\nwant %s\n got %s", wantCompact.String(), got)
	}
}

// T20 (E31)
func TestScoreVariantNotesListNodeIdentifiersInSpecOrder(t *testing.T) {
	service := scoringTestDefaultService(t)
	spec := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "zeta", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "ñode", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "日本", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "alpha", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
	}, nil)

	score := service.ScoreVariant(spec, newScoringTestIntent(), nil, newScoringTestCost())

	reliability := scoringTestCriterion(t, score, designmodels.DesignCriterionReliability)
	if !scoringTestHasNote(reliability, "no retry: zeta, ñode, 日本, alpha") {
		t.Errorf("expected ids in spec order, got %v", reliability.Notes)
	}
}

// T21 (D04)
func TestScoreVariantDoesNotDependOnOtherVariants(t *testing.T) {
	service := scoringTestDefaultService(t)
	intent, claims, cost := newScoringTestIntent(), newScoringTestClaims(), newScoringTestCost()
	otherSpecB := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "only", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite, Covers: []string{"SC1", "SC2", "SC3"},
			Verify: designmodels.NodeVerify{Fixtures: []string{"f"}}},
	}, nil)
	otherSpecC := &designmodels.WorkflowSpec{ID: "empty"}

	alone := service.ScoreVariant(newScoringTestSpec(), intent, claims, cost)
	_ = service.ScoreVariant(otherSpecB, intent, claims, cost)
	_ = service.ScoreVariant(otherSpecC, intent, claims, cost)
	afterOthers := service.ScoreVariant(newScoringTestSpec(), intent, claims, cost)

	if !bytes.Equal(scoringTestJSON(t, alone), scoringTestJSON(t, afterOthers)) {
		t.Errorf("expected the same score after scoring other variants")
	}
}
