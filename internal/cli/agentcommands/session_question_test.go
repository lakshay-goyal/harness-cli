package agentcommands

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/models/sharedmodels"
)

// openFreeTextQuestion shows a free-text question with the given suggestion and default.
func openFreeTextQuestion(t *testing.T, recommended string, defaultAnswer string) (*sessionModel, chan questionReply) {
	t.Helper()
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan questionReply, 1)
	question := sharedmodels.Question{ID: "irreversible_actions", Slot: "irreversible_actions", Text: "Which of its actions can't be taken back?",
		Kind: sharedmodels.QuestionKindFreeText, Recommended: recommended, Default: defaultAnswer}
	model.route(questionMessage{question: question, reply: reply})
	return model, reply
}

func TestTabCopiesTheSuggestionIntoTheBoxAndEnterSubmitsIt(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "sending an email", "treat every external write as irreversible")

	model.route(tea.KeyMsg{Type: tea.KeyTab})
	typedView := model.View()
	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if answered.err != nil || answered.answer.UsedDefault || strings.Join(answered.answer.Values, ",") != "sending an email" {
		t.Fatalf("answer = %+v, want the suggestion as a real answer", answered)
	}
	if !strings.Contains(typedView, "sending an email") {
		t.Fatalf("view = %q, want the suggestion typed in the box", typedView)
	}
}

func TestTabThenTypingEditsTheSuggestionBeforeItIsSubmitted(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "", "sending an email")

	model.route(tea.KeyMsg{Type: tea.KeyTab})
	model.route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" or posting")})
	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.answer.Values, ",") != "sending an email or posting" {
		t.Fatalf("answer = %+v, want the edited suggestion", answered)
	}
}

func TestEnterOnAnEmptyBoxSubmitsTheSuggestionItShows(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "sending an email", "treat every external write as irreversible")

	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if strings.Join(answered.answer.Values, ",") != "sending an email" {
		t.Fatalf("answer = %+v, want the shown suggestion, not the hidden default", answered)
	}
}

func TestTabWithoutASuggestionLeavesTheBoxEmptyAndTheHintSaysEnterOnly(t *testing.T) {
	model, _ := openFreeTextQuestion(t, "", "")

	model.route(tea.KeyMsg{Type: tea.KeyTab})

	if model.question == nil || model.question.freeText.Value() != "" {
		t.Fatalf("box = %q, want it still empty", model.question.freeText.Value())
	}
	if hint := model.question.keyHint(); strings.Contains(hint, "tab") {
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

	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if !answered.answer.UsedDefault || strings.Join(answered.answer.Values, ",") != "sending an email" {
		t.Fatalf("answer = %+v, want the default taken", answered)
	}
}

func TestEnterOnAnEmptyBoxWithoutASuggestionAsksForAnAnswer(t *testing.T) {
	model, _ := openFreeTextQuestion(t, "", "")

	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.question == nil || model.question.reason == "" {
		t.Fatal("want the question still open with the reason an answer is needed")
	}
}

func TestEnterOnAnEmptyBoxRefusesASuggestionTheBoxCutsOff(t *testing.T) {
	model, reply := openFreeTextQuestion(t, strings.Repeat("never send anything without asking me first ", 8), "")

	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.question == nil || model.question.reason != suggestionTooLongReason || len(reply) != 0 {
		t.Fatalf("want the panel open with the too-long reason, got reason %q", model.question.reason)
	}
	model.route(tea.KeyMsg{Type: tea.KeyTab})
	model.route(tea.KeyMsg{Type: tea.KeyEnter})
	answered := <-reply
	if !strings.HasPrefix(strings.Join(answered.answer.Values, ","), "never send anything") {
		t.Fatalf("answer = %+v, want the suggestion after Tab showed it", answered)
	}
}

func TestEnterOnABoxOfSpacesDoesNotSubmitTheHiddenSuggestion(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "sending an email", "")

	model.route(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")})
	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.question == nil || model.question.reason == "" || len(reply) != 0 {
		t.Fatal("want the panel open with a reason: spaces hide the suggestion, so it must not be submitted")
	}
}
