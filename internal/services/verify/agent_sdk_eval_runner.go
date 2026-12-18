package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// Constants of the agent eval runner (S58 §4.9).
const (
	agentEvalRunIDPrefix         = "agent-eval-" // the S54 form; S58 checks only the shape (R32)
	maxAgentEvalRunIDLength      = 200
	defaultAgentEvalTimeout      = 15 * time.Minute
	agentEvalTimeoutMargin       = time.Minute
	agentEvalCaseFileName        = "eval_case.json"
	agentEvalWorkspaceName       = "workspace"
	agentEvalStateDirectoryName  = ".forge"
	agentEvalEventsFileName      = "agent_events.jsonl"
	agentEvalSummarySchema       = 1
	agentEvalUpstreamErrorCode   = "upstream_sdk_error"
	agentEvalProcessExitFailed   = 1 // exit 1 means the agent's run failed; it is still a recorded run
	OutcomeAssertionOutputSchema = "output_schema"
	OutcomeAssertionEffects      = "effects"
)

// Causes of a run that left unreadable results behind; they show in the error text of ErrAgentEvalRunFailed.
var (
	errAgentEvalBadSummary    = errors.New("the summary has a wrong schema_version or no status")
	errAgentEvalNoRunFinished = errors.New("agent_events.jsonl has no run_finished event")
	errAgentEvalBadEventLine  = errors.New("an event line has a wrong schema_version or its data is not an object")
)

// AgentSDKEvalRunner runs one agent node on one eval case in a sandbox and records the run (D20).
type AgentSDKEvalRunner struct {
	dependencies types.AgentSDKEvalRunnerDependencies
	target       *agentsdk.AgentSDKTarget // the parsed templates, shared with Compile
}

// agentEvalParsedSummary is the part of the AgentRunSummary line the runner reads.
type agentEvalParsedSummary struct {
	SchemaVersion    int             `json:"schema_version"`
	Status           string          `json:"status"`
	StructuredOutput json.RawMessage `json:"structured_output"`
}

// NewAgentSDKEvalRunner builds the runner. ErrAgentEvalMisconfigured names the first missing dependency.
func NewAgentSDKEvalRunner(dependencies types.AgentSDKEvalRunnerDependencies) (*AgentSDKEvalRunner, error) {
	if err := checkAgentEvalDependencies(dependencies); err != nil {
		return nil, err
	}
	target, err := agentsdk.NewTargetValue(dependencies.TemplateFiles, dependencies.HashSpec)
	if err != nil {
		return nil, err
	}
	return &AgentSDKEvalRunner{dependencies: dependencies, target: target}, nil
}

// RunAgentEval runs node on one case and appends its events under runID (R32 to R38).
func (runner *AgentSDKEvalRunner) RunAgentEval(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode, runID string, caseID string, caseInput json.RawMessage) error {
	// 1. Check the request before anything runs.
	if err := CheckAgentEvalRequest(node, runID, caseID, caseInput); err != nil {
		return err
	}
	// 2. Hash the spec and build the definition of this one node; a node the rules refuse stops here.
	specHash, err := runner.dependencies.HashSpec(spec)
	if err != nil {
		return err
	}
	definition, err := buildAgentEvalDefinition(spec, node, specHash)
	if err != nil {
		return err
	}
	// 3. The agent calls a model, so the user's OpenRouter key must be saved (ADR 0008).
	apiKey, err := runner.dependencies.LoginService.SavedOpenRouterAPIKey()
	if err != nil {
		return err
	}
	// 4. Build the sandbox: the project, the prompt, the case, an empty workspace, the module link and the key.
	sandboxDirectory, err := runner.prepareSandbox(definition, node, runID, caseInput, apiKey)
	if err != nil {
		return err
	}
	// 5. Run the generated project once with node and read what it left behind.
	output, err := runner.runEvalProcess(ctx, sandboxDirectory, runID, evalTimeoutFor(definition))
	if err != nil {
		return err
	}
	// 6. Price the tokens the product saved; it has no price list of its own.
	if output.Events, err = runner.priceRunFinishedEvents(runID, output.Events); err != nil {
		return err
	}
	// 7. Compute the outcome checks from the final sandbox state, then put the events in the producer contract order.
	checks := computeOutcomeChecks(definition, output)
	orderedEvents, err := OrderAgentEvalEvents(runID, output, checks)
	if err != nil {
		return err
	}
	// 8. Append the events to the run log, one by one.
	return runner.appendAgentEvalEvents(runID, orderedEvents)
}

// priceRunFinishedEvents gives every run_finished event the cost of its tokens and leaves the other events as they are.
func (runner *AgentSDKEvalRunner) priceRunFinishedEvents(runID string, events []types.Event) ([]types.Event, error) {
	pricedEvents := []types.Event{}
	for _, event := range events {
		if event.Type == eventadapters.EventTypeRunFinished {
			pricedData, err := runner.priceRunFinished(runID, event.Data)
			if err != nil {
				return nil, err
			}
			event.Data = pricedData
		}
		pricedEvents = append(pricedEvents, event)
	}
	return pricedEvents, nil
}

// priceRunFinished prices the tokens of one run_finished payload. Each eval is a new session, so there is no saved
// record. The dollars of a product built by an older Forge are the SDK's own and are dropped.
func (runner *AgentSDKEvalRunner) priceRunFinished(runID string, data json.RawMessage) (json.RawMessage, error) {
	var runFinished types.RunFinishedData
	if err := json.Unmarshal(data, &runFinished); err != nil {
		return nil, verifyerrors.NewErrAgentEvalRunFailed(runID, "the run_finished event cannot be read", err)
	}
	usage := runner.dependencies.RunCostService.PriceRun(runFinished.Usage, nil)
	runFinished.Usage = usage
	if usage.CostSource != types.CostSourceUnknown {
		runFinished.RunCostUSD = &usage.CostUSD
	}
	if usage.SessionCostSource != types.CostSourceUnknown {
		runFinished.SessionCostUSD = &usage.SessionCostUSD
	}
	pricedData, err := json.Marshal(runFinished)
	if err != nil {
		return nil, verifyerrors.NewErrAgentEvalRunFailed(runID, "could not encode the run_finished event", err)
	}
	return pricedData, nil
}

// buildAgentEvalDefinition builds the definition of one agent node run alone: manual trigger, no inputs (R33).
func buildAgentEvalDefinition(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, specHash string) (types.AgentDefinition, error) {
	return agentsdk.BuildAgentNodeDefinition(spec, node, specHash)
}

// evalTimeoutFor is the node timeout plus one minute, or 15 minutes when the node has none (R35).
func evalTimeoutFor(definition types.AgentDefinition) time.Duration {
	if definition.TimeoutMS <= 0 {
		return defaultAgentEvalTimeout
	}
	return time.Duration(definition.TimeoutMS)*time.Millisecond + agentEvalTimeoutMargin
}

// prepareSandbox removes and re-creates the sandbox of the run and fills it. It returns the sandbox folder (R34).
func (runner *AgentSDKEvalRunner) prepareSandbox(definition types.AgentDefinition, node designmodels.SpecNode, runID string, caseInput json.RawMessage, apiKey string) (string, error) {
	sandboxDirectory := filepath.Join(runner.dependencies.SandboxDirectory, runID)
	if err := os.RemoveAll(sandboxDirectory); err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not clear the sandbox", err)
	}
	if err := os.MkdirAll(filepath.Join(sandboxDirectory, agentEvalWorkspaceName), 0o755); err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not create the sandbox", err)
	}
	sandboxStore := storage.NewLocalFileStore(sandboxDirectory)
	templateData := agentsdk.BuildAgentSDKTemplateData(node, definition)
	renderedFiles, err := runner.target.RenderProject(templateData, node.ID)
	if err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not render the project", err)
	}
	if err := compiletarget.GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not render the project", err)
	}
	if err := compiletarget.WriteRenderedFiles(renderedFiles, map[string]bool{}, sandboxStore); err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not write the project", err)
	}
	if err := runner.writePromptAndCase(sandboxStore, definition, node, caseInput); err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not write the prompt and the case", err)
	}
	if err := os.Symlink(runner.dependencies.SDKModulesDirectory, filepath.Join(sandboxDirectory, "node_modules")); err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not link node_modules", err)
	}
	if err := saveKeyInSandbox(sandboxDirectory, apiKey); err != nil {
		return "", verifyerrors.NewErrAgentEvalRunFailed(runID, "could not save the OpenRouter key in the sandbox", err)
	}
	return sandboxDirectory, nil
}

// saveKeyInSandbox saves the user's key in the sandbox's own forge folder (its FORGE_DIR), readable by the owner only.
func saveKeyInSandbox(sandboxDirectory string, apiKey string) error {
	sandboxForgeStore := storage.NewLocalFileStore(filepath.Join(sandboxDirectory, agentEvalStateDirectoryName))
	credentials := sharedmodels.Credentials{SchemaVersion: sharedmodels.CredentialsSchemaVersion, OpenRouterAPIKey: apiKey}
	return sharedrepositories.NewCredentialsRepository(sandboxForgeStore).SaveCredentials(credentials)
}

// writePromptAndCase writes prompts/<node id>.md and eval_case.json into the sandbox.
func (runner *AgentSDKEvalRunner) writePromptAndCase(sandboxStore types.FileStore, definition types.AgentDefinition, node designmodels.SpecNode, caseInput json.RawMessage) error {
	promptText, err := runner.promptTextOf(node)
	if err != nil {
		return err
	}
	if err := sandboxStore.WriteFile(definition.PromptFile, promptText); err != nil {
		return err
	}
	caseFile, err := json.Marshal(struct {
		Inputs json.RawMessage `json:"inputs"`
	}{Inputs: caseInput})
	if err != nil {
		return err
	}
	return sandboxStore.WriteFile(agentEvalCaseFileName, caseFile)
}

// promptTextOf returns the project file when the prompt ends in .md, else the prompt text itself.
func (runner *AgentSDKEvalRunner) promptTextOf(node designmodels.SpecNode) ([]byte, error) {
	prompt := strings.TrimSpace(node.Prompt)
	if strings.HasSuffix(prompt, definitions.LLMPromptFileSuffix) {
		return runner.dependencies.ProjectFileStore.ReadFile(prompt)
	}
	return []byte(definitions.PromptStubText(node)), nil
}

// runEvalProcess runs node once in the sandbox and reads the summary, the events and the workspace (R35).
func (runner *AgentSDKEvalRunner) runEvalProcess(ctx context.Context, sandboxDirectory string, runID string, timeout time.Duration) (types.AgentEvalRunOutput, error) {
	program, productError := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: intakemodels.FrameworkAgentSDK})
	if productError != nil {
		return types.AgentEvalRunOutput{}, productError
	}
	request := types.NodeRunRequest{
		Directory:   sandboxDirectory,
		Arguments:   []string{program.Entry, "--eval-case", agentEvalCaseFileName, "--run-id", runID, "--fixtures", runner.dependencies.FixturesDirectory},
		Program:     "",
		Environment: append(os.Environ(), "FORGE_DIR="+filepath.Join(sandboxDirectory, agentEvalStateDirectoryName)),
		Timeout:     timeout,
	}
	result, err := runner.dependencies.NodeRunner.Run(ctx, request)
	if ctx.Err() != nil {
		return types.AgentEvalRunOutput{}, ctx.Err()
	}
	if err != nil {
		return types.AgentEvalRunOutput{}, verifyerrors.NewErrAgentEvalRunFailed(runID, "node could not run", err)
	}
	if result.ExitCode != 0 && result.ExitCode != agentEvalProcessExitFailed {
		return types.AgentEvalRunOutput{}, verifyerrors.NewErrAgentEvalRunFailed(runID, "node exited with code "+agentEvalNumberText(result.ExitCode), nil)
	}
	return readAgentEvalRunOutput(sandboxDirectory, runID, result.Stdout)
}

// readAgentEvalRunOutput reads the summary line, agent_events.jsonl and the workspace of a finished run.
func readAgentEvalRunOutput(sandboxDirectory string, runID string, standardOutput []byte) (types.AgentEvalRunOutput, error) {
	summary, err := parseAgentEvalSummary(standardOutput)
	if err != nil {
		return types.AgentEvalRunOutput{}, verifyerrors.NewErrAgentEvalRunFailed(runID, "the last stdout line is not an agent run summary", err)
	}
	events, err := readAgentEvalEvents(sandboxDirectory, runID)
	if err != nil {
		return types.AgentEvalRunOutput{}, verifyerrors.NewErrAgentEvalRunFailed(runID, "could not read "+agentEvalEventsFileName, err)
	}
	fileCount, err := countAgentEvalWorkspaceFiles(filepath.Join(sandboxDirectory, agentEvalWorkspaceName))
	if err != nil {
		return types.AgentEvalRunOutput{}, verifyerrors.NewErrAgentEvalRunFailed(runID, "could not read the workspace", err)
	}
	structured := bytes.TrimSpace(summary.StructuredOutput)
	hasStructured := len(structured) > 0 && string(structured) != shared.ApprovalNullPayload
	return types.AgentEvalRunOutput{HasStructuredOutput: hasStructured, Events: events, WorkspaceFileCount: fileCount}, nil
}

// parseAgentEvalSummary decodes the last non-blank stdout line as an AgentRunSummary.
func parseAgentEvalSummary(standardOutput []byte) (agentEvalParsedSummary, error) {
	lines := strings.Split(strings.TrimSpace(string(standardOutput)), "\n")
	lastLine := strings.TrimSpace(lines[len(lines)-1])
	var summary agentEvalParsedSummary
	if err := json.Unmarshal([]byte(lastLine), &summary); err != nil {
		return agentEvalParsedSummary{}, err
	}
	if summary.SchemaVersion != agentEvalSummarySchema || summary.Status == "" {
		return agentEvalParsedSummary{}, errAgentEvalBadSummary
	}
	return summary, nil
}

// readAgentEvalEvents decodes every line of the run's agent_events.jsonl and needs a run_finished among them.
func readAgentEvalEvents(sandboxDirectory string, runID string) ([]types.Event, error) {
	sandboxStore := storage.NewLocalFileStore(sandboxDirectory)
	eventsPath := filepath.ToSlash(filepath.Join(agentEvalStateDirectoryName, "runs", runID, agentEvalEventsFileName))
	content, err := sandboxStore.ReadFile(eventsPath)
	if err != nil {
		return nil, err
	}
	events := []types.Event{}
	hasRunFinished := false
	for _, line := range strings.Split(string(content), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event types.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return nil, err
		}
		if !eventadapters.IsKnownEventSchemaVersion(event.SchemaVersion) || !eventadapters.IsJSONObject(event.Data) {
			return nil, errAgentEvalBadEventLine
		}
		hasRunFinished = hasRunFinished || event.Type == eventadapters.EventTypeRunFinished
		events = append(events, event)
	}
	if !hasRunFinished {
		return nil, errAgentEvalNoRunFinished
	}
	return events, nil
}

// countAgentEvalWorkspaceFiles counts the regular files under workspace/, nested folders included.
// It walks the real folder on purpose: FileStore.ListFiles hides *.tmp files and sub-folders, which would undercount writes.
func countAgentEvalWorkspaceFiles(workspaceDirectory string) (int, error) {
	fileCount := 0
	walkError := filepath.WalkDir(workspaceDirectory, func(entryPath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			fileCount++
		}
		return nil
	})
	return fileCount, walkError
}

// computeOutcomeChecks computes the checks from the final sandbox state, never from the agent's text (R36).
func computeOutcomeChecks(definition types.AgentDefinition, output types.AgentEvalRunOutput) []types.OutcomeCheckPayload {
	checks := []types.OutcomeCheckPayload{}
	if definition.OutputSchema != nil {
		check := types.OutcomeCheckPayload{Assertion: OutcomeAssertionOutputSchema, Passed: output.HasStructuredOutput}
		if !check.Passed {
			check.Message = "no structured output for " + definition.OutputSchemaName
		}
		checks = append(checks, check)
	}
	if definition.Effects == designmodels.NodeEffectNone || definition.Effects == designmodels.NodeEffectRead {
		check := types.OutcomeCheckPayload{Assertion: OutcomeAssertionEffects, Passed: output.WorkspaceFileCount == 0}
		if !check.Passed {
			check.Message = agentEvalNumberText(output.WorkspaceFileCount) + " files written although effects is " + definition.Effects
		}
		checks = append(checks, check)
	}
	return checks
}

// OrderAgentEvalEvents puts the events in S54 §4.4's order: tool and text events in file order, the last
// run_finished, the upstream errors, then one outcome_check per check carrying the run_finished time (R37).
func OrderAgentEvalEvents(runID string, output types.AgentEvalRunOutput, checks []types.OutcomeCheckPayload) ([]types.Event, error) {
	runFinished, hasRunFinished := lastAgentEvalRunFinished(output.Events)
	if !hasRunFinished {
		return nil, verifyerrors.NewErrAgentEvalRunFailed(runID, "agent_events.jsonl has no run_finished event", nil)
	}
	ordered := agentEvalOrderedRunEvents(output.Events, runFinished)
	for _, check := range checks {
		encoded, err := json.Marshal(check)
		if err != nil {
			return nil, verifyerrors.NewErrAgentEvalRunFailed(runID, "could not encode an outcome check", err)
		}
		ordered = append(ordered, types.Event{At: runFinished.At, Type: eventadapters.EventTypeOutcomeCheck, Data: encoded})
	}
	for index := range ordered {
		ordered[index].RunID = runID
		ordered[index].SchemaVersion = eventadapters.CurrentEventSchemaVersion
	}
	return ordered, nil
}

// agentEvalOrderedRunEvents lists the tool and text events, then run_finished, then the upstream errors.
func agentEvalOrderedRunEvents(events []types.Event, runFinished types.Event) []types.Event {
	ordered := []types.Event{}
	for _, event := range events {
		if event.Type == eventadapters.EventTypeToolCall || event.Type == eventadapters.EventTypeToolResult || event.Type == eventadapters.EventTypeAssistantText {
			ordered = append(ordered, event)
		}
	}
	ordered = append(ordered, runFinished)
	for _, event := range events {
		if isAgentEvalUpstreamError(event) {
			ordered = append(ordered, event)
		}
	}
	return ordered
}

// lastAgentEvalRunFinished returns the last run_finished event.
func lastAgentEvalRunFinished(events []types.Event) (types.Event, bool) {
	for index := len(events) - 1; index >= 0; index-- {
		if events[index].Type == eventadapters.EventTypeRunFinished {
			return events[index], true
		}
	}
	return types.Event{}, false
}

// isAgentEvalUpstreamError reports whether the event is an error event with code upstream_sdk_error.
func isAgentEvalUpstreamError(event types.Event) bool {
	if event.Type != eventadapters.EventTypeError {
		return false
	}
	var data types.ErrorData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return false
	}
	return data.Code == agentEvalUpstreamErrorCode
}

// appendAgentEvalEvents appends the events one by one; events already appended stay when one append fails.
func (runner *AgentSDKEvalRunner) appendAgentEvalEvents(runID string, events []types.Event) error {
	for _, event := range events {
		if err := runner.dependencies.EventRepository.AppendEvent(event); err != nil {
			return verifyerrors.NewErrAgentEvalRunFailed(runID, "could not append an event", err)
		}
	}
	return nil
}

// agentEvalNumberText writes a whole number as text.
func agentEvalNumberText(number int) string {
	return strconv.Itoa(number)
}
