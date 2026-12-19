package verify_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
)

// holisticVerdictCriterionIDs are the intent criteria the verdict tests use.
var holisticVerdictCriterionIDs = []string{"SC1", "SC2"}

// holisticVerdictOutputIDs are the output ids the verdict tests' materials hold.
var holisticVerdictOutputIDs = []string{"ledger:1", "ledger:2", "ledger:3", "failure:" + holisticTestFailureRunID}

// holisticAnyReason marks a rejected verdict whose exact reason text the spec does not fix.
const holisticAnyReason = "*"

// holisticPassCriteria is SC1 and SC2 passing, as raw criteria entries.
const holisticPassCriteria = `{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`

// holisticRawVerdict joins raw criteria, risks and outputs entries into one verdict object.
func holisticRawVerdict(criteria string, risks string, outputs string) string {
	return `{"criteria":[` + criteria + `],"unstated_expectation_risks":[` + risks + `],"outputs":[` + outputs + `]}`
}

// holisticRawRisks returns count raw risk entries.
func holisticRawRisks(count int) string {
	risks := []string{}
	for index := 0; index < count; index++ {
		risks = append(risks, fmt.Sprintf(`{"risk":"risk %d","evidence":"e","output_ids":[]}`, index))
	}
	return strings.Join(risks, ",")
}

// holisticRawRating is one raw outputs[] entry rating outputID acceptable.
func holisticRawRating(outputID string) string {
	return `{"output_id":"` + outputID + `","acceptable":true,"reason":"fine"}`
}

// T10 (R12; E14, finder E24, E25): only the strict §4.5 shape is accepted, and the first failing rule is the reason.
func TestParseHolisticVerdictEnforcesTheStrictShape(t *testing.T) {
	longText := strings.Repeat("é", 1001)
	exactText := strings.Repeat("日", 1000)
	testCases := []struct {
		name           string
		verdict        string
		expectedReason string // "" means accepted
	}{
		{"all pass with no outputs", holisticRawVerdict(holisticPassCriteria, "", ""), ""},
		{"trailing whitespace is fine", holisticRawVerdict(holisticPassCriteria, "", "") + "\n \t", ""},
		{"a failure output id is an output", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":"","output_ids":["failure:`+holisticTestFailureRunID+`"]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", holisticRawRating("failure:"+holisticTestFailureRunID)), ""},
		{"evidence of exactly 1000 multi-byte runes", holisticRawVerdict(`{"id":"SC1","verdict":"fail","evidence":"`+exactText+`","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), ""},
		{"20 risks", holisticRawVerdict(holisticPassCriteria, holisticRawRisks(20), ""), ""},
		{"unknown top-level key", `{"criteria":[` + holisticPassCriteria + `],"unstated_expectation_risks":[],"outputs":[],"score":3}`, `unknown key "score"`},
		{"missing outputs key", `{"criteria":[` + holisticPassCriteria + `],"unstated_expectation_risks":[]}`, "outputs"},
		{"criteria null", `{"criteria":null,"unstated_expectation_risks":[],"outputs":[]}`, holisticAnyReason},
		{"verdict not in the enum", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"great","evidence":"x","output_ids":[]}`, "", ""), "criteria[1].verdict must be pass, warn, fail or unknown"},
		{"verdict in the wrong case", holisticRawVerdict(`{"id":"SC1","verdict":"Pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), "criteria[0].verdict must be pass, warn, fail or unknown"},
		{"verdict as a number", holisticRawVerdict(`{"id":"SC1","verdict":1,"evidence":"","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), holisticAnyReason},
		{"extra criterion key", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":"","output_ids":[],"score":1},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), holisticAnyReason},
		{"missing criterion key", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":""},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), holisticAnyReason},
		{"criterion is not an object", holisticRawVerdict(`"SC1",{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), holisticAnyReason},
		{"missing SC2", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), "criteria is missing SC2"},
		{"SC1 twice", holisticRawVerdict(holisticPassCriteria+`,{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), "SC1"},
		{"SC9 is not a criterion", holisticRawVerdict(holisticPassCriteria+`,{"id":"SC9","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), `criteria[2].id "SC9" is not a success criterion`},
		{"blank evidence on fail", holisticRawVerdict(`{"id":"SC1","verdict":"fail","evidence":"","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), "criteria[0].evidence is required for verdict fail"},
		{"whitespace evidence on warn", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"warn","evidence":"  ","output_ids":[]}`, "", ""), "criteria[1].evidence is required for verdict warn"},
		{"blank evidence on unknown", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":"","output_ids":[]},{"id":"SC2","verdict":"unknown","evidence":"","output_ids":[]}`, "", ""), "criteria[1].evidence is required for verdict unknown"},
		{"evidence of 1001 runes", holisticRawVerdict(`{"id":"SC1","verdict":"fail","evidence":"`+longText+`","output_ids":[]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), holisticAnyReason},
		{"rating reason of 1001 runes", holisticRawVerdict(holisticPassCriteria, "", `{"output_id":"ledger:1","acceptable":true,"reason":"`+longText+`"}`), holisticAnyReason},
		{"risk evidence of 1001 runes", holisticRawVerdict(holisticPassCriteria, `{"risk":"r","evidence":"`+longText+`","output_ids":[]}`, ""), holisticAnyReason},
		{"rated output not in the materials", holisticRawVerdict(holisticPassCriteria, "", holisticRawRating("ledger:1")+","+holisticRawRating("ledger:2")+","+holisticRawRating("ledger:3")+","+holisticRawRating("failure:"+holisticTestFailureRunID)+","+holisticRawRating("ledger:99")), `outputs[4].output_id "ledger:99" was not in the materials`},
		{"criterion cites an unknown output", holisticRawVerdict(`{"id":"SC1","verdict":"pass","evidence":"","output_ids":["ledger:42"]},{"id":"SC2","verdict":"pass","evidence":"","output_ids":[]}`, "", ""), "ledger:42"},
		{"risk cites an unknown output", holisticRawVerdict(holisticPassCriteria, `{"risk":"r","evidence":"e","output_ids":["ledger:42"]}`, ""), "ledger:42"},
		{"an output rated twice", holisticRawVerdict(holisticPassCriteria, "", holisticRawRating("ledger:1")+","+holisticRawRating("ledger:1")), holisticAnyReason},
		{"acceptable as a string", holisticRawVerdict(holisticPassCriteria, "", `{"output_id":"ledger:1","acceptable":"yes","reason":"fine"}`), holisticAnyReason},
		{"21 risks", holisticRawVerdict(holisticPassCriteria, holisticRawRisks(21), ""), holisticAnyReason},
		{"blank risk", holisticRawVerdict(holisticPassCriteria, `{"risk":" ","evidence":"e","output_ids":[]}`, ""), "unstated_expectation_risks[0].risk is required"},
		{"null", `null`, holisticAnyReason},
		{"top-level array", `[]`, holisticAnyReason},
		{"empty text", ``, holisticAnyReason},
		{"trailing text", holisticRawVerdict(holisticPassCriteria, "", "") + " thanks", holisticAnyReason},
		{"two objects", holisticRawVerdict(holisticPassCriteria, "", "") + holisticRawVerdict(holisticPassCriteria, "", ""), holisticAnyReason},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := verify.ParseHolisticVerdict([]byte(testCase.verdict), holisticVerdictCriterionIDs, holisticVerdictOutputIDs)

			if testCase.expectedReason == "" {
				if err != nil {
					t.Errorf("expected the verdict to be accepted, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected the verdict to be rejected")
			}
			if testCase.expectedReason != holisticAnyReason && !strings.Contains(err.Error(), testCase.expectedReason) {
				t.Errorf("expected the reason to contain %q, got %q", testCase.expectedReason, err.Error())
			}
		})
	}

	t.Run("a valid verdict comes back in intent order", func(t *testing.T) {
		verdictJSON := holisticRawVerdict(
			`{"id":"SC2","verdict":"warn","evidence":"2 of 3 drafts use slang","output_ids":["ledger:2"]},{"id":"SC1","verdict":"pass","evidence":"","output_ids":["ledger:1"]}`,
			`{"risk":"user expects no emoji","evidence":"ledger:3 uses emoji","output_ids":["ledger:3"]}`,
			holisticRawRating("ledger:1")+`,{"output_id":"ledger:2","acceptable":false,"reason":"slang"}`,
		)

		verdict, err := verify.ParseHolisticVerdict([]byte(verdictJSON), holisticVerdictCriterionIDs, holisticVerdictOutputIDs)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedCriteria := []types.HolisticCriterionVerdict{
			{ID: "SC1", Status: sharedmodels.CheckStatusPass, Evidence: "", OutputIDs: []string{"ledger:1"}},
			{ID: "SC2", Status: sharedmodels.CheckStatusWarn, Evidence: "2 of 3 drafts use slang", OutputIDs: []string{"ledger:2"}},
		}
		if !reflect.DeepEqual(verdict.Criteria, expectedCriteria) {
			t.Errorf("expected %+v, got %+v", expectedCriteria, verdict.Criteria)
		}
		expectedRisks := []types.UnstatedExpectationRisk{{Risk: "user expects no emoji", Evidence: "ledger:3 uses emoji", OutputIDs: []string{"ledger:3"}}}
		if !reflect.DeepEqual(verdict.Risks, expectedRisks) {
			t.Errorf("expected %+v, got %+v", expectedRisks, verdict.Risks)
		}
		expectedOutputs := []types.HolisticOutputRating{{OutputID: "ledger:1", Acceptable: true, Reason: "fine"}, {OutputID: "ledger:2", Acceptable: false, Reason: "slang"}}
		if !reflect.DeepEqual(verdict.Outputs, expectedOutputs) {
			t.Errorf("expected %+v, got %+v", expectedOutputs, verdict.Outputs)
		}
	})
}

// T11 (R12, D06): the embedded schema is strict everywhere, and the rubric is the §4.1 text.
func TestHolisticVerdictSchemaIsStrict(t *testing.T) {
	schema := map[string]any{}

	err := json.Unmarshal(assets.HolisticVerdictSchemaJSON, &schema)

	if err != nil {
		t.Fatalf("the schema is not JSON: %v", err)
	}
	holisticCheckStrictObjects(t, "root", schema)
	required, _ := schema["required"].([]any)
	if !reflect.DeepEqual(required, []any{"criteria", "unstated_expectation_risks", "outputs"}) {
		t.Errorf("expected the three top-level keys required, got %v", required)
	}
	if !strings.Contains(string(assets.HolisticVerdictSchemaJSON), `"enum": ["pass", "warn", "fail", "unknown"]`) {
		t.Errorf("expected the verdict enum pass, warn, fail, unknown")
	}
	if strings.TrimSpace(assets.HolisticJudgeRubric) == "" || !strings.HasPrefix(assets.HolisticJudgeRubric, "# Holistic judge rubric (Forge L4)") {
		t.Errorf("expected the §4.1 rubric, got %q", assets.HolisticJudgeRubric)
	}
	if !strings.Contains(assets.HolisticJudgeRubric, "- unknown: the materials hold no evidence either way. Never guess a pass.") {
		t.Errorf("expected the rubric to define unknown")
	}
}

// holisticCheckStrictObjects checks every object node has additionalProperties false and requires exactly its properties.
func holisticCheckStrictObjects(t *testing.T, location string, node map[string]any) {
	t.Helper()

	if node["type"] == "object" {
		if !isJSONFalse(node["additionalProperties"]) {
			t.Errorf("%s: additionalProperties must be false", location)
		}
		properties, _ := node["properties"].(map[string]any)
		required, _ := node["required"].([]any)
		propertyNames := []string{}
		for name := range properties {
			propertyNames = append(propertyNames, name)
		}
		requiredNames := []string{}
		for _, name := range required {
			requiredNames = append(requiredNames, fmt.Sprint(name))
		}
		sort.Strings(propertyNames)
		sort.Strings(requiredNames)
		if !reflect.DeepEqual(propertyNames, requiredNames) {
			t.Errorf("%s: required %v must equal the properties %v", location, requiredNames, propertyNames)
		}
		for name, child := range properties {
			if childNode, isObject := child.(map[string]any); isObject {
				holisticCheckStrictObjects(t, location+"."+name, childNode)
			}
		}
	}
	if items, isObject := node["items"].(map[string]any); isObject {
		holisticCheckStrictObjects(t, location+"[]", items)
	}
}

// T15 (R16, R18; E20, E21, E22, E27, finder E39, E40): a valid verdict becomes the L4 layer with notes in §4.6 order.
func TestJudgeSimulationMapsTheVerdictToTheL4Layer(t *testing.T) {
	slangEvidence := "2 of 3 drafts use slang (ledger:2)"
	emojiRisk := holisticTestRisk{Risk: "user expects no emoji", Evidence: "ledger:3 uses emoji", OutputIDs: []string{"ledger:3"}}
	riskNote := "unstated expectation risk: user expects no emoji (ledger:3 uses emoji)"
	evidence300 := strings.Repeat("é", 300)
	evidence301 := strings.Repeat("é", 301)
	evidence500 := strings.Repeat("日", 500)
	testCases := []struct {
		name             string
		verdict          holisticTestVerdict
		fellBack         bool
		removeGaps       bool
		expectedStatus   sharedmodels.CheckStatus
		expectedCriteria []verifymodels.CriterionResult
		expectedNotes    []string
	}{
		{
			name: "pass and warn with one risk",
			verdict: holisticTestVerdict{
				Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "warn", Evidence: slangEvidence, OutputIDs: []string{"ledger:2"}}},
				Risks:    []holisticTestRisk{emojiRisk},
			},
			expectedStatus:   sharedmodels.CheckStatusWarn,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC2", Status: sharedmodels.CheckStatusWarn, Note: slangEvidence}},
			expectedNotes:    []string{riskNote, holisticNoAgreementNote},
		},
		{
			name:             "all pass without risks keeps pass evidence out of the notes",
			verdict:          holisticTestVerdict{Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass", Evidence: "no duplicates"}, {ID: "SC2", Verdict: "pass"}}},
			expectedStatus:   sharedmodels.CheckStatusPass,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC2", Status: sharedmodels.CheckStatusPass}},
			expectedNotes:    []string{holisticNoAgreementNote},
		},
		{
			name:             "all pass with a risk is warn",
			verdict:          holisticTestVerdict{Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "pass"}}, Risks: []holisticTestRisk{emojiRisk}},
			expectedStatus:   sharedmodels.CheckStatusWarn,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC2", Status: sharedmodels.CheckStatusPass}},
			expectedNotes:    []string{riskNote, holisticNoAgreementNote},
		},
		{
			name:             "a fail makes the layer fail",
			verdict:          holisticTestVerdict{Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "fail", Evidence: "ledger:1 and ledger:2 are the same post"}, {ID: "SC2", Verdict: "pass"}}},
			expectedStatus:   sharedmodels.CheckStatusFail,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusFail, Note: "ledger:1 and ledger:2 are the same post"}, {ID: "SC2", Status: sharedmodels.CheckStatusPass}},
			expectedNotes:    []string{holisticNoAgreementNote},
		},
		{
			name:             "unknown outranks the warn of a risk",
			verdict:          holisticTestVerdict{Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "unknown", Evidence: "no draft was shown"}}, Risks: []holisticTestRisk{emojiRisk}},
			expectedStatus:   sharedmodels.CheckStatusUnknown,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC2", Status: sharedmodels.CheckStatusUnknown, Note: "no draft was shown"}},
			expectedNotes:    []string{riskNote, holisticNoAgreementNote},
		},
		{
			name:             "evidence of exactly 300 runes is kept whole",
			verdict:          holisticTestVerdict{Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "warn", Evidence: evidence300}, {ID: "SC2", Verdict: "pass"}}},
			expectedStatus:   sharedmodels.CheckStatusWarn,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusWarn, Note: evidence300}, {ID: "SC2", Status: sharedmodels.CheckStatusPass}},
			expectedNotes:    []string{holisticNoAgreementNote},
		},
		{
			name:             "evidence of 301 runes is cut to 300 with an ellipsis",
			verdict:          holisticTestVerdict{Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "warn", Evidence: evidence301}, {ID: "SC2", Verdict: "pass"}}},
			expectedStatus:   sharedmodels.CheckStatusWarn,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusWarn, Note: strings.Repeat("é", 299) + "…"}, {ID: "SC2", Status: sharedmodels.CheckStatusPass}},
			expectedNotes:    []string{holisticNoAgreementNote},
		},
		{
			name:             "evidence of 500 runes is cut to 300 with an ellipsis",
			verdict:          holisticTestVerdict{Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "fail", Evidence: evidence500}}},
			expectedStatus:   sharedmodels.CheckStatusFail,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC2", Status: sharedmodels.CheckStatusFail, Note: strings.Repeat("日", 299) + "…"}},
			expectedNotes:    []string{holisticNoAgreementNote},
		},
		{
			name: "fallback and missing gaps add notes 2 and 4 in order",
			verdict: holisticTestVerdict{
				Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "warn", Evidence: slangEvidence}},
				Risks:    []holisticTestRisk{emojiRisk},
			},
			fellBack:         true,
			removeGaps:       true,
			expectedStatus:   sharedmodels.CheckStatusWarn,
			expectedCriteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC2", Status: sharedmodels.CheckStatusWarn, Note: slangEvidence}},
			expectedNotes:    []string{riskNote, holisticFallbackNote, holisticMissingGapsNote, holisticNoAgreementNote},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			holisticWriteStandardProject(t, memoryStore)
			if testCase.removeGaps {
				if err := memoryStore.DeleteFile("runs/current/work/research/gaps.json"); err != nil {
					t.Fatalf("could not delete gaps.json: %v", err)
				}
			}
			usage := types.Usage{Model: "judge-model", InputTokens: 7}
			answer := holisticJudgeAnswer{verdict: holisticEncodeVerdict(t, testCase.verdict), modelFamily: judgeadapters.ModelFamilyOpenAI, usage: usage}
			if testCase.fellBack {
				answer.fellBack = true
				answer.modelFamily = judgeadapters.ModelFamilyAnthropic
			}
			rig := newHolisticRigOnStore(memoryStore, memoryStore, answer)

			outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if outcome.Layer.Status != testCase.expectedStatus {
				t.Errorf("expected status %q, got %q", testCase.expectedStatus, outcome.Layer.Status)
			}
			if !reflect.DeepEqual(outcome.Layer.Criteria, testCase.expectedCriteria) {
				t.Errorf("expected criteria %+v, got %+v", testCase.expectedCriteria, outcome.Layer.Criteria)
			}
			if !reflect.DeepEqual(outcome.Layer.Notes, testCase.expectedNotes) {
				t.Errorf("expected notes %q, got %q", testCase.expectedNotes, outcome.Layer.Notes)
			}
			if outcome.FellBack != testCase.fellBack || outcome.ModelFamily != answer.modelFamily {
				t.Errorf("expected fell back %v from %q, got %v from %q", testCase.fellBack, answer.modelFamily, outcome.FellBack, outcome.ModelFamily)
			}
			if outcome.Attempts != 1 || outcome.RecordPath != holisticTestRecordPath || !reflect.DeepEqual(outcome.Usage, usage) {
				t.Errorf("expected 1 attempt, record %q and the judge usage, got %d, %q, %+v", holisticTestRecordPath, outcome.Attempts, outcome.RecordPath, outcome.Usage)
			}
			for _, criterion := range outcome.Layer.Criteria {
				if utf8.RuneCountInString(criterion.Note) > 300 {
					t.Errorf("%s: note longer than 300 runes", criterion.ID)
				}
			}
		})
	}
}

// holisticAgreementCase builds a ledger of ledgerCount lines, ratings and labels for one agreement case.
type holisticAgreementCase struct {
	name              string
	ledgerCount       int
	ratings           []holisticTestRating
	labels            []types.HumanLabel
	expectedValue     *float64
	expectedNote      string
	expectedAgreement map[string]any
}

// holisticRatings rates ledger:1 … ledger:count; the lines in rejected are not acceptable.
func holisticRatings(count int, rejected map[int]bool) []holisticTestRating {
	ratings := []holisticTestRating{}
	for line := 1; line <= count; line++ {
		ratings = append(ratings, holisticTestRating{OutputID: fmt.Sprintf("ledger:%d", line), Acceptable: !rejected[line], Reason: "r"})
	}
	return ratings
}

// holisticLabels labels ledger:1 … ledger:count; the lines in rejected get a thumbs-down.
func holisticLabels(count int, rejected map[int]bool) []types.HumanLabel {
	labels := []types.HumanLabel{}
	for line := 1; line <= count; line++ {
		labels = append(labels, types.HumanLabel{OutputID: fmt.Sprintf("ledger:%d", line), Accepted: !rejected[line]})
	}
	return labels
}

// holisticRejectedRange returns the lines first … last as a set.
func holisticRejectedRange(first int, last int) map[int]bool {
	lines := map[int]bool{}
	for line := first; line <= last; line++ {
		lines[line] = true
	}
	return lines
}

// holisticFloat returns a pointer to value.
func holisticFloat(value float64) *float64 {
	return &value
}

// T16 (R17; E23, E24, finder E38): agreement compares the first label of each rated output, rounds to 2 decimals,
// and is nil (unknown) when nothing can be compared.
func TestJudgeHumanAgreementCountsOnlyComparedLabels(t *testing.T) {
	sevenOfEightLabels := holisticLabels(8, map[int]bool{6: true, 7: true, 8: true})
	sevenOfEightLabels = append(sevenOfEightLabels,
		types.HumanLabel{OutputID: "ledger:6", Accepted: true},
		types.HumanLabel{OutputID: "failure:" + holisticTestFailureRunID, Accepted: true},
		types.HumanLabel{OutputID: "ledger:42", Accepted: false},
	)
	testCases := []holisticAgreementCase{
		{
			name: "7 of 8 match, a duplicate and 2 unrated labels are ignored", ledgerCount: 8,
			ratings: holisticRatings(8, map[int]bool{7: true, 8: true}), labels: sevenOfEightLabels,
			expectedValue: holisticFloat(0.88), expectedNote: "judge–human agreement 0.88 over 8 labelled outputs",
			expectedAgreement: map[string]any{"compared": float64(8), "both_accept": float64(5), "both_reject": float64(2), "judge_accept_human_reject": float64(1), "judge_reject_human_accept": float64(0), "value": 0.88},
		},
		{
			name: "each cell of the 2x2 table counts once", ledgerCount: 4,
			ratings: holisticRatings(4, map[int]bool{2: true, 4: true}), labels: holisticLabels(4, map[int]bool{2: true, 3: true}),
			expectedValue: holisticFloat(0.5), expectedNote: "judge–human agreement 0.50 over 4 labelled outputs",
			expectedAgreement: map[string]any{"compared": float64(4), "both_accept": float64(1), "both_reject": float64(1), "judge_accept_human_reject": float64(1), "judge_reject_human_accept": float64(1), "value": 0.5},
		},
		{
			name: "no labels", ledgerCount: 3, ratings: holisticRatings(3, nil), labels: nil,
			expectedNote:      holisticNoAgreementNote,
			expectedAgreement: map[string]any{"compared": float64(0), "both_accept": float64(0), "both_reject": float64(0), "judge_accept_human_reject": float64(0), "judge_reject_human_accept": float64(0), "value": nil},
		},
		{
			name: "labels only on outputs the judge did not rate", ledgerCount: 3, ratings: holisticRatings(2, nil),
			labels:       []types.HumanLabel{{OutputID: "ledger:3", Accepted: true}, {OutputID: "failure:" + holisticTestFailureRunID, Accepted: false}},
			expectedNote: holisticNoAgreementNote,
		},
		{
			name: "1 of 3 rounds to 0.33", ledgerCount: 3, ratings: holisticRatings(3, nil), labels: holisticLabels(3, map[int]bool{2: true, 3: true}),
			expectedValue: holisticFloat(0.33), expectedNote: "judge–human agreement 0.33 over 3 labelled outputs",
		},
		{
			name: "2 of 3 rounds to 0.67", ledgerCount: 3, ratings: holisticRatings(3, nil), labels: holisticLabels(3, map[int]bool{3: true}),
			expectedValue: holisticFloat(0.67), expectedNote: "judge–human agreement 0.67 over 3 labelled outputs",
		},
		{
			name: "57 of 200 is 0.285 and rounds half up to 0.29", ledgerCount: 200, ratings: holisticRatings(200, nil), labels: holisticLabels(200, holisticRejectedRange(58, 200)),
			expectedValue: holisticFloat(0.29), expectedNote: "judge–human agreement 0.29 over 200 labelled outputs",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			holisticWriteProjectWithLedger(t, memoryStore, testCase.ledgerCount)
			verdict := holisticEncodeVerdict(t, holisticTestVerdict{
				Criteria: []holisticTestCriterion{{ID: "SC1", Verdict: "pass"}, {ID: "SC2", Verdict: "pass"}},
				Outputs:  testCase.ratings,
			})
			rig := newHolisticRigOnStore(memoryStore, memoryStore, holisticVerdictAnswer(verdict))
			rig.labels.labels = testCase.labels

			outcome, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			holisticExpectAgreementValue(t, outcome.Layer.JudgeHumanAgreement, testCase.expectedValue)
			notes := outcome.Layer.Notes
			if len(notes) == 0 || notes[len(notes)-1] != testCase.expectedNote {
				t.Errorf("expected the last note %q, got %q", testCase.expectedNote, notes)
			}
			if testCase.expectedAgreement == nil {
				return
			}
			record, _ := holisticReadRecord(t, memoryStore)
			if agreement := holisticObjectField(t, record, "agreement"); !reflect.DeepEqual(agreement, testCase.expectedAgreement) {
				t.Errorf("expected record agreement %#v, got %#v", testCase.expectedAgreement, agreement)
			}
		})
	}
}

// holisticExpectAgreementValue compares an agreement pointer with the expected one (nil means unknown).
func holisticExpectAgreementValue(t *testing.T, actual *float64, expected *float64) {
	t.Helper()

	if expected == nil {
		if actual != nil {
			t.Errorf("expected no agreement, got %v", *actual)
		}
		return
	}
	if actual == nil {
		t.Fatalf("expected agreement %v, got nil", *expected)
	}
	if *actual != *expected {
		t.Errorf("expected agreement %v, got %v", *expected, *actual)
	}
}
