package agentcommands

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/sharedmodels"
)

// questionReply is the user's answer to one question, or why there is none.
type questionReply struct {
	answer sharedmodels.Answer
	err    error
}

// questionPanel is a question a phase service asked, shown in place of the prompt box until the user answers.
type questionPanel struct {
	question sharedmodels.Question
	reply    chan questionReply
	options  []sharedmodels.QuestionOption // the choices; yes/no for a confirm question
	cursor   int
	checked  map[int]bool // multi-choice ticks
	freeText textinput.Model
	reason   string // why the last answer was refused
}

// newQuestionPanel builds the panel with the cursor on the recommended or default choice.
func newQuestionPanel(question sharedmodels.Question, reply chan questionReply, width int) *questionPanel {
	panel := &questionPanel{question: question, reply: reply, options: questionChoices(question), checked: map[int]bool{}}
	panel.freeText = textinput.New()
	panel.freeText.Prompt = glyphPrompt + " "
	panel.freeText.Placeholder = question.Default
	panel.freeText.Width = safeWidth(width - 8)
	panel.freeText.Focus()
	panel.cursor = panel.startingCursor()
	return panel
}

// questionChoices returns the options to pick from: the question's own, or yes and no for a confirm question.
func questionChoices(question sharedmodels.Question) []sharedmodels.QuestionOption {
	if question.Kind == sharedmodels.QuestionKindConfirm {
		return []sharedmodels.QuestionOption{{Value: sharedmodels.ConfirmAnswerYes}, {Value: sharedmodels.ConfirmAnswerNo}}
	}
	return question.Options
}

// startingCursor puts the cursor on the recommended choice, else the default, else the first.
func (panel *questionPanel) startingCursor() int {
	for _, wanted := range []string{panel.question.Recommended, panel.question.Default} {
		for index, option := range panel.options {
			if wanted != "" && option.Value == wanted {
				return index
			}
		}
	}
	return 0
}

// isFreeText reports whether the user types the answer instead of picking it.
func (panel *questionPanel) isFreeText() bool {
	return len(panel.options) == 0
}

// handleKey moves the cursor, ticks a choice or types, and returns the reply once the answer is valid.
func (panel *questionPanel) handleKey(key tea.KeyMsg) (*questionReply, tea.Cmd) {
	if key.String() == "enter" {
		return panel.submit(), nil
	}
	if panel.isFreeText() {
		var command tea.Cmd
		panel.freeText, command = panel.freeText.Update(key)
		return nil, command
	}
	panel.moveOrTick(key.String())
	return nil, nil
}

// moveOrTick handles the arrow keys, space and the number keys of a choice question.
func (panel *questionPanel) moveOrTick(keyName string) {
	switch keyName {
	case "up", "k", "shift+tab":
		panel.cursor = (panel.cursor - 1 + len(panel.options)) % len(panel.options)
	case "down", "j", "tab":
		panel.cursor = (panel.cursor + 1) % len(panel.options)
	case " ":
		panel.checked[panel.cursor] = !panel.checked[panel.cursor]
	default:
		panel.jumpToNumber(keyName)
	}
}

// jumpToNumber moves the cursor to the option with that number (1 to 9).
func (panel *questionPanel) jumpToNumber(keyName string) {
	if len(keyName) != 1 || keyName[0] < '1' || keyName[0] > '9' {
		return
	}
	index := int(keyName[0] - '1')
	if index < len(panel.options) {
		panel.cursor = index
	}
}

// submit checks the answer with the same rules as the terminal prompter. A refused answer stays on screen with
// its reason; a valid one becomes the reply.
func (panel *questionPanel) submit() *questionReply {
	texts := panel.answerTexts()
	if len(texts) == 0 {
		defaultAnswer, hasDefault := prompteradapters.DefaultAnswer(panel.question)
		if hasDefault {
			return &questionReply{answer: defaultAnswer}
		}
	}
	values, err := prompteradapters.ResolveAnswerTexts(panel.question, texts)
	if err != nil {
		panel.reason = prompteradapters.InvalidAnswerReason(err)
		return nil
	}
	return &questionReply{answer: sharedmodels.Answer{QuestionID: panel.question.ID, Values: values}}
}

// answerTexts returns what the user chose or typed.
func (panel *questionPanel) answerTexts() []string {
	if panel.isFreeText() {
		return prompteradapters.SplitQuestionText(panel.question, panel.freeText.Value())
	}
	if panel.question.Kind != sharedmodels.QuestionKindMultiChoice {
		return []string{panel.options[panel.cursor].Value}
	}
	texts := []string{}
	for index, option := range panel.options {
		if panel.checked[index] {
			texts = append(texts, option.Value)
		}
	}
	if len(texts) == 0 {
		texts = append(texts, panel.options[panel.cursor].Value)
	}
	return texts
}

// view draws the panel: the question, why it is asked, the choices or the text box, and the keys to use.
func (panel *questionPanel) view(styles sessionStyles, width int) string {
	lines := []string{styles.bold.Render(panel.question.Text)}
	if panel.question.Why != "" {
		lines = append(lines, styles.dim.Width(safeWidth(width-6)).Render(panel.question.Why))
	}
	lines = append(lines, "")
	lines = append(lines, panel.choiceLines(styles)...)
	if panel.reason != "" {
		lines = append(lines, "", styles.errorText.Render(panel.reason))
	}
	box := styles.panel.Width(safeWidth(width - 2)).Render(strings.Join(lines, "\n"))
	return box + "\n" + styles.faint.Render("  "+panel.keyHint())
}

// choiceLines draws the numbered options with the cursor, or the text box for a free-text question.
func (panel *questionPanel) choiceLines(styles sessionStyles) []string {
	if panel.isFreeText() {
		return []string{panel.freeText.View()}
	}
	lines := []string{}
	for index, option := range panel.options {
		marker := "  "
		if index == panel.cursor {
			marker = glyphPrompt + " "
		}
		label := fmt.Sprintf("%d. %s", index+1, prompteradapters.OptionLabel(option))
		if panel.question.Kind == sharedmodels.QuestionKindMultiChoice {
			label = checkBox(panel.checked[index]) + " " + label
		}
		if option.Value == panel.question.Recommended {
			label += styles.dim.Render("  (recommended)")
		}
		line := marker + label
		if index == panel.cursor {
			line = styles.selected.Render(marker) + styles.selected.Render(label)
		}
		lines = append(lines, line)
		if option.Description != "" {
			lines = append(lines, "     "+styles.dim.Render(option.Description))
		}
	}
	return lines
}

// keyHint tells the user which keys answer this kind of question.
func (panel *questionPanel) keyHint() string {
	if panel.isFreeText() {
		return "enter to submit · esc to interrupt"
	}
	if panel.question.Kind == sharedmodels.QuestionKindMultiChoice {
		return "space to tick · enter to submit · ↑/↓ to move · esc to interrupt"
	}
	return "enter to select · ↑/↓ or 1-9 to move · esc to interrupt"
}

// summary is the line kept in the scrollback once the question is answered.
func (panel *questionPanel) summary(answer sharedmodels.Answer) string {
	return truncateText(panel.question.Text, 80) + " → " + strings.Join(answer.Values, ", ")
}

// checkBox draws a ticked or empty box.
func checkBox(ticked bool) string {
	if ticked {
		return "[x]"
	}
	return "[ ]"
}
