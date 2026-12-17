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
