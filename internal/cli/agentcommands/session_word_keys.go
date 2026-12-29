package agentcommands

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// Two word keys of Bubbles v0.21.0 are broken: one freezes the prompt box, the other crashes a one-line box. This file
// keeps them from reaching Bubbles in the cases where they break.

// movesToNoWord reports whether the key moves the cursor one word to the left while only spaces, or nothing, are before
// it. Bubbles then searches for a word forever.
func movesToNoWord(box textarea.Model, pressedKey tea.KeyMsg) bool {
	return key.Matches(pressedKey, box.KeyMap.WordBackward) && strings.TrimSpace(textBeforeCursor(box)) == ""
}

// textBeforeCursor returns the text of the box up to the cursor.
func textBeforeCursor(box textarea.Model) string {
	lines := strings.Split(box.Value(), "\n")
	cursorLine := box.Line()
	column := box.LineInfo().StartColumn + box.LineInfo().ColumnOffset
	lineBeforeCursor := string([]rune(lines[cursorLine])[:column])
	return strings.Join(append(lines[:cursorLine], lineBeforeCursor), "\n")
}

// updateLineBox gives a key to a one-line box. Deleting the word to the right reads behind the end of the text when only
// one character is left there, so that character is deleted with the plain delete key.
func updateLineBox(box textinput.Model, pressedKey tea.KeyMsg) (textinput.Model, tea.Cmd) {
	charactersAfterCursor := len([]rune(box.Value())) - box.Position()
	if key.Matches(pressedKey, box.KeyMap.DeleteWordForward) && charactersAfterCursor == 1 {
		pressedKey = tea.KeyMsg{Type: tea.KeyDelete}
	}
	return box.Update(pressedKey)
}
