package agentcommands

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/commands"
	"harness_cli/internal/config"
	"harness_cli/internal/types"
)

// Glyphs of the session screen.
const (
	glyphBullet      = "⏺"
	glyphResult      = "⎿"
	GlyphPrompt      = "❯"
	glyphReasoning   = "✻"
	resultIndent     = "  " + glyphResult + "  "
	continueIndent   = "     "
	maxResultLines   = 4
	maxArgumentChars = 90
	maxSubEventChars = 110
	minimumWidth     = 20
)

// forgeLogo is Forge's anvil, drawn in block characters.
var forgeLogo = []string{
	" ▄▄█████▄▄ ",
	" ▀▀█████▀▀ ",
	"   ▄███▄   ",
}

// spinnerFrames is the star that turns while the agent works.
var spinnerFrames = []string{"·", "✢", "✳", "✶", "✻", "✽", "✻", "✶", "✳", "✢"}

// workingVerbs are what the spinner line says while the agent works, picked by how long the turn has run.
var workingVerbs = []string{"Forging", "Hammering", "Tempering", "Smelting", "Annealing", "Quenching"}

// renderWelcome draws the header: the logo, the version, the model, the folder and when reviews go to Codex.
func renderWelcome(styles sessionStyles, version string, model string, folder string, loggedIn bool, reviewsCodex bool) string {
	reviewLine := model + " · OpenRouter"
	if reviewsCodex {
		reviewLine += " · Reviews: Codex"
	}
	infoLines := []string{
		styles.title.Render("Forge") + " " + styles.dim.Render(version),
		styles.dim.Render(reviewLine),
		styles.dim.Render(folder),
	}
	lines := []string{}
	for index, logoLine := range forgeLogo {
		lines = append(lines, styles.logo.Render(logoLine)+"  "+infoLines[index])
	}
	header := strings.Join(lines, "\n")
	if !loggedIn {
		header += "\n\n" + styles.warningText.Render("  Not logged in. Type /login to save your OpenRouter API key.")
	}
	return header + "\n"
}

// codexReviewsEnabled says whether the start header should show "Reviews: Codex": the configured judge is codex
// and the process adapter finds its program. No env var or LookPath is read here directly.
func codexReviewsEnabled(codexInstalled func() bool, runner types.ProcessRunner) bool {
	judgeConfig, err := config.LoadJudgeConfig()
	if err != nil || judgeConfig.Judge != config.JudgeCodex {
		return false
	}
	if codexInstalled != nil {
		return codexInstalled()
	}
	if runner == nil {
		return false
	}
	_, err = runner.LookPath(judgeConfig.CodexCommand)
	return err == nil
}

// renderUserPrompt draws what the user typed, on a grey band like other agent CLIs.
func renderUserPrompt(styles sessionStyles, prompt string, width int) string {
	lines := strings.Split(SanitizeScreenText(prompt), "\n")
	rendered := []string{}
	for index, line := range lines {
		prefix := "  "
		if index == 0 {
			prefix = GlyphPrompt + " "
		}
		rendered = append(rendered, styles.userPrompt.Width(safeWidth(width)).Render(prefix+line))
	}
	return strings.Join(rendered, "\n")
}

// renderReasoning draws the model's reasoning, dim and italic, under a "Thinking" line.
func renderReasoning(styles sessionStyles, reasoning string, width int) string {
	trimmed := strings.TrimSpace(SanitizeScreenText(reasoning))
	if trimmed == "" {
		return ""
	}
	header := styles.reasoning.Render(glyphReasoning + " Thinking…")
	body := styles.reasoning.Width(safeWidth(width - len(continueIndent))).Render(trimmed)
	return header + "\n" + indentLines(body, "  ")
}

// renderAnswerPiece draws the agent's answer, or a piece of it. The first piece gets a white bullet; a later one starts
// at the same column and keeps the blank lines and the spaces before its first word, because it can start inside a list
// or a code block.
func renderAnswerPiece(styles sessionStyles, text string, width int, isFirstPiece bool) string {
	cleaned := strings.TrimRight(SanitizeScreenText(text), " \t\n")
	if cleaned == "" {
		return ""
	}
	margin, piece := "  ", cleaned
	if isFirstPiece {
		margin, piece = styles.bulletText.Render(glyphBullet)+" ", strings.TrimSpace(cleaned)
	}
	return hangingIndent(margin, styles.text.Width(safeWidth(width-2)).Render(piece))
}

// splitAtLastBlankLine returns the text before the last blank line and the text after it. Of several blank lines in a row
// one is the split and the others stay in the second part, so code keeps its blank lines. Without a blank line the first
// part is "". The last line does not count, because more text can still arrive for it.
func splitAtLastBlankLine(text string) (string, string) {
	lines := strings.Split(text, "\n")
	for index := len(lines) - 2; index > 0; index-- {
		if strings.TrimSpace(lines[index]) != "" {
			continue
		}
		firstBlank := index
		for firstBlank > 0 && strings.TrimSpace(lines[firstBlank-1]) == "" {
			firstBlank--
		}
		return strings.Join(lines[:firstBlank], "\n"), strings.Join(lines[firstBlank+1:], "\n")
	}
	return "", text
}

// splitBeforeLastLine returns the text before its last line with words, and that line with what follows. The second part
// is never blank, so a blank line that arrives next still ends the paragraph.
func splitBeforeLastLine(text string) (string, string) {
	lastBreak := strings.LastIndex(strings.TrimRight(text, " \t\n"), "\n")
	if lastBreak < 0 {
		return "", text
	}
	return text[:lastBreak], text[lastBreak+1:]
}

// renderToolCall draws one tool call: a bullet coloured by its state, the tool's title and its arguments.
func renderToolCall(styles sessionStyles, call types.ToolCall, bullet lipgloss.Style) string {
	return bullet.Render(glyphBullet) + " " + styles.toolName.Render(toolTitle(call.Name)) + styles.dim.Render("("+toolArgumentsSummary(call.Arguments)+")")
}

// renderToolResult draws the first lines of a tool result under the call.
func renderToolResult(styles sessionStyles, result types.ToolResult, width int) string {
	lines := strings.Split(strings.TrimSpace(SanitizeScreenText(result.Text)), "\n")
	shown := lines
	if len(lines) > maxResultLines {
		shown = lines[:maxResultLines]
	}
	style := styles.dim
	if result.IsError {
		style = styles.errorText
	}
	rendered := []string{}
	for index, line := range shown {
		prefix := continueIndent
		if index == 0 {
			prefix = resultIndent
		}
		rendered = append(rendered, prefix+style.Render(truncateText(line, safeWidth(width-len(continueIndent)))))
	}
	if len(lines) > maxResultLines {
		rendered = append(rendered, continueIndent+styles.faint.Render(fmt.Sprintf("… +%d lines", len(lines)-maxResultLines)))
	}
	return strings.Join(rendered, "\n")
}

// renderErrorLine draws an error under a red bullet.
func renderErrorLine(styles sessionStyles, message string) string {
	return styles.bulletError.Render(glyphBullet) + " " + styles.errorText.Render(SanitizeScreenText(message))
}

// renderNotice draws a short dim system line, such as the answer to a slash commands.
func renderNotice(styles sessionStyles, message string) string {
	return indentLines(styles.dim.Render(SanitizeScreenText(message)), "  ")
}

// renderSpinnerLine draws the working line: the turning star, the verb, the time and the hint to interrupt.
func renderSpinnerLine(styles sessionStyles, frame int, elapsed time.Duration, outputTokens int) string {
	star := spinnerFrames[frame%len(spinnerFrames)]
	seconds := int(elapsed.Seconds())
	verb := workingVerbs[(seconds/8)%len(workingVerbs)]
	details := fmt.Sprintf("(%ds", seconds)
	if outputTokens > 0 {
		details += fmt.Sprintf(" · ↓ %s tokens", compactNumber(outputTokens))
	}
	details += " · esc to interrupt)"
	return styles.accent.Render(star+" "+verb+"…") + " " + styles.dim.Render(details)
}

// toolTitle turns a tool name into a title: run_research → Run research.
func toolTitle(name string) string {
	words := strings.ReplaceAll(SanitizeScreenText(name), "_", " ")
	if words == "" {
		return name
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

// toolArgumentsSummary turns JSON arguments into "key: value, …", cut to one line.
func toolArgumentsSummary(arguments string) string {
	var values map[string]any
	if err := json.Unmarshal([]byte(arguments), &values); err != nil || len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := []string{}
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s: %v", key, values[key]))
	}
	return truncateText(strings.Join(parts, ", "), maxArgumentChars)
}

// subEventLine turns an event of a phase service's own agent into one progress line, or "" for events that say
// nothing useful on screen.
func subEventLine(event types.Event) string {
	switch event.Type {
	case eventadapters.EventTypeToolCall:
		var data types.ToolCallData
		if json.Unmarshal(event.Data, &data) != nil {
			return ""
		}
		return truncateText(data.ToolName+"("+compactJSON(data.Input)+")", maxSubEventChars)
	case eventadapters.EventTypePhaseChanged:
		var data types.PhaseChangedData
		if json.Unmarshal(event.Data, &data) != nil {
			return ""
		}
		return "phase " + data.Phase + " → " + data.Status
	case eventadapters.EventTypeError:
		return truncateText("error: "+compactJSON(event.Data), maxSubEventChars)
	default:
		return ""
	}
}

// noticeOfEvent returns the text of a notice from Forge itself, or "" for every other event.
func noticeOfEvent(event types.Event) string {
	var data types.AssistantTextData
	if event.Type != eventadapters.EventTypeAssistantText || json.Unmarshal(event.Data, &data) != nil || !data.Notice {
		return ""
	}
	return data.Text
}

// NewNoticePrinter returns a listener that prints every notice from Forge itself, for example that an install still runs,
// as one line. Commands that the harness starts use it, because they have no session screen.
func NewNoticePrinter(output io.Writer) func(event types.Event) {
	return func(event types.Event) {
		if notice := noticeOfEvent(event); notice != "" {
			writeText(output, SanitizeScreenText(notice)+"\n")
		}
	}
}

// compactJSON returns JSON on one line without spaces, or the raw text when it is not JSON.
func compactJSON(data json.RawMessage) string {
	var values map[string]any
	if json.Unmarshal(data, &values) != nil {
		return strings.TrimSpace(string(data))
	}
	parts := []string{}
	for _, key := range sortedMapKeys(values) {
		parts = append(parts, fmt.Sprintf("%v", values[key]))
	}
	return strings.Join(parts, ", ")
}

// sortedMapKeys returns the keys of a JSON object from a to z.
func sortedMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// truncateText cuts text to at most limit characters on one line, ending with "…" when cut.
func truncateText(text string, limit int) string {
	oneLine := screenLine(text)
	runes := []rune(oneLine)
	if limit < 2 || len(runes) <= limit {
		return oneLine
	}
	return string(runes[:limit-1]) + "…"
}

// indentLines puts prefix before every line of text.
func indentLines(text string, prefix string) string {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		lines[index] = prefix + line
	}
	return strings.Join(lines, "\n")
}

// hangingIndent puts first before the first line and spaces of the same width before every other line.
func hangingIndent(first string, body string) string {
	padding := strings.Repeat(" ", lipgloss.Width(first))
	lines := strings.Split(body, "\n")
	for index, line := range lines {
		if index == 0 {
			lines[index] = first + line
			continue
		}
		lines[index] = padding + line
	}
	return strings.Join(lines, "\n")
}

// compactNumber writes 1234 as 1.2k.
func compactNumber(number int) string {
	return commands.CompactNumber(number)
}

// safeWidth keeps a width usable on a very narrow or unknown terminal.
func safeWidth(width int) int {
	if width < minimumWidth {
		return minimumWidth
	}
	return width
}

// SanitizeScreenText drops control characters (escape sequences included) that text from a model or a tool could
// use to redraw the user's terminal, and direction characters that make text read differently from what it says.
// Line breaks and tabs stay.
func SanitizeScreenText(text string) string {
	var cleaned strings.Builder
	for _, character := range text {
		isControl := character < 0x20 || (character >= 0x7f && character < 0xa0)
		if isControl && character != '\n' && character != '\t' {
			continue
		}
		if sharedcommands.IsBidirectionalControl(character) {
			continue
		}
		cleaned.WriteRune(character)
	}
	return cleaned.String()
}

// screenLine cleans text and puts it on one line, for places where a line break would look like the next row.
func screenLine(text string) string {
	return strings.Join(strings.Fields(SanitizeScreenText(text)), " ")
}
