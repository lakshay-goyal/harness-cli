package agentcommands

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// SuggestionTooLongReason is shown when Enter would submit a suggestion the box cut off.
const SuggestionTooLongReason = "The suggestion is longer than the box. Press Tab to see all of it, or type your answer."

// openedWhileTypingReason is shown on a question that opened in the middle of typing, until its first accepted key.
const openedWhileTypingReason = "This question opened while you were typing, so it ignores keys for its first second."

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
	Reason   string // why the last answer was refused, or why keys were ignored
	// ignoresKeysUntil is set when the question opened while the person was typing; zero takes keys at once.
	ignoresKeysUntil time.Time
	// isPrintedAbove is true when the whole question is in the scrollback, because the panel did not fit the terminal.
	isPrintedAbove bool
}

// newQuestionPanel builds the panel with the cursor on the recommended or default choice.
func newQuestionPanel(question sharedmodels.Question, reply chan types.QuestionReply, width int) *questionPanel {
	question = cleanQuestion(question)
	panel := &questionPanel{question: question, reply: reply, options: questionChoices(question), checked: map[int]bool{}}
	panel.FreeText = textinput.New()
	panel.FreeText.Prompt = GlyphPrompt + " "
	panel.FreeText.Placeholder = screenLine(panel.suggestion())
	if panel.isConfirm() {
		panel.FreeText.Placeholder = confirmBoxPlaceholder
	}
	if panel.allowsTypedOther() {
		panel.FreeText.Placeholder = typeYourOwnPlaceholder
	}
	panel.setWidth(width)
	panel.FreeText.Focus()
	panel.cursor = panel.startingCursor()
	return panel
}

// cleanQuestion removes what could redraw the terminal or change how the question reads from every text the panel
// shows. An option keeps its value, because the value is the answer; its label is what the panel shows.
func cleanQuestion(question sharedmodels.Question) sharedmodels.Question {
	question.Text = SanitizeScreenText(question.Text)
	question.Why = SanitizeScreenText(question.Why)
	options := []sharedmodels.QuestionOption{}
	for _, option := range question.Options {
		option.Label = screenLine(prompteradapters.OptionLabel(option))
		option.Description = screenLine(option.Description)
		options = append(options, option)
	}
	question.Options = options
	return question
}

// setWidth fits the text box to the terminal's width.
func (panel *questionPanel) setWidth(width int) {
	panel.FreeText.Width = safeWidth(width - 8)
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
	panel.FreeText.SetValue(SanitizeScreenText(suggestion))
	panel.FreeText.CursorEnd()
	return true
}

// questionChoices returns the options to pick from: the question's own, or yes and no for a confirm question.
func questionChoices(question sharedmodels.Question) []sharedmodels.QuestionOption {
	if question.Kind == sharedmodels.QuestionKindConfirm {
		return []sharedmodels.QuestionOption{
			{Value: sharedmodels.ConfirmAnswerYes, Label: sharedmodels.ConfirmAnswerYes},
			{Value: sharedmodels.ConfirmAnswerNo, Label: sharedmodels.ConfirmAnswerNo},
		}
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
	if panel.Reason == openedWhileTypingReason {
		panel.Reason = ""
	}
	if key.String() == "enter" {
		return panel.submit(), nil
	}
	if panel.isFreeText() && key.String() == "tab" && panel.acceptSuggestion() {
		return nil, nil
	}
	if panel.isFreeText() {
		var command tea.Cmd
		panel.FreeText, command = updateLineBox(panel.FreeText, key)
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
	panel.FreeText, command = updateLineBox(panel.FreeText, key)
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

const (
	// panelFrameRows are the rows of the panel that are always there: its top and bottom border and the key hint.
	panelFrameRows = 3
	// minChoiceRows are the rows the choices of a short panel get before the note and the empty rows get any.
	minChoiceRows = 3
)

// view draws the panel: the question, why it is asked, the choices or the text box, and the keys to use. When the whole
// question is in the scrollback it draws a short panel that fits in the rows of the terminal.
func (panel *questionPanel) view(styles sessionStyles, width int, rows int) string {
	textWidth := panelTextWidth(width)
	content := panel.fullContent(styles, textWidth)
	if panel.isPrintedAbove {
		content = panel.shortContent(styles, textWidth, rows-panelFrameRows)
	}
	box := styles.panel.Width(safeWidth(width - 2)).Render(content)
	return box + "\n" + styles.faint.Render("  "+panel.KeyHint())
}

// fullContent draws the whole question, the choices, the text box and the reason with empty rows between them.
func (panel *questionPanel) fullContent(styles sessionStyles, textWidth int) string {
	parts := []string{panel.header(styles, textWidth), strings.Join(panel.choiceBlocks(styles, textWidth), "\n")}
	parts = append(parts, panel.footerBlocks(styles, textWidth)...)
	return strings.Join(parts, "\n\n")
}

// shortContent draws the panel in the given rows: the first line of the question, the choices around the cursor, the
// text box and the reason. The note and the empty rows between them are drawn only while the choices keep enough rows.
func (panel *questionPanel) shortContent(styles sessionStyles, textWidth int, rows int) string {
	firstLine, _, _ := strings.Cut(strings.TrimSpace(panel.question.Text), "\n")
	header := styles.bold.Width(textWidth).Render(truncateText(firstLine, textWidth))
	footerBlocks := panel.footerBlocks(styles, textWidth)
	choices := panel.choiceBlocks(styles, textWidth)
	choiceRows := rows - lipgloss.Height(header)
	for _, block := range footerBlocks {
		choiceRows -= lipgloss.Height(block)
	}
	spareRows := choiceRows - min(lipgloss.Height(strings.Join(choices, "\n")), minChoiceRows)

	if spareRows >= 1 {
		header += "\n" + styles.dim.Render("(the full question is above)")
		spareRows--
		choiceRows--
	}
	footerGap := "\n"
	if spareRows >= len(footerBlocks) {
		footerGap = "\n\n"
		spareRows -= len(footerBlocks)
		choiceRows -= len(footerBlocks)
	}
	if spareRows >= 1 {
		header += "\n"
		choiceRows--
	}
	if !panel.isFreeText() {
		choices = panel.choicesAroundCursor(styles, choices, choiceRows)
	}
	content := header + "\n" + strings.Join(choices, "\n")
	for _, block := range footerBlocks {
		content += footerGap + block
	}
	return content
}

// panelTextWidth is the width of the text inside the panel's border and padding.
func panelTextWidth(width int) int {
	return safeWidth(width-2) - 2
}

// header is the question and why it is asked.
func (panel *questionPanel) header(styles sessionStyles, textWidth int) string {
	header := styles.bold.Width(textWidth).Render(panel.question.Text)
	if panel.question.Why != "" {
		header += "\n" + styles.dim.Width(textWidth).Render(panel.question.Why)
	}
	return header
}

// footerBlocks are the text box under the choices and the reason line, when the panel has them.
func (panel *questionPanel) footerBlocks(styles sessionStyles, textWidth int) []string {
	blocks := []string{}
	if panel.hasBoxUnderChoices() {
		blocks = append(blocks, panel.FreeText.View())
	}
	if panel.Reason != "" {
		blocks = append(blocks, styles.errorText.Width(textWidth).Render(SanitizeScreenText(panel.Reason)))
	}
	return blocks
}

// fullText is the whole question for the scrollback: the text, why it is asked and every option.
func (panel *questionPanel) fullText(styles sessionStyles, width int) string {
	textWidth := panelTextWidth(width)
	lines := []string{panel.header(styles, textWidth)}
	for index, option := range panel.question.Options {
		line := fmt.Sprintf("%d. %s", index+1, option.Label)
		if option.Description != "" {
			line += " — " + option.Description
		}
		lines = append(lines, styles.text.Width(textWidth).Render(line))
	}
	return indentLines(strings.Join(lines, "\n"), "  ")
}

// choiceBlocks draws the numbered options with the cursor, one block of wrapped rows per option, or the text box for a
// free-text question.
func (panel *questionPanel) choiceBlocks(styles sessionStyles, textWidth int) []string {
	if panel.isFreeText() {
		return []string{panel.FreeText.View()}
	}
	blocks := []string{}
	for index, option := range panel.options {
		marker := "  "
		if index == panel.cursor {
			marker = GlyphPrompt + " "
		}
		label := fmt.Sprintf("%d. %s", index+1, option.Label)
		if panel.question.Kind == sharedmodels.QuestionKindMultiChoice {
			label = checkBox(panel.checked[index]) + " " + label
		}
		if option.Value == panel.question.Recommended {
			label += styles.dim.Render("  (recommended)")
		}
		block := marker + label
		if index == panel.cursor {
			block = styles.selected.Render(marker) + styles.selected.Render(label)
		}
		if option.Description != "" {
			block += "\n     " + styles.dim.Render(option.Description)
		}
		blocks = append(blocks, styles.text.Width(textWidth).Render(block))
	}
	return blocks
}

// choicesAroundCursor keeps the option with the cursor and as many options around it as fit in the rows. When some are
// hidden, the last row says how many, unless the option with the cursor needs that row.
func (panel *questionPanel) choicesAroundCursor(styles sessionStyles, blocks []string, rows int) []string {
	if lipgloss.Height(strings.Join(blocks, "\n")) <= rows {
		return blocks
	}
	rowsLeft := max(rows, 1)
	hasRowForHidden := len(blocks) > 1 && rowsLeft > 1
	if hasRowForHidden {
		rowsLeft--
	}
	shown := panel.choicesThatFit(blocks, rowsLeft)
	if !hasRowForHidden {
		return shown
	}
	hidden := len(blocks) - len(shown)
	return append(shown, styles.faint.Render(fmt.Sprintf("  … %d more · ↑/↓ to see them", hidden)))
}

// choicesThatFit adds the options below and above the one with the cursor, in turns, until the rows are used up. An
// option that is higher than the rows is cut.
func (panel *questionPanel) choicesThatFit(blocks []string, rowsLeft int) []string {
	cursorRows := strings.Split(blocks[panel.cursor], "\n")
	shown := []string{strings.Join(cursorRows[:min(len(cursorRows), rowsLeft)], "\n")}
	rowsLeft -= lipgloss.Height(shown[0])
	above, below := panel.cursor-1, panel.cursor+1
	for {
		hasAdded := false
		if below < len(blocks) && lipgloss.Height(blocks[below]) <= rowsLeft {
			shown = append(shown, blocks[below])
			rowsLeft -= lipgloss.Height(blocks[below])
			below++
			hasAdded = true
		}
		if above >= 0 && lipgloss.Height(blocks[above]) <= rowsLeft {
			shown = append([]string{blocks[above]}, shown...)
			rowsLeft -= lipgloss.Height(blocks[above])
			above--
			hasAdded = true
		}
		if !hasAdded {
			return shown
		}
	}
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
	return truncateText(panel.question.Text, 80) + " → " + screenLine(strings.Join(answer.Values, ", "))
}

// checkBox draws a ticked or empty box.
func checkBox(ticked bool) string {
	if ticked {
		return "[x]"
	}
	return "[ ]"
}
