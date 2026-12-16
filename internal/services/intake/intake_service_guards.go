package intake

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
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

// minIntakeEvidenceLength is the fewest runes a prefill's evidence may have.
const minIntakeEvidenceLength = 3

// intakeBudgetSuffixes are the trailing words a budget answer may carry; they are dropped in this order.
var intakeBudgetSuffixes = []string{"per month", "/month", "USD", "usd"}

// intakeConfirmWhenGoalChangesSlots are the safety slots whose saved answer is not reused silently for a different
// goal: it is offered as the default instead, so one Enter keeps it (feature 008).
var intakeConfirmWhenGoalChangesSlots = []string{"autonomy", "irreversible_actions"}

// intakeNeverPrefilledSlots are always asked or assumed by default, never read from the goal (D03).
var intakeNeverPrefilledSlots = []string{"framework", "autonomy", "irreversible_actions", "accounts"}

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
	if _, alreadyPrefilled := progress.unconfirmedPrefills[slotID]; alreadyPrefilled {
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
func (service *intakeService) acceptCriterion(proposed intakeProposedCriterion) (intakemodels.SuccessCriterion, bool) {
	criterion := intakemodels.SuccessCriterion{
		ID:     proposed.ID,
		Text:   sanitizeIntakeModelText(proposed.Text),
		Check:  proposed.Check,
		Rubric: proposed.Rubric,
	}
	if !service.isModelTextAcceptable(criterion.Text) || !isKnownCriterionCheck(criterion.Check) {
		return intakemodels.SuccessCriterion{}, false
	}
	if criterion.Check != intakemodels.CriterionCheckJudge {
		return criterion, criterion.Rubric == ""
	}
	isSafeRubric := intakeRubricPathPattern.MatchString(criterion.Rubric) && !strings.Contains(criterion.Rubric, "..")
	return criterion, isSafeRubric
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
	return problems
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
