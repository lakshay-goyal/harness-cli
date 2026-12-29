package agentcommands_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	agentcommands "harness_cli/internal/cli/agentcommands"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// scrollback collects what the screen prints above the live area, as a person can scroll back to it.
type scrollback struct {
	text strings.Builder
}

// update gives the screen one message, runs its print command and tells the screen that the print is done.
func (printedRows *scrollback) update(model *agentcommands.SessionModel, message tea.Msg) {
	for message != nil {
		_, command := model.Update(message)
		message = nil
		if command != nil && printedRows.run(command()) {
			message = types.PrintDoneMessage{}
		}
	}
}

// run walks through the commands of a print and keeps the printed text. It reports whether anything was printed.
func (printedRows *scrollback) run(message tea.Msg) bool {
	if commands := reflect.ValueOf(message); commands.Kind() == reflect.Slice { // Bubble Tea does not export its sequence
		hasPrinted := false
		for index := range commands.Len() {
			if command, isCommand := commands.Index(index).Interface().(tea.Cmd); isCommand && command != nil {
				hasPrinted = printedRows.run(command()) || hasPrinted
			}
		}
		return hasPrinted
	}
	if !strings.HasSuffix(fmt.Sprintf("%T", message), "printLineMessage") {
		return false
	}
	body := strings.TrimSuffix(strings.TrimPrefix(fmt.Sprint(message), "{"), "}")
	printedRows.text.WriteString(body + "\n")
	return true
}

// rows returns the printed rows without the spaces that fill them up to the width of the terminal.
func (printedRows *scrollback) rows() string {
	rows := []string{}
	for _, row := range strings.Split(printedRows.text.String(), "\n") {
		rows = append(rows, strings.TrimRight(row, " "))
	}
	return strings.Trim(strings.Join(rows, "\n"), "\n")
}

// streamedScreen builds an idle screen whose welcome is gone, with a terminal of the given height.
func streamedScreen(height int) *agentcommands.SessionModel {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Route(tea.WindowSizeMsg{Width: 60, Height: height})
	return model
}

// TU-5: a finished paragraph is printed while the answer streams; the rest stays live, without a second bullet.
func TestAFinishedParagraphIsPrintedWhileTheAnswerStreams(t *testing.T) {
	model := streamedScreen(40)
	printedRows := &scrollback{}

	for _, delta := range []string{"The first par", "agraph.\n", "\nThe second", " paragraph"} {
		printedRows.update(model, types.TextDeltaMessage{Text: delta})
	}

	if got := printedRows.rows(); got != "⏺ The first paragraph." {
		t.Errorf("printed = %q, want the first paragraph behind the bullet", got)
	}
	view := model.View()
	if !strings.Contains(view, "The second paragraph") || strings.Contains(view, "The first") || strings.Contains(view, "⏺") {
		t.Errorf("view = %q, want only the second paragraph, without a bullet", view)
	}
	printedRows.update(model, types.ModelCallFinishedMessage{})
	if got := printedRows.rows(); got != "⏺ The first paragraph.\n\n  The second paragraph" {
		t.Errorf("printed = %q, want both paragraphs, in order, with one bullet", got)
	}
}

// TU-5: whatever the size of the pieces it streams in, an answer looks the same in the scrollback.
func TestAStreamedAnswerLooksLikeTheWholeAnswer(t *testing.T) {
	answer := "Here is the plan.\n\n1. Read the page:\n   - with a key\n\n```go\nfunc main() {\n\n\tprintln(\"hi\")\n}\n```\n  \n```python\ndef a():\n    pass\n\n\ndef b():\n    pass\n```\n\n\n\nDone.\n\n\n"
	want := "⏺ Here is the plan.\n\n  1. Read the page:\n     - with a key\n\n  ```go\n  func main() {\n\n      println(\"hi\")\n  }\n  ```\n\n  ```python\n  def a():\n      pass\n\n\n  def b():\n      pass\n  ```\n\n\n\n  Done."
	for _, deltaLength := range []int{1, 3, 7, 1000} {
		model := streamedScreen(40)
		printedRows := &scrollback{}

		for rest := answer; rest != ""; {
			length := min(deltaLength, len(rest))
			printedRows.update(model, types.TextDeltaMessage{Text: rest[:length]})
			rest = rest[length:]
		}
		printedRows.update(model, types.ModelCallFinishedMessage{})

		if got := printedRows.rows(); got != want {
			t.Errorf("deltas of %d: printed = %q, want %q", deltaLength, got, want)
		}
	}
}

// TU-5: a list without a blank line that is higher than the terminal is printed line by line, with nothing between the rows.
func TestALongListIsPrintedAtTheLastLineBreak(t *testing.T) {
	model := streamedScreen(20)
	printedRows := &scrollback{}
	wanted := []string{}

	for number := 1; number <= 60; number++ {
		printedRows.update(model, types.TextDeltaMessage{Text: fmt.Sprintf("- line %d\n", number)})
		wanted = append(wanted, fmt.Sprintf("  - line %d", number))
		if rows := strings.Count(model.View(), "\n") + 1; rows > 20 {
			t.Fatalf("after line %d the screen has %d rows, want at most 20", number, rows)
		}
	}
	middle := printedRows.rows()
	printedRows.update(model, types.TextDeltaMessage{Text: "\nThe end."})
	printedRows.update(model, types.ModelCallFinishedMessage{})

	if !strings.Contains(middle, "- line 1\n") || strings.Contains(middle, "\n\n") {
		t.Errorf("printed while streaming = %q, want the first lines without empty rows", middle)
	}
	want := "⏺ " + strings.TrimPrefix(strings.Join(wanted, "\n"), "  ") + "\n\n  The end."
	if got := printedRows.rows(); got != want {
		t.Errorf("printed = %q, want %q", got, want)
	}
}

// TU-5: Esc and a tool line keep the rest of the answer, once and in order. The next answer gets its own bullet.
func TestTheRestOfAnAnswerIsKeptBeforeWhatComesNext(t *testing.T) {
	model := streamedScreen(20)
	printedRows := &scrollback{}
	call := types.ToolCall{ID: "c1", Name: "run_build", Arguments: "{}"}

	printedRows.update(model, types.TextDeltaMessage{Text: "I build it.\n\nWait a mo"})
	printedRows.update(model, types.ToolStartedMessage{Call: call})
	printedRows.update(model, types.ToolFinishedMessage{Call: call, Result: types.ToolResult{Text: "built"}})
	printedRows.update(model, types.TextDeltaMessage{Text: strings.Repeat("- row\n", 30) + "- half a r"})
	printedRows.update(model, types.TurnFinishedMessage{Err: agenterrors.NewErrAgentTurnCancelled()})

	want := "⏺ I build it.\n\n  Wait a mo\n\n⏺ Run build()\n  ⎿  built\n\n⏺ - row\n" + strings.Repeat("  - row\n", 29) +
		"  - half a r\n\n  ⎿  Interrupted · What should Forge do instead?"
	if got := printedRows.rows(); got != want {
		t.Errorf("printed = %q, want %q", got, want)
	}
}

// TU-5: a line of Forge itself between two pieces of a list stands on its own.
func TestAHeartbeatBetweenTwoPiecesOfAListStandsAlone(t *testing.T) {
	model := streamedScreen(20)
	printedRows := &scrollback{}
	printedRows.update(model, types.TextDeltaMessage{Text: strings.Repeat("- row\n", 30)})

	model.PrintNotice("Still working")
	printedRows.update(model, types.ModelCallFinishedMessage{})

	if got := printedRows.rows(); !strings.HasSuffix(got, "  - row\n\n  Still working\n\n  - row") {
		t.Errorf("printed = %q, want the notice between empty rows", got)
	}
}

// TU-6: words on the screen are activity. 60 seconds of steady text or reasoning print no heartbeat; silence after it does.
func TestStreamedWordsKeepTheHeartbeatQuiet(t *testing.T) {
	messages := map[string]tea.Msg{"text": types.TextDeltaMessage{Text: "word "}, "reasoning": types.ReasoningDeltaMessage{Text: "word "}}
	for name, message := range messages {
		t.Run(name, func(t *testing.T) {
			model, now := newClockScreen()
			typeText(model, "go")

			for range 60 {
				*now = now.Add(time.Second)
				model.Route(message)
				model.Route(types.SessionTickMessage{})
			}
			if strings.Contains(printed(model), shared.HeartbeatPhrase) {
				t.Errorf("printed = %q, want no heartbeat while words appear", printed(model))
			}
			*now = now.Add(15 * time.Second)
			model.Route(types.SessionTickMessage{})
			if !strings.Contains(printed(model), shared.HeartbeatPhrase) {
				t.Errorf("printed = %q, want a heartbeat after 15 silent seconds", printed(model))
			}
		})
	}
}

// CF-4: /login prints what OpenRouter's list says about the model it saved.
func TestLoginPrintsTheNoticeOfTheSavedModel(t *testing.T) {
	model, _ := newTestScreenForFixedLogin(&noticeLoginService{misspelledModel: "antropic/claude-opus"})

	model.Route(types.LoginFinishedMessage{MaskedKey: "sk-or-…", Model: "antropic/claude-opus"})

	if output := printed(model); !strings.Contains(output, "Check the spelling.") {
		t.Errorf("printed = %q, want the notice", output)
	}
}
