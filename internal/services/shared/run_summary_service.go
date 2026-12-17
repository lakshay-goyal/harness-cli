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
	fillEventFields(summary, events, runID)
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
		if runEvents, _, err := lister.ListReadableEventsInRun(runID); err == nil && len(runEvents) > 0 {
			return runEvents
		}
	}
	events, _, err := service.dependencies.EventRepository.ListReadableEvents()
	if err != nil {
		return []types.Event{}
	}
	runEvents := []types.Event{}
	for _, event := range events {
		if event.RunID == runID {
			runEvents = append(runEvents, event)
		}
	}
	return runEvents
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

// fillEventFields sums the numbers of the run's events.
func fillEventFields(summary *sharedmodels.RunSummary, events []types.Event, runID string) {
	split := SplitRunTime(events, "")
	summary.MinutesWorking = roundMinutes(split.WorkingMS)
	summary.MinutesWaiting = roundMinutes(split.WaitingMS)
	frameworkChecksPassed, frameworkChecksTotal := 0, 0
	costUSD := 0.0
	hasCost := false
	hasUnknownCost := false
	costSource := ""
	addCost := func(cost *float64, source string) {
		if source == types.CostSourceUnknown {
			hasUnknownCost = true
			return
		}
		if cost == nil {
			if source != "" {
				hasUnknownCost = true
			}
			return
		}
		costUSD += *cost
		hasCost = true
		if source != "" {
			costSource = source
		}
	}
	// A judge or helper call emits both a run_finished event and a model_call event for the same usage. Count the
	// model_call and skip the matching run_finished usage and cost, keeping its cached token count.
	modelCallUsages := map[usageSignature]int{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeModelCall {
			continue
		}
		var data types.ModelCallData
		if json.Unmarshal(event.Data, &data) == nil {
			modelCallUsages[modelCallSignature(data)]++
		}
	}
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypeModelCall:
			var data types.ModelCallData
			if json.Unmarshal(event.Data, &data) != nil {
				continue
			}
			summary.Tokens.Input += data.InputTokens
			summary.Tokens.Output += data.OutputTokens
			addCost(data.CostUSD, data.CostSource)
			if isWebToolName(data.Role) {
				summary.WebCalls++
			}
		case eventadapters.EventTypeRunFinished:
			var data types.RunFinishedData
			if json.Unmarshal(event.Data, &data) != nil {
				continue
			}
			summary.Tokens.Cached += data.Usage.CacheReadTokens + data.Usage.CacheWriteTokens
			signature := runFinishedSignature(data)
			if modelCallUsages[signature] > 0 {
				modelCallUsages[signature]--
				continue
			}
			summary.Tokens.Input += data.Usage.InputTokens
			summary.Tokens.Output += data.Usage.OutputTokens
			if data.Usage.CostSource == types.CostSourceUnknown {
				hasUnknownCost = true
			} else {
				runCost := data.RunCostUSD
				if runCost == nil {
					runCost = &data.Usage.CostUSD
				}
				addCost(runCost, data.Usage.CostSource)
			}
		case eventadapters.EventTypeFrameworkCheck:
			var data types.FrameworkCheckData
			if json.Unmarshal(event.Data, &data) != nil {
				continue
			}
			frameworkChecksTotal++
			if data.Result == "ok" {
				frameworkChecksPassed++
			}
		case eventadapters.EventTypeQuestion:
			summary.Questions++
		case eventadapters.EventTypeToolCall:
			var data types.ToolCallData
			if json.Unmarshal(event.Data, &data) != nil {
				continue
			}
			if isWebToolName(data.ToolName) {
				summary.WebCalls++
			}
		case eventadapters.EventTypeGateDecision:
			var data types.GateDecisionData
			if json.Unmarshal(event.Data, &data) != nil {
				continue
			}
			if data.Decision == "deny" {
				summary.DeniedCalls++
			}
		case eventadapters.EventTypeRepair:
			summary.Repairs++
		}
	}
	summary.FrameworkChecks = twoNumbers(frameworkChecksPassed, frameworkChecksTotal)
	switch {
	case hasUnknownCost || costSource == "":
		summary.CostSource = types.CostSourceUnknown
		summary.CostUSD = nil
	case hasCost:
		rounded := math.Round(costUSD*1e8) / 1e8
		summary.CostUSD = &rounded
		summary.CostSource = costSource
	default:
		summary.CostSource = costSource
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
	return strings.Contains(lower, "web") || strings.Contains(lower, "search") || strings.Contains(lower, "fetch")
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
