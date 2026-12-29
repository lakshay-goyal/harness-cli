package agentcommands

import (
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

// newPromptInput builds the prompt box: "❯ " on the first line, Enter sends, Ctrl-J or Alt-Enter adds a line.
func newPromptInput() textarea.Model {
	input := textarea.New()
	input.Placeholder = inputPlaceholder
	input.ShowLineNumbers = false
	input.CharLimit = 0
	input.MaxHeight = 0 // no limit on the lines of a prompt; fitPromptBox limits the rows that are drawn
	input.SetHeight(1)
	input.SetPromptFunc(2, func(lineIndex int) string {
		if lineIndex == 0 {
			return GlyphPrompt + " "
		}
		return "  "
	})
	input.FocusedStyle.CursorLine = input.FocusedStyle.Base
	input.FocusedStyle.Placeholder = newSessionStyles().faint
	input.KeyMap.InsertNewline.SetKeys("ctrl+j", "alt+enter")
	input.Focus()
	return input
}

// updatePromptBox gives one message, such as a key, to the prompt box and fits the box to its text. Most messages, such
// as a letter or a blink of the cursor, keep the number of rows. They skip the fitting, because it draws the whole text.
func (model *SessionModel) updatePromptBox(message tea.Msg) tea.Cmd {
	if pressedKey, isKey := message.(tea.KeyMsg); isKey && movesToNoWord(model.Input, pressedKey) {
		return nil
	}
	textBefore := model.Input.Value()
	heightBefore, linesBefore, cursorLineRowsBefore := model.Input.Height(), model.Input.LineCount(), model.Input.LineInfo().Height
	// The box gets its full height first, so that it does not scroll its first row away while the text grows.
	model.Input.SetHeight(maxInputRows)
	var nextCommand tea.Cmd
	model.Input, nextCommand = model.Input.Update(message)

	// A key that keeps the number of lines changes only the line with the cursor.
	addedLines := model.Input.LineCount() - linesBefore
	addedRows := model.Input.LineInfo().Height - cursorLineRowsBefore
	hasSameRows := addedLines == 0 && addedRows == 0
	if hasSameRows || model.Input.Value() == textBefore {
		model.Input.SetHeight(heightBefore)
		return nextCommand
	}
	if addedLines < 0 || (addedLines == 0 && addedRows < 0) {
		model.scrollPromptBoxToTop()
	}
	model.fitPromptBox()
	return nextCommand
}

// setPromptText replaces the text of the prompt box and puts the cursor at its end.
func (model *SessionModel) setPromptText(text string) {
	model.Input.SetValue(text)
	model.fitPromptBox()
}

// setPromptWidth gives the box the terminal's width. The text wraps again, so the box starts from its first row.
func (model *SessionModel) setPromptWidth(width int) {
	model.Input.SetWidth(safeWidth(width - 2))
	model.scrollPromptBoxToTop()
	model.fitPromptBox()
}

// fitPromptBox makes the box as high as its wrapped text, from 1 to maxInputRows rows, with the cursor in view.
func (model *SessionModel) fitPromptBox() {
	model.Input.SetHeight(min(model.promptRows(), maxInputRows))
	// The box scrolls to the cursor in Update, but only inside the text it drew last. So it draws the new text once
	// before an empty Update; without this a long paste shows its first rows instead of its last.
	_ = model.Input.View()
	model.Input, _ = model.Input.Update(nil)
}

// promptRows counts the rows the text takes when it is wrapped. It moves the cursor of a copy from line to line,
// because the box only knows the rows of the line with the cursor. More lines than the box can show are not wrapped:
// the number of lines already says that the box is full.
func (model *SessionModel) promptRows() int {
	if model.Input.LineCount() > maxInputRows {
		return model.Input.LineCount()
	}
	box := model.Input
	for range box.Line() {
		box.CursorStart()
		box.CursorUp()
	}
	rows := box.LineInfo().Height
	for range box.LineCount() - 1 {
		box.CursorEnd()
		box.CursorDown()
		rows += box.LineInfo().Height
	}
	return rows
}

// scrollPromptBoxToTop draws the box from its first row again and keeps the cursor where it is. A box that scrolled
// down never scrolls back on its own when its text gets shorter. Only a new value makes the box forget its scrolling.
func (model *SessionModel) scrollPromptBoxToTop() {
	cursorLine := model.Input.Line()
	cursorColumn := model.Input.LineInfo().StartColumn + model.Input.LineInfo().ColumnOffset
	model.Input.SetValue(model.Input.Value())
	for range model.Input.Line() - cursorLine {
		model.Input.CursorStart()
		model.Input.CursorUp()
	}
	model.Input.SetCursor(cursorColumn)
}

// recallHistory puts an earlier prompt in the box, or a later one, or the draft after the newest prompt.
func (model *SessionModel) recallHistory(direction string) {
	if len(model.History) == 0 {
		return
	}
	if !model.showsHistoryEntry() {
		// The box holds the person's own text. Keep it as the draft and start from the newest prompt.
		model.historyDraft = model.Input.Value()
		model.historyIndex = len(model.History)
	}
	if direction == "up" && model.historyIndex > 0 {
		model.historyIndex--
	}
	if direction == keyDown && model.historyIndex < len(model.History) {
		model.historyIndex++
	}
	if model.historyIndex == len(model.History) {
		model.setPromptText(model.historyDraft)
		return
	}
	model.setPromptText(model.History[model.historyIndex])
}

// showsHistoryEntry reports whether the box holds a recalled prompt that the person did not change.
func (model *SessionModel) showsHistoryEntry() bool {
	return model.historyIndex < len(model.History) && model.Input.Value() == model.History[model.historyIndex]
}
