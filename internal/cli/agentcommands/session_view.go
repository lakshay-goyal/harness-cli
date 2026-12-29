package agentcommands

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"harness_cli/internal/mappers/sharedmappers"
)

// View draws the live area under the scrollback: what is streaming now, the spinner, and the prompt box (or the
// open question, or the login box) with the footer. A question that is too high for the terminal gets the whole screen.
func (model *SessionModel) View() string {
	if model.Question != nil && model.Question.isPrintedAbove {
		return "\n" + model.inputView()
	}
	sections := []string{}
	live := model.liveView()
	if live != "" {
		sections = append(sections, live)
	}
	if model.Busy && model.Question == nil {
		sections = append(sections,
			renderSpinnerLine(model.styles, model.spinnerFrame, model.elapsedSinceTurnStart(), model.Usage.CompletionTokens),
			model.styles.dim.Render(model.statusLineText()))
	}
	sections = append(sections, model.inputView())
	return "\n" + strings.Join(sections, "\n\n")
}

// liveView draws the reasoning and the unfinished text streaming now, and the running tool with its last progress lines.
func (model *SessionModel) liveView() string {
	parts := []string{}
	if model.reasoning.Len() > 0 {
		parts = append(parts, model.liveReasoning())
	}
	if model.streamedText.Len() > 0 {
		parts = append(parts, renderAnswerPiece(model.styles, model.streamedText.String(), model.width, !model.answerHasBullet))
	}
	if model.runningTool != nil {
		parts = append(parts, model.liveTool())
	}
	return strings.Join(parts, "\n\n")
}

// liveReasoning shows the last lines of the reasoning while it streams.
func (model *SessionModel) liveReasoning() string {
	rendered := renderReasoning(model.styles, model.reasoning.String(), model.width)
	lines := strings.Split(rendered, "\n")
	if len(lines) <= maxLiveReasoningRows+1 {
		return rendered
	}
	hidden := len(lines) - maxLiveReasoningRows - 1
	kept := append([]string{lines[0], model.styles.faint.Render(fmt.Sprintf("  … %d earlier lines", hidden))}, lines[len(lines)-maxLiveReasoningRows:]...)
	return strings.Join(kept, "\n")
}

// liveTool shows the running tool with a blinking bullet and what its own agents are doing.
func (model *SessionModel) liveTool() string {
	bullet := model.styles.bulletActive
	if model.spinnerFrame%4 < 2 {
		bullet = model.styles.faint
	}
	lines := []string{renderToolCall(model.styles, *model.runningTool, bullet)}
	for index, event := range model.subEvents {
		prefix := continueIndent
		if index == 0 {
			prefix = resultIndent
		}
		lines = append(lines, prefix+model.styles.dim.Render(truncateText(event, safeWidth(model.width-len(continueIndent)))))
	}
	if len(model.subEvents) == 0 {
		lines = append(lines, resultIndent+model.styles.faint.Render("Running…"))
	}
	return strings.Join(lines, "\n")
}

// inputView draws the open question, the login box, or the prompt box between two rules, then the footer.
func (model *SessionModel) inputView() string {
	if model.Question != nil {
		return model.Question.view(model.styles, model.width, model.height-1)
	}
	rule := model.styles.rule.Render(strings.Repeat("─", safeWidth(model.width)))
	box := model.Input.View()
	if model.LoginInput != nil {
		box = model.LoginInput.View()
	}
	return rule + "\n" + box + "\n" + rule + "\n" + model.footerView()
}

// footerView draws the hint on the left and the model, effort and cost on the right.
func (model *SessionModel) footerView() string {
	left := "  ? /help for commands"
	if model.LoginInput != nil {
		left = "  enter to continue · esc to cancel · the key and model are saved in .forge/credentials.json"
	}
	if model.FooterNotice != "" {
		left = "  " + model.FooterNotice
	}
	costText := sharedmappers.CostText(model.sessionCostParts())
	right := fmt.Sprintf("%s · ● %s · %s  ", model.Session.Model, effortLabel(model.Session.ReasoningEffort), costText)
	gap := safeWidth(model.width) - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return model.styles.faint.Render(left)
	}
	return model.styles.faint.Render(left) + strings.Repeat(" ", gap) + model.styles.dim.Render(right)
}
