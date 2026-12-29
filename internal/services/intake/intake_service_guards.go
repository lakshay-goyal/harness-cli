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
	"unicode/utf8"

	compiletargetdefs "harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The reasons checkSlotValue gives (spec S29 §4.6), and the reason an answer with a key is refused.
const (
	intakeBudgetReason   = "budget must be a number of US dollars greater than 0, such as 20"
	intakeTimezoneReason = "must be an IANA time zone such as Europe/Berlin"
	// intakeAnswerHoldsKeyReason follows "That answer" in the repeated question and "it" in an error.
	intakeAnswerHoldsKeyReason = "holds a password or key, and Forge never saves one. Answer without it: after the build you type each key in the .env file."
)

// Shared slot specificity words and simple slot answers.
const (
	slotSpecificSource   = "source"
	slotInputs           = "inputs"
	slotSpecificSchedule = "schedule"
	slotAnswerUpdates    = "updates"
	slotAnswerOnlyMe     = "only_me"
)

// exampleSentencePattern opens the example sentence a free-text question carries; a question with choices drops it.
var exampleSentencePattern = regexp.MustCompile(`(?i)for example`)

// reasonOpeners are the characters that start a reason written after a recommended choice.
const reasonOpeners = "-–—:,;(."

// sentenceBreak ends a sentence inside a question text.
const sentenceBreak = ". "

// minIntakeEvidenceLength is the fewest runes a prefill's evidence may have.
const minIntakeEvidenceLength = 3

// minInventedPhraseWords is the fewest words an evidence quote needs before a quote that is not the person's words
// makes the whole prefill suspect.
const minInventedPhraseWords = 2

// How a prefill's evidence is split into quotes: parts between ";", a leading slot label, and quote marks.
const (
	evidenceQuoteSeparator = ";"
	evidenceQuoteMarks     = "\"'“”‘’ "
)

// evidenceLabelPattern is a leading slot label in an evidence quote, such as `inputs:` or `goal:`.
var evidenceLabelPattern = regexp.MustCompile(`^[A-Za-z_ ]{1,30}:\s*`)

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

// findSignedIntent returns the saved contract when it carries a signature, else nil. A missing or malformed file
// counts as unsigned (a malformed one is replaced at the end); a file that cannot be read stops the intake
// (ErrLoadingIntent).
func (service *intakeService) findSignedIntent() (*intakemodels.IntentContract, error) {
	intentRepository := service.dependencies.IntentRepository
	exists, err := intentRepository.IntentExists()
	if err != nil {
		service.logger.Error("checking for the intent contract failed", "error", err)
		return nil, intakeerrors.NewErrLoadingIntent(err)
	}
	if !exists {
		return nil, nil
	}
	intent, err := intentRepository.FindIntent()
	var decodeError *intakerepositories.IntentDecodeError
	if errors.As(err, &decodeError) || errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		service.logger.Error("loading the intent contract failed", "error", err)
		return nil, intakeerrors.NewErrLoadingIntent(err)
	}
	if intent.Signature == nil {
		return nil, nil
	}
	return intent, nil
}

// guardSignedIntentChangeRequested refuses to touch a signed contract when the request neither changes nor forgets an
// answer: a new interview without a change never replaces what the person signed.
func (service *intakeService) guardSignedIntentChangeRequested(request requests.IntakeRequest) error {
	if len(request.ChangeAnswers) > 0 || len(request.ForgetAnswers) > 0 {
		return nil
	}
	return intakeerrors.NewErrIntentAlreadySigned(service.dependencies.IntentRepository.StorageLocation())
}

// guardSignedIntentChangesSomething runs the checks the interview runs on the changes (known slots, readable
// schedules) before a signed contract is touched, and refuses with ErrIntentAlreadySigned when nothing would change:
// every changed value equals the signed one and no forgotten slot has a saved answer.
func (service *intakeService) guardSignedIntentChangesSomething(signedIntent *intakemodels.IntentContract, goal string, recipe *intakemodels.Recipe, request requests.IntakeRequest) error {
	draft := &intakemodels.IntentContract{SchemaVersion: intakemodels.CurrentIntentSchemaVersion, Goal: goal, RecipeID: intakeRecipeID(recipe)}
	slotsByID := openSlotsByID(service.dependencies.SlotEngine.OpenSlots(draft, recipeWithEverySlot(recipe)))
	changedValues, err := guardAnswerChangesHaveKnownSlots(request.ChangeAnswers, slotsByID)
	if err != nil {
		return err
	}
	if err := guardScheduleChangesAreReadable(request.ChangeAnswers, slotsByID); err != nil {
		return err
	}
	for _, change := range request.ChangeAnswers {
		if !isSignedValue(signedIntent, slotsByID[change.Slot], changedValues[change.Slot]) {
			return nil
		}
	}
	hasSavedAnswer, err := service.hasSavedAnswerForSlots(request.ForgetAnswers)
	if err != nil || hasSavedAnswer {
		return err
	}
	return intakeerrors.NewErrIntentAlreadySigned(service.dependencies.IntentRepository.StorageLocation())
}

// isSignedValue reports whether the changed values equal the slot's value in the signed contract, ignoring case and
// surrounding spaces. A schedule is compared in its normalized form.
func isSignedValue(signedIntent *intakemodels.IntentContract, slot intakemodels.RecipeSlot, values []string) bool {
	signedAnswer, isRecorded := FindAssumption(signedIntent, slot.ID)
	if !isRecorded {
		return false
	}
	changedValue := strings.Join(normalizeScheduleValues(slot, values), slotAnswerSeparator)
	return strings.EqualFold(strings.TrimSpace(changedValue), strings.TrimSpace(signedAnswer.Value))
}

// hasSavedAnswerForSlots reports whether any of the slots has a saved answer that forgetting would remove.
func (service *intakeService) hasSavedAnswerForSlots(slotIDs []string) (bool, error) {
	if len(slotIDs) == 0 {
		return false, nil
	}
	savedAnswers, err := service.dependencies.SavedAnswers.LoadSavedAnswers()
	if err != nil {
		return false, err
	}
	for _, savedAnswer := range savedAnswers.Answers {
		if shared.IsOneOf(savedAnswer.Slot, slotIDs) {
			return true, nil
		}
	}
	return false, nil
}

// guardSignedIntentNotDeployed refuses to reopen the signed contract while the deploy phase is running or passed, or
// a canary or live deployment exists: the deployed workflow runs what was signed. An undeployed workflow passes.
func (service *intakeService) guardSignedIntentNotDeployed(state *sharedmodels.ProjectState) error {
	location := service.dependencies.IntentRepository.StorageLocation()
	deployStatus := state.Phases[sharedmodels.PhaseDeploy].Status
	if deployStatus == sharedmodels.PhaseStatusRunning || deployStatus == sharedmodels.PhaseStatusPassed {
		service.logger.Error("refused to reopen the signed intent contract", "deploy_phase", deployStatus)
		return intakeerrors.NewErrIntentReopenBlockedByDeploy(location, fmt.Sprintf("the deploy phase is %s", deployStatus))
	}
	deploymentRepository := service.dependencies.DeploymentRepository
	if deploymentRepository == nil {
		return nil
	}
	deployment, err := deploymentRepository.FindDeployment()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return shared.LoadingDeployFilesError(service.logger, err)
	}
	if deployment.Status == deploymodels.DeploymentStatusUndeployed {
		return nil
	}
	service.logger.Error("refused to reopen the signed intent contract", "deployment_status", deployment.Status)
	return intakeerrors.NewErrIntentReopenBlockedByDeploy(location, fmt.Sprintf("workflow %s is deployed (status %s)", deployment.EntryID, deployment.Status))
}

// startIntakePhase starts the intake phase, or resumes it when an earlier run left it running. While another Forge
// window works in the project it is refused, so every write of the intake comes after it (SE-3).
func (service *intakeService) startIntakePhase() error {
	return service.dependencies.PhaseService.StartPhase(sharedmodels.PhaseIntake)
}

// checkUsePolicy classifies the goal. A refusal is returned unchanged and, when blockOnRefusal is true, blocks the
// running intake phase; a change to a signed contract leaves its passed phase as it is. Any other error (classifier
// failed, cancelled) is returned unchanged and leaves the phase as it is.
func (service *intakeService) checkUsePolicy(ctx context.Context, goal string, blockOnRefusal bool) (sharedmodels.PolicyVerdict, error) {
	verdict, err := service.dependencies.UsePolicyService.ClassifyRequest(ctx, goal)
	if err == nil {
		return verdict, nil
	}
	var refusal *sharederrors.ErrRequestRefused
	if !errors.As(err, &refusal) || !blockOnRefusal {
		return sharedmodels.PolicyVerdict{}, err
	}
	reason := fmt.Sprintf("the use policy refused the request (%s)", refusal.Category)
	if blockError := service.dependencies.PhaseService.BlockPhase(sharedmodels.PhaseIntake, reason); blockError != nil {
		service.logger.Error("blocking the intake phase failed", "error", blockError)
	}
	return sharedmodels.PolicyVerdict{}, err
}

// matchRecipe finds the recipe for the goal and loads it. It writes nothing.
// It returns nil when no recipe fits; the base slots are then used alone.
func (service *intakeService) matchRecipe(ctx context.Context, goal string) (*intakemodels.Recipe, error) {
	if err := isIntakeCancelled(ctx); err != nil {
		return nil, err
	}
	recipeService := service.dependencies.RecipeService
	summary, err := recipeService.MatchRecipe(goal)
	if err != nil || summary == nil {
		return nil, err
	}
	return recipeService.GetRecipe(summary.ID)
}

// pinRecipe saves the version of the matched recipe in forge.lock. Without a recipe there is nothing to pin.
func (service *intakeService) pinRecipe(recipe *intakemodels.Recipe) error {
	if recipe == nil {
		return nil
	}
	return service.dependencies.RecipeService.PinRecipe(recipe.ID, recipe.Version)
}

// guardRecipeCanBePinned refuses a recipe that forge.lock pins at another version, before anything is written.
func (service *intakeService) guardRecipeCanBePinned(recipe *intakemodels.Recipe) error {
	if recipe == nil {
		return nil
	}
	return service.dependencies.RecipeService.GuardRecipeCanBePinned(recipe.ID, recipe.Version)
}

// isIntakeCancelled returns ErrIntakeCancelled when the context is done, else nil.
func isIntakeCancelled(ctx context.Context) error {
	if ctx.Err() != nil {
		return intakeerrors.NewErrIntakeCancelled(ctx.Err())
	}
	return nil
}

// checkSlotValue refuses a password or key in any slot, and runs the extra value rules of the budget and time zone
// slots (spec S29 §4.6). An answers file and an older saved answer come here too, not only a typed answer.
// It returns "" when the values are fine, else the reason shown to the user.
func (service *intakeService) checkSlotValue(slotID string, values []string) string {
	if shared.HoldsCredential("", values) {
		return "it " + intakeAnswerHoldsKeyReason
	}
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

// isPrefillAllowed checks a prefill's slot and evidence: never a high-leverage slot, never twice, and the
// evidence must quote the person's own words. The evidence may hold several quotes separated by ";": at least one
// (3 runes or more, after normalising) must appear in the goal or in an answer the person gave, and no quote of two
// words or more may be missing from them.
func (service *intakeService) isPrefillAllowed(slotID string, evidence string, personWords []string, progress *intakeProgress) bool {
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
	foundQuote := false
	for _, quote := range EvidenceQuotes(evidence) {
		isPersonWords := len([]rune(quote)) >= minIntakeEvidenceLength && isQuotedFromPersonWords(quote, personWords)
		// An invented phrase is a sign the value is invented too, so every quote of two words or more must be the
		// person's words; a one-word note the model adds (such as "UTC") is not evidence and is not held against it.
		if !isPersonWords && len(strings.Fields(quote)) >= minInventedPhraseWords {
			return false
		}
		foundQuote = foundQuote || isPersonWords
	}
	return foundQuote
}

// EvidenceQuotes splits a prefill's evidence into its normalised quotes: the parts between ";", each without a
// leading slot label (such as `inputs:`) and without its quote marks.
func EvidenceQuotes(evidence string) []string {
	quotes := []string{}
	for _, part := range strings.Split(evidence, evidenceQuoteSeparator) {
		quote := strings.TrimSpace(part)
		quote = evidenceLabelPattern.ReplaceAllString(quote, "")
		quote = strings.Trim(quote, evidenceQuoteMarks)
		if normalized := normalizeIntakeEvidence(quote); normalized != "" {
			quotes = append(quotes, normalized)
		}
	}
	return quotes
}

// isQuotedFromPersonWords reports whether the normalised quote appears in one of the normalised texts.
func isQuotedFromPersonWords(quote string, personWords []string) bool {
	for _, text := range personWords {
		if strings.Contains(text, quote) {
			return true
		}
	}
	return false
}

// isAnswerChoiceUsable reports whether a choice may be offered for the slot: clean text of at most 120 runes, no
// credential, not already offered, and a value the slot would accept if the person typed it. A choice that would
// only trigger the "too vague" follow-up is never offered.
func (service *intakeService) isAnswerChoiceUsable(slot intakemodels.RecipeSlot, choice string, offered []string) bool {
	runeCount := len([]rune(choice))
	if runeCount < 1 || runeCount > maxAnswerChoiceLength || AsksForCredential(choice) {
		return false
	}
	if isOneOfIgnoringCase(choice, offered) || !service.slotAcceptsValue(slot, choice) {
		return false
	}
	if slot.Specific != "" && !IsSpecificValue(slot.Specific, choice) {
		return false
	}
	return followUpOptionURLsAreValid(slot.ID, choice)
}

// slotAcceptsValue reports whether the slot would keep the value if the person typed it: its value rules, its
// intent field's rules, and its fixed options unless one of them is "other".
func (service *intakeService) slotAcceptsValue(slot intakemodels.RecipeSlot, value string) bool {
	if service.checkSlotValue(slot.ID, []string{value}) != "" {
		return false
	}
	if slot.IntentField != intentFieldNone && checkIntentFieldValue(slot.IntentField, value) != "" {
		return false
	}
	return len(slot.Options) == 0 || SlotTakesOtherValue(slot) || isOneOfIgnoringCase(value, slot.Options)
}

// MatchingChoice returns the choice the recommendation names: the same text, or a choice followed by a reason after
// a dash, colon, comma, semicolon, bracket or full stop (the interviewer may write "No comparison - the goal asks
// for this week only"). A choice equal to the text wins over a shorter one it starts with. "previous period is not
// needed" names no choice. It returns "" when none is named.
func MatchingChoice(recommendation string, choices []string) string {
	cleaned := strings.ToLower(strings.TrimSpace(recommendation))
	if cleaned == "" {
		return ""
	}
	if exact := ExactChoice(recommendation, choices); exact != "" {
		return exact
	}
	for _, choice := range choices {
		lowerChoice := strings.ToLower(strings.TrimSpace(choice))
		rest, hasPrefix := strings.CutPrefix(cleaned, lowerChoice)
		if hasPrefix && startsWithReason(rest) {
			return choice
		}
	}
	return ""
}

// ExactChoice returns the choice that equals the text, ignoring case and outer spaces, or "".
func ExactChoice(text string, choices []string) string {
	for _, choice := range choices {
		if strings.EqualFold(strings.TrimSpace(choice), strings.TrimSpace(text)) {
			return choice
		}
	}
	return ""
}

// startsWithReason reports whether the text after a choice is empty or opens a reason with punctuation.
func startsWithReason(rest string) bool {
	trimmed := strings.TrimLeft(rest, " ")
	if trimmed == "" {
		return true
	}
	firstCharacter, _ := utf8.DecodeRuneInString(trimmed)
	return strings.ContainsRune(reasonOpeners, firstCharacter)
}

// WithoutExampleSentence drops the "For example: ..." sentence from a question that now lists its choices, and
// keeps any sentence after it (such as "Type none if nothing.").
func WithoutExampleSentence(text string) string {
	location := exampleSentencePattern.FindStringIndex(text)
	if len(location) < 2 || location[0] == 0 {
		return text
	}
	start := location[0]
	before := strings.TrimSpace(text[:start])
	sentenceEnd := strings.Index(text[start:], sentenceBreak)
	if sentenceEnd < 0 {
		return before
	}
	return strings.TrimSpace(before + " " + strings.TrimSpace(text[start+sentenceEnd+len(sentenceBreak):]))
}

// recipeSlotsSameAsBaseSlot names the recipe slots that ask what a base slot already asks, and that base slot.
var recipeSlotsSameAsBaseSlot = map[string]string{"data_sources": slotInputs, "delivery_channel": "outputs"}

// waitsForBaseSlot reports whether the slot repeats a base slot that has no answer from the person yet: it is
// asked, if still needed, after that base slot, whose answer usually fills it.
func waitsForBaseSlot(intent *intakemodels.IntentContract, slotID string) bool {
	baseSlotID, isSameAs := recipeSlotsSameAsBaseSlot[slotID]
	if !isSameAs {
		return false
	}
	_, hasValue := personAnswerOf(intent, baseSlotID)
	return !hasValue
}

// personAnswerOf returns the person's own answer to a slot: not assumed by Forge, not unresolved, not blank and not
// "none".
func personAnswerOf(intent *intakemodels.IntentContract, slotID string) (string, bool) {
	assumption, isRecorded := FindAssumption(intent, slotID)
	if !isRecorded || assumption.Assumed || assumption.Unresolved || IsBlank(assumption.Value) {
		return "", false
	}
	if strings.EqualFold(strings.TrimSpace(assumption.Value), "none") {
		return "", false
	}
	return assumption.Value, true
}

// mayAssumeRecommendation reports whether a slot that was not asked may take the interviewer's recommendation:
// only an optional slot. A required slot keeps its fixed default (recipes put conservative permissions there, such
// as read-only access or drafts for approval), as do safety slots, a slot the person forgot or changed, and every
// slot of an --answers file run, whose file alone answers.
func mayAssumeRecommendation(slot intakemodels.RecipeSlot, progress *intakeProgress) bool {
	if slot.Required || progress.answersRun {
		return false
	}
	return !shared.IsOneOf(slot.ID, intakeNeverPrefilledSlots) && slot.Ask != SlotAskNever && !progress.plainSlots[slot.ID]
}

// storedResultWords are words that say a result is kept somewhere a check can look at.
var storedResultWords = []string{"file", "sheet", "spreadsheet", "database", "folder", "document"}

// namesAStoredResult reports whether an outputs answer names a stored result: a file path or file name, or one of
// storedResultWords.
func namesAStoredResult(outputs string) bool {
	for _, word := range strings.Fields(strings.ToLower(outputs)) {
		cleaned := strings.Trim(word, filePathWordTrim)
		if isFilePathWord(cleaned) || shared.IsOneOf(cleaned, storedResultWords) {
			return true
		}
	}
	return false
}

// fallbackAnswerChoices are choices Forge adds itself when a slot has an answer most goals share.
var fallbackAnswerChoices = map[string][]string{"accounts": {"none"}}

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
	evidenceText := wholeHourMinutesPattern.ReplaceAllString(normalizeIntakeEvidence(evidence), "$1")
	evidenceNumbers := withoutLeadingZeros(criterionNumberPattern.FindAllString(evidenceText, -1))
	criterionText = wholeHourMinutesPattern.ReplaceAllString(withoutScheduleExpression(criterionText, trigger), "$1")
	for _, number := range criterionNumberPattern.FindAllString(criterionText, -1) {
		if shared.IsOneOf(withoutLeadingZero(number), evidenceNumbers) {
			continue
		}
		if numberDerivesFromSchedule(number, criterionText, trigger, now) {
			continue
		}
		return false
	}
	return true
}

// wholeHourMinutesPattern finds a whole-hour time such as "09:00", whose ":00" is no number the person wrote.
var wholeHourMinutesPattern = regexp.MustCompile(`\b([0-9]{1,2}):00\b`)

// withoutLeadingZeros writes each number without leading zeros, so "09" and "9" are the same number.
func withoutLeadingZeros(numbers []string) []string {
	cleaned := []string{}
	for _, number := range numbers {
		cleaned = append(cleaned, withoutLeadingZero(number))
	}
	return cleaned
}

// withoutLeadingZero drops the leading zeros of a whole number ("09" is "9", "0" stays "0").
func withoutLeadingZero(number string) string {
	trimmed := strings.TrimLeft(number, "0")
	if trimmed == "" || strings.HasPrefix(trimmed, ".") {
		return "0" + trimmed
	}
	return trimmed
}

// withoutScheduleExpression removes the person's own schedule expression (such as "0 9 * * 1") from a criterion
// text: a criterion that quotes the signed schedule restates it and invents no number.
func withoutScheduleExpression(criterionText string, trigger intakemodels.IntentTrigger) string {
	for _, expression := range []string{trigger.Every, trigger.Cron} {
		if trimmed := strings.TrimSpace(expression); trimmed != "" {
			criterionText = strings.ReplaceAll(criterionText, trimmed, " ")
		}
	}
	return criterionText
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

// isSavedAnswerForThisGoal reports whether a saved answer may fill its slot without asking: any slot for the same
// goal, and every slot except the safety slots for a changed goal.
func isSavedAnswerForThisGoal(savedAnswer intakemodels.SavedAnswer, goal string) bool {
	if !isOneOfIgnoringCase(savedAnswer.Slot, intakeConfirmWhenGoalChangesSlots) {
		return true
	}
	return normalizeQuestionText(savedAnswer.Goal) == normalizeQuestionText(goal)
}

// AsksForCredential reports whether the text mentions a credential, ignoring case. Such a reworded question is
// dropped and the slot's own wording is asked instead.
func AsksForCredential(text string) bool {
	return shared.AsksForCredential(text)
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

// intakeAcceptedScheduleForms lists the schedule forms Forge reads, for the refusal of a schedule it cannot read.
const intakeAcceptedScheduleForms = `"every 15 minutes", "every 2 hours", "hourly", "daily 09:00", "every day at 9am", ` +
	`"weekdays at 08:00", "every monday at 9am", "mondays 17:30", "weekly", or five cron fields such as "0 9 * * 1"`

// guardScheduleChangesAreReadable refuses a changed schedule answer Forge cannot read, at once, so it is not saved
// and asked again later.
func guardScheduleChangesAreReadable(changes []requests.IntakeAnswerChange, slotsByID map[string]intakemodels.RecipeSlot) error {
	for _, change := range changes {
		if !isScheduleSlot(slotsByID[change.Slot]) {
			continue
		}
		if _, isReadable := NormalizeSchedule(change.Answer); isReadable {
			continue
		}
		reason := fmt.Sprintf("Forge cannot read the schedule %q; use one of: %s", strings.TrimSpace(change.Answer), intakeAcceptedScheduleForms)
		return sharederrors.NewErrInvalidInput("change_answers.answer", reason)
	}
	return nil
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

// namedPublicSites are public sites a request can read from when it also says what to read there. They are
// matched as whole words (a name with a dot, such as "dev.to", as one whole token), so "medium" or "dev to" in
// ordinary text does not match.
var namedPublicSites = []string{
	"hacker news", "news.ycombinator.com", "ycombinator", "hn front page", "product hunt",
	"producthunt", "stack overflow", "stackoverflow", "wikipedia", "arxiv", "lobsters", "lobste.rs", "dev.to",
	"medium.com", "techcrunch", "the verge", "hackernoon", "github trending", "bbc", "nytimes", "new york times",
	"the guardian", "reuters", "bloomberg",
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
	return namesPublicSite(text)
}

// namesPublicSite reports whether the text names one of the known public sites as whole words.
func namesPublicSite(text string) bool {
	for _, site := range namedPublicSites {
		if textNamesSource(text, site) {
			return true
		}
	}
	return false
}

// textNamesSource reports whether the text holds a source name as whole words (a name with a dot, such as
// "dev.to", as one whole token).
func textNamesSource(text string, name string) bool {
	if strings.Contains(name, ".") {
		return hasSiteToken(text, name)
	}
	paddedWords := " " + strings.Join(strings.FieldsFunc(text, isNotLetterOrDigit), " ") + " "
	nameWords := " " + strings.Join(strings.FieldsFunc(name, isNotLetterOrDigit), " ") + " "
	return strings.Contains(paddedWords, nameWords)
}

// hasSiteToken reports whether a site name with a dot ("dev.to") is one whole token of the text, alone or as the
// start of a path ("dev.to/top").
func hasSiteToken(text string, site string) bool {
	for _, token := range strings.Fields(text) {
		cleaned := strings.Trim(token, ",;:!?\"'()")
		if cleaned == site || strings.HasPrefix(cleaned, site+"/") {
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
	if namesAStoredResult(value) {
		return true
	}
	return containsAny(text, []string{"gmail", "inbox", "email", "mail", "slack", "sheet", "notion", "x.com", "twitter", "page", "draft", "message", "file", "log"})
}

// noAIGoalPattern finds goal words that say the person wants no AI step, as whole words only: "no AI", "without
// AI", "no LLM", "without an LLM", "no language model" ("no air" or "casino aid" do not match).
var noAIGoalPattern = regexp.MustCompile(`(?i)\b(no|without(\s+an?)?)\s+(ai|llm|language\s+model)\b`)

// GoalAsksForNoAI reports whether the goal says, in whole words, that the person wants no AI step.
func GoalAsksForNoAI(goal string) bool {
	return noAIGoalPattern.MatchString(goal)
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

// The schedule words whose time Forge fills in itself (daily and weekly run at 09:00).
const (
	scheduleWordDaily     = "daily"
	scheduleWordEveryDay  = "every day"
	scheduleWordWeekly    = "weekly"
	scheduleWordEveryWeek = "every week"
)

// weeklyScheduleDefault is bare "weekly": once a week, Monday at 09:00 (not "weekday", which is Monday to Friday).
const weeklyScheduleDefault = "0 9 * * 1"

// scheduleTrailingNotePattern matches a trailing note in brackets, such as "(UTC)" in "every monday at 9am (UTC)".
var scheduleTrailingNotePattern = regexp.MustCompile(`\s*\([^()]*\)\s*$`)

// scheduleTrailingZonePattern matches a trailing "UTC" or "GMT", as in "every monday at 9:00 UTC"; like the note in
// brackets it is dropped from the schedule; personTimezone reads it into owner_timezone.
var scheduleTrailingZonePattern = regexp.MustCompile(`\s+(utc|gmt)$`)

// normalizeScheduleText turns a few common phrases into the forms internal/cron reads.
func normalizeScheduleText(text string) string {
	lower := strings.ToLower(strings.TrimSpace(text))
	lower = strings.TrimSpace(strings.TrimRight(scheduleTrailingNotePattern.ReplaceAllString(lower, ""), ".!"))
	lower = strings.TrimSpace(scheduleTrailingZonePattern.ReplaceAllString(lower, ""))
	switch lower {
	case "hourly", "every hour":
		return "every 1 hours"
	case scheduleWordDaily, scheduleWordEveryDay:
		return "daily 09:00"
	case scheduleWordWeekly, scheduleWordEveryWeek:
		return weeklyScheduleDefault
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
	if weekly, ok := convertWeeklySchedule(cleaned); ok {
		return weekly
	}
	return addMissingTimeMinutes(cleaned)
}

// NormalizeSchedule turns a schedule phrase into the form internal/cron reads. It returns false when the phrase
// cannot be read, so the caller asks again instead of saving it.
func NormalizeSchedule(text string) (string, bool) {
	if IsBlank(text) {
		return "", false
	}
	normalized := normalizeScheduleText(text)
	if _, err := cron.Parse(normalized); err == nil {
		return normalized, true
	}
	trimmed := strings.TrimSpace(text)
	if _, err := cron.Parse(trimmed); err == nil {
		return trimmed, true
	}
	return "", false
}

// weeklyDayNumbers maps full and short English day names to cron day-of-week numbers (Sunday is 0).
var weeklyDayNumbers = map[string]int{
	"sunday": 0, "sun": 0, "monday": 1, "mon": 1, "tuesday": 2, "tue": 2, "tues": 2,
	"wednesday": 3, "wed": 3, "thursday": 4, "thu": 4, "thur": 4, "thurs": 4,
	"friday": 5, "fri": 5, "saturday": 6, "sat": 6,
}

// weeklyFillerWords are the words a weekly phrase may hold that change nothing about when it runs.
var weeklyFillerWords = map[string]bool{
	"every": true, "each": true, "on": true, "at": true, "and": true, "&": true, scheduleWordWeekly: true, "week": true,
	"the": true, "of": true,
}

// weeklyTimePattern is one time of day: "9", "09:00", "9am" or "9:30pm".
var weeklyTimePattern = regexp.MustCompile(`^([0-9]{1,2})(?::([0-9]{2}))?(am|pm)?$`)

// weeklyPeriodSpacePattern joins "9 am" into "9am", so the time is one word.
var weeklyPeriodSpacePattern = regexp.MustCompile(`([0-9]) (am|pm)\b`)

// weeklySchedule is what a weekly phrase says: the days it runs and one time of day.
type weeklySchedule struct {
	days    map[int]bool
	hour    int
	minute  int
	hasTime bool
	// dayBeforeTime is true when a day came before the time, so a later day word would start a second schedule.
	dayBeforeTime bool
}

// convertWeeklySchedule turns "monday 9am", "mondays 09:00", "weekly on monday 9:30" or "every mon and thu 8am"
// into a 5-field cron line such as "0 9 * * 1". It needs at least one day and exactly one time: a missing time is
// never guessed. Any other word makes the phrase unreadable.
func convertWeeklySchedule(text string) (string, bool) {
	joined := weeklyPeriodSpacePattern.ReplaceAllString(strings.ReplaceAll(text, ",", " "), "$1$2")
	schedule := weeklySchedule{days: map[int]bool{}}
	for _, word := range strings.Fields(joined) {
		if !readWeeklyWord(&schedule, word) {
			return "", false
		}
	}
	if len(schedule.days) == 0 || !schedule.hasTime {
		return "", false
	}
	dayTexts := []string{}
	for day := 0; day <= 6; day++ {
		if schedule.days[day] {
			dayTexts = append(dayTexts, strconv.Itoa(day))
		}
	}
	return fmt.Sprintf("%d %d * * %s", schedule.minute, schedule.hour, strings.Join(dayTexts, ",")), true
}

// readWeeklyWord adds one word of a weekly phrase to the schedule. It returns false for a word it cannot read.
func readWeeklyWord(schedule *weeklySchedule, word string) bool {
	if weeklyFillerWords[word] {
		return true
	}
	if day, isDay := weeklyDayNumber(word); isDay {
		if schedule.hasTime && schedule.dayBeforeTime {
			return false
		}
		schedule.days[day] = true
		return true
	}
	if schedule.hasTime {
		return false
	}
	hour, minute, isTime := parseWeeklyTime(word)
	if !isTime {
		return false
	}
	schedule.hour, schedule.minute, schedule.hasTime = hour, minute, true
	schedule.dayBeforeTime = len(schedule.days) > 0
	return true
}

// weeklyDayNumber reads a day name, full or short. Only a full name has a plural ("mondays"): "thus" is not "thu".
func weeklyDayNumber(word string) (int, bool) {
	if day, isDay := weeklyDayNumbers[word]; isDay {
		return day, true
	}
	if !isFullDayName(strings.TrimSuffix(word, "s")) || !strings.HasSuffix(word, "s") {
		return 0, false
	}
	return weeklyDayNumbers[strings.TrimSuffix(word, "s")], true
}

// isFullDayName says whether the word is a full day name such as "monday" (every full name ends in "day").
func isFullDayName(word string) bool {
	_, isDay := weeklyDayNumbers[word]
	return isDay && strings.HasSuffix(word, "day")
}

// parseWeeklyTime reads one time of day in 24-hour ("17:00") or 12-hour ("9am", "9:30pm") form.
func parseWeeklyTime(word string) (int, int, bool) {
	matches := weeklyTimePattern.FindStringSubmatch(word)
	if matches == nil {
		return 0, 0, false
	}
	hour, hourErr := strconv.Atoi(matches[1])
	minute, minuteOK := parseScheduleMinute(matches[2])
	if hourErr != nil || !minuteOK {
		return 0, 0, false
	}
	if matches[3] == "" {
		return hour, minute, hour <= 23
	}
	if hour < 1 || hour > 12 {
		return 0, 0, false
	}
	return to24Hour(hour, matches[3]), minute, true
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

// FollowUpExamples are the example answers a follow-up without choices (the source follow-up) shows in its text.
// They only show the shape of a good answer and are never offered as choices.
func FollowUpExamples(slotID string) []string {
	switch slotID {
	case "inputs":
		return []string{`https://example.com/feed.xml`, `my Gmail inbox, label "invoices"`, `Wikipedia, new articles in the Go category`}
	case "outputs":
		return []string{`me`, `#alerts`, `me@example.com`}
	case slotSpecificSchedule:
		return []string{`daily 09:00`, `every 1 hours`, `every monday at 9am`}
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

// FollowUpOptions picks the model's options, which it wrote for this goal, when Go accepts them. Otherwise the
// schedule and recipient follow-ups offer generic choices with a default, and the source follow-up returns none: a
// canned data source unrelated to the goal would be saved by a single Enter.
func FollowUpOptions(slotID string, modelOptions []string, goal string) []string {
	if validOptions, ok := ValidateFollowUpOptions(slotID, modelOptions); ok {
		return validOptions
	}
	return FollowUpDefaultOptions(slotID, goal)
}

// FollowUpDefaultOptions are the generic choices a schedule or recipient follow-up offers when the model gave none
// or bad ones. The schedule choices start with the schedule the goal states, if Forge can read one. A source
// follow-up has none.
func FollowUpDefaultOptions(slotID string, goal string) []string {
	switch slotID {
	case "outputs":
		return []string{`me`, `#alerts`, `me@example.com`}
	case slotSpecificSchedule:
		options := []string{`daily 09:00`, `every 1 hours`, `weekday 08:00`}
		_, goalSchedule, found := GoalSchedulePhrase(goal)
		if !found {
			return options
		}
		choices := []string{goalSchedule}
		for _, option := range options {
			if !isSameSchedule(goalSchedule, option) {
				choices = append(choices, option)
			}
		}
		return choices
	}
	return nil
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

// goalScheduleQuestionID is the id and slot of the question asked when the goal and the schedule answer differ.
const goalScheduleQuestionID = "contradiction.goal_schedule"

// The answers of the goal-schedule question.
const (
	goalScheduleChoiceGoal   = "goal"
	goalScheduleChoiceAnswer = "answer"
)

// maxGoalSchedulePhraseWords is the longest schedule phrase looked for in a goal ("every mon and thu at 8am").
const maxGoalSchedulePhraseWords = 7

// GuardScheduleAgainstGoal asks which schedule the user wants when the goal names one schedule Forge can read and
// the schedule answer is another, for example "Every Monday at 9am" in the goal and "every 1 hours" as answer.
func GuardScheduleAgainstGoal(intent *intakemodels.IntentContract) *sharedmodels.Question {
	goalPhrase, goalSchedule, found := GoalSchedulePhrase(intent.Goal)
	answered := strings.TrimSpace(intent.Trigger.Every)
	if !found || answered == "" || isSameSchedule(goalSchedule, answered) {
		return nil
	}
	return &sharedmodels.Question{
		ID:   goalScheduleQuestionID,
		Slot: goalScheduleQuestionID,
		Text: fmt.Sprintf("Your goal says %q but the schedule answer is %q. Which one?", goalPhrase, answered),
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: goalScheduleChoiceGoal, Label: goalPhrase, Description: "from your goal; runs as " + goalSchedule},
			{Value: goalScheduleChoiceAnswer, Label: answered, Description: "your schedule answer"},
		},
		Default: goalScheduleChoiceGoal, Recommended: goalScheduleChoiceGoal,
	}
}

// goalClauseBreakPattern ends a clause of the goal: a comma, semicolon, ! ? or a full stop before a space or the end.
var goalClauseBreakPattern = regexp.MustCompile(`[,;!?]|\.(?:\s|$)`)

// goalExplicitTimePattern is a time that cannot be mistaken for a count: "9am", "9:30pm" or "17:00".
var goalExplicitTimePattern = regexp.MustCompile(`^[0-9]{1,2}(?::[0-9]{2})?(?:am|pm)$|^[0-9]{1,2}:[0-9]{2}$`)

// goalBareHourPattern is a bare hour, which counts as a time only right after "at" ("at 9").
var goalBareHourPattern = regexp.MustCompile(`^[0-9]{1,2}$`)

// goalPhraseStartWords are the words a schedule phrase in a goal may begin with (besides a full day name).
var goalPhraseStartWords = []string{"every", "each", "on", scheduleWordDaily, "weekdays", scheduleWordWeekly}

// goalIntervalFollowWords may follow "every 2 hours" in a goal; any other word ("every 2 hours of video") means
// the numbers are not a schedule.
var goalIntervalFollowWords = []string{"at", "from", "starting", "until", "between"}

// goalPhraseMatch is one schedule phrase found in a clause of the goal.
type goalPhraseMatch struct {
	phrase     string
	schedule   string
	wordCount  int
	endsInTime bool
	endIndex   int
}

// GoalSchedulePhrase finds the schedule phrase the goal states, and its normalized form. A time counts only when it
// is explicit (9am, 9:30, 17:00, "at 9"), so "top 10 every Monday" or "on Monday 10 photos" is no schedule. A goal
// that names two different schedules has no single phrase.
func GoalSchedulePhrase(goal string) (string, string, bool) {
	foundPhrase, foundSchedule := "", ""
	for _, clause := range goalClauseBreakPattern.Split(goal, -1) {
		words := strings.Fields(clause)
		match, found := bestSchedulePhraseInClause(words)
		if !found {
			continue
		}
		if mentionsFullDayName(words[match.endIndex:]) {
			return "", "", false
		}
		if foundPhrase != "" && !isSameSchedule(foundSchedule, match.schedule) {
			return "", "", false
		}
		if foundPhrase == "" {
			foundPhrase, foundSchedule = match.phrase, match.schedule
		}
	}
	return foundPhrase, foundSchedule, foundPhrase != ""
}

// bestSchedulePhraseInClause returns the readable phrase that ends in a time, then the one with the most words.
func bestSchedulePhraseInClause(words []string) (goalPhraseMatch, bool) {
	best, hasBest := goalPhraseMatch{}, false
	for start := range words {
		if !startsGoalSchedulePhrase(words[start]) {
			continue
		}
		for length := 1; length <= maxGoalSchedulePhraseWords && start+length <= len(words); length++ {
			match, readable := readGoalSchedulePhrase(words, start, start+length)
			if readable && (!hasBest || isBetterGoalPhrase(match, best)) {
				best, hasBest = match, true
			}
		}
	}
	return best, hasBest
}

// isBetterGoalPhrase prefers a phrase that ends in a time, then more words.
func isBetterGoalPhrase(candidate goalPhraseMatch, best goalPhraseMatch) bool {
	if candidate.endsInTime != best.endsInTime {
		return candidate.endsInTime
	}
	return candidate.wordCount > best.wordCount
}

// startsGoalSchedulePhrase says whether a schedule phrase in a goal may begin with this word.
func startsGoalSchedulePhrase(word string) bool {
	lower := strings.ToLower(strings.Trim(word, ".,;:!?\"'()"))
	return shared.IsOneOf(lower, goalPhraseStartWords) || isFullDayName(strings.TrimSuffix(lower, "s"))
}

// readGoalSchedulePhrase reads words[start:end] as a schedule with the stricter goal rules.
func readGoalSchedulePhrase(words []string, start int, end int) (goalPhraseMatch, bool) {
	phrase := strings.Trim(strings.Join(words[start:end], " "), ".,;:!?\"'")
	schedule, isReadable := NormalizeSchedule(phrase)
	if !isReadable {
		return goalPhraseMatch{}, false
	}
	match := goalPhraseMatch{phrase: phrase, schedule: schedule, wordCount: end - start, endIndex: end}
	if strings.HasPrefix(schedule, "every ") {
		match.endsInTime = true
		return match, intervalPhraseEndsCleanly(words, end)
	}
	tokens := goalTimeTokens(phrase)
	match.endsInTime = len(tokens) > 0 && isGoalTimeAt(tokens, len(tokens)-1)
	for index := range tokens {
		if isGoalTimeAt(tokens, index) {
			return match, true
		}
	}
	return goalPhraseMatch{}, false
}

// intervalPhraseEndsCleanly says whether the words after "every 2 hours" leave it a schedule.
func intervalPhraseEndsCleanly(words []string, end int) bool {
	if end >= len(words) {
		return true
	}
	next := strings.ToLower(strings.Trim(words[end], ".,;:!?\"'()"))
	return shared.IsOneOf(next, goalIntervalFollowWords)
}

// goalTimeTokens lower-cases the phrase, drops a trailing note such as "(UTC)" and joins "9 am" into "9am".
func goalTimeTokens(phrase string) []string {
	lower := strings.ToLower(scheduleTrailingNotePattern.ReplaceAllString(phrase, ""))
	return strings.Fields(weeklyPeriodSpacePattern.ReplaceAllString(lower, "$1$2"))
}

// isGoalTimeAt says whether the token is an explicit time: 9am, 9:30, 17:00, or a bare hour right after "at".
func isGoalTimeAt(tokens []string, index int) bool {
	if goalExplicitTimePattern.MatchString(tokens[index]) {
		return true
	}
	return index > 0 && tokens[index-1] == "at" && goalBareHourPattern.MatchString(tokens[index])
}

// mentionsFullDayName says whether any word is a full day name, in which case a second schedule may follow.
func mentionsFullDayName(words []string) bool {
	for _, word := range words {
		lower := strings.ToLower(strings.Trim(word, ".,;:!?\"'()"))
		if isFullDayName(strings.TrimSuffix(lower, "s")) {
			return true
		}
	}
	return false
}

// isSameSchedule reports whether two readable schedules fire at the same times; an unreadable one never matches.
func isSameSchedule(first string, second string) bool {
	firstNormalized, firstReadable := NormalizeSchedule(first)
	secondNormalized, secondReadable := NormalizeSchedule(second)
	if !firstReadable || !secondReadable {
		return false
	}
	firstSchedule, firstErr := cron.Parse(firstNormalized)
	secondSchedule, secondErr := cron.Parse(secondNormalized)
	return firstErr == nil && secondErr == nil && firstSchedule.Canonical == secondSchedule.Canonical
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
	if hours, isWeekly := weeklyIntervalHours(schedule); isWeekly {
		return hours, expression
	}
	return float64(24 / len(schedule.Hours)), expression
}

// weeklyIntervalHours is the average hours between runs of a cron line that runs on some days of the week only,
// such as "0 9 * * 1" (168 hours). The weekday shorthand and day-of-month lines keep the daily reading.
func weeklyIntervalHours(schedule types.Schedule) (float64, bool) {
	if schedule.Form != cron.FormCron || !schedule.DayOfWeekRestricted || schedule.DayOfMonthRestricted {
		return 0, false
	}
	runsPerWeek := len(schedule.DaysOfWeek) * len(schedule.Hours)
	if runsPerWeek == 0 {
		return 0, false
	}
	return float64(7*24) / float64(runsPerWeek), true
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

// goalSourceQuestionID is the id and slot of the question asked when the goal names a source the answer does not.
const goalSourceQuestionID = "contradiction.goal_source"

// Names used in more than one source list.
const (
	sourceNameGmail   = "gmail"
	sourceNameSlack   = "slack"
	sourceNameReddit  = "reddit"
	sourceWordEmail   = "email"
	sourceWordInbox   = "inbox"
	sourceNameTwitter = "twitter"
	sourceNameYouTube = "youtube"
	sourceNameXDotCom = "x.com"
)

// distinctiveGoalSourceSystems are the systems a goal can name as a source. Words such as "email", "folder",
// "api" or "alerts" are left out: in a goal they are rarely the source itself. Many of these systems are also
// outputs, so a name counts only in a read context (see namesSourceInReadContext).
var distinctiveGoalSourceSystems = []string{
	sourceNameGmail, sourceNameSlack, "notion", "github", "jira", "linear", sourceNameYouTube, sourceNameReddit, "substack",
	"discord", "rss feed", sourceNameTwitter, "google sheets", sourceNameXDotCom, "youtu.be",
}

// sourceAliasGroups lists names of one and the same source; the first name of a group is the one shown.
var sourceAliasGroups = [][]string{
	{"hacker news", "news.ycombinator.com", "ycombinator", "hn front page"},
	{"product hunt", "producthunt"},
	{"stack overflow", "stackoverflow"},
	{"lobsters", "lobste.rs"},
	{"new york times", "nytimes"},
	{sourceNameTwitter, sourceNameXDotCom},
	{sourceNameYouTube, "youtu.be"},
}

// sourceInputOnlyAliases are words that show an answer reads from a system, though they are too common to
// name that system in a goal.
var sourceInputOnlyAliases = map[string][]string{
	sourceNameGmail: {sourceWordInbox, "mailbox", sourceWordEmail},
}

// sourceInputPrefixAliases are word starts that show an answer reads from a system: "r/golang", "#alerts".
var sourceInputPrefixAliases = map[string][]string{
	sourceNameReddit: {"r/"},
	sourceNameSlack:  {"#"},
}

// sourceDisplayNames are the names as their owners write them; other names are shown with capital letters.
var sourceDisplayNames = map[string]string{
	"github": "GitHub", "bbc": "BBC", "rss feed": "RSS feed", "hacker news": "Hacker News", sourceNameYouTube: "YouTube",
	"github trending": "GitHub trending", "arxiv": "arXiv", "nytimes": "NYTimes", sourceNameXDotCom: "X", "dev.to": "DEV",
	"google sheets": "Google Sheets", "stackoverflow": "Stack Overflow", "lobste.rs": "Lobsters",
}

// goalOutputVerbs are verbs that put something somewhere: a name after them is a destination, not a source.
var goalOutputVerbs = strings.Fields("post send save append write add create open publish notify share upload push log put store export forward copy record notified notify alert alerts ping")

// goalOutputPrepositions come between an output verb and its destination.
var goalOutputPrepositions = strings.Fields("to into in on")

// goalOutputNounsAfter follow a destination name ("slack message", "jira ticket").
var goalOutputNounsAfter = strings.Fields("message messages channel channels page pages ticket tickets notification notifications dm")

// goalReadWordsBefore are words right before a name that show the goal reads from it.
var goalReadWordsBefore = strings.Fields("from of read reads fetch watch monitor check summarize summarise scrape pull get collect track grab parse poll search scan watching monitoring when whenever if after")

// goalReadWordsAfter are words right after a name that show the goal reads its content.
var goalReadWordsAfter = strings.Fields("stories posts issues feed inbox top front trending newest latest new videos threads comments mentions tweets releases launches papers articles headlines emails prs commits")

// goalNameFillers may stand between a preposition and a name ("to my Slack", "from the Reddit").
var goalNameFillers = strings.Fields("the my our your a an this that its their")

// maxGoalOutputVerbDistance is how many words before a preposition an output verb may stand ("post it to Slack").
const maxGoalOutputVerbDistance = 4

// maxGoalReadWordDistance is how many words before a name a read word may stand ("read my rss feed").
const maxGoalReadWordDistance = 3

// GoalNamedSources lists the known sites and systems the goal reads from, each once, in lower case. A name that is
// a destination ("post it to Slack") or that stands in no read context is left out: when it is unclear, nothing
// is asked.
func GoalNamedSources(goal string) []string {
	tokens := goalTokens(goal)
	found := []string{}
	for _, name := range append(append([]string{}, namedPublicSites...), distinctiveGoalSourceSystems...) {
		if !namesSourceInReadContext(tokens, name) {
			continue
		}
		canonical := canonicalSourceName(name)
		if !shared.IsOneOf(canonical, found) {
			found = append(found, canonical)
		}
	}
	return withoutContainedSourceNames(found)
}

// goalTokens splits the goal into lower-case words; dots and slashes inside a word stay ("dev.to", "r/golang").
func goalTokens(goal string) []string {
	words := strings.FieldsFunc(strings.ToLower(goal), func(character rune) bool {
		return isNotLetterOrDigit(character) && character != '.' && character != '/' && character != '#'
	})
	tokens := []string{}
	for _, word := range words {
		word = strings.Trim(word, ".")
		if word != "" {
			tokens = append(tokens, word)
		}
	}
	return tokens
}

// findSourceName returns the token index where the whole-word name starts, or -1.
func findSourceName(tokens []string, name string) (int, int) {
	nameTokens := strings.Fields(name)
	for start := 0; start+len(nameTokens) <= len(tokens); start++ {
		if isNameAt(tokens, start, nameTokens) {
			return start, start + len(nameTokens)
		}
	}
	return -1, -1
}

// isNameAt reports whether the name's words are the tokens from start on; a dotted name may continue as a path.
func isNameAt(tokens []string, start int, nameTokens []string) bool {
	for offset, nameToken := range nameTokens {
		token := tokens[start+offset]
		if token == nameToken {
			continue
		}
		if strings.Contains(nameToken, ".") && strings.HasPrefix(token, nameToken+"/") {
			continue
		}
		return false
	}
	return true
}

// namesSourceInReadContext reports whether the name is in the goal as a place to read from. Public sites count
// unless they are a destination; systems count only after a read word or before a word about their content.
func namesSourceInReadContext(tokens []string, name string) bool {
	start, end := findSourceName(tokens, name)
	if start < 0 {
		return false
	}
	if isGoalDestination(tokens, start, end) {
		return false
	}
	if shared.IsOneOf(name, namedPublicSites) {
		return true
	}
	return hasGoalReadWordAround(tokens, start, end)
}

// isGoalDestination reports whether the name follows an output verb and a preposition, or is followed by a word
// such as "message" or "ticket".
func isGoalDestination(tokens []string, start int, end int) bool {
	if end < len(tokens) && shared.IsOneOf(tokens[end], goalOutputNounsAfter) && !hasGoalReadWordBefore(tokens, start) {
		return true
	}
	return followsOutputVerbAndPreposition(tokens, start)
}

// followsOutputVerbAndPreposition reports whether the name comes after "<output verb> ... to/into/in/on".
func followsOutputVerbAndPreposition(tokens []string, start int) bool {
	index := start - 1
	for index >= 0 && shared.IsOneOf(tokens[index], goalNameFillers) {
		index--
	}
	if index < 0 || !shared.IsOneOf(tokens[index], goalOutputPrepositions) {
		return false
	}
	for distance := 1; distance <= maxGoalOutputVerbDistance && index-distance >= 0; distance++ {
		if shared.IsOneOf(tokens[index-distance], goalOutputVerbs) {
			return true
		}
	}
	return false
}

// hasGoalReadWordBefore reports whether a read word stands within a few words before the name.
func hasGoalReadWordBefore(tokens []string, start int) bool {
	for distance := 1; distance <= maxGoalReadWordDistance && start-distance >= 0; distance++ {
		if shared.IsOneOf(tokens[start-distance], goalReadWordsBefore) {
			return true
		}
	}
	return false
}

// hasGoalReadWordAround reports whether a read word stands just before the name, or a content word just after.
func hasGoalReadWordAround(tokens []string, start int, end int) bool {
	if hasGoalReadWordBefore(tokens, start) {
		return true
	}
	return end < len(tokens) && shared.IsOneOf(tokens[end], goalReadWordsAfter)
}

// canonicalSourceName maps a name to the first name of its alias group.
func canonicalSourceName(name string) string {
	for _, group := range sourceAliasGroups {
		if shared.IsOneOf(name, group) {
			return group[0]
		}
	}
	return name
}

// withoutContainedSourceNames drops a name that is a whole part of a longer found name ("github" in "github trending").
func withoutContainedSourceNames(names []string) []string {
	kept := []string{}
	for _, name := range names {
		isContained := false
		for _, other := range names {
			if other != name && textNamesSource(other, name) {
				isContained = true
			}
		}
		if !isContained {
			kept = append(kept, name)
		}
	}
	return kept
}

// namesAnyGoalSource reports whether the text mentions one of the sources or an alias of it.
func namesAnyGoalSource(answer string, namedSources []string) bool {
	text := strings.ToLower(answer)
	for _, name := range namedSources {
		for _, alias := range sourceAliases(name) {
			if textNamesSource(text, alias) {
				return true
			}
		}
		if hasAnyPrefixToken(text, sourceInputPrefixAliases[name]) {
			return true
		}
	}
	return false
}

// sourceAliases lists the name, the names of its alias group and the words that show an answer reads from it.
func sourceAliases(name string) []string {
	aliases := []string{name}
	for _, group := range sourceAliasGroups {
		if group[0] == name {
			aliases = group
		}
	}
	return append(append([]string{}, aliases...), sourceInputOnlyAliases[name]...)
}

// hasAnyPrefixToken reports whether a word of the text starts with one of the prefixes.
func hasAnyPrefixToken(text string, prefixes []string) bool {
	for _, token := range strings.Fields(text) {
		for _, prefix := range prefixes {
			if strings.HasPrefix(strings.Trim(token, ",;:!?\"'()"), prefix) {
				return true
			}
		}
	}
	return false
}

// goalSourceAnswer is the source answer of the intent: its inputs, or the resolved inputs assumption.
func goalSourceAnswer(intent *intakemodels.IntentContract) string {
	values := []string{}
	for _, input := range intent.Inputs {
		values = append(values, input.Value)
	}
	if len(values) == 0 {
		if assumption, found := FindAssumption(intent, slotInputs); found && !assumption.Unresolved {
			values = append(values, assumption.Value)
		}
	}
	return strings.TrimSpace(strings.Join(values, "; "))
}

// goalReadSources are the goal's named sources minus the ones the outputs name: a place the goal writes to is
// never the place it reads from.
func goalReadSources(intent *intakemodels.IntentContract) []string {
	outputs := []string{}
	for _, output := range intent.Outputs {
		outputs = append(outputs, output.Value)
	}
	if assumption, found := FindAssumption(intent, "outputs"); found {
		outputs = append(outputs, assumption.Value)
	}
	outputText := strings.Join(outputs, " ")
	sources := []string{}
	for _, name := range GoalNamedSources(intent.Goal) {
		if !namesAnyGoalSource(outputText, []string{name}) {
			sources = append(sources, name)
		}
	}
	return sources
}

// GuardSourceAgainstGoal asks which source the user wants when the goal reads from a known site or system and the
// source answer names none of them, for example "Hacker News" in the goal and a Google News search as answer.
func GuardSourceAgainstGoal(intent *intakemodels.IntentContract) *sharedmodels.Question {
	namedSources := goalReadSources(intent)
	answered := goalSourceAnswer(intent)
	if len(namedSources) == 0 || answered == "" || isNoSourceAnswer(strings.ToLower(answered)) {
		return nil
	}
	if namesAnyGoalSource(answered, namedSources) {
		return nil
	}
	goalSource := goalSourceFromGoal(intent.Goal, namedSources[0])
	shownNames := strings.Join(displaySourceNames(namedSources), ", ")
	return &sharedmodels.Question{
		ID:   goalSourceQuestionID,
		Slot: goalSourceQuestionID,
		Text: fmt.Sprintf("Your goal reads from %s but the source answer is %s. Which one?", shownNames, answered),
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: goalSource, Label: shownNames, Description: "from your goal; reads " + goalSource},
			{Value: answered, Label: answered, Description: "your source answer"},
		},
		Default: goalSource, Recommended: goalSource,
	}
}

// goalSourceFromGoal builds a specific source from the goal's clause that names the site: the clause up to the
// first " and " or " then " after the name. It falls back to "<Site>, as described in the goal".
func goalSourceFromGoal(goal string, namedSource string) string {
	nameShape := regexp.MustCompile(`(^|[^a-z0-9])` + regexp.QuoteMeta(namedSource) + `($|[^a-z0-9])`)
	for _, clause := range goalClauseBreakPattern.Split(goal, -1) {
		clause = strings.TrimSpace(clause)
		lowerClause := strings.ToLower(clause)
		location := nameShape.FindStringSubmatchIndex(lowerClause)
		if location == nil || len(lowerClause) != len(clause) {
			continue
		}
		clause = cutClauseAfterName(clause, location[4])
		if IsSpecificValue(slotSpecificSource, clause) {
			return clause
		}
	}
	return displaySourceNames([]string{namedSource})[0] + ", as described in the goal"
}

// cutClauseAfterName ends the clause at the first " and " or " then " after the name's end.
func cutClauseAfterName(clause string, nameEnd int) string {
	lowerClause := strings.ToLower(clause)
	for _, joiner := range []string{" and ", " then "} {
		if cut := strings.Index(lowerClause[nameEnd:], joiner); cut >= 0 {
			clause = strings.TrimSpace(clause[:nameEnd+cut])
			lowerClause = strings.ToLower(clause)
		}
	}
	return clause
}

// displaySourceNames shows each source name as its owner writes it, or with a capital letter on every word.
func displaySourceNames(names []string) []string {
	shown := []string{}
	for _, name := range names {
		if display, found := sourceDisplayNames[name]; found {
			shown = append(shown, display)
			continue
		}
		words := strings.Fields(name)
		for index, word := range words {
			words[index] = strings.ToUpper(word[:1]) + word[1:]
		}
		shown = append(shown, strings.Join(words, " "))
	}
	return shown
}
