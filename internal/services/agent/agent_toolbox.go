package agent

import (
	"context"
	"encoding/json"
	"log/slog"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/monitor"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/services/verify"
)

// maxToolResultLength bounds what one tool result adds to the conversation. Longer results are cut and say so;
// the agent reads the rest of a file with read_project_file (offset and limit).
const maxToolResultLength = 12000

// toolResultCutNotice ends a result that was cut.
const toolResultCutNotice = "\n… (cut; read the rest with read_project_file using offset and limit, or narrow grep_project / list_project_files)"

// ToolboxDependencies are the phase services the agent's tools call. They are the same services the old
// one-command-per-phase CLI called, so the agent and the hidden commands share one implementation.
type ToolboxDependencies struct {
	ProjectService       shared.ProjectService
	PhaseService         shared.PhaseService
	IntentService        intake.IntentService
	IntakeService        intake.IntakeService
	ResearchFacetService research.ResearchFacetService
	ResearchRepository   researchrepositories.ResearchRepository
	QuoteVerifierService research.QuoteVerifierService
	GapService           research.GapService
	DesignService        design.DesignService
	SpecService          design.SpecService
	SpecLintService      design.SpecLintService
	SpecDiagramService   design.SpecDiagramService
	BuildService         build.BuildService
	SecretEnvFileService build.SecretEnvFileService
	FixLoopService       verify.FixLoopService
	SimulationService    simulate.SimulationService
	AcceptanceService    verify.AcceptanceService
	ReportRenderService  monitor.ReportRenderService
	SavedAnswerService   intake.SavedAnswerService // .forge/answers.json: ask_user reuses and saves answers
	MemoryService        MemoryService             // remember and forget_memory; nil means memory is off
	Logger               *slog.Logger
}

// ToolboxSettings are fixed for the process.
type ToolboxSettings struct {
	ProjectDirectory string // absolute; read_project_file never leaves it
	// MaxGrepFilesSearched bounds how many files one grep_project call reads; 0 means maxGrepFilesSearched.
	MaxGrepFilesSearched int
}

// toolHandler runs one tool with its decoded arguments and returns what to show the model.
type toolHandler func(ctx context.Context, arguments json.RawMessage, prompter shared.Prompter) (any, error)

// agentTool is one tool: what the model sees and the code that runs it.
type agentTool struct {
	definition openrouteradapters.ToolDefinition
	handler    toolHandler
}

// Toolbox holds every tool of the agent, in the order the model sees them.
type Toolbox struct {
	dependencies ToolboxDependencies
	settings     ToolboxSettings
	tools        []agentTool
}

// NewToolbox builds the tools. The list below is the whole surface the agent can act through.
func NewToolbox(dependencies ToolboxDependencies, settings ToolboxSettings) *Toolbox {
	toolbox := &Toolbox{dependencies: dependencies, settings: settings}
	toolbox.tools = []agentTool{
		toolbox.newTool("project_status", projectStatusDescription, noArgumentsSchema, toolbox.projectStatus),
		toolbox.newTool("start_project", startProjectDescription, startProjectSchema, toolbox.startProject),
		toolbox.newTool("show_intent", showIntentDescription, noArgumentsSchema, toolbox.showIntent),
		toolbox.newTool("sign_intent", signIntentDescription, noArgumentsSchema, toolbox.signIntent),
		toolbox.newTool("run_research", runResearchDescription, runResearchSchema, toolbox.runResearch),
		toolbox.newTool("decide_gaps", decideGapsDescription, noArgumentsSchema, toolbox.decideGaps),
		toolbox.newTool("run_design", runDesignDescription, runDesignSchema, toolbox.runDesign),
		toolbox.newTool("show_spec", showSpecDescription, noArgumentsSchema, toolbox.showSpec),
		toolbox.newTool("lint_spec", lintSpecDescription, noArgumentsSchema, toolbox.lintSpec),
		toolbox.newTool("show_diagram", showDiagramDescription, noArgumentsSchema, toolbox.showDiagram),
		toolbox.newTool("run_build", runBuildDescription, noArgumentsSchema, toolbox.runBuild),
		toolbox.newTool("check_secrets", checkSecretsDescription, noArgumentsSchema, toolbox.checkSecrets),
		toolbox.newTool("run_verify", runVerifyDescription, noArgumentsSchema, toolbox.runVerify),
		toolbox.newTool("run_simulation", runSimulationDescription, runSimulationSchema, toolbox.runSimulation),
		toolbox.newTool("collect_acceptance", collectAcceptanceDescription, collectAcceptanceSchema, toolbox.collectAcceptance),
		toolbox.newTool("render_report", renderReportDescription, noArgumentsSchema, toolbox.renderReport),
		toolbox.newTool("list_project_files", listProjectFilesDescription, listProjectFilesSchema, toolbox.listProjectFiles),
		toolbox.newTool("grep_project", grepProjectDescription, grepProjectSchema, toolbox.grepProject),
		toolbox.newTool("read_project_file", readProjectFileDescription, readProjectFileSchema, toolbox.readProjectFile),
		toolbox.newTool("ask_user", askUserDescription, askUserSchema, toolbox.askUser),
		toolbox.newTool("remember", rememberDescription, rememberSchema, toolbox.remember),
		toolbox.newTool("forget_memory", forgetMemoryDescription, forgetMemorySchema, toolbox.forgetMemory),
	}
	return toolbox
}

// newTool pairs a definition with its handler.
func (toolbox *Toolbox) newTool(name string, description string, schema string, handler toolHandler) agentTool {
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
func (toolbox *Toolbox) Definitions() []openrouteradapters.ToolDefinition {
	definitions := []openrouteradapters.ToolDefinition{}
	for _, tool := range toolbox.tools {
		definitions = append(definitions, tool.definition)
	}
	return definitions
}

// Run runs one tool call and turns its outcome into text for the model. A failing tool is not a failed turn: the
// model reads the error and decides what to do next.
func (toolbox *Toolbox) Run(ctx context.Context, call ToolCall, prompter shared.Prompter) ToolResult {
	tool, found := toolbox.findTool(call.Name)
	if !found {
		return errorToolResult(agenterrors.NewErrUnknownAgentTool(call.Name))
	}
	arguments := json.RawMessage(call.Arguments)
	if len(arguments) == 0 {
		arguments = json.RawMessage("{}")
	}
	output, err := tool.handler(ctx, arguments, prompter)
	if err != nil {
		toolbox.dependencies.Logger.Warn("agent tool failed", "tool", call.Name, "error", err)
		return errorToolResult(err)
	}
	return ToolResult{Text: encodeToolOutput(output)}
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
func errorToolResult(err error) ToolResult {
	return ToolResult{Text: "error: " + err.Error(), IsError: true}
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
	if len(text) <= maxToolResultLength {
		return text
	}
	return text[:maxToolResultLength] + toolResultCutNotice
}

// decodeToolArguments reads the model's JSON arguments into target.
func decodeToolArguments(toolName string, arguments json.RawMessage, target any) error {
	if err := json.Unmarshal(arguments, target); err != nil {
		return agenterrors.NewErrInvalidToolArguments(toolName, err)
	}
	return nil
}
