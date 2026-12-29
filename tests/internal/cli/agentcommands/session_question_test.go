package agentcommands_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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

// newClockScreen builds the session screen on a clock the test moves by changing the returned time.
func newClockScreen() (*agentcommands.SessionModel, *time.Time) {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	model := agentcommands.NewSessionModel(types.SessionDependencies{
		AgentService: &fakeAgentService{}, LoginService: &fakeLoginService{savedKey: "k"}, Model: "claude-opus-5-5",
		NewTurnContext: newTurnContextForTest(), CurrentTime: func() time.Time { return now },
	}, &agentcommands.MessageSender{})
	model.PendingOutput = nil
	return model, &now
}

// openSigningQuestion shows the yes/no question that signs the contract and recommends yes.
func openSigningQuestion(model *agentcommands.SessionModel) chan types.QuestionReply {
	reply := make(chan types.QuestionReply, 1)
	question := sharedmodels.Question{ID: "agent.sign_intent", Kind: sharedmodels.QuestionKindConfirm, Text: "Sign it?",
		Recommended: sharedmodels.ConfirmAnswerYes, Default: sharedmodels.ConfirmAnswerNo}
	model.Route(types.QuestionMessage{Question: question, Reply: reply})
	return reply
}

func TestEnterTypedForTheDraftDoesNotAnswerANewQuestion(t *testing.T) {
	model, now := newClockScreen()
	typeText(model, "go")
	pasteText(model, "one more thing")
	*now = now.Add(300 * time.Millisecond)
	reply := openSigningQuestion(model)

	*now = now.Add(300 * time.Millisecond)
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if len(reply) != 0 || model.Question == nil || model.Input.Value() != "one more thing" {
		t.Fatalf("replies = %d, input = %q; want the question open and the draft kept", len(reply), model.Input.Value())
	}
	if view := model.View(); !strings.Contains(view, "opened while you were typing") {
		t.Fatalf("view = %q, want the reason why the key was ignored", view)
	}
	*now = now.Add(2 * time.Second)
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	if answered := <-reply; answered.Err != nil || strings.Join(answered.Answer.Values, ",") != sharedmodels.ConfirmAnswerYes {
		t.Fatalf("answer = %+v, want yes from the second Enter", answered)
	}
}

func TestAQuestionAnswersAtOnceWhenNobodyWasTyping(t *testing.T) {
	testCases := []struct {
		name  string
		typed string
	}{
		{name: "nothing typed during the turn", typed: ""},
		{name: "the last key was more than a second ago", typed: "a draft"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			model, now := newClockScreen()
			typeText(model, "go")
			if testCase.typed != "" {
				pasteText(model, testCase.typed)
				*now = now.Add(1100 * time.Millisecond)
			}
			reply := openSigningQuestion(model)

			model.Route(tea.KeyMsg{Type: tea.KeyEnter})

			if len(reply) != 1 || strings.Contains(printed(model), "opened while you were typing") {
				t.Fatalf("replies = %d, printed = %q; want the answer at once", len(reply), printed(model))
			}
		})
	}
}

func TestEscAndControlCWorkWhileAQuestionIgnoresKeys(t *testing.T) {
	for _, keyType := range []tea.KeyType{tea.KeyEsc, tea.KeyCtrlC} {
		model, _ := newClockScreen()
		typeText(model, "go")
		pasteText(model, "a draft")
		reply := openSigningQuestion(model)

		model.Route(tea.KeyMsg{Type: keyType})

		if len(reply) != 1 || (<-reply).Err == nil || model.Question != nil {
			t.Fatalf("key %v did not close the question", keyType)
		}
	}
}

// openQuestionOnSmallTerminal shows a question while a tool runs, on a terminal of 100 by 24.
func openQuestionOnSmallTerminal(question sharedmodels.Question) (*agentcommands.SessionModel, chan types.QuestionReply) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Route(tea.WindowSizeMsg{Width: 100, Height: 24})
	typeText(model, "go")
	model.PendingOutput = nil
	model.Route(types.ToolStartedMessage{Call: types.ToolCall{ID: "c1", Name: "run_research", Arguments: "{}"}})
	reply := make(chan types.QuestionReply, 1)
	model.Route(types.QuestionMessage{Question: question, Reply: reply})
	return model, reply
}

// checkViewFits fails when the screen draws more rows than the terminal has.
func checkViewFits(t *testing.T, model *agentcommands.SessionModel, terminalRows int) {
	t.Helper()
	if rows := lipgloss.Height(model.View()); rows > terminalRows {
		t.Fatalf("the view has %d rows, the terminal %d:\n%s", rows, terminalRows, model.View())
	}
}

func TestALongQuestionIsPrintedAboveAndThePanelFits(t *testing.T) {
	gaps := []string{"Research left 8 open gaps."}
	for number := 1; number <= 8; number++ {
		gaps = append(gaps, fmt.Sprintf("%d. gap-%d %s", number, number, strings.Repeat("what the source does not say ", 6)))
	}
	model, reply := openQuestionOnSmallTerminal(sharedmodels.Question{ID: "gaps", Kind: sharedmodels.QuestionKindSingleChoice,
		Text: strings.Join(gaps, "\n"), Why: "The answer changes what Forge builds.", AllowOther: true, Recommended: "accept",
		Options: []sharedmodels.QuestionOption{{Value: "accept", Description: "take every recommendation"}, {Value: "stop"}}})

	checkViewFits(t, model, 24)
	view := model.View()
	for _, wanted := range []string{"Research left 8 open gaps.", "the full question is above", "1. accept", "2. stop", "or type your own answer"} {
		if !strings.Contains(view, wanted) {
			t.Errorf("view = %q, want %q", view, wanted)
		}
	}
	for _, wanted := range []string{"gap-1", "gap-8", "The answer changes what Forge builds."} {
		if strings.Count(printed(model), wanted) != 1 {
			t.Errorf("printed = %q, want %q in it once", printed(model), wanted)
		}
	}
	for _, line := range strings.Split(printed(model), "\n") {
		if lipgloss.Width(line) > 100 {
			t.Errorf("printed line %q is wider than the terminal", line)
		}
	}
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	if answered := <-reply; strings.Join(answered.Answer.Values, ",") != "accept" {
		t.Fatalf("answer = %+v, want the option under the cursor", answered)
	}
}

func TestAShortQuestionIsNotPrintedAbove(t *testing.T) {
	model, _ := openQuestionOnSmallTerminal(sharedmodels.Question{ID: "inbox", Text: "Which inbox?", Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{{Value: "work"}, {Value: "home"}}})

	if view := model.View(); strings.Contains(view, "is above") || !strings.Contains(view, "Run research") || strings.Contains(printed(model), "Which inbox?") {
		t.Fatalf("view = %q, printed = %q; want the whole question under the running tool only", view, printed(model))
	}
}

func TestTheRowWithTheCursorIsAlwaysShownWithThirtyOptions(t *testing.T) {
	question := sharedmodels.Question{ID: "many", Text: "Which one?", Kind: sharedmodels.QuestionKindMultiChoice}
	for number := 1; number <= 30; number++ {
		option := sharedmodels.QuestionOption{Value: fmt.Sprintf("option-%d.", number)}
		if number%3 == 0 {
			option.Description = strings.Repeat("a description that wraps ", 6)
		}
		question.Options = append(question.Options, option)
	}
	model, _ := openQuestionOnSmallTerminal(question)

	for number := 1; number <= 30; number++ {
		checkViewFits(t, model, 24)
		if view := model.View(); !strings.Contains(view, fmt.Sprintf("%s [ ] %d. option-%d.", agentcommands.GlyphPrompt, number, number)) || !strings.Contains(view, " more") {
			t.Fatalf("view = %q, want the cursor on option %d and how many are hidden", view, number)
		}
		model.Route(tea.KeyMsg{Type: tea.KeyDown})
	}
	if !strings.Contains(printed(model), "30. option-30.") {
		t.Fatalf("printed = %q, want every option in the scrollback", printed(model))
	}
}

func TestAQuestionStillFitsAfterTheTerminalShrinksOrTheAnswerIsRefused(t *testing.T) {
	question := sharedmodels.Question{ID: "name", Kind: sharedmodels.QuestionKindFreeText, Text: strings.Repeat("a few words more ", 20), Why: "Because."}
	model, _ := openQuestionOnSmallTerminal(question)
	if strings.Contains(model.View(), "is above") {
		t.Fatalf("view = %q, want the whole question at 24 rows", model.View())
	}

	model.Route(tea.WindowSizeMsg{Width: 60, Height: 12})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	checkViewFits(t, model, 12)
	if view := model.View(); !strings.Contains(view, "needs an answer") || !strings.Contains(view, "is above") {
		t.Fatalf("view = %q, want the short question and the reason of the refusal", view)
	}
}

func TestQuestionPanelDropsEscapeCodes(t *testing.T) {
	const codes = "\x1b]52;c;aGFjaw==\x07\x1b[2J\u202e"
	rawValue := "send" + codes + " it"
	question := sharedmodels.Question{ID: "evil", Kind: sharedmodels.QuestionKindSingleChoice, AllowOther: true,
		Text: "Really" + codes + " do it?", Why: "Because" + codes + " yes", Recommended: rawValue,
		Options: []sharedmodels.QuestionOption{
			{Value: rawValue, Description: "described" + codes},
			{Value: "b", Label: "labelled" + codes + "\n3. fake option"},
		}}
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)

	model.Route(types.QuestionMessage{Question: question, Reply: reply})
	view := model.View()
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	for _, screen := range []string{view, printed(model)} {
		if strings.Contains(screen, "\x1b]52") || strings.Contains(screen, "\x1b[2J") || strings.ContainsAny(screen, "\x07\u202e") {
			t.Errorf("screen = %q, want no escape codes", screen)
		}
	}
	for _, wanted := range []string{"Really", "do it?", "Because", "1. send", "described", "2. labelled", "(recommended)"} {
		if !strings.Contains(view, wanted) {
			t.Errorf("view = %q, want %q", view, wanted)
		}
	}
	if strings.Contains(view, "\n│ 3. fake") || !strings.Contains(view, "2. labelled]52;c;aGFjaw==[2J 3. fake option") {
		t.Errorf("view = %q, want a label with a line break on one row", view)
	}
	if answered := <-reply; answered.Answer.Values[0] != rawValue {
		t.Errorf("answer = %q, want the option's own value %q", answered.Answer.Values[0], rawValue)
	}
	if question.Options[0].Label != "" {
		t.Errorf("the caller's option got the label %q", question.Options[0].Label)
	}
}

func TestASuggestionIsShownAndCopiedWithoutEscapeCodes(t *testing.T) {
	model, reply := openFreeTextQuestion(t, "send\x1b[2J\u202e it", "")

	placeholderView := model.View()
	model.Route(tea.KeyMsg{Type: tea.KeyTab})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if strings.Contains(placeholderView, "\x1b[2J") || strings.Contains(placeholderView, "\u202e") {
		t.Errorf("view = %q, want no escape codes in the placeholder", placeholderView)
	}
	if answered := <-reply; answered.Answer.Values[0] != "send[2J it" {
		t.Errorf("answer = %q, want exactly what the box showed", answered.Answer.Values[0])
	}
}

func TestALongQuestionFitsALowTerminal(t *testing.T) {
	longText := strings.Repeat("a few words more ", 60)
	confirm := sharedmodels.Question{ID: "sign", Kind: sharedmodels.QuestionKindConfirm, Text: longText}
	freeText := sharedmodels.Question{ID: "name", Kind: sharedmodels.QuestionKindFreeText, Text: longText}
	testCases := []struct {
		name     string
		question sharedmodels.Question
		rows     int
		wanted   []string
	}{
		{name: "confirm on 8 rows", question: confirm, rows: 8, wanted: []string{"a few words more", "1. yes", "2. no", "or type use 4"}},
		{name: "confirm on 10 rows", question: confirm, rows: 10, wanted: []string{"is above", "1. yes", "2. no", "or type use 4"}},
		{name: "free text on 6 rows", question: freeText, rows: 6, wanted: []string{"a few words more", "enter to submit"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			model, _ := openQuestionOnSmallTerminal(testCase.question)

			model.Route(tea.WindowSizeMsg{Width: 100, Height: testCase.rows})

			checkViewFits(t, model, testCase.rows)
			view := model.View()
			for _, wanted := range testCase.wanted {
				if !strings.Contains(view, wanted) {
					t.Errorf("view = %q, want %q", view, wanted)
				}
			}
			if strings.Contains(view, " more · ") {
				t.Errorf("view = %q, want no hint about hidden options", view)
			}
		})
	}
}
