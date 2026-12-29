package shared

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"slices"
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
		Result:        runResultOf(runError, events),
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

// runResultOf turns how a run ended into ready, needs_you or failed. Leaving the chat is no error, so without an error
// the phases of the run decide.
func runResultOf(runError error, events []types.Event) string {
	if runError == nil {
		return resultOfPhases(events)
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

// phaseWorkEventTypes are the events that only the work on a phase sends. The chat sends other ones, which carry the open
// phase too, so a question about a waiting phase is no work on it.
var phaseWorkEventTypes = []string{
	eventadapters.EventTypePhaseStarted, eventadapters.EventTypeFrameworkCheck, eventadapters.EventTypeProgress,
	eventadapters.EventTypeQuestion, eventadapters.EventTypeRunStarted, eventadapters.EventTypeRunFinished,
}

// runLeavesPhaseOpen reports whether the run worked on a phase that did not end. A phase that an earlier run started has
// no phase_started here, so every event of its work counts, not only its start.
func runLeavesPhaseOpen(events []types.Event) bool {
	openPhases := map[string]bool{}
	for _, event := range events {
		if event.Type == eventadapters.EventTypePhaseFinished {
			delete(openPhases, event.Phase)
		} else if event.Phase != "" && slices.Contains(phaseWorkEventTypes, event.Type) {
			openPhases[event.Phase] = true
		}
	}
	return len(openPhases) > 0
}

// resultOfPhases reads the result from the last phase that ended in the run. A phase that is still open, or that the
// person stopped, needs the person. A run without any phase is ready: the person may only have asked a question.
func resultOfPhases(events []types.Event) string {
	if runLeavesPhaseOpen(events) {
		return sharedmodels.RunResultNeedsYou
	}
	result := sharedmodels.RunResultReady
	for _, event := range events {
		var finished types.PhaseFinishedData
		if event.Type != eventadapters.EventTypePhaseFinished || json.Unmarshal(event.Data, &finished) != nil {
			continue
		}
		switch finished.Result {
		case eventadapters.PhaseResultPassed:
			result = sharedmodels.RunResultReady
		case eventadapters.PhaseResultFailed:
			result = sharedmodels.RunResultFailed
		default:
			result = sharedmodels.RunResultNeedsYou
		}
	}
	return result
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
	costUSD               float64 // the sum of the known costs
	hasKnownCost          bool
	costSource            string // the weakest source of all calls, "" before the first call
	unknownCostTokens     int
	codexCalls            int
	codexTokens           int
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
	totals := &eventTotals{callsByTool: map[string]int{}, answersByPlace: map[string]int{}}
	for _, event := range events {
		totals.addEvent(event)
	}
	return totals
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

// addModelCall counts the calls that have no run_finished event: a chat call with its cost, and a Codex call on its own,
// because it has no price. Every call of the agent core is counted by its run_finished event.
func (totals *eventTotals) addModelCall(event types.Event) {
	var data types.ModelCallData
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	switch data.Provider {
	case eventadapters.ModelProviderCodex:
		totals.codexCalls++
		totals.codexTokens += data.InputTokens + data.OutputTokens
	case eventadapters.ModelProviderOpenRouter:
		totals.addChatCall(data)
	}
}

// addChatCall counts the tokens and the cost of one chat call.
func (totals *eventTotals) addChatCall(data types.ModelCallData) {
	if chatCallWasRefused(data) {
		return
	}
	totals.tokens.Input += data.InputTokens
	totals.tokens.Output += data.OutputTokens
	if data.CostUSD == nil {
		totals.addUnknownCost(data.InputTokens + data.OutputTokens)
		return
	}
	totals.addKnownCost(*data.CostUSD, data.CostSource)
}

// addRunFinished counts the tokens and the cost of one run of the agent core.
func (totals *eventTotals) addRunFinished(event types.Event) {
	var data types.RunFinishedData
	if json.Unmarshal(event.Data, &data) != nil {
		return
	}
	usage := data.Usage
	totals.tokens.Input += usage.InputTokens
	totals.tokens.Output += usage.OutputTokens
	totals.tokens.Cached += usage.CacheReadTokens + usage.CacheWriteTokens
	switch usage.CostSource {
	case types.CostSourceUnknown:
		totals.addUnknownCost(UnknownCostTokensOf(usage))
	case "": // the event log replaced data that was too long by a marker, so the cost is lost
		totals.addUnknownCost(UsageTokens(usage))
	default:
		totals.addKnownCost(usage.CostUSD, usage.CostSource)
	}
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

// addKnownCost adds one cost to the sum. The weakest source names the whole sum.
func (totals *eventTotals) addKnownCost(costUSD float64, source string) {
	totals.costUSD += costUSD
	totals.hasKnownCost = true
	totals.costSource = weakestCostSource(totals.costSource, source)
}

// addUnknownCost counts the tokens of a call whose cost nobody knows. The known sum stays.
func (totals *eventTotals) addUnknownCost(tokens int) {
	totals.unknownCostTokens += tokens
	totals.costSource = types.CostSourceUnknown
}

// applyCost writes the counted cost into the summary. Without any known cost it is null, never 0.
func (totals *eventTotals) applyCost(summary *sharedmodels.RunSummary) {
	summary.UnknownCostTokens = totals.unknownCostTokens
	summary.CodexCalls = totals.codexCalls
	summary.CodexTokens = totals.codexTokens
	if totals.costSource != "" {
		summary.CostSource = totals.costSource
	}
	if totals.hasKnownCost {
		rounded := math.Round(totals.costUSD*1e8) / 1e8
		summary.CostUSD = &rounded
	}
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
