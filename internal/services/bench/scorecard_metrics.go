package bench

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Fixed numbers of the scorecard (PRD §11.2 and §15).
const (
	latencyTarget              = 15 * time.Minute
	maxCitationChecksPerTask   = 10
	scorecardFirstEmitAttempts = 1
	scorecardSecondsPerMinute  = 60
)

// NewScorecardRate builds a rate; Value is nil when denominator is 0.
func NewScorecardRate(numerator int, denominator int) benchmodels.ScorecardRate {
	rate := benchmodels.ScorecardRate{Numerator: numerator, Denominator: denominator}
	if denominator == 0 {
		return rate
	}
	value := float64(numerator) / float64(denominator)
	rate.Value = &value
	return rate
}

// HiddenRequirementRecalled applies S59's PersonaRecall rule to the intent's fields (lower-cased JSON, no HTML escaping).
func HiddenRequirementRecalled(requirement sharedmodels.HiddenRequirement, intentFields map[string]json.RawMessage) bool {
	for _, fieldName := range requirement.Recall.Fields {
		fieldText := strings.ToLower(string(intentFields[fieldName]))
		if scorecardTextHoldsAnyPhrase(fieldText, requirement.Recall.ContainsAny) {
			return true
		}
	}
	return false
}

// IntentFieldsForRecall encodes the intent without HTML escaping and splits it into its top-level json fields. nil intent → empty map.
func IntentFieldsForRecall(intent *intakemodels.IntentContract) (map[string]json.RawMessage, error) {
	intentFields := map[string]json.RawMessage{}
	if intent == nil {
		return intentFields, nil
	}
	var encodedIntent bytes.Buffer
	encoder := json.NewEncoder(&encodedIntent)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(intent); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(encodedIntent.Bytes(), &intentFields); err != nil {
		return nil, err
	}
	return intentFields, nil
}

// MustCatchGapFound reports whether any Forge gap's text holds one of the gap's keywords (any case).
func MustCatchGapFound(mustCatchGap benchmodels.BenchGap, forgeGaps []researchmodels.Gap) bool {
	for _, forgeGap := range forgeGaps {
		if scorecardTextHoldsAnyPhrase(scorecardForgeGapText(forgeGap), mustCatchGap.Keywords) {
			return true
		}
	}
	return false
}

// ForgeGapMatchesAny reports whether a Forge gap's text holds a keyword of any must-catch gap.
func ForgeGapMatchesAny(forgeGap researchmodels.Gap, mustCatchGaps []benchmodels.BenchGap) bool {
	gapText := scorecardForgeGapText(forgeGap)
	for _, mustCatchGap := range mustCatchGaps {
		if scorecardTextHoldsAnyPhrase(gapText, mustCatchGap.Keywords) {
			return true
		}
	}
	return false
}

// scorecardForgeGapText is what a Forge gap says, lower-cased, ready for keyword matching.
func scorecardForgeGapText(forgeGap researchmodels.Gap) string {
	return strings.ToLower(forgeGap.RequestSays + " " + forgeGap.PracticeSays)
}

// scorecardTextHoldsAnyPhrase reports whether the lower-cased text holds any non-blank phrase (a blank phrase is inside every text, so it is skipped).
func scorecardTextHoldsAnyPhrase(lowerCaseText string, phrases []string) bool {
	for _, phrase := range phrases {
		lowerCasePhrase := strings.ToLower(phrase)
		if strings.TrimSpace(lowerCasePhrase) == "" {
			continue
		}
		if strings.Contains(lowerCaseText, lowerCasePhrase) {
			return true
		}
	}
	return false
}

// CountQuestionEvents counts events of type question.
func CountQuestionEvents(events []types.Event) int {
	questionCount := 0
	for _, event := range events {
		if event.Type == eventadapters.EventTypeQuestion {
			questionCount++
		}
	}
	return questionCount
}

// QuestionIDs lists the question ids of question events, in event order.
func QuestionIDs(events []types.Event) []string {
	ids := []string{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeQuestion {
			continue
		}
		var data types.QuestionData
		if json.Unmarshal(event.Data, &data) != nil || data.QuestionID == "" {
			continue
		}
		ids = append(ids, data.QuestionID)
	}
	return ids
}

// MustAskFindings reports the must_ask slots no question asked and the must_not_ask slots some question asked.
// A follow-up id such as "inputs.followup" counts for slot "inputs".
func MustAskFindings(task *benchmodels.BenchTask, events []types.Event) (missed []string, askedNot []string) {
	if task == nil {
		return nil, nil
	}
	questionIDs := QuestionIDs(events)
	slotAsked := func(slotID string) bool {
		for _, questionID := range questionIDs {
			if questionID == slotID || strings.HasPrefix(questionID, slotID+".") {
				return true
			}
		}
		return false
	}
	for _, slotID := range task.MustAsk {
		if !slotAsked(slotID) {
			missed = append(missed, slotID)
		}
	}
	for _, slotID := range task.MustNotAsk {
		if slotAsked(slotID) {
			askedNot = append(askedNot, slotID)
		}
	}
	return missed, askedNot
}

// EventWallTime returns last At minus first At; false when there are no events.
func EventWallTime(events []types.Event) (time.Duration, bool) {
	if len(events) == 0 {
		return 0, false
	}
	firstEvent := events[0]
	lastEvent := events[len(events)-1]
	return lastEvent.At.Sub(firstEvent.At), true
}

// IsForgeVerified applies R11: a pass verdict and an L4 layer of pass or warn.
func IsForgeVerified(report *verifymodels.VerifyReport) bool {
	if report == nil {
		return false
	}
	if report.Verdict != verifymodels.VerdictPass && report.Verdict != verifymodels.VerdictPassWithWarnings {
		return false
	}
	l4Layer, hasL4 := report.Layers[verifymodels.LayerL4]
	if !hasL4 {
		return false
	}
	return l4Layer.Status == sharedmodels.CheckStatusPass || l4Layer.Status == sharedmodels.CheckStatusWarn
}

// Problems TaskAblationFromEvents can report after ScorecardBlockedUnknownAblationPrefix.
const (
	scorecardAblationUndecodable = "undecodable"
	scorecardAblationConflicting = "conflicting"
	scorecardAblationNoneFound   = "none"
)

// TaskAblationFromEvents returns the ablation named by the ablation_applied events ("" when none) or an error text (R25).
// The error text is what follows "unknown_ablation:": the unknown name, "undecodable" or "conflicting".
func TaskAblationFromEvents(events []types.Event) (name string, problem string) {
	foundName := ""
	for _, event := range events {
		if event.Type != eventadapters.EventTypeAblationApplied {
			continue
		}
		var data types.AblationAppliedData
		if err := json.Unmarshal(event.Data, &data); err != nil || data.Ablation == "" {
			return "", scorecardAblationUndecodable
		}
		if _, known := shared.FindAblation(data.Ablation); !known {
			return "", data.Ablation
		}
		if foundName != "" && foundName != data.Ablation {
			return "", scorecardAblationConflicting
		}
		foundName = data.Ablation
	}
	return foundName, ""
}

// IsForgeVerifiedForAblation applies R26 and returns the basis ("" when not verified). An l1-only task is verified
// on its own mandatory layers; every other task uses S66 R11 (IsForgeVerified).
func IsForgeVerifiedForAblation(report *verifymodels.VerifyReport, ablation string) (verified bool, basis string) {
	if ablation != benchmodels.AblationL1Only {
		if !IsForgeVerified(report) {
			return false, ""
		}
		return true, benchmodels.VerifiedBasisFullLadder
	}
	if !isL1OnlyReportPassing(report) || !hasOnlyLayersUpToL1(report.MandatoryLayers) {
		return false, ""
	}
	return true, benchmodels.VerifiedBasisAblatedMandatory
}

// hasOnlyLayersUpToL1 reports whether the mandatory layers are not empty and are all L0 or L1.
func hasOnlyLayersUpToL1(mandatoryLayers []string) bool {
	if len(mandatoryLayers) == 0 {
		return false
	}
	for _, layer := range mandatoryLayers {
		if layer != verifymodels.LayerL0 && layer != verifymodels.LayerL1 {
			return false
		}
	}
	return true
}

// CommonAblation returns the shared ablation of the scored tasks, "mixed" when they differ, "" when none has one.
func CommonAblation(tasks []benchmodels.ScorecardTask) string {
	common := ""
	seenScoredTask := false
	for _, task := range tasks {
		if task.Status != benchmodels.ScorecardTaskScored {
			continue
		}
		if seenScoredTask && task.Ablation != common {
			return benchmodels.AblationMixed
		}
		common = task.Ablation
		seenScoredTask = true
	}
	return common
}

// scorecardSums holds the running totals of the headline while it is built.
type scorecardSums struct {
	recalled, hiddenRequirements, questions                             int
	foundGaps, mustCatchGaps, matchedGaps, forgeMustGaps                int
	supportedClaims, checkedClaims, validVariants, variants             int
	verified, oracleSuccess, oracleTasks, falsePass, verifiedWithOracle int
	easyTasks, easyWithinTarget                                         int
	totalCost, totalLegacyCost, totalWallMinutes, maxWallMinutes        float64
	unknownCostTokens                                                   int
	costQuality                                                         sharedmodels.CostQuality
}

// BuildScorecardHeadline sums scored tasks (blocked rows are ignored).
func BuildScorecardHeadline(tasks []benchmodels.ScorecardTask) benchmodels.ScorecardHeadline {
	sums := scorecardSums{}
	headline := benchmodels.ScorecardHeadline{}
	for _, task := range tasks {
		if task.Status != benchmodels.ScorecardTaskScored {
			continue
		}
		headline.TasksScored++
		scorecardAddTaskToSums(&sums, task)
	}
	headline.Ablation = CommonAblation(tasks)
	return fillHeadlineFromSums(headline, sums)
}

// scorecardAddTaskToSums adds one scored task's numbers to the totals.
func scorecardAddTaskToSums(sums *scorecardSums, task benchmodels.ScorecardTask) {
	sums.recalled += task.HiddenRequirementRecall.Numerator
	sums.hiddenRequirements += task.HiddenRequirementRecall.Denominator
	sums.questions += task.QuestionsAsked
	sums.foundGaps += task.GapRecall.Numerator
	sums.mustCatchGaps += task.GapRecall.Denominator
	sums.matchedGaps += task.GapPrecision.Numerator
	sums.forgeMustGaps += task.GapPrecision.Denominator
	sums.supportedClaims += task.CitationSupport.Numerator
	sums.checkedClaims += task.CitationSupport.Denominator
	sums.validVariants += task.SpecValidity.Numerator
	sums.variants += task.SpecValidity.Denominator
	addVerdictsToSums(sums, task)
	sums.totalCost += task.CostUSD
	sums.totalLegacyCost += task.LegacyCostUSD
	sums.unknownCostTokens += task.UnknownCostTokens
	sums.costQuality = shared.MergeCostQuality(sums.costQuality, task.CostQuality)
	wallMinutes := task.WallSeconds / scorecardSecondsPerMinute
	sums.totalWallMinutes += wallMinutes
	if wallMinutes > sums.maxWallMinutes {
		sums.maxWallMinutes = wallMinutes
	}
	if task.Difficulty == benchmodels.BenchDifficultyEasy {
		sums.easyTasks++
		if task.WithinLatencyTarget {
			sums.easyWithinTarget++
		}
	}
}

// addVerdictsToSums adds the verified, oracle and false-pass counts of one task.
func addVerdictsToSums(sums *scorecardSums, task benchmodels.ScorecardTask) {
	hasOracleChecks := task.OracleChecks.Denominator > 0
	if task.Verified {
		sums.verified++
		if hasOracleChecks {
			sums.verifiedWithOracle++
		}
	}
	if hasOracleChecks {
		sums.oracleTasks++
		if task.OracleSuccess {
			sums.oracleSuccess++
		}
	}
	if task.FalsePass {
		sums.falsePass++
	}
}

// fillHeadlineFromSums turns the totals into rates and means.
func fillHeadlineFromSums(headline benchmodels.ScorecardHeadline, sums scorecardSums) benchmodels.ScorecardHeadline {
	headline.HiddenRequirementRecall = NewScorecardRate(sums.recalled, sums.hiddenRequirements)
	headline.QuestionEfficiency = NewScorecardRate(sums.recalled, sums.questions)
	headline.GapRecall = NewScorecardRate(sums.foundGaps, sums.mustCatchGaps)
	headline.GapPrecision = NewScorecardRate(sums.matchedGaps, sums.forgeMustGaps)
	headline.CitationSupportRate = NewScorecardRate(sums.supportedClaims, sums.checkedClaims)
	headline.SpecValidityRate = NewScorecardRate(sums.validVariants, sums.variants)
	headline.VerifiedRate = NewScorecardRate(sums.verified, headline.TasksScored)
	headline.OracleSuccessRate = NewScorecardRate(sums.oracleSuccess, sums.oracleTasks)
	headline.FalsePassRate = NewScorecardRate(sums.falsePass, sums.verifiedWithOracle)
	headline.LatencyTargetMetRate = NewScorecardRate(sums.easyWithinTarget, sums.easyTasks)
	headline.TotalCostUSD = sums.totalCost
	headline.LegacyCostUSD = sums.totalLegacyCost
	headline.UnknownCostTokens = sums.unknownCostTokens
	headline.CostQuality = sums.costQuality
	headline.MaxWallMinutes = sums.maxWallMinutes
	if headline.TasksScored > 0 {
		headline.MeanCostUSD = sums.totalCost / float64(headline.TasksScored)
		headline.MeanWallMinutes = sums.totalWallMinutes / float64(headline.TasksScored)
	}
	return headline
}
