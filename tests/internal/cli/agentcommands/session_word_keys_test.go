package agentcommands_test

import (
	"testing"
	"time"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"

	tea "github.com/charmbracelet/bubbletea"
)

// The word keys of the text boxes.
var (
	wordLeftKey        = tea.KeyMsg{Type: tea.KeyLeft, Alt: true}
	wordRightKey       = tea.KeyMsg{Type: tea.KeyRight, Alt: true}
	deleteWordLeftKey  = tea.KeyMsg{Type: tea.KeyBackspace, Alt: true}
	deleteWordRightKey = tea.KeyMsg{Type: tea.KeyDelete, Alt: true}
)

// pressWithLimit presses a key and fails when the screen does not answer within two seconds.
func pressWithLimit(t *testing.T, model *agentcommands.SessionModel, key tea.KeyMsg) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		model.Route(key)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("the key %s never came back", key.String())
	}
}

// X-1: with no word before the cursor, the word-left key of the Bubbles text box never returned and Forge froze.
func TestWordKeysAlwaysComeBack(t *testing.T) {
	altB := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b"), Alt: true}
	testCases := []struct {
		name string
		text string
		key  tea.KeyMsg
		want string // the text after the key and a typed "X"
	}{
		{"word left in an empty box", "", wordLeftKey, "X"},
		{"alt-b in an empty box", "", altB, "X"},
		{"word left after spaces", "   ", wordLeftKey, "   X"},
		{"word left after empty lines", "\n \n", wordLeftKey, "\n \nX"},
		{"word left after a word", "one two", wordLeftKey, "one Xtwo"},
		{"alt-b over a line break", "one\n  ", altB, "Xone\n  "},
		{"word right in an empty box", "", wordRightKey, "X"},
		{"word right at the end of spaces", "   ", wordRightKey, "   X"},
		{"delete word left in an empty box", "", deleteWordLeftKey, "X"},
		{"delete word left after spaces", "   ", deleteWordLeftKey, "X"},
		{"delete word left after a word", "one two", deleteWordLeftKey, "one X"},
		{"delete word right at the end", "one ", deleteWordRightKey, "one X"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
			model.Input.SetValue(testCase.text)

			pressWithLimit(t, model, testCase.key)
			model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("X")})

			if model.Input.Value() != testCase.want {
				t.Errorf("box = %q, want %q", model.Input.Value(), testCase.want)
			}
		})
	}
}

// X-1: the word-left key at the start of a text that begins with spaces has no word before the cursor either.
func TestWordLeftAtTheStartOfAnIndentedTextComesBack(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Input.SetValue("  one")
	model.Route(tea.KeyMsg{Type: tea.KeyHome})

	pressWithLimit(t, model, wordLeftKey)
}

// X-1: deleting the word to the right with one character left panicked in the one-line boxes of a question and of /login.
func TestDeleteWordRightOfTheLastCharacterWorksInOneLineBoxes(t *testing.T) {
	t.Run("a question", func(t *testing.T) {
		model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
		reply := make(chan types.QuestionReply, 1)
		model.Route(types.QuestionMessage{Question: sharedmodels.Question{ID: "q", Text: "Name?", Kind: sharedmodels.QuestionKindFreeText}, Reply: reply})
		model.Question.FreeText.SetValue("ab")
		model.Question.FreeText.SetCursor(1)

		model.Route(deleteWordRightKey)

		if got := model.Question.FreeText.Value(); got != "a" {
			t.Errorf("answer box = %q, want a", got)
		}
	})
	t.Run("the model of /login", func(t *testing.T) {
		model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{})
		typeText(model, "/login")
		typeText(model, "sk-or-v1-0123456789abcdef")
		model.LoginInput.SetValue("ab")
		model.LoginInput.SetCursor(1)

		model.Route(deleteWordRightKey)

		if got := model.LoginInput.Value(); got != "a" {
			t.Errorf("model box = %q, want a", got)
		}
	})
}
