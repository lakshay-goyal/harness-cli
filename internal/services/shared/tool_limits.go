package shared

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// The tasks of the S10 step 2 table. Request builders name the task their run does.
const (
	TaskQuestions                   = "questions"
	TaskDesign                      = "design"
	TaskBlockSettings               = "block_settings"
	TaskResearchWithOfficialLink    = "research_with_official_link"
	TaskResearchWithoutOfficialLink = "research_without_official_link"
	TaskBuilderNewStep              = "builder_new_step"
	TaskBuilderRepair               = "builder_repair"
	TaskReviewerFactCheck           = "reviewer_fact_check"
	TaskGapAnalysis                 = "gap_analysis"
	TaskHelper                      = "helper"
	CodeDefaultResearchRounds       = 5
	CodeDefaultResearchToolCalls    = 3
	CodeDefaultResearchWebCalls     = 3
	CodeDefaultInterviewerRounds    = 2
	CodeDefaultArchitectRounds      = 3
	CodeDefaultReviewerRounds       = 2
	CodeDefaultBuilderNewRounds     = 3
	CodeDefaultBuilderRepairRounds  = 6
	CodeDefaultBuilderRepairCalls   = 4
	CodeDefaultBuilderNewCalls      = 0
	deepResearchWord                = "deep"
	researchWord                    = "research"
)

// ProfileLimits are the three limits one embedded profile holds: rounds (max_turns), tool calls and web calls.
type ProfileLimits struct {
	MaxTurns     int
	MaxToolCalls int
	MaxWebCalls  int
}

// TaskLimits are the effective limits of one run: rounds, total tool calls and web calls.
type TaskLimits struct {
	MaxRounds    int
	MaxToolCalls int
	MaxWebCalls  int
}

// DefaultProfileLimits returns the code defaults of one of the seven profiles. They equal the embedded profiles.
func DefaultProfileLimits(profileName string) ProfileLimits {
	switch profileName {
	case sharedmodels.ProfileInterviewer:
		return ProfileLimits{MaxTurns: CodeDefaultInterviewerRounds, MaxToolCalls: 0, MaxWebCalls: 0}
	case sharedmodels.ProfileResearcher:
		return ProfileLimits{MaxTurns: CodeDefaultResearchRounds, MaxToolCalls: CodeDefaultResearchToolCalls, MaxWebCalls: CodeDefaultResearchWebCalls}
	case sharedmodels.ProfileArchitect:
		return ProfileLimits{MaxTurns: CodeDefaultArchitectRounds, MaxToolCalls: 0, MaxWebCalls: 0}
	case sharedmodels.ProfileSpecReviewer:
		return ProfileLimits{MaxTurns: CodeDefaultReviewerRounds, MaxToolCalls: 0, MaxWebCalls: 0}
	case sharedmodels.ProfileBuilder:
		return ProfileLimits{MaxTurns: CodeDefaultBuilderRepairRounds, MaxToolCalls: CodeDefaultBuilderRepairCalls, MaxWebCalls: 0}
	case sharedmodels.ProfileVerifier:
		return ProfileLimits{MaxTurns: 30, MaxToolCalls: 0, MaxWebCalls: 0}
	case sharedmodels.ProfileJudge:
		return ProfileLimits{MaxTurns: 20, MaxToolCalls: 0, MaxWebCalls: 0}
	}
	return ProfileLimits{}
}

// DefaultTaskLimits returns the S10 step 6 limits of one task before a profile lowers them.
func DefaultTaskLimits(task string) TaskLimits {
	switch task {
	case TaskQuestions:
		return TaskLimits{MaxRounds: CodeDefaultInterviewerRounds, MaxToolCalls: 0, MaxWebCalls: 0}
	case TaskDesign, TaskBlockSettings:
		return TaskLimits{MaxRounds: CodeDefaultArchitectRounds, MaxToolCalls: 0, MaxWebCalls: 0}
	case TaskResearchWithOfficialLink, TaskResearchWithoutOfficialLink:
		return TaskLimits{MaxRounds: CodeDefaultResearchRounds, MaxToolCalls: CodeDefaultResearchToolCalls, MaxWebCalls: CodeDefaultResearchWebCalls}
	case TaskBuilderNewStep:
		return TaskLimits{MaxRounds: CodeDefaultBuilderNewRounds, MaxToolCalls: CodeDefaultBuilderNewCalls, MaxWebCalls: 0}
	case TaskBuilderRepair:
		return TaskLimits{MaxRounds: CodeDefaultBuilderRepairRounds, MaxToolCalls: CodeDefaultBuilderRepairCalls, MaxWebCalls: 0}
	case TaskReviewerFactCheck:
		return TaskLimits{MaxRounds: CodeDefaultReviewerRounds, MaxToolCalls: 0, MaxWebCalls: 0}
	case TaskGapAnalysis:
		return TaskLimits{MaxRounds: CodeDefaultResearchRounds, MaxToolCalls: 0, MaxWebCalls: 0}
	}
	return TaskLimits{MaxRounds: CodeDefaultArchitectRounds, MaxToolCalls: 0, MaxWebCalls: 0}
}

// EffectiveTaskLimits is the task's default raised by explicit deep research and then lowered by the profile.
// An explicit 0 in the profile file lowers a limit; a missing field keeps the default.
func EffectiveTaskLimits(task string, profile sharedmodels.AgentProfile, deepResearch bool) TaskLimits {
	limits := DefaultTaskLimits(task)
	if deepResearch && isResearchTask(task) {
		limits.MaxWebCalls = toolBudgetDeepPerQuestion
		limits.MaxToolCalls = toolBudgetDeepPerQuestion
	}
	if profile.MaxTurns > 0 && profile.MaxTurns < limits.MaxRounds {
		limits.MaxRounds = profile.MaxTurns
	}
	defaults := DefaultProfileLimits(profile.Name)
	if isProfileLimitLowered(profile, profile.MaxToolCalls, profile.MaxToolCallsSet, defaults.MaxToolCalls) && profile.MaxToolCalls < limits.MaxToolCalls {
		limits.MaxToolCalls = profile.MaxToolCalls
	}
	if isResearchTask(task) && isProfileLimitLowered(profile, profile.MaxWebCalls, profile.MaxWebCallsSet, defaults.MaxWebCalls) && profile.MaxWebCalls < limits.MaxWebCalls {
		limits.MaxWebCalls = profile.MaxWebCalls
	}
	return limits
}

// isProfileLimitLowered reports whether a profile limit is an explicit lowering: a named field in an override
// file, or a nonzero value below the profile's code default.
func isProfileLimitLowered(profile sharedmodels.AgentProfile, value int, present bool, defaultValue int) bool {
	if value < 0 {
		return false
	}
	if profile.Source == sharedmodels.ProfileSourceOverride && present {
		return true
	}
	if present && value < defaultValue {
		return true
	}
	return !present && value != 0 && value < defaultValue
}

// isResearchTask reports whether the task searches and reads web pages.
func isResearchTask(task string) bool {
	return task == TaskResearchWithOfficialLink || task == TaskResearchWithoutOfficialLink
}

// ToolsForTask returns the S10 step 2 tool list of one task, filtered by what the profile allows.
func ToolsForTask(task string, profileTools []string) []string {
	return filterProfileTools(neededToolsForTask(task), profileTools)
}

// filterProfileTools keeps the needed tools the profile allows, in the same order.
func filterProfileTools(needed []string, profileTools []string) []string {
	tools := []string{}
	for _, toolName := range needed {
		if listContainsText(profileTools, toolName) {
			tools = append(tools, toolName)
		}
	}
	return tools
}

// ToolsForTaskForFramework is ToolsForTask for a named framework. S10's table is the same for all six frameworks.
func ToolsForTaskForFramework(framework string, task string, profileTools []string) []string {
	return ToolsForTaskForMode(framework, task, profileTools, true, true)
}

// ToolsForTaskForMode returns the task's tools with the S10 step 4 fallback: when the SDK cannot run Forge's own
// custom tools, the research tasks keep WebFetch and WebSearch; without a search_web provider they keep read_page
// and search with WebSearch. Research with an official link always has a page reader and a search tool, so the
// official link is where it starts, not the only place it may look.
func ToolsForTaskForMode(framework string, task string, profileTools []string, customToolsAvailable bool, searchProviderAvailable bool) []string {
	needed := neededToolsForMode(task, customToolsAvailable, searchProviderAvailable)
	return filterProfileTools(needed, profileTools)
}

// neededToolsForMode returns the task's tools with the SDK web fallback rules applied.
func neededToolsForMode(task string, customToolsAvailable bool, searchProviderAvailable bool) []string {
	if !isResearchTask(task) {
		return neededToolsForTask(task)
	}
	if !customToolsAvailable {
		if task == TaskResearchWithOfficialLink {
			return []string{ToolBudgetWebFetchTool, ToolBudgetWebSearchTool}
		}
		return []string{ToolBudgetWebSearchTool, ToolBudgetWebFetchTool}
	}
	if searchProviderAvailable {
		return neededToolsForTask(task)
	}
	if task == TaskResearchWithOfficialLink {
		return []string{ToolBudgetProductReadTool, ToolBudgetWebSearchTool}
	}
	return []string{ToolBudgetWebSearchTool, ToolBudgetProductReadTool}
}

// researchOfficialStartLine is the tool line of a question with official links. An official link is where the
// researcher starts, never the only place it may look: it may follow a deeper link the page lists or search.
const researchOfficialStartLine = "Start with the official links: use %s to read the best one, then read a deeper link " +
	"it lists (Related headings) or use %s to find a better page."

// ResearchToolInstruction returns the tool line that matches the selected research tools, so prompts never
// name a tool the model was not given.
func ResearchToolInstruction(hasOfficialLink bool, customToolsAvailable bool, searchProviderAvailable bool) string {
	if !customToolsAvailable {
		if hasOfficialLink {
			return fmt.Sprintf(researchOfficialStartLine, ToolBudgetWebFetchTool, ToolBudgetWebSearchTool)
		}
		return "Use WebSearch to find sources and WebFetch to read them."
	}
	if hasOfficialLink && !searchProviderAvailable {
		return fmt.Sprintf(researchOfficialStartLine, ToolBudgetProductReadTool, ToolBudgetWebSearchTool)
	}
	if hasOfficialLink {
		return fmt.Sprintf(researchOfficialStartLine, ToolBudgetProductReadTool, ToolBudgetProductSearchTool)
	}
	if !searchProviderAvailable {
		return "Use WebSearch to find sources and read_page to read them."
	}
	return "Use search_web to find sources and read_page to read them."
}

// ResearchToolMode names which research tool mode a run used, so a fallback is recorded.
func ResearchToolMode(customToolsAvailable bool) string {
	if customToolsAvailable {
		return "custom_tools"
	}
	return "sdk_web_fallback"
}

// neededToolsForTask lists the tools the S10 step 2 table names for a task, in table order.
func neededToolsForTask(task string) []string {
	switch task {
	case TaskResearchWithOfficialLink:
		return []string{ToolBudgetProductReadTool, ToolBudgetProductSearchTool}
	case TaskResearchWithoutOfficialLink:
		return []string{ToolBudgetProductSearchTool, ToolBudgetProductReadTool}
	case TaskBuilderRepair:
		return []string{"Read"}
	}
	return []string{}
}

// listContainsText reports whether values holds wanted.
func listContainsText(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// TaskBudgetOptions builds the budget of one task.
type TaskBudgetOptions struct {
	Task         string
	Role         string
	Question     string
	Profile      sharedmodels.AgentProfile
	DeepResearch bool
	SharedWeb    *WebCallLimiter
	InitialState ToolBudgetState
}

// NewTaskToolBudget makes one task's counter with the step 6 limits and step 3 per-tool defaults.
func NewTaskToolBudget(options TaskBudgetOptions) *ToolBudget {
	limits := EffectiveTaskLimits(options.Task, options.Profile, options.DeepResearch)
	if isResearchTask(options.Task) && options.SharedWeb != nil && options.SharedWeb.PerQuestion() > 0 && options.SharedWeb.PerQuestion() < limits.MaxWebCalls {
		limits.MaxWebCalls = options.SharedWeb.PerQuestion()
	}
	maxCallsByTool := map[string]int{}
	if isResearchTask(options.Task) {
		maxCallsByTool[ToolBudgetProductSearchTool] = toolBudgetDefaultSearchCalls
		readLimit := toolBudgetDefaultReadCalls
		if options.DeepResearch {
			readLimit = toolBudgetDeepPerQuestion
		}
		maxCallsByTool[ToolBudgetProductReadTool] = readLimit
	}
	if options.Task == TaskBuilderRepair {
		maxCallsByTool["Read"] = limits.MaxToolCalls
	}
	return NewToolBudget(ToolBudgetOptions{
		Role: options.Role, Question: options.Question, MaxCallsByTool: maxCallsByTool,
		MaxWebCalls: limits.MaxWebCalls, MaxRounds: limits.MaxRounds, MaxToolCalls: limits.MaxToolCalls,
		SharedWeb: options.SharedWeb, WebCallsZero: isResearchTask(options.Task) && limits.MaxWebCalls == 0,
		ToolCallsZero: limits.MaxToolCalls == 0 && taskHasToolDefaults(options.Task),
		InitialState:  options.InitialState,
	})
}

// taskHasToolDefaults reports whether a task normally allows tool calls, so an explicit 0 closes them.
func taskHasToolDefaults(task string) bool {
	return isResearchTask(task) || task == TaskBuilderRepair
}

// TaskPolicyOptions applies the task tool list, the rounds + 2 max_turns and the tool budget to a request.
type TaskPolicyOptions struct {
	Task               string
	Role               string
	Question           string
	Profile            sharedmodels.AgentProfile
	DeepResearch       bool
	SharedWeb          *WebCallLimiter
	InitialState       ToolBudgetState
	FallbackToSDKTools bool
	NoSearchProvider   bool
}

// ApplyTaskPolicy sets a request's tools and max_turns = rounds + 2, and attaches a fresh ToolBudget.
func ApplyTaskPolicy(request *types.AgentRunRequest, options TaskPolicyOptions) *ToolBudget {
	limits := EffectiveTaskLimits(options.Task, options.Profile, options.DeepResearch)
	request.AllowedTools = ToolsForTaskForMode("", options.Task, options.Profile.AllowedTools,
		!options.FallbackToSDKTools, !options.NoSearchProvider)
	request.MaxTurns = limits.MaxRounds + 2
	budget := NewTaskToolBudget(TaskBudgetOptions{
		Task: options.Task, Role: options.Role, Question: options.Question, Profile: options.Profile,
		DeepResearch: options.DeepResearch, SharedWeb: options.SharedWeb, InitialState: options.InitialState,
	})
	request.ToolBudget = budget
	return budget
}

// DeepResearchRequested reports whether text has the explicit two-word request "deep research".
func DeepResearchRequested(text string) bool {
	fields := strings.Fields(strings.ToLower(text))
	for index := range fields {
		fields[index] = strings.TrimFunc(fields[index], func(character rune) bool {
			return !unicode.IsLetter(character) && !unicode.IsDigit(character)
		})
	}
	for index := 0; index+1 < len(fields); index++ {
		if fields[index] == deepResearchWord && fields[index+1] == researchWord {
			return true
		}
	}
	return false
}

// ValidateProfileLimits refuses a profile limit that goes above the embedded default or below zero.
func ValidateProfileLimits(profile sharedmodels.AgentProfile) []string {
	problems := []string{}
	defaults := DefaultProfileLimits(profile.Name)
	if profile.MaxTurns <= 0 {
		problems = append(problems, fmt.Sprintf("max_turns must be > 0 (got %d)", profile.MaxTurns))
	} else if profile.MaxTurns > defaults.MaxTurns {
		problems = append(problems, limitAboveText("max_turns", profile.MaxTurns, defaults.MaxTurns))
	}
	problems = append(problems, checkOptionalLimit("max_tool_calls", profile.MaxToolCalls, defaults.MaxToolCalls)...)
	problems = append(problems, checkOptionalLimit("max_web_calls", profile.MaxWebCalls, defaults.MaxWebCalls)...)
	return problems
}

// checkOptionalLimit checks a zero-or-more limit that may not go above its default.
func checkOptionalLimit(fieldName string, value int, maximum int) []string {
	if value < 0 {
		return []string{fieldName + " must be 0 or more"}
	}
	if value > maximum {
		return []string{limitAboveText(fieldName, value, maximum)}
	}
	return nil
}

// limitAboveText writes the message for a limit the profile tried to raise.
func limitAboveText(fieldName string, value int, maximum int) string {
	return fmt.Sprintf("%s is above the default limit %d (got %d)", fieldName, maximum, value)
}
