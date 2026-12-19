package execution_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	execution "harness_cli/internal/services/execution"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/executionerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/pipeline"
	"harness_cli/internal/testutil"
)

// execTestAnswerEventData is the data of an answer event, including the override fields of §4.6.
type execTestAnswerEventData struct {
	QuestionID     string `json:"question_id"`
	Text           string `json:"text"`
	UsedDefault    bool   `json:"used_default"`
	OverriddenRule string `json:"overridden_rule"`
	From           string `json:"from"`
}

// execTestPersona is a valid persona with one hidden requirement (slot preferences) and the given gates block.
func execTestPersona(gates map[string]string) *sharedmodels.Persona {
	return &sharedmodels.Persona{
		SchemaVersion:         sharedmodels.CurrentPersonaSchemaVersion,
		ID:                    "exec-tester",
		Name:                  "Robin, who wants remote roles",
		DefaultFreeTextAnswer: "No preference; use your best judgement.",
		Gates:                 gates,
		HiddenRequirements: []sharedmodels.HiddenRequirement{
			{
				ID:       "H1",
				Text:     "Only remote roles.",
				Slots:    []string{"preferences"},
				Keywords: []string{"remote"},
				Answer:   "Remote only, please.",
				Recall:   sharedmodels.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"remote"}},
			},
		},
	}
}

// execTestSignQuestion is the S69 sign-intent gate question.
func execTestSignQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: pipeline.PipelineSignQuestionID, Kind: sharedmodels.QuestionKindConfirm, Text: "Sign the intent contract?", Default: sharedmodels.ConfirmAnswerNo}
}

// execTestDesignPickQuestion is the S38 design-pick gate question with three options, b recommended.
func execTestDesignPickQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "design.pick_variant", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Pick a design variant",
		Options: []sharedmodels.QuestionOption{{Value: "a"}, {Value: "b"}, {Value: "c"}}, Recommended: "b"}
}

// execTestSingleDesignQuestion is the S05 one-variant design gate question with accept recommended.
func execTestSingleDesignQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "design.single_variant", Kind: sharedmodels.QuestionKindSingleChoice, Text: "What do you want to do with this design?",
		Options: []sharedmodels.QuestionOption{{Value: "accept"}, {Value: "change"}, {Value: "alternatives"}}, Recommended: "accept"}
}

// execTestAcceptQuestion is the S49 acceptance gate question.
func execTestAcceptQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "acceptance.decision", Kind: sharedmodels.QuestionKindConfirm, Text: "Accept the labelled samples?", Default: sharedmodels.ConfirmAnswerNo}
}

// execTestNewHeadlessPrompter wraps a source in the headless rules with the exec run id and the fixed clock.
func execTestNewHeadlessPrompter(source types.Prompter, sink types.EventSink, emitQuestionEvents bool) *execution.HeadlessPrompter {
	return &execution.HeadlessPrompter{Source: source, EventSink: sink, EmitQuestionEvents: emitQuestionEvents, RunID: execTestRunID, Clock: testutil.FixedClock()}
}

// execTestAnswerEvents decodes every answer event the sink received.
func execTestAnswerEvents(t *testing.T, sink *execRecordingEventSink) []execTestAnswerEventData {
	t.Helper()
	answerEvents := []execTestAnswerEventData{}
	for _, event := range sink.events {
		if event.Type != eventadapters.EventTypeAnswer {
			continue
		}
		var data execTestAnswerEventData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("could not decode answer data %s: %v", event.Data, err)
		}
		answerEvents = append(answerEvents, data)
	}
	return answerEvents
}

// execTestOverrideEvents returns the answer events that name an override rule.
func execTestOverrideEvents(t *testing.T, sink *execRecordingEventSink) []execTestAnswerEventData {
	t.Helper()
	overrideEvents := []execTestAnswerEventData{}
	for _, data := range execTestAnswerEvents(t, sink) {
		if data.OverriddenRule != "" {
			overrideEvents = append(overrideEvents, data)
		}
	}
	return overrideEvents
}

// T08 (R07, D05, E10; finder E-36, E-37): a confirm whose ID or Slot ends in _override is answered no without asking
// the source, an override never_override_must_gap with from "not asked" is recorded and an answer event says so.
// Near misses (_overrides, other letter case) and non-confirm questions go to the source as usual.
func TestHeadlessPrompterAnswersMustGapOverrideNo(t *testing.T) {
	yesAnswer := func(questionID string) sharedmodels.Answer {
		return sharedmodels.Answer{QuestionID: questionID, Values: []string{sharedmodels.ConfirmAnswerYes}}
	}
	testCases := []struct {
		name             string
		question         sharedmodels.Question
		sourceAnswer     sharedmodels.Answer
		expectedOverride bool
	}{
		{name: "id ends in _override", question: sharedmodels.Question{ID: "G3_override", Kind: sharedmodels.QuestionKindConfirm, Text: "Override gap G3?", Default: "no"},
			sourceAnswer: yesAnswer("G3_override"), expectedOverride: true},
		{name: "slot ends in _override", question: sharedmodels.Question{ID: "gaps.q1", Slot: "G3_override", Kind: sharedmodels.QuestionKindConfirm, Text: "Override gap G3?", Default: "no"},
			sourceAnswer: yesAnswer("gaps.q1"), expectedOverride: true},
		{name: "near miss _overrides", question: sharedmodels.Question{ID: "G3_overrides", Kind: sharedmodels.QuestionKindConfirm, Text: "Keep overrides?", Default: "no"},
			sourceAnswer: yesAnswer("G3_overrides")},
		{name: "upper case suffix", question: sharedmodels.Question{ID: "G3_OVERRIDE", Kind: sharedmodels.QuestionKindConfirm, Text: "Override?", Default: "no"},
			sourceAnswer: yesAnswer("G3_OVERRIDE")},
		{name: "not a confirm", question: sharedmodels.Question{ID: "note_override", Kind: sharedmodels.QuestionKindFreeText, Text: "Why override?"},
			sourceAnswer: sharedmodels.Answer{QuestionID: "note_override", Values: []string{"because"}}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			source := &execScriptedPrompter{answers: map[string]sharedmodels.Answer{testCase.question.ID: testCase.sourceAnswer}}
			sink := &execRecordingEventSink{}
			prompter := execTestNewHeadlessPrompter(source, sink, true)

			answer, err := prompter.Ask(testCase.question)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if prompter.QuestionsAsked != 1 {
				t.Errorf("expected one question counted, got %d", prompter.QuestionsAsked)
			}
			if !testCase.expectedOverride {
				if len(source.asked) != 1 || strings.Join(answer.Values, ",") != strings.Join(testCase.sourceAnswer.Values, ",") {
					t.Errorf("expected the source's answer %v, got %v (asked %v)", testCase.sourceAnswer.Values, answer.Values, source.asked)
				}
				if len(prompter.Overrides) != 0 {
					t.Errorf("expected no override, got %v", prompter.Overrides)
				}
				return
			}
			if len(source.asked) != 0 {
				t.Errorf("expected the source never asked, got %v", source.asked)
			}
			if answer.QuestionID != testCase.question.ID || strings.Join(answer.Values, ",") != sharedmodels.ConfirmAnswerNo {
				t.Errorf("expected no, got %#v", answer)
			}
			expectedOverride := types.ExecOverride{QuestionID: testCase.question.ID, From: "not asked", To: "no", Rule: eventadapters.ExecOverrideNeverOverrideMustGap}
			if len(prompter.Overrides) != 1 || prompter.Overrides[0] != expectedOverride {
				t.Errorf("expected override %#v, got %#v", expectedOverride, prompter.Overrides)
			}
			overrideEvents := execTestOverrideEvents(t, sink)
			if len(overrideEvents) != 1 || overrideEvents[0].OverriddenRule != "never_override_must_gap" || overrideEvents[0].From != "not asked" ||
				overrideEvents[0].Text != "no" || overrideEvents[0].QuestionID != testCase.question.ID {
				t.Errorf("expected one override answer event, got %#v", overrideEvents)
			}
		})
	}
}

// T09 (R08, D06, E12; finder E-38): a confirm yes that came from the default becomes no with an override
// default_never_approves from "yes"; an explicit yes, a default no and a non-confirm default are untouched.
func TestHeadlessPrompterTurnsDefaultYesIntoNo(t *testing.T) {
	notifyQuestion := sharedmodels.Question{ID: "notify", Kind: sharedmodels.QuestionKindConfirm, Text: "Send a weekly digest?", Default: sharedmodels.ConfirmAnswerYes}
	autonomyQuestion := sharedmodels.Question{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?",
		Options: []sharedmodels.QuestionOption{{Value: "L1"}, {Value: "L2"}}, Default: "L1"}
	testCases := []struct {
		name                   string
		question               sharedmodels.Question
		sourceAnswer           sharedmodels.Answer
		expectedValue          string
		expectedOverride       bool
		expectedFromDefaultsAt int
	}{
		{name: "default yes", question: notifyQuestion, sourceAnswer: sharedmodels.Answer{QuestionID: "notify", Values: []string{"yes"}, UsedDefault: true},
			expectedValue: "no", expectedOverride: true, expectedFromDefaultsAt: -1},
		{name: "explicit yes", question: notifyQuestion, sourceAnswer: sharedmodels.Answer{QuestionID: "notify", Values: []string{"yes"}},
			expectedValue: "yes", expectedFromDefaultsAt: 0},
		{name: "default no", question: execTestSignQuestion(), sourceAnswer: sharedmodels.Answer{QuestionID: pipeline.PipelineSignQuestionID, Values: []string{"no"}, UsedDefault: true},
			expectedValue: "no", expectedFromDefaultsAt: 1},
		{name: "non-confirm default", question: autonomyQuestion, sourceAnswer: sharedmodels.Answer{QuestionID: "q3", Values: []string{"L1"}, UsedDefault: true},
			expectedValue: "L1", expectedFromDefaultsAt: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			source := &execScriptedPrompter{answers: map[string]sharedmodels.Answer{testCase.question.ID: testCase.sourceAnswer}}
			sink := &execRecordingEventSink{}
			prompter := execTestNewHeadlessPrompter(source, sink, true)

			answer, err := prompter.Ask(testCase.question)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if strings.Join(answer.Values, ",") != testCase.expectedValue {
				t.Errorf("expected %q, got %v", testCase.expectedValue, answer.Values)
			}
			if testCase.expectedFromDefaultsAt >= 0 && prompter.AnswersFromDefaults != testCase.expectedFromDefaultsAt {
				t.Errorf("expected %d answers from defaults, got %d", testCase.expectedFromDefaultsAt, prompter.AnswersFromDefaults)
			}
			if !testCase.expectedOverride {
				if len(prompter.Overrides) != 0 || len(execTestOverrideEvents(t, sink)) != 0 {
					t.Errorf("expected no override, got %v", prompter.Overrides)
				}
				return
			}
			expectedOverride := types.ExecOverride{QuestionID: testCase.question.ID, From: "yes", To: "no", Rule: eventadapters.ExecOverrideDefaultNeverApproves}
			if len(prompter.Overrides) != 1 || prompter.Overrides[0] != expectedOverride {
				t.Errorf("expected override %#v, got %#v", expectedOverride, prompter.Overrides)
			}
			overrideEvents := execTestOverrideEvents(t, sink)
			if len(overrideEvents) != 1 || overrideEvents[0].OverriddenRule != "default_never_approves" || overrideEvents[0].From != "yes" || overrideEvents[0].Text != "no" {
				t.Errorf("expected one override answer event, got %#v", overrideEvents)
			}
		})
	}
}

// T10 (R09, E13): with no --answers or --persona a question with a default gets that default, a question without one
// is ErrExecAnswerRequired (exit 2), and a default yes still becomes no through the headless rules.
func TestDefaultsOnlyPrompterUsesDefaultOrReturnsAnswerRequired(t *testing.T) {
	withDefault := sharedmodels.Question{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?",
		Options: []sharedmodels.QuestionOption{{Value: "L1"}, {Value: "L2"}}, Default: "L2"}
	withoutDefault := sharedmodels.Question{ID: "q4", Slot: "accounts", Kind: sharedmodels.QuestionKindFreeText, Text: "Which accounts?"}
	defaultYes := sharedmodels.Question{ID: "notify", Kind: sharedmodels.QuestionKindConfirm, Text: "Send a weekly digest?", Default: sharedmodels.ConfirmAnswerYes}

	defaultAnswer, defaultError := execution.DefaultsOnlyPrompter{}.Ask(withDefault)
	_, missingError := execution.DefaultsOnlyPrompter{}.Ask(withoutDefault)
	headless := execTestNewHeadlessPrompter(execution.DefaultsOnlyPrompter{}, &execRecordingEventSink{}, true)
	defaultYesAnswer, defaultYesError := headless.Ask(defaultYes)

	if defaultError != nil || strings.Join(defaultAnswer.Values, ",") != "L2" || !defaultAnswer.UsedDefault || defaultAnswer.QuestionID != "q3" {
		t.Errorf("expected the default L2, got %#v and %v", defaultAnswer, defaultError)
	}
	var answerRequired *executionerrors.ErrExecAnswerRequired
	if !errors.As(missingError, &answerRequired) || answerRequired.QuestionID != "q4" || answerRequired.Slot != "accounts" {
		t.Fatalf("expected ErrExecAnswerRequired for q4, got %T: %v", missingError, missingError)
	}
	if sharederrors.ExitCodeFor(missingError) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(missingError))
	}
	if defaultYesError != nil || strings.Join(defaultYesAnswer.Values, ",") != "no" {
		t.Errorf("expected a default yes to become no, got %#v and %v", defaultYesAnswer, defaultYesError)
	}
	if len(headless.Overrides) != 1 || headless.Overrides[0].Rule != eventadapters.ExecOverrideDefaultNeverApproves {
		t.Errorf("expected a default_never_approves override, got %#v", headless.Overrides)
	}
}

// T11 (R11): for the answer file and the defaults-only source the prompter emits a question event before asking and
// an answer event after, stamped with the exec run id and the clock; with emitQuestionEvents false it emits none.
func TestHeadlessPrompterEmitsQuestionAndAnswerEventsForAnswerFile(t *testing.T) {
	question := sharedmodels.Question{ID: "q3", Slot: "autonomy", Kind: sharedmodels.QuestionKindSingleChoice, Text: "How much should run without you?",
		Options: []sharedmodels.QuestionOption{{Value: "L1"}, {Value: "L2"}}}
	answer := sharedmodels.Answer{QuestionID: "q3", Values: []string{"L1"}}

	emittingSink := &execRecordingEventSink{}
	emittingPrompter := execTestNewHeadlessPrompter(&execScriptedPrompter{answers: map[string]sharedmodels.Answer{"q3": answer}}, emittingSink, true)
	silentSink := &execRecordingEventSink{}
	silentPrompter := execTestNewHeadlessPrompter(&execScriptedPrompter{answers: map[string]sharedmodels.Answer{"q3": answer}}, silentSink, false)

	_, emittingError := emittingPrompter.Ask(question)
	_, silentError := silentPrompter.Ask(question)

	if emittingError != nil || silentError != nil {
		t.Fatalf("expected no errors, got %v and %v", emittingError, silentError)
	}
	if len(emittingSink.events) != 2 || emittingSink.events[0].Type != eventadapters.EventTypeQuestion || emittingSink.events[1].Type != eventadapters.EventTypeAnswer {
		t.Fatalf("expected a question then an answer event, got %#v", emittingSink.events)
	}
	for _, event := range emittingSink.events {
		if event.RunID != execTestRunID || !event.At.Equal(testutil.FixedTime) || event.SchemaVersion != eventadapters.CurrentEventSchemaVersion {
			t.Errorf("expected the exec run id, the clock and version 1, got %#v", event)
		}
	}
	var questionData types.QuestionData
	if err := json.Unmarshal(emittingSink.events[0].Data, &questionData); err != nil || questionData.QuestionID != "q3" || questionData.Text != question.Text {
		t.Errorf("unexpected question data %s", emittingSink.events[0].Data)
	}
	answerEvents := execTestAnswerEvents(t, emittingSink)
	if len(answerEvents) != 1 || answerEvents[0].QuestionID != "q3" || answerEvents[0].Text != "L1" || answerEvents[0].OverriddenRule != "" {
		t.Errorf("unexpected answer data %#v", answerEvents)
	}
	if len(silentSink.events) != 0 {
		t.Errorf("expected no events when emitQuestionEvents is false, got %#v", silentSink.events)
	}
}

// T27 (R19, D12, E25-E28): with the real S59 persona prompter only the gates block approves: listed gates pass
// through unchanged, an unlisted confirm gate stays no with no override, an _override confirm is no without asking
// the persona, a default yes becomes no, and an unlisted design pick returns ErrPersonaGateUnanswered unchanged.
func TestHeadlessPrompterApprovesOnlyTheGatesThePersonaLists(t *testing.T) {
	overrideQuestion := sharedmodels.Question{ID: "G1_override", Kind: sharedmodels.QuestionKindConfirm, Text: "Override gap G1?", Default: sharedmodels.ConfirmAnswerNo}
	digestQuestion := sharedmodels.Question{ID: "digest", Slot: "digest", Kind: sharedmodels.QuestionKindConfirm, Text: "Send a weekly digest?", Default: sharedmodels.ConfirmAnswerYes}

	t.Run("seed persona gates block", func(t *testing.T) {
		sink := &execRecordingEventSink{}
		persona, err := prompteradapters.NewPersonaPrompter(execTestPersona(map[string]string{
			sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove, sharedmodels.PersonaGateDesignPick: sharedmodels.PersonaGatePickRecommended,
		}), sink, execTestRunID, testutil.FixedClock())
		if err != nil {
			t.Fatalf("could not build the persona prompter: %v", err)
		}
		prompter := execTestNewHeadlessPrompter(persona, sink, false)

		signAnswer, signError := prompter.Ask(execTestSignQuestion())
		pickAnswer, pickError := prompter.Ask(execTestDesignPickQuestion())
		acceptAnswer, acceptError := prompter.Ask(execTestAcceptQuestion())
		overrideAnswer, overrideError := prompter.Ask(overrideQuestion)
		digestAnswer, digestError := prompter.Ask(digestQuestion)

		for _, askError := range []error{signError, pickError, acceptError, overrideError, digestError} {
			if askError != nil {
				t.Fatalf("expected no errors, got %v", askError)
			}
		}
		if strings.Join(signAnswer.Values, ",") != "yes" || signAnswer.UsedDefault {
			t.Errorf("expected the listed sign gate to pass through as yes, got %#v", signAnswer)
		}
		if strings.Join(pickAnswer.Values, ",") != "b" {
			t.Errorf("expected the recommended variant b, got %#v", pickAnswer)
		}
		if strings.Join(acceptAnswer.Values, ",") != "no" {
			t.Errorf("expected the unlisted acceptance gate to stay no, got %#v", acceptAnswer)
		}
		if strings.Join(overrideAnswer.Values, ",") != "no" || strings.Join(digestAnswer.Values, ",") != "no" {
			t.Errorf("expected the override and the default yes to be no, got %#v and %#v", overrideAnswer, digestAnswer)
		}
		for _, exchange := range persona.Transcript() {
			if exchange.QuestionID == overrideQuestion.ID {
				t.Errorf("expected the persona never asked the override question")
			}
		}
		rules := []string{}
		for _, override := range prompter.Overrides {
			rules = append(rules, override.QuestionID+":"+override.Rule)
		}
		if strings.Join(rules, ",") != "G1_override:never_override_must_gap,digest:default_never_approves" {
			t.Errorf("expected only the override and the default yes recorded, got %v", rules)
		}
		if strings.Join(persona.ApprovedGates(), ",") != "design_pick,sign_intent" {
			t.Errorf("expected design_pick and sign_intent approved, got %v", persona.ApprovedGates())
		}
		if prompter.QuestionsAsked != 5 {
			t.Errorf("expected five questions counted, got %d", prompter.QuestionsAsked)
		}
	})

	t.Run("seed persona single design gate", func(t *testing.T) {
		sink := &execRecordingEventSink{}
		persona, err := prompteradapters.NewPersonaPrompter(execTestPersona(map[string]string{
			sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove, sharedmodels.PersonaGateDesignPick: sharedmodels.PersonaGatePickRecommended,
		}), sink, execTestRunID, testutil.FixedClock())
		if err != nil {
			t.Fatalf("could not build the persona prompter: %v", err)
		}
		prompter := execTestNewHeadlessPrompter(persona, sink, false)

		signAnswer, signError := prompter.Ask(execTestSignQuestion())
		singleAnswer, singleError := prompter.Ask(execTestSingleDesignQuestion())

		if signError != nil || singleError != nil {
			t.Fatalf("expected both gates answered, got %v and %v", signError, singleError)
		}
		if strings.Join(signAnswer.Values, ",") != "yes" || strings.Join(singleAnswer.Values, ",") != "accept" || singleAnswer.UsedDefault {
			t.Errorf("expected yes and accept from the listed gates, got %#v and %#v", signAnswer, singleAnswer)
		}
		if strings.Join(persona.ApprovedGates(), ",") != "design_pick,sign_intent" {
			t.Errorf("expected design_pick and sign_intent approved, got %v", persona.ApprovedGates())
		}
		if len(prompter.Overrides) != 0 {
			t.Errorf("expected no overrides, got %v", prompter.Overrides)
		}
	})

	t.Run("unlisted single design pick fails closed", func(t *testing.T) {
		persona, err := prompteradapters.NewPersonaPrompter(execTestPersona(map[string]string{sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove}), nil, execTestRunID, testutil.FixedClock())
		if err != nil {
			t.Fatalf("could not build the persona prompter: %v", err)
		}
		prompter := execTestNewHeadlessPrompter(persona, &execRecordingEventSink{}, false)

		_, pickError := prompter.Ask(execTestSingleDesignQuestion())

		var gateUnanswered *bencherrors.ErrPersonaGateUnanswered
		if !errors.As(pickError, &gateUnanswered) || gateUnanswered.Gate != sharedmodels.PersonaGateDesignPick || gateUnanswered.Reason != "not listed in gates" {
			t.Fatalf("expected ErrPersonaGateUnanswered for design_pick, got %T: %v", pickError, pickError)
		}
		if sharederrors.ExitCodeFor(pickError) != sharederrors.ExitCodeGateNotPassed {
			t.Errorf("expected exit 5, got %d", sharederrors.ExitCodeFor(pickError))
		}
		if len(persona.Transcript()) != 0 || len(persona.ApprovedGates()) != 0 {
			t.Errorf("expected no transcript and no approved gates, got %#v and %v", persona.Transcript(), persona.ApprovedGates())
		}
	})

	t.Run("no gates block", func(t *testing.T) {
		persona, err := prompteradapters.NewPersonaPrompter(execTestPersona(nil), nil, execTestRunID, testutil.FixedClock())
		if err != nil {
			t.Fatalf("could not build the persona prompter: %v", err)
		}
		prompter := execTestNewHeadlessPrompter(persona, &execRecordingEventSink{}, false)

		signAnswer, signError := prompter.Ask(execTestSignQuestion())

		if signError != nil || strings.Join(signAnswer.Values, ",") != "no" {
			t.Errorf("expected sign no (fail closed), got %#v and %v", signAnswer, signError)
		}
		if len(prompter.Overrides) != 0 || len(persona.ApprovedGates()) != 0 {
			t.Errorf("expected no overrides and no approved gates, got %v and %v", prompter.Overrides, persona.ApprovedGates())
		}
	})

	t.Run("unlisted design pick", func(t *testing.T) {
		persona, err := prompteradapters.NewPersonaPrompter(execTestPersona(map[string]string{sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove}), nil, execTestRunID, testutil.FixedClock())
		if err != nil {
			t.Fatalf("could not build the persona prompter: %v", err)
		}
		sink := &execRecordingEventSink{}
		prompter := execTestNewHeadlessPrompter(persona, sink, false)

		_, signError := prompter.Ask(execTestSignQuestion())
		_, pickError := prompter.Ask(execTestDesignPickQuestion())

		if signError != nil {
			t.Fatalf("expected the sign question answered, got %v", signError)
		}
		var gateUnanswered *bencherrors.ErrPersonaGateUnanswered
		if !errors.As(pickError, &gateUnanswered) || gateUnanswered.Gate != sharedmodels.PersonaGateDesignPick {
			t.Fatalf("expected ErrPersonaGateUnanswered for design_pick, got %T: %v", pickError, pickError)
		}
		if sharederrors.ExitCodeFor(pickError) != sharederrors.ExitCodeGateNotPassed {
			t.Errorf("expected exit 5, got %d", sharederrors.ExitCodeFor(pickError))
		}
		if prompter.QuestionsAsked != 2 || len(prompter.Overrides) != 0 || len(sink.events) != 0 {
			t.Errorf("expected both questions counted, no override and no answer event, got %d, %v and %d events",
				prompter.QuestionsAsked, prompter.Overrides, len(sink.events))
		}
		if len(persona.Transcript()) != 1 || strings.Join(persona.ApprovedGates(), ",") != "sign_intent" {
			t.Errorf("expected only the sign answer recorded, got %#v", persona.Transcript())
		}
	})
}

// personAnswerSource is an answer source with a person behind it.
type personAnswerSource struct{ execution.DefaultsOnlyPrompter }

func (personAnswerSource) AsksPerson() bool { return true }

// D102 (B1): the headless prompter says what its source says: the defaults are no person.
func TestHeadlessPrompterPassesOnWhetherAPersonAnswers(t *testing.T) {
	if prompter := (&execution.HeadlessPrompter{Source: execution.DefaultsOnlyPrompter{}}); prompter.AsksPerson() {
		t.Error("expected no person behind the defaults")
	}
	if prompter := (&execution.HeadlessPrompter{Source: personAnswerSource{}}); !prompter.AsksPerson() {
		t.Error("expected the person behind the source")
	}
}
