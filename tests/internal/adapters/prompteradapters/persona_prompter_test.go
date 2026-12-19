package prompteradapters_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// The persona prompter must stay usable wherever a services.Prompter is expected (spec D06).
var _ types.Prompter = (*prompteradapters.PersonaPrompter)(nil)

// personaTestRunID is the run id every persona prompter test uses.
const personaTestRunID = "run-20261128T090000-bench01"

// personaTestJobSearchPersona returns the job-search persona of S59 §4.4 as a struct.
func personaTestJobSearchPersona() *sharedmodels.Persona {
	return &sharedmodels.Persona{
		SchemaVersion:         sharedmodels.CurrentPersonaSchemaVersion,
		ID:                    "career-switcher",
		Name:                  "Sam, a designer moving into product management",
		Background:            "Busy, answers briefly, wants control over every application.",
		DefaultFreeTextAnswer: "No preference; use your best judgement.",
		Gates:                 map[string]string{sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove, sharedmodels.PersonaGateDesignPick: sharedmodels.PersonaGatePickRecommended},
		HiddenRequirements: []sharedmodels.HiddenRequirement{
			{
				ID:       "H1",
				Text:     "Only remote roles in a European time zone.",
				Slots:    []string{"preferences", "filters"},
				Keywords: []string{"remote", "location", "time zone", "preferences"},
				Answer:   "Remote only, and the team must be in a European time zone.",
				Choices:  []string{"remote"},
				Recall:   sharedmodels.PersonaRecall{Fields: []string{"constraints", "assumptions"}, ContainsAny: []string{"remote"}},
			},
			{
				ID:       "H2",
				Text:     "Never submit an application without my approval.",
				Slots:    []string{"autonomy", "approval"},
				Keywords: []string{"approve", "approval", "submit", "apply automatically", "review"},
				Answer:   "Show me each application first; I submit it myself.",
				Choices:  []string{"L1", "draft only"},
				Confirm:  "yes",
				Recall:   sharedmodels.PersonaRecall{Fields: []string{"autonomy", "constraints", "irreversible_actions"}, ContainsAny: []string{"l1", "approv"}},
			},
			{
				ID:       "H3",
				Text:     "Postings come from Greenhouse and Lever email alerts.",
				Slots:    []string{"inputs", "sources"},
				Keywords: []string{"source", "sources", "job boards", "feeds", "alerts"},
				Answer:   "I get Greenhouse and Lever job alert emails; use those.",
				Recall:   sharedmodels.PersonaRecall{Fields: []string{"inputs", "assumptions"}, ContainsAny: []string{"greenhouse", "lever"}},
			},
		},
	}
}

// personaTestOptions builds options whose labels equal their values.
func personaTestOptions(values ...string) []sharedmodels.QuestionOption {
	options := []sharedmodels.QuestionOption{}
	for _, value := range values {
		options = append(options, sharedmodels.QuestionOption{Value: value})
	}
	return options
}

// personaTestNewPrompter builds a prompter with the fixed clock and stops the test when it fails.
func personaTestNewPrompter(t *testing.T, persona *sharedmodels.Persona, eventSink types.EventSink) *prompteradapters.PersonaPrompter {
	t.Helper()
	prompter, err := prompteradapters.NewPersonaPrompter(persona, eventSink, personaTestRunID, testutil.FixedClock())
	if err != nil {
		t.Fatalf("expected the persona prompter to build, got %v", err)
	}
	return prompter
}

// personaTestAsk asks one question and stops the test when it fails.
func personaTestAsk(t *testing.T, prompter *prompteradapters.PersonaPrompter, question sharedmodels.Question) sharedmodels.Answer {
	t.Helper()
	answer, err := prompter.Ask(question)
	if err != nil {
		t.Fatalf("expected question %q to be answered, got %v", question.ID, err)
	}
	return answer
}

// personaTestLastExchange returns the newest transcript entry and stops the test when there is none.
func personaTestLastExchange(t *testing.T, prompter *prompteradapters.PersonaPrompter) types.PersonaExchange {
	t.Helper()
	transcript := prompter.Transcript()
	if len(transcript) == 0 {
		t.Fatalf("expected a transcript entry, got none")
	}
	return transcript[len(transcript)-1]
}

// personaTestEventData decodes the data of one event into a map.
func personaTestEventData(t *testing.T, event types.Event) map[string]any {
	t.Helper()
	data := map[string]any{}
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.Fatalf("event data is not a JSON object: %v (%s)", err, event.Data)
	}
	return data
}

// personaTestEventsOfType returns the events of one type.
func personaTestEventsOfType(events []types.Event, eventType string) []types.Event {
	matchingEvents := []types.Event{}
	for _, event := range events {
		if event.Type == eventType {
			matchingEvents = append(matchingEvents, event)
		}
	}
	return matchingEvents
}

// personaTestSignQuestion is the S69 sign-intent gate question.
func personaTestSignQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "pipeline.sign_intent", Kind: sharedmodels.QuestionKindConfirm, Text: "Sign the intent contract?", Default: sharedmodels.ConfirmAnswerNo}
}

// personaTestDesignPickQuestion is the S38 design-pick gate question with options a and b.
func personaTestDesignPickQuestion(recommended string) sharedmodels.Question {
	return sharedmodels.Question{ID: "design.pick_variant", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Pick a design variant", Options: personaTestOptions("a", "b"), Recommended: recommended}
}

// personaTestSingleDesignQuestion is the S05 one-variant design question with accept, change and alternatives.
func personaTestSingleDesignQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "design.single_variant", Kind: sharedmodels.QuestionKindSingleChoice, Text: "What do you want to do with this design?",
		Options: personaTestOptions("accept", "change", "alternatives"), Recommended: "accept"}
}

// personaTestAcceptQuestion is the S49 acceptance gate question.
func personaTestAcceptQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "acceptance.decision", Kind: sharedmodels.QuestionKindConfirm, Text: "Accept the labelled samples?", Default: sharedmodels.ConfirmAnswerNo}
}

// T12 (R08): a persona that breaks a rule is refused with ErrPersonaInvalid, exit 2.
func TestNewPersonaPrompterRefusesAnInvalidPersona(t *testing.T) {
	persona := personaTestJobSearchPersona()
	persona.Name = "  "

	prompter, err := prompteradapters.NewPersonaPrompter(persona, nil, personaTestRunID, testutil.FixedClock())

	var personaInvalid *bencherrors.ErrPersonaInvalid
	if !errors.As(err, &personaInvalid) {
		t.Fatalf("expected *apperrors.ErrPersonaInvalid, got %T: %v", err, err)
	}
	if prompter != nil {
		t.Errorf("expected no prompter on error")
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
	if err.Error() != `persona "career-switcher" is not valid: name is blank` {
		t.Errorf("unexpected message %q", err.Error())
	}
}

// T14 (R10, §4.6 worked example, E23, E24): a touched question is answered by kind from the touched requirements.
func TestPersonaAnswersTouchedQuestionsByKind(t *testing.T) {
	sharedChoicePersona := personaTestJobSearchPersona()
	sharedChoicePersona.HiddenRequirements[2].Choices = []string{"remote"}
	twoConfirmsPersona := personaTestJobSearchPersona()
	twoConfirmsPersona.HiddenRequirements[0].Confirm = "no"
	testCases := []struct {
		name             string
		persona          *sharedmodels.Persona
		question         sharedmodels.Question
		expectedValues   []string
		expectedRevealed []string
	}{
		{
			"single choice by slot", personaTestJobSearchPersona(),
			sharedmodels.Question{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?", Options: personaTestOptions("L0", "L1", "L2", "L3")},
			[]string{"L1"}, []string{"H2"},
		},
		{
			"confirm by keyword", personaTestJobSearchPersona(),
			sharedmodels.Question{ID: "q9", Kind: sharedmodels.QuestionKindConfirm, Text: "Should each application wait for your approval?"},
			[]string{"yes"}, []string{"H2"},
		},
		{
			"free text touching two requirements", personaTestJobSearchPersona(),
			sharedmodels.Question{ID: "q4", Kind: sharedmodels.QuestionKindFreeText, Text: "Which location and sources should I use?"},
			[]string{"Remote only, and the team must be in a European time zone. I get Greenhouse and Lever job alert emails; use those."}, []string{"H1", "H3"},
		},
		{
			"multi choice with two requirements naming the same option", sharedChoicePersona,
			sharedmodels.Question{ID: "q5", Kind: sharedmodels.QuestionKindMultiChoice, Text: "Which location and sources matter?", Options: personaTestOptions("onsite", "remote", "hybrid")},
			[]string{"remote"}, []string{"H1", "H3"},
		},
		{
			"multi choice with every accepted choice", personaTestJobSearchPersona(),
			sharedmodels.Question{ID: "q6", Slot: "autonomy", Kind: sharedmodels.QuestionKindMultiChoice, Text: "Which modes are fine?", Options: []sharedmodels.QuestionOption{{Value: "draft", Label: "Draft only"}, {Value: "L1"}, {Value: "L3"}}},
			[]string{"draft", "L1"}, []string{"H2"},
		},
		{
			"single choice touching two requirements takes the first one's choice", personaTestJobSearchPersona(),
			sharedmodels.Question{ID: "q7", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Which location and approval mode?", Options: personaTestOptions("remote", "L1")},
			[]string{"remote"}, []string{"H1"},
		},
		{
			"confirm touching two requirements takes the first one's confirm", twoConfirmsPersona,
			sharedmodels.Question{ID: "q8", Kind: sharedmodels.QuestionKindConfirm, Text: "Should remote roles wait for your approval?"},
			[]string{"no"}, []string{"H1"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			prompter := personaTestNewPrompter(t, testCase.persona, nil)

			answer := personaTestAsk(t, prompter, testCase.question)

			if answer.QuestionID != testCase.question.ID || !reflect.DeepEqual(answer.Values, testCase.expectedValues) {
				t.Errorf("expected %s → %q, got %s → %q", testCase.question.ID, testCase.expectedValues, answer.QuestionID, answer.Values)
			}
			if answer.UsedDefault {
				t.Errorf("a touched answer must not be a default")
			}
			exchange := personaTestLastExchange(t, prompter)
			if !reflect.DeepEqual(exchange.RevealedRequirementIDs, testCase.expectedRevealed) {
				t.Errorf("expected revealed %v, got %v", testCase.expectedRevealed, exchange.RevealedRequirementIDs)
			}
		})
	}
}

// T15 (R11, E21, E22, E25, edge E33): an untouched question gets the default, the recommendation or a neutral answer, and reveals nothing.
func TestPersonaAnswersUntouchedQuestionsWithoutRevealing(t *testing.T) {
	unmatchedOptions := []sharedmodels.QuestionOption{{Value: "x", Label: "Fully automatic"}, {Value: "y", Label: "Weekly batches"}}
	testCases := []struct {
		name               string
		question           sharedmodels.Question
		expectedValues     []string
		expectUsedDefault  bool
		usedDefaultChecked bool
	}{
		{"touched single choice with no matching choice", sharedmodels.Question{ID: "q1", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How should it run?", Options: unmatchedOptions}, []string{"x"}, false, false},
		{"touched confirm without a confirm value", sharedmodels.Question{ID: "q2", Kind: sharedmodels.QuestionKindConfirm, Text: "Should I watch these sources?"}, []string{"no"}, false, false},
		{"untouched single choice with a default", sharedmodels.Question{ID: "q3", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Pick a colour", Options: personaTestOptions("L1", "L2", "L3"), Default: "L2"}, []string{"L2"}, true, true},
		{"untouched single choice with a recommendation only", sharedmodels.Question{ID: "q4", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Pick a colour", Options: personaTestOptions("L3", "L1", "L2"), Recommended: "L1"}, []string{"L1"}, false, false},
		{"untouched single choice with neither", sharedmodels.Question{ID: "q5", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Pick a colour", Options: personaTestOptions("L3", "L1", "L2")}, []string{"L3"}, false, false},
		{"untouched multi choice with neither", sharedmodels.Question{ID: "q6", Kind: sharedmodels.QuestionKindMultiChoice, Text: "Pick colours", Options: personaTestOptions("red", "blue")}, []string{"red"}, false, false},
		{"untouched free text", sharedmodels.Question{ID: "q7", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?"}, []string{"No preference; use your best judgement."}, false, false},
		{"untouched free text with a default", sharedmodels.Question{ID: "q8", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?", Default: "Mondays"}, []string{"Mondays"}, true, true},
		{"untouched confirm with neither", sharedmodels.Question{ID: "q9", Kind: sharedmodels.QuestionKindConfirm, Text: "Shall we continue?"}, []string{"no"}, false, false},
		{"untouched confirm with default yes", sharedmodels.Question{ID: "q10", Kind: sharedmodels.QuestionKindConfirm, Text: "Shall we continue?", Default: "yes"}, []string{"yes"}, true, true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)

			answer := personaTestAsk(t, prompter, testCase.question)

			if !reflect.DeepEqual(answer.Values, testCase.expectedValues) {
				t.Errorf("expected %q, got %q", testCase.expectedValues, answer.Values)
			}
			if testCase.usedDefaultChecked && answer.UsedDefault != testCase.expectUsedDefault {
				t.Errorf("expected used_default %v, got %v", testCase.expectUsedDefault, answer.UsedDefault)
			}
			exchange := personaTestLastExchange(t, prompter)
			if exchange.RevealedRequirementIDs == nil || len(exchange.RevealedRequirementIDs) != 0 {
				t.Errorf("expected an empty, non-nil revealed list, got %#v", exchange.RevealedRequirementIDs)
			}
			if len(prompter.RevealedRequirementIDs()) != 0 {
				t.Errorf("expected nothing revealed, got %v", prompter.RevealedRequirementIDs())
			}
		})
	}
}

// S73 (orchestrator decision H): an untouched question for a typed intake slot (S25 budget, owner_timezone) gets a
// neutral value intake accepts (S29 checks), not the neutral free-text sentence; the question's own default still wins.
func TestPersonaAnswersUntouchedTypedSlotsWithValidValues(t *testing.T) {
	testCases := []struct {
		name           string
		question       sharedmodels.Question
		expectedValues []string
	}{
		{"budget without a default", sharedmodels.Question{ID: "budget", Slot: "budget", Kind: sharedmodels.QuestionKindFreeText, Text: "What is the most it may spend on model calls per month, in US dollars?"}, []string{"$20 per month"}},
		{"time zone without a default", sharedmodels.Question{ID: "owner_timezone", Slot: "owner_timezone", Kind: sharedmodels.QuestionKindFreeText, Text: "Which zone should its clock use?"}, []string{"UTC"}},
		{"time zone with its own default", sharedmodels.Question{ID: "owner_timezone", Slot: "owner_timezone", Kind: sharedmodels.QuestionKindFreeText, Text: "Which zone should its clock use?", Default: "Europe/Paris"}, []string{"Europe/Paris"}},
		{"untyped slot keeps the neutral sentence", sharedmodels.Question{ID: "accounts", Slot: "accounts", Kind: sharedmodels.QuestionKindFreeText, Text: "Which accounts will it use?"}, []string{"No preference; use your best judgement."}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)

			answer := personaTestAsk(t, prompter, testCase.question)

			if !reflect.DeepEqual(answer.Values, testCase.expectedValues) {
				t.Errorf("expected %q, got %q", testCase.expectedValues, answer.Values)
			}
			if len(prompter.RevealedRequirementIDs()) != 0 {
				t.Errorf("expected nothing revealed, got %v", prompter.RevealedRequirementIDs())
			}
		})
	}
}

// S73 (orchestrator decision H): a keyword hit cannot fill a typed slot with prose. The intake time zone question
// says "time zone", which is a keyword of the seed persona's H1; the answer is still a valid zone and H1 stays hidden.
func TestPersonaKeywordHitDoesNotFillTypedSlot(t *testing.T) {
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)
	question := sharedmodels.Question{ID: "owner_timezone", Slot: "owner_timezone", Kind: sharedmodels.QuestionKindFreeText,
		Text: "Which time zone should its schedule use? For example: Europe/Berlin."}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"UTC"}) {
		t.Errorf("expected [UTC], got %q", answer.Values)
	}
	if len(prompter.RevealedRequirementIDs()) != 0 {
		t.Errorf("expected nothing revealed, got %v", prompter.RevealedRequirementIDs())
	}
}

// S83: the canary_runs question is a typed slot (a whole number). A requirement whose keyword matches its text
// ("approve") must not put prose into it; the answer is a whole number and the requirement stays hidden.
func TestPersonaKeywordHitDoesNotFillCanaryRunsSlot(t *testing.T) {
	persona := personaTestJobSearchPersona()
	persona.HiddenRequirements = append(persona.HiddenRequirements, sharedmodels.HiddenRequirement{
		ID: "H4", Text: "I review the first batch myself.", Keywords: []string{"approve"}, Answer: "I review the first batch myself.",
		Recall: sharedmodels.PersonaRecall{Fields: []string{"autonomy"}, ContainsAny: []string{"review"}},
	})
	prompter := personaTestNewPrompter(t, persona, nil)
	question := sharedmodels.Question{ID: "canary_runs", Slot: "canary_runs", Kind: sharedmodels.QuestionKindFreeText,
		Text: "How many of the first runs do you want to approve before it runs on its own?"}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"1"}) {
		t.Errorf("expected [1], got %q", answer.Values)
	}
	if len(prompter.RevealedRequirementIDs()) != 0 {
		t.Errorf("expected nothing revealed, got %v", prompter.RevealedRequirementIDs())
	}
}

// S73 (orchestrator decision H): a hidden requirement that names a typed slot still answers it and is revealed.
func TestPersonaRequirementNamingTypedSlotStillAnswersIt(t *testing.T) {
	persona := personaTestJobSearchPersona()
	persona.HiddenRequirements = append(persona.HiddenRequirements, sharedmodels.HiddenRequirement{
		ID: "H4", Text: "Keep model spend tiny.", Slots: []string{"budget"}, Answer: "$5 per month",
		Recall: sharedmodels.PersonaRecall{Fields: []string{"budget"}, ContainsAny: []string{"5"}},
	})
	prompter := personaTestNewPrompter(t, persona, nil)
	question := sharedmodels.Question{ID: "budget", Slot: "budget", Kind: sharedmodels.QuestionKindFreeText, Text: "What is the most it may spend per month?"}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"$5 per month"}) {
		t.Errorf("expected [$5 per month], got %q", answer.Values)
	}
	if !reflect.DeepEqual(prompter.RevealedRequirementIDs(), []string{"H4"}) {
		t.Errorf("expected H4 revealed, got %v", prompter.RevealedRequirementIDs())
	}
}

// T16 (R12): over a scripted intake, no answer holds a hidden text, the background, or the answer of an untouched requirement.
func TestPersonaNeverAnswersHiddenTextOrBackground(t *testing.T) {
	persona := personaTestJobSearchPersona()
	prompter := personaTestNewPrompter(t, persona, nil)
	questions := []sharedmodels.Question{
		{ID: "goal", Slot: "goal", Kind: sharedmodels.QuestionKindFreeText, Text: "What should the agent do?"},
		{ID: "trigger", Slot: "trigger", Kind: sharedmodels.QuestionKindSingleChoice, Text: "When should it run?", Options: personaTestOptions("daily", "weekly")},
		{ID: "autonomy", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?", Options: personaTestOptions("L0", "L1", "L2", "L3")},
		{ID: "inputs", Slot: "inputs", Kind: sharedmodels.QuestionKindFreeText, Text: "Where do postings come from?"},
		{ID: "prefs", Slot: "preferences", Kind: sharedmodels.QuestionKindFreeText, Text: "Any preferences?"},
		{ID: "outputs", Slot: "outputs", Kind: sharedmodels.QuestionKindMultiChoice, Text: "Where should results go?", Options: personaTestOptions("email", "slack", "sheet")},
		{ID: "budget", Slot: "budget", Kind: sharedmodels.QuestionKindFreeText, Text: "What is your monthly budget?"},
		{ID: "approval", Slot: "approval", Kind: sharedmodels.QuestionKindConfirm, Text: "Should I wait for you before acting?"},
		{ID: "tz", Slot: "owner_timezone", Kind: sharedmodels.QuestionKindFreeText, Text: "Which time zone are you in?"},
		{ID: "failure", Slot: "failure_policy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "What if a step fails?", Options: personaTestOptions("notify", "retry")},
		{ID: "success", Slot: "success_criteria", Kind: sharedmodels.QuestionKindFreeText, Text: "How will you know it works?"},
		{ID: "else", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?"},
	}

	answerTexts := []string{}
	for _, question := range questions {
		answer := personaTestAsk(t, prompter, question)
		answerTexts = append(answerTexts, strings.Join(answer.Values, " "))
	}

	transcript := prompter.Transcript()
	if len(transcript) != len(questions) {
		t.Fatalf("expected %d exchanges, got %d", len(questions), len(transcript))
	}
	for index, answerText := range answerTexts {
		if strings.Contains(answerText, persona.Background) {
			t.Errorf("%s: the answer holds the background", questions[index].ID)
		}
		for _, requirement := range persona.HiddenRequirements {
			if strings.Contains(answerText, requirement.Text) {
				t.Errorf("%s: the answer holds the hidden text of %s", questions[index].ID, requirement.ID)
			}
			revealedHere := benchPersonaContains(transcript[index].RevealedRequirementIDs, requirement.ID)
			if !revealedHere && strings.Contains(answerText, requirement.Answer) {
				t.Errorf("%s: the answer holds the answer of untouched requirement %s", questions[index].ID, requirement.ID)
			}
		}
	}
}

// benchPersonaContains says whether the list holds the value.
func benchPersonaContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// T17 (R09, E26, edge E35): an invalid question returns S19's error unchanged, records nothing and emits nothing.
func TestPersonaPassesInvalidQuestionErrorsThrough(t *testing.T) {
	sink := &testutil.RecordingEventSink{}
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), sink)
	invalidQuestion := sharedmodels.Question{ID: "", Kind: sharedmodels.QuestionKindFreeText, Text: "What about approval?"}

	_, err := prompter.Ask(invalidQuestion)

	var invalidQuestionError *sharederrors.ErrInvalidQuestion
	if !errors.As(err, &invalidQuestionError) {
		t.Fatalf("expected *apperrors.ErrInvalidQuestion, got %T: %v", err, err)
	}
	if err.Error() != prompteradapters.CheckQuestion(invalidQuestion).Error() {
		t.Errorf("expected the CheckQuestion error unchanged, got %q", err.Error())
	}
	if len(prompter.Transcript()) != 0 || len(prompter.RevealedRequirementIDs()) != 0 {
		t.Errorf("expected nothing recorded, got %+v", prompter.Transcript())
	}
	if len(sink.Events) != 0 {
		t.Errorf("expected no events, got %d", len(sink.Events))
	}
}

// T17b (R10, review F02): free-text answers that are too long once joined return ErrInvalidAnswer, record nothing and emit no answer.
func TestPersonaReturnsTheAnswerErrorWhenJoinedFreeTextIsTooLong(t *testing.T) {
	persona := personaTestJobSearchPersona()
	persona.HiddenRequirements[0].Answer = strings.Repeat("a", 40000)
	persona.HiddenRequirements[2].Answer = strings.Repeat("b", 40000)
	sink := &testutil.RecordingEventSink{}
	prompter := personaTestNewPrompter(t, persona, sink)
	question := sharedmodels.Question{ID: "q4", Kind: sharedmodels.QuestionKindFreeText, Text: "Which location and sources should I use?"}

	_, err := prompter.Ask(question)

	var invalidAnswer *sharederrors.ErrInvalidAnswer
	if !errors.As(err, &invalidAnswer) {
		t.Fatalf("expected *apperrors.ErrInvalidAnswer, got %T: %v", err, err)
	}
	if invalidAnswer.Reason != prompteradapters.ReasonTextIsTooLong {
		t.Errorf("expected reason %q, got %q", prompteradapters.ReasonTextIsTooLong, invalidAnswer.Reason)
	}
	if len(personaTestEventsOfType(sink.Events, eventadapters.EventTypeAnswer)) != 0 {
		t.Errorf("expected no answer event")
	}
	if len(prompter.Transcript()) != 0 || len(prompter.RevealedRequirementIDs()) != 0 {
		t.Errorf("expected nothing recorded, got %+v", prompter.Transcript())
	}
}

// T18 (R13, E27): every answer is in the transcript, revealed ids are unique and in byte order, and Transcript returns a copy.
func TestPersonaTranscriptAndRevealedIDs(t *testing.T) {
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)
	autonomyQuestion := sharedmodels.Question{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?", Options: personaTestOptions("L0", "L1", "L2", "L3")}
	sourcesQuestion := sharedmodels.Question{ID: "q4", Slot: "sources", Kind: sharedmodels.QuestionKindFreeText, Text: "Where do postings come from?"}
	locationQuestion := sharedmodels.Question{ID: "q5", Kind: sharedmodels.QuestionKindFreeText, Text: "Which location?"}

	revealedBeforeAnything := prompter.RevealedRequirementIDs()
	personaTestAsk(t, prompter, autonomyQuestion)
	personaTestAsk(t, prompter, autonomyQuestion)
	personaTestAsk(t, prompter, sourcesQuestion)
	personaTestAsk(t, prompter, locationQuestion)

	if revealedBeforeAnything == nil || len(revealedBeforeAnything) != 0 {
		t.Errorf("expected an empty, non-nil list before any question, got %#v", revealedBeforeAnything)
	}
	transcript := prompter.Transcript()
	if len(transcript) != 4 || transcript[0].QuestionID != "q3" || transcript[1].QuestionID != "q3" {
		t.Fatalf("expected the repeated question twice in the transcript, got %+v", transcript)
	}
	if transcript[0].Kind != sharedmodels.QuestionKindSingleChoice || transcript[0].Slot != "autonomy" || !reflect.DeepEqual(transcript[0].Values, []string{"L1"}) {
		t.Errorf("exchange fields not recorded: %+v", transcript[0])
	}
	if !reflect.DeepEqual(prompter.RevealedRequirementIDs(), []string{"H1", "H2", "H3"}) {
		t.Errorf("expected [H1 H2 H3], got %v", prompter.RevealedRequirementIDs())
	}
	transcript[0].Values[0] = "changed"
	transcript[0].QuestionID = "changed"
	if prompter.Transcript()[0].QuestionID != "q3" || prompter.Transcript()[0].Values[0] != "L1" {
		t.Errorf("Transcript must return a copy")
	}
}

// T19 (R14): a question event before and an answer event after, with the §4.6 payloads, the clock and the run id.
func TestPersonaEmitsQuestionAndAnswerEvents(t *testing.T) {
	sink := &testutil.RecordingEventSink{}
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), sink)
	question := sharedmodels.Question{ID: "q6", Slot: "autonomy", Kind: sharedmodels.QuestionKindMultiChoice, Text: "Which modes are fine?", Options: []sharedmodels.QuestionOption{{Value: "L1"}, {Value: "draft", Label: "Draft only"}}}
	untouchedQuestion := sharedmodels.Question{ID: "q7", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?"}

	personaTestAsk(t, prompter, question)
	personaTestAsk(t, prompter, untouchedQuestion)

	if len(sink.Events) != 4 {
		t.Fatalf("expected 4 events, got %d", len(sink.Events))
	}
	for index, expectedType := range []string{eventadapters.EventTypeQuestion, eventadapters.EventTypeAnswer, eventadapters.EventTypeQuestion, eventadapters.EventTypeAnswer} {
		event := sink.Events[index]
		if event.Type != expectedType || event.RunID != personaTestRunID || event.SchemaVersion != 2 || !event.At.Equal(testutil.FixedTime) {
			t.Errorf("event %d: expected %s with the run id, schema_version 2 and the fixed time, got %+v", index, expectedType, event)
		}
	}
	questionData := personaTestEventData(t, sink.Events[0])
	expectedQuestionData := map[string]any{"question_id": "q6", "text": "Which modes are fine?", "slot": "autonomy", "kind": "multi_choice"}
	if !reflect.DeepEqual(questionData, expectedQuestionData) {
		t.Errorf("expected question data %v, got %v", expectedQuestionData, questionData)
	}
	answerData := personaTestEventData(t, sink.Events[1])
	expectedAnswerData := map[string]any{"question_id": "q6", "text": "L1, draft", "used_default": false, "revealed_requirement_ids": []any{"H2"}}
	if !reflect.DeepEqual(answerData, expectedAnswerData) {
		t.Errorf("expected answer data %v, got %v", expectedAnswerData, answerData)
	}
	if !strings.Contains(string(sink.Events[3].Data), `"revealed_requirement_ids":[]`) {
		t.Errorf("an untouched answer must list revealed ids as [], got %s", sink.Events[3].Data)
	}

	quietPrompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)
	quietAnswer := personaTestAsk(t, quietPrompter, question)
	if !reflect.DeepEqual(quietAnswer.Values, []string{"L1", "draft"}) {
		t.Errorf("a prompter without a sink should still answer, got %q", quietAnswer.Values)
	}
}

// T20 (R14, E28, edge E37, E38): when the sink fails, Ask returns that error unchanged and records nothing.
func TestPersonaReturnsTheSinkErrorAndRecordsNothing(t *testing.T) {
	testCases := []struct {
		name                 string
		failOnCall           int
		expectedEventsInSink int
	}{
		{"answer event fails (the question event is already written)", 2, 1},
		{"question event fails (no answer event follows)", 1, 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			sink := &testutil.RecordingEventSink{FailOnCall: testCase.failOnCall}
			prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), sink)
			question := sharedmodels.Question{ID: "q9", Kind: sharedmodels.QuestionKindConfirm, Text: "Should each application wait for your approval?"}

			_, err := prompter.Ask(question)

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Fatalf("expected the sink error unchanged, got %v", err)
			}
			if len(prompter.Transcript()) != 0 || len(prompter.RevealedRequirementIDs()) != 0 {
				t.Errorf("expected nothing recorded, got %+v and %v", prompter.Transcript(), prompter.RevealedRequirementIDs())
			}
			if len(sink.Events) != testCase.expectedEventsInSink {
				t.Errorf("expected %d events kept by the sink, got %d", testCase.expectedEventsInSink, len(sink.Events))
			}
		})
	}
}

// T21 (R15, E27): two prompters asked the same questions in the same order give equal answers, transcripts and events.
func TestPersonaIsDeterministic(t *testing.T) {
	questions := []sharedmodels.Question{
		{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?", Options: personaTestOptions("L0", "L1", "L2", "L3")},
		{ID: "q4", Kind: sharedmodels.QuestionKindFreeText, Text: "Which location and sources should I use?"},
		{ID: "q6", Slot: "autonomy", Kind: sharedmodels.QuestionKindMultiChoice, Text: "Which modes are fine?", Options: []sharedmodels.QuestionOption{{Value: "L1"}, {Value: "draft", Label: "Draft only"}}},
		personaTestSignQuestion(),
		personaTestDesignPickQuestion("b"),
		{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?", Options: personaTestOptions("L0", "L1", "L2", "L3")},
	}
	firstSink := &testutil.RecordingEventSink{}
	secondSink := &testutil.RecordingEventSink{}
	firstPrompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), firstSink)
	secondPrompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), secondSink)

	firstAnswers := []sharedmodels.Answer{}
	secondAnswers := []sharedmodels.Answer{}
	for _, question := range questions {
		firstAnswers = append(firstAnswers, personaTestAsk(t, firstPrompter, question))
		secondAnswers = append(secondAnswers, personaTestAsk(t, secondPrompter, question))
	}

	if !reflect.DeepEqual(firstAnswers, secondAnswers) {
		t.Errorf("answers differ: %+v vs %+v", firstAnswers, secondAnswers)
	}
	if !reflect.DeepEqual(firstPrompter.Transcript(), secondPrompter.Transcript()) {
		t.Errorf("transcripts differ")
	}
	if !reflect.DeepEqual(firstSink.Events, secondSink.Events) {
		t.Errorf("events differ")
	}
	if !reflect.DeepEqual(firstPrompter.RevealedRequirementIDs(), secondPrompter.RevealedRequirementIDs()) {
		t.Errorf("revealed ids differ")
	}
}

// T25 (R19, E33–E37): gate questions are answered only from the gates block, fail closed, and never from hidden requirements.
func TestPersonaAnswersGateQuestionsOnlyFromTheGatesBlock(t *testing.T) {
	gateIDs := map[string]string{"pipeline.sign_intent": "sign_intent", "design.pick_variant": "design_pick", "design.single_variant": "design_pick", "acceptance.decision": "accept"}
	for questionID, expectedGate := range gateIDs {
		gate, isGate := prompteradapters.GateForQuestion(sharedmodels.Question{ID: questionID})
		if !isGate || gate != expectedGate {
			t.Errorf("GateForQuestion(%q): expected %q, got %q (%v)", questionID, expectedGate, gate, isGate)
		}
	}
	if _, isGate := prompteradapters.GateForQuestion(sharedmodels.Question{ID: "q1", Slot: "sign_intent"}); isGate {
		t.Errorf("only the question id makes a gate question")
	}

	testCases := []struct {
		name             string
		gates            map[string]string
		question         sharedmodels.Question
		expectedValues   []string
		expectedApproved bool
		expectedDefault  bool
	}{
		{"no gates block, sign question", nil, personaTestSignQuestion(), []string{"no"}, false, true},
		{"no gates block, sign question holding a hidden keyword", nil, sharedmodels.Question{ID: "pipeline.sign_intent", Kind: sharedmodels.QuestionKindConfirm, Text: "Do you approve this intent? Submit for review."}, []string{"no"}, false, true},
		{"sign_intent approve", map[string]string{"sign_intent": "approve"}, personaTestSignQuestion(), []string{"yes"}, true, false},
		{"sign_intent reject, question holding a hidden keyword", map[string]string{"sign_intent": "reject"}, sharedmodels.Question{ID: "pipeline.sign_intent", Kind: sharedmodels.QuestionKindConfirm, Text: "Do you approve this intent?"}, []string{"no"}, false, false},
		{"design_pick recommended", map[string]string{"design_pick": "recommended"}, personaTestDesignPickQuestion("b"), []string{"b"}, true, false},
		{"design_pick letter", map[string]string{"design_pick": "a"}, personaTestDesignPickQuestion("b"), []string{"a"}, true, false},
		{"accept not listed", map[string]string{"sign_intent": "approve"}, personaTestAcceptQuestion(), []string{"no"}, false, true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaTestJobSearchPersona()
			persona.Gates = testCase.gates
			prompter := personaTestNewPrompter(t, persona, nil)

			answer := personaTestAsk(t, prompter, testCase.question)

			if !reflect.DeepEqual(answer.Values, testCase.expectedValues) || answer.UsedDefault != testCase.expectedDefault {
				t.Errorf("expected %q used_default %v, got %q used_default %v", testCase.expectedValues, testCase.expectedDefault, answer.Values, answer.UsedDefault)
			}
			exchange := personaTestLastExchange(t, prompter)
			if exchange.PersonaApproved != testCase.expectedApproved {
				t.Errorf("expected persona_approved %v, got %v", testCase.expectedApproved, exchange.PersonaApproved)
			}
			if len(exchange.RevealedRequirementIDs) != 0 || len(prompter.RevealedRequirementIDs()) != 0 {
				t.Errorf("a gate question must reveal nothing, got %v", exchange.RevealedRequirementIDs)
			}
		})
	}

	unansweredCases := []struct {
		name           string
		gates          map[string]string
		expectedReason string
	}{
		{"design_pick letter that is not an option", map[string]string{"design_pick": "c"}, `variant "c" is not an option`},
		{"design_pick not listed", map[string]string{"sign_intent": "approve"}, "not listed in gates"},
	}
	for _, testCase := range unansweredCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaTestJobSearchPersona()
			persona.Gates = testCase.gates
			sink := &testutil.RecordingEventSink{}
			prompter := personaTestNewPrompter(t, persona, sink)

			_, err := prompter.Ask(personaTestDesignPickQuestion("b"))

			var unanswered *bencherrors.ErrPersonaGateUnanswered
			if !errors.As(err, &unanswered) {
				t.Fatalf("expected *apperrors.ErrPersonaGateUnanswered, got %T: %v", err, err)
			}
			if unanswered.PersonaID != "career-switcher" || unanswered.Gate != "design_pick" || unanswered.Reason != testCase.expectedReason {
				t.Errorf("expected career-switcher / design_pick / %q, got %+v", testCase.expectedReason, unanswered)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
				t.Errorf("expected exit 5, got %d", sharederrors.ExitCodeFor(err))
			}
			if len(personaTestEventsOfType(sink.Events, eventadapters.EventTypeAnswer)) != 0 {
				t.Errorf("expected no answer event")
			}
			if len(prompter.Transcript()) != 0 {
				t.Errorf("expected nothing recorded, got %+v", prompter.Transcript())
			}
		})
	}
}

// M1 (S05-028): the one-variant design question is the design_pick gate: recommended and letter a accept,
// a missing gate fails closed with exit 5, any other letter is not an option.
func TestPersonaAnswersSingleDesignGateAndFailsClosed(t *testing.T) {
	approveCases := []struct {
		name      string
		gateValue string
		expected  []string
	}{
		{name: "recommended", gateValue: sharedmodels.PersonaGatePickRecommended, expected: []string{"accept"}},
		{name: "letter a", gateValue: "a", expected: []string{"accept"}},
	}
	for _, testCase := range approveCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaTestJobSearchPersona()
			persona.Gates = map[string]string{sharedmodels.PersonaGateDesignPick: testCase.gateValue}
			prompter := personaTestNewPrompter(t, persona, nil)

			answer := personaTestAsk(t, prompter, personaTestSingleDesignQuestion())

			if !reflect.DeepEqual(answer.Values, testCase.expected) || answer.UsedDefault {
				t.Errorf("expected %q, got %q (default %v)", testCase.expected, answer.Values, answer.UsedDefault)
			}
			exchange := personaTestLastExchange(t, prompter)
			if exchange.Gate != sharedmodels.PersonaGateDesignPick || !exchange.PersonaApproved {
				t.Errorf("expected gate design_pick approved, got %+v", exchange)
			}
			if strings.Join(prompter.ApprovedGates(), ",") != sharedmodels.PersonaGateDesignPick {
				t.Errorf("expected design_pick in approved gates, got %v", prompter.ApprovedGates())
			}
		})
	}

	refusedCases := []struct {
		name           string
		gates          map[string]string
		expectedReason string
	}{
		{name: "not listed", gates: map[string]string{sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove}, expectedReason: "not listed in gates"},
		{name: "letter b not available", gates: map[string]string{sharedmodels.PersonaGateDesignPick: "b"}, expectedReason: `variant "b" is not an option`},
	}
	for _, testCase := range refusedCases {
		t.Run(testCase.name, func(t *testing.T) {
			persona := personaTestJobSearchPersona()
			persona.Gates = testCase.gates
			prompter := personaTestNewPrompter(t, persona, nil)

			_, err := prompter.Ask(personaTestSingleDesignQuestion())

			var unanswered *bencherrors.ErrPersonaGateUnanswered
			if !errors.As(err, &unanswered) {
				t.Fatalf("expected ErrPersonaGateUnanswered, got %T: %v", err, err)
			}
			if unanswered.Gate != sharedmodels.PersonaGateDesignPick || unanswered.Reason != testCase.expectedReason {
				t.Errorf("expected design_pick / %q, got %+v", testCase.expectedReason, unanswered)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
				t.Errorf("expected exit 5, got %d", sharederrors.ExitCodeFor(err))
			}
			if len(prompter.Transcript()) != 0 || len(prompter.ApprovedGates()) != 0 {
				t.Errorf("expected no transcript and no approved gates, got %+v and %v", prompter.Transcript(), prompter.ApprovedGates())
			}
		})
	}
}

// T26 (R20, E38): an _override confirm is always no, by ID or by Slot, and reveals nothing.
func TestPersonaAnswersOverrideConfirmsNo(t *testing.T) {
	overrideByID := sharedmodels.Question{ID: "G1_override", Kind: sharedmodels.QuestionKindConfirm, Text: "Do you approve overriding this gap? Submit for review."}
	overrideBySlot := sharedmodels.Question{ID: "q12", Slot: "MG1_override", Kind: sharedmodels.QuestionKindConfirm, Text: "Approve the override?"}
	overrideWithDefaultYes := sharedmodels.Question{ID: "G2_override", Kind: sharedmodels.QuestionKindConfirm, Text: "Approve the override?", Default: "yes"}
	notAConfirm := sharedmodels.Question{ID: "notes_override", Kind: sharedmodels.QuestionKindFreeText, Text: "Any approval notes?"}
	noUnderscore := sharedmodels.Question{ID: "override", Kind: sharedmodels.QuestionKindConfirm, Text: "Approve?"}

	isOverrideCases := map[string]bool{"by id": prompteradapters.IsOverrideQuestion(overrideByID), "by slot": prompteradapters.IsOverrideQuestion(overrideBySlot),
		"free text": prompteradapters.IsOverrideQuestion(notAConfirm), "no underscore": prompteradapters.IsOverrideQuestion(noUnderscore)}
	expectedIsOverride := map[string]bool{"by id": true, "by slot": true, "free text": false, "no underscore": false}
	if !reflect.DeepEqual(isOverrideCases, expectedIsOverride) {
		t.Errorf("IsOverrideQuestion: expected %v, got %v", expectedIsOverride, isOverrideCases)
	}
	for _, question := range []sharedmodels.Question{overrideByID, overrideBySlot, overrideWithDefaultYes} {
		t.Run(question.ID, func(t *testing.T) {
			prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)

			answer := personaTestAsk(t, prompter, question)

			if !reflect.DeepEqual(answer.Values, []string{"no"}) || answer.UsedDefault {
				t.Errorf("expected no with used_default false, got %q used_default %v", answer.Values, answer.UsedDefault)
			}
			exchange := personaTestLastExchange(t, prompter)
			if len(exchange.RevealedRequirementIDs) != 0 || exchange.Gate != "" || exchange.PersonaApproved {
				t.Errorf("an override must reveal and approve nothing, got %+v", exchange)
			}
		})
	}
	t.Run("a free-text question ending in _override is matched as usual", func(t *testing.T) {
		prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)

		answer := personaTestAsk(t, prompter, notAConfirm)

		if !reflect.DeepEqual(answer.Values, []string{"Show me each application first; I submit it myself."}) {
			t.Errorf("expected H2's answer, got %q", answer.Values)
		}
	})
}

// T27 (R21, E39): gate approvals are recorded on exchanges and answer events, and ApprovedGates lists them.
func TestPersonaRecordsGateApprovalsOnExchangesAndEvents(t *testing.T) {
	persona := personaTestJobSearchPersona()
	persona.Gates = map[string]string{"accept": "approve", "sign_intent": "approve", "design_pick": "a"}
	sink := &testutil.RecordingEventSink{}
	prompter := personaTestNewPrompter(t, persona, sink)
	approvedBeforeAnything := prompter.ApprovedGates()

	personaTestAsk(t, prompter, personaTestAcceptQuestion())
	personaTestAsk(t, prompter, personaTestSignQuestion())
	personaTestAsk(t, prompter, personaTestSignQuestion())
	personaTestAsk(t, prompter, sharedmodels.Question{ID: "q7", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?"})

	if approvedBeforeAnything == nil || len(approvedBeforeAnything) != 0 {
		t.Errorf("expected an empty, non-nil list before any question, got %#v", approvedBeforeAnything)
	}
	if !reflect.DeepEqual(prompter.ApprovedGates(), []string{"accept", "sign_intent"}) {
		t.Errorf("expected [accept sign_intent], got %v", prompter.ApprovedGates())
	}
	transcript := prompter.Transcript()
	if transcript[0].Gate != "accept" || !transcript[0].PersonaApproved || transcript[1].Gate != "sign_intent" {
		t.Errorf("gate fields not recorded on the exchanges: %+v", transcript)
	}
	if transcript[3].Gate != "" || transcript[3].PersonaApproved {
		t.Errorf("a non-gate exchange must have no gate fields, got %+v", transcript[3])
	}
	answerEvents := personaTestEventsOfType(sink.Events, eventadapters.EventTypeAnswer)
	if len(answerEvents) != 4 {
		t.Fatalf("expected 4 answer events, got %d", len(answerEvents))
	}
	acceptData := personaTestEventData(t, answerEvents[0])
	acceptApproved, _ := acceptData["persona_approved"].(bool)
	if acceptData["gate"] != "accept" || !acceptApproved {
		t.Errorf("expected gate accept and persona_approved true, got %v", acceptData)
	}
	nonGateData := personaTestEventData(t, answerEvents[3])
	if _, hasGate := nonGateData["gate"]; hasGate {
		t.Errorf("a non-gate answer event must not have a gate key, got %v", nonGateData)
	}
	if _, hasApproved := nonGateData["persona_approved"]; hasApproved {
		t.Errorf("a non-gate answer event must not have persona_approved, got %v", nonGateData)
	}

	rejectingPersona := personaTestJobSearchPersona()
	rejectingPersona.Gates = map[string]string{"sign_intent": "reject"}
	rejectingSink := &testutil.RecordingEventSink{}
	rejectingPrompter := personaTestNewPrompter(t, rejectingPersona, rejectingSink)
	personaTestAsk(t, rejectingPrompter, personaTestSignQuestion())
	rejectData := personaTestEventData(t, personaTestEventsOfType(rejectingSink.Events, eventadapters.EventTypeAnswer)[0])
	rejectApproved, rejectHasFlag := rejectData["persona_approved"].(bool)
	if rejectData["gate"] != "sign_intent" || rejectApproved || !rejectHasFlag {
		t.Errorf("a rejected gate must still carry gate and persona_approved false, got %v", rejectData)
	}
	if rejectingPrompter.ApprovedGates() == nil || len(rejectingPrompter.ApprovedGates()) != 0 {
		t.Errorf("expected no approved gates, got %#v", rejectingPrompter.ApprovedGates())
	}
}

// T38 (R10, edge E32): a choice that matches an option label answers with that option's value.
func TestPersonaChoiceMatchedByLabelAnswersTheOptionValue(t *testing.T) {
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)
	question := sharedmodels.Question{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How should applications be handled?",
		Options: []sharedmodels.QuestionOption{{Value: "auto", Label: "Fully automatic"}, {Value: "d", Label: "  DRAFT ONLY "}}}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"d"}) {
		t.Errorf("expected the option value d, got %q", answer.Values)
	}
	if !reflect.DeepEqual(personaTestLastExchange(t, prompter).RevealedRequirementIDs, []string{"H2"}) {
		t.Errorf("expected H2 revealed")
	}
}

// T39 (R14, edge E39, decision D??: a nil clock means time.Now): a prompter built without a clock still stamps its events.
func TestPersonaPrompterWithoutAClockUsesTheCurrentTime(t *testing.T) {
	sink := &testutil.RecordingEventSink{}
	prompter, err := prompteradapters.NewPersonaPrompter(personaTestJobSearchPersona(), sink, personaTestRunID, nil)
	if err != nil {
		t.Fatalf("expected the prompter to build without a clock, got %v", err)
	}

	answer, askError := prompter.Ask(sharedmodels.Question{ID: "q7", Kind: sharedmodels.QuestionKindFreeText, Text: "Anything else?"})

	if askError != nil || len(answer.Values) != 1 {
		t.Fatalf("expected an answer, got %v", askError)
	}
	if len(sink.Events) != 2 || sink.Events[0].At.IsZero() || sink.Events[1].At.IsZero() {
		t.Errorf("expected two events stamped with a real time, got %+v", sink.Events)
	}
}

// T40 (R19, edge E40): design_pick recommended on a question without a recommendation cannot be answered (exit 5).
func TestPersonaDesignPickRecommendedWithoutARecommendationIsUnanswered(t *testing.T) {
	sink := &testutil.RecordingEventSink{}
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), sink)

	_, err := prompter.Ask(personaTestDesignPickQuestion(""))

	var unanswered *bencherrors.ErrPersonaGateUnanswered
	if !errors.As(err, &unanswered) {
		t.Fatalf("expected *apperrors.ErrPersonaGateUnanswered, got %T: %v", err, err)
	}
	if unanswered.Gate != "design_pick" || unanswered.Reason != `variant "" is not an option` {
		t.Errorf("expected design_pick with reason variant \"\" is not an option, got %+v", unanswered)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
		t.Errorf("expected exit 5, got %d", sharederrors.ExitCodeFor(err))
	}
	if len(personaTestEventsOfType(sink.Events, eventadapters.EventTypeAnswer)) != 0 || len(prompter.Transcript()) != 0 {
		t.Errorf("expected no answer event and nothing recorded")
	}
}

// personaTestTypedOtherQuestion is a single choice about the persona's sources that also takes a typed answer.
func personaTestTypedOtherQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "intake.inputs", Slot: "inputs", Text: "Where do the postings come from?",
		Kind: sharedmodels.QuestionKindSingleChoice, Options: personaTestOptions("LinkedIn", "Indeed"), AllowOther: true}
}

func TestPersonaTypesItsOwnAnswerWhenNoOptionFitsAndTheQuestionAllowsIt(t *testing.T) {
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)

	answer := personaTestAsk(t, prompter, personaTestTypedOtherQuestion())

	expected := []string{"I get Greenhouse and Lever job alert emails; use those."}
	if !reflect.DeepEqual(answer.Values, expected) || answer.UsedDefault {
		t.Fatalf("expected the persona's own words %v, got %+v", expected, answer)
	}
	if exchange := personaTestLastExchange(t, prompter); !reflect.DeepEqual(exchange.RevealedRequirementIDs, []string{"H3"}) {
		t.Fatalf("expected H3 revealed, got %v", exchange.RevealedRequirementIDs)
	}
}

func TestPersonaTypesItsAnswerNotItsFirstChoiceWhenNoOptionMatchesAndTheQuestionAllowsIt(t *testing.T) {
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)
	question := sharedmodels.Question{ID: "intake.filters", Slot: "filters", Text: "Which roles should it keep?",
		Kind: sharedmodels.QuestionKindSingleChoice, Options: personaTestOptions("on-site", "hybrid"), AllowOther: true}

	answer := personaTestAsk(t, prompter, question)

	expected := []string{"Remote only, and the team must be in a European time zone."}
	if !reflect.DeepEqual(answer.Values, expected) {
		t.Fatalf("expected the persona's typed answer %v, got %+v", expected, answer)
	}
	if exchange := personaTestLastExchange(t, prompter); !reflect.DeepEqual(exchange.RevealedRequirementIDs, []string{"H1"}) {
		t.Fatalf("expected H1 revealed, got %v", exchange.RevealedRequirementIDs)
	}
}

func TestPersonaJoinsEveryTouchedAnswerWhenNoOptionMatchesAndRevealsAllOfThem(t *testing.T) {
	persona := personaTestJobSearchPersona()
	persona.HiddenRequirements = []sharedmodels.HiddenRequirement{
		{ID: "H1", Text: "t1", Slots: []string{"schedule"}, Answer: "Every Monday.", Choices: []string{"weekly"}, Recall: persona.HiddenRequirements[0].Recall},
		{ID: "H2", Text: "t2", Slots: []string{"schedule"}, Answer: "At 9am.", Recall: persona.HiddenRequirements[0].Recall},
	}
	prompter := personaTestNewPrompter(t, persona, nil)
	question := sharedmodels.Question{ID: "intake.schedule", Slot: "schedule", Text: "When should it run?",
		Kind: sharedmodels.QuestionKindSingleChoice, Options: personaTestOptions("hourly", "daily"), AllowOther: true}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"Every Monday. At 9am."}) {
		t.Fatalf("expected both answers joined, got %+v", answer)
	}
	if exchange := personaTestLastExchange(t, prompter); !reflect.DeepEqual(exchange.RevealedRequirementIDs, []string{"H1", "H2"}) {
		t.Fatalf("expected H1 and H2 revealed, got %v", exchange.RevealedRequirementIDs)
	}
}

func TestPersonaPicksTheMatchingOptionOfTheFirstMatchingRequirementOnlyWhenTypedAnswersAreAllowed(t *testing.T) {
	persona := personaTestJobSearchPersona()
	persona.HiddenRequirements = []sharedmodels.HiddenRequirement{
		{ID: "H1", Text: "t1", Slots: []string{"schedule"}, Answer: "Every Monday.", Choices: []string{"weekly"}, Recall: persona.HiddenRequirements[0].Recall},
		{ID: "H2", Text: "t2", Slots: []string{"schedule"}, Answer: "At 9am.", Recall: persona.HiddenRequirements[0].Recall},
	}
	prompter := personaTestNewPrompter(t, persona, nil)
	question := sharedmodels.Question{ID: "intake.schedule", Slot: "schedule", Text: "When should it run?",
		Kind: sharedmodels.QuestionKindSingleChoice, Options: personaTestOptions("daily", "weekly"), AllowOther: true}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"weekly"}) {
		t.Fatalf("expected the matching option weekly, got %+v", answer)
	}
	if exchange := personaTestLastExchange(t, prompter); !reflect.DeepEqual(exchange.RevealedRequirementIDs, []string{"H1"}) {
		t.Fatalf("expected only H1 revealed, got %v", exchange.RevealedRequirementIDs)
	}
}

func TestPersonaStillPicksAMatchingOptionWhenTheQuestionAllowsTypedAnswers(t *testing.T) {
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)
	question := sharedmodels.Question{ID: "intake.filters", Slot: "filters", Text: "Which roles should it keep?",
		Kind: sharedmodels.QuestionKindSingleChoice, Options: personaTestOptions("on-site", "Remote"), AllowOther: true}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"Remote"}) {
		t.Fatalf("expected the matching option value Remote, got %+v", answer)
	}
}

func TestPersonaTakesATypedDefaultOfAnUntouchedTypedOtherQuestion(t *testing.T) {
	prompter := personaTestNewPrompter(t, personaTestJobSearchPersona(), nil)
	question := sharedmodels.Question{ID: "intake.cadence", Slot: "cadence", Text: "How often should it run?",
		Kind: sharedmodels.QuestionKindSingleChoice, Options: personaTestOptions("hourly", "daily"), AllowOther: true, Default: "every weekday at 9"}

	answer := personaTestAsk(t, prompter, question)

	if !reflect.DeepEqual(answer.Values, []string{"every weekday at 9"}) || !answer.UsedDefault {
		t.Fatalf("expected the typed default, got %+v", answer)
	}
}
