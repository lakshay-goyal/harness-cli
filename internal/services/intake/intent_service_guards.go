package intake

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
)

// The text patterns the intent rules check against.
var (
	LowercaseNamePattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	assumptionSlotPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`) // adopt (S64) records dotted slots like spec.nodes.send.effects
	successCriterionPattern  = regexp.MustCompile(`^SC[1-9][0-9]*$`)
	failureEventPattern      = regexp.MustCompile(`^[a-z0-9_]+$`)
	intentContentHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// cronFieldCount is how many space-separated fields a cron line has (minute hour day month weekday).
const cronFieldCount = 5

// localTimezoneName is the Go name for "whatever zone this computer is in", which hides the owner's real zone.
const localTimezoneName = "Local"

// intentWholePath is the problem path for a rule about the whole contract.
const intentWholePath = "(intent)"

// guardIntentExists makes sure there is an intent.yaml to read.
func (service *intentService) guardIntentExists() error {
	exists, err := service.intentRepository.IntentExists()
	if err != nil {
		service.logger.Error("checking for the intent contract failed", "error", err)
		return intakeerrors.NewErrLoadingIntent(err)
	}
	if !exists {
		return intakeerrors.NewErrIntentNotFound(service.intentRepository.StorageLocation())
	}
	return nil
}

// loadIntent reads intent.yaml and turns each kind of failure into its typed error.
func (service *intentService) loadIntent() (*intakemodels.IntentContract, error) {
	intent, err := service.intentRepository.FindIntent()
	if err == nil {
		return intent, nil
	}

	location := service.intentRepository.StorageLocation()
	var decodeError *intakerepositories.IntentDecodeError
	if errors.As(err, &decodeError) {
		service.logger.Warn("the intent contract is malformed", "location", location, "error", err)
		return nil, intakeerrors.NewErrIntentMalformed(location, err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, intakeerrors.NewErrIntentNotFound(location)
	}
	service.logger.Error("loading the intent contract failed", "location", location, "error", err)
	return nil, intakeerrors.NewErrLoadingIntent(err)
}

// checkIntentRules runs rules V01–V36 in order and returns every problem found.
// contentHash and hashError are the result of hashing the same contract.
func checkIntentRules(intent *intakemodels.IntentContract, contentHash string, hashError error) []sharedmodels.ValidationProblem {
	problems := []sharedmodels.ValidationProblem{}
	problems = append(problems, checkSchemaVersion(intent.SchemaVersion)...)
	problems = append(problems, checkGoal(intent.Goal)...)
	problems = append(problems, checkOwnerTimezone(intent.OwnerTimezone)...)
	problems = append(problems, checkTrigger(intent.Trigger)...)
	problems = append(problems, checkNamedSources("inputs", intent.Inputs)...)
	problems = append(problems, checkNamedSources("outputs", intent.Outputs)...)
	problems = append(problems, checkAutonomy(intent)...)
	problems = append(problems, checkIrreversibleActions(intent.IrreversibleActions)...)
	problems = append(problems, checkConstraints(intent.Constraints)...)
	problems = append(problems, checkSuccessCriteria(intent.SuccessCriteria)...)
	problems = append(problems, checkBudget(intent.Budget)...)
	problems = append(problems, checkFailurePolicy(intent.FailurePolicy)...)
	problems = append(problems, CheckAssumptions(intent.Assumptions)...)
	problems = append(problems, checkContentHash(hashError)...)
	problems = append(problems, checkSignature(intent.Signature, contentHash, hashError)...)
	return problems
}

// oneProblem builds a list holding one problem, so each rule can return in one line.
func oneProblem(path string, message string) []sharedmodels.ValidationProblem {
	return []sharedmodels.ValidationProblem{{Path: path, Message: message}}
}

// IsBlank is true for text that is empty or only spaces.
func IsBlank(text string) bool {
	return strings.TrimSpace(text) == ""
}

// checkSchemaVersion is V01: this Forge reads version 1 only.
func checkSchemaVersion(schemaVersion int) []sharedmodels.ValidationProblem {
	if schemaVersion == intakemodels.CurrentIntentSchemaVersion {
		return nil
	}
	message := fmt.Sprintf("unsupported version %d (this Forge reads version %d)", schemaVersion, intakemodels.CurrentIntentSchemaVersion)
	return oneProblem("schema_version", message)
}

// checkGoal is V02: the goal is required.
func checkGoal(goal string) []sharedmodels.ValidationProblem {
	if !IsBlank(goal) {
		return nil
	}
	return oneProblem("goal", "goal is required")
}

// checkOwnerTimezone is V03: the owner's zone must be a real, named IANA zone.
func checkOwnerTimezone(timezone string) []sharedmodels.ValidationProblem {
	if isNamedTimezone(timezone) {
		return nil
	}
	message := fmt.Sprintf("owner_timezone must be an IANA time zone such as Europe/Berlin, got %q", timezone)
	return oneProblem("owner_timezone", message)
}

// isNamedTimezone refuses blank, Local and template values, which time.LoadLocation would accept or misread.
func isNamedTimezone(timezone string) bool {
	if IsBlank(timezone) || timezone == localTimezoneName || strings.Contains(timezone, "${") {
		return false
	}
	_, err := time.LoadLocation(timezone)
	return err == nil
}

// checkTrigger runs V04–V07. V05 and V07 only look at the type they name, so an unknown type gets V04 alone.
func checkTrigger(trigger intakemodels.IntentTrigger) []sharedmodels.ValidationProblem {
	problems := checkTriggerType(trigger.Type)
	problems = append(problems, checkScheduleTrigger(trigger)...)
	problems = append(problems, checkCronShape(trigger.Cron)...)
	problems = append(problems, checkTriggerFieldsForType(trigger)...)
	return problems
}

// checkTriggerType is V04: the trigger is a schedule, a webhook, polling or manual.
func checkTriggerType(triggerType string) []sharedmodels.ValidationProblem {
	switch triggerType {
	case intakemodels.IntentTriggerSchedule, intakemodels.IntentTriggerWebhook, intakemodels.IntentTriggerPoll, intakemodels.IntentTriggerManual:
		return nil
	}
	return oneProblem("trigger.type", "trigger type must be one of schedule, webhook, poll, manual")
}

// checkScheduleTrigger is V05: a schedule needs exactly one of every or cron.
func checkScheduleTrigger(trigger intakemodels.IntentTrigger) []sharedmodels.ValidationProblem {
	if trigger.Type != intakemodels.IntentTriggerSchedule {
		return nil
	}
	if IsBlank(trigger.Every) != IsBlank(trigger.Cron) {
		return nil
	}
	return oneProblem("trigger", "a schedule trigger needs exactly one of every or cron")
}

// checkCronShape is V06: a cron line has 5 fields. Full parsing belongs to the cron package (S10).
func checkCronShape(cron string) []sharedmodels.ValidationProblem {
	if cron == "" || len(strings.Fields(cron)) == cronFieldCount {
		return nil
	}
	return oneProblem("trigger.cron", "cron must have 5 fields (minute hour day month weekday)")
}

// checkTriggerFieldsForType is V07: poll needs every and no cron; webhook and manual take neither.
func checkTriggerFieldsForType(trigger intakemodels.IntentTrigger) []sharedmodels.ValidationProblem {
	switch trigger.Type {
	case intakemodels.IntentTriggerPoll:
		if IsBlank(trigger.Every) {
			return oneProblem("trigger", "a poll trigger needs every")
		}
		if !IsBlank(trigger.Cron) {
			return oneProblem("trigger", "a poll trigger takes no cron")
		}
	case intakemodels.IntentTriggerWebhook, intakemodels.IntentTriggerManual:
		if !IsBlank(trigger.Every) || !IsBlank(trigger.Cron) {
			return oneProblem("trigger", fmt.Sprintf("a %s trigger takes no every or cron", trigger.Type))
		}
	}
	return nil
}

// checkNamedSources runs V08–V10 on each input or output, entry by entry.
func checkNamedSources(listName string, sources []intakemodels.NamedSource) []sharedmodels.ValidationProblem {
	problems := []sharedmodels.ValidationProblem{}
	seenNames := map[string]bool{}
	for index, source := range sources {
		entryPath := fmt.Sprintf("%s[%d]", listName, index)
		problems = append(problems, checkSourceName(entryPath, source.Name)...)
		problems = append(problems, checkSourceNameIsNew(entryPath, source.Name, seenNames)...)
		problems = append(problems, checkSourceHasOneValue(entryPath, source)...)
		seenNames[source.Name] = true
	}
	return problems
}

// checkSourceName is V08: names are lowercase letters, digits and _, starting with a letter.
func checkSourceName(entryPath string, name string) []sharedmodels.ValidationProblem {
	if LowercaseNamePattern.MatchString(name) {
		return nil
	}
	return oneProblem(entryPath+".name", "name must be lowercase letters, digits and _ and start with a letter")
}

// checkSourceNameIsNew is V09: a name appears once per list.
func checkSourceNameIsNew(entryPath string, name string, seenNames map[string]bool) []sharedmodels.ValidationProblem {
	if !seenNames[name] {
		return nil
	}
	return oneProblem(entryPath+".name", fmt.Sprintf("name %q is used twice", name))
}

// checkSourceHasOneValue is V10: a source has a text value or settings, not both and not neither.
func checkSourceHasOneValue(entryPath string, source intakemodels.NamedSource) []sharedmodels.ValidationProblem {
	hasValue := !IsBlank(source.Value)
	hasSettings := len(source.Settings) > 0
	if hasValue != hasSettings {
		return nil
	}
	return oneProblem(entryPath, "give either a value or settings")
}

// checkAutonomy runs V11–V15: the level, the canary runs, and the L3 limits of PRD §14.
func checkAutonomy(intent *intakemodels.IntentContract) []sharedmodels.ValidationProblem {
	problems := checkAutonomyLevel(intent.Autonomy)
	problems = append(problems, checkCanaryRunsNotNegative(intent.CanaryRuns)...)
	problems = append(problems, checkCanaryRunsForL2(intent.Autonomy, intent.CanaryRuns)...)
	problems = append(problems, checkL3HasNoFinancialActions(intent.Autonomy, intent.IrreversibleActions)...)
	problems = append(problems, checkL3HasIrreversibleActionsAnswer(intent.Autonomy, intent.Assumptions)...)
	return problems
}

// checkAutonomyLevel is V11: autonomy is one of L0–L3.
func checkAutonomyLevel(autonomy intakemodels.AutonomyLevel) []sharedmodels.ValidationProblem {
	switch autonomy {
	case intakemodels.AutonomyDraftOnly, intakemodels.AutonomyApproveEach, intakemodels.AutonomyApproveFirstRuns, intakemodels.AutonomyAutomatic:
		return nil
	}
	return oneProblem("autonomy", "autonomy must be one of L0, L1, L2, L3")
}

// checkCanaryRunsNotNegative is V12.
func checkCanaryRunsNotNegative(canaryRuns int) []sharedmodels.ValidationProblem {
	if canaryRuns >= 0 {
		return nil
	}
	return oneProblem("canary_runs", "canary_runs cannot be negative")
}

// checkCanaryRunsForL2 is V13: L2 approves the first N runs, so N must be at least 1.
func checkCanaryRunsForL2(autonomy intakemodels.AutonomyLevel, canaryRuns int) []sharedmodels.ValidationProblem {
	if autonomy != intakemodels.AutonomyApproveFirstRuns || canaryRuns >= 1 {
		return nil
	}
	return oneProblem("canary_runs", "autonomy L2 needs canary_runs of at least 1")
}

// checkL3HasNoFinancialActions is V14: one problem per irreversible financial action under L3.
func checkL3HasNoFinancialActions(autonomy intakemodels.AutonomyLevel, actions []intakemodels.IrreversibleAction) []sharedmodels.ValidationProblem {
	if autonomy != intakemodels.AutonomyAutomatic {
		return nil
	}
	problems := []sharedmodels.ValidationProblem{}
	for _, action := range actions {
		if !action.Financial {
			continue
		}
		message := fmt.Sprintf("L3 is not allowed for irreversible financial actions (%q); use L1 or L2", action.Action)
		problems = append(problems, oneProblem("autonomy", message)...)
	}
	return problems
}

// checkL3HasIrreversibleActionsAnswer is V15: under L3 the user must have answered (not Forge assumed)
// the irreversible-actions question. Unknown is not a pass.
func checkL3HasIrreversibleActionsAnswer(autonomy intakemodels.AutonomyLevel, assumptions []intakemodels.Assumption) []sharedmodels.ValidationProblem {
	if autonomy != intakemodels.AutonomyAutomatic {
		return nil
	}
	for _, assumption := range assumptions {
		if assumption.Slot == intakemodels.IrreversibleActionsSlot && !assumption.Assumed {
			return nil
		}
	}
	return oneProblem("autonomy", "L3 needs the user's answer about irreversible actions")
}

// checkIrreversibleActions is V16: every irreversible action says what it is.
func checkIrreversibleActions(actions []intakemodels.IrreversibleAction) []sharedmodels.ValidationProblem {
	problems := []sharedmodels.ValidationProblem{}
	for index, action := range actions {
		if IsBlank(action.Action) {
			problems = append(problems, oneProblem(fmt.Sprintf("irreversible_actions[%d].action", index), "action is required")...)
		}
	}
	return problems
}

// checkConstraints is V17: no constraint is empty.
func checkConstraints(constraints []string) []sharedmodels.ValidationProblem {
	problems := []sharedmodels.ValidationProblem{}
	for index, constraint := range constraints {
		if IsBlank(constraint) {
			problems = append(problems, oneProblem(fmt.Sprintf("constraints[%d]", index), "constraint is empty")...)
		}
	}
	return problems
}

// checkSuccessCriteria runs V18–V25: at least one criterion, then each criterion in list order.
func checkSuccessCriteria(criteria []intakemodels.SuccessCriterion) []sharedmodels.ValidationProblem {
	if len(criteria) == 0 {
		return oneProblem("success_criteria", "at least one success criterion is required")
	}

	problems := []sharedmodels.ValidationProblem{}
	seenIDs := map[string]bool{}
	for index, criterion := range criteria {
		criterionPath := fmt.Sprintf("success_criteria[%d]", index)
		problems = append(problems, checkCriterionID(criterionPath, criterion.ID, seenIDs)...)
		problems = append(problems, checkCriterionText(criterionPath, criterion.Text)...)
		problems = append(problems, checkCriterionCheck(criterionPath, criterion.Check)...)
		problems = append(problems, checkCriterionRubric(criterionPath, criterion)...)
		problems = append(problems, checkCriterionOrigin(criterionPath, criterion)...)
		seenIDs[criterion.ID] = true
	}
	return problems
}

// checkCriterionID is V19 (shape SC1, SC2 …) and V20 (no id twice).
func checkCriterionID(criterionPath string, id string, seenIDs map[string]bool) []sharedmodels.ValidationProblem {
	if !successCriterionPattern.MatchString(id) {
		return oneProblem(criterionPath+".id", "id must look like SC1")
	}
	if seenIDs[id] {
		return oneProblem(criterionPath+".id", fmt.Sprintf("id %q is used twice", id))
	}
	return nil
}

// checkCriterionText is V21.
func checkCriterionText(criterionPath string, text string) []sharedmodels.ValidationProblem {
	if !IsBlank(text) {
		return nil
	}
	return oneProblem(criterionPath+".text", "text is required")
}

// checkCriterionCheck is V22: a criterion is checked deterministically, by a judge, or on a simulated clock.
func checkCriterionCheck(criterionPath string, check string) []sharedmodels.ValidationProblem {
	switch check {
	case intakemodels.CriterionCheckDeterministic, intakemodels.CriterionCheckJudge, intakemodels.CriterionCheckSimulatedClock:
		return nil
	}
	return oneProblem(criterionPath+".check", "check must be one of deterministic, judge, simulated-clock")
}

// checkCriterionRubric is V23 (judge needs a rubric), V24 (only judge takes one) and V25 (relative path inside the project).
func checkCriterionRubric(criterionPath string, criterion intakemodels.SuccessCriterion) []sharedmodels.ValidationProblem {
	rubricPath := criterionPath + ".rubric"
	isJudge := criterion.Check == intakemodels.CriterionCheckJudge
	if isJudge && IsBlank(criterion.Rubric) {
		return oneProblem(rubricPath, "a judge check needs a rubric")
	}

	problems := []sharedmodels.ValidationProblem{}
	if !isJudge && criterion.Rubric != "" {
		problems = append(problems, oneProblem(rubricPath, "only judge checks take a rubric")...)
	}
	if filepath.IsAbs(criterion.Rubric) || strings.Contains(criterion.Rubric, "..") {
		problems = append(problems, oneProblem(rubricPath, "rubric must be a relative path inside the project")...)
	}
	return problems
}

// checkCriterionOrigin checks that a stated origin is user or forge; older files without origin stay valid.
func checkCriterionOrigin(criterionPath string, criterion intakemodels.SuccessCriterion) []sharedmodels.ValidationProblem {
	if criterion.Origin == "" || criterion.Origin == intakemodels.CriterionOriginUser || criterion.Origin == intakemodels.CriterionOriginForge {
		return nil
	}
	return oneProblem(criterionPath+".origin", "origin must be user or forge")
}

// checkBudget is V26: the monthly LLM budget is a real number above 0.
func checkBudget(budget intakemodels.IntentBudget) []sharedmodels.ValidationProblem {
	amount := budget.LLMUSDPerMonth
	if !math.IsNaN(amount) && !math.IsInf(amount, 0) && amount > 0 {
		return nil
	}
	return oneProblem("budget.llm_usd_per_month", "budget must be a number greater than 0")
}

// checkFailurePolicy runs V27–V29: someone is told, on at least one well-named event.
func checkFailurePolicy(failurePolicy intakemodels.FailurePolicy) []sharedmodels.ValidationProblem {
	problems := []sharedmodels.ValidationProblem{}
	if IsBlank(failurePolicy.Notify) {
		problems = append(problems, oneProblem("failure_policy.notify", "failure_policy needs a notify channel")...)
	}
	if len(failurePolicy.On) == 0 {
		problems = append(problems, oneProblem("failure_policy.on", "failure_policy needs at least one event")...)
	}
	for index, event := range failurePolicy.On {
		if !failureEventPattern.MatchString(event) {
			problems = append(problems, oneProblem(fmt.Sprintf("failure_policy.on[%d]", index), "event must be lowercase letters, digits and _")...)
		}
	}
	return problems
}

// CheckAssumptions runs V30 (slot shape) and V31 (no slot twice).
func CheckAssumptions(assumptions []intakemodels.Assumption) []sharedmodels.ValidationProblem {
	problems := []sharedmodels.ValidationProblem{}
	seenSlots := map[string]bool{}
	for index, assumption := range assumptions {
		slotPath := fmt.Sprintf("assumptions[%d].slot", index)
		if !assumptionSlotPattern.MatchString(assumption.Slot) {
			problems = append(problems, oneProblem(slotPath, "slot must be lowercase words (letters, digits, _) joined by dots, starting with a letter")...)
		}
		if seenSlots[assumption.Slot] {
			problems = append(problems, oneProblem(slotPath, fmt.Sprintf("slot %q is recorded twice", assumption.Slot))...)
		}
		seenSlots[assumption.Slot] = true
	}
	return problems
}

// checkContentHash is V32: the contract must be hashable, or it can never be signed.
func checkContentHash(hashError error) []sharedmodels.ValidationProblem {
	if hashError == nil {
		return nil
	}
	return oneProblem(intentWholePath, "cannot compute the content hash: "+hashError.Error())
}

// checkSignature runs V33–V36 when the contract is signed.
func checkSignature(signature *intakemodels.IntentSignature, contentHash string, hashError error) []sharedmodels.ValidationProblem {
	if signature == nil {
		return nil
	}

	problems := []sharedmodels.ValidationProblem{}
	if IsBlank(signature.SignedBy) {
		problems = append(problems, oneProblem("signature.signed_by", "signed_by is required")...)
	}
	if signature.SignedAt.IsZero() {
		problems = append(problems, oneProblem("signature.signed_at", "signed_at is required")...)
	}
	problems = append(problems, checkSignedContentHash(signature.ContentHash, contentHash, hashError)...)
	return problems
}

// checkSignedContentHash is V35 (64 lowercase hex) and V36 (the content still matches what was signed).
func checkSignedContentHash(signedHash string, contentHash string, hashError error) []sharedmodels.ValidationProblem {
	if !intentContentHashPattern.MatchString(signedHash) {
		return oneProblem("signature.content_hash", "content_hash must be 64 lowercase hex characters")
	}
	if hashError != nil || signedHash == contentHash {
		return nil
	}
	return oneProblem("signature.content_hash", "the intent changed after it was signed; sign it again")
}
