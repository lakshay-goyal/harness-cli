package agentcommands

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// SuggestionTooLongReason is shown when Enter would submit a suggestion the box cut off.
const SuggestionTooLongReason = "The suggestion is longer than the box. Press Tab to see all of it, or type your answer."

// Placeholders of the text box under the choices of a question that also takes a typed answer.
const (
	confirmBoxPlaceholder  = "or type use 4"
	typeYourOwnPlaceholder = "or type your own answer"
)

// questionPanel is a question a phase service asked, shown in place of the prompt box until the user answers.
type questionPanel struct {
	question sharedmodels.Question
	reply    chan types.QuestionReply
	options  []sharedmodels.QuestionOption // the choices; yes/no for a confirm question
	cursor   int
	checked  map[int]bool // multi-choice ticks
	FreeText textinput.Model
	Reason   string // why the last answer was refused
}

// newQuestionPanel builds the panel with the cursor on the recommended or default choice.
func newQuestionPanel(question sharedmodels.Question, reply chan types.QuestionReply, width int) *questionPanel {
	panel := &questionPanel{question: question, reply: reply, options: questionChoices(question), checked: map[int]bool{}}
	panel.FreeText = textinput.New()
	panel.FreeText.Prompt = GlyphPrompt + " "
	panel.FreeText.Placeholder = panel.suggestion()
	if panel.isConfirm() {
		panel.FreeText.Placeholder = confirmBoxPlaceholder
	}
	if panel.allowsTypedOther() {
		panel.FreeText.Placeholder = typeYourOwnPlaceholder
	}
	panel.FreeText.Width = safeWidth(width - 8)
	panel.FreeText.Focus()
	panel.cursor = panel.startingCursor()
	return panel
}

// suggestion is the answer shown greyed out in the text box: the recommended answer, else the default.
func (panel *questionPanel) suggestion() string {
	if panel.question.Recommended != "" {
		return panel.question.Recommended
	}
	return panel.question.Default
}

// acceptSuggestion copies the suggestion into the text box, so the user can submit it with Enter or edit it first.
// It reports false when there is no suggestion to copy.
func (panel *questionPanel) acceptSuggestion() bool {
	suggestion := panel.suggestion()
	if suggestion == "" {
		return false
	}
	panel.FreeText.SetValue(suggestion)
	panel.FreeText.CursorEnd()
	return true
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

// isConfirm reports whether the question is a yes/no confirmation that also accepts a typed "use N".
func (panel *questionPanel) isConfirm() bool {
	return panel.question.Kind == sharedmodels.QuestionKindConfirm
}

// allowsTypedOther reports whether the question is a single choice that also accepts a typed answer.
func (panel *questionPanel) allowsTypedOther() bool {
	return panel.question.Kind == sharedmodels.QuestionKindSingleChoice && panel.question.AllowOther
}

// hasBoxUnderChoices reports whether a text box sits under the choices, so the user can pick or type.
func (panel *questionPanel) hasBoxUnderChoices() bool {
	return panel.isConfirm() || panel.allowsTypedOther()
}

// handleKey moves the cursor, ticks a choice or types, and returns the reply once the answer is valid.
func (panel *questionPanel) handleKey(key tea.KeyMsg) (*types.QuestionReply, tea.Cmd) {
	if key.String() == "enter" {
		return panel.submit(), nil
	}
	if panel.isFreeText() && key.String() == "tab" && panel.acceptSuggestion() {
		return nil, nil
	}
	if panel.isFreeText() {
		var command tea.Cmd
		panel.FreeText, command = panel.FreeText.Update(key)
		return nil, command
	}
	if panel.hasBoxUnderChoices() {
		return panel.handleChoiceOrTypedKey(key)
	}
	panel.moveOrTick(key.String())
	return nil, nil
}

// handleChoiceOrTypedKey keeps the choices while letting the user type an answer, such as "use 4" for a confirm
// question or their own answer for a single choice. While the box is empty the arrows, j/k, tab and (confirm only)
// 1-9 move the cursor; every other key goes into the box. A typed-answer question takes digits into the box.
func (panel *questionPanel) handleChoiceOrTypedKey(key tea.KeyMsg) (*types.QuestionReply, tea.Cmd) {
	keyName := key.String()
	if strings.TrimSpace(panel.FreeText.Value()) == "" {
		if panel.isLetterMoveKey(keyName) {
			panel.moveOrTick(keyName)
			return nil, nil
		}
		switch keyName {
		case "up", "shift+tab", keyDown, "tab":
			panel.moveOrTick(keyName)
			return nil, nil
		case " ":
			return nil, nil
		}
		if !panel.allowsTypedOther() && len(keyName) == 1 && keyName[0] >= '1' && keyName[0] <= '9' {
			panel.jumpToNumber(keyName)
			return nil, nil
		}
	}
	var command tea.Cmd
	panel.FreeText, command = panel.FreeText.Update(key)
	return nil, command
}

// isLetterMoveKey reports whether j or k moves the cursor. In a question that takes a typed answer they type
// instead, so an answer such as "just me" keeps its first letter.
func (panel *questionPanel) isLetterMoveKey(keyName string) bool {
	return (keyName == "j" || keyName == "k") && !panel.allowsTypedOther()
}

// moveOrTick handles the arrow keys, space and the number keys of a choice question.
func (panel *questionPanel) moveOrTick(keyName string) {
	switch keyName {
	case "up", "k", "shift+tab":
		panel.cursor = (panel.cursor - 1 + len(panel.options)) % len(panel.options)
	case keyDown, "j", "tab":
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
// its reason; a valid one becomes the reply. Enter on an empty text box takes the suggestion it shows.
func (panel *questionPanel) submit() *types.QuestionReply {
	if panel.isFreeText() && panel.FreeText.Value() == "" && panel.suggestion() != "" {
		return panel.submitSuggestion()
	}
	return panel.submitTexts(panel.answerTexts())
}

// submitSuggestion answers with the suggestion shown in the empty box: the default (recorded as taken by default),
// or a recommendation that differs from it. A suggestion cut off by the box is refused, so the user never submits
// words they could not see; Tab shows it whole.
func (panel *questionPanel) submitSuggestion() *types.QuestionReply {
	if utf8.RuneCountInString(panel.suggestion()) > panel.FreeText.Width {
		panel.Reason = SuggestionTooLongReason
		return nil
	}
	if panel.question.Recommended != "" && panel.question.Recommended != panel.question.Default {
		return panel.submitTexts(prompteradapters.SplitQuestionText(panel.question, panel.question.Recommended))
	}
	defaultAnswer, hasDefault := prompteradapters.DefaultAnswer(panel.question)
	if !hasDefault {
		return panel.submitTexts(panel.answerTexts())
	}
	return &types.QuestionReply{Answer: defaultAnswer}
}

// submitTexts checks the texts and returns the reply, or keeps the panel open with the reason they were refused.
func (panel *questionPanel) submitTexts(texts []string) *types.QuestionReply {
	if len(texts) == 0 {
		defaultAnswer, hasDefault := prompteradapters.DefaultAnswer(panel.question)
		if hasDefault {
			return &types.QuestionReply{Answer: defaultAnswer}
		}
	}
	values, err := prompteradapters.ResolvePersonAnswerTexts(panel.question, texts)
	if err != nil {
		panel.Reason = prompteradapters.InvalidAnswerReason(err)
		return nil
	}
	return &types.QuestionReply{Answer: sharedmodels.Answer{QuestionID: panel.question.ID, Values: values}}
}

// answerTexts returns what the user chose or typed.
func (panel *questionPanel) answerTexts() []string {
	if panel.isFreeText() {
		return prompteradapters.SplitQuestionText(panel.question, panel.FreeText.Value())
	}
	if panel.allowsTypedOther() {
		if optionValue, isPosition := panel.optionAtTypedNumber(); isPosition {
			return []string{optionValue}
		}
	}
	if panel.hasBoxUnderChoices() && strings.TrimSpace(panel.FreeText.Value()) != "" {
		return prompteradapters.SplitQuestionText(panel.question, panel.FreeText.Value())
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

// optionAtTypedNumber returns the option the box names by its position, with the same rule as the terminal.
func (panel *questionPanel) optionAtTypedNumber() (string, bool) {
	return prompteradapters.OptionAtTypedPosition(panel.question, panel.FreeText.Value())
}

// view draws the panel: the question, why it is asked, the choices or the text box, and the keys to use.
func (panel *questionPanel) view(styles sessionStyles, width int) string {
	lines := []string{styles.bold.Render(panel.question.Text)}
	if panel.question.Why != "" {
		lines = append(lines, styles.dim.Width(safeWidth(width-6)).Render(panel.question.Why))
	}
	lines = append(lines, "")
	lines = append(lines, panel.choiceLines(styles)...)
	if panel.Reason != "" {
		lines = append(lines, "", styles.errorText.Render(panel.Reason))
	}
	box := styles.panel.Width(safeWidth(width - 2)).Render(strings.Join(lines, "\n"))
	return box + "\n" + styles.faint.Render("  "+panel.KeyHint())
}

// choiceLines draws the numbered options with the cursor, or the text box for a free-text question.
func (panel *questionPanel) choiceLines(styles sessionStyles) []string {
	if panel.isFreeText() {
		return []string{panel.FreeText.View()}
	}
	lines := []string{}
	for index, option := range panel.options {
		marker := "  "
		if index == panel.cursor {
			marker = GlyphPrompt + " "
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
	if panel.hasBoxUnderChoices() {
		lines = append(lines, "", panel.FreeText.View())
	}
	return lines
}

// KeyHint tells the user which keys answer this kind of question.
func (panel *questionPanel) KeyHint() string {
	if panel.isFreeText() && panel.suggestion() != "" {
		return "tab to use the suggestion · enter to submit · esc to interrupt"
	}
	if panel.isFreeText() {
		return "enter to submit · esc to interrupt"
	}
	if panel.question.Kind == sharedmodels.QuestionKindMultiChoice {
		return "space to tick · enter to submit · ↑/↓ to move · esc to interrupt"
	}
	if panel.isConfirm() {
		return "enter to select · type use 4 to change · ↑/↓ or 1-9 to move · esc to interrupt"
	}
	if panel.allowsTypedOther() {
		return "enter to select · type a number or your own answer · ↑/↓ to move · esc to interrupt"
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
