package design_test

import (
	"reflect"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// scoringTestIntentWith builds an intent with the given success criterion ids.
func scoringTestIntentWith(criterionIdentifiers ...string) *intakemodels.IntentContract {
	intent := &intakemodels.IntentContract{Autonomy: intakemodels.AutonomyAutomatic, Budget: intakemodels.IntentBudget{LLMUSDPerMonth: 5.00}}
	for _, identifier := range criterionIdentifiers {
		intent.SuccessCriteria = append(intent.SuccessCriteria, intakemodels.SuccessCriterion{ID: identifier})
	}
	return intent
}

// scoringTestNodeCiting builds a node that cites the given text in its rate limit and rules.
func scoringTestNodeCiting(rateLimit string, rules ...string) designmodels.SpecNode {
	return designmodels.SpecNode{ID: "citer", Kind: designmodels.NodeKindTransform, RateLimit: rateLimit, Rules: rules}
}

// scoringTestMustClaim builds a verified must claim with the given id and facet.
func scoringTestMustClaim(identifier string, facet string) researchmodels.Claim {
	return researchmodels.Claim{ID: identifier, Facet: facet, Level: researchmodels.ClaimLevelMust, Status: researchmodels.ClaimStatusVerified}
}

// T06 (E05, E06, E07)
func TestScoreVariantIntentCoverageNeedsCoveringNodeAndPlannedTest(t *testing.T) {
	testCases := []struct {
		name          string
		intentIDs     []string
		covers        []string
		verify        designmodels.NodeVerify
		wantPoints    int
		wantUncovered []string
		wantMeasured  string
	}{
		{"fixtures count", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{Fixtures: []string{"f"}}, 10000, []string{}, "1 of 1 success criteria have a covering node with a planned test"},
		{"assert counts", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{Assert: []string{"a"}}, 10000, []string{}, "1 of 1 success criteria have a covering node with a planned test"},
		{"contract tests count", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{ContractTests: []string{"c"}}, 10000, []string{}, "1 of 1 success criteria have a covering node with a planned test"},
		{"mutants count", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{Mutants: []string{"m"}}, 10000, []string{}, "1 of 1 success criteria have a covering node with a planned test"},
		{"eval set counts", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{Evals: "evals/x"}, 10000, []string{}, "1 of 1 success criteria have a covering node with a planned test"},
		{"rubric counts", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{Rubric: "rubrics/x"}, 10000, []string{}, "1 of 1 success criteria have a covering node with a planned test"},
		{"blank eval set does not count", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{Evals: "  "}, 0, []string{"SC1"}, "0 of 1 success criteria have a covering node with a planned test"},
		{"no verify block", []string{"SC1"}, []string{"SC1"}, designmodels.NodeVerify{}, 0, []string{"SC1"}, "0 of 1 success criteria have a covering node with a planned test"},
		{"unknown criterion is ignored", []string{"SC1"}, []string{"SC9"}, designmodels.NodeVerify{Fixtures: []string{"f"}}, 0, []string{"SC1"}, "0 of 1 success criteria have a covering node with a planned test"},
		{"duplicate criterion counts once", []string{"SC1", "SC1", "SC2"}, []string{"SC1"}, designmodels.NodeVerify{Fixtures: []string{"f"}}, 5000, []string{"SC2"}, "1 of 2 success criteria have a covering node with a planned test"},
		{"uncovered ids keep intent order", []string{"SC3", "SC1", "SC2"}, []string{"SC1"}, designmodels.NodeVerify{Fixtures: []string{"f"}}, 3333, []string{"SC3", "SC2"}, "1 of 3 success criteria have a covering node with a planned test"},
	}
	service := scoringTestDefaultService(t)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := scoringTestSpecWith([]designmodels.SpecNode{
				{ID: "node", Kind: designmodels.NodeKindTransform, Covers: testCase.covers, Verify: testCase.verify},
			}, nil)

			score := service.ScoreVariant(spec, scoringTestIntentWith(testCase.intentIDs...), nil, nil)

			coverage := scoringTestCriterion(t, score, designmodels.DesignCriterionIntentCoverage)
			if coverage.Points != testCase.wantPoints || coverage.Measured != testCase.wantMeasured {
				t.Errorf("expected %d points and %q, got %d and %q", testCase.wantPoints, testCase.wantMeasured, coverage.Points, coverage.Measured)
			}
			if !reflect.DeepEqual(score.UncoveredCriteria, testCase.wantUncovered) {
				t.Errorf("expected uncovered %v, got %v", testCase.wantUncovered, score.UncoveredCriteria)
			}
		})
	}
}

// T23 (E10): a criterion covered twice, by one node or by two nodes, counts once.
func TestScoreVariantIntentCoverageCountsACriterionCoveredTwiceOnce(t *testing.T) {
	service := scoringTestDefaultService(t)
	verify := designmodels.NodeVerify{Fixtures: []string{"f"}}
	spec := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "first", Kind: designmodels.NodeKindTransform, Covers: []string{"SC1", "SC1"}, Verify: verify},
		{ID: "second", Kind: designmodels.NodeKindTransform, Covers: []string{"SC1"}, Verify: verify},
	}, nil)

	score := service.ScoreVariant(spec, scoringTestIntentWith("SC1", "SC2"), nil, nil)

	coverage := scoringTestCriterion(t, score, designmodels.DesignCriterionIntentCoverage)
	if coverage.Points != 5000 || !reflect.DeepEqual(score.UncoveredCriteria, []string{"SC2"}) {
		t.Errorf("expected 5000 points and uncovered [SC2], got %d and %v", coverage.Points, score.UncoveredCriteria)
	}
}

// T07 (E08, R04 blank ids)
func TestScoreVariantIntentWithoutSuccessCriteriaScoresZeroCoverage(t *testing.T) {
	service := scoringTestDefaultService(t)
	spec := scoringTestSpecWith([]designmodels.SpecNode{{ID: "node", Kind: designmodels.NodeKindTransform}}, nil)

	for name, intent := range map[string]*intakemodels.IntentContract{
		"no criteria":   scoringTestIntentWith(),
		"only blank id": scoringTestIntentWith("  ", ""),
	} {
		t.Run(name, func(t *testing.T) {
			score := service.ScoreVariant(spec, intent, nil, nil)

			coverage := scoringTestCriterion(t, score, designmodels.DesignCriterionIntentCoverage)
			if coverage.Points != 0 || !scoringTestHasNote(coverage, "intent has no success criteria") {
				t.Errorf("expected 0 points and the note, got %d and %v", coverage.Points, coverage.Notes)
			}
		})
	}
}

// T08 (E09, E10, E11, E12)
func TestScoreVariantReliabilityAveragesFourSubChecks(t *testing.T) {
	testCases := []struct {
		name         string
		nodes        []designmodels.SpecNode
		onError      *designmodels.SpecErrorPolicy
		wantMeasured string
		wantNotes    []string
	}{
		{"retry max 0 counts as no retry",
			[]designmodels.SpecNode{{ID: "a", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead, Retry: &designmodels.RetryPolicy{Max: 0}}},
			&designmodels.SpecErrorPolicy{Notify: "email:owner"},
			"retries 0/1 · idempotency keys 0/0 · failure notification yes · checked outputs 0/0",
			[]string{"no retry: a"}},
		{"blank idempotency key counts as missing",
			[]designmodels.SpecNode{{ID: "w", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite, IdempotencyKey: "  ", Retry: &designmodels.RetryPolicy{Max: 1}}},
			&designmodels.SpecErrorPolicy{Notify: "email:owner"},
			"retries 1/1 · idempotency keys 0/1 · failure notification yes · checked outputs 0/0",
			[]string{"no idempotency key: w"}},
		{"blank notify",
			[]designmodels.SpecNode{{ID: "t", Kind: designmodels.NodeKindTransform}},
			&designmodels.SpecErrorPolicy{Notify: " "},
			"retries 0/0 · idempotency keys 0/0 · failure notification no · checked outputs 0/0",
			[]string{"no failure notification in on_error"}},
		{"llm without schema",
			[]designmodels.SpecNode{{ID: "l", Kind: designmodels.NodeKindLLM, Retry: &designmodels.RetryPolicy{Max: 1}}},
			&designmodels.SpecErrorPolicy{Notify: "email:owner"},
			"retries 1/1 · idempotency keys 0/0 · failure notification yes · checked outputs 0/1",
			[]string{"unchecked output: l"}},
		{"check without on_fail",
			[]designmodels.SpecNode{{ID: "c", Kind: designmodels.NodeKindCheck}},
			&designmodels.SpecErrorPolicy{Notify: "email:owner"},
			"retries 0/0 · idempotency keys 0/0 · failure notification yes · checked outputs 0/1",
			[]string{"unchecked output: c"}},
		{"transform-only spec without on_error",
			[]designmodels.SpecNode{{ID: "t", Kind: designmodels.NodeKindTransform}},
			nil,
			"retries 0/0 · idempotency keys 0/0 · failure notification no · checked outputs 0/0",
			[]string{"no failure notification in on_error"}},
	}
	service := scoringTestDefaultService(t)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := &designmodels.WorkflowSpec{ID: "reliability", Nodes: testCase.nodes, OnError: testCase.onError}

			score := service.ScoreVariant(spec, nil, nil, nil)

			reliability := scoringTestCriterion(t, score, designmodels.DesignCriterionReliability)
			if reliability.Points != 7500 || reliability.Measured != testCase.wantMeasured {
				t.Errorf("expected 7500 points and %q, got %d and %q", testCase.wantMeasured, reliability.Points, reliability.Measured)
			}
			if !reflect.DeepEqual(reliability.Notes, testCase.wantNotes) {
				t.Errorf("expected notes %v, got %v", testCase.wantNotes, reliability.Notes)
			}
		})
	}
}

// T24 (E14, E15): a missing retry and a negative retry both count as none; a node in both retry groups counts once.
func TestScoreVariantReliabilityCountsNilAndNegativeRetryAsNoneAndEachNodeOnce(t *testing.T) {
	service := scoringTestDefaultService(t)
	spec := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "nilRetry", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "negativeRetry", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead, Retry: &designmodels.RetryPolicy{Max: -1}},
		{ID: "both", Kind: designmodels.NodeKindLLM, Effects: designmodels.NodeEffectWrite, IdempotencyKey: "k", Out: designmodels.NodeOutput{Schema: "S"}, Retry: &designmodels.RetryPolicy{Max: 2}},
	}, nil)

	score := service.ScoreVariant(spec, nil, nil, nil)

	reliability := scoringTestCriterion(t, score, designmodels.DesignCriterionReliability)
	wantMeasured := "retries 1/3 · idempotency keys 1/1 · failure notification yes · checked outputs 1/1"
	if reliability.Measured != wantMeasured {
		t.Errorf("expected %q, got %q", wantMeasured, reliability.Measured)
	}
	if !scoringTestHasNote(reliability, "no retry: nilRetry, negativeRetry") {
		t.Errorf("expected the no retry note, got %v", reliability.Notes)
	}
}

// T09 (E13, E14, E15)
func TestScoreVariantBestPracticeCountsCitedMustClaims(t *testing.T) {
	testCases := []struct {
		name          string
		claims        []researchmodels.Claim
		node          designmodels.SpecNode
		wantPoints    int
		wantMeasured  string
		wantMissing   []string
		wantNoteCount int
	}{
		{"rate_limit cite", []researchmodels.Claim{scoringTestMustClaim("C1", researchmodels.ClaimFacetBestPractice)},
			scoringTestNodeCiting("research://claims/C1"), 10000, "1 of 1 must claims are cited by the spec", []string{}, 0},
		{"rules cite", []researchmodels.Claim{scoringTestMustClaim("C2", researchmodels.ClaimFacetBestPractice)},
			scoringTestNodeCiting("", "keep it small, see research://claims/C2 for why"), 10000, "1 of 1 must claims are cited by the spec", []string{}, 0},
		{"C1 is not cited by C12", []researchmodels.Claim{scoringTestMustClaim("C1", researchmodels.ClaimFacetBestPractice), scoringTestMustClaim("C12", researchmodels.ClaimFacetBestPractice)},
			scoringTestNodeCiting("", "research://claims/C12"), 5000, "1 of 2 must claims are cited by the spec", []string{"C1"}, 0},
		{"rejected claim is not counted",
			[]researchmodels.Claim{{ID: "C1", Level: researchmodels.ClaimLevelMust, Status: researchmodels.ClaimStatusRejected}, scoringTestMustClaim("C2", researchmodels.ClaimFacetBestPractice)},
			scoringTestNodeCiting("research://claims/C2"), 10000, "1 of 1 must claims are cited by the spec", []string{}, 0},
		{"should claim is not counted",
			[]researchmodels.Claim{{ID: "C1", Level: researchmodels.ClaimLevelShould}, scoringTestMustClaim("C2", researchmodels.ClaimFacetBestPractice)},
			scoringTestNodeCiting(""), 0, "0 of 1 must claims are cited by the spec", []string{"C2"}, 0},
		{"duplicate id, first wins",
			[]researchmodels.Claim{scoringTestMustClaim("C1", researchmodels.ClaimFacetBestPractice), {ID: "C1", Level: researchmodels.ClaimLevelMust, Status: researchmodels.ClaimStatusRejected}},
			scoringTestNodeCiting("research://claims/C1"), 10000, "1 of 1 must claims are cited by the spec", []string{}, 0},
		{"no must claims",
			[]researchmodels.Claim{{ID: "C1", Level: researchmodels.ClaimLevelInfo}},
			scoringTestNodeCiting(""), 10000, "0 of 0 must claims are cited by the spec", []string{}, 1},
	}
	service := scoringTestDefaultService(t)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := scoringTestSpecWith([]designmodels.SpecNode{testCase.node}, nil)

			score := service.ScoreVariant(spec, nil, testCase.claims, nil)

			bestPractice := scoringTestCriterion(t, score, designmodels.DesignCriterionBestPractice)
			if bestPractice.Points != testCase.wantPoints || bestPractice.Measured != testCase.wantMeasured {
				t.Errorf("expected %d points and %q, got %d and %q", testCase.wantPoints, testCase.wantMeasured, bestPractice.Points, bestPractice.Measured)
			}
			if !reflect.DeepEqual(score.UnimplementedMustClaims, testCase.wantMissing) {
				t.Errorf("expected unimplemented %v, got %v", testCase.wantMissing, score.UnimplementedMustClaims)
			}
			if testCase.wantNoteCount == 1 && !scoringTestHasNote(bestPractice, "no must claims to implement") {
				t.Errorf("expected the no must claims note, got %v", bestPractice.Notes)
			}
		})
	}
}

// T25 (E19, E20, E22, E23, E24): claim matching is exact and strict.
func TestScoreVariantBestPracticeMatchesClaimsExactly(t *testing.T) {
	testCases := []struct {
		name        string
		claims      []researchmodels.Claim
		node        designmodels.SpecNode
		wantMissing []string
	}{
		{"empty status counts as not rejected", []researchmodels.Claim{{ID: "C1", Level: researchmodels.ClaimLevelMust}},
			scoringTestNodeCiting(""), []string{"C1"}},
		{"upper case level is not must", []researchmodels.Claim{{ID: "C1", Level: "MUST"}},
			scoringTestNodeCiting(""), []string{}},
		{"rate_limit with trailing text is not a cite", []researchmodels.Claim{scoringTestMustClaim("C14", researchmodels.ClaimFacetPlatform)},
			scoringTestNodeCiting("research://claims/C14 extra"), []string{"C14"}},
		{"citation with no id cites nothing", []researchmodels.Claim{scoringTestMustClaim("C1", researchmodels.ClaimFacetPlatform)},
			scoringTestNodeCiting("", "research://claims/"), []string{"C1"}},
		{"a letter after the id still cites it", []researchmodels.Claim{scoringTestMustClaim("C1", researchmodels.ClaimFacetPlatform)},
			scoringTestNodeCiting("", "research://claims/C1a"), []string{}},
	}
	service := scoringTestDefaultService(t)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := scoringTestSpecWith([]designmodels.SpecNode{testCase.node}, nil)

			score := service.ScoreVariant(spec, nil, testCase.claims, nil)

			if !reflect.DeepEqual(score.UnimplementedMustClaims, testCase.wantMissing) {
				t.Errorf("expected unimplemented %v, got %v", testCase.wantMissing, score.UnimplementedMustClaims)
			}
		})
	}
}

// scoringTestGateSpec builds fetch -> review -> send with an optional shortcut fetch -> send.
func scoringTestGateSpec(withShortcut bool) *designmodels.WorkflowSpec {
	edges := [][2]string{{"fetch", "review"}, {"review", "send"}}
	if withShortcut {
		edges = append(edges, [2]string{"fetch", "send"})
	}
	return scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "fetch", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "review", Kind: designmodels.NodeKindHuman},
		{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite},
	}, edges)
}

// T10 (E16, E17, E19)
func TestScoreVariantRiskTreatsASecondPathAroundTheHumanNodeAsUngated(t *testing.T) {
	service := scoringTestDefaultService(t)
	intent := scoringTestIntentWith()

	gated := service.ScoreVariant(scoringTestGateSpec(false), intent, nil, nil)
	bypassed := service.ScoreVariant(scoringTestGateSpec(true), intent, nil, nil)

	if len(gated.UngatedExternalWrites) != 0 {
		t.Errorf("expected send to be gated behind review, got %v", gated.UngatedExternalWrites)
	}
	if !reflect.DeepEqual(bypassed.UngatedExternalWrites, []string{"send"}) {
		t.Errorf("expected send to be ungated by the second path, got %v", bypassed.UngatedExternalWrites)
	}
	if got := scoringTestCriterion(t, bypassed, designmodels.DesignCriterionRiskCompliance).Points; got != 5000 {
		t.Errorf("expected 5000 risk points, got %d", got)
	}

	loneWrite := scoringTestSpecWith([]designmodels.SpecNode{{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite}}, nil)
	lone := service.ScoreVariant(loneWrite, intent, nil, nil)
	if !reflect.DeepEqual(lone.UngatedExternalWrites, []string{"send"}) {
		t.Errorf("expected a write with no incoming edge to be ungated, got %v", lone.UngatedExternalWrites)
	}

	ghostEdge := scoringTestGateSpec(false)
	ghostEdge.Edges = append(ghostEdge.Edges, [2]string{"fetch", "ghost"})
	ghost := service.ScoreVariant(ghostEdge, intent, nil, nil)
	if len(ghost.UngatedExternalWrites) != 0 {
		t.Errorf("expected the edge to an unknown node to be skipped, got %v", ghost.UngatedExternalWrites)
	}

	// An edge FROM an unknown node must not give `send` an incoming edge.
	fromGhost := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "fetch", Kind: designmodels.NodeKindTransform},
		{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite},
	}, [][2]string{{"ghost", "send"}})
	automaticIntent := scoringTestIntentWith()
	automaticIntent.Autonomy = intakemodels.AutonomyAutomatic
	fromGhostScore := service.ScoreVariant(fromGhost, automaticIntent, nil, nil)
	if !reflect.DeepEqual(fromGhostScore.UngatedExternalWrites, []string{"send"}) {
		t.Errorf("expected the edge from an unknown node to be skipped, got %v", fromGhostScore.UngatedExternalWrites)
	}
}

// T11 (E20, E21)
func TestScoreVariantRiskCountsAutonomyApprovalAsAGate(t *testing.T) {
	testCases := []struct {
		autonomy     intakemodels.AutonomyLevel
		wantUngated  []string
		wantMeasured string
	}{
		{intakemodels.AutonomyDraftOnly, []string{}, "1 of 1 external writes gated · 0 of 0 legal and platform must claims cited"},
		{intakemodels.AutonomyApproveEach, []string{}, "1 of 1 external writes gated · 0 of 0 legal and platform must claims cited"},
		{intakemodels.AutonomyApproveFirstRuns, []string{"send"}, "0 of 1 external writes gated · 0 of 0 legal and platform must claims cited"},
		{intakemodels.AutonomyAutomatic, []string{"send"}, "0 of 1 external writes gated · 0 of 0 legal and platform must claims cited"},
		{"", []string{"send"}, "0 of 1 external writes gated · 0 of 0 legal and platform must claims cited"},
		{"L9", []string{"send"}, "0 of 1 external writes gated · 0 of 0 legal and platform must claims cited"},
	}
	service := scoringTestDefaultService(t)
	spec := scoringTestSpecWith([]designmodels.SpecNode{{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite}}, nil)
	for _, testCase := range testCases {
		t.Run("autonomy "+string(testCase.autonomy), func(t *testing.T) {
			intent := scoringTestIntentWith()
			intent.Autonomy = testCase.autonomy

			score := service.ScoreVariant(spec, intent, nil, nil)

			if !reflect.DeepEqual(score.UngatedExternalWrites, testCase.wantUngated) {
				t.Errorf("expected ungated %v, got %v", testCase.wantUngated, score.UngatedExternalWrites)
			}
			if got := scoringTestCriterion(t, score, designmodels.DesignCriterionRiskCompliance).Measured; got != testCase.wantMeasured {
				t.Errorf("expected %q, got %q", testCase.wantMeasured, got)
			}
		})
	}
}

// T12 (E18)
func TestScoreVariantRiskWithNoStartNodeCountsWritesAsUngated(t *testing.T) {
	service := scoringTestDefaultService(t)
	spec := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "first", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "send", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite},
	}, [][2]string{{"first", "send"}, {"send", "first"}})

	score := service.ScoreVariant(spec, scoringTestIntentWith(), nil, nil)

	risk := scoringTestCriterion(t, score, designmodels.DesignCriterionRiskCompliance)
	if !reflect.DeepEqual(score.UngatedExternalWrites, []string{"send"}) {
		t.Errorf("expected send to be ungated, got %v", score.UngatedExternalWrites)
	}
	if !scoringTestHasNote(risk, "no start node, so no path can be proven gated") {
		t.Errorf("expected the no start node note, got %v", risk.Notes)
	}
}

// T26 (E25): only legal and platform must claims count toward compliance.
func TestScoreVariantRiskComplianceCountsOnlyLegalAndPlatformFacets(t *testing.T) {
	service := scoringTestDefaultService(t)
	claims := []researchmodels.Claim{
		scoringTestMustClaim("C1", researchmodels.ClaimFacetLegal),
		scoringTestMustClaim("C2", researchmodels.ClaimFacetPlatform),
		scoringTestMustClaim("C3", researchmodels.ClaimFacetBestPractice),
		scoringTestMustClaim("C4", "Legal"),
	}
	spec := scoringTestSpecWith([]designmodels.SpecNode{scoringTestNodeCiting("research://claims/C1", "research://claims/C3")}, nil)

	score := service.ScoreVariant(spec, scoringTestIntentWith(), claims, nil)

	risk := scoringTestCriterion(t, score, designmodels.DesignCriterionRiskCompliance)
	wantMeasured := "0 of 0 external writes gated · 1 of 2 legal and platform must claims cited"
	if risk.Measured != wantMeasured || risk.Points != 7500 {
		t.Errorf("expected %q with 7500 points, got %q with %d", wantMeasured, risk.Measured, risk.Points)
	}
}

// T27 (E26): a write that is itself a gate, or has a human block, is gated and adds no extra approval.
func TestScoreVariantRiskAndEffortTreatGateWritesAsGatedOnce(t *testing.T) {
	service := scoringTestDefaultService(t)
	intent := scoringTestIntentWith()
	spec := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "blockWrite", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite, Human: &designmodels.HumanGate{When: "always"}},
		{ID: "humanWrite", Kind: designmodels.NodeKindHuman, Effects: designmodels.NodeEffectExternalWrite},
	}, nil)

	score := service.ScoreVariant(spec, intent, nil, &sharedmodels.CostProjection{RunsPerMonth: 30})

	if len(score.UngatedExternalWrites) != 0 {
		t.Errorf("expected no ungated writes, got %v", score.UngatedExternalWrites)
	}
	if score.ApprovalsPerWeek != 14 {
		t.Errorf("expected 2 approvals per run x 30 runs x 7 / 30 = 14 per week, got %v", score.ApprovalsPerWeek)
	}
}

// T28 (E30): a cycle next to a separate start node ends, and writes in the cycle stay ungated.
func TestScoreVariantRiskEndsOnACycleWithAStartNode(t *testing.T) {
	service := scoringTestDefaultService(t)
	spec := scoringTestSpecWith([]designmodels.SpecNode{
		{ID: "start", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "loopA", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		{ID: "loopB", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite},
	}, [][2]string{{"start", "loopA"}, {"loopA", "loopB"}, {"loopB", "loopA"}})

	score := service.ScoreVariant(spec, scoringTestIntentWith(), nil, nil)

	if !reflect.DeepEqual(score.UngatedExternalWrites, []string{"loopB"}) {
		t.Errorf("expected loopB ungated, got %v", score.UngatedExternalWrites)
	}
}

// T29 (E31, E32): self loops, duplicate edges and duplicate node ids do not break the walk.
func TestScoreVariantRiskSurvivesSelfLoopsDuplicateEdgesAndDuplicateNodeIdentifiers(t *testing.T) {
	service := scoringTestDefaultService(t)
	spec := scoringTestGateSpec(false)
	spec.Edges = append(spec.Edges, [2]string{"send", "send"}, [2]string{"fetch", "review"})
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "fetch", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite})

	score := service.ScoreVariant(spec, scoringTestIntentWith(), nil, nil)

	if len(score.Criteria) != 6 {
		t.Fatalf("expected six criteria, got %d", len(score.Criteria))
	}
	for _, identifier := range score.UngatedExternalWrites {
		if identifier == "send" {
			t.Errorf("expected send to stay gated behind review, got %v", score.UngatedExternalWrites)
		}
	}
}

// T13 (E22 to E26)
func TestScoreVariantRunCostScalesAgainstTheBudget(t *testing.T) {
	testCases := []struct {
		name          string
		cost          *sharedmodels.CostProjection
		budget        float64
		wantPoints    int
		wantMeasured  string
		wantNote      string
		wantCostKnown bool
		wantMonthly   float64
	}{
		{"free", &sharedmodels.CostProjection{TotalUSDPerMonth: 0}, 5, 10000, "$0.00 per month against a $5.00 budget", "", true, 0},
		{"half the budget", &sharedmodels.CostProjection{TotalUSDPerMonth: 2.5}, 5, 7500, "$2.50 per month against a $5.00 budget", "", true, 2.5},
		{"exactly at budget", &sharedmodels.CostProjection{TotalUSDPerMonth: 5}, 5, 5000, "$5.00 per month against a $5.00 budget", "", true, 5},
		{"over budget", &sharedmodels.CostProjection{TotalUSDPerMonth: 7.5}, 5, 0, "$7.50 per month against a $5.00 budget", "", true, 7.5},
		{"stale prices", &sharedmodels.CostProjection{TotalUSDPerMonth: 2.5, PricesStale: true}, 5, 7500, "$2.50 per month against a $5.00 budget", "prices may be out of date", true, 2.5},
		{"no projection", nil, 5, 0, "run cost unknown", "run cost unknown: no cost projection", false, 0},
		{"zero budget", &sharedmodels.CostProjection{TotalUSDPerMonth: 1}, 0, 0, "$1.00 per month against a $0.00 budget", "intent has no monthly budget", true, 1},
		{"negative budget", &sharedmodels.CostProjection{TotalUSDPerMonth: 1}, -3, 0, "$1.00 per month against a $-3.00 budget", "intent has no monthly budget", true, 1},
	}
	service := scoringTestDefaultService(t)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := scoringTestIntentWith()
			intent.Budget.LLMUSDPerMonth = testCase.budget
			spec := scoringTestSpecWith([]designmodels.SpecNode{{ID: "node", Kind: designmodels.NodeKindTransform}}, nil)

			score := service.ScoreVariant(spec, intent, nil, testCase.cost)

			runCost := scoringTestCriterion(t, score, designmodels.DesignCriterionRunCost)
			if runCost.Points != testCase.wantPoints || score.CostKnown != testCase.wantCostKnown || score.MonthlyCostUSD != testCase.wantMonthly {
				t.Errorf("expected %d points, known %v, monthly %v; got %d, %v, %v",
					testCase.wantPoints, testCase.wantCostKnown, testCase.wantMonthly, runCost.Points, score.CostKnown, score.MonthlyCostUSD)
			}
			if runCost.Measured != testCase.wantMeasured {
				t.Errorf("expected measured %q, got %q", testCase.wantMeasured, runCost.Measured)
			}
			if testCase.wantNote != "" && !scoringTestHasNote(runCost, testCase.wantNote) {
				t.Errorf("expected note %q, got %v", testCase.wantNote, runCost.Notes)
			}
		})
	}
}

// scoringTestEffortSpec builds one human gate plus the given number of plain external writes.
func scoringTestEffortSpec(gateCount int, writeCount int) *designmodels.WorkflowSpec {
	nodes := []designmodels.SpecNode{}
	for position := 0; position < gateCount; position++ {
		nodes = append(nodes, designmodels.SpecNode{ID: "gate" + string(rune('A'+position)), Kind: designmodels.NodeKindHuman})
	}
	for position := 0; position < writeCount; position++ {
		nodes = append(nodes, designmodels.SpecNode{ID: "write" + string(rune('A'+position)), Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite})
	}
	return scoringTestSpecWith(nodes, nil)
}

// T14 (E20, E21, E27)
func TestScoreVariantHumanEffortCountsApprovalsPerWeek(t *testing.T) {
	testCases := []struct {
		name         string
		autonomy     intakemodels.AutonomyLevel
		gates        int
		writes       int
		runs         int
		wantWeekly   float64
		wantPoints   int
		wantMeasured string
	}{
		{"L3 one gate rounds to hundredths", intakemodels.AutonomyAutomatic, 1, 2, 10, 2.33, 8835, "2.33 approvals per week"},
		{"L1 counts every plain write", intakemodels.AutonomyApproveEach, 1, 2, 10, 7, 6500, "7.00 approvals per week"},
		{"L0 counts every plain write", intakemodels.AutonomyDraftOnly, 1, 2, 10, 7, 6500, "7.00 approvals per week"},
		{"blank autonomy counts like L1", "", 1, 2, 10, 7, 6500, "7.00 approvals per week"},
		{"L9 counts like L1", "L9", 1, 2, 10, 7, 6500, "7.00 approvals per week"},
		{"L2 counts gates only", intakemodels.AutonomyApproveFirstRuns, 1, 2, 10, 2.33, 8835, "2.33 approvals per week"},
		{"42 approvals per week gives 0", intakemodels.AutonomyAutomatic, 2, 0, 90, 42, 0, "42.00 approvals per week"},
	}
	service := scoringTestDefaultService(t)
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := scoringTestIntentWith()
			intent.Autonomy = testCase.autonomy

			score := service.ScoreVariant(scoringTestEffortSpec(testCase.gates, testCase.writes), intent, nil, &sharedmodels.CostProjection{RunsPerMonth: testCase.runs})

			effort := scoringTestCriterion(t, score, designmodels.DesignCriterionHumanEffort)
			if score.ApprovalsPerWeek != testCase.wantWeekly || effort.Points != testCase.wantPoints || !score.ApprovalsKnown {
				t.Errorf("expected %v per week and %d points, got %v and %d (known %v)",
					testCase.wantWeekly, testCase.wantPoints, score.ApprovalsPerWeek, effort.Points, score.ApprovalsKnown)
			}
			if effort.Measured != testCase.wantMeasured {
				t.Errorf("expected %q, got %q", testCase.wantMeasured, effort.Measured)
			}
		})
	}
}

// T15 (E22, E28)
func TestScoreVariantHumanEffortRecordsCanaryApprovalsAndUnknownRuns(t *testing.T) {
	service := scoringTestDefaultService(t)
	intent := scoringTestIntentWith()
	intent.Autonomy = intakemodels.AutonomyApproveFirstRuns
	intent.CanaryRuns = 10

	canary := service.ScoreVariant(scoringTestEffortSpec(0, 2), intent, nil, &sharedmodels.CostProjection{RunsPerMonth: 30})
	if canary.OneTimeApprovals != 20 || canary.ApprovalsPerWeek != 0 {
		t.Errorf("expected 20 one-time approvals and 0 per week, got %d and %v", canary.OneTimeApprovals, canary.ApprovalsPerWeek)
	}

	noGates := service.ScoreVariant(scoringTestEffortSpec(0, 0), intent, nil, nil)
	effort := scoringTestCriterion(t, noGates, designmodels.DesignCriterionHumanEffort)
	if effort.Points != 10000 || !noGates.ApprovalsKnown {
		t.Errorf("expected 10000 points and known approvals with nothing to approve, got %d and %v", effort.Points, noGates.ApprovalsKnown)
	}

	withGate := service.ScoreVariant(scoringTestEffortSpec(1, 0), intent, nil, nil)
	effort = scoringTestCriterion(t, withGate, designmodels.DesignCriterionHumanEffort)
	if effort.Points != 0 || withGate.ApprovalsKnown || effort.Measured != "approvals per week unknown" {
		t.Errorf("expected 0 points and unknown approvals, got %d, %v, %q", effort.Points, withGate.ApprovalsKnown, effort.Measured)
	}
	if !scoringTestHasNote(effort, "approvals per week unknown: runs per month unknown") {
		t.Errorf("expected the unknown runs note, got %v", effort.Notes)
	}
}

// T30 (E39, E40): zero runs give no approvals; a canary of 0 gives no one-time approvals.
func TestScoreVariantHumanEffortHandlesZeroRunsAndZeroCanaryRuns(t *testing.T) {
	service := scoringTestDefaultService(t)
	intent := scoringTestIntentWith()
	intent.Autonomy = intakemodels.AutonomyApproveFirstRuns
	intent.CanaryRuns = 0

	score := service.ScoreVariant(scoringTestEffortSpec(1, 2), intent, nil, &sharedmodels.CostProjection{RunsPerMonth: 0})

	effort := scoringTestCriterion(t, score, designmodels.DesignCriterionHumanEffort)
	if score.ApprovalsPerWeek != 0 || effort.Points != 10000 || !score.ApprovalsKnown {
		t.Errorf("expected 0 per week and 10000 points, got %v and %d", score.ApprovalsPerWeek, effort.Points)
	}
	if score.OneTimeApprovals != 0 {
		t.Errorf("expected 0 one-time approvals, got %d", score.OneTimeApprovals)
	}
}

// T30 (negative inputs): negative runs and negative canary runs count as zero.
func TestScoreVariantHumanEffortTreatsNegativeRunsAndNegativeCanaryRunsAsZero(t *testing.T) {
	service := scoringTestDefaultService(t)
	intent := scoringTestIntentWith()
	intent.Autonomy = intakemodels.AutonomyApproveFirstRuns
	intent.CanaryRuns = 10

	negativeRuns := service.ScoreVariant(scoringTestEffortSpec(1, 0), intent, nil, &sharedmodels.CostProjection{RunsPerMonth: -30})
	effort := scoringTestCriterion(t, negativeRuns, designmodels.DesignCriterionHumanEffort)
	if negativeRuns.ApprovalsPerWeek != 0 || effort.Points != 10000 {
		t.Errorf("expected 0 per week and 10000 points, got %v and %d", negativeRuns.ApprovalsPerWeek, effort.Points)
	}

	intent.CanaryRuns = -5
	negativeCanary := service.ScoreVariant(scoringTestEffortSpec(0, 2), intent, nil, &sharedmodels.CostProjection{RunsPerMonth: 30})
	if negativeCanary.OneTimeApprovals != 0 {
		t.Errorf("expected 0 one-time approvals, got %d", negativeCanary.OneTimeApprovals)
	}
}
