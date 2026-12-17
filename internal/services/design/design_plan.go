package design

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
)

// maxPlanBecauseWords is the S09 step 6 limit of one plan step's because text.
const maxPlanBecauseWords = 15

// safePlanStepWords are known safety steps that may serve no requirement, such as a failure log.
var safePlanStepWords = []string{
	"failure log", "log failure", "log_failure", "failure_log", "error log", "error_log",
	"failure route", "notify failure", "retry", "fallback", "off switch",
}

// planEmailPattern finds an email address in a plan step for the recipient fixed-value check.
var planEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

// planURLPattern finds http(s) URLs in a plan step for the source fixed-value check.
var planURLPattern = regexp.MustCompile(`https?://[^\s"']+`)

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
	if len(plan.Plan) == 0 && strings.TrimSpace(plan.Unknown) != "" && strings.TrimSpace(plan.Unknown) == "reason" {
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
	for _, step := range plan.Plan {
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
	// Approval must be planned when the signed autonomy level needs a person.
	if approvalProblem, approvalID := missingApprovalProblem(plan.Plan, intent, requirements); approvalProblem != "" {
		result.FailedPoints = append(result.FailedPoints, approvalProblem)
		if missingProblem == "" {
			missingProblem, missingID = approvalProblem, approvalID
			missingText = requirementText[approvalID]
		}
	}
	for _, conflict := range plan.Conflicts {
		result.Questions = append(result.Questions, conflictQuestion(conflict))
	}
	result.Covered = countCovered(requirements, validServes)
	result.CoverageLine = formatCoverageLine(result.Covered, result.Total)
	if missingProblem != "" || hasRequirementFailure(result.FailedPoints) {
		reason := missingProblem
		if reason == "" {
			reason = firstRequirementFailure(result.FailedPoints)
		}
		return result, designerrors.NewErrPlanMissesRequirement(missingID, missingText, reason, result.FailedPoints)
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

// isKnownSafetyStep reports whether a step that serves no requirement is a known safety step such as a failure log.
func isKnownSafetyStep(step designmodels.DesignPlanStep) bool {
	text := strings.ToLower(step.Step + " " + step.Because)
	for _, word := range safePlanStepWords {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}

// planStepLabel names one step in a failed point or the not-asked-for list.
func planStepLabel(step designmodels.DesignPlanStep) string {
	label := strings.TrimSpace(step.Step)
	if because := strings.TrimSpace(step.Because); because != "" {
		label += " (" + because + ")"
	}
	return label
}

// planFixedValueProblems compares the fixed values in a step (schedule, recipient, source, approval level,
// framework) with the signed intent and returns failed points that name the requirement.
func planFixedValueProblems(step designmodels.DesignPlanStep, servedIDs []string, intent *intakemodels.IntentContract,
	requirements []shared.TaskCardRequirement) []string {
	if intent == nil {
		return nil
	}
	requirementID := servedIDs[0]
	for _, served := range servedIDs {
		if strings.Contains(strings.ToLower(requirementTextOf(served, requirements)), "hour") ||
			strings.Contains(strings.ToLower(requirementTextOf(served, requirements)), "schedule") {
			requirementID = served
			break
		}
	}
	text := strings.ToLower(step.Step + " " + step.Because)
	problems := []string{}
	if scheduleProblem := scheduleMismatchProblem(text, intent.Trigger); scheduleProblem != "" {
		problems = append(problems, requirementID+": the plan says "+scheduleProblem)
	}
	if frameworkProblem := frameworkMismatchProblem(text, intent); frameworkProblem != "" {
		problems = append(problems, requirementID+": the plan names framework "+frameworkProblem)
	}
	if recipientProblem := recipientMismatchProblem(step.Step+" "+step.Because, intent); recipientProblem != "" {
		problems = append(problems, requirementID+": the plan sends to "+recipientProblem)
	}
	if sourceProblem := sourceMismatchProblem(step.Step+" "+step.Because, intent); sourceProblem != "" {
		problems = append(problems, requirementID+": the plan reads "+sourceProblem)
	}
	return problems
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

// scheduleMismatchProblem returns the wrong schedule phrase in the plan, or "" when it agrees.
func scheduleMismatchProblem(planText string, trigger intakemodels.IntentTrigger) string {
	every := strings.ToLower(strings.TrimSpace(trigger.Every))
	cron := strings.TrimSpace(trigger.Cron)
	if every == "" && cron == "" {
		return ""
	}
	expected := "hourly"
	if strings.Contains(every, "day") || every == "24h" || every == "1d" || (cron != "" && cronRunsDaily(cron)) {
		expected = "daily"
	} else if strings.Contains(every, "week") || every == "168h" || (cron != "" && cronRunsWeekly(cron)) {
		expected = "weekly"
	} else if !strings.Contains(every, "hour") && every != "1h" && cron == "" {
		return ""
	}
	if expected == "hourly" {
		if phrase := firstPhrase(planText, "once a day", "once per day", "daily", "once a week", "weekly"); phrase != "" {
			return phrase
		}
		return ""
	}
	if expected == "daily" {
		if phrase := firstPhrase(planText, "every hour", "hourly", "once an hour", "once a week", "weekly"); phrase != "" {
			return phrase
		}
		return ""
	}
	if phrase := firstPhrase(planText, "every hour", "hourly", "once a day", "daily"); phrase != "" {
		return phrase
	}
	return ""
}

// cronRunsDaily reports whether a cron expression runs about once a day.
func cronRunsDaily(cron string) bool {
	fields := strings.Fields(cron)
	return len(fields) == 5 && (fields[1] != "*" || strings.HasPrefix(fields[2], "*/"))
}

// cronRunsWeekly reports whether a cron expression names a day of week.
func cronRunsWeekly(cron string) bool {
	fields := strings.Fields(cron)
	return len(fields) == 5 && fields[4] != "*"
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

// recipientMismatchProblem returns an email in the plan that is not in the intent, or "".
func recipientMismatchProblem(planText string, intent *intakemodels.IntentContract) string {
	emails := planEmailPattern.FindAllString(planText, -1)
	if len(emails) == 0 {
		return ""
	}
	intentText := strings.ToLower(intakemodelsText(intent))
	for _, email := range emails {
		if !strings.Contains(intentText, strings.ToLower(email)) {
			return email
		}
	}
	return ""
}

// sourceMismatchProblem returns a URL in the plan that is not in the intent, or "".
func sourceMismatchProblem(planText string, intent *intakemodels.IntentContract) string {
	urls := planURLPattern.FindAllString(planText, -1)
	if len(urls) == 0 {
		return ""
	}
	intentText := strings.ToLower(intakemodelsText(intent))
	for _, url := range urls {
		trimmed := strings.TrimRight(url, ".,;")
		if !strings.Contains(intentText, strings.ToLower(trimmed)) {
			return trimmed
		}
	}
	return ""
}

// intakemodelsText joins the intent fields that can carry a fixed value.
func intakemodelsText(intent *intakemodels.IntentContract) string {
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
	return strings.Join(parts, " ")
}

// missingApprovalProblem reports a missing approval step when the signed level needs a person.
func missingApprovalProblem(steps []designmodels.DesignPlanStep, intent *intakemodels.IntentContract,
	requirements []shared.TaskCardRequirement) (string, string) {
	if intent == nil || intent.Autonomy == intakemodels.AutonomyAutomatic || intent.Autonomy == "" {
		return "", ""
	}
	for _, step := range steps {
		text := strings.ToLower(step.Step + " " + step.Because + " " + strings.Join(step.Serves, " "))
		if strings.Contains(text, "approv") || strings.Contains(text, "human gate") || strings.Contains(text, "approval.ask") {
			return "", ""
		}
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
	return approvalID + ": missing approval", approvalID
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

// DecodeDesignPlanJSON reads one plan JSON object and returns its shape failed points.
func DecodeDesignPlanJSON(raw json.RawMessage) (designmodels.DesignPlan, []string) {
	var plan designmodels.DesignPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return designmodels.DesignPlan{}, []string{"the plan is not JSON: " + err.Error()}
	}
	problems := ValidateDesignPlan(plan)
	return plan, problems
}
