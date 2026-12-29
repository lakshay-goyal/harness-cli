package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// MaxToolResultLength bounds what one tool result, or one error, adds to the conversation. Longer texts are cut and
// say so; the agent reads the rest of a file with read_project_file (offset and limit).
const MaxToolResultLength = 12000

// The notices that end a stage result that was cut: with the file that holds all of it, or without one.
const (
	stageCutNoticeFormat    = "\n… (cut; the full result is in %s; read it with read_project_file using offset and limit)"
	stageCutNoticeNoFile    = "\n… (cut; the rest is not saved in a file)"
	toolErrorCutNotice      = "\n… (cut; the error was longer)"
	toolOutputEncodingError = "error: the tool's result could not be encoded: "
)

// ToolResultCutNotice ends the result of a file tool, or of a tool that only talks, that was cut.
const ToolResultCutNotice = "\n… (cut; read the rest with read_project_file using offset and limit, or narrow grep_project / list_project_files)"

// ToolFailureDetailsStart is the line between the error of a failed tool and the short result the tool still has. The
// text before it holds no report path and no run id, so two failures with the same cause have the same text there.
const ToolFailureDetailsStart = "--- what the failed step returned ---"

// agentTool is one tool: what the model sees and the code that runs it.
type agentTool struct {
	definition types.ToolDefinition
	handler    types.ToolHandler
}

// stageOutput is what a stage tool hands to Run: what the model reads, and what Run must know about it.
type stageOutput struct {
	shown          any
	fullResultFile string // the project file with the whole result; "" when no file has it
	blockedBy      error  // the error of a stage that ended blocked and is still a normal result for the model
}

// stageToolNames lists the tools that start or finish a stage after the contract was signed.
func stageToolNames() []string {
	return []string{"run_research", "decide_gaps", "run_design", repairSpecToolName, "run_build", "run_verify", "run_simulation", "collect_acceptance"}
}

// Toolbox holds every tool of the agent, in the order the model sees them.
type Toolbox struct {
	dependencies types.ToolboxDependencies
	settings     types.ToolboxSettings
	tools        []agentTool
}

// NewToolbox builds the tools. The list below is the whole surface the agent can act through.
func NewToolbox(dependencies types.ToolboxDependencies, settings types.ToolboxSettings) *Toolbox {
	toolbox := &Toolbox{dependencies: dependencies, settings: settings}
	toolbox.tools = []agentTool{
		toolbox.newTool("project_status", projectStatusDescription, noArgumentsSchema, toolbox.projectStatus),
		toolbox.newTool("start_project", startProjectDescription, startProjectSchema, toolbox.startProject),
		toolbox.newTool("show_intent", showIntentDescription, noArgumentsSchema, toolbox.showIntent),
		toolbox.newTool("sign_intent", signIntentDescription, noArgumentsSchema, toolbox.signIntent),
		toolbox.newTool("run_research", runResearchDescription, runResearchSchema, toolbox.RunResearch),
		toolbox.newTool("decide_gaps", decideGapsDescription, noArgumentsSchema, toolbox.decideGaps),
		toolbox.newTool("run_design", runDesignDescription, runDesignSchema, toolbox.runDesign),
		toolbox.newTool("show_spec", showSpecDescription, noArgumentsSchema, toolbox.showSpec),
		toolbox.newTool("lint_spec", lintSpecDescription, noArgumentsSchema, toolbox.lintSpec),
		toolbox.newTool(repairSpecToolName, repairSpecDescription, repairSpecSchema, toolbox.repairSpec),
		toolbox.newTool("show_diagram", showDiagramDescription, noArgumentsSchema, toolbox.showDiagram),
		toolbox.newTool("run_build", runBuildDescription, noArgumentsSchema, toolbox.runBuild),
		toolbox.newTool("check_secrets", checkSecretsDescription, noArgumentsSchema, toolbox.checkSecrets),
		toolbox.newTool("run_verify", runVerifyDescription, noArgumentsSchema, toolbox.runVerify),
		toolbox.newTool("run_simulation", runSimulationDescription, runSimulationSchema, toolbox.runSimulation),
		toolbox.newTool("collect_acceptance", collectAcceptanceDescription, collectAcceptanceSchema, toolbox.collectAcceptance),
		toolbox.newTool("render_report", renderReportDescription, noArgumentsSchema, toolbox.renderReport),
		toolbox.newTool("list_project_files", listProjectFilesDescription, listProjectFilesSchema, toolbox.ListProjectFiles),
		toolbox.newTool("grep_project", grepProjectDescription, grepProjectSchema, toolbox.GrepProject),
		toolbox.newTool("read_project_file", readProjectFileDescription, readProjectFileSchema, toolbox.ReadProjectFile),
		toolbox.newTool("ask_user", askUserDescription, askUserSchema, toolbox.askUser),
		toolbox.newTool("remember", rememberDescription, rememberSchema, toolbox.remember),
		toolbox.newTool("forget_memory", forgetMemoryDescription, forgetMemorySchema, toolbox.forgetMemory),
	}
	return toolbox
}

// newTool pairs a definition with its handler.
func (toolbox *Toolbox) newTool(name string, description string, schema string, handler types.ToolHandler) agentTool {
	return agentTool{definition: openrouteradapters.NewToolDefinition(name, description, json.RawMessage(schema)), handler: handler}
}

// Names lists the tool names in order.
func (toolbox *Toolbox) Names() []string {
	names := []string{}
	for _, tool := range toolbox.tools {
		names = append(names, tool.definition.Function.Name)
	}
	return names
}

// Definitions lists what the model sees of every tool.
func (toolbox *Toolbox) Definitions() []types.ToolDefinition {
	definitions := []types.ToolDefinition{}
	for _, tool := range toolbox.tools {
		definitions = append(definitions, tool.definition)
	}
	return definitions
}

// Run runs one tool call and turns its outcome into text for the model. A failing tool is not a failed turn: the
// model reads the error and decides what to do next.
func (toolbox *Toolbox) Run(ctx context.Context, call types.ToolCall, prompter types.Prompter) types.ToolResult {
	tool, found := toolbox.findTool(call.Name)
	if !found {
		return errorToolResult(agenterrors.NewErrUnknownAgentTool(call.Name))
	}
	arguments := json.RawMessage(call.Arguments)
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	output, err := toolbox.checkAndRunTool(ctx, tool, arguments, prompter)
	if toolbox.dependencies.PhaseRuns != nil {
		toolbox.dependencies.PhaseRuns.EndRun(ctx, err)
	}
	if err != nil {
		toolbox.dependencies.Logger.Warn("agent tool failed", "tool", call.Name, "error", err)
		return failedToolResult(err, output)
	}
	return finishedToolResult(output)
}

// checkAndRunTool checks the argument names and the framework, then runs the tool. A failed check ends the call like a
// failed tool does, because signing again may have stopped in the middle with intake still open.
func (toolbox *Toolbox) checkAndRunTool(ctx context.Context, tool agentTool, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	if err := guardArgumentNames(tool.definition, arguments); err != nil {
		return nil, err
	}
	if err := toolbox.checkFrameworkBeforeStage(ctx, tool.definition.Function.Name, prompter); err != nil {
		return nil, err
	}
	return tool.handler(ctx, arguments, prompter)
}

// guardArgumentNames refuses arguments the tool does not have, because a dropped argument runs another call than the
// model meant: a misspelled limit reads the whole file, and a stage runs all of its paid work. An unknown name without a
// value (null, false or empty) changes nothing and is let through. Broken JSON is reported by the tool itself.
func guardArgumentNames(definition types.ToolDefinition, arguments json.RawMessage) error {
	var givenArguments map[string]any
	if err := json.Unmarshal(arguments, &givenArguments); err != nil {
		return nil //nolint:nilerr // the tool decodes the arguments again and reports the broken JSON
	}
	validNames, err := argumentNames(definition.Function.Parameters)
	if err != nil {
		return agenterrors.NewErrInvalidToolArguments(definition.Function.Name, err)
	}
	unknownNames := []string{}
	for name, value := range givenArguments {
		if !isKnownArgument(validNames, name) && !isEmptyArgument(value) {
			unknownNames = append(unknownNames, name)
		}
	}
	if len(unknownNames) == 0 {
		return nil
	}
	sort.Strings(unknownNames)
	return agenterrors.NewErrUnknownToolArgument(definition.Function.Name, unknownNames, validNames)
}

// argumentNames lists the argument names of a tool's own JSON Schema, sorted.
func argumentNames(parameters json.RawMessage) ([]string, error) {
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(parameters, &schema); err != nil {
		return nil, err
	}
	names := []string{}
	for name := range schema.Properties {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// isKnownArgument reports whether the tool reads this name. Upper and lower case do not matter, as in Go's decoder.
func isKnownArgument(validNames []string, name string) bool {
	for _, validName := range validNames {
		if strings.EqualFold(validName, name) {
			return true
		}
	}
	return false
}

// isEmptyArgument reports whether an argument says nothing: null, false, or an empty text, list or object.
func isEmptyArgument(value any) bool {
	switch typedValue := value.(type) {
	case nil:
		return true
	case bool:
		return !typedValue
	case string:
		return typedValue == ""
	case []any:
		return len(typedValue) == 0
	case map[string]any:
		return len(typedValue) == 0
	}
	return false
}

// checkFrameworkBeforeStage asks the person before a stage works for another framework than the one config.json names
// now. Tools that only read or talk are not checked.
func (toolbox *Toolbox) checkFrameworkBeforeStage(ctx context.Context, toolName string, prompter types.Prompter) error {
	if !shared.IsOneOf(toolName, stageToolNames()) {
		return nil
	}
	return toolbox.checkFramework(ctx, prompter)
}

// checkFramework asks the person when config.json names another framework than the signed contract.
func (toolbox *Toolbox) checkFramework(ctx context.Context, prompter types.Prompter) error {
	return intake.CheckFramework(ctx, toolbox.dependencies.FrameworkChangeService, prompter)
}

// findTool returns the tool with this name.
func (toolbox *Toolbox) findTool(name string) (agentTool, bool) {
	for _, tool := range toolbox.tools {
		if tool.definition.Function.Name == name {
			return tool, true
		}
	}
	return agentTool{}, false
}

// finishedToolResult turns the output of a tool that worked into a result the model can read.
func finishedToolResult(output any) types.ToolResult {
	shown, cutNotice := shownOutputAndCutNotice(output)
	result := types.ToolResult{Text: cutText(encodeToolOutput(shown), MaxToolResultLength, cutNotice)}
	stage, isStage := output.(stageOutput)
	if isStage && stage.blockedBy != nil {
		result.ExitCode = sharederrors.ExitCodeBlocked
		result.ErrorCode = errorCodeOf(stage.blockedBy)
	}
	return result
}

// failedToolResult turns the error of a tool into a result the model can read, followed by the short result the stage
// still has. A tool without one returns a plain nil output.
func failedToolResult(err error, output any) types.ToolResult {
	result := errorToolResult(err)
	if output == nil {
		return result
	}
	shown, cutNotice := shownOutputAndCutNotice(output)
	text := "error: " + err.Error() + "\n" + ToolFailureDetailsStart + "\n" + encodeToolOutput(shown)
	result.Text = cutText(text, MaxToolResultLength, cutNotice)
	return result
}

// errorToolResult turns an error without any output into a result the model can read.
func errorToolResult(err error) types.ToolResult {
	return types.ToolResult{
		Text:        cutText("error: "+err.Error(), MaxToolResultLength, toolErrorCutNotice),
		IsError:     true,
		ExitCode:    sharederrors.ExitCodeFor(err),
		ErrorCode:   errorCodeOf(err),
		NeedsAnswer: sharederrors.IsMissingAnswer(err),
	}
}

// errorCodeOf returns the short machine-readable code of an error, or "" when it has none.
func errorCodeOf(err error) string {
	var errorCoder types.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return ""
}

// shownOutputAndCutNotice returns what the model reads of an output, and the notice that ends it when it is too long.
func shownOutputAndCutNotice(output any) (any, string) {
	stage, isStage := output.(stageOutput)
	if !isStage {
		return output, ToolResultCutNotice
	}
	if stage.fullResultFile == "" {
		return stage.shown, stageCutNoticeNoFile
	}
	return stage.shown, fmt.Sprintf(stageCutNoticeFormat, stage.fullResultFile)
}

// encodeToolOutput turns a tool's output into text: strings as they are, anything else as indented JSON.
func encodeToolOutput(output any) string {
	text, isText := output.(string)
	if isText {
		return text
	}
	encoded, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return toolOutputEncodingError + err.Error()
	}
	return string(encoded)
}

// onlyOnSuccess drops the output of a failed call. Services return an empty struct or a nil pointer next to an error,
// and neither is a result the model should read.
func onlyOnSuccess(output any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return output, nil
}

// decodeToolArguments reads the model's JSON arguments into target.
func decodeToolArguments(toolName string, arguments json.RawMessage, target any) error {
	if err := json.Unmarshal(arguments, target); err != nil {
		return agenterrors.NewErrInvalidToolArguments(toolName, err)
	}
	return nil
}
