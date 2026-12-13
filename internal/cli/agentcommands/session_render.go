package agentcommands

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/services/agent"
)

// Glyphs of the session screen.
const (
	glyphBullet      = "⏺"
	glyphResult      = "⎿"
	glyphPrompt      = "❯"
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

// renderWelcome draws the header: the logo, the version, the model and the folder.
func renderWelcome(styles sessionStyles, version string, model string, folder string, loggedIn bool) string {
	infoLines := []string{
		styles.title.Render("Forge") + " " + styles.dim.Render(version),
		styles.dim.Render(model + " · OpenRouter"),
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

// renderUserPrompt draws what the user typed, on a grey band like other agent CLIs.
func renderUserPrompt(styles sessionStyles, prompt string, width int) string {
	lines := strings.Split(sanitizeScreenText(prompt), "\n")
	rendered := []string{}
	for index, line := range lines {
		prefix := "  "
		if index == 0 {
			prefix = glyphPrompt + " "
		}
		rendered = append(rendered, styles.userPrompt.Width(safeWidth(width)).Render(prefix+line))
	}
	return strings.Join(rendered, "\n")
}

// renderReasoning draws the model's reasoning, dim and italic, under a "Thinking" line.
func renderReasoning(styles sessionStyles, reasoning string, width int) string {
	trimmed := strings.TrimSpace(sanitizeScreenText(reasoning))
	if trimmed == "" {
		return ""
	}
	header := styles.reasoning.Render(glyphReasoning + " Thinking…")
	body := styles.reasoning.Width(safeWidth(width - len(continueIndent))).Render(trimmed)
	return header + "\n" + indentLines(body, "  ")
}

// renderAssistantText draws the agent's answer behind a white bullet.
func renderAssistantText(styles sessionStyles, text string, width int) string {
	trimmed := strings.TrimSpace(sanitizeScreenText(text))
	if trimmed == "" {
		return ""
	}
	body := styles.text.Width(safeWidth(width - 2)).Render(trimmed)
	return hangingIndent(styles.bulletText.Render(glyphBullet)+" ", body)
}

// renderToolCall draws one tool call: a bullet coloured by its state, the tool's title and its arguments.
func renderToolCall(styles sessionStyles, call agent.ToolCall, bullet lipgloss.Style) string {
	return bullet.Render(glyphBullet) + " " + styles.toolName.Render(toolTitle(call.Name)) + styles.dim.Render("("+toolArgumentsSummary(call.Arguments)+")")
}

// renderToolResult draws the first lines of a tool result under the call.
func renderToolResult(styles sessionStyles, result agent.ToolResult, width int) string {
	lines := strings.Split(strings.TrimSpace(sanitizeScreenText(result.Text)), "\n")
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
	return styles.bulletError.Render(glyphBullet) + " " + styles.errorText.Render(sanitizeScreenText(message))
}

// renderNotice draws a short dim system line, such as the answer to a slash command.
func renderNotice(styles sessionStyles, message string) string {
	return indentLines(styles.dim.Render(sanitizeScreenText(message)), "  ")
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
	words := strings.ReplaceAll(sanitizeScreenText(name), "_", " ")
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
func subEventLine(event eventadapters.Event) string {
	switch event.Type {
	case eventadapters.EventTypeToolCall:
		var data eventadapters.ToolCallData
		if json.Unmarshal(event.Data, &data) != nil {
			return ""
		}
		return truncateText(data.ToolName+"("+compactJSON(data.Input)+")", maxSubEventChars)
	case eventadapters.EventTypePhaseChanged:
		var data eventadapters.PhaseChangedData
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
	oneLine := strings.Join(strings.Fields(sanitizeScreenText(text)), " ")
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
	if number < 1000 {
		return fmt.Sprintf("%d", number)
	}
	return fmt.Sprintf("%.1fk", float64(number)/1000)
}

// safeWidth keeps a width usable on a very narrow or unknown terminal.
func safeWidth(width int) int {
	if width < minimumWidth {
		return minimumWidth
	}
	return width
}

// sanitizeScreenText drops control characters (escape sequences included) that text from a model or a tool could
// use to redraw the user's terminal. Line breaks and tabs stay.
func sanitizeScreenText(text string) string {
	var cleaned strings.Builder
	for _, character := range text {
		isControl := character < 0x20 || (character >= 0x7f && character < 0xa0)
		if isControl && character != '\n' && character != '\t' {
			continue
		}
		cleaned.WriteRune(character)
	}
	return cleaned.String()
}
