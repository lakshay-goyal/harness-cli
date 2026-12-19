package shared

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"strconv"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

type runSummaryService struct {
	dependencies types.RunSummaryDependencies
}

// NewRunSummaryService builds the service that turns one run's events and project files into summary.json.
func NewRunSummaryService(dependencies types.RunSummaryDependencies) types.RunSummaryService {
	return &runSummaryService{dependencies: dependencies}
}

// WriteRunSummary builds and saves runs/<run-id>/summary.json.
func (service *runSummaryService) WriteRunSummary(runID string, runError error) (*sharedmodels.RunSummary, error) {
	summary, err := service.BuildRunSummary(runID, runError)
	if err != nil {
		return nil, err
	}
	if err := service.dependencies.SummaryRepository.SaveRunSummary(summary); err != nil {
		return nil, err
	}
	return summary, nil
}

// BuildRunSummary reads the run's events, state, intent, research and proof into one summary.
func (service *runSummaryService) BuildRunSummary(runID string, runError error) (*sharedmodels.RunSummary, error) {
	events := service.runEvents(runID)
	summary := &sharedmodels.RunSummary{
		SchemaVersion: sharedmodels.CurrentRunSummarySchemaVersion,
		RunID:         runID,
		Result:        runResultOf(runError),
		CostSource:    types.CostSourceUnknown,
	}
	service.fillProjectFields(summary)
	fillEventFields(summary, events)
	service.fillResearchFields(summary)
	service.fillProofFields(summary)
	summary.Target = service.redacted(summary.Target)
	return summary, nil
}

// runEvents returns the readable events of this run's folder, which includes events emitted under child run ids.
func (service *runSummaryService) runEvents(runID string) []types.Event {
	if service.dependencies.EventRepository == nil {
		return []types.Event{}
	}
	if lister, canList := service.dependencies.EventRepository.(interface {
		ListReadableEventsInRun(string) ([]types.Event, int, error)
	}); canList {
		if runEvents, skippedLines, err := lister.ListReadableEventsInRun(runID); err == nil {
			service.logSkippedLines(runID, skippedLines)
			if len(runEvents) > 0 {
				return runEvents
			}
		}
	}
	events, skippedLines, err := service.dependencies.EventRepository.ListReadableEvents()
	if err != nil {
		return []types.Event{}
	}
	service.logSkippedLines(runID, skippedLines)
	runEvents := []types.Event{}
	for _, event := range events {
		if event.RunID == runID {
			runEvents = append(runEvents, event)
		}
	}
	return runEvents
}

// logSkippedLines reports the corrupt lines the readable event reader had to skip.
func (service *runSummaryService) logSkippedLines(runID string, skippedLines int) {
	if skippedLines > 0 && service.dependencies.Logger != nil {
		service.dependencies.Logger.Info("the event log has lines that cannot be read", "run_id", runID, "skipped_lines", skippedLines)
	}
}

// runResultOf turns how a run ended into ready, needs_you or failed.
func runResultOf(runError error) string {
	if runError == nil {
		return sharedmodels.RunResultReady
	}
	var answerMissing *sharederrors.ErrAnswerMissing
	if errors.As(runError, &answerMissing) {
		return sharedmodels.RunResultNeedsYou
	}
	switch sharederrors.ExitCodeFor(runError) {
	case sharederrors.ExitCodeGateNotPassed, sharederrors.ExitCodeBlocked:
		return sharedmodels.RunResultNeedsYou
	default:
		return sharedmodels.RunResultFailed
	}
}

// fillProjectFields reads target and complexity from the saved state and contract.
func (service *runSummaryService) fillProjectFields(summary *sharedmodels.RunSummary) {
	if service.dependencies.IntentRepository != nil {
		if intent, err := service.dependencies.IntentRepository.FindIntent(); err == nil && intent != nil {
			summary.Target = targetOfIntent(intent)
		}
	}
	if service.dependencies.ProjectRepository != nil {
		if state, err := service.dependencies.ProjectRepository.FindProjectState(); err == nil && state != nil && state.Difficulty != nil {
			summary.Complexity = state.Difficulty.Number
		}
	}
}

// targetOfIntent returns the framework of the signed target.
func targetOfIntent(intent *intakemodels.IntentContract) string {
	if intent == nil || intent.Target == nil {
		return ""
	}
	return intent.Target.Framework
}

// eventTotals counts the numbers of one run's events before they go into the summary.
type eventTotals struct {
	tokens                sharedmodels.RunTokenCounts
	frameworkChecksPassed int
	frameworkChecksTotal  int
	webCalls              int
	questions             int
	deniedCalls           int
	refusedCalls          int
	repeatsAvoided        int
	repairs               int
	callsByTool           map[string]int
	answersByPlace        map[string]int
	costUSD               float64
	hasCost               bool
	hasUnknownCost        bool
	costSource            string
	modelCallUsages       map[usageSignature]int
}

// fillEventFields sums the numbers of the run's events.
func fillEventFields(summary *sharedmodels.RunSummary, events []types.Event) {
	split := SplitRunTime(events, "")
	summary.MinutesWorking = roundMinutes(split.WorkingMS)
	summary.MinutesWaiting = roundMinutes(split.WaitingMS)
	totals := countEvents(events)
	summary.Tokens = totals.tokens
	summary.FrameworkChecks = twoNumbers(totals.frameworkChecksPassed, totals.frameworkChecksTotal)
	summary.Questions = totals.questions
	summary.WebCalls = totals.webCalls
	summary.CallsByTool = totals.callsByTool
	summary.RepeatsAvoided = totals.repeatsAvoided
	summary.RefusedCalls = totals.refusedCalls
	summary.AnswersByPlace = totals.answersByPlace
	summary.DeniedCalls = totals.deniedCalls
	summary.Repairs = totals.repairs
	totals.applyCost(summary)
}

// countEvents adds up every event of a run.
func countEvents(events []types.Event) *eventTotals {
	totals := &eventTotals{modelCallUsages: countModelCallUsages(events),
		callsByTool: map[string]int{}, answersByPlace: map[string]int{}}
	for _, event := range events {
		totals.addEvent(event)
	}
	return totals
}

// countModelCallUsages indexes the model_call events so a matching run_finished is not counted twice.
func countModelCallUsages(events []types.Event) map[usageSignature]int {
	usages := map[usageSignature]int{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeModelCall {
			continue
		}
		var data types.ModelCallData
		if json.Unmarshal(event.Data, &data) == nil {
			usages[modelCallSignature(data)]++
		}
	}
	return usages
}

// addEvent counts one event by its type.
func (totals *eventTotals) addEvent(event types.Event) {
	switch event.Type {
	case eventadapters.EventTypeModelCall:
		totals.addModelCall(event)
	case eventadapters.EventTypeRunFinished:
		totals.addRunFinished(event)
	case eventadapters.EventTypeFrameworkCheck:
		totals.addFrameworkCheck(event)
	case eventadapters.EventTypeQuestion:
		totals.questions++
	case eventadapters.EventTypeToolCall:
		totals.addToolCall(event)
	case eventadapters.EventTypeGateDecision:
		totals.addGateDecision(event)
	case eventadapters.EventTypeAnswer:
		totals.addAnswer(event)
	case eventadapters.EventTypeRepair:
		totals.repairs++
	}
}

// addModelCall counts a model_call event's tokens, cost and web use.
func (totals *eventTotals) addModelCall(event types.Event) {
	var data types.ModelCallData
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	totals.tokens.Input += data.InputTokens
	totals.tokens.Output += data.OutputTokens
	totals.addCost(data.CostUSD, data.CostSource)
	if isWebToolName(data.Role) {
		totals.webCalls++
	}
}

// addRunFinished counts a run_finished event, keeping cached tokens even when its call was already counted.
func (totals *eventTotals) addRunFinished(event types.Event) {
	var data types.RunFinishedData
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	totals.tokens.Cached += data.Usage.CacheReadTokens + data.Usage.CacheWriteTokens
	signature := runFinishedSignature(data)
	if totals.modelCallUsages[signature] > 0 {
		totals.modelCallUsages[signature]--
		return
	}
	totals.tokens.Input += data.Usage.InputTokens
	totals.tokens.Output += data.Usage.OutputTokens
	if data.Usage.CostSource == types.CostSourceUnknown {
		totals.hasUnknownCost = true
		return
	}
	runCost := data.RunCostUSD
	if runCost == nil {
		runCost = &data.Usage.CostUSD
	}
	totals.addCost(runCost, data.Usage.CostSource)
}

// addFrameworkCheck counts one framework check and whether it passed.
func (totals *eventTotals) addFrameworkCheck(event types.Event) {
	var data types.FrameworkCheckData
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	totals.frameworkChecksTotal++
	if data.Result == "ok" {
		totals.frameworkChecksPassed++
	}
}

// addToolCall counts a web tool call.
func (totals *eventTotals) addToolCall(event types.Event) {
	var data types.ToolCallData
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	toolName := normalizeSummaryToolName(data.ToolName)
	if toolName != "" {
		totals.callsByTool[toolName]++
	}
	if isWebToolName(toolName) {
		totals.webCalls++
	}
}

// addGateDecision counts a denied gate call.
func (totals *eventTotals) addGateDecision(event types.Event) {
	var data types.GateDecisionData
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	if data.Decision == "deny" {
		totals.deniedCalls++
		totals.refusedCalls++
		if strings.HasPrefix(data.Reason, ToolBudgetRepeatText) {
			totals.repeatsAvoided++
		}
	}
}

// addAnswer counts one focused research answer by its place (S10-048).
func (totals *eventTotals) addAnswer(event types.Event) {
	var data types.AnswerData
	if json.Unmarshal(event.Data, &data) != nil || strings.TrimSpace(data.Place) == "" {
		return
	}
	totals.answersByPlace[data.Place]++
}

// addCost adds one known cost, or marks the run's cost as unknown.
func (totals *eventTotals) addCost(cost *float64, source string) {
	if source == types.CostSourceUnknown {
		totals.hasUnknownCost = true
		return
	}
	if cost == nil {
		if source != "" {
			totals.hasUnknownCost = true
		}
		return
	}
	totals.costUSD += *cost
	totals.hasCost = true
	if source != "" {
		totals.costSource = source
	}
}

// applyCost writes the counted cost into the summary.
func (totals *eventTotals) applyCost(summary *sharedmodels.RunSummary) {
	switch {
	case totals.hasUnknownCost || totals.costSource == "":
		summary.CostSource = types.CostSourceUnknown
		summary.CostUSD = nil
	case totals.hasCost:
		rounded := math.Round(totals.costUSD*1e8) / 1e8
		summary.CostUSD = &rounded
		summary.CostSource = totals.costSource
	default:
		summary.CostSource = totals.costSource
		summary.CostUSD = nil
	}
}

// usageSignature names the counted part of one model call's usage, so a model_call and its run_finished are counted once.
type usageSignature struct {
	inputTokens  int
	outputTokens int
	costUSD      float64
	costSource   string
}

// modelCallSignature builds the signature of one model_call event.
func modelCallSignature(data types.ModelCallData) usageSignature {
	signature := usageSignature{inputTokens: data.InputTokens, outputTokens: data.OutputTokens, costSource: data.CostSource}
	if data.CostUSD != nil && data.CostSource != types.CostSourceUnknown {
		signature.costUSD = *data.CostUSD
	} else {
		signature.costSource = types.CostSourceUnknown
	}
	return signature
}

// runFinishedSignature builds the signature of one run_finished event.
func runFinishedSignature(data types.RunFinishedData) usageSignature {
	signature := usageSignature{inputTokens: data.Usage.InputTokens, outputTokens: data.Usage.OutputTokens, costSource: data.Usage.CostSource}
	if data.Usage.CostSource == types.CostSourceUnknown {
		return signature
	}
	if data.RunCostUSD != nil {
		signature.costUSD = *data.RunCostUSD
	} else {
		signature.costUSD = data.Usage.CostUSD
	}
	return signature
}

func isWebToolName(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "web") || strings.Contains(lower, "search") || strings.Contains(lower, "fetch") || lower == "read_page"
}

// normalizeSummaryToolName maps the SDK's MCP tool name mcp__forge__read_page to read_page.
func normalizeSummaryToolName(name string) string {
	if base, found := strings.CutPrefix(name, "mcp__forge__"); found {
		return base
	}
	return name
}

func twoNumbers(first int, second int) string {
	return strconv.Itoa(first) + " of " + strconv.Itoa(second)
}

func roundMinutes(milliseconds int64) float64 {
	return math.Round(float64(milliseconds)/60000.0*10) / 10
}

// fillResearchFields counts kept facts and the facts the spec cites.
func (service *runSummaryService) fillResearchFields(summary *sharedmodels.RunSummary) {
	if service.dependencies.ResearchRepository == nil {
		return
	}
	claims, err := service.dependencies.ResearchRepository.FindClaims()
	if err != nil {
		return
	}
	summary.FactsKept = len(claims)
	if service.dependencies.SpecRepository == nil {
		return
	}
	spec, err := service.dependencies.SpecRepository.FindSpec("spec.yaml")
	if err != nil {
		return
	}
	cited := map[string]bool{}
	for _, node := range spec.Nodes {
		collectCitedClaims(node.RateLimit, cited)
		for _, rule := range node.Rules {
			collectCitedClaims(rule, cited)
		}
	}
	summary.FactsUsed = len(cited)
}

func collectCitedClaims(text string, cited map[string]bool) {
	const prefix = "research://claims/"
	for {
		index := strings.Index(text, prefix)
		if index < 0 {
			return
		}
		text = text[index+len(prefix):]
		end := 0
		for end < len(text) && ((text[end] >= '0' && text[end] <= '9') || (end == 0 && text[end] == 'C')) {
			end++
		}
		if end > 0 {
			cited[text[:end]] = true
		}
		if end >= len(text) {
			return
		}
		text = text[end:]
	}
}

// fillProofFields reads runs/<run-id>/proof.json when present.
func (service *runSummaryService) fillProofFields(summary *sharedmodels.RunSummary) {
	if service.dependencies.ProofRepository == nil {
		return
	}
	sheet, err := service.dependencies.ProofRepository.FindProofSheet(summary.RunID)
	if errors.Is(err, fs.ErrNotExist) || err != nil || sheet == nil {
		return
	}
	summary.Proof.Passed, summary.Proof.Failed, summary.Proof.NotRun = sheet.Counts()
}

func (service *runSummaryService) redacted(text string) string {
	if service.dependencies.Redactor == nil {
		return text
	}
	return service.dependencies.Redactor.RedactText(text)
}
