package simulate

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/types"
)

// The kinds of ledger rule the grammar of S44 §4.3 recognises.
const (
	LedgerRuleAtMostPerDay      = "at_most_per_day"
	LedgerRuleAtMostPerWeekday  = "at_most_per_weekday"
	LedgerRuleAtMostPerWeek     = "at_most_per_week"
	LedgerRuleExactlyPerDay     = "exactly_per_day"
	LedgerRuleExactlyPerWeekday = "exactly_per_weekday"
	LedgerRuleExactlyOnWeekdays = "exactly_on_weekdays"
	LedgerRuleExactlyInTotal    = "exactly_in_total"
	LedgerRuleNoneOnWeekends    = "none_on_weekends"
	LedgerRuleByLocalTime       = "by_local_time"
)

// How the harness reports a run that stopped at a write which may already have happened.
const (
	unresolvedWriteReason    = "unresolved"
	unresolvedWriteErrorName = "IdempotencyError"
)

// Limits and fixed texts of the ledger grammar.
const (
	maxLedgerRuleCount  = 10000
	ledgerDayLayout     = "Mon 02 Jan"
	ledgerClockLayout   = "15:04"
	ledgerClauseJoiner  = " and "
	ledgerObservedJoint = "; "
	ledgerDaysPerWeek   = 7
)

// ledgerRulePattern ties one compiled whole-clause pattern to the rule kind it recognises.
// The count is always the first group; for "by HH:MM" the groups are the hour and the minute.
type ledgerRulePattern struct {
	kind    string
	pattern *regexp.Regexp
}

// ledgerRulePatterns are built once and never changed. "(?: [a-z'-]+)*" is the ignored noun ("posts").
var ledgerRulePatterns = []ledgerRulePattern{
	{kind: LedgerRuleAtMostPerDay, pattern: regexp.MustCompile(`^at most ([0-9]+)(?: [a-z'-]+)* per day$`)},
	{kind: LedgerRuleAtMostPerWeekday, pattern: regexp.MustCompile(`^at most ([0-9]+)(?: [a-z'-]+)* per weekday$`)},
	{kind: LedgerRuleAtMostPerWeek, pattern: regexp.MustCompile(`^at most ([0-9]+)(?: [a-z'-]+)* per week$`)},
	{kind: LedgerRuleExactlyPerDay, pattern: regexp.MustCompile(`^exactly ([0-9]+)(?: [a-z'-]+)* per day$`)},
	{kind: LedgerRuleExactlyPerWeekday, pattern: regexp.MustCompile(`^exactly ([0-9]+)(?: [a-z'-]+)* per weekday$`)},
	{kind: LedgerRuleExactlyOnWeekdays, pattern: regexp.MustCompile(`^exactly ([0-9]+)(?: [a-z'-]+)* on weekdays$`)},
	{kind: LedgerRuleExactlyInTotal, pattern: regexp.MustCompile(`^exactly ([0-9]+)(?: [a-z'-]+)* (?:in total|in the window)$`)},
	{kind: LedgerRuleNoneOnWeekends, pattern: regexp.MustCompile(`^(?:no|0|never)(?: [a-z'-]+)* on weekends?$`)},
	{kind: LedgerRuleByLocalTime, pattern: regexp.MustCompile(`^(?:[a-z'-]+ )*by ([01][0-9]|2[0-3]):([0-5][0-9])(?: local)?$`)},
}

// ParseLedgerRules returns the rules of a text, or false when any clause is not recognised.
func ParseLedgerRules(text string) ([]types.LedgerRule, bool) {
	normalizedText := normalizeLedgerText(text)
	if normalizedText == "" {
		return nil, false
	}
	rules := []types.LedgerRule{}
	for _, clause := range strings.Split(normalizedText, ledgerClauseJoiner) {
		rule, recognised := parseLedgerClause(clause)
		if !recognised {
			return nil, false
		}
		rules = append(rules, rule)
	}
	return rules, true
}

// normalizeLedgerText lower-cases the text, writes "≤" and "no more than" as "at most" and collapses whitespace.
func normalizeLedgerText(text string) string {
	lowerText := strings.ToLower(text)
	lowerText = strings.ReplaceAll(lowerText, "≤", " at most ")
	lowerText = strings.ReplaceAll(lowerText, "no more than", "at most")
	return strings.Join(strings.FieldsFunc(lowerText, unicode.IsSpace), " ")
}

// parseLedgerClause recognises one clause; it must match exactly one pattern.
func parseLedgerClause(clause string) (types.LedgerRule, bool) {
	matchedRules := []types.LedgerRule{}
	for _, rulePattern := range ledgerRulePatterns {
		groups := rulePattern.pattern.FindStringSubmatch(clause)
		if groups == nil {
			continue
		}
		rule, isValid := buildLedgerRule(rulePattern.kind, groups)
		if isValid {
			matchedRules = append(matchedRules, rule)
		}
	}
	if len(matchedRules) != 1 {
		return types.LedgerRule{}, false
	}
	return matchedRules[0], true
}

// buildLedgerRule turns the matched groups into a rule; a count over 10000 or with a leading zero is refused.
func buildLedgerRule(kind string, groups []string) (types.LedgerRule, bool) {
	if kind == LedgerRuleNoneOnWeekends {
		return types.LedgerRule{Kind: kind}, true
	}
	if kind == LedgerRuleByLocalTime {
		hour, hourError := strconv.Atoi(groups[1])
		minute, minuteError := strconv.Atoi(groups[2])
		return types.LedgerRule{Kind: kind, Hour: hour, Minute: minute}, hourError == nil && minuteError == nil
	}
	count, err := strconv.Atoi(groups[1])
	if err != nil || count > maxLedgerRuleCount || strconv.Itoa(count) != groups[1] {
		return types.LedgerRule{}, false
	}
	return types.LedgerRule{Kind: kind, Count: count}, true
}

// EvaluateLedgerRules checks every rule over the entries; the first failing rule decides the message.
func EvaluateLedgerRules(rules []types.LedgerRule, entries []verifymodels.LedgerEntry, window types.SimulationWindow) types.LedgerRuleOutcome {
	localDays := countEntriesPerLocalDay(entries, window)
	outcome := types.LedgerRuleOutcome{Status: sharedmodels.CheckStatusPass}
	observedParts := []string{}
	for _, rule := range rules {
		observed, message := evaluateLedgerRule(rule, entries, localDays, window)
		observedParts = append(observedParts, observed)
		if message != "" && outcome.Status == sharedmodels.CheckStatusPass {
			outcome.Status = sharedmodels.CheckStatusFail
			outcome.Message = message
		}
	}
	outcome.Observed = strings.Join(observedParts, ledgerObservedJoint)
	return outcome
}

// evaluateLedgerRule checks one rule and returns what it saw and the first violation ("" when it passes).
func evaluateLedgerRule(rule types.LedgerRule, entries []verifymodels.LedgerEntry, localDays []ledgerLocalDay, window types.SimulationWindow) (string, string) {
	switch rule.Kind {
	case LedgerRuleAtMostPerDay:
		return checkLedgerLocalDays(localDays, rule.Count, false, false, "day")
	case LedgerRuleAtMostPerWeekday:
		return checkLedgerLocalDays(localDays, rule.Count, true, false, "weekday")
	case LedgerRuleExactlyPerDay:
		return checkLedgerLocalDays(localDays, rule.Count, false, true, "day")
	case LedgerRuleExactlyPerWeekday:
		return checkLedgerLocalDays(localDays, rule.Count, true, true, "weekday")
	case LedgerRuleAtMostPerWeek:
		return checkWeekBlocks(entries, window, rule.Count)
	case LedgerRuleExactlyOnWeekdays:
		return checkLedgerTotal(countLedgerWeekdayEntries(localDays), rule.Count, "on weekdays")
	case LedgerRuleExactlyInTotal:
		return checkLedgerTotal(len(entries), rule.Count, "in total")
	case LedgerRuleNoneOnWeekends:
		return checkNoWeekendEntries(localDays)
	case LedgerRuleByLocalTime:
		return checkLatestLocalTime(entries, window, rule.Hour, rule.Minute)
	}
	return "", "unknown ledger rule " + rule.Kind
}

// ledgerLocalDay is one local calendar day of the window and how many entries fall on it.
type ledgerLocalDay struct {
	Start     time.Time // local midnight
	IsWhole   bool      // the whole day lies inside (start, end]
	IsWeekday bool      // Monday to Friday
	Count     int
}

// countEntriesPerLocalDay lists every local day the window touches, in order, with its entry count.
// Days are stepped with time.Date, so a 23- or 25-hour DST day is still one day.
func countEntriesPerLocalDay(entries []verifymodels.LedgerEntry, window types.SimulationWindow) []ledgerLocalDay {
	location := simulationWindowLocation(window)
	countsByDate := map[string]int{}
	for _, entry := range entries {
		countsByDate[entry.At.In(location).Format(time.DateOnly)]++
	}
	localStart := window.Start.In(location)
	day := time.Date(localStart.Year(), localStart.Month(), localStart.Day(), 0, 0, 0, 0, location)
	localDays := []ledgerLocalDay{}
	for !day.After(window.End) {
		nextDay := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, location)
		localDays = append(localDays, ledgerLocalDay{
			Start:     day,
			IsWhole:   !day.Before(window.Start) && !nextDay.After(window.End),
			IsWeekday: isLedgerWeekday(day.Weekday()),
			Count:     countsByDate[day.Format(time.DateOnly)],
		})
		day = nextDay
	}
	return localDays
}

// checkLedgerLocalDays checks "at most" or "exactly" N per day (or per weekday). "Exactly" holds whole days to N and
// partial days to at most N.
func checkLedgerLocalDays(localDays []ledgerLocalDay, count int, weekdaysOnly bool, exactly bool, period string) (string, string) {
	highest, lowest, firstMessage := 0, -1, ""
	for _, localDay := range localDays {
		if weekdaysOnly && !localDay.IsWeekday {
			continue
		}
		highest = max(highest, localDay.Count)
		if localDay.IsWhole && (lowest < 0 || localDay.Count < lowest) {
			lowest = localDay.Count
		}
		if firstMessage == "" {
			firstMessage = ledgerDayViolation(localDay, count, exactly)
		}
	}
	if exactly {
		return fmt.Sprintf("min %d max %d per %s", max(lowest, 0), highest, period), firstMessage
	}
	return fmt.Sprintf("max %d per %s", highest, period), firstMessage
}

// ledgerDayViolation returns the message of a day that breaks the count, or "" when the day is fine.
func ledgerDayViolation(localDay ledgerLocalDay, count int, exactly bool) string {
	mustBeExact := exactly && localDay.IsWhole
	if localDay.Count > count || (mustBeExact && localDay.Count != count) {
		return ledgerDayViolationMessage(localDay, count, mustBeExact)
	}
	return ""
}

// ledgerDayViolationMessage is "Sat 28 Nov has 2 entries (expected 0)" or "(expected at most 1)".
func ledgerDayViolationMessage(localDay ledgerLocalDay, count int, mustBeExact bool) string {
	expected := fmt.Sprintf("at most %d", count)
	if mustBeExact || count == 0 {
		expected = strconv.Itoa(count)
	}
	return fmt.Sprintf("%s has %s (expected %s)", localDay.Start.Format(ledgerDayLayout), describeEntryCount(localDay.Count), expected)
}

// checkWeekBlocks checks "at most N per week" over 7-day blocks (start + k·7d, start + (k+1)·7d].
func checkWeekBlocks(entries []verifymodels.LedgerEntry, window types.SimulationWindow, count int) (string, string) {
	week := ledgerDaysPerWeek * 24 * time.Hour
	countsByBlock := map[int]int{}
	for _, entry := range entries {
		blockIndex := max(int((entry.At.Sub(window.Start)-1)/week), 0)
		countsByBlock[blockIndex]++
	}
	blockIndexes := []int{}
	for blockIndex := range countsByBlock {
		blockIndexes = append(blockIndexes, blockIndex)
	}
	sort.Ints(blockIndexes)
	highest, firstMessage := 0, ""
	for _, blockIndex := range blockIndexes {
		blockCount := countsByBlock[blockIndex]
		highest = max(highest, blockCount)
		if blockCount > count && firstMessage == "" {
			blockStart := window.Start.Add(time.Duration(blockIndex) * week).In(simulationWindowLocation(window))
			firstMessage = fmt.Sprintf("the week from %s has %s (expected at most %d)", blockStart.Format(ledgerDayLayout), describeEntryCount(blockCount), count)
		}
	}
	return fmt.Sprintf("max %d per week", highest), firstMessage
}

// countLedgerWeekdayEntries adds up the entries on Monday to Friday local days.
func countLedgerWeekdayEntries(localDays []ledgerLocalDay) int {
	total := 0
	for _, localDay := range localDays {
		if localDay.IsWeekday {
			total += localDay.Count
		}
	}
	return total
}

// checkLedgerTotal checks that a count is exactly the expected number.
func checkLedgerTotal(found int, expected int, scope string) (string, string) {
	observed := fmt.Sprintf("%d %s", found, scope)
	if found == expected {
		return observed, ""
	}
	return observed, fmt.Sprintf("%s %s (expected %d)", describeEntryCount(found), scope, expected)
}

// checkNoWeekendEntries fails on the first local Saturday or Sunday that holds an entry.
func checkNoWeekendEntries(localDays []ledgerLocalDay) (string, string) {
	weekendTotal, firstMessage := 0, ""
	for _, localDay := range localDays {
		if localDay.IsWeekday || localDay.Count == 0 {
			continue
		}
		weekendTotal += localDay.Count
		if firstMessage == "" {
			firstMessage = ledgerDayViolationMessage(localDay, 0, true)
		}
	}
	return fmt.Sprintf("%d on weekends", weekendTotal), firstMessage
}

// checkLatestLocalTime checks that no entry's local time of day is after HH:MM.
func checkLatestLocalTime(entries []verifymodels.LedgerEntry, window types.SimulationWindow, hour int, minute int) (string, string) {
	limitSeconds := hour*3600 + minute*60
	latestSeconds, firstMessage := -1, ""
	for _, entry := range entries {
		localTime := entry.At.In(simulationWindowLocation(window))
		secondsOfDay := localTime.Hour()*3600 + localTime.Minute()*60 + localTime.Second()
		latestSeconds = max(latestSeconds, secondsOfDay)
		if secondsOfDay > limitSeconds && firstMessage == "" {
			firstMessage = fmt.Sprintf("%s %s is after %02d:%02d", localTime.Format(ledgerDayLayout), localTime.Format(ledgerClockLayout), hour, minute)
		}
	}
	if latestSeconds < 0 {
		return "no entries", firstMessage
	}
	return fmt.Sprintf("latest %02d:%02d", latestSeconds/3600, latestSeconds%3600/60), firstMessage
}

// describeEntryCount is "1 entry" or "<n> entries".
func describeEntryCount(count int) string {
	if count == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", count)
}

// isLedgerWeekday reports whether the day is Monday to Friday.
func isLedgerWeekday(weekday time.Weekday) bool {
	return weekday != time.Saturday && weekday != time.Sunday
}

// simulationWindowLocation is the window's zone, or UTC when none is set.
func simulationWindowLocation(window types.SimulationWindow) *time.Location {
	if window.Location == nil {
		return time.UTC
	}
	return window.Location
}

// Fixed texts and limits of the simulation assertions.
const (
	ledgerVerifyPrefix           = "ledger:"
	unrecognisedLedgerAssertion  = "not a recognised ledger assertion"
	maxAssertionMessageRunes     = 200
	maxKeyRunesInMessage         = 16
	maxFailureGroupsInMessage    = 3
	constraintAssertionPrefix    = "constraint_"
	nodeVerifyAssertionPrefix    = "node_"
	simulationEllipsis           = "…"
	missingNotifyConnectorReason = "there are failures but no notify connector (on_error.notify or failure_policy.notify needs a scheme like slack:#ops)"
)

// notifyConnectorPattern is what the text before ":" of a notify target must look like to name a connector.
var notifyConnectorPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// simulationAssertionInputs is everything the ledger assertions of one run look at.
type simulationAssertionInputs struct {
	spec            *designmodels.WorkflowSpec
	intent          *intakemodels.IntentContract
	outputs         *verifymodels.SimulationOutputs
	window          types.SimulationWindow
	notifyConnector string // "" when there is none
	secretValues    []string
	explicitWindow  bool // the user chose the window, so it was not moved to a planned run (D58)
	plannedFires    int  // what the schedule plans in the window; -1 when the trigger has no schedule to count
}

// buildLedgerAssertions evaluates the built-in assertions, then every simulated-clock criterion, recognised
// constraint and `ledger:` verify entry, in that order.
func buildLedgerAssertions(inputs simulationAssertionInputs) []verifymodels.LedgerAssertionResult {
	assertions := evaluateBuiltInAssertions(inputs)
	assertions = append(assertions, evaluateCriterionAssertions(inputs)...)
	assertions = append(assertions, evaluateConstraintAssertions(inputs)...)
	assertions = append(assertions, evaluateNodeVerifyAssertions(inputs)...)
	return assertions
}

// evaluateBuiltInAssertions runs the four checks every simulation has: runs succeed, no duplicates, no lost items,
// failures notified.
func evaluateBuiltInAssertions(inputs simulationAssertionInputs) []verifymodels.LedgerAssertionResult {
	outputs := inputs.outputs
	return []verifymodels.LedgerAssertionResult{
		checkRunsSucceed(outputs.Summary, inputs.explicitWindow),
		checkNoDuplicateEffects(outputs, build.SecretTextsInJSON(inputs.secretValues)),
		checkNoLostItems(outputs, inputs.plannedFires),
		checkFailuresNotified(outputs, inputs.notifyConnector),
	}
}

// checkRunsSucceed fails when no planned run worked, or when one failed for a reason of its own. It reads the counts
// and the failures, not the summary's status, so a wrong "completed" does not pass. It names the first problem's step.
func checkRunsSucceed(summary verifymodels.SimulationSummary, explicitWindow bool) verifymodels.LedgerAssertionResult {
	result := verifymodels.LedgerAssertionResult{
		ID: verifymodels.AssertionRunsSucceed, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass,
		Text: "every planned run worked, except the runs an injected fault made fail", Observed: fmt.Sprintf("%d of %d runs worked", summary.Fires.Succeeded, summary.Fires.Planned),
	}
	if plannedRunsFailed(summary) {
		result.Status = sharedmodels.CheckStatusFail
		result.Message = describeFailedRuns(summary, explicitWindow)
		if problems := failuresToExplain(summary.Failures); len(problems) > 0 {
			result.NodeID = problems[0].NodeID
		}
	}
	return result
}

// plannedRunsFailed reports whether the simulation failed: no planned run worked, or a run failed for a reason of its
// own. A failed run that the summary counts but does not list has no known fault, so it counts too.
func plannedRunsFailed(summary verifymodels.SimulationSummary) bool {
	if summary.Fires.Succeeded == 0 || summary.Fires.Failed > len(summary.Failures) {
		return true
	}
	return len(failuresWithOwnReason(summary.Failures)) > 0
}

// failuresWithOwnReason keeps the failures that no injected fault caused.
func failuresWithOwnReason(failures []verifymodels.SimulationFailure) []verifymodels.SimulationFailure {
	ownFailures := []verifymodels.SimulationFailure{}
	for _, failure := range failures {
		if !isCausedByInjectedFault(failure) {
			ownFailures = append(ownFailures, failure)
		}
	}
	return ownFailures
}

// isCausedByInjectedFault reports whether the injected fault itself caused the failure: the step that failed is the step
// that got the fault, and its error is the injected one. The harness's label alone is not enough.
func isCausedByInjectedFault(failure verifymodels.SimulationFailure) bool {
	if !failure.FaultInjected || failure.Fault == nil || failure.Fault.NodeID != failure.NodeID {
		return false
	}
	if failure.Fault.Kind == verifymodels.FaultKindKill {
		return isStopAtUnsafeWrite(failure)
	}
	if failure.Fault.Kind == verifymodels.FaultKindTimeout && isStopAtUnsafeWrite(failure) {
		return true
	}
	return failure.Fault.Message != "" && strings.Contains(failure.Message, failure.Fault.Message)
}

// isStopAtUnsafeWrite reports whether a kill or a timeout hit a write with replay "unsafe" and the resumed or retried
// run stopped on purpose at that same write, so that nothing is sent twice (D41, D57).
func isStopAtUnsafeWrite(failure verifymodels.SimulationFailure) bool {
	key := failure.Fault.IdempotencyKey
	if failure.Fault.Replay != designmodels.NodeReplayUnsafe || key == "" || failure.Reason != unresolvedWriteReason {
		return false
	}
	return strings.HasPrefix(failure.Message, unresolvedWriteErrorName) && strings.Contains(failure.Message, `"`+key+`"`)
}

// failuresToExplain is the failures with a reason of their own; when a fault caused every failure it is all of them.
func failuresToExplain(failures []verifymodels.SimulationFailure) []verifymodels.SimulationFailure {
	ownFailures := failuresWithOwnReason(failures)
	if len(ownFailures) == 0 {
		return failures
	}
	return ownFailures
}

// simulationFailureGroup is the runs that failed at the same step with the same code and text.
type simulationFailureGroup struct {
	nodeID    string
	errorCode string
	text      string
	runCount  int
}

// describeFailedRuns is "Failed: 0 of 24 runs worked. First problem: step `fetch`: timeout: no answer. 24 runs failed
// for the same reason." Every other reason follows as "Next problem", at most three reasons in all. Runs that a fault
// made fail are counted on their own, so the numbers add up.
func describeFailedRuns(summary verifymodels.SimulationSummary, explicitWindow bool) string {
	sentences := []string{fmt.Sprintf("Failed: %d of %d runs worked.", summary.Fires.Succeeded, summary.Fires.Planned)}
	if summary.Fires.Planned == 0 {
		return sentences[0] + " No run was planned in this time window, so nothing was tested." + longerWindowAdvice(explicitWindow)
	}
	problems := failuresToExplain(summary.Failures)
	groups := groupEqualFailures(problems)
	for index, group := range groups {
		if index == maxFailureGroupsInMessage {
			sentences = append(sentences, fmt.Sprintf("%d more problems are in %s.", len(groups)-index, verifymodels.SimulationSummaryFileName))
			break
		}
		label := "Next problem: "
		if index == 0 {
			label = "First problem: "
		}
		sentences = append(sentences, label+describeFailureGroup(group))
	}
	if faultedCount := len(summary.Failures) - len(problems); faultedCount > 0 {
		sentences = append(sentences, describeFaultedRuns(faultedCount))
	}
	if summary.Fires.WaitingApproval > 0 {
		sentences = append(sentences, fmt.Sprintf("Runs that waited for an approval nobody gave: %d.", summary.Fires.WaitingApproval))
	}
	return strings.Join(sentences, " ")
}

// longerWindowAdvice tells the user who chose the window to use a longer one; a default window already looked ahead.
func longerWindowAdvice(explicitWindow bool) string {
	if !explicitWindow {
		return ""
	}
	return " Use a longer window that holds a planned run (the window of run_simulation)."
}

// describeFaultedRuns is "An injected fault made 3 more runs fail."
func describeFaultedRuns(runCount int) string {
	if runCount == 1 {
		return "An injected fault made 1 more run fail."
	}
	return fmt.Sprintf("An injected fault made %d more runs fail.", runCount)
}

// groupEqualFailures groups the failures by step, code and text, in order of first use.
func groupEqualFailures(failures []verifymodels.SimulationFailure) []simulationFailureGroup {
	groups := []simulationFailureGroup{}
	for _, failure := range failures {
		groupIndex := findFailureGroup(groups, failure)
		if groupIndex < 0 {
			groups = append(groups, simulationFailureGroup{nodeID: failure.NodeID, errorCode: failureCode(failure), text: failure.Message, runCount: 1})
			continue
		}
		groups[groupIndex].runCount++
	}
	return groups
}

// findFailureGroup returns the index of the group a failure belongs to, or -1.
func findFailureGroup(groups []simulationFailureGroup, failure verifymodels.SimulationFailure) int {
	for index, group := range groups {
		if group.nodeID == failure.NodeID && group.errorCode == failureCode(failure) && group.text == failure.Message {
			return index
		}
	}
	return -1
}

// failureCode is the step's own error code, else the harness's reason for the failure.
func failureCode(failure verifymodels.SimulationFailure) string {
	if failure.ErrorCode != "" {
		return failure.ErrorCode
	}
	return failure.Reason
}

// describeFailureGroup is "step `fetch`: timeout: no answer." and, for more than one run, how many failed that way.
func describeFailureGroup(group simulationFailureGroup) string {
	parts := []string{}
	if group.nodeID != "" {
		parts = append(parts, "step `"+group.nodeID+"`")
	}
	parts = append(parts, group.errorCode)
	if strings.TrimSpace(group.text) != "" {
		parts = append(parts, strings.TrimRight(group.text, ". "))
	}
	problem := cleanSimulationNoteText(strings.Join(parts, ": ")) + "."
	if group.runCount == 1 {
		return problem
	}
	return fmt.Sprintf("%s %d runs failed for the same reason.", problem, group.runCount)
}

// checkNoDuplicateEffects fails when a key is on two entries (D05: even a replay-safe repeat), or an entry has no key.
func checkNoDuplicateEffects(outputs *verifymodels.SimulationOutputs, secretTexts []string) verifymodels.LedgerAssertionResult {
	duplicateKeys := findDuplicateLedgerKeys(outputs.Ledger)
	duplicateCount := max(len(duplicateKeys), len(outputs.Summary.Ledger.DuplicateKeys))
	keylessCount := countEntriesWithoutKey(outputs)
	result := verifymodels.LedgerAssertionResult{
		ID: verifymodels.AssertionNoDuplicateEffects, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass,
		Text: "no idempotency key appears twice in the ledger", Observed: fmt.Sprintf("%d duplicate keys", duplicateCount),
	}
	switch {
	case len(duplicateKeys) > 0:
		result.Message = duplicateKeyMessage(outputs.Ledger, duplicateKeys[0], secretTexts)
	case keylessCount > 0:
		result.Message = fmt.Sprintf("%s without an idempotency key", describeEntryCount(keylessCount))
	case duplicateCount > 0:
		result.Message = fmt.Sprintf("the harness reported duplicate key %s", shortenLedgerText(build.RedactSecretValues(outputs.Summary.Ledger.DuplicateKeys[0], secretTexts), maxKeyRunesInMessage))
	}
	if result.Message != "" {
		result.Status = sharedmodels.CheckStatusFail
		result.Message = shortenLedgerText(result.Message, maxAssertionMessageRunes)
	}
	return result
}

// findDuplicateLedgerKeys returns every non-blank key used by more than one entry, in order of first use.
func findDuplicateLedgerKeys(entries []verifymodels.LedgerEntry) []string {
	countsByKey := map[string]int{}
	duplicateKeys := []string{}
	for _, entry := range entries {
		if strings.TrimSpace(entry.IdempotencyKey) == "" {
			continue
		}
		countsByKey[entry.IdempotencyKey]++
		if countsByKey[entry.IdempotencyKey] == 2 {
			duplicateKeys = append(duplicateKeys, entry.IdempotencyKey)
		}
	}
	return duplicateKeys
}

// countEntriesWithoutKey counts blank keys, or takes the summary's count when that is larger.
func countEntriesWithoutKey(outputs *verifymodels.SimulationOutputs) int {
	keylessCount := 0
	for _, entry := range outputs.Ledger {
		if strings.TrimSpace(entry.IdempotencyKey) == "" {
			keylessCount++
		}
	}
	return max(keylessCount, outputs.Summary.Ledger.EntriesWithoutKey)
}

// duplicateKeyMessage is "key 5f0c… appears 2 times (nodes publish)". A key that is a .env value is hidden whole before it
// is shortened, so no start of it is left.
func duplicateKeyMessage(entries []verifymodels.LedgerEntry, key string, secretTexts []string) string {
	appearances := 0
	nodeIDs := []string{}
	for _, entry := range entries {
		if entry.IdempotencyKey != key {
			continue
		}
		appearances++
		if !ledgerListContains(nodeIDs, entry.NodeID) {
			nodeIDs = append(nodeIDs, entry.NodeID)
		}
	}
	sort.Strings(nodeIDs)
	return fmt.Sprintf("key %s appears %d times (nodes %s)", shortenLedgerText(build.RedactSecretValues(key, secretTexts), maxKeyRunesInMessage), appearances, strings.Join(nodeIDs, ", "))
}

// checkNoLostItems fails when the fire counts do not add up, do not match the schedule or the transcript, or a planned
// fire has no finished event. plannedFires is -1 when the trigger has no schedule to count (a webhook).
func checkNoLostItems(outputs *verifymodels.SimulationOutputs, plannedFires int) verifymodels.LedgerAssertionResult {
	fires := outputs.Summary.Fires
	finishedFires := findFinishedFires(outputs.Transcript)
	result := verifymodels.LedgerAssertionResult{
		ID: verifymodels.AssertionNoLostItems, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass,
		Text: "every planned fire finished", Observed: fmt.Sprintf("%d/%d fires finished", countFinishedFires(finishedFires, fires.Planned), fires.Planned),
	}
	if fires.Planned != fires.Succeeded+fires.Failed {
		result.Status = sharedmodels.CheckStatusFail
		result.Message = fmt.Sprintf("%d fires planned but %d succeeded and %d failed", fires.Planned, fires.Succeeded, fires.Failed)
		return result
	}
	for fire := 1; fire <= fires.Planned; fire++ {
		if _, finished := finishedFires[fire]; !finished {
			result.Status = sharedmodels.CheckStatusFail
			result.Message = fmt.Sprintf("fire %d has no finished event", fire)
			return result
		}
	}
	if message := describeCountDisagreement(fires, finishedFires, plannedFires); message != "" {
		result.Status = sharedmodels.CheckStatusFail
		result.Message = message
	}
	return result
}

// describeCountDisagreement says where summary.json disagrees with the finished events of the transcript or with the
// schedule, or returns "" when it does not.
func describeCountDisagreement(fires verifymodels.SimulationFireCounts, finishedFires map[int]string, plannedFires int) string {
	succeededInTranscript, failedInTranscript := countFinishedStatuses(finishedFires)
	if succeededInTranscript != fires.Succeeded || failedInTranscript != fires.Failed {
		return fmt.Sprintf("%s shows %d runs that worked and %d that failed, but %s says %d and %d",
			verifymodels.SimulationTranscriptFileName, succeededInTranscript, failedInTranscript, verifymodels.SimulationSummaryFileName, fires.Succeeded, fires.Failed)
	}
	if plannedFires >= 0 && fires.Planned != plannedFires {
		return fmt.Sprintf("%s says %d runs were planned, but the schedule has %d in this window", verifymodels.SimulationSummaryFileName, fires.Planned, plannedFires)
	}
	return ""
}

// countFinishedStatuses counts the finished fires that succeeded and those that failed.
func countFinishedStatuses(finishedFires map[int]string) (succeeded int, failed int) {
	for _, status := range finishedFires {
		if status == verifymodels.FireStatusSucceeded {
			succeeded++
		}
		if status == verifymodels.FireStatusFailed {
			failed++
		}
	}
	return succeeded, failed
}

// findFinishedFires returns the status of the fires with a readable fire_finished event that succeeded or failed.
// An event whose data cannot be read does not count (fail closed); a retried fire counts once, with its last status.
func findFinishedFires(transcript []verifymodels.TranscriptEvent) map[int]string {
	finishedFires := map[int]string{}
	for _, event := range transcript {
		if event.Type != verifymodels.TranscriptFireFinished {
			continue
		}
		var data verifymodels.FireFinishedData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			continue
		}
		if data.Status == verifymodels.FireStatusSucceeded || data.Status == verifymodels.FireStatusFailed {
			finishedFires[data.Fire] = data.Status
		}
	}
	return finishedFires
}

// countFinishedFires counts the finished fires among 1…planned.
func countFinishedFires(finishedFires map[int]string, planned int) int {
	finishedCount := 0
	for fire := 1; fire <= planned; fire++ {
		if _, finished := finishedFires[fire]; finished {
			finishedCount++
		}
	}
	return finishedCount
}

// checkFailuresNotified needs, for every failure, a ledger entry on the notify connector with the fire's run id.
func checkFailuresNotified(outputs *verifymodels.SimulationOutputs, notifyConnector string) verifymodels.LedgerAssertionResult {
	failures := outputs.Summary.Failures
	result := verifymodels.LedgerAssertionResult{
		ID: verifymodels.AssertionFailuresNotified, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass,
		Text: "every failed fire was notified", Observed: countNotifiedFailures(outputs, notifyConnector),
	}
	if len(failures) == 0 {
		return result
	}
	if notifyConnector == "" {
		result.Status = sharedmodels.CheckStatusUnknown
		result.Message = missingNotifyConnectorReason
		return result
	}
	for _, failure := range failures {
		if !isFailureNotified(outputs.Ledger, failure, notifyConnector) {
			result.Status = sharedmodels.CheckStatusFail
			result.Message = shortenLedgerText(fmt.Sprintf("fire %d (%s) failed with %s and nothing was sent to %s",
				failure.Fire, failure.FireRunID, failure.Reason, notifyConnector), maxAssertionMessageRunes)
			return result
		}
	}
	return result
}

// countNotifiedFailures is "<notified>/<failures>", or "?/<failures>" when there is no notify connector.
func countNotifiedFailures(outputs *verifymodels.SimulationOutputs, notifyConnector string) string {
	failures := outputs.Summary.Failures
	if notifyConnector == "" && len(failures) > 0 {
		return fmt.Sprintf("?/%d", len(failures))
	}
	notifiedCount := 0
	for _, failure := range failures {
		if isFailureNotified(outputs.Ledger, failure, notifyConnector) {
			notifiedCount++
		}
	}
	return fmt.Sprintf("%d/%d", notifiedCount, len(failures))
}

// isFailureNotified reports whether an entry on the notify connector carries the failed fire's run id.
// A blank fire run id never matches, so a blank ledger run id cannot pass for it.
func isFailureNotified(entries []verifymodels.LedgerEntry, failure verifymodels.SimulationFailure, notifyConnector string) bool {
	if strings.TrimSpace(failure.FireRunID) == "" {
		return false
	}
	for _, entry := range entries {
		if entry.RunID == failure.FireRunID && entry.Connector == notifyConnector {
			return true
		}
	}
	return false
}

// evaluateCriterionAssertions turns each simulated-clock success criterion into one assertion.
func evaluateCriterionAssertions(inputs simulationAssertionInputs) []verifymodels.LedgerAssertionResult {
	assertions := []verifymodels.LedgerAssertionResult{}
	for _, criterion := range inputs.intent.SuccessCriteria {
		if criterion.Check != intakemodels.CriterionCheckSimulatedClock {
			continue
		}
		coveringNodeIDs := findCoveringNodeIDs(inputs.spec, criterion.ID)
		entries := selectUncoveredScope(inputs.outputs.Ledger, inputs.notifyConnector)
		if len(coveringNodeIDs) > 0 {
			entries = selectExternalWritesOfNodes(inputs.outputs.Ledger, coveringNodeIDs)
		}
		assertion := evaluateLedgerText(criterion.ID, verifymodels.AssertionSourceCriterion, criterion.Text, entries, inputs.window)
		if len(coveringNodeIDs) == 1 {
			assertion.NodeID = coveringNodeIDs[0]
		}
		assertions = append(assertions, assertion)
	}
	return assertions
}

// evaluateConstraintAssertions adds constraint_<n> for every recognised intent constraint (n is its place in the
// file, from 1); an unrecognised constraint adds nothing.
func evaluateConstraintAssertions(inputs simulationAssertionInputs) []verifymodels.LedgerAssertionResult {
	assertions := []verifymodels.LedgerAssertionResult{}
	for index, constraint := range inputs.intent.Constraints {
		if _, recognised := ParseLedgerRules(constraint); !recognised {
			continue
		}
		entries := selectUncoveredScope(inputs.outputs.Ledger, inputs.notifyConnector)
		assertionID := constraintAssertionPrefix + strconv.Itoa(index+1)
		assertions = append(assertions, evaluateLedgerText(assertionID, verifymodels.AssertionSourceConstraint, constraint, entries, inputs.window))
	}
	return assertions
}

// evaluateNodeVerifyAssertions adds node_<id>_<n> for each `ledger:` verify entry, over that node's entries.
func evaluateNodeVerifyAssertions(inputs simulationAssertionInputs) []verifymodels.LedgerAssertionResult {
	assertions := []verifymodels.LedgerAssertionResult{}
	for _, node := range inputs.spec.Nodes {
		ledgerNumber := 0
		for _, assertText := range node.Verify.Assert {
			trimmedText := strings.TrimSpace(assertText)
			if !strings.HasPrefix(trimmedText, ledgerVerifyPrefix) {
				continue
			}
			ledgerNumber++
			assertionID := nodeVerifyAssertionPrefix + node.ID + "_" + strconv.Itoa(ledgerNumber)
			ruleText := strings.TrimPrefix(trimmedText, ledgerVerifyPrefix)
			assertion := evaluateLedgerText(assertionID, verifymodels.AssertionSourceNodeVerify, ruleText, selectEntriesOfNode(inputs.outputs.Ledger, node.ID), inputs.window)
			assertion.NodeID = node.ID
			assertions = append(assertions, assertion)
		}
	}
	return assertions
}

// evaluateLedgerText parses the text and evaluates it over the entries; unrecognised text is unknown, never pass.
func evaluateLedgerText(assertionID string, source string, text string, entries []verifymodels.LedgerEntry, window types.SimulationWindow) verifymodels.LedgerAssertionResult {
	result := verifymodels.LedgerAssertionResult{ID: assertionID, Source: source, Text: text}
	rules, recognised := ParseLedgerRules(text)
	if !recognised {
		result.Status = sharedmodels.CheckStatusUnknown
		result.Message = unrecognisedLedgerAssertion
		return result
	}
	outcome := EvaluateLedgerRules(rules, entries, window)
	result.Status = outcome.Status
	result.Observed = outcome.Observed
	result.Message = outcome.Message
	return result
}

// findCoveringNodeIDs returns the ids of the nodes whose covers list names the criterion.
func findCoveringNodeIDs(spec *designmodels.WorkflowSpec, criterionID string) []string {
	nodeIDs := []string{}
	for _, node := range spec.Nodes {
		if ledgerListContains(node.Covers, criterionID) {
			nodeIDs = append(nodeIDs, node.ID)
		}
	}
	return nodeIDs
}

// selectExternalWritesOfNodes returns the external-write entries of the given nodes, in file order.
func selectExternalWritesOfNodes(entries []verifymodels.LedgerEntry, nodeIDs []string) []verifymodels.LedgerEntry {
	selected := []verifymodels.LedgerEntry{}
	for _, entry := range entries {
		if entry.Effects == sharedmodels.EffectExternalWrite && ledgerListContains(nodeIDs, entry.NodeID) {
			selected = append(selected, entry)
		}
	}
	return selected
}

// selectUncoveredScope returns every external-write entry not sent to the notify connector.
func selectUncoveredScope(entries []verifymodels.LedgerEntry, notifyConnector string) []verifymodels.LedgerEntry {
	selected := []verifymodels.LedgerEntry{}
	for _, entry := range entries {
		if entry.Effects != sharedmodels.EffectExternalWrite {
			continue
		}
		if notifyConnector != "" && entry.Connector == notifyConnector {
			continue
		}
		selected = append(selected, entry)
	}
	return selected
}

// selectEntriesOfNode returns the entries of one node, of any effect class.
func selectEntriesOfNode(entries []verifymodels.LedgerEntry, nodeID string) []verifymodels.LedgerEntry {
	selected := []verifymodels.LedgerEntry{}
	for _, entry := range entries {
		if entry.NodeID == nodeID {
			selected = append(selected, entry)
		}
	}
	return selected
}

// findNotifyConnector takes the text before the first ":" of the spec's on_error.notify, else the intent's
// failure_policy.notify; it is a connector only when it matches ^[a-z][a-z0-9_-]*$ (D08).
func findNotifyConnector(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) string {
	notifyTarget := intent.FailurePolicy.Notify
	if spec.OnError != nil && strings.TrimSpace(spec.OnError.Notify) != "" {
		notifyTarget = spec.OnError.Notify
	}
	scheme, _, _ := strings.Cut(notifyTarget, ":")
	scheme = strings.TrimSpace(scheme)
	if !notifyConnectorPattern.MatchString(scheme) {
		return ""
	}
	return scheme
}

// buildSimulationMetrics returns the §4.6 metrics of a run, all as text.
func buildSimulationMetrics(outputs *verifymodels.SimulationOutputs, notifyConnector string, window types.SimulationWindow) map[string]string {
	summary := outputs.Summary
	duplicateCount := max(len(findDuplicateLedgerKeys(outputs.Ledger)), len(summary.Ledger.DuplicateKeys))
	return map[string]string{
		"entries":             strconv.Itoa(len(outputs.Ledger)),
		"external_writes":     strconv.Itoa(countExternalWriteEntries(outputs.Ledger)),
		"weekend_entries":     strconv.Itoa(countWeekendEntries(outputs.Ledger, window)),
		"duplicate_keys":      strconv.Itoa(duplicateCount),
		"entries_without_key": strconv.Itoa(countEntriesWithoutKey(outputs)),
		"fires_planned":       strconv.Itoa(summary.Fires.Planned),
		"fires_succeeded":     strconv.Itoa(summary.Fires.Succeeded),
		"fires_failed":        strconv.Itoa(summary.Fires.Failed),
		"failures_notified":   countNotifiedFailures(outputs, notifyConnector),
		"restarts":            strconv.Itoa(summary.Restarts),
		"faults_injected":     describeInjectedFaults(summary.FaultsInjected),
	}
}

// countExternalWriteEntries counts the ledger entries whose effects are external_write.
func countExternalWriteEntries(entries []verifymodels.LedgerEntry) int {
	externalWrites := 0
	for _, entry := range entries {
		if entry.Effects == sharedmodels.EffectExternalWrite {
			externalWrites++
		}
	}
	return externalWrites
}

// countWeekendEntries counts the entries on a local Saturday or Sunday.
func countWeekendEntries(entries []verifymodels.LedgerEntry, window types.SimulationWindow) int {
	weekendEntries := 0
	for _, entry := range entries {
		if !isLedgerWeekday(entry.At.In(simulationWindowLocation(window)).Weekday()) {
			weekendEntries++
		}
	}
	return weekendEntries
}

// describeInjectedFaults is "429=3 kill=1 timeout=1", sorted by kind; empty when nothing was injected.
func describeInjectedFaults(faultsInjected map[string]int) string {
	kinds := []string{}
	for kind := range faultsInjected {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	parts := []string{}
	for _, kind := range kinds {
		parts = append(parts, fmt.Sprintf("%s=%d", kind, faultsInjected[kind]))
	}
	return strings.Join(parts, " ")
}

// shortenLedgerText cuts text to at most limit runes, ending with "…" when it was cut.
func shortenLedgerText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + simulationEllipsis
}

// ledgerListContains reports whether the list holds the text.
func ledgerListContains(list []string, text string) bool {
	for _, item := range list {
		if item == text {
			return true
		}
	}
	return false
}
