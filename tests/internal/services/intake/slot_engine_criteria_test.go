package intake_test

import (
	"reflect"
	"testing"

	"harness_cli/internal/models/intakemodels"
)

// slotEngineIntentWithCriteria builds an intent that holds only success criteria.
func slotEngineIntentWithCriteria(criteria ...intakemodels.SuccessCriterion) *intakemodels.IntentContract {
	return &intakemodels.IntentContract{SuccessCriteria: criteria}
}

// slotEngineVagueReason is the reason text of a vague_term finding (§4.7).
func slotEngineVagueReason(term string) string {
	return `uses the vague term "` + term + `"; give a measurable threshold or check it with a judge rubric`
}

// T25 (R14, E21, E23)
func TestFindUntestableCriteriaReportsEachRule(t *testing.T) {
	cases := []struct {
		name       string
		criterion  intakemodels.SuccessCriterion
		wantCode   string
		wantTerm   string
		wantReason string
	}{
		{"empty text", slotEngineCriterion("SC1", "   ", "deterministic", ""), "empty_text", "", "has no text"},
		{"missing check", slotEngineCriterion("SC1", "digest has 5 items", "", ""), "missing_check", "", "has no check; use deterministic, judge or simulated-clock"},
		{"unknown check", slotEngineCriterion("SC1", "digest has 5 items", "manual", ""), "unknown_check", "", `check "manual" is not one of deterministic, judge, simulated-clock`},
		{"judge without rubric", slotEngineCriterion("SC1", "tone is on brand", "judge", ""), "judge_without_rubric", "", "uses a judge but names no rubric"},
		{"vague term with deterministic", slotEngineCriterion("SC1", "posts are high quality", "deterministic", ""), "vague_term", "high quality", slotEngineVagueReason("high quality")},
		{"hyphenated vague term", slotEngineCriterion("SC1", "User-Friendly digest", "deterministic", ""), "vague_term", "user friendly", slotEngineVagueReason("user friendly")},
	}
	engine := slotEngineNewEngine(t)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			found := engine.FindUntestableCriteria(slotEngineIntentWithCriteria(testCase.criterion))

			want := []intakemodels.UntestableCriterion{{ID: "SC1", Code: testCase.wantCode, Term: testCase.wantTerm, Reason: testCase.wantReason}}
			if !reflect.DeepEqual(found, want) {
				t.Errorf("found = %+v\nwant %+v", found, want)
			}
		})
	}
	t.Run("blank id uses the original index", func(t *testing.T) {
		intent := slotEngineIntentWithCriteria(
			slotEngineCriterion("SC0", "digest has 5 items", "deterministic", ""),
			slotEngineCriterion("SC1", "digest has 6 items", "deterministic", ""),
			slotEngineCriterion("", "digest has 7 items", "", ""),
		)

		found := engine.FindUntestableCriteria(intent)

		if len(found) != 1 || found[0].ID != "success_criteria[2]" || found[0].Code != "missing_check" {
			t.Errorf("found = %+v", found)
		}
	})
}

// T26 (R14, E22, E25)
func TestFindUntestableCriteriaAcceptsMeasurableAndRubricBackedCriteria(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineIntentWithCriteria(
		slotEngineCriterion("SC1", "the digest is posted before 08:30 every weekday", "deterministic", ""),
		slotEngineCriterion("SC2", "the digest holds at most 5 items", "deterministic", ""),
		slotEngineCriterion("SC3", "posts sound professional", "judge", "rubric/voice.md"),
		slotEngineCriterion("SC4", "the job runs again after 24 hours", "simulated-clock", ""),
		slotEngineCriterion("SC5", "goodness of fit is an F1 above 0.8", "deterministic", ""),
		slotEngineCriterion("SC6", "Qualität ist gut", "judge", "rubric/quality.md"),
		slotEngineCriterion("SC7", "Qualität ist 98 Prozent", "deterministic", ""),
	)

	found := engine.FindUntestableCriteria(intent)

	if len(found) != 0 {
		t.Errorf("nothing should be reported: %+v", found)
	}
}

// T27 (R14, E24, E26)
func TestUntestableCriteriaReturnsTheIDsInIntentOrder(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineIntentWithCriteria(
		slotEngineCriterion("SC1", "digest has 5 items", "deterministic", ""),
		slotEngineCriterion("SC2", "", "deterministic", ""),
		slotEngineCriterion("SC3", "digest has 6 items", "deterministic", ""),
		slotEngineCriterion("SC4", "digest has 7 items", "", ""),
	)

	ids := engine.UntestableCriteria(intent)

	if !reflect.DeepEqual(ids, []string{"SC2", "SC4"}) {
		t.Errorf("ids = %v", ids)
	}
	if len(engine.UntestableCriteria(nil)) != 0 || len(engine.FindUntestableCriteria(nil)) != 0 {
		t.Errorf("nil intent must give an empty list")
	}
	if len(engine.UntestableCriteria(slotEngineNewIntent())) != 0 {
		t.Errorf("no criteria must give an empty list")
	}
}

// T37 (E12, E14, E15: how words are split)
func TestFindUntestableCriteriaSplitsWordsOnEveryNonLetterAndDigit(t *testing.T) {
	cases := []struct {
		name     string
		text     string
		wantTerm string
	}{
		{"underscore splits words", "the user_friendly digest", "user friendly"},
		{"comma between words", "posts are high, quality", "high quality"},
		{"line break between words", "posts are high\nquality", "high quality"},
		{"trailing dot on etc", "uses sheets etc.", "etc"},
		{"upper case", "THE DIGEST IS FAST", "fast"},
	}
	engine := slotEngineNewEngine(t)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			found := engine.FindUntestableCriteria(slotEngineIntentWithCriteria(slotEngineCriterion("SC1", testCase.text, "deterministic", "")))

			if len(found) != 1 || found[0].Term != testCase.wantTerm {
				t.Errorf("found = %+v, want term %q", found, testCase.wantTerm)
			}
		})
	}
}

// T38 (E16: several terms in one text)
func TestFindUntestableCriteriaReportsTheFirstTermInCatalogOrder(t *testing.T) {
	engine := slotEngineNewEngine(t)
	criterion := slotEngineCriterion("SC1", "it is good and also high quality", "deterministic", "")

	found := engine.FindUntestableCriteria(slotEngineIntentWithCriteria(criterion))

	if len(found) != 1 || found[0].Term != "high quality" {
		t.Errorf("found = %+v", found)
	}
}

// T39 (E17, E18, E19)
func TestFindUntestableCriteriaCheckExemptionsAreExact(t *testing.T) {
	cases := []struct {
		name      string
		criterion intakemodels.SuccessCriterion
		wantCode  string
	}{
		{"simulated-clock gets no vague term exemption", slotEngineCriterion("SC1", "it runs fast", "simulated-clock", ""), "vague_term"},
		{"check with other case", slotEngineCriterion("SC1", "it runs", "Judge", "rubric/x.md"), "unknown_check"},
		{"check with spaces", slotEngineCriterion("SC1", "it runs", " judge ", "rubric/x.md"), "unknown_check"},
		{"rubric of spaces", slotEngineCriterion("SC1", "tone is on brand", "judge", "   "), "judge_without_rubric"},
		{"blank text before missing rubric", slotEngineCriterion("SC1", " ", "judge", ""), "empty_text"},
		{"judge with rubric keeps vague term", slotEngineCriterion("SC1", "it runs fast", "judge", "rubric/speed.md"), ""},
	}
	engine := slotEngineNewEngine(t)
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			found := engine.FindUntestableCriteria(slotEngineIntentWithCriteria(testCase.criterion))

			if testCase.wantCode == "" {
				if len(found) != 0 {
					t.Errorf("found = %+v, want none", found)
				}
				return
			}
			if len(found) != 1 || found[0].Code != testCase.wantCode {
				t.Errorf("found = %+v, want code %s", found, testCase.wantCode)
			}
		})
	}
}

// T40 (E21: duplicate criterion ids are reported one by one)
func TestFindUntestableCriteriaReportsDuplicateIDsSeparately(t *testing.T) {
	engine := slotEngineNewEngine(t)
	intent := slotEngineIntentWithCriteria(
		slotEngineCriterion("SC1", "", "deterministic", ""),
		slotEngineCriterion("SC1", "digest has 5 items", "", ""),
	)

	found := engine.FindUntestableCriteria(intent)

	if len(found) != 2 || found[0].Code != "empty_text" || found[1].Code != "missing_check" {
		t.Errorf("found = %+v", found)
	}
	if !reflect.DeepEqual(engine.UntestableCriteria(intent), []string{"SC1", "SC1"}) {
		t.Errorf("ids = %v", engine.UntestableCriteria(intent))
	}
}
