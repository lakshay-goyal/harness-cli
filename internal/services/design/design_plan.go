package design

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
)

// maxPlanBecauseWords is the S09 step 6 limit of one plan step's because text.
const maxPlanBecauseWords = 15

// safePlanStepNames are the explicit safety step names that may serve no requirement.
var safePlanStepNames = map[string]bool{
	"failure_log": true, "log_failure": true, "error_log": true, "log_error": true,
	"failure_route": true, "notify_failure": true, "off_switch": true,
	"log_send_failure": true, "send_failure_log": true, "failure_writer": true,
}

// planEmailPattern finds an email address in a plan step for the recipient fixed-value check.
var planEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// planURLPattern finds http(s) URLs in a plan step for the source fixed-value check.
var planURLPattern = regexp.MustCompile(`https?://[^\s"']+`)

// planEveryPattern finds an explicit "every N unit" cadence in a plan step.
var planEveryPattern = regexp.MustCompile(`every\s+([0-9]+)\s+(minute|minutes|hour|hours|day|days|week|weeks)`)

// planCompactCadencePattern finds compact cadences such as "2h", "30m" or "2 hours" in a plan step.
var planCompactCadencePattern = regexp.MustCompile(`\b([0-9]+)\s*(min|mins|minutes|m|hr|hrs|hours|h|days|d|weeks|w)\b`)

// PlanCheckResult is the checked plan of S09 step 6: coverage, failed points, removed extra steps and questions.
type PlanCheckResult struct {
	Plan         designmodels.DesignPlan
	Covered      int
	Total        int
	CoverageLine string
	FailedPoints []string
	NotAskedFor  []string
	Questions    []string
}

// ValidateDesignPlan checks the shape of a short plan: required fields and because of at most 15 words.
func ValidateDesignPlan(plan designmodels.DesignPlan) []string {
	problems := []string{}
	if len(plan.Plan) == 0 && strings.TrimSpace(plan.Unknown) == "" {
		problems = append(problems, "plan needs at least one step, or unknown with a reason")
	}
	if strings.TrimSpace(plan.Unknown) == "reason" {
		problems = append(problems, "unknown needs a real reason, not the word reason")
	}
	if plan.Conflicts == nil {
		problems = append(problems, "conflicts is required (use [] when there are none)")
	}
	if plan.Missing == nil {
		problems = append(problems, "missing is required (use [] when there is none)")
	}
	for index, step := range plan.Plan {
		prefix := fmt.Sprintf("plan[%d]", index)
		if strings.TrimSpace(step.Step) == "" {
			problems = append(problems, prefix+".step is required")
		}
		if step.Serves == nil {
			problems = append(problems, prefix+".serves is required (use [] only for a known safety step)")
		}
		for _, served := range step.Serves {
			if !requirementIDPattern(served) {
				problems = append(problems, prefix+".serves "+served+" is not a requirement id like R1")
			}
		}
		because := strings.TrimSpace(step.Because)
		if because == "" {
			problems = append(problems, prefix+".because is required")
			continue
		}
		if len(strings.Fields(because)) > maxPlanBecauseWords {
			problems = append(problems, fmt.Sprintf("%s.because has %d words; the limit is %d", prefix, len(strings.Fields(because)), maxPlanBecauseWords))
		}
	}
	for index, conflict := range plan.Conflicts {
		prefix := fmt.Sprintf("conflicts[%d]", index)
		if strings.TrimSpace(conflict.Requirement) == "" {
			problems = append(problems, prefix+".requirement is required")
		}
		if strings.TrimSpace(conflict.Note) == "" {
			problems = append(problems, prefix+".note is required")
		}
	}
	return problems
}

// requirementIDPattern reports whether text is a requirement id such as R1.
func requirementIDPattern(text string) bool {
	if len(text) < 2 || text[0] != 'R' {
		return false
	}
	for _, character := range text[1:] {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// CheckPlanCoversRequest checks the short plan against the signed request:
// (1) every R is served by a step, (2) every step serves an R or is a known safety step,
// (3) fixed values agree with the intent, and (4) a conflict becomes a user question and never changes a requirement.
func CheckPlanCoversRequest(plan designmodels.DesignPlan, intent *intakemodels.IntentContract) (PlanCheckResult, error) {
	return checkPlanCoversRequest(plan, intent, true)
}

// checkPlanCoversRequest is CheckPlanCoversRequest with an option to skip only the approval requirement check
// (used for a custom-code task plan that writes one function under an approval intent).
func checkPlanCoversRequest(plan designmodels.DesignPlan, intent *intakemodels.IntentContract, requireApproval bool) (PlanCheckResult, error) {
	result := PlanCheckResult{Plan: plan, NotAskedFor: []string{}, FailedPoints: []string{}, Questions: []string{}}
	if problems := ValidateDesignPlan(plan); len(problems) > 0 {
		result.FailedPoints = append(result.FailedPoints, problems...)
		result.CoverageLine = formatCoverageLine(0, len(shared.RequestRequirementsForIntent(intent)))
		return result, designerrors.NewErrPlanInvalid(problems)
	}
	requirements := shared.RequestRequirementsForIntent(intent)
	result.Total = len(requirements)
	requirementText := map[string]string{}
	for _, requirement := range requirements {
		requirementText[requirement.ID] = requirement.Text
	}
	validServes := map[string]bool{}
	cleaned := []designmodels.DesignPlanStep{}
	requirementCatalog := map[string]bool{}
	for id := range requirementText {
		requirementCatalog[id] = true
	}
	for _, step := range plan.Plan {
		if len(step.Serves) > 0 {
			facts := []shared.SourcedAnswerFact{}
			for _, served := range step.Serves {
				facts = append(facts, shared.SourcedAnswerFact{Field: "serves", Value: strings.TrimSpace(served), Source: strings.TrimSpace(served)})
			}
			_, sourceProblems := shared.ValidateSourcedAnswer(shared.SourcedAnswer{Facts: facts}, shared.AnswerSourceCatalog{RequirementIDs: requirementCatalog})
			if len(sourceProblems) > 0 {
				for _, problem := range sourceProblems {
					result.FailedPoints = append(result.FailedPoints, planStepLabel(step)+": "+problem)
				}
				continue
			}
		}
		knownRequirements := knownRequirementIDs(step.Serves, requirementText)
		if len(knownRequirements) == 0 {
			if isKnownSafetyStep(step) {
				cleaned = append(cleaned, step)
				continue
			}
			result.NotAskedFor = append(result.NotAskedFor, planStepLabel(step))
			result.FailedPoints = append(result.FailedPoints, "not asked for: "+planStepLabel(step))
			continue
		}
		problems := planFixedValueProblems(step, knownRequirements, intent, requirements)
		if len(problems) > 0 {
			result.FailedPoints = append(result.FailedPoints, problems...)
		} else {
			for _, id := range knownRequirements {
				validServes[id] = true
			}
		}
		cleaned = append(cleaned, step)
	}
	result.Plan.Plan = cleaned
	if problem, _ := approvalPlanProblem(cleaned, intent, requirements, requireApproval); problem != "" {
		result.FailedPoints = append(result.FailedPoints, problem)
	}
	missingProblem := ""
	missingID, missingText := "", ""
	for _, requirement := range requirements {
		if validServes[requirement.ID] {
			continue
		}
		problem := requirement.ID + ": missing from the plan"
		if hasStepFor(plan.Plan, requirement.ID) {
			problem = requirement.ID + ": " + firstProblemFor(requirement.ID, result.FailedPoints)
		} else {
			result.FailedPoints = append(result.FailedPoints, problem)
		}
		if missingProblem == "" {
			missingProblem, missingID, missingText = problem, requirement.ID, requirement.Text
		}
	}
	for _, conflict := range plan.Conflicts {
		result.Questions = append(result.Questions, conflictQuestion(conflict))
	}
	result.Covered = countCovered(requirements, validServes)
	result.CoverageLine = formatCoverageLine(result.Covered, result.Total)
	if missingProblem != "" || hasRequirementFailure(result.FailedPoints) {
		if missingProblem == "" {
			missingProblem = firstRequirementFailure(result.FailedPoints)
		}
		if missingID == "" || missingText == "" {
			failedID := strings.SplitN(missingProblem, ":", 2)[0]
			missingID = failedID
			missingText = requirementText[missingID]
			if missingText == "" && len(requirements) > 0 {
				missingID, missingText = requirements[0].ID, requirements[0].Text
			}
			if missingText == "" && intent != nil {
				missingID, missingText = "R1", intent.Goal
			}
		}
		return result, designerrors.NewErrPlanMissesRequirement(missingID, missingText, missingProblem, result.FailedPoints)
	}
	return result, nil
}

// formatCoverageLine writes the one line shown to the user: "The plan covers N of M requirements".
func formatCoverageLine(covered int, total int) string {
	return fmt.Sprintf("The plan covers %d of %d requirements", covered, total)
}

// knownRequirementIDs keeps the served ids that name a requirement of this request.
func knownRequirementIDs(serves []string, requirementText map[string]string) []string {
	known := []string{}
	for _, served := range serves {
		if _, found := requirementText[strings.TrimSpace(served)]; found {
			known = append(known, strings.TrimSpace(served))
		}
	}
	return known
}

// hasStepFor reports whether any step names a requirement.
func hasStepFor(steps []designmodels.DesignPlanStep, requirementID string) bool {
	for _, step := range steps {
		for _, served := range step.Serves {
			if strings.TrimSpace(served) == requirementID {
				return true
			}
		}
	}
	return false
}

// firstProblemFor returns the first failed point that names a requirement, or a generic missing text.
func firstProblemFor(requirementID string, failedPoints []string) string {
	for _, point := range failedPoints {
		if strings.HasPrefix(point, requirementID+":") {
			return strings.TrimSpace(strings.TrimPrefix(point, requirementID+":"))
		}
	}
	return "the plan does not serve it correctly"
}

// hasRequirementFailure reports whether any failed point names a requirement issue.
func hasRequirementFailure(failedPoints []string) bool {
	for _, point := range failedPoints {
		if strings.HasPrefix(point, "not asked for:") {
			continue
		}
		if requirementIDPattern(strings.SplitN(point, ":", 2)[0]) {
			return true
		}
	}
	return false
}

// firstRequirementFailure returns the first failed point that names a requirement.
func firstRequirementFailure(failedPoints []string) string {
	for _, point := range failedPoints {
		if strings.HasPrefix(point, "not asked for:") {
			continue
		}
		if requirementIDPattern(strings.SplitN(point, ":", 2)[0]) {
			return point
		}
	}
	return ""
}

// isKnownSafetyStep reports whether a step is one of the explicit safety steps that may serve no requirement.
func isKnownSafetyStep(step designmodels.DesignPlanStep) bool {
	name := strings.ToLower(strings.TrimSpace(step.Step))
	name = strings.ReplaceAll(name, " ", "_")
	name = strings.ReplaceAll(name, "-", "_")
	return safePlanStepNames[name]
}

// planStepLabel names one step in a failed point or the not-asked-for list.
func planStepLabel(step designmodels.DesignPlanStep) string {
	label := strings.TrimSpace(step.Step)
	if because := strings.TrimSpace(step.Because); because != "" {
		label += " (" + because + ")"
	}
	return label
}

// planFixedValueProblems compares fixed values in a step with the signed intent and returns failed points.
func planFixedValueProblems(step designmodels.DesignPlanStep, servedIDs []string, intent *intakemodels.IntentContract,
	requirements []shared.TaskCardRequirement) []string {
	if intent == nil {
		return nil
	}
	text := strings.ToLower(step.Step + " " + step.Because)
	problems := []string{}
	if scheduleProblem := scheduleMismatchProblem(text, intent.Trigger); scheduleProblem != "" {
		requirementID := scheduleRequirementID(servedIDs, requirements)
		problems = append(problems, requirementID+": the plan says "+scheduleProblem)
	}
	if frameworkProblem := frameworkMismatchProblem(text, intent); frameworkProblem != "" {
		problems = append(problems, servedIDs[0]+": the plan names framework "+frameworkProblem)
	}
	if !stepSaysApproval(step) {
		recipientID := recipientRequirementID(servedIDs, requirements)
		if recipientProblem := recipientMismatchProblem(step.Step+" "+step.Because, intent, servedIDs, requirements); recipientProblem != "" {
			problems = append(problems, recipientID+": "+recipientProblem)
		}
		sourceID := sourceRequirementID(servedIDs, requirements)
		if sourceProblem := sourceMismatchProblem(step.Step+" "+step.Because, intent, servedIDs, requirements); sourceProblem != "" {
			problems = append(problems, sourceID+": "+sourceProblem)
		}
	}
	return problems
}

// scheduleRequirementID finds the requirement that owns the schedule, else the first served requirement.
func scheduleRequirementID(servedIDs []string, requirements []shared.TaskCardRequirement) string {
	for _, served := range servedIDs {
		lower := strings.ToLower(requirementTextOf(served, requirements))
		if strings.Contains(lower, "hour") || strings.Contains(lower, "minute") || strings.Contains(lower, "daily") ||
			strings.Contains(lower, "every day") || strings.Contains(lower, "weekly") || strings.Contains(lower, "schedule") ||
			strings.Contains(lower, "morning") || strings.Contains(lower, "cron") {
			return served
		}
	}
	return servedIDs[0]
}

// recipientRequirementID finds a requirement about the recipient, else the first served requirement.
func recipientRequirementID(servedIDs []string, requirements []shared.TaskCardRequirement) string {
	for _, served := range servedIDs {
		lower := strings.ToLower(requirementTextOf(served, requirements))
		if strings.Contains(lower, "send to") || strings.Contains(lower, "email me") || strings.Contains(lower, "recipient") || strings.Contains(lower, "to me") || strings.Contains(lower, "deliver") {
			return served
		}
	}
	return servedIDs[0]
}

// sourceRequirementID finds a requirement about the source, else the first served requirement.
func sourceRequirementID(servedIDs []string, requirements []shared.TaskCardRequirement) string {
	for _, served := range servedIDs {
		lower := strings.ToLower(requirementTextOf(served, requirements))
		if strings.Contains(lower, "source") || strings.Contains(lower, "read") || strings.Contains(lower, "feed") || strings.Contains(lower, "news") {
			return served
		}
	}
	return servedIDs[0]
}

// requirementTextOf returns the text of one requirement id.
func requirementTextOf(requirementID string, requirements []shared.TaskCardRequirement) string {
	for _, requirement := range requirements {
		if requirement.ID == requirementID {
			return requirement.Text
		}
	}
	return ""
}

// scheduleIntervalMinutes turns an interval expression or cron into minutes when it is uniform.
func scheduleIntervalMinutes(trigger intakemodels.IntentTrigger) (int, bool) {
	every := strings.ToLower(strings.TrimSpace(trigger.Every))
	if every != "" {
		if minutes, ok := parseIntervalText(every); ok {
			return minutes, true
		}
	}
	return cronIntervalMinutes(strings.TrimSpace(trigger.Cron))
}

// parseIntervalText reads forms such as 2h, 30m, 1d, daily or every hour.
func parseIntervalText(text string) (int, bool) {
	normalized := strings.TrimSpace(strings.ToLower(text))
	switch normalized {
	case "hourly", "every hour", "each hour":
		return 60, true
	case "daily", "every day", "once a day":
		return 1440, true
	case "weekly", "every week", "once a week":
		return 10080, true
	}
	for _, suffix := range []struct {
		unit    string
		minutes int
	}{
		{"minutes", 1}, {"minute", 1}, {"mins", 1}, {"min", 1}, {"m", 1},
		{"hours", 60}, {"hour", 60}, {"hrs", 60}, {"hr", 60}, {"h", 60},
		{"days", 1440}, {"day", 1440}, {"d", 1440},
		{"weeks", 10080}, {"week", 10080}, {"w", 10080},
	} {
		if strings.HasSuffix(normalized, suffix.unit) {
			numberText := strings.TrimSpace(strings.TrimSuffix(normalized, suffix.unit))
			number, err := strconv.Atoi(numberText)
			if err == nil && number > 0 {
				return number * suffix.minutes, true
			}
		}
	}
	fields := strings.Fields(normalized)
	if len(fields) == 2 && fields[0] == "every" {
		return parseIntervalText(fields[1])
	}
	return 0, false
}

// cronIntervalMinutes estimates a uniform cron interval in minutes.
func cronIntervalMinutes(cron string) (int, bool) {
	fields := strings.Fields(cron)
	if len(fields) != 5 {
		return 0, false
	}
	if fields[4] != "*" {
		return 10080, true
	}
	if fields[3] != "*" {
		return 1440, true
	}
	if strings.HasPrefix(fields[1], "*/") {
		step, err := strconv.Atoi(strings.TrimPrefix(fields[1], "*/"))
		if err == nil && step > 0 {
			return step * 60, true
		}
	}
	if strings.HasPrefix(fields[0], "*/") {
		step, err := strconv.Atoi(strings.TrimPrefix(fields[0], "*/"))
		if err == nil && step > 0 {
			return step, true
		}
	}
	if fields[1] == "*" {
		return 60, true
	}
	if fields[1] != "" && !strings.ContainsAny(fields[1], ",/-") {
		return 1440, true
	}
	if strings.Contains(fields[1], ",") {
		return 1440, true
	}
	return 0, false
}

// planCadenceMinutes finds an explicit cadence phrase in a plan text.
func planCadenceMinutes(planText string) (string, int, bool) {
	switch {
	case strings.Contains(planText, "once a day"), strings.Contains(planText, "once per day"):
		return "once a day", 1440, true
	case strings.Contains(planText, "daily"):
		return "daily", 1440, true
	case strings.Contains(planText, "once a week"), strings.Contains(planText, "once per week"):
		return "once a week", 10080, true
	case strings.Contains(planText, "weekly"):
		return "weekly", 10080, true
	case strings.Contains(planText, "hourly"), strings.Contains(planText, "every hour"), strings.Contains(planText, "once an hour"):
		return "every hour", 60, true
	}
	match := planEveryPattern.FindStringSubmatch(planText)
	if len(match) == 4 {
		number, err := strconv.Atoi(match[1])
		if err == nil && number > 0 {
			unit := match[2]
			minutes := 1
			if strings.HasPrefix(unit, "hour") {
				minutes = 60
			} else if strings.HasPrefix(unit, "day") {
				minutes = 1440
			} else if strings.HasPrefix(unit, "week") {
				minutes = 10080
			}
			return "every " + match[1] + " " + unit, number * minutes, true
		}
	}
	compact := planCompactCadencePattern.FindStringSubmatch(planText)
	if len(compact) == 3 {
		number, err := strconv.Atoi(compact[1])
		if err == nil && number > 0 {
			unit := compact[2]
			minutes := 1
			if strings.HasPrefix(unit, "h") {
				minutes = 60
			} else if strings.HasPrefix(unit, "d") {
				minutes = 1440
			} else if strings.HasPrefix(unit, "w") {
				minutes = 10080
			}
			return compact[0], number * minutes, true
		}
	}
	return "", 0, false
}

// scheduleMismatchProblem returns the wrong schedule phrase in the plan, or "" when it agrees.
func scheduleMismatchProblem(planText string, trigger intakemodels.IntentTrigger) string {
	expectedMinutes, hasExpected := scheduleIntervalMinutes(trigger)
	if !hasExpected {
		return ""
	}
	phrase, planMinutes, hasPlan := planCadenceMinutes(planText)
	if !hasPlan {
		return ""
	}
	if planMinutes != expectedMinutes {
		return phrase
	}
	return ""
}

// firstPhrase returns the first phrase found in text, or "".
func firstPhrase(text string, phrases ...string) string {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return phrase
		}
	}
	return ""
}

// frameworkMismatchProblem returns another framework named by the plan, or "".
func frameworkMismatchProblem(planText string, intent *intakemodels.IntentContract) string {
	expected := strings.ToLower(strings.TrimSpace(shared.FrameworkForTaskCard(intent, "")))
	for _, framework := range intakemodels.FrameworkOptions() {
		if framework == expected {
			continue
		}
		if strings.Contains(planText, framework) {
			return framework
		}
	}
	return ""
}

// expectedEmails lists the emails named in the intent and its criteria.
func expectedEmails(intent *intakemodels.IntentContract) []string {
	return planEmailPattern.FindAllString(intentFixedText(intent), -1)
}

// expectedURLs lists the http(s) URLs named in the intent and its criteria.
func expectedURLs(intent *intakemodels.IntentContract) []string {
	return planURLPattern.FindAllString(intentFixedText(intent), -1)
}

// recipientMismatchProblem checks recipient values on a step that sends or owns a recipient requirement.
func recipientMismatchProblem(planText string, intent *intakemodels.IntentContract, servedIDs []string,
	requirements []shared.TaskCardRequirement) string {
	expected := expectedEmails(intent)
	intentText := strings.ToLower(intentFixedText(intent))
	planEmails := planEmailPattern.FindAllString(planText, -1)
	if len(planEmails) > 0 {
		for _, email := range planEmails {
			if !containsFold(expected, email) && !strings.Contains(intentText, strings.ToLower(email)) {
				if len(expected) > 0 {
					return "the plan sends to " + email + " instead of " + strings.Join(expected, ", ")
				}
				return "the plan sends to " + email + ", which the request does not name"
			}
		}
		return ""
	}
	if len(expected) == 0 {
		return ""
	}
	lowerPlan := strings.ToLower(planText)
	sends := strings.Contains(lowerPlan, "send") || strings.Contains(lowerPlan, "recipient") || strings.Contains(lowerPlan, "notify") || strings.Contains(lowerPlan, "email")
	for _, served := range servedIDs {
		lowerReq := strings.ToLower(requirementTextOf(served, requirements))
		if strings.Contains(lowerReq, "send to") || strings.Contains(lowerReq, "email me") || strings.Contains(lowerReq, "recipient") {
			sends = true
		}
	}
	if sends {
		return "the plan does not say the recipient " + strings.Join(expected, ", ")
	}
	return ""
}

// sourceMismatchProblem checks source URLs on a step that reads or owns a source requirement.
func sourceMismatchProblem(planText string, intent *intakemodels.IntentContract, servedIDs []string,
	requirements []shared.TaskCardRequirement) string {
	expected := expectedURLs(intent)
	intentText := strings.ToLower(intentFixedText(intent))
	planURLs := planURLPattern.FindAllString(planText, -1)
	if len(planURLs) > 0 {
		for _, url := range planURLs {
			trimmed := strings.TrimRight(url, ".,;")
			if !containsFold(expected, trimmed) && !strings.Contains(intentText, strings.ToLower(trimmed)) {
				if len(expected) > 0 {
					return "the plan reads " + trimmed + " instead of " + strings.Join(expected, ", ")
				}
				return "the plan reads " + trimmed + ", which the request does not name"
			}
		}
		return ""
	}
	if len(expected) == 0 {
		return ""
	}
	lowerPlan := strings.ToLower(planText)
	reads := strings.Contains(lowerPlan, "read") || strings.Contains(lowerPlan, "fetch") || strings.Contains(lowerPlan, "feed") || strings.Contains(lowerPlan, "source") || strings.Contains(lowerPlan, "http")
	for _, served := range servedIDs {
		lowerReq := strings.ToLower(requirementTextOf(served, requirements))
		if strings.Contains(lowerReq, "source") || strings.Contains(lowerReq, "read") || strings.Contains(lowerReq, "feed") {
			reads = true
		}
	}
	if reads {
		return "the plan does not say the source " + strings.Join(expected, ", ")
	}
	return ""
}

// containsFold reports whether values holds text, ignoring case.
func containsFold(values []string, text string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(text)) {
			return true
		}
	}
	return false
}

// intentFixedText joins the intent fields and success criteria that can carry a fixed value.
func intentFixedText(intent *intakemodels.IntentContract) string {
	parts := []string{intent.Goal}
	for _, source := range intent.Inputs {
		parts = append(parts, source.Name, source.Value)
	}
	for _, source := range intent.Outputs {
		parts = append(parts, source.Name, source.Value)
	}
	for _, assumption := range intent.Assumptions {
		parts = append(parts, assumption.Value)
	}
	for _, criterion := range intent.SuccessCriteria {
		parts = append(parts, criterion.Text, criterion.Evidence)
	}
	return strings.Join(parts, " ")
}

// approvalNegationPhrases are wording that refuses approval on a step.
var approvalNegationPhrases = []string{
	"without approval", "without human approval", "without a person", "no approval", "no human approval",
	"no person approves", "does not approve", "no human", "auto-approve", "auto approve",
	"without asking", "unattended", "automatically sends",
}

// stepSaysApproval reports whether a step promises a person approves, not negated.
func stepSaysApproval(step designmodels.DesignPlanStep) bool {
	text := strings.ToLower(step.Step + " " + step.Because)
	for _, phrase := range approvalNegationPhrases {
		if strings.Contains(text, phrase) {
			return false
		}
	}
	name := strings.ToLower(strings.TrimSpace(step.Step))
	return strings.Contains(text, "approv") || strings.Contains(name, "human_gate") || strings.Contains(name, "approval")
}

// stepIsAutomaticSending reports whether a step says approval is explicitly missing.
func stepIsAutomaticSending(step designmodels.DesignPlanStep) bool {
	text := strings.ToLower(step.Step + " " + step.Because)
	for _, phrase := range approvalNegationPhrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// approvalPlanProblem checks approval wording against the signed autonomy level on the cleaned plan.
func approvalPlanProblem(steps []designmodels.DesignPlanStep, intent *intakemodels.IntentContract,
	requirements []shared.TaskCardRequirement, requireApproval bool) (string, string) {
	if intent == nil || intent.Autonomy == "" {
		return "", ""
	}
	approvalID := ""
	for _, requirement := range requirements {
		lower := strings.ToLower(requirement.Text)
		if strings.Contains(lower, "approv") {
			approvalID = requirement.ID
			break
		}
	}
	if approvalID == "" && len(requirements) > 0 {
		approvalID = requirements[len(requirements)-1].ID
	}
	if approvalID == "" {
		approvalID = "R1"
	}
	sawApproval := false
	sawNegation := false
	for _, step := range steps {
		if stepSaysApproval(step) {
			sawApproval = true
		}
		if stepIsAutomaticSending(step) {
			sawNegation = true
		}
	}
	if intent.Autonomy == intakemodels.AutonomyAutomatic {
		if sawApproval {
			return approvalID + ": the signed level is automatic and needs no approval", approvalID
		}
		return "", ""
	}
	if sawNegation {
		return approvalID + ": the plan says without approval but the signed level needs a person", approvalID
	}
	if requireApproval && !sawApproval {
		return approvalID + ": missing approval", approvalID
	}
	return "", ""
}

// conflictQuestion turns a conflict into a question to the user; it never changes a requirement.
func conflictQuestion(conflict designmodels.DesignPlanConflict) string {
	requirement := strings.TrimSpace(conflict.Requirement)
	note := strings.TrimSpace(conflict.Note)
	if note == "" {
		return requirement + ": the plan cannot meet this requirement as written; what should Forge do?"
	}
	return requirement + ": " + note + ". Keep the request as written, or change it? What should Forge do?"
}

// countCovered counts the requirements served by at least one valid step.
func countCovered(requirements []shared.TaskCardRequirement, validServes map[string]bool) int {
	covered := 0
	for _, requirement := range requirements {
		if validServes[requirement.ID] {
			covered++
		}
	}
	return covered
}

// FormatPlanFailedPoints writes only the failed points to send back to the model.
func FormatPlanFailedPoints(failedPoints []string) string {
	kept := []string{}
	for _, point := range failedPoints {
		trimmed := strings.TrimSpace(point)
		if trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return strings.Join(kept, "\n")
}

// DecodeDesignPlanJSON reads one plan JSON object strictly and returns its shape failed points.
func DecodeDesignPlanJSON(raw json.RawMessage) (designmodels.DesignPlan, []string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return designmodels.DesignPlan{}, []string{"the plan JSON is missing"}
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	var plan designmodels.DesignPlan
	if err := decoder.Decode(&plan); err != nil {
		return designmodels.DesignPlan{}, []string{"the plan does not match its format: " + err.Error()}
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return designmodels.DesignPlan{}, []string{"there is data after the plan"}
	}
	problems := ValidateDesignPlan(plan)
	return plan, problems
}

// CheckBlockPlanClosedList refuses block names outside the framework's closed block list.
func CheckBlockPlanClosedList(plan designmodels.DesignBlockPlan, framework string) []string {
	blocks, err := shortDesignBlocks(framework)
	if err != nil {
		return []string{"could not load the block catalogue: " + err.Error()}
	}
	allowed := map[string]bool{}
	for _, block := range blocks {
		allowed[block.Block] = true
	}
	allowedNames := []string{}
	for name := range allowed {
		allowedNames = append(allowedNames, name)
	}
	problems := []string{}
	for _, choice := range plan.Blocks {
		if _, nameProblems := shared.CheckClosedAnswerNames(map[string]string{"block": choice.Block}, map[string][]string{"block": allowedNames}); len(nameProblems) > 0 {
			problems = append(problems, "block "+strings.TrimSpace(choice.Block)+" is not one of the listed blocks")
		}
	}
	return problems
}

// CheckCodePlan checks the short plan of a custom-code task against the signed intent without requiring an
// approval step (the build task writes one function, not the workflow gate). Extra steps are refused.
func CheckCodePlan(plan designmodels.DesignPlan, intent *intakemodels.IntentContract) (PlanCheckResult, error) {
	if intent == nil {
		return PlanCheckResult{Plan: plan, FailedPoints: []string{"the signed intent is required"}}, designerrors.NewErrPlanMissingIntent()
	}
	result, err := checkPlanCoversRequest(plan, intent, false)
	if err != nil {
		return result, err
	}
	if len(result.NotAskedFor) > 0 {
		problems := append([]string{}, result.FailedPoints...)
		return result, designerrors.NewErrPlanInvalid(problems)
	}
	return result, nil
}
