package prompteradapters_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// personaRulesTestRequireInvalid stops the test unless err is an exit-2 ErrPersonaInvalid, and returns it.
func personaRulesTestRequireInvalid(t *testing.T, err error) *bencherrors.ErrPersonaInvalid {
	t.Helper()
	var personaInvalid *bencherrors.ErrPersonaInvalid
	if !errors.As(err, &personaInvalid) {
		t.Fatalf("expected *apperrors.ErrPersonaInvalid, got %T: %v", err, err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
	return personaInvalid
}

// personaRulesTestWithRequirement returns the job-search persona with its first hidden requirement changed.
func personaRulesTestWithRequirement(change func(requirement *sharedmodels.HiddenRequirement)) *sharedmodels.Persona {
	persona := personaTestJobSearchPersona()
	change(&persona.HiddenRequirements[0])
	return persona
}

// personaRulesTestTouchedIDs returns the ids of the requirements a question touches.
func personaRulesTestTouchedIDs(persona *sharedmodels.Persona, question sharedmodels.Question) []string {
	touchedIDs := []string{}
	for _, requirement := range prompteradapters.TouchedRequirements(persona, question) {
		touchedIDs = append(touchedIDs, requirement.ID)
	}
	return touchedIDs
}

// T11 (R08, E15, E16, E30, edge E23): each of rules 1–9 refuses the persona with its exact §4.5 reason.
func TestCheckPersonaRejectsEachBrokenRule(t *testing.T) {
	noRequirements := personaTestJobSearchPersona()
	noRequirements.HiddenRequirements = nil
	duplicateID := personaTestJobSearchPersona()
	duplicateID.HiddenRequirements[1].ID = "H1"
	badID := personaTestJobSearchPersona()
	badID.ID = "Career Switcher"
	blankName := personaTestJobSearchPersona()
	blankName.Name = " "
	blankDefaultAnswer := personaTestJobSearchPersona()
	blankDefaultAnswer.DefaultFreeTextAnswer = ""
	testCases := []struct {
		name              string
		persona           *sharedmodels.Persona
		expectedPersonaID string
		expectedReason    string
	}{
		{"nil persona", nil, "", "persona is missing"},
		{"id with capitals and a space", badID, "Career Switcher", "id must match [a-z0-9][a-z0-9-]*"},
		{"blank name", blankName, "career-switcher", "name is blank"},
		{"blank default free-text answer", blankDefaultAnswer, "career-switcher", "default_free_text_answer is blank"},
		{"no hidden requirements", noRequirements, "career-switcher", "a persona needs at least one hidden requirement"},
		{"requirement id H0", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.ID = "H0" }), "career-switcher", `hidden requirement 1 id "H0" must be H1, H2 …`},
		{"duplicate requirement id", duplicateID, "career-switcher", `hidden requirement id "H1" appears twice`},
		{"blank text", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Text = "" }), "career-switcher", "H1.text is blank"},
		{"blank answer", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Answer = "  " }), "career-switcher", "H1.answer is blank"},
		{"answer too long", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Answer = strings.Repeat("a", 65537) }), "career-switcher", "H1.answer is longer than 65536 bytes"},
		{"no slot and no keyword", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Slots = nil; requirement.Keywords = nil }), "career-switcher", "H1 needs a slot or a keyword"},
		{"blank slot", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Slots = []string{"preferences", "  "} }), "career-switcher", "H1 has a blank slot"},
		{"punctuation-only keyword", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Keywords = []string{"remote", "!!!"} }), "career-switcher", "H1 has a blank keyword"},
		{"whitespace-only keyword", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Keywords = []string{"   "} }), "career-switcher", "H1 has a blank keyword"},
		{"confirm maybe", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Confirm = "maybe" }), "career-switcher", "H1.confirm must be yes, no or blank"},
		{"unknown recall field", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) {
			requirement.Recall.Fields = []string{"constraints", "signature"}
		}), "career-switcher", `H1.recall.fields has unknown field "signature"`},
		{"no recall fields", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Recall.Fields = nil }), "career-switcher", "H1.recall needs fields and contains_any"},
		{"no recall phrases", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Recall.ContainsAny = nil }), "career-switcher", "H1.recall needs fields and contains_any"},
		{"blank recall phrase", personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) {
			requirement.Recall.ContainsAny = []string{"remote", " "}
		}), "career-switcher", "H1.recall needs fields and contains_any"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := prompteradapters.CheckPersona(testCase.persona)

			personaInvalid := personaRulesTestRequireInvalid(t, err)
			if personaInvalid.PersonaID != testCase.expectedPersonaID || personaInvalid.Reason != testCase.expectedReason {
				t.Errorf("expected %q / %q, got %q / %q", testCase.expectedPersonaID, testCase.expectedReason, personaInvalid.PersonaID, personaInvalid.Reason)
			}
		})
	}
	t.Run("the §4.4 job-search persona is valid", func(t *testing.T) {
		if err := prompteradapters.CheckPersona(personaTestJobSearchPersona()); err != nil {
			t.Errorf("expected no error, got %v", err)
		}
	})
}

// T13 (R09, E17–E20, E29): slots match in any case, keywords match as whole words in the text and option values and labels.
func TestTouchedRequirementsMatchSlotsAndWholeWordKeywords(t *testing.T) {
	spanishPersona := personaTestJobSearchPersona()
	spanishPersona.HiddenRequirements[0].Keywords = append(spanishPersona.HiddenRequirements[0].Keywords, "remoto")
	testCases := []struct {
		name            string
		persona         *sharedmodels.Persona
		question        sharedmodels.Question
		expectedTouched []string
	}{
		{"slot in another letter case", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q1", Slot: "Autonomy", Kind: sharedmodels.QuestionKindFreeText, Text: "How much should run without you?"}, []string{"H2"}},
		{"slot in capitals", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q2", Slot: "SOURCES", Kind: sharedmodels.QuestionKindFreeText, Text: "Tell me more."}, []string{"H3"}},
		{"keyword inside a longer word", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q3", Kind: sharedmodels.QuestionKindFreeText, Text: "Submitted forms?"}, []string{}},
		{"hyphen becomes a space", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q4", Kind: sharedmodels.QuestionKindFreeText, Text: "Which time-zone are you in?"}, []string{"H1"}},
		{"keyword in an option label only", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q5", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Which roles?", Options: []sharedmodels.QuestionOption{{Value: "wk", Label: "Remote friendly"}, {Value: "ofc", Label: "Office"}}}, []string{"H1"}},
		{"keyword in an option value only", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q6", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Which roles?", Options: personaTestOptions("remote", "office")}, []string{"H1"}},
		{"non-English text", spanishPersona, sharedmodels.Question{ID: "q7", Kind: sharedmodels.QuestionKindFreeText, Text: "¿Trabaja en remoto?"}, []string{"H1"}},
		{"phrase in order", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q8", Kind: sharedmodels.QuestionKindConfirm, Text: "Should I apply automatically?"}, []string{"H2"}},
		{"phrase out of order", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q9", Kind: sharedmodels.QuestionKindConfirm, Text: "Should I automatically apply?"}, []string{}},
		{"two requirements in persona order", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q10", Kind: sharedmodels.QuestionKindFreeText, Text: "Which sources and location do you want?"}, []string{"H1", "H3"}},
		{"why is not read", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q11", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?", Why: "remote approval sources"}, []string{}},
		{"nothing touched", personaTestJobSearchPersona(), sharedmodels.Question{ID: "q12", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?"}, []string{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			touchedIDs := personaRulesTestTouchedIDs(testCase.persona, testCase.question)

			if !reflect.DeepEqual(touchedIDs, testCase.expectedTouched) {
				t.Errorf("expected %v, got %v", testCase.expectedTouched, touchedIDs)
			}
		})
	}
}

// T24 (R18, E31, E32, edge E24–E26): the gates block accepts only known gates and values, and refuses any _override first.
func TestCheckPersonaChecksTheGatesBlock(t *testing.T) {
	overrideCases := []struct {
		name         string
		gates        map[string]string
		expectedGate string
	}{
		{"gap override", map[string]string{"G1_override": "approve"}, "G1_override"},
		{"gate override", map[string]string{"sign_intent_override": "approve"}, "sign_intent_override"},
		{"bare _override", map[string]string{"_override": "approve"}, "_override"},
		{"override before an earlier broken gate", map[string]string{"design_pick": "B", "sign_intent_override": "approve"}, "sign_intent_override"},
	}
	for _, testCase := range overrideCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaTestJobSearchPersona()
			persona.Gates = testCase.gates

			err := prompteradapters.CheckPersona(persona)

			var gateOverride *bencherrors.ErrPersonaGateOverride
			if !errors.As(err, &gateOverride) {
				t.Fatalf("expected *apperrors.ErrPersonaGateOverride, got %T: %v", err, err)
			}
			if gateOverride.PersonaID != "career-switcher" || gateOverride.Gate != testCase.expectedGate {
				t.Errorf("expected career-switcher / %q, got %+v", testCase.expectedGate, gateOverride)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	designPickReason := "gates.design_pick must be a variant letter or recommended"
	invalidCases := []struct {
		name           string
		gates          map[string]string
		expectedReason string
	}{
		{"unknown gate", map[string]string{"deploy": "approve"}, `gates has unknown gate "deploy"`},
		{"gate id in capitals", map[string]string{"SIGN_INTENT": "approve"}, `gates has unknown gate "SIGN_INTENT"`},
		{"override suffix in capitals is an unknown gate", map[string]string{"Foo_OVERRIDE": "approve"}, `gates has unknown gate "Foo_OVERRIDE"`},
		{"sign_intent yes", map[string]string{"sign_intent": "yes"}, "gates.sign_intent must be approve or reject"},
		{"sign_intent Approve", map[string]string{"sign_intent": "Approve"}, "gates.sign_intent must be approve or reject"},
		{"accept maybe", map[string]string{"accept": "maybe"}, "gates.accept must be approve or reject"},
		{"design_pick capital letter", map[string]string{"design_pick": "B"}, designPickReason},
		{"design_pick approve", map[string]string{"design_pick": "approve"}, designPickReason},
		{"design_pick blank", map[string]string{"design_pick": ""}, designPickReason},
		{"design_pick two letters", map[string]string{"design_pick": "ab"}, designPickReason},
		{"keys checked in byte order", map[string]string{"sign_intent": "yes", "accept": "maybe", "deploy": "approve"}, "gates.accept must be approve or reject"},
	}
	for _, testCase := range invalidCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaTestJobSearchPersona()
			persona.Gates = testCase.gates

			err := prompteradapters.CheckPersona(persona)

			personaInvalid := personaRulesTestRequireInvalid(t, err)
			if personaInvalid.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, personaInvalid.Reason)
			}
		})
	}

	validCases := []struct {
		name  string
		gates map[string]string
	}{
		{"no gates block", nil},
		{"empty gates block", map[string]string{}},
		{"every gate", map[string]string{"sign_intent": "reject", "design_pick": "c", "accept": "approve"}},
		{"design_pick recommended", map[string]string{"design_pick": "recommended"}},
	}
	for _, testCase := range validCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaTestJobSearchPersona()
			persona.Gates = testCase.gates

			err := prompteradapters.CheckPersona(persona)

			if err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}

	t.Run("rule 9 is checked before rule 10", func(t *testing.T) {
		persona := personaTestJobSearchPersona()
		persona.HiddenRequirements[2].Recall.Fields = []string{"signature"}
		persona.Gates = map[string]string{"G1_override": "approve"}

		err := prompteradapters.CheckPersona(persona)

		personaInvalid := personaRulesTestRequireInvalid(t, err)
		if personaInvalid.Reason != `H3.recall.fields has unknown field "signature"` {
			t.Errorf("expected the recall reason first, got %q", personaInvalid.Reason)
		}
	})
}

// T36 (R08 rule 6, edge E22): the answer limit counts bytes, not runes, and 65536 bytes is still allowed.
func TestCheckPersonaCountsAnswerLengthInBytes(t *testing.T) {
	testCases := []struct {
		name        string
		answer      string
		expectError bool
	}{
		{"exactly 65536 ASCII bytes", strings.Repeat("a", 65536), false},
		{"65537 ASCII bytes", strings.Repeat("a", 65537), true},
		{"exactly 65536 bytes of two-byte runes", strings.Repeat("é", 32768), false},
		{"32768 two-byte runes plus one byte", strings.Repeat("é", 32768) + "a", true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaRulesTestWithRequirement(func(requirement *sharedmodels.HiddenRequirement) { requirement.Answer = testCase.answer })

			err := prompteradapters.CheckPersona(persona)

			if !testCase.expectError && err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if testCase.expectError && personaRulesTestRequireInvalid(t, err).Reason != "H1.answer is longer than 65536 bytes" {
				t.Errorf("expected the too-long reason, got %v", err)
			}
		})
	}
}

// T37 (§4.6, edge E28): NormalizePersonaText lower-cases, turns every non-letter, non-digit rune into a space,
// collapses spaces and trims. Combining marks and emoji are not letters, so they become spaces too.
func TestNormalizePersonaTextFollowsTheFourSteps(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{"hyphen and question mark", "Which time-zone are you in?", "which time zone are you in"},
		{"runs of spaces and punctuation", "  Hello,   WORLD!! ", "hello world"},
		{"unicode letters kept", "¿Trabaja en remoto?", "trabaja en remoto"},
		{"punctuation only", "!!!", ""},
		{"underscore and slash", "L1 / draft_only", "l1 draft only"},
		{"accented letter and digits", "Café 42", "café 42"},
		{"combining accent splits the word", "café time", "cafe time"},
		{"emoji", "rocket 🚀 launch", "rocket launch"},
		{"tabs and new lines", "tab\tand\nnewline", "tab and newline"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalizedText := prompteradapters.NormalizePersonaText(testCase.text)

			if normalizedText != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, normalizedText)
			}
		})
	}
}
