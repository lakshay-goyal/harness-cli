package agent

import (
	"context"
	"encoding/json"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// MaxToolResultLength bounds what one tool result adds to the conversation. Longer results are cut and say so;
// the agent reads the rest of a file with read_project_file (offset and limit).
const MaxToolResultLength = 12000

// ToolResultCutNotice ends a result that was cut.
const ToolResultCutNotice = "\n… (cut; read the rest with read_project_file using offset and limit, or narrow grep_project / list_project_files)"

// agentTool is one tool: what the model sees and the code that runs it.
type agentTool struct {
	definition types.ToolDefinition
	handler    types.ToolHandler
}

// stageToolNames lists the tools that start or finish a stage after the contract was signed.
func stageToolNames() []string {
	return []string{"run_research", "decide_gaps", "run_design", "repair_spec", "run_build", "run_verify", "run_simulation", "collect_acceptance"}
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
		toolbox.newTool("repair_spec", repairSpecDescription, repairSpecSchema, toolbox.repairSpec),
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
		return errorToolResult(err)
	}
	return types.ToolResult{Text: encodeToolOutput(output)}
}

// checkAndRunTool checks the framework and runs the tool. A failed check ends the call like a failed tool does, because
// signing again may have stopped in the middle with intake still open.
func (toolbox *Toolbox) checkAndRunTool(ctx context.Context, tool agentTool, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	if err := toolbox.checkFrameworkBeforeStage(ctx, tool.definition.Function.Name, prompter); err != nil {
		return nil, err
	}
	return tool.handler(ctx, arguments, prompter)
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

// errorToolResult turns an error into a result the model can read.
func errorToolResult(err error) types.ToolResult {
	return types.ToolResult{Text: "error: " + err.Error(), IsError: true}
}

// encodeToolOutput turns a tool's output into text: strings as they are, anything else as indented JSON, cut
// to maxToolResultLength.
func encodeToolOutput(output any) string {
	text, isText := output.(string)
	if !isText {
		encoded, err := json.MarshalIndent(output, "", "  ")
		if err != nil {
			return "error: the tool's result could not be encoded: " + err.Error()
		}
		text = string(encoded)
	}
	if len(text) <= MaxToolResultLength {
		return text
	}
	return text[:MaxToolResultLength] + ToolResultCutNotice
}

// decodeToolArguments reads the model's JSON arguments into target.
func decodeToolArguments(toolName string, arguments json.RawMessage, target any) error {
	if err := json.Unmarshal(arguments, target); err != nil {
		return agenterrors.NewErrInvalidToolArguments(toolName, err)
	}
	return nil
}
