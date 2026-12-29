package agentcommands_test

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	agentcommands "harness_cli/internal/cli/agentcommands"
)

// numberedLines returns "line 1" to "line <count>", one per row.
func numberedLines(count int) string {
	lines := []string{}
	for number := 1; number <= count; number++ {
		lines = append(lines, fmt.Sprintf("line %d", number))
	}
	return strings.Join(lines, "\n")
}

// pasteText pastes text into the screen, without Enter.
func pasteText(model *agentcommands.SessionModel, text string) {
	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
}

// pressKey sends one special key, such as Up, the given number of times.
func pressKey(model *agentcommands.SessionModel, keyType tea.KeyType, times int) {
	for range times {
		model.Route(tea.KeyMsg{Type: keyType})
	}
}

// boxRows returns the rows the prompt box draws, without the prompt glyph and the spaces around the text.
func boxRows(model *agentcommands.SessionModel) []string {
	rows := []string{}
	for _, row := range strings.Split(model.Input.View(), "\n") {
		rows = append(rows, strings.TrimSpace(strings.TrimPrefix(row, agentcommands.GlyphPrompt)))
	}
	return rows
}

// checkBoxRows fails unless the prompt box draws exactly these rows.
func checkBoxRows(t *testing.T, model *agentcommands.SessionModel, wanted ...string) {
	t.Helper()
	if got := boxRows(model); strings.Join(got, "|") != strings.Join(wanted, "|") {
		t.Fatalf("prompt box rows = %q, want %q", got, wanted)
	}
}

func TestPromptBoxGrowsWithPastedLines(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})

	pasteText(model, numberedLines(3))
	checkBoxRows(t, model, "line 1", "line 2", "line 3")

	model.Route(tea.KeyMsg{Type: tea.KeyCtrlJ})
	checkBoxRows(t, model, "line 1", "line 2", "line 3", "")
}

func TestPromptBoxShowsTheLastRowsOfALongPasteAndIsOneRowAfterSending(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})

	pasteText(model, numberedLines(20))
	checkBoxRows(t, model, "line 13", "line 14", "line 15", "line 16", "line 17", "line 18", "line 19", "line 20")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.Input.Height() != 1 || len(model.History) != 1 || model.History[0] != numberedLines(20) {
		t.Fatalf("height = %d, history = %q; want one row and all 20 lines sent", model.Input.Height(), model.History)
	}
}

func TestPromptBoxGrowsWithALineThatWraps(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Route(tea.WindowSizeMsg{Width: 32, Height: 24})

	pasteText(model, "one two three four five six seven eight nine ten")
	checkBoxRows(t, model, "one two three four five six", "seven eight nine ten")

	model.Route(tea.WindowSizeMsg{Width: 80, Height: 24})
	checkBoxRows(t, model, "one two three four five six seven eight nine ten")
}

func TestPromptBoxShowsItsFirstRowsAgainWhenTextIsDeleted(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	pasteText(model, "a\nb\nc\nd\ne\nf\ng\nh\ni\nj")

	pressKey(model, tea.KeyBackspace, 14)
	checkBoxRows(t, model, "a", "b", "c")

	// The cursor keeps its place: the next key lands after the c.
	pasteText(model, "!")
	checkBoxRows(t, model, "a", "b", "c!")
}

func TestPromptBoxFollowsTheCursorUpThroughALongText(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	pasteText(model, numberedLines(20))

	pressKey(model, tea.KeyUp, 19)
	checkBoxRows(t, model, "line 1", "line 2", "line 3", "line 4", "line 5", "line 6", "line 7", "line 8")

	pasteText(model, "!")
	if !strings.HasPrefix(model.Input.Value(), "line 1!\nline 2") {
		t.Fatalf("input = %q, want the key typed in the first line", model.Input.Value())
	}
}

func TestUpThenDownBringsTheDraftBack(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "/tools")
	draft := strings.Repeat("a carefully written draft ", 5) + "end"
	pasteText(model, draft)

	pressKey(model, tea.KeyUp, 1)
	recalled := model.Input.Value()
	pressKey(model, tea.KeyDown, 1)

	if recalled != "/tools" || model.Input.Value() != draft {
		t.Fatalf("recalled = %q, then input = %q; want the draft back", recalled, model.Input.Value())
	}
}

func TestDownOnADraftKeepsIt(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "/tools")
	pasteText(model, "a draft")

	pressKey(model, tea.KeyDown, 1)

	if model.Input.Value() != "a draft" {
		t.Fatalf("input = %q, want the draft kept", model.Input.Value())
	}
}

func TestUpOnAChangedHistoryEntryKeepsTheChangedText(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "/tools")
	typeText(model, "/help")
	pressKey(model, tea.KeyUp, 1)
	pasteText(model, " me please")

	pressKey(model, tea.KeyUp, 1)
	recalled := model.Input.Value()
	pressKey(model, tea.KeyDown, 1)

	if recalled != "/help" || model.Input.Value() != "/help me please" {
		t.Fatalf("recalled = %q, then input = %q; want the changed text back", recalled, model.Input.Value())
	}
}

func TestRecallGoesPastAnEntryWithTwoLines(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{})
	typeText(model, "/tools")
	typeText(model, "first line\nsecond line")

	pressKey(model, tea.KeyUp, 1)
	twoLines := model.Input.Value()
	pressKey(model, tea.KeyUp, 1)
	oldest := model.Input.Value()
	pressKey(model, tea.KeyDown, 1)

	if twoLines != "first line\nsecond line" || oldest != "/tools" || model.Input.Value() != twoLines {
		t.Fatalf("recalled %q, then %q, then %q; want both entries reached", twoLines, oldest, model.Input.Value())
	}
}

func TestUpInADraftWithTwoLinesOnlyMovesTheCursor(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "/tools")
	pasteText(model, "first line\nsecond line")

	pressKey(model, tea.KeyUp, 1)

	if model.Input.Value() != "first line\nsecond line" || model.Input.Line() != 0 {
		t.Fatalf("input = %q on line %d, want the draft with the cursor on its first line", model.Input.Value(), model.Input.Line())
	}
}

func TestAPromptTakesMoreLinesThanTheBoxShows(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	pasteText(model, numberedLines(8))

	model.Route(tea.KeyMsg{Type: tea.KeyCtrlJ})
	pasteText(model, "line 9")

	if model.Input.Value() != numberedLines(9) {
		t.Fatalf("input = %q, want a ninth line", model.Input.Value())
	}
	checkBoxRows(t, model, "line 2", "line 3", "line 4", "line 5", "line 6", "line 7", "line 8", "line 9")
}

func TestPromptBoxIsOneRowAfterControlCClearsIt(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	pasteText(model, numberedLines(20))

	model.Route(tea.KeyMsg{Type: tea.KeyCtrlC})

	if model.Input.Value() != "" || model.Input.Height() != 1 {
		t.Fatalf("input = %q with %d rows, want an empty box of one row", model.Input.Value(), model.Input.Height())
	}
}

func TestPromptBoxStaysFullWhenALineOfALongTextStopsWrapping(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Route(tea.WindowSizeMsg{Width: 32, Height: 24})
	pasteText(model, numberedLines(9)+"\none two three four five six seven")
	checkBoxRows(t, model, "line 4", "line 5", "line 6", "line 7", "line 8", "line 9", "one two three four five six", "seven")

	pressKey(model, tea.KeyBackspace, len(" seven"))

	checkBoxRows(t, model, "line 3", "line 4", "line 5", "line 6", "line 7", "line 8", "line 9", "one two three four five six")
}
