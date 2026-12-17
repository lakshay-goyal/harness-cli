package bench_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// scorecardMetricsRecallFor builds the recall check of one requirement.
func scorecardMetricsRecallFor(fields []string, phrases []string) sharedmodels.HiddenRequirement {
	return sharedmodels.HiddenRequirement{ID: "H1", Recall: sharedmodels.PersonaRecall{Fields: fields, ContainsAny: phrases}}
}

// T01 (R15, D10): a rate keeps its parts, and its value is nil when the denominator is 0.
func TestNewScorecardRateIsNilForZeroDenominator(t *testing.T) {
	scorecardTestRequireRate(t, "3/4", bench.NewScorecardRate(3, 4), 3, 4)
	scorecardTestRequireRate(t, "0/0", bench.NewScorecardRate(0, 0), 0, 0)
	scorecardTestRequireRate(t, "0/2", bench.NewScorecardRate(0, 2), 0, 2)
	if bench.NewScorecardRate(0, 2).Value == nil {
		t.Errorf("0/2 must have a value of 0, not nil")
	}
}

// T02 (R06, E14, E15, E17, E18): recall reads the lower-cased JSON of the listed intent fields only.
func TestHiddenRequirementRecalledUsesListedIntentFields(t *testing.T) {
	crmIntent := testutil.NewJobSearchIntent()
	crmIntent.Inputs = []intakemodels.NamedSource{{Name: "crm", Value: "HubSpot CRM"}, {Name: "preferences", Settings: map[string]any{"remote": "Required"}}}
	htmlIntent := testutil.NewJobSearchIntent()
	htmlIntent.Constraints = []string{"<weekend>"}
	unicodeIntent := testutil.NewJobSearchIntent()
	unicodeIntent.Constraints = []string{"Über limits"}
	testCases := []struct {
		name         string
		intent       *intakemodels.IntentContract
		requirement  sharedmodels.HiddenRequirement
		expectRecall bool
	}{
		{"case-insensitive phrase in a listed field", crmIntent, scorecardMetricsRecallFor([]string{"inputs"}, []string{"hubspot"}), true},
		{"upper-case phrase is lower-cased too", crmIntent, scorecardMetricsRecallFor([]string{"inputs"}, []string{"HUBSPOT"}), true},
		{"phrase inside a nested settings object", crmIntent, scorecardMetricsRecallFor([]string{"inputs"}, []string{"required"}), true},
		{"no HTML escaping of angle brackets", htmlIntent, scorecardMetricsRecallFor([]string{"constraints"}, []string{"<weekend>"}), true},
		{"unicode text matches as written", unicodeIntent, scorecardMetricsRecallFor([]string{"constraints"}, []string{"über"}), true},
		{"phrase only in an unlisted field", crmIntent, scorecardMetricsRecallFor([]string{"constraints"}, []string{"hubspot"}), false},
		{"listed field that is absent from the intent", crmIntent, scorecardMetricsRecallFor([]string{"assumptions"}, []string{"hubspot"}), false},
		{"any of several phrases is enough", crmIntent, scorecardMetricsRecallFor([]string{"inputs"}, []string{"salesforce", "hubspot"}), true},
		{"nil intent recalls nothing", nil, scorecardMetricsRecallFor([]string{"inputs"}, []string{"hubspot"}), false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intentFields, err := bench.IntentFieldsForRecall(testCase.intent)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}

			recalled := bench.HiddenRequirementRecalled(testCase.requirement, intentFields)

			if recalled != testCase.expectRecall {
				t.Errorf("expected recalled=%v, got %v", testCase.expectRecall, recalled)
			}
		})
	}
}

// T03 (R08, E16, E21): found is per must-catch gap, matched is per Forge gap, text is request + " " + practice, any case.
func TestMustCatchGapMatchingIsCaseInsensitive(t *testing.T) {
	mustCatchGap := benchmodels.BenchGap{ID: "MG1", Keywords: []string{"über", "terms of service"}}
	otherMustCatchGap := benchmodels.BenchGap{ID: "MG2", Keywords: []string{"rate limit"}}
	testCases := []struct {
		name        string
		forgeGaps   []researchmodels.Gap
		expectFound bool
	}{
		{"unicode keyword against upper-case text", []researchmodels.Gap{scorecardTestGap("G1", researchmodels.GapSeverityMust, "ÜBER limits", "")}, true},
		{"keyword in what the request says", []researchmodels.Gap{scorecardTestGap("G1", researchmodels.GapSeverityMust, "Check the Terms Of Service", "")}, true},
		{"keyword in what practice says", []researchmodels.Gap{scorecardTestGap("G1", researchmodels.GapSeverityMust, "post hourly", "The TERMS OF SERVICE forbid it")}, true},
		{"a should gap counts for recall", []researchmodels.Gap{scorecardTestGap("G1", researchmodels.GapSeverityShould, "terms of service", "")}, true},
		{"no gap matches", []researchmodels.Gap{scorecardTestGap("G1", researchmodels.GapSeverityMust, "post hourly", "spam")}, false},
		{"no Forge gaps at all", []researchmodels.Gap{}, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			found := bench.MustCatchGapFound(mustCatchGap, testCase.forgeGaps)

			if found != testCase.expectFound {
				t.Errorf("expected found=%v, got %v", testCase.expectFound, found)
			}
		})
	}
	t.Run("one Forge gap can match several must-catch gaps", func(t *testing.T) {
		forgeGap := scorecardTestGap("G1", researchmodels.GapSeverityMust, "terms of service", "and the rate limit")
		if !bench.ForgeGapMatchesAny(forgeGap, []benchmodels.BenchGap{mustCatchGap, otherMustCatchGap}) {
			t.Errorf("expected the gap to match")
		}
		if !bench.MustCatchGapFound(mustCatchGap, []researchmodels.Gap{forgeGap}) || !bench.MustCatchGapFound(otherMustCatchGap, []researchmodels.Gap{forgeGap}) {
			t.Errorf("expected both must-catch gaps to be found by the one Forge gap")
		}
	})
	t.Run("a Forge gap matching none of the must-catch gaps is a false alarm", func(t *testing.T) {
		forgeGap := scorecardTestGap("G1", researchmodels.GapSeverityMust, "post hourly", "spam")
		if bench.ForgeGapMatchesAny(forgeGap, []benchmodels.BenchGap{mustCatchGap, otherMustCatchGap}) {
			t.Errorf("expected no match")
		}
		if bench.ForgeGapMatchesAny(forgeGap, []benchmodels.BenchGap{}) {
			t.Errorf("expected no match against no must-catch gaps")
		}
	})
}

// T23 (R06, R08, E16, E19): a blank phrase or keyword is skipped, because "" is inside every text.
func TestBlankPhrasesAndKeywordsNeverMatch(t *testing.T) {
	intentFields, err := bench.IntentFieldsForRecall(testutil.NewJobSearchIntent())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	forgeGaps := []researchmodels.Gap{scorecardTestGap("G1", researchmodels.GapSeverityMust, "post hourly", "spam")}

	blankPhraseRecalled := bench.HiddenRequirementRecalled(scorecardMetricsRecallFor([]string{"goal"}, []string{""}), intentFields)
	blankKeywordFound := bench.MustCatchGapFound(benchmodels.BenchGap{ID: "MG1", Keywords: []string{""}}, forgeGaps)
	blankKeywordMatched := bench.ForgeGapMatchesAny(forgeGaps[0], []benchmodels.BenchGap{{ID: "MG1", Keywords: []string{""}}})
	emptyTextMatched := bench.MustCatchGapFound(benchmodels.BenchGap{ID: "MG1", Keywords: []string{"terms"}}, []researchmodels.Gap{scorecardTestGap("G2", researchmodels.GapSeverityMust, "", "")})
	realPhraseAfterBlank := bench.HiddenRequirementRecalled(scorecardMetricsRecallFor([]string{"goal"}, []string{"", "backend"}), intentFields)

	if blankPhraseRecalled || blankKeywordFound || blankKeywordMatched || emptyTextMatched {
		t.Errorf("blank phrases and keywords must never match, got recalled=%v found=%v matched=%v emptyText=%v",
			blankPhraseRecalled, blankKeywordFound, blankKeywordMatched, emptyTextMatched)
	}
	if !realPhraseAfterBlank {
		t.Errorf("a real phrase next to a blank one must still match")
	}
}

// T04 (R07, R14, E26, E27): questions are counted by type, wall time is last minus first.
func TestCountQuestionEventsAndEventWallTime(t *testing.T) {
	start := testutil.FixedTime
	events := []types.Event{
		scorecardTestEvent(start, eventadapters.EventTypeRunStarted),
		scorecardTestEvent(start.Add(time.Minute), eventadapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(2*time.Minute), eventadapters.EventTypeAnswer),
		scorecardTestEvent(start.Add(3*time.Minute), eventadapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(14*time.Minute+59*time.Second), eventadapters.EventTypeRunFinished),
	}

	wallTime, hasEvents := bench.EventWallTime(events)
	singleWallTime, singleHasEvents := bench.EventWallTime(events[:1])
	_, noneHasEvents := bench.EventWallTime([]types.Event{})

	if bench.CountQuestionEvents(events) != 2 || bench.CountQuestionEvents([]types.Event{}) != 0 {
		t.Errorf("expected 2 questions and 0 for no events, got %d", bench.CountQuestionEvents(events))
	}
	if !hasEvents || wallTime != 899*time.Second {
		t.Errorf("expected 899s, got %v (%v)", wallTime, hasEvents)
	}
	if !singleHasEvents || singleWallTime != 0 {
		t.Errorf("one event must give 0s and true, got %v (%v)", singleWallTime, singleHasEvents)
	}
	if noneHasEvents {
		t.Errorf("no events must give false")
	}
}

// T04 (R14, E26): a wall time under 15 minutes is within the target; exactly 15 minutes is not.
func TestScoreRunWallTimeTargetIsUnderFifteenMinutes(t *testing.T) {
	testCases := []struct {
		name          string
		lastEventAt   time.Duration
		expectWithin  bool
		expectSeconds float64
	}{
		{"899 seconds", 14*time.Minute + 59*time.Second, true, 899},
		{"900 seconds", 15 * time.Minute, false, 900},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newScorecardTestWorld()
			world.addCompleteTask(t, scorecardTestTaskID)
			scorecardTestSeedEvents(t, world.taskStore(scorecardTestTaskID), []types.Event{
				scorecardTestEvent(testutil.FixedTime, eventadapters.EventTypeRunStarted),
				scorecardTestEvent(testutil.FixedTime.Add(testCase.lastEventAt), eventadapters.EventTypeRunFinished),
			})

			scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
			if row.WallSeconds != testCase.expectSeconds || row.WithinLatencyTarget != testCase.expectWithin {
				t.Errorf("expected %v s within=%v, got %v s within=%v", testCase.expectSeconds, testCase.expectWithin, row.WallSeconds, row.WithinLatencyTarget)
			}
		})
	}
}

// T05 (R11, E15): verified needs a pass verdict and an L4 layer of pass or warn.
func TestIsForgeVerifiedNeedsPassVerdictAndL4(t *testing.T) {
	reportWith := func(verdict string, l4Status sharedmodels.CheckStatus, hasL4 bool) *verifymodels.VerifyReport {
		layers := map[string]verifymodels.LayerResult{verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass}}
		if hasL4 {
			layers[verifymodels.LayerL4] = verifymodels.LayerResult{Status: l4Status}
		}
		return &verifymodels.VerifyReport{Verdict: verdict, Layers: layers}
	}
	testCases := []struct {
		name           string
		report         *verifymodels.VerifyReport
		expectVerified bool
	}{
		{"pass with L4 pass", reportWith(verifymodels.VerdictPass, sharedmodels.CheckStatusPass, true), true},
		{"pass with warnings and L4 warn", reportWith(verifymodels.VerdictPassWithWarnings, sharedmodels.CheckStatusWarn, true), true},
		{"pass without an L4 layer", reportWith(verifymodels.VerdictPass, "", false), false},
		{"pass with L4 fail", reportWith(verifymodels.VerdictPass, sharedmodels.CheckStatusFail, true), false},
		{"pass with L4 unknown", reportWith(verifymodels.VerdictPass, sharedmodels.CheckStatusUnknown, true), false},
		{"fail verdict", reportWith(verifymodels.VerdictFail, sharedmodels.CheckStatusPass, true), false},
		{"blocked verdict", reportWith(verifymodels.VerdictBlocked, sharedmodels.CheckStatusPass, true), false},
		{"error verdict", reportWith(verifymodels.VerdictError, sharedmodels.CheckStatusPass, true), false},
		{"no report", nil, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			verified := bench.IsForgeVerified(testCase.report)

			if verified != testCase.expectVerified {
				t.Errorf("expected verified=%v, got %v", testCase.expectVerified, verified)
			}
		})
	}
}

// T06 (R10, E18, E28): a variant counts as emitted with a variant.json, and as valid with attempts 1 and a passing lint.
func TestSpecValidityCountsFirstEmitPassesOnly(t *testing.T) {
	type seededVariant struct {
		letter   string
		attempts int
		lintMode int
	}
	testCases := []struct {
		name            string
		variants        []seededVariant
		expectedValid   int
		expectedEmitted int
	}{
		{"b needed two attempts and c is absent", []seededVariant{{"a", 1, scorecardTestLintPassed}, {"b", 2, scorecardTestLintPassed}}, 1, 2},
		{"a missing lint.json is not valid", []seededVariant{{"a", 1, scorecardTestLintMissing}}, 0, 1},
		{"a failed lint is not valid", []seededVariant{{"a", 1, scorecardTestLintFailed}}, 0, 1},
		{"zero attempts is not a valid first emit", []seededVariant{{"a", 0, scorecardTestLintPassed}}, 0, 1},
		{"variants a and c without b", []seededVariant{{"a", 1, scorecardTestLintPassed}, {"c", 1, scorecardTestLintPassed}}, 2, 2},
		{"no variants at all", []seededVariant{}, 0, 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newScorecardTestWorld()
			world.addTask(scorecardTestNewTask(scorecardTestTaskID))
			store := world.taskStore(scorecardTestTaskID)
			scorecardTestSeedState(t, store, 1, "")
			scorecardTestSeedEvents(t, store, scorecardTestStandardEvents())
			for _, variant := range testCase.variants {
				scorecardTestSeedVariant(t, store, variant.letter, variant.attempts, variant.lintMode)
			}

			scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
			scorecardTestRequireRate(t, "spec validity", row.SpecValidity, testCase.expectedValid, testCase.expectedEmitted)
		})
	}
}

// scorecardMetricsScoredRow builds a scored row for the headline tests.
func scorecardMetricsScoredRow(taskID string, difficulty string) benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{TaskID: taskID, Difficulty: difficulty, Status: benchmodels.ScorecardTaskScored}
}

// T07 (R13, R15, D10, D11): the §4.2 worked example, with a blocked row that must be ignored.
func TestBuildScorecardHeadlineSumsScoredTasks(t *testing.T) {
	taskA := scorecardMetricsScoredRow("a", benchmodels.BenchDifficultyEasy)
	taskA.HiddenRequirementRecall = bench.NewScorecardRate(2, 3)
	taskA.QuestionsAsked = 4
	taskA.GapRecall = bench.NewScorecardRate(1, 1)
	taskA.GapPrecision = bench.NewScorecardRate(1, 2)
	taskA.CitationSupport = bench.NewScorecardRate(9, 10)
	taskA.SpecValidity = bench.NewScorecardRate(2, 3)
	taskA.Verified = true
	taskA.OracleChecks = bench.NewScorecardRate(2, 2)
	taskA.OracleSuccess = true
	taskA.CostUSD = 1.42
	taskA.WallSeconds = 690
	taskA.WithinLatencyTarget = true
	taskB := scorecardMetricsScoredRow("b", benchmodels.BenchDifficultyHard)
	taskB.HiddenRequirementRecall = bench.NewScorecardRate(1, 1)
	taskB.QuestionsAsked = 0
	taskB.GapRecall = bench.NewScorecardRate(0, 0)
	taskB.GapPrecision = bench.NewScorecardRate(0, 0)
	taskB.CitationSupport = bench.NewScorecardRate(4, 4)
	taskB.SpecValidity = bench.NewScorecardRate(3, 3)
	taskB.Verified = true
	taskB.OracleChecks = bench.NewScorecardRate(1, 2)
	taskB.OracleSuccess = false
	taskB.FalsePass = true
	taskB.CostUSD = 0.98
	taskB.WallSeconds = 960
	blockedRow := benchmodels.ScorecardTask{
		TaskID: "c", Difficulty: benchmodels.BenchDifficultyEasy, Status: benchmodels.ScorecardTaskInfraBlocked,
		HiddenRequirementRecall: bench.NewScorecardRate(9, 9), QuestionsAsked: 9, CostUSD: 50, WallSeconds: 99999, Verified: true,
	}

	headline := bench.BuildScorecardHeadline([]benchmodels.ScorecardTask{taskA, taskB, blockedRow})

	if headline.TasksScored != 2 {
		t.Errorf("expected 2 tasks scored, got %d", headline.TasksScored)
	}
	scorecardTestRequireRate(t, "recall", headline.HiddenRequirementRecall, 3, 4)
	scorecardTestRequireRate(t, "question efficiency", headline.QuestionEfficiency, 3, 4)
	scorecardTestRequireRate(t, "gap recall", headline.GapRecall, 1, 1)
	scorecardTestRequireRate(t, "gap precision", headline.GapPrecision, 1, 2)
	scorecardTestRequireRate(t, "citations", headline.CitationSupportRate, 13, 14)
	scorecardTestRequireRate(t, "spec validity", headline.SpecValidityRate, 5, 6)
	scorecardTestRequireRate(t, "verified", headline.VerifiedRate, 2, 2)
	scorecardTestRequireRate(t, "oracle success", headline.OracleSuccessRate, 1, 2)
	scorecardTestRequireRate(t, "false pass", headline.FalsePassRate, 1, 2)
	scorecardTestRequireRate(t, "latency (easy tasks)", headline.LatencyTargetMetRate, 1, 1)
	if headline.TotalCostUSD < 2.399 || headline.TotalCostUSD > 2.401 || headline.MeanCostUSD < 1.199 || headline.MeanCostUSD > 1.201 {
		t.Errorf("expected total 2.40 and mean 1.20, got %v and %v", headline.TotalCostUSD, headline.MeanCostUSD)
	}
	if headline.MeanWallMinutes < 13.74 || headline.MeanWallMinutes > 13.76 || headline.MaxWallMinutes < 15.99 || headline.MaxWallMinutes > 16.01 {
		t.Errorf("expected mean 13.75 and max 16.0 minutes, got %v and %v", headline.MeanWallMinutes, headline.MaxWallMinutes)
	}
}

// T07 (R15, D10): with no scored task every rate is n/a and every mean is 0.
func TestBuildScorecardHeadlineWithNoScoredTasksHasNilRates(t *testing.T) {
	blockedRow := benchmodels.ScorecardTask{TaskID: "c", Status: benchmodels.ScorecardTaskInfraBlocked}

	headline := bench.BuildScorecardHeadline([]benchmodels.ScorecardTask{blockedRow})

	if headline.TasksScored != 0 || headline.MeanCostUSD != 0 || headline.MeanWallMinutes != 0 || headline.MaxWallMinutes != 0 || headline.TotalCostUSD != 0 {
		t.Errorf("expected zero means, got %+v", headline)
	}
	scorecardTestRequireRate(t, "verified", headline.VerifiedRate, 0, 0)
	scorecardTestRequireRate(t, "recall", headline.HiddenRequirementRecall, 0, 0)
	scorecardTestRequireRate(t, "latency", headline.LatencyTargetMetRate, 0, 0)
}

// ablationAppliedEvent is one ablation_applied event naming the ablation (S75 §4.2).
func ablationAppliedEvent(name string) types.Event {
	data := `{"ablation":"` + name + `","description":"switched off for the test"}`
	return types.Event{At: testutil.FixedTime, RunID: "run-1", Type: "ablation_applied", Data: []byte(data), SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// ablationEventWithData is one ablation_applied event with raw data.
func ablationEventWithData(data string) types.Event {
	return types.Event{At: testutil.FixedTime, RunID: "run-1", Type: "ablation_applied", Data: []byte(data), SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// T23 (S75 R25, D11, E19, E20; finder E37): TaskAblationFromEvents reads the ablation_applied events: none gives
// no name and no problem; one or two equal events give the name; an unknown name, data that does not decode and two
// events that disagree give a problem (the text after "unknown_ablation:") and no name. Other event types are ignored.
func TestTaskAblationFromEventsReadsTheAblationAppliedEvent(t *testing.T) {
	runStarted := scorecardTestEvent(testutil.FixedTime, eventadapters.EventTypeRunStarted)
	testCases := []struct {
		name            string
		events          []types.Event
		expectedName    string
		expectedProblem string
	}{
		{name: "no events", events: nil},
		{name: "no ablation event", events: []types.Event{runStarted, scorecardTestEvent(testutil.FixedTime, eventadapters.EventTypeQuestion)}},
		{name: "one no-research event", events: []types.Event{ablationAppliedEvent("no-research"), runStarted}, expectedName: "no-research"},
		{name: "two equal l1-only events", events: []types.Event{ablationAppliedEvent("l1-only"), runStarted, ablationAppliedEvent("l1-only")}, expectedName: "l1-only"},
		{name: "two different events (E20)", events: []types.Event{ablationAppliedEvent("l1-only"), ablationAppliedEvent("no-research")}, expectedProblem: "conflicting"},
		{name: "unknown name (E20)", events: []types.Event{ablationAppliedEvent("no-tests")}, expectedProblem: "no-tests"},
		{name: "upper-case name is unknown", events: []types.Event{ablationAppliedEvent("L1-Only")}, expectedProblem: "L1-Only"},
		{name: "data that is not JSON", events: []types.Event{ablationEventWithData(`{not json`)}, expectedProblem: "undecodable"},
		{name: "data that is a list", events: []types.Event{ablationEventWithData(`["l1-only"]`)}, expectedProblem: "undecodable"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			name, problem := bench.TaskAblationFromEvents(testCase.events)

			if name != testCase.expectedName || problem != testCase.expectedProblem {
				t.Errorf("expected (%q, %q), got (%q, %q)", testCase.expectedName, testCase.expectedProblem, name, problem)
			}
		})
	}
}

// ablationVerifyReport is a verify report with the verdict, mandatory layers and an optional L4 status ("" = no L4).
func ablationVerifyReport(verdict string, l4Status sharedmodels.CheckStatus, mandatoryLayers ...string) *verifymodels.VerifyReport {
	layers := map[string]verifymodels.LayerResult{verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass}, verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass}}
	if l4Status != "" {
		layers[verifymodels.LayerL4] = verifymodels.LayerResult{Status: l4Status}
	}
	return &verifymodels.VerifyReport{SchemaVersion: 1, Verdict: verdict, MandatoryLayers: mandatoryLayers, Layers: layers}
}

// T24 (S75 R26, D09, E17; finder E38): an l1-only task is verified against its own mandatory set (not empty, nothing
// above L1) with the basis ablated_mandatory_layers; a blank or no-research ablation uses S66 R11 with full_ladder.
func TestIsForgeVerifiedForAblationUsesTheOwnMandatorySet(t *testing.T) {
	testCases := []struct {
		name             string
		report           *verifymodels.VerifyReport
		ablation         string
		expectedVerified bool
		expectedBasis    string
	}{
		{name: "l1-only pass on L0 L1", report: ablationVerifyReport(verifymodels.VerdictPass, "", "L0", "L1"), ablation: "l1-only",
			expectedVerified: true, expectedBasis: "ablated_mandatory_layers"},
		{name: "l1-only pass_with_warnings on the fast path L0 (E17)", report: ablationVerifyReport(verifymodels.VerdictPassWithWarnings, "", "L0"), ablation: "l1-only",
			expectedVerified: true, expectedBasis: "ablated_mandatory_layers"},
		{name: "l1-only with the full ladder list", report: ablationVerifyReport(verifymodels.VerdictPass, sharedmodels.CheckStatusPass, "L0", "L1", "L2", "L3", "L4"), ablation: "l1-only"},
		{name: "l1-only with L2 in the list", report: ablationVerifyReport(verifymodels.VerdictPass, "", "L0", "L2"), ablation: "l1-only"},
		{name: "l1-only with an empty list (finder E38)", report: ablationVerifyReport(verifymodels.VerdictPass, ""), ablation: "l1-only"},
		{name: "l1-only with a nil list", report: &verifymodels.VerifyReport{Verdict: verifymodels.VerdictPass}, ablation: "l1-only"},
		{name: "l1-only fail", report: ablationVerifyReport(verifymodels.VerdictFail, "", "L0", "L1"), ablation: "l1-only"},
		{name: "l1-only blocked", report: ablationVerifyReport(verifymodels.VerdictBlocked, "", "L0", "L1"), ablation: "l1-only"},
		{name: "l1-only no report", report: nil, ablation: "l1-only"},
		{name: "blank with L4 pass", report: ablationVerifyReport(verifymodels.VerdictPass, sharedmodels.CheckStatusPass, "L0", "L1", "L2", "L3", "L4"), ablation: "",
			expectedVerified: true, expectedBasis: "full_ladder"},
		{name: "blank without L4", report: ablationVerifyReport(verifymodels.VerdictPass, "", "L0", "L1"), ablation: ""},
		{name: "no-research with L4 warn", report: ablationVerifyReport(verifymodels.VerdictPassWithWarnings, sharedmodels.CheckStatusWarn, "L0", "L1", "L2", "L3", "L4"), ablation: "no-research",
			expectedVerified: true, expectedBasis: "full_ladder"},
		{name: "no-research without L4", report: ablationVerifyReport(verifymodels.VerdictPass, "", "L0", "L1"), ablation: "no-research"},
		{name: "blank no report", report: nil, ablation: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			verified, basis := bench.IsForgeVerifiedForAblation(testCase.report, testCase.ablation)

			if verified != testCase.expectedVerified || basis != testCase.expectedBasis {
				t.Errorf("expected (%t, %q), got (%t, %q)", testCase.expectedVerified, testCase.expectedBasis, verified, basis)
			}
			if testCase.ablation != "l1-only" && verified != bench.IsForgeVerified(testCase.report) {
				t.Errorf("expected S66 R11 unchanged for ablation %q", testCase.ablation)
			}
		})
	}
}

// ablationScoredTask is a scored scorecard row with an ablation.
func ablationScoredTask(taskID string, ablation string) benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{TaskID: taskID, Status: benchmodels.ScorecardTaskScored, Ablation: ablation}
}

// T25 (S75 R27, Q12; finder E39): CommonAblation and the headline carry the ablation every scored task shares,
// "mixed" when they differ (a blank next to a name is mixed), and blank when none has one; blocked rows do not count.
func TestBuildScorecardHeadlineCarriesTheCommonAblation(t *testing.T) {
	blockedRow := benchmodels.ScorecardTask{TaskID: "t9", Status: benchmodels.ScorecardTaskInfraBlocked, Ablation: "no-research"}
	testCases := []struct {
		name     string
		tasks    []benchmodels.ScorecardTask
		expected string
	}{
		{name: "shared l1-only", tasks: []benchmodels.ScorecardTask{ablationScoredTask("t1", "l1-only"), ablationScoredTask("t2", "l1-only")}, expected: "l1-only"},
		{name: "two names are mixed", tasks: []benchmodels.ScorecardTask{ablationScoredTask("t1", "l1-only"), ablationScoredTask("t2", "no-research")}, expected: "mixed"},
		{name: "a blank next to a name is mixed (finder E39)", tasks: []benchmodels.ScorecardTask{ablationScoredTask("t1", ""), ablationScoredTask("t2", "no-research")}, expected: "mixed"},
		{name: "none has one", tasks: []benchmodels.ScorecardTask{ablationScoredTask("t1", ""), ablationScoredTask("t2", "")}, expected: ""},
		{name: "zero tasks", tasks: nil, expected: ""},
		{name: "a blocked row does not count", tasks: []benchmodels.ScorecardTask{ablationScoredTask("t1", "l1-only"), blockedRow}, expected: "l1-only"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			common := bench.CommonAblation(testCase.tasks)
			headline := bench.BuildScorecardHeadline(testCase.tasks)

			if common != testCase.expected || headline.Ablation != testCase.expected {
				t.Errorf("expected %q, got CommonAblation %q and headline %q", testCase.expected, common, headline.Ablation)
			}
		})
	}
}

// NIT: must_ask and must_not_ask are read from the question events so scoring reports missed and unwanted questions.
func TestMustAskFindingsReadsQuestionEvents(t *testing.T) {
	events := []types.Event{
		{Type: eventadapters.EventTypeQuestion, Data: json.RawMessage(`{"question_id":"inputs","text":"Source?"}`)},
		{Type: eventadapters.EventTypeQuestion, Data: json.RawMessage(`{"question_id":"accounts","text":"Accounts?"}`)},
	}
	task := &benchmodels.BenchTask{MustAsk: []string{"inputs", "schedule"}, MustNotAsk: []string{"owner_timezone", "accounts"}}

	missed, askedNot := bench.MustAskFindings(task, events)

	if !reflect.DeepEqual(missed, []string{"schedule"}) || !reflect.DeepEqual(askedNot, []string{"accounts"}) {
		t.Errorf("missed = %v askedNot = %v, want [schedule] and [accounts]", missed, askedNot)
	}
	if ids := bench.QuestionIDs(events); !reflect.DeepEqual(ids, []string{"inputs", "accounts"}) {
		t.Errorf("question ids = %v", ids)
	}
}
