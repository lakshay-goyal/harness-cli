package shared

import (
	"encoding/json"
	"fmt"
	"strings"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// TaskCardRequirement is one requirement line of a task card, for example R1 "every hour".
type TaskCardRequirement struct {
	ID   string
	Text string
}

// TaskCardInput is everything shared.BuildTaskCard writes at the top of one model prompt.
type TaskCardInput struct {
	Task              string
	Framework         string
	Request           string   // R1: the user's whole request, word for word
	Answers           []string // R2, R3, …: each answer as given
	Requirements      []TaskCardRequirement
	NotPartOfThisTask string
	Open              string
	Return            string
}

// EscapePromptText escapes one quote so it stays data inside the task card: quotes, backslashes, control
// characters and angle brackets become JSON escapes, so text can never close a data block or add an instruction.
func EscapePromptText(text string) string {
	encoded, err := json.Marshal(text)
	if err != nil {
		return ""
	}
	inner := string(encoded)
	if len(inner) >= 2 {
		inner = inner[1 : len(inner)-1]
	}
	return inner
}

// BuildTaskCard builds the one task card every model prompt starts with: TASK, FRAMEWORK, THE USER ASKED FOR,
// NOT PART OF THIS TASK, OPEN, RETURN, and the task repeated on one line at the end.
func BuildTaskCard(input TaskCardInput) string {
	task := strings.TrimSpace(input.Task)
	framework := strings.TrimSpace(input.Framework)
	if framework == "" {
		framework = intakemodels.FrameworkTypeScript
	}
	requirements := input.Requirements
	if len(requirements) == 0 {
		requirements = taskCardRequirements(input.Request, input.Answers)
	}
	escapedTask := EscapePromptText(task)
	lines := []string{
		"TASK: " + escapedTask,
		"FRAMEWORK: " + EscapePromptText(framework) + ". Do not propose another one.",
		"THE USER ASKED FOR:",
	}
	for _, requirement := range requirements {
		if strings.TrimSpace(requirement.ID) == "" {
			continue
		}
		lines = append(lines, "  "+EscapePromptText(strings.TrimSpace(requirement.ID))+" \""+EscapePromptText(requirement.Text)+"\"")
	}
	lines = append(lines,
		"NOT PART OF THIS TASK: "+EscapePromptText(strings.TrimSpace(input.NotPartOfThisTask)),
		"OPEN: "+EscapePromptText(strings.TrimSpace(input.Open)),
		"RETURN: "+EscapePromptText(strings.TrimSpace(input.Return)),
		"TASK: "+escapedTask,
	)
	return strings.Join(lines, "\n") + "\n"
}

// taskCardRequirements makes R1 the whole request and each answer one more R (until slice 24 brings exact quotes).
func taskCardRequirements(request string, answers []string) []TaskCardRequirement {
	requirements := []TaskCardRequirement{{ID: "R1", Text: request}}
	for _, answer := range answers {
		if strings.TrimSpace(answer) == "" {
			continue
		}
		requirements = append(requirements, TaskCardRequirement{ID: fmt.Sprintf("R%d", len(requirements)+1), Text: answer})
	}
	return requirements
}

// RequestRequirementsForIntent lists the request's requirements as R1, R2, ... from the signed success criteria
// (the user's own asks when present), or the goal and answers when there are no criteria yet.
func RequestRequirementsForIntent(intent *intakemodels.IntentContract) []TaskCardRequirement {
	if intent == nil {
		return []TaskCardRequirement{}
	}
	requirements := []TaskCardRequirement{}
	if len(intent.SuccessCriteria) > 0 {
		for index, criterion := range intent.SuccessCriteria {
			text := strings.TrimSpace(criterion.Text)
			if text == "" {
				text = strings.TrimSpace(criterion.Evidence)
			}
			requirements = append(requirements, TaskCardRequirement{ID: fmt.Sprintf("R%d", index+1), Text: text})
		}
		return requirements
	}
	if strings.TrimSpace(intent.Goal) != "" {
		requirements = append(requirements, TaskCardRequirement{ID: "R1", Text: intent.Goal})
	}
	for _, assumption := range intent.Assumptions {
		if strings.TrimSpace(assumption.Value) == "" {
			continue
		}
		requirements = append(requirements, TaskCardRequirement{ID: fmt.Sprintf("R%d", len(requirements)+1), Text: assumption.Value})
	}
	return requirements
}

// BuildTaskCardForIntent builds a card from a signed or drafted intent: R1 is its goal, every answer in it is another R.
func BuildTaskCardForIntent(task string, framework string, intent *intakemodels.IntentContract, notPart string, open string, returnText string) string {
	input := TaskCardInput{
		Task:              task,
		Framework:         framework,
		NotPartOfThisTask: notPart,
		Open:              open,
		Return:            returnText,
	}
	if intent != nil {
		input.Request = intent.Goal
		for _, assumption := range intent.Assumptions {
			if strings.TrimSpace(assumption.Value) != "" {
				input.Answers = append(input.Answers, assumption.Value)
			}
		}
	}
	return BuildTaskCard(input)
}

// PrependTaskCard puts a task card before one prompt with exactly one blank line between them. The task line
// stays the first and last line of the whole prompt (S07 step 7).
func PrependTaskCard(card string, prompt string) string {
	if strings.TrimSpace(card) == "" {
		return prompt
	}
	if strings.TrimSpace(prompt) == "" {
		return card
	}
	taskLine := strings.SplitN(strings.TrimSpace(card), "\n", 2)[0]
	body := strings.TrimRight(strings.TrimLeft(prompt, "\n"), "\n")
	combined := strings.TrimRight(card, "\n") + "\n\n" + body
	if !strings.HasSuffix(combined, "\n"+taskLine) {
		combined += "\n\n" + taskLine
	}
	return combined + "\n"
}

// JudgeCallPrompt builds the task card and the fixed thinking level of one judge call from an optional intent
// context. When no signed intent is readable, the fallback request is shown as R1.
func JudgeCallPrompt(context types.JudgePromptContext, thinkingTask string, cardTask string, fallbackRequest string,
	notPart string, open string, returnText string) (string, string) {
	var intent *intakemodels.IntentContract
	if context.IntentService != nil {
		intent, _ = context.IntentService.GetIntent()
	}
	framework := FrameworkForTaskCard(intent, "")
	var card string
	if intent != nil {
		card = BuildTaskCardForIntent(cardTask, framework, intent, notPart, open, returnText)
	} else {
		card = BuildTaskCard(TaskCardInput{
			Task: cardTask, Framework: framework, Request: fallbackRequest,
			NotPartOfThisTask: notPart, Open: open, Return: returnText,
		})
	}
	return card, ThinkingLevelForRequest(context.PhaseService, thinkingTask)
}
