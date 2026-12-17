package shared

import (
	"strings"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ThinkingLevel is how much a model may think for one task: off, low, medium or high.
type ThinkingLevel string

// The four thinking levels of S09 step 4.
const (
	ThinkingLevelOff    ThinkingLevel = "off"
	ThinkingLevelLow    ThinkingLevel = "low"
	ThinkingLevelMedium ThinkingLevel = "medium"
	ThinkingLevelHigh   ThinkingLevel = "high"
)

// The tasks of the S09 step 4 table. Every caller names one of these; no prompt, profile, role or model changes the level.
const (
	ThinkingTaskPlanDesign       = "plan_design"
	ThinkingTaskReviewDesign     = "review_design"
	ThinkingTaskSmallFunction    = "small_function"
	ThinkingTaskResearchQuestion = "research_question"
	ThinkingTaskForm             = "form"
	ThinkingTaskChatAgent        = "chat_agent"
)

// thinkingLevelTable is the fixed table of S09 step 4: row order is the task, column order is the number 1 to 5.
// It is a function so no caller can change the table.
func thinkingLevelTable() map[string][5]ThinkingLevel {
	return map[string][5]ThinkingLevel{
		ThinkingTaskPlanDesign:       {ThinkingLevelOff, ThinkingLevelLow, ThinkingLevelMedium, ThinkingLevelHigh, ThinkingLevelHigh},
		ThinkingTaskReviewDesign:     {ThinkingLevelOff, ThinkingLevelLow, ThinkingLevelLow, ThinkingLevelMedium, ThinkingLevelHigh},
		ThinkingTaskSmallFunction:    {ThinkingLevelOff, ThinkingLevelLow, ThinkingLevelLow, ThinkingLevelMedium, ThinkingLevelHigh},
		ThinkingTaskResearchQuestion: {ThinkingLevelOff, ThinkingLevelOff, ThinkingLevelLow, ThinkingLevelLow, ThinkingLevelMedium},
		ThinkingTaskForm:             {ThinkingLevelOff, ThinkingLevelOff, ThinkingLevelOff, ThinkingLevelOff, ThinkingLevelOff},
		ThinkingTaskChatAgent:        {ThinkingLevelLow, ThinkingLevelLow, ThinkingLevelMedium, ThinkingLevelMedium, ThinkingLevelMedium},
	}
}

// ThinkingLevelFor returns the fixed thinking level for a task and a difficulty number from 1 to 5.
// A number below 1 counts as 1, above 5 as 5, and an unknown task is a form task (always off).
func ThinkingLevelFor(task string, number int) ThinkingLevel {
	if number < 1 {
		number = 1
	}
	if number > 5 {
		number = 5
	}
	levels, found := thinkingLevelTable()[task]
	if !found {
		return ThinkingLevelOff
	}
	return levels[number-1]
}

// ThinkingNumberForState returns the project's saved difficulty number, or 3 when no number was saved yet.
func ThinkingNumberForState(state *sharedmodels.ProjectState) int {
	if state == nil || state.Difficulty == nil || state.Difficulty.Number < 1 || state.Difficulty.Number > 5 {
		return 3
	}
	return state.Difficulty.Number
}

// ThinkingNumberForPhaseService reads the project's saved number, using 3 when the state cannot be read.
func ThinkingNumberForPhaseService(phaseService types.PhaseService) int {
	if phaseService == nil {
		return 3
	}
	state, err := phaseService.CurrentState()
	if err != nil {
		return 3
	}
	return ThinkingNumberForState(state)
}

// ThinkingLevelForPhaseService returns the fixed level for a task under the project's saved number.
func ThinkingLevelForPhaseService(phaseService types.PhaseService, task string) ThinkingLevel {
	return ThinkingLevelFor(task, ThinkingNumberForPhaseService(phaseService))
}

// ThinkingLevelForRequest returns the level for a task under the project's saved number, or the default 3 without state.
func ThinkingLevelForRequest(phaseService types.PhaseService, task string) string {
	return string(ThinkingLevelForPhaseService(phaseService, task))
}

// NormalizeThinkingLevel returns one of the four levels, or "" when the text is not a level.
func NormalizeThinkingLevel(level string) ThinkingLevel {
	switch ThinkingLevel(strings.ToLower(strings.TrimSpace(level))) {
	case ThinkingLevelOff:
		return ThinkingLevelOff
	case ThinkingLevelLow:
		return ThinkingLevelLow
	case ThinkingLevelMedium:
		return ThinkingLevelMedium
	case ThinkingLevelHigh:
		return ThinkingLevelHigh
	}
	return ""
}

// ChatEffortForNumber turns the number into the chat reasoning effort: off is "" for the chat request.
func ChatEffortForNumber(number int) string {
	level := ThinkingLevelFor(ThinkingTaskChatAgent, number)
	if level == ThinkingLevelOff {
		return ""
	}
	return string(level)
}

// FrameworkForTaskCard returns the fixed framework for prompts: the contract's target, else the fallback.
func FrameworkForTaskCard(intent *intakemodels.IntentContract, fallback string) string {
	if intent != nil && intent.Target != nil && strings.TrimSpace(intent.Target.Framework) != "" {
		return strings.ToLower(strings.TrimSpace(intent.Target.Framework))
	}
	if strings.TrimSpace(fallback) != "" {
		return strings.ToLower(strings.TrimSpace(fallback))
	}
	return intakemodels.FrameworkTypeScript
}
