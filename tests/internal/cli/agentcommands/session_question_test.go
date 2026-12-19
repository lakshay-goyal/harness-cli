package agentcommands_test

import (
	"strings"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/models/sharedmodels"
)

// openFreeTextQuestion shows a free-text question with the given suggestion and default.
func openFreeTextQuestion(t *testing.T, recommended string, defaultAnswer string) (*agentcommands.SessionModel, chan types.QuestionReply) {
	t.Helper()
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)
	question := sharedmodels.Question{ID: "irreversible_actions", Slot: "irreversible_actions", Text: "Which of its actions can't be taken back?",
		Kind: sharedmodels.QuestionKindFreeText, Recommended: recommended, Default: defaultAnswer}
	model.Route(types.QuestionMessage{Question: question, Reply: reply})
	return model, reply
}

func TestTabCopiesTheSuggestionIntoTheBoxAndEnterSubmitsIt(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "sending an email", "treat every external write as irreversible")

	model.Route(tea.KeyMsg{Type: tea.KeyTab})
	typedView := model.View()
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if answered.Err != nil || answered.Answer.UsedDefault || strings.Join(answered.Answer.Values, ",") != "sending an email" {
		t.Fatalf("answer = %+v, want the suggestion as a real answer", answered)
	}
	if !strings.Contains(typedView, "sending an email") {
		t.Fatalf("view = %q, want the suggestion typed in the box", typedView)
	}
}

func TestTabThenTypingEditsTheSuggestionBeforeItIsSubmitted(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "", "sending an email")

	model.Route(tea.KeyMsg{Type: tea.KeyTab})
	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" or posting")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.Answer.Values, ",") != "sending an email or posting" {
		t.Fatalf("answer = %+v, want the edited suggestion", answered)
	}
}

func TestEnterOnAnEmptyBoxSubmitsTheSuggestionItShows(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "sending an email", "treat every external write as irreversible")

	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.Answer.Values, ",") != "sending an email" {
		t.Fatalf("answer = %+v, want the shown suggestion, not the hidden default", answered)
	}
}

func TestTabWithoutASuggestionLeavesTheBoxEmptyAndTheHintSaysEnterOnly(t *testing.T) {
	model, _ := openFreeTextQuestion(t, "", "")

	model.Route(tea.KeyMsg{Type: tea.KeyTab})

	if model.Question == nil || model.Question.FreeText.Value() != "" {
		t.Fatalf("box = %q, want it still empty", model.Question.FreeText.Value())
	}
	if hint := model.Question.KeyHint(); strings.Contains(hint, "tab") {
		t.Fatalf("hint = %q, want no tab hint without a suggestion", hint)
	}
}

func TestQuestionHintTellsTheUserTabUsesTheSuggestion(t *testing.T) {
	model, _ := openFreeTextQuestion(t, "", "sending an email")

	view := model.View()

	if !strings.Contains(view, "tab to use the suggestion") {
		t.Fatalf("view = %q, want the tab hint", view)
	}
}

func TestEnterOnAnEmptyBoxTakesTheDefaultAnswer(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "", "sending an email")

	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if !answered.Answer.UsedDefault || strings.Join(answered.Answer.Values, ",") != "sending an email" {
		t.Fatalf("answer = %+v, want the default taken", answered)
	}
}

func TestEnterOnAnEmptyBoxWithoutASuggestionAsksForAnAnswer(t *testing.T) {
	model, _ := openFreeTextQuestion(t, "", "")

	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.Question == nil || model.Question.Reason == "" {
		t.Fatal("want the question still open with the reason an answer is needed")
	}
}

func TestEnterOnAnEmptyBoxRefusesASuggestionTheBoxCutsOff(t *testing.T) {
	model, reply := openFreeTextQuestion(t, strings.Repeat("never send anything without asking me first ", 8), "")

	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.Question == nil || model.Question.Reason != agentcommands.SuggestionTooLongReason || len(reply) != 0 {
		t.Fatalf("want the panel open with the too-long reason, got reason %q", model.Question.Reason)
	}
	model.Route(tea.KeyMsg{Type: tea.KeyTab})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	answered := <-reply
	if !strings.HasPrefix(strings.Join(answered.Answer.Values, ","), "never send anything") {
		t.Fatalf("answer = %+v, want the suggestion after Tab showed it", answered)
	}
}

func TestEnterOnABoxOfSpacesDoesNotSubmitTheHiddenSuggestion(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "sending an email", "")

	model.Route(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.Question == nil || model.Question.Reason == "" || len(reply) != 0 {
		t.Fatal("want the panel open with a reason: spaces hide the suggestion, so it must not be submitted")
	}
}

// S09 T8: typing "use 4" in a confirm panel submits the Go-read difficulty change, not yes or no.
func TestConfirmPanelAcceptsTypedUseDifficulty(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)
	question := sharedmodels.Question{ID: "agent.sign_intent", Kind: sharedmodels.QuestionKindConfirm,
		Text:    "Sign the intent contract in .forge/intent.yaml and start research?",
		Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerYes}
	model.Route(types.QuestionMessage{Question: question, Reply: reply})

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("use 4")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if answered.Err != nil || len(answered.Answer.Values) != 1 || answered.Answer.Values[0] != "use 4" || answered.Answer.UsedDefault {
		t.Fatalf("answer = %+v, want the typed use 4", answered)
	}
}

// openTypedOtherQuestion shows a single-choice question that also takes a typed answer.
func openTypedOtherQuestion(t *testing.T) (*agentcommands.SessionModel, chan types.QuestionReply) {
	t.Helper()
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)
	question := sharedmodels.Question{ID: "intake.trigger", Slot: "trigger", Text: "When should it run?",
		Kind: sharedmodels.QuestionKindSingleChoice, AllowOther: true,
		Options: []sharedmodels.QuestionOption{{Value: "hourly"}, {Value: "daily"}, {Value: "weekly"}}}
	model.Route(types.QuestionMessage{Question: question, Reply: reply})
	return model, reply
}

func TestTypedOtherPanelShowsTheOptionsTheBoxAndTheHint(t *testing.T) {
	model, _ := openTypedOtherQuestion(t)

	view := model.View()

	for _, wanted := range []string{"1. hourly", "3. weekly", "or type your own answer",
		"enter to select · type a number or your own answer · ↑/↓ to move · esc to interrupt"} {
		if !strings.Contains(view, wanted) {
			t.Fatalf("view = %q, want %q", view, wanted)
		}
	}
}

func TestTypedOtherPanelSubmitsTheTypedText(t *testing.T) {
	model, reply := openTypedOtherQuestion(t)

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("every weekday at 9")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if answered.Err != nil || strings.Join(answered.Answer.Values, ",") != "every weekday at 9" || answered.Answer.UsedDefault {
		t.Fatalf("answer = %+v, want the typed text", answered)
	}
}

func TestTypedOtherPanelSubmitsTheCursorOptionWhenTheBoxIsEmpty(t *testing.T) {
	model, reply := openTypedOtherQuestion(t)

	model.Route(tea.KeyMsg{Type: tea.KeyDown})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if answered.Err != nil || strings.Join(answered.Answer.Values, ",") != "daily" {
		t.Fatalf("answer = %+v, want the option under the cursor", answered)
	}
}

func TestTypedOtherPanelTypedNumberThenEnterPicksThatOption(t *testing.T) {
	model, reply := openTypedOtherQuestion(t)

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	if model.Question == nil || model.Question.FreeText.Value() != "3" {
		t.Fatalf("box = %q, want the digit typed into the box", model.Question.FreeText.Value())
	}
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.Answer.Values, ",") != "weekly" {
		t.Fatalf("answer = %+v, want option 3", answered)
	}
}

func TestTypedOtherPanelSubmitsTextThatStartsWithADigit(t *testing.T) {
	model, reply := openTypedOtherQuestion(t)

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("9")})
	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("am daily")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if answered.Err != nil || strings.Join(answered.Answer.Values, ",") != "9am daily" {
		t.Fatalf("answer = %+v, want the typed 9am daily", answered)
	}
}

func TestTypedOtherPanelSubmitsANumberPastTheLastOptionAsTypedText(t *testing.T) {
	model, reply := openTypedOtherQuestion(t)

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("7")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if answered.Err != nil || strings.Join(answered.Answer.Values, ",") != "7" {
		t.Fatalf("answer = %+v, want the typed 7", answered)
	}
}

func TestConfirmPanelDigitKeysStillJumpWhileTheBoxIsEmpty(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)
	question := sharedmodels.Question{ID: "agent.sign_intent", Kind: sharedmodels.QuestionKindConfirm, Text: "Sign it?"}
	model.Route(types.QuestionMessage{Question: question, Reply: reply})

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	if model.Question == nil || model.Question.FreeText.Value() != "" {
		t.Fatalf("box = %q, want it empty after a digit in a confirm question", model.Question.FreeText.Value())
	}
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.Answer.Values, ",") != sharedmodels.ConfirmAnswerNo {
		t.Fatalf("answer = %+v, want option 2 (no)", answered)
	}
}

func TestTypedOtherPanelTypedTextMatchingAnOptionGivesThatOption(t *testing.T) {
	model, reply := openTypedOtherQuestion(t)

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Daily")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.Answer.Values, ",") != "daily" {
		t.Fatalf("answer = %+v, want the option value daily", answered)
	}
}

func TestTypedOtherPanelKeepsTheFirstLetterJOfATypedAnswer(t *testing.T) {
	model, reply := openTypedOtherQuestion(t)

	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ust me")})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.Answer.Values, ",") != "just me" {
		t.Fatalf("answer = %+v, want the typed text with its first letter", answered)
	}
}

// openNumberOptionsQuestion opens a typed-answer question whose option values are whole numbers.
func openNumberOptionsQuestion(t *testing.T, values ...string) (*agentcommands.SessionModel, chan types.QuestionReply) {
	t.Helper()
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)
	question := sharedmodels.Question{ID: "intake.canary_runs", Slot: "canary_runs", Text: "How many first runs?",
		Kind: sharedmodels.QuestionKindSingleChoice, AllowOther: true}
	for _, value := range values {
		question.Options = append(question.Options, sharedmodels.QuestionOption{Value: value})
	}
	model.Route(types.QuestionMessage{Question: question, Reply: reply})
	return model, reply
}

func TestTypedOtherPanelReadsATypedNumberAsTheValueWhenOptionsAreNumbers(t *testing.T) {
	testCases := []struct {
		name   string
		values []string
		typed  string
		want   string
	}{
		{name: "the value 3, not the third option", values: []string{"3", "5", "10"}, typed: "3", want: "3"},
		{name: "a number that is no option", values: []string{"3", "4"}, typed: "1", want: "1"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			model, reply := openNumberOptionsQuestion(t, testCase.values...)

			model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(testCase.typed)})
			model.Route(tea.KeyMsg{Type: tea.KeyEnter})

			answered := <-reply
			if strings.Join(answered.Answer.Values, ",") != testCase.want {
				t.Fatalf("answer = %+v, want %q", answered, testCase.want)
			}
		})
	}
}
