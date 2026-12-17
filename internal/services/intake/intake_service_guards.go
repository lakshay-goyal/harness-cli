package intake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	compiletargetdefs "harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The reasons checkSlotValue gives (spec S29 §4.6).
const (
	intakeBudgetReason   = "budget must be a number of US dollars greater than 0, such as 20"
	intakeTimezoneReason = "must be an IANA time zone such as Europe/Berlin"
)

// Shared slot specificity words and simple slot answers.
const (
	slotSpecificSource   = "source"
	slotSpecificSchedule = "schedule"
	slotAnswerUpdates    = "updates"
	slotAnswerOnlyMe     = "only_me"
)

// minIntakeEvidenceLength is the fewest runes a prefill's evidence may have.
const minIntakeEvidenceLength = 3

// intakeBudgetSuffixes are the trailing words a budget answer may carry; they are dropped in this order.
var intakeBudgetSuffixes = []string{"per month", "/month", "USD", "usd"}

// intakeConfirmWhenGoalChangesSlots are the safety slots whose saved answer is not reused silently for a different
// goal: it is offered as the default instead, so one Enter keeps it (feature 008).
var intakeConfirmWhenGoalChangesSlots = []string{"autonomy", "irreversible_actions"}

// intakeNeverPrefilledSlots are always asked, assumed or derived, never read from the goal by a model (S03).
var intakeNeverPrefilledSlots = []string{"framework", "autonomy", "irreversible_actions", "owner_timezone", "budget", "failure_notify"}

// intakeRubricPathPattern is the shape of a judge criterion's rubric path, such as rubrics/tone.md.
var intakeRubricPathPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_./-]{0,199}$`)

// PrepareIntakeRequest checks the request before anything is asked or saved. It reads slot ids and framework names
// trimmed and lower-cased, and refuses a request that forgets or changes the framework fixed at login. A nil config
// service means no framework is fixed.
func PrepareIntakeRequest(config types.ProjectConfigService, request requests.IntakeRequest) (requests.IntakeRequest, error) {
	if err := request.Validate(); err != nil {
		return requests.IntakeRequest{}, err
	}
	request, err := withCleanSlotNames(request)
	if err != nil || config == nil {
		return request, err
	}
	savedConfig, err := config.LoadConfig()
	if err != nil || IsBlank(savedConfig.Framework) {
		return request, err
	}
	fixedFramework, err := knownFramework(savedConfig.Framework)
	if err != nil {
		return requests.IntakeRequest{}, err
	}
	if requestReplacesFramework(request, fixedFramework) {
		return requests.IntakeRequest{}, sharederrors.NewErrFrameworkIsFixed(fixedFramework, KnownFrameworks())
	}
	// What is left names the framework the project already has: there is nothing to change or to ask.
	request.ChangeAnswers = withoutFrameworkChanges(request.ChangeAnswers)
	return request, nil
}

// withCleanSlotNames returns a copy of the request with every slot id, and the answer of a framework change, trimmed
// and lower-cased. A framework Forge cannot build is refused.
func withCleanSlotNames(request requests.IntakeRequest) (requests.IntakeRequest, error) {
	forgetAnswers := []string{}
	for _, slotID := range request.ForgetAnswers {
		forgetAnswers = append(forgetAnswers, cleanSlotName(slotID))
	}
	changeAnswers := []requests.IntakeAnswerChange{}
	for _, change := range request.ChangeAnswers {
		change.Slot = cleanSlotName(change.Slot)
		if change.Slot == intakemodels.FrameworkSlot {
			framework, err := knownFramework(change.Answer)
			if err != nil {
				return requests.IntakeRequest{}, err
			}
			change.Answer = framework
		}
		changeAnswers = append(changeAnswers, change)
	}
	request.ForgetAnswers, request.ChangeAnswers = forgetAnswers, changeAnswers
	return request, nil
}

// cleanSlotName is how Forge reads a slot id that was typed by hand or by a model.
func cleanSlotName(slotID string) string {
	return strings.ToLower(strings.TrimSpace(slotID))
}

// requestReplacesFramework reports whether the request forgets the framework or changes it to another one.
func requestReplacesFramework(request requests.IntakeRequest, fixedFramework string) bool {
	if shared.IsOneOf(intakemodels.FrameworkSlot, request.ForgetAnswers) {
		return true
	}
	for _, change := range request.ChangeAnswers {
		if change.Slot == intakemodels.FrameworkSlot && change.Answer != fixedFramework {
			return true
		}
	}
	return false
}

// withoutFrameworkChanges returns the changes of every slot but the framework.
func withoutFrameworkChanges(changes []requests.IntakeAnswerChange) []requests.IntakeAnswerChange {
	kept := []requests.IntakeAnswerChange{}
	for _, change := range changes {
		if change.Slot != intakemodels.FrameworkSlot {
			kept = append(kept, change)
		}
	}
	return kept
}

// guardIntentNotSigned stops the intake when intent.yaml is already signed. A malformed file counts as
// unsigned and is replaced at the end; a file that cannot be read stops the intake (ErrLoadingIntent).
func (service *intakeService) guardIntentNotSigned() error {
	intentRepository := service.dependencies.IntentRepository
	exists, err := intentRepository.IntentExists()
	if err != nil {
		service.logger.Error("checking for the intent contract failed", "error", err)
		return intakeerrors.NewErrLoadingIntent(err)
	}
	if !exists {
		return nil
	}
	intent, err := intentRepository.FindIntent()
	var decodeError *intakerepositories.IntentDecodeError
	if errors.As(err, &decodeError) || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		service.logger.Error("loading the intent contract failed", "error", err)
		return intakeerrors.NewErrLoadingIntent(err)
	}
	if intent.Signature != nil {
		return intakeerrors.NewErrIntentAlreadySigned(intentRepository.StorageLocation())
	}
	return nil
}

// startIntakePhase starts the intake phase, or resumes it when an earlier run left it running.
func (service *intakeService) startIntakePhase() error {
	return service.dependencies.PhaseService.StartPhase(sharedmodels.PhaseIntake)
}

// checkUsePolicy classifies the goal. A refusal blocks the intake phase and is returned unchanged;
// any other error (classifier failed, cancelled) is returned unchanged and leaves the phase running.
func (service *intakeService) checkUsePolicy(ctx context.Context, goal string) (sharedmodels.PolicyVerdict, error) {
	verdict, err := service.dependencies.UsePolicyService.ClassifyRequest(ctx, goal)
	if err == nil {
		return verdict, nil
	}
	var refusal *sharederrors.ErrRequestRefused
	if !errors.As(err, &refusal) {
		return sharedmodels.PolicyVerdict{}, err
	}
	reason := fmt.Sprintf("the use policy refused the request (%s)", refusal.Category)
	if blockError := service.dependencies.PhaseService.BlockPhase(sharedmodels.PhaseIntake, reason); blockError != nil {
		service.logger.Error("blocking the intake phase failed", "error", blockError)
	}
	return sharedmodels.PolicyVerdict{}, err
}

// matchAndPinRecipe finds the recipe for the goal, loads it and pins its version in forge.lock.
// It returns nil when no recipe fits; the base slots are then used alone.
func (service *intakeService) matchAndPinRecipe(ctx context.Context, goal string) (*intakemodels.Recipe, error) {
	if err := isIntakeCancelled(ctx); err != nil {
		return nil, err
	}
	recipeService := service.dependencies.RecipeService
	summary, err := recipeService.MatchRecipe(goal)
	if err != nil || summary == nil {
		return nil, err
	}
	recipe, err := recipeService.GetRecipe(summary.ID)
	if err != nil {
		return nil, err
	}
	if err := recipeService.PinRecipe(summary.ID, summary.Version); err != nil {
		return nil, err
	}
	return recipe, nil
}

// isIntakeCancelled returns ErrIntakeCancelled when the context is done, else nil.
func isIntakeCancelled(ctx context.Context) error {
	if ctx.Err() != nil {
		return intakeerrors.NewErrIntakeCancelled(ctx.Err())
	}
	return nil
}

// checkSlotValue runs the extra value rules of the budget and time zone slots (spec S29 §4.6).
// It returns "" when the values are fine, else the reason shown to the user.
func (service *intakeService) checkSlotValue(slotID string, values []string) string {
	for _, value := range values {
		if slotID == "budget" {
			if _, isValid := parseIntakeBudget(value); !isValid {
				return intakeBudgetReason
			}
		}
		if slotID == "owner_timezone" && !isIntakeTimezoneValid(value) {
			return intakeTimezoneReason
		}
	}
	return ""
}

// parseIntakeBudget reads "$20", "20 USD", "15 usd", "12.5/month" or "$20 per month" as US dollars.
// It is valid only for a finite number greater than 0.
func parseIntakeBudget(value string) (float64, bool) {
	amountText := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "$"))
	for _, suffix := range intakeBudgetSuffixes {
		amountText = strings.TrimSpace(strings.TrimSuffix(amountText, suffix))
	}
	amount, err := strconv.ParseFloat(amountText, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return 0, false
	}
	return amount, true
}

// isIntakeTimezoneValid is true for a real IANA zone name; "Local" hides the owner's zone and is refused.
func isIntakeTimezoneValid(value string) bool {
	zoneName := strings.TrimSpace(value)
	if zoneName == "" || zoneName == localTimezoneName {
		return false
	}
	_, err := time.LoadLocation(zoneName)
	return err == nil
}

// isPrefillAllowed checks a prefill's slot and evidence: never a high-leverage slot, never twice, and
// the evidence (at least 3 runes) must appear in the goal after both are normalised.
func (service *intakeService) isPrefillAllowed(slotID string, evidence string, normalizedGoal string, progress *intakeProgress) bool {
	if shared.IsOneOf(slotID, intakeNeverPrefilledSlots) {
		return false
	}
	if progress.appliedPrefills[slotID] {
		return false
	}
	// The user forgot or changed this slot's answer: the goal's old wording must not pull it back.
	if progress.plainSlots[slotID] {
		return false
	}
	normalizedEvidence := normalizeIntakeEvidence(evidence)
	if len([]rune(normalizedEvidence)) < minIntakeEvidenceLength {
		return false
	}
	return strings.Contains(normalizedGoal, normalizedEvidence)
}

// isModelTextAcceptable is true for cleaned model text of 1 to 300 runes.
func (service *intakeService) isModelTextAcceptable(text string) bool {
	runeCount := len([]rune(text))
	return runeCount >= 1 && runeCount <= maxIntakeModelTextLength
}

// acceptCriterion cleans one proposed criterion and returns it with true when it may be kept: text of
// 1–300 runes, a known check, a safe rubric path for a judge check, and no rubric for any other check.
// It also sets Origin and Evidence: the user's words when the evidence occurs and any number is proved.
func (service *intakeService) acceptCriterion(proposed intakeProposedCriterion, intent *intakemodels.IntentContract, inherited *intakemodels.SuccessCriterion) (intakemodels.SuccessCriterion, bool) {
	criterion := intakemodels.SuccessCriterion{
		ID:       proposed.ID,
		Text:     sanitizeIntakeModelText(proposed.Text),
		Check:    proposed.Check,
		Rubric:   proposed.Rubric,
		Evidence: sanitizeIntakeModelText(proposed.Evidence),
	}
	if !service.isModelTextAcceptable(criterion.Text) || !isKnownCriterionCheck(criterion.Check) {
		return intakemodels.SuccessCriterion{}, false
	}
	if criterion.Check != intakemodels.CriterionCheckJudge && criterion.Rubric != "" {
		return intakemodels.SuccessCriterion{}, false
	}
	if criterion.Check == intakemodels.CriterionCheckJudge {
		isSafeRubric := intakeRubricPathPattern.MatchString(criterion.Rubric) && !strings.Contains(criterion.Rubric, "..")
		if !isSafeRubric {
			return intakemodels.SuccessCriterion{}, false
		}
	}
	if criterion.Evidence == "" && inherited != nil {
		criterion.Evidence = inherited.Evidence
	}
	criterion.Origin = service.intakeCriterionOrigin(criterion, intent, inherited)
	return criterion, true
}

// intakeCriterionOrigin marks a criterion user when its evidence occurs in the request/answers and every number
// is in the evidence or derivable from the schedule; else forge.
func (service *intakeService) intakeCriterionOrigin(criterion intakemodels.SuccessCriterion, intent *intakemodels.IntentContract, inherited *intakemodels.SuccessCriterion) string {
	if inherited != nil && inherited.Origin == intakemodels.CriterionOriginForge && criterion.Evidence == inherited.Evidence {
		return intakemodels.CriterionOriginForge
	}
	if criterion.Evidence == "" || !criterionEvidenceOccurs(criterion.Evidence, intent) {
		return intakemodels.CriterionOriginForge
	}
	if !criterionNumbersAreProved(criterion.Text, criterion.Evidence, intent.Trigger, service.currentTime()) {
		return intakemodels.CriterionOriginForge
	}
	return intakemodels.CriterionOriginUser
}

// intakeSourceTexts lists the goal and every answer the user gave, for exact-evidence checks.
func intakeSourceTexts(intent *intakemodels.IntentContract) []string {
	if intent == nil {
		return nil
	}
	texts := []string{intent.Goal}
	for _, assumption := range intent.Assumptions {
		if assumption.Assumed {
			continue
		}
		texts = append(texts, assumption.Value)
	}
	return texts
}

// criterionEvidenceOccurs reports whether normalized evidence is a substring of the goal or an answer.
func criterionEvidenceOccurs(evidence string, intent *intakemodels.IntentContract) bool {
	normalizedEvidence := normalizeIntakeEvidence(evidence)
	if normalizedEvidence == "" {
		return false
	}
	for _, text := range intakeSourceTexts(intent) {
		if strings.Contains(normalizeIntakeEvidence(text), normalizedEvidence) {
			return true
		}
	}
	return false
}

var criterionNumberPattern = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)

// criterionNumbersAreProved checks the number rule: each number in the criterion occurs in the evidence or derives
// from the schedule (for example "1 per day" with a daily schedule).
func criterionNumbersAreProved(criterionText string, evidence string, trigger intakemodels.IntentTrigger, now time.Time) bool {
	evidenceNumbers := criterionNumberPattern.FindAllString(normalizeIntakeEvidence(evidence), -1)
	for _, number := range criterionNumberPattern.FindAllString(criterionText, -1) {
		if shared.IsOneOf(number, evidenceNumbers) {
			continue
		}
		if numberDerivesFromSchedule(number, criterionText, trigger, now) {
			continue
		}
		return false
	}
	return true
}

// numberDerivesFromSchedule says whether the number equals the schedule's fire count for the criterion's period.
// Numbers written in the schedule expression do not prove a criterion: "every 2 hours" fires 12 times a day.
func numberDerivesFromSchedule(number string, criterionText string, trigger intakemodels.IntentTrigger, now time.Time) bool {
	expression := strings.TrimSpace(trigger.Every)
	if expression == "" {
		expression = strings.TrimSpace(trigger.Cron)
	}
	if expression == "" {
		return false
	}
	period, hasPeriod := criterionSchedulePeriod(criterionText)
	if !hasPeriod {
		return false
	}
	schedule, err := cron.Parse(normalizeScheduleText(expression))
	if err != nil {
		schedule, err = cron.Parse(expression)
	}
	if err != nil {
		return false
	}
	value, parseErr := strconv.Atoi(number)
	if parseErr != nil {
		return false
	}
	from := now.UTC()
	until := from.Add(period)
	return cron.CountFireTimes(schedule, time.UTC, from, until) == value
}

// criterionSchedulePeriod reads an explicit period from the criterion text; without one, a fire count proves nothing.
func criterionSchedulePeriod(criterionText string) (time.Duration, bool) {
	lower := strings.ToLower(criterionText)
	switch {
	case shared.HasAnyText(lower, []string{"per hour", "an hour", "each hour", "hourly", "every hour"}):
		return time.Hour, true
	case shared.HasAnyText(lower, []string{"per week", "a week", "each week", "weekly", "every week"}):
		return 7 * 24 * time.Hour, true
	case shared.HasAnyText(lower, []string{"per month", "a month", "each month", "monthly", "every month"}):
		return 30 * 24 * time.Hour, true
	case shared.HasAnyText(lower, []string{"per day", "a day", "each day", "daily", "every day"}):
		return 24 * time.Hour, true
	}
	return 0, false
}

// isForgeCriterionNote reports whether the criterion with the id is a Forge note kept by an --answers run.
// Such notes never block signing; an accepted Forge criterion in an interactive run still does.
func isForgeCriterionNote(criteria []intakemodels.SuccessCriterion, id string) bool {
	for _, criterion := range criteria {
		if criterion.ID == id {
			return criterion.Origin == intakemodels.CriterionOriginForge && criterion.Note
		}
	}
	return false
}

// collectSigningProblems lists everything that stops the intent from being signed (spec S29 §4.4):
// the S04 rules, the untestable criteria, then the required slots that are still open.
func (service *intakeService) collectSigningProblems(intent *intakemodels.IntentContract, recipe *intakemodels.Recipe) []string {
	unsigned := intentWithoutSignature(intent)
	problems := []string{}
	for _, problem := range service.dependencies.IntentService.CheckIntent(unsigned) {
		problems = append(problems, problem.Path+": "+problem.Message)
	}
	for _, untestable := range service.dependencies.SlotEngine.FindUntestableCriteria(unsigned) {
		if isForgeCriterionNote(unsigned.SuccessCriteria, untestable.ID) {
			continue
		}
		problem := "success_criteria " + untestable.ID + ": " + untestable.Reason
		if !shared.IsOneOf(problem, problems) {
			problems = append(problems, problem)
		}
	}
	for _, state := range service.dependencies.SlotEngine.OpenSlots(unsigned, service.interviewRecipe(recipe, unsigned)) {
		if state.Slot.Required && !state.Filled {
			problems = append(problems, "slot "+state.Slot.ID+": required and still open")
		}
	}
	for _, assumption := range unsigned.Assumptions {
		if assumption.Unresolved {
			problems = append(problems, unresolvedSlotProblem(assumption.Slot))
		}
	}
	return problems
}

// unresolvedSlotProblem is the signing problem for a slot that stayed vague after its one follow-up.
func unresolvedSlotProblem(slotID string) string {
	if slotID == "inputs" {
		return "slot inputs: unresolved source; signing needs a specific source"
	}
	return "slot " + slotID + ": unresolved after a vague follow-up"
}

// guardIntentSignable returns ErrIntentNotSignable when the intent has at least one signing problem.
func (service *intakeService) guardIntentSignable(intent *intakemodels.IntentContract, recipe *intakemodels.Recipe) error {
	problems := service.collectSigningProblems(intent, recipe)
	if len(problems) > 0 {
		return intakeerrors.NewErrIntentNotSignable(problems)
	}
	return nil
}

// guardUsePolicyStillAllows re-runs the use policy on the goal in the file (D11) and fails closed:
// a refusal or classifier error is returned unchanged, a different regulated domain is a signing
// problem, and a regulated intent may not have autonomy above L1.
func (service *intakeService) guardUsePolicyStillAllows(ctx context.Context, intent *intakemodels.IntentContract) error {
	usePolicyService := service.dependencies.UsePolicyService
	verdict, err := usePolicyService.ClassifyRequest(ctx, intent.Goal)
	if err != nil {
		return err
	}
	if verdict.RegulatedDomain != intent.RegulatedDomain {
		problem := fmt.Sprintf("regulated_domain: the use policy marks this goal as %q; run \"forge intake\" again", verdict.RegulatedDomain)
		return intakeerrors.NewErrIntentNotSignable([]string{problem})
	}
	return usePolicyService.CheckIntentAutonomy(intent)
}

// credentialRequestWords are the words that make an interviewer question a request for a secret. Forge never asks
// for one during intake: the build lists the credentials in .env and the user fills them in (feature 006).
var credentialRequestWords = []string{
	"password", "passcode", "api key", "api-key", "apikey", "access key", "secret", "token", "credential",
	"private key", "client id", "client secret", "login details", "sign-in details",
}

// isSavedAnswerForThisGoal reports whether a saved answer may fill its slot without asking: any slot for the same
// goal, and every slot except the safety slots for a changed goal.
func isSavedAnswerForThisGoal(savedAnswer intakemodels.SavedAnswer, goal string) bool {
	if !isOneOfIgnoringCase(savedAnswer.Slot, intakeConfirmWhenGoalChangesSlots) {
		return true
	}
	return normalizeQuestionText(savedAnswer.Goal) == normalizeQuestionText(goal)
}

// AsksForCredential reports whether the text mentions a credential, ignoring case. Such a reworded question is
// dropped and the slot's own wording is asked instead, and the agent never saves the answer to such a question.
func AsksForCredential(text string) bool {
	lowerText := strings.ToLower(text)
	for _, word := range credentialRequestWords {
		if strings.Contains(lowerText, word) {
			return true
		}
	}
	return false
}

// guardAnswerChangesHaveKnownSlots checks that every changed slot is one the interview asks and returns the new
// values of each slot, in the order given (several changes to one slot, like two constraints, become two values).
func guardAnswerChangesHaveKnownSlots(changes []requests.IntakeAnswerChange, slotsByID map[string]intakemodels.RecipeSlot) (map[string][]string, error) {
	changedValues := map[string][]string{}
	for _, change := range changes {
		if _, isKnown := slotsByID[change.Slot]; !isKnown {
			reason := fmt.Sprintf("unknown slot %q; the slots are: %s", change.Slot, strings.Join(sortedSlotIDs(slotsByID), ", "))
			return nil, sharederrors.NewErrInvalidInput("change_answers.slot", reason)
		}
		changedValues[change.Slot] = append(changedValues[change.Slot], strings.TrimSpace(change.Answer))
	}
	return changedValues, nil
}

// sortedSlotIDs returns the slot ids in alphabetical order.
func sortedSlotIDs(slotsByID map[string]intakemodels.RecipeSlot) []string {
	slotIDs := []string{}
	for slotID := range slotsByID {
		slotIDs = append(slotIDs, slotID)
	}
	sort.Strings(slotIDs)
	return slotIDs
}

// ---- S03: specificity checks, follow-up options, contradictions and framework fit ----

var intakeEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
var intakeURLPattern = regexp.MustCompile(`https?://[^\s)]+`)

// genericSourcePhrases are answers that name no real source.
var genericSourcePhrases = []string{
	"news feed", "feed", "the internet", "internet", "my data", "data", "the web", "web", "online",
	"news", "my news", slotAnswerUpdates, "my updates", "information", "my information", "content", "my content",
	"email", "my email", "emails", "my emails", "the news", "stuff", "things", "search", "query",
	"google news", "news updates", "email updates", "rss feed", "atom feed", "my feed", "the feed",
	"search the internet", "internet search", "search online", "online search",
}

// placeholderSourceMarkers are offered choice texts that ask for a value instead of giving one.
var placeholderSourceMarkers = []string{
	"the topic", "you give me", "you name", "a feed address", "suggest three", "give a specific",
	"type the value", "the account owner", "the value you mean",
}

// genericSourceWords are words that add no specificity to a source answer.
var genericSourceWords = map[string]bool{
	"the": true, "my": true, "a": true, "an": true, "of": true, "from": true, "for": true, "me": true,
	"news": true, "feed": true, "feeds": true, "data": true, "internet": true, "web": true, "online": true,
	"new": true, "stuff": true, "things": true, slotAnswerUpdates: true, "update": true, "content": true,
	"information": true, "some": true, "all": true, "daily": true, "hourly": true, "latest": true,
	"google": true, "search": true, "query": true, "look": true, "up": true, "topic": true, "address": true,
	"suggest": true, "three": true, "give": true, "value": true, "mean": true, "checked": true, "yet": true,
	"rss": true, "atom": true, "please": true, "pls": true, "plz": true, "thanks": true, "thank": true,
	"asap": true, "kindly": true, "now": true, "today": true, "soon": true, "help": true, "want": true,
	"need": true, "would": true, "like": true, "can": true, "could": true, "you": true, "your": true,
	"i": true, "we": true, "just": true, "only": true, "maybe": true, "perhaps": true, "anything": true,
	"something": true, "whatever": true, "think": true, "sure": true, "idea": true,
}

// namedSourceSystems are systems a request can read from when it also says what to read there.
var namedSourceSystems = []string{
	"gmail", "slack", "sheet", "sheets", "notion", "github", "email", "inbox", "calendar", "drive",
	"jira", "linear", "rss", "atom", "youtube", "reddit", "twitter", "x.com", "database", "folder",
	"website", "blog", "api", "ats", "job alerts", "alerts", "mailbox", "substack", "discord",
}

// IsSpecificValue says whether an answer passes the named specificity check (source, recipient or schedule).
func IsSpecificValue(check string, value string) bool {
	switch check {
	case slotSpecificSource:
		return isSpecificSource(value)
	case "recipient":
		return isSpecificRecipient(value)
	case slotSpecificSchedule:
		return isSpecificSchedule(value)
	}
	return true
}

// isSpecificSource passes a URL, feed, search phrase, or a named system plus what to read; generic words fail.
func isSpecificSource(value string) bool {
	text := strings.TrimSpace(strings.ToLower(value))
	if text == "" {
		return false
	}
	if isNoSourceAnswer(text) {
		return true
	}
	if isGenericSourceAnswer(value) {
		return false
	}
	if intakeURLPattern.MatchString(value) {
		return true
	}
	words := meaningfulSourceWords(value)
	if len(words) == 0 {
		return false
	}
	return isSpecificSourceText(value, text, words)
}

// isNoSourceAnswer reports whether the answer says there is no input at all.
func isNoSourceAnswer(text string) bool {
	return text == "none" || text == "nothing" || text == "no input" || text == "no inputs"
}

// isGenericSourceAnswer reports whether the answer is a generic phrase or placeholder, not a real source.
func isGenericSourceAnswer(value string) bool {
	cleaned := strings.TrimSpace(strings.Trim(strings.ToLower(value), ".!?;:"))
	if shared.IsOneOf(cleaned, genericSourcePhrases) {
		return true
	}
	for _, marker := range placeholderSourceMarkers {
		if strings.Contains(cleaned, marker) {
			return true
		}
	}
	return false
}

// isSpecificSourceText checks the remaining source shapes after generic answers are ruled out.
func isSpecificSourceText(value string, text string, words []string) bool {
	if strings.ContainsAny(value, `"“”`) {
		return true
	}
	if containsAny(text, []string{"search", "query", "look up", "google news", "bing news"}) {
		return true
	}
	if isEmailSearchSource(value, text) {
		return true
	}
	if shared.HasAnyText(text, []string{"feed", "rss", "atom"}) {
		return true
	}
	return namesSystemAndContent(text, words)
}

// isEmailSearchSource reports whether a label, folder or inbox search names an email source.
func isEmailSearchSource(value string, text string) bool {
	if !strings.ContainsAny(text, " @") || !intakeEmailPattern.MatchString(value) {
		return false
	}
	return strings.Contains(text, "label") || strings.Contains(text, "folder") || strings.Contains(text, "inbox")
}

// namesSystemAndContent reports whether the answer names a known system and more than one meaningful word.
func namesSystemAndContent(text string, words []string) bool {
	if len(words) <= 1 {
		return false
	}
	for _, system := range namedSourceSystems {
		if strings.Contains(text, system) {
			return true
		}
	}
	return false
}

// meaningfulSourceWords lists the source words that are not generic filler.
func meaningfulSourceWords(value string) []string {
	words := strings.FieldsFunc(strings.ToLower(value), isNotLetterOrDigit)
	meaningful := []string{}
	for _, word := range words {
		if !genericSourceWords[word] {
			meaningful = append(meaningful, word)
		}
	}
	return meaningful
}

// isSpecificRecipient passes an email address, a channel, or a resolvable "me".
func isSpecificRecipient(value string) bool {
	text := strings.TrimSpace(strings.ToLower(value))
	if text == "" || shared.IsOneOf(text, []string{"someone", "somebody", "anyone", "everyone", "people", "them", "others"}) {
		return false
	}
	if containsAny(text, []string{"you give me", "you name", "the account owner", "a channel you", "an email address"}) {
		return false
	}
	if intakeEmailPattern.MatchString(value) {
		return true
	}
	if containsAny(text, []string{"#", "channel", "slack", "discord", "telegram"}) || isRecipientOwnerReference(text) {
		return true
	}
	return containsAny(text, []string{"gmail", "inbox", "email", "mail", "slack", "sheet", "notion", "x.com", "twitter", "page", "draft", "message", "file", "log"})
}

// isRecipientOwnerReference reports whether the text names the account owner as recipient.
func isRecipientOwnerReference(text string) bool {
	for _, marker := range []string{"me", "myself", "my inbox", "my email", "my gmail", "owner"} {
		if text == marker || strings.Contains(text, " "+marker) || strings.Contains(text, marker+" ") || strings.HasSuffix(text, "/"+marker) {
			return true
		}
	}
	return false
}

// isSpecificSchedule passes when the schedule parses with internal/cron (common shorthands included).
func isSpecificSchedule(value string) bool {
	text := strings.TrimSpace(value)
	if text == "" {
		return false
	}
	if _, err := cron.Parse(text); err == nil {
		return true
	}
	normalized := normalizeScheduleText(text)
	if normalized == "" {
		return false
	}
	_, err := cron.Parse(normalized)
	return err == nil
}

// normalizeScheduleText turns a few common phrases into the forms internal/cron reads.
func normalizeScheduleText(text string) string {
	lower := strings.ToLower(strings.TrimSpace(text))
	switch lower {
	case "hourly", "every hour":
		return "every 1 hours"
	case "daily", "every day":
		return "daily 09:00"
	case "weekly", "every week":
		return "weekday 09:00"
	}
	cleaned := strings.Join(strings.Fields(strings.ReplaceAll(lower, " at ", " ")), " ")
	switch {
	case strings.HasPrefix(cleaned, "every weekday "):
		cleaned = "weekday " + strings.TrimPrefix(cleaned, "every weekday ")
	case strings.HasPrefix(cleaned, "every day "):
		cleaned = "daily " + strings.TrimPrefix(cleaned, "every day ")
	case strings.HasPrefix(cleaned, "weekdays "):
		cleaned = "weekday " + strings.TrimPrefix(cleaned, "weekdays ")
	}
	if converted, ok := convert12HourSchedule(cleaned); ok {
		return converted
	}
	return addMissingTimeMinutes(cleaned)
}

var schedule12HourPattern = regexp.MustCompile(`^(daily|weekday) ([0-9]{1,2})(?::([0-9]{2}))? ?(am|pm)$`)

// convert12HourSchedule turns "daily 9pm" or "weekday 12:30am" into a 24-hour cron shorthand.
func convert12HourSchedule(schedule string) (string, bool) {
	matches := schedule12HourPattern.FindStringSubmatch(schedule)
	if matches == nil {
		return "", false
	}
	hour, hourErr := strconv.Atoi(matches[2])
	if hourErr != nil || hour < 1 || hour > 12 {
		return "", false
	}
	minute, minuteOK := parseScheduleMinute(matches[3])
	if !minuteOK {
		return "", false
	}
	period := strings.ToLower(matches[4])
	return fmt.Sprintf("%s %02d:%02d", matches[1], to24Hour(hour, period), minute), true
}

// parseScheduleMinute reads an optional two-digit minute field, rejecting out-of-range values.
func parseScheduleMinute(text string) (int, bool) {
	if text == "" {
		return 0, true
	}
	minute, err := strconv.Atoi(text)
	if err != nil || minute < 0 || minute > 59 {
		return 0, false
	}
	return minute, true
}

// to24Hour converts a 12-hour clock hour and an am/pm period to 24-hour time.
func to24Hour(hour int, period string) int {
	if period == "pm" && hour != 12 {
		return hour + 12
	}
	if period == "am" && hour == 12 {
		return 0
	}
	return hour
}

// isScheduleSlot says whether a slot holds a schedule answer that must be stored in canonical form.
func isScheduleSlot(slot intakemodels.RecipeSlot) bool {
	return slot.ID == slotSpecificSchedule || slot.Specific == slotSpecificSchedule
}

// normalizeScheduleSlotValue normalizes a valid schedule value; an invalid value stays as typed so it is refused.
func normalizeScheduleSlotValue(slot intakemodels.RecipeSlot, value string) string {
	if !isScheduleSlot(slot) || IsBlank(value) {
		return value
	}
	normalized := normalizeScheduleText(value)
	if _, err := cron.Parse(normalized); err == nil {
		return normalized
	}
	return value
}

// normalizeScheduleValues normalizes every schedule value in the list.
func normalizeScheduleValues(slot intakemodels.RecipeSlot, values []string) []string {
	if !isScheduleSlot(slot) {
		return values
	}
	normalized := make([]string, len(values))
	for index, value := range values {
		normalized[index] = normalizeScheduleSlotValue(slot, value)
	}
	return normalized
}

// addMissingTimeMinutes turns "daily 9" into "daily 09:00" when no am/pm was given.
func addMissingTimeMinutes(schedule string) string {
	for _, prefix := range []string{"daily ", "weekday "} {
		if !strings.HasPrefix(schedule, prefix) {
			continue
		}
		timeText := strings.TrimSpace(strings.TrimPrefix(schedule, prefix))
		if len(timeText) == 1 || len(timeText) == 2 {
			hour, err := strconv.Atoi(timeText)
			if err == nil && hour >= 0 && hour <= 23 {
				return prefix + fmt.Sprintf("%02d:00", hour)
			}
		}
	}
	return schedule
}

// FollowUpDefaultOptions are the choices a follow-up always offers when the model gave none or bad ones.
func FollowUpDefaultOptions(slotID string) []string {
	switch slotID {
	case "inputs":
		return []string{`Google News search for "AI news"`, `my Gmail inbox`, `https://news.google.com/rss/search?q=%22AI+agents%22`}
	case "outputs":
		return []string{`me`, `#alerts`, `me@example.com`}
	case slotSpecificSchedule:
		return []string{`daily 09:00`, `every 1 hours`, `weekday 08:00`}
	}
	return []string{`yes`, `no`}
}

// ValidateFollowUpOptions checks 2 to 4 clean options, each at most 120 runes, with valid http/https URLs only
// and feed addresses from the recipe/block list or marked "not checked yet".
func ValidateFollowUpOptions(slotID string, options []string) ([]string, bool) {
	if len(options) < 2 || len(options) > 4 {
		return nil, false
	}
	cleanedOptions := []string{}
	for _, option := range options {
		cleaned := strings.Join(strings.Fields(strings.TrimSpace(option)), " ")
		if len([]rune(cleaned)) < 1 || len([]rune(cleaned)) > 120 {
			return nil, false
		}
		if !followUpOptionURLsAreValid(slotID, cleaned) {
			return nil, false
		}
		cleanedOptions = append(cleanedOptions, cleaned)
	}
	return cleanedOptions, true
}

// followUpOptionURLsAreValid checks every URL in one offered option.
func followUpOptionURLsAreValid(slotID string, option string) bool {
	knownFeeds := knownFeedAddresses()
	for _, field := range strings.Fields(option) {
		if !strings.Contains(field, "://") {
			continue
		}
		rawURL := strings.Trim(field, "\"'()[]{}<>.,;")
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return false
		}
		if slotID != "inputs" || strings.Contains(strings.ToLower(option), "not checked yet") {
			continue
		}
		if !shared.IsOneOf(rawURL, knownFeeds) {
			return false
		}
	}
	return true
}

// FollowUpOptions picks the model's options when Go accepts them, else the default choices.
func FollowUpOptions(slotID string, modelOptions []string) []string {
	if validOptions, ok := ValidateFollowUpOptions(slotID, modelOptions); ok {
		return validOptions
	}
	return FollowUpDefaultOptions(slotID)
}

// knownFeedAddresses collects feed URLs from embedded blocks and recipes.
func knownFeedAddresses() []string {
	feeds := feedURLFromBlockFile()
	feeds = append(feeds, feedURLsFromRecipes()...)
	return feeds
}

// feedURLFromBlockFile reads the feed block's example URL when present.
func feedURLFromBlockFile() []string {
	feedBlock, err := fs.ReadFile(assets.BlockFiles, "blocks/feed.read/block.json")
	if err != nil {
		return []string{}
	}
	var block struct {
		ExampleSettings map[string]any `json:"example_settings"`
	}
	if json.Unmarshal(feedBlock, &block) != nil {
		return []string{}
	}
	feedURL, ok := block.ExampleSettings["url"].(string)
	if !ok || feedURL == "" {
		return []string{}
	}
	return []string{strings.TrimRight(feedURL, ".,;")}
}

// feedURLsFromRecipes walks the embedded recipe library and collects feed URLs.
func feedURLsFromRecipes() []string {
	feeds := []string{}
	_ = fs.WalkDir(assets.RecipeFiles, assets.RecipeLibraryDirectory, appendRecipeFeedURLs(&feeds))
	return feeds
}

// appendRecipeFeedURLs returns the walk callback that appends recipe feed URLs.
func appendRecipeFeedURLs(feeds *[]string) fs.WalkDirFunc {
	return func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr == nil && !entry.IsDir() {
			data, readErr := fs.ReadFile(assets.RecipeFiles, path)
			if readErr == nil {
				for _, match := range intakeURLPattern.FindAllString(string(data), -1) {
					*feeds = append(*feeds, strings.TrimRight(match, ".,;"))
				}
			}
		}
		return nil
	}
}

// GuardWindowLongerThanInterval asks which meaning the user wants when a look-back window is much longer than
// how often the workflow runs (for example a year with an hourly run).
func GuardWindowLongerThanInterval(intent *intakemodels.IntentContract) *sharedmodels.Question {
	windowDays, windowText := intakeGoalWindowDays(intent.Goal)
	if windowDays == 0 {
		return nil
	}
	intervalHours, intervalText := intakeScheduleIntervalHours(intent.Trigger)
	if intervalHours == 0 || windowDays*24 < intervalHours*30 {
		return nil
	}
	return &sharedmodels.Question{
		ID:   "contradiction.window_interval",
		Slot: "contradiction.window_interval",
		Text: fmt.Sprintf("You asked for %q and %q. Do you want a catch-up look over that time each run, or only updates since the last run?",
			intervalText, windowText),
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: slotAnswerUpdates, Label: slotAnswerUpdates, Description: "only new items each run"},
			{Value: "catch-up", Label: "catch-up", Description: "look back over the whole window each run"},
		},
		Default: slotAnswerUpdates, Recommended: slotAnswerUpdates,
	}
}

// intakeGoalWindowDays reads simple look-back windows such as "past year", "365 days" or "last 12 months".
func intakeGoalWindowDays(goal string) (float64, string) {
	lower := strings.ToLower(goal)
	yearPattern := regexp.MustCompile(`(?:past|last)\s+(?:one\s+|a\s+)?year|year`)
	if yearPattern.MatchString(lower) {
		return 365, "news from the past year"
	}
	dayPattern := regexp.MustCompile(`(?:past|last)\s+(\d+)\s+days?`)
	if match := dayPattern.FindStringSubmatch(lower); len(match) == 2 {
		days, _ := strconv.ParseFloat(match[1], 64)
		return days, match[0]
	}
	weekPattern := regexp.MustCompile(`(?:past|last)\s+(\d+)\s+weeks?`)
	if match := weekPattern.FindStringSubmatch(lower); len(match) == 2 {
		weeks, _ := strconv.ParseFloat(match[1], 64)
		return weeks * 7, match[0]
	}
	monthPattern := regexp.MustCompile(`(?:past|last)\s+(\d+)\s+months?`)
	if match := monthPattern.FindStringSubmatch(lower); len(match) == 2 {
		months, _ := strconv.ParseFloat(match[1], 64)
		return months * 30, match[0]
	}
	return 0, ""
}

// intakeScheduleIntervalHours returns how many hours between runs for an interval schedule.
func intakeScheduleIntervalHours(trigger intakemodels.IntentTrigger) (float64, string) {
	expression := strings.TrimSpace(trigger.Every)
	if expression == "" {
		expression = strings.TrimSpace(trigger.Cron)
	}
	if expression == "" {
		return 0, ""
	}
	schedule, err := parseScheduleForInterval(expression)
	if err != nil || len(schedule.Hours) == 0 || len(schedule.Minutes) == 0 {
		return 0, ""
	}
	if schedule.Form == cron.FormEveryMinutes || schedule.Form == cron.FormEveryHours {
		if hours, isEveryInterval := everyIntervalHours(expression); isEveryInterval {
			return hours, expression
		}
	}
	return float64(24 / len(schedule.Hours)), expression
}

// parseScheduleForInterval parses the shorthand form first, then the raw expression.
func parseScheduleForInterval(expression string) (types.Schedule, error) {
	schedule, err := cron.Parse(normalizeScheduleText(expression))
	if err == nil {
		return schedule, nil
	}
	return cron.Parse(expression)
}

// everyIntervalHours reads "every N minutes|hours" into hours.
func everyIntervalHours(expression string) (float64, bool) {
	fields := strings.Fields(strings.ToLower(expression))
	if len(fields) < 3 {
		return 0, false
	}
	amount, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return 0, false
	}
	if strings.HasPrefix(fields[2], "minute") {
		return amount / 60, true
	}
	return amount, true
}

// GuardAutonomyAgainstWording asks when the chosen autonomy contradicts the goal's words.
func GuardAutonomyAgainstWording(intent *intakemodels.IntentContract) *sharedmodels.Question {
	if intent.Autonomy != intakemodels.AutonomyApproveEach {
		return nil
	}
	lower := strings.ToLower(intent.Goal)
	automaticWords := strings.Contains(lower, "automatically") || strings.Contains(lower, "no approval") ||
		strings.Contains(lower, "without approval") || strings.Contains(lower, "without asking")
	if !automaticWords {
		return nil
	}
	return &sharedmodels.Question{
		ID:   "contradiction.autonomy_wording",
		Slot: "contradiction.autonomy_wording",
		Text: `You want it to run "automatically, no approval", but autonomy is L1 (ask before every send). Keep L1, or allow it to run automatically?`,
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: "keep_l1", Label: "keep L1: ask before every send"},
			{Value: "L3", Label: "use L3: run automatically"},
		},
		Default: "keep_l1", Recommended: "keep_l1",
	}
}

// GuardRecipientOutsideOnlyMe asks when a recipient is outside an "only me" constraint.
func GuardRecipientOutsideOnlyMe(intent *intakemodels.IntentContract) *sharedmodels.Question {
	if !intentHasOnlyMeConstraint(intent) {
		return nil
	}
	recipient, found := FindAssumption(intent, "outputs")
	if !found || IsBlank(recipient.Value) || recipientIsOnlyMe(recipient.Value) {
		return nil
	}
	return &sharedmodels.Question{
		ID:   "contradiction.recipient_only_me",
		Slot: "contradiction.recipient_only_me",
		Text: fmt.Sprintf("You said only me, but the result goes to %q. Send only to you, or allow that recipient?", recipient.Value),
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: slotAnswerOnlyMe, Label: "send only to me"},
			{Value: "allow", Label: "allow " + recipient.Value},
		},
		Default: slotAnswerOnlyMe, Recommended: slotAnswerOnlyMe,
	}
}

// intentHasOnlyMeConstraint reports whether a constraint says only the owner may receive the result.
func intentHasOnlyMeConstraint(intent *intakemodels.IntentContract) bool {
	for _, constraint := range intent.Constraints {
		lower := strings.ToLower(constraint)
		if strings.Contains(lower, "only me") || strings.Contains(lower, "only to me") || strings.Contains(lower, "just me") {
			return true
		}
	}
	return false
}

// recipientIsOnlyMe says whether a recipient text is the account owner.
func recipientIsOnlyMe(value string) bool {
	lower := strings.ToLower(value)
	return lower == "me" || strings.Contains(lower, "my inbox") || strings.Contains(lower, "my email") ||
		strings.Contains(lower, "myself") || strings.Contains(lower, "email me")
}

// GuardApprovalEveryRunForSoleRecipient asks when L1 asks for approval on every run and the owner is the only
// recipient. It states the cost and keeps the stricter choice unless the user changes it.
func GuardApprovalEveryRunForSoleRecipient(intent *intakemodels.IntentContract, framework string) *sharedmodels.Question {
	if intent.Autonomy != intakemodels.AutonomyApproveEach {
		return nil
	}
	if !intentHasOnlyMeRecipient(intent) {
		return nil
	}
	text := "At L1 you approve every run: that is 168 approvals per week."
	options := []sharedmodels.QuestionOption{
		{Value: "keep_L1", Label: "keep L1: approve every run"},
	}
	if framework == intakemodels.FrameworkN8n {
		text += " In n8n that also sends two emails per digest (the approval and the digest). Send directly instead?"
		options = append(options, sharedmodels.QuestionOption{Value: "send_direct", Label: "send directly in n8n (no approval)"})
	} else {
		text += " Forge asks for the approval in Forge itself. Keep L1 or approve only the first runs?"
		options = append(options, sharedmodels.QuestionOption{Value: "L2", Label: "approve the first few runs, then run alone"})
	}
	return &sharedmodels.Question{
		ID: "contradiction.approval_sole_recipient", Slot: "contradiction.approval_sole_recipient",
		Text: text, Kind: sharedmodels.QuestionKindSingleChoice, Options: options,
		Default: "keep_L1", Recommended: "keep_L1",
	}
}

// intentHasOnlyMeRecipient says whether the goal or outputs says the owner is the only recipient.
func intentHasOnlyMeRecipient(intent *intakemodels.IntentContract) bool {
	if intentHasOnlyMeConstraint(intent) {
		return true
	}
	if strings.Contains(strings.ToLower(intent.Goal), "email me") || strings.Contains(strings.ToLower(intent.Goal), "send me") {
		return true
	}
	recipient, found := FindAssumption(intent, "outputs")
	if !found {
		return false
	}
	lower := strings.ToLower(recipient.Value)
	if strings.Contains(lower, "/me") || strings.Contains(lower, "x.com") || strings.Contains(lower, "twitter") {
		return false
	}
	return recipientIsOnlyMe(recipient.Value) || intakeEmailPattern.MatchString(recipient.Value)
}

// CheckFrameworkFit returns plain warnings to show during intake before research is paid for. It checks the
// block catalogue for webhooks and offline runs, AI need, Python fit and whether n8n is installed.
func CheckFrameworkFit(ctx context.Context, framework string, goal string, pythonFinder types.PythonFinder, lookPath func(string) (string, error)) []string {
	warnings := []string{}
	catalogue, catalogueErr := compiletargetdefs.DefaultBlockCatalogue()
	lowerGoal := strings.ToLower(goal)
	warnings = append(warnings, nonN8nFrameworkWarnings(framework, lowerGoal, catalogue, catalogueErr)...)
	warnings = append(warnings, frameworkAIWarnings(framework, lowerGoal)...)
	warnings = append(warnings, frameworkPythonWarnings(ctx, framework, pythonFinder)...)
	warnings = append(warnings, frameworkN8nWarnings(framework, lookPath)...)
	return warnings
}

// nonN8nFrameworkWarnings warns about webhooks and always-on goals outside n8n.
func nonN8nFrameworkWarnings(framework string, lowerGoal string, catalogue compiletargetdefs.BlockCatalogue, catalogueErr error) []string {
	if framework == intakemodels.FrameworkN8n {
		return nil
	}
	warnings := []string{}
	needsWebhook := containsAny(lowerGoal, []string{"webhook", "when someone", "when a form", "incoming", "waits for events", "wait for events", "triggered by"})
	needsAlwaysOn := containsAny(lowerGoal, []string{"while my computer is off", "while the computer is off", "computer is off", "24/7", "always on", "while i sleep"})
	if needsWebhook && (catalogueErr != nil || !catalogue.FrameworkSupports(framework, "trigger.webhook")) {
		warnings = append(warnings, fmt.Sprintf("%s cannot wait for a web address (webhook) yet; trigger.webhook needs n8n or a schedule.", framework))
	}
	if needsAlwaysOn {
		warnings = append(warnings, fmt.Sprintf("%s runs on this computer, so it cannot run while this computer is off.", framework))
	}
	return warnings
}

// frameworkAIWarnings warns when an AI framework would have no AI step to run.
func frameworkAIWarnings(framework string, lowerGoal string) []string {
	if framework != intakemodels.FrameworkCrewAI && framework != intakemodels.FrameworkAgentSDK {
		return nil
	}
	if goalNeedsAI(lowerGoal) {
		return nil
	}
	return []string{fmt.Sprintf("%s would do nothing here: no step of this request needs AI.", framework)}
}

// frameworkPythonWarnings warns when a Python framework has no fitting Python.
func frameworkPythonWarnings(ctx context.Context, framework string, pythonFinder types.PythonFinder) []string {
	if framework != intakemodels.FrameworkCrewAI && framework != intakemodels.FrameworkLangGraph {
		return nil
	}
	if pythonFinder == nil {
		return nil
	}
	_, err := pythonFinder.FindPythonFor(ctx, framework)
	if err == nil {
		return nil
	}
	return []string{fmt.Sprintf("%s needs a fitting Python; none was found: %s", framework, err.Error())}
}

// frameworkN8nWarnings warns when n8n is not installed.
func frameworkN8nWarnings(framework string, lookPath func(string) (string, error)) []string {
	if framework != intakemodels.FrameworkN8n {
		return nil
	}
	lookup := lookPath
	if lookup == nil {
		lookup = defaultLookPath
	}
	if _, err := lookup("n8n"); err == nil {
		return nil
	}
	return []string{"n8n was not found on this computer; Forge builds workflow.json without it, and forge simulate checks the import in Docker with the pinned n8n image."}
}

// defaultLookPath is the real command lookup used when no lookup is injected.
func defaultLookPath(programName string) (string, error) {
	return exec.LookPath(programName)
}

// containsAny reports whether the lower-cased text holds one of the phrases.
func containsAny(text string, phrases []string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// goalNeedsAI says whether the request asks for any AI step.
func goalNeedsAI(lowerGoal string) bool {
	for _, word := range splitCriterionWords(lowerGoal) {
		if word == "ai" || word == "llm" || word == "model" || word == "agent" {
			return true
		}
	}
	return containsAny(lowerGoal, []string{
		"summar", "draft", "write", "classif", "translat", "extract", "generate", "analy", "agent",
		"rewrite", "score", "judge", "describe", "reply", "assistant",
	})
}
