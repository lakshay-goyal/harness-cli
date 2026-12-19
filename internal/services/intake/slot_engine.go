package intake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// RoundOneQuestionBudget is the most questions the first interview round may ask (PRD §8 phase 0 said 8;
// one more since the framework question was added, so the optional inputs question still fits).
const RoundOneQuestionBudget = 5

// slotAnswerSeparator joins several answer values into one recorded assumption value.
const slotAnswerSeparator = ", "

// SlotOptionOther is the slot option that means "something else": the question then lists the other options and
// lets the person type their own answer instead of picking the word "other".
const SlotOptionOther = "other"

type slotEngine struct {
	baseSlots  []intakemodels.RecipeSlot // converted from the catalog, catalog order
	vagueTerms [][]string                // each term split into lower-case words
}

// NewSlotEngine builds the engine from a catalog that LoadIntentSlotCatalog returned.
func NewSlotEngine(catalog intakemodels.IntentSlotCatalog) types.SlotEngine {
	baseSlots := []intakemodels.RecipeSlot{}
	for _, definition := range catalog.Slots {
		baseSlots = append(baseSlots, intakemodels.RecipeSlot{
			ID: definition.ID, Question: definition.Question, Options: copyTexts(definition.Options), Default: definition.Default,
			Leverage: definition.Leverage, Required: definition.Required, IntentField: definition.IntentField,
			Ask: definition.Ask, Derive: definition.Derive, Specific: definition.Specific,
		})
	}
	vagueTerms := [][]string{}
	for _, term := range catalog.VagueTerms {
		words := splitCriterionWords(term)
		if len(words) > 0 {
			vagueTerms = append(vagueTerms, words)
		}
	}
	return &slotEngine{baseSlots: baseSlots, vagueTerms: vagueTerms}
}

// OpenSlots returns the base slots plus the recipe's slots, each with how far the intent already fills it.
func (engine *slotEngine) OpenSlots(intent *intakemodels.IntentContract, recipe *intakemodels.Recipe) []intakemodels.SlotState {
	// 1. Merge the base checklist with the recipe's slots.
	slots := engine.mergeRecipeSlots(recipe)
	// 2. Read each slot's value from the intent.
	states := []intakemodels.SlotState{}
	for _, slot := range slots {
		states = append(states, buildSlotState(intent, slot))
	}
	return states
}

// mergeRecipeSlots returns copies of the base slots, with recipe overrides applied and new recipe slots appended.
func (engine *slotEngine) mergeRecipeSlots(recipe *intakemodels.Recipe) []intakemodels.RecipeSlot {
	slots := []intakemodels.RecipeSlot{}
	for _, baseSlot := range engine.baseSlots {
		baseSlot.Options = copyTexts(baseSlot.Options)
		slots = append(slots, baseSlot)
	}
	if recipe == nil {
		return slots
	}
	seenRecipeIdentifiers := map[string]bool{}
	for _, recipeSlot := range recipe.Slots {
		if IsBlank(recipeSlot.ID) || seenRecipeIdentifiers[recipeSlot.ID] {
			continue
		}
		seenRecipeIdentifiers[recipeSlot.ID] = true
		slots = applyRecipeSlot(slots, recipeSlot)
	}
	return slots
}

// applyRecipeSlot replaces the matching slot's settings, or appends the recipe slot as a new slot.
func applyRecipeSlot(slots []intakemodels.RecipeSlot, recipeSlot intakemodels.RecipeSlot) []intakemodels.RecipeSlot {
	recipeSlot.Options = copyTexts(recipeSlot.Options)
	for index := range slots {
		if slots[index].ID == recipeSlot.ID {
			slots[index] = overrideSlot(slots[index], recipeSlot)
			return slots
		}
	}
	return append(slots, recipeSlot)
}

// overrideSlot copies the settings the recipe sets onto the base slot. It keeps the base intent field
// and never makes a required slot optional.
func overrideSlot(baseSlot intakemodels.RecipeSlot, recipeSlot intakemodels.RecipeSlot) intakemodels.RecipeSlot {
	if !IsBlank(recipeSlot.Question) {
		baseSlot.Question = recipeSlot.Question
	}
	if len(recipeSlot.Options) > 0 {
		baseSlot.Options = recipeSlot.Options
	}
	if !IsBlank(recipeSlot.Default) {
		baseSlot.Default = recipeSlot.Default
	}
	if recipeSlot.Leverage != 0 {
		baseSlot.Leverage = recipeSlot.Leverage
	}
	baseSlot.Required = baseSlot.Required || recipeSlot.Required
	return baseSlot
}

// buildSlotState reads one slot's value from the intent. A nil intent leaves the slot open.
func buildSlotState(intent *intakemodels.IntentContract, slot intakemodels.RecipeSlot) intakemodels.SlotState {
	state := intakemodels.SlotState{Slot: slot, Confidence: intakemodels.SlotConfidenceLow}
	if intent == nil {
		return state
	}
	state.Filled, state.Value = readSlotValue(intent, slot)
	if !state.Filled {
		return state
	}
	state.Confidence = intakemodels.SlotConfidenceHigh
	assumption, found := FindAssumption(intent, slot.ID)
	state.Assumed = found && assumption.Assumed
	return state
}

// readSlotValue reads the slot from its intent field, or from the recorded assumption when it has no field.
func readSlotValue(intent *intakemodels.IntentContract, slot intakemodels.RecipeSlot) (bool, string) {
	if assumption, found := FindAssumption(intent, slot.ID); found && assumption.Unresolved {
		return true, assumption.Value
	}
	if slot.IntentField != intentFieldNone && isIntentFieldKnown(slot.IntentField) {
		return readIntentField(intent, slot.IntentField)
	}
	assumption, found := FindAssumption(intent, slot.ID)
	if !found || IsBlank(assumption.Value) {
		return false, ""
	}
	return true, assumption.Value
}

// AmbiguityScore counts the required slots that are unfilled or not high confidence.
func (engine *slotEngine) AmbiguityScore(states []intakemodels.SlotState) int {
	score := 0
	for _, state := range states {
		if state.Slot.Required && isSlotStateOpen(state) {
			score++
		}
	}
	return score
}

// isSlotStateOpen is true for a slot that is unfilled or filled with a confidence that is not high.
func isSlotStateOpen(state intakemodels.SlotState) bool {
	return !state.Filled || state.Confidence != intakemodels.SlotConfidenceHigh
}

// ApplyAnswer writes one answer into the intent and records it as an assumption.
func (engine *slotEngine) ApplyAnswer(intent *intakemodels.IntentContract, slot intakemodels.RecipeSlot, answer sharedmodels.Answer) error {
	// 1. Check everything first, so a bad answer leaves the intent as it was.
	if err := guardAnswerArguments(intent, slot); err != nil {
		return err
	}
	if err := guardAnswerBelongsToSlot(slot, answer); err != nil {
		return err
	}
	values, err := resolveAnswerValues(slot, answer)
	if err != nil {
		return err
	}
	if err := guardIntentFieldIsKnown(slot); err != nil {
		return err
	}
	if err := guardValuesAreOptions(slot, values); err != nil {
		return err
	}
	if err := guardValueCount(slot, values); err != nil {
		return err
	}
	if err := guardFieldAcceptsValues(slot, values); err != nil {
		return err
	}
	// 2. Write the intent field, then remember the answer.
	if slot.IntentField != intentFieldNone {
		if err := writeIntentField(intent, slot.IntentField, values); err != nil {
			return err
		}
	}
	upsertAssumption(intent, slot.ID, strings.Join(values, slotAnswerSeparator), answer.UsedDefault)
	return nil
}

// AssumeDefaults answers every unfilled slot that has a default, in state order, and returns the slot ids.
func (engine *slotEngine) AssumeDefaults(intent *intakemodels.IntentContract, states []intakemodels.SlotState) ([]string, error) {
	if intent == nil {
		return nil, sharederrors.NewErrInvalidInput("intent", "is required")
	}
	assumedSlotIDs := []string{}
	for _, state := range states {
		if state.Filled || IsBlank(state.Slot.Default) {
			continue
		}
		answer := sharedmodels.Answer{QuestionID: state.Slot.ID, UsedDefault: true}
		if err := engine.ApplyAnswer(intent, state.Slot, answer); err != nil {
			return assumedSlotIDs, err
		}
		assumedSlotIDs = append(assumedSlotIDs, state.Slot.ID)
	}
	return assumedSlotIDs, nil
}

// copyTexts returns a new slice with the same texts, so callers never share memory with the engine.
func copyTexts(texts []string) []string {
	if texts == nil {
		return nil
	}
	return append([]string{}, texts...)
}

// slotCatalogFieldName is the Field every catalog error carries.
const slotCatalogFieldName = "intent_slots.yaml"

// slotIdentifierPattern is the shape a slot id must have.
var slotIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// LoadIntentSlotCatalog decodes and checks an intent_slots.yaml document.
func LoadIntentSlotCatalog(document []byte) (intakemodels.IntentSlotCatalog, error) {
	// 1. Decode the document; unknown keys and data after the object are errors.
	catalog, err := decodeSlotCatalog(document)
	if err != nil {
		return intakemodels.IntentSlotCatalog{}, err
	}
	// 2. Check the version, the slots and the vague terms.
	if err := checkSlotCatalogVersion(catalog); err != nil {
		return intakemodels.IntentSlotCatalog{}, err
	}
	if err := checkSlotCatalogSlots(catalog); err != nil {
		return intakemodels.IntentSlotCatalog{}, err
	}
	if err := checkSlotCatalogVagueTerms(catalog); err != nil {
		return intakemodels.IntentSlotCatalog{}, err
	}
	return catalog, nil
}

// decodeSlotCatalog reads one JSON object into a catalog and rejects anything else.
func decodeSlotCatalog(document []byte) (intakemodels.IntentSlotCatalog, error) {
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.DisallowUnknownFields()
	var catalog intakemodels.IntentSlotCatalog
	if err := decoder.Decode(&catalog); err != nil {
		return intakemodels.IntentSlotCatalog{}, sharederrors.NewErrInvalidInput(slotCatalogFieldName, "is not a valid slot catalog: "+err.Error())
	}
	var extraData json.RawMessage
	if err := decoder.Decode(&extraData); err != io.EOF {
		return intakemodels.IntentSlotCatalog{}, sharederrors.NewErrInvalidInput(slotCatalogFieldName, "is not a valid slot catalog: data after the JSON object")
	}
	return catalog, nil
}

// The fixed "why" texts of the questions.
const (
	slotWhyRequired = "Forge needs this before it can design the workflow."
	slotWhyOptional = "Optional. Choose the default to skip it."
)

// NextQuestions returns the questions to ask next: open slots only, required first, then by leverage, then by id.
func (engine *slotEngine) NextQuestions(states []intakemodels.SlotState, budgetLeft int) []sharedmodels.Question {
	// 1. Work out how many questions fit.
	questionLimit := questionLimitForBudget(budgetLeft)
	if questionLimit <= 0 {
		return []sharedmodels.Question{}
	}
	// 2. Keep the open slots and put them in asking order (on a copy).
	openStates := sortOpenStates(states)
	// 3. Build one question per slot, up to the limit. Optional slots wait until no required slot is open.
	return questionsForOpenStates(openStates, questionLimit, hasRequiredOpenSlot(openStates))
}

// questionLimitForBudget caps the budget at one round's limit.
func questionLimitForBudget(budgetLeft int) int {
	if budgetLeft > RoundOneQuestionBudget {
		return RoundOneQuestionBudget
	}
	return budgetLeft
}

// hasRequiredOpenSlot reports whether any open slot is required.
func hasRequiredOpenSlot(openStates []intakemodels.SlotState) bool {
	for _, state := range openStates {
		if state.Slot.Required && state.Slot.Ask != SlotAskNever {
			return true
		}
	}
	return false
}

// questionsForOpenStates builds one question per slot, up to the limit, required slots first.
func questionsForOpenStates(openStates []intakemodels.SlotState, questionLimit int, hasRequiredOpen bool) []sharedmodels.Question {
	questions := []sharedmodels.Question{}
	for _, state := range openStates {
		if len(questions) == questionLimit {
			break
		}
		if !shouldAskSlot(state.Slot, hasRequiredOpen) {
			continue
		}
		questions = append(questions, buildQuestion(state))
	}
	return questions
}

// shouldAskSlot reports whether the slot is askable in this round.
func shouldAskSlot(slot intakemodels.RecipeSlot, hasRequiredOpen bool) bool {
	if slot.Ask == SlotAskNever {
		return false
	}
	return !hasRequiredOpen || slot.Required
}

// sortOpenStates copies the open states and sorts the copy: required first, leverage high to low, id A to Z.
func sortOpenStates(states []intakemodels.SlotState) []intakemodels.SlotState {
	openStates := []intakemodels.SlotState{}
	for _, state := range states {
		if isSlotStateOpen(state) {
			openStates = append(openStates, state)
		}
	}
	sort.SliceStable(openStates, func(left int, right int) bool {
		return isAskedBefore(openStates[left].Slot, openStates[right].Slot)
	})
	return openStates
}

// isAskedBefore says whether the first slot must be asked before the second.
func isAskedBefore(first intakemodels.RecipeSlot, second intakemodels.RecipeSlot) bool {
	if first.Required != second.Required {
		return first.Required
	}
	if first.Leverage != second.Leverage {
		return first.Leverage > second.Leverage
	}
	return first.ID < second.ID
}

// buildQuestion turns one open slot into a typed question.
func buildQuestion(state intakemodels.SlotState) sharedmodels.Question {
	slot := state.Slot
	question := sharedmodels.Question{
		ID: slot.ID, Slot: slot.ID, Text: slot.Question, Kind: sharedmodels.QuestionKindFreeText,
		Default: slot.Default, Recommended: slot.Default, Why: slotWhyRequired,
	}
	if len(slot.Options) > 0 {
		question.Kind = sharedmodels.QuestionKindSingleChoice
		question.AllowOther = SlotTakesOtherValue(slot)
	}
	for _, option := range slot.Options {
		if strings.EqualFold(strings.TrimSpace(option), SlotOptionOther) {
			continue // the text box under the options takes the person's own answer
		}
		if isOneOfIgnoringCase(option, optionValuesOf(question.Options)) {
			continue // a repeated option would make the question malformed
		}
		question.Options = append(question.Options, sharedmodels.QuestionOption{Value: option, Label: option})
	}
	if state.Filled {
		question.Recommended = state.Value
		question.Why = fmt.Sprintf("Forge read %q from your request. Confirm it or give the right value.", state.Value)
	} else if !slot.Required {
		question.Why = slotWhyOptional
	}
	// A default or recommendation that is not one of the options would be rejected by the prompter, unless the
	// person may type their own answer.
	if len(question.Options) > 0 && !question.AllowOther {
		question.Default = keepWhenAnOption(question.Default, question.Options)
		question.Recommended = keepWhenAnOption(question.Recommended, question.Options)
	}
	return question
}

// optionValuesOf lists the values of the question options.
func optionValuesOf(options []sharedmodels.QuestionOption) []string {
	values := []string{}
	for _, option := range options {
		values = append(values, option.Value)
	}
	return values
}

// isOneOfIgnoringCase says whether the text equals one of the values, ignoring upper and lower case.
func isOneOfIgnoringCase(text string, values []string) bool {
	for _, value := range values {
		if strings.EqualFold(text, value) {
			return true
		}
	}
	return false
}

// keepWhenAnOption returns the value when it is one of the options, else "".
func keepWhenAnOption(value string, options []sharedmodels.QuestionOption) string {
	if shared.IsOneOf(value, optionValuesOf(options)) {
		return value
	}
	return ""
}

// FindUntestableCriteria lists each success criterion that cannot be tested yet, in intent order.
func (engine *slotEngine) FindUntestableCriteria(intent *intakemodels.IntentContract) []intakemodels.UntestableCriterion {
	found := []intakemodels.UntestableCriterion{}
	if intent == nil {
		return found
	}
	for index, criterion := range intent.SuccessCriteria {
		problem, isUntestable := engine.checkCriterion(criterion)
		if !isUntestable {
			continue
		}
		problem.ID = criterion.ID
		if IsBlank(criterion.ID) {
			problem.ID = fmt.Sprintf("success_criteria[%d]", index)
		}
		found = append(found, problem)
	}
	return found
}

// UntestableCriteria returns the ids of the criteria FindUntestableCriteria reports.
func (engine *slotEngine) UntestableCriteria(intent *intakemodels.IntentContract) []string {
	ids := []string{}
	for _, problem := range engine.FindUntestableCriteria(intent) {
		ids = append(ids, problem.ID)
	}
	return ids
}

// checkCriterion applies the first rule the criterion breaks. The id is filled in by the caller.
func (engine *slotEngine) checkCriterion(criterion intakemodels.SuccessCriterion) (intakemodels.UntestableCriterion, bool) {
	if IsBlank(criterion.Text) {
		return untestableBecause(intakemodels.UntestableCodeEmptyText, "", "has no text"), true
	}
	if IsBlank(criterion.Check) {
		return untestableBecause(intakemodels.UntestableCodeMissingCheck, "", "has no check; use deterministic, judge or simulated-clock"), true
	}
	if !isKnownCriterionCheck(criterion.Check) {
		reason := fmt.Sprintf("check %q is not one of deterministic, judge, simulated-clock", criterion.Check)
		return untestableBecause(intakemodels.UntestableCodeUnknownCheck, "", reason), true
	}
	if criterion.Check == intakemodels.CriterionCheckJudge {
		if IsBlank(criterion.Rubric) {
			return untestableBecause(intakemodels.UntestableCodeJudgeWithoutRubric, "", "uses a judge but names no rubric"), true
		}
		return intakemodels.UntestableCriterion{}, false
	}
	term, foundTerm := engine.findVagueTerm(criterion.Text)
	if !foundTerm {
		return intakemodels.UntestableCriterion{}, false
	}
	reason := fmt.Sprintf("uses the vague term %q; give a measurable threshold or check it with a judge rubric", term)
	return untestableBecause(intakemodels.UntestableCodeVagueTerm, term, reason), true
}

// untestableBecause builds one finding (without the criterion id).
func untestableBecause(code string, term string, reason string) intakemodels.UntestableCriterion {
	return intakemodels.UntestableCriterion{Code: code, Term: term, Reason: reason}
}

// isKnownCriterionCheck says whether the check is one Forge knows.
func isKnownCriterionCheck(check string) bool {
	return shared.ValidateClosedListName(check, []string{intakemodels.CriterionCheckDeterministic, intakemodels.CriterionCheckJudge, intakemodels.CriterionCheckSimulatedClock})
}

// findVagueTerm returns the first catalog term whose words appear next to each other in the text.
func (engine *slotEngine) findVagueTerm(text string) (string, bool) {
	textWords := splitCriterionWords(text)
	for _, termWords := range engine.vagueTerms {
		if ContainsWordRun(textWords, termWords) {
			return strings.Join(termWords, " "), true
		}
	}
	return "", false
}

// splitCriterionWords lowercases the text and splits it into runs of letters and digits.
func splitCriterionWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), isNotLetterOrDigit)
}

// isNotLetterOrDigit is true for every character that is not a letter or digit.
func isNotLetterOrDigit(character rune) bool {
	return !unicode.IsLetter(character) && !unicode.IsDigit(character)
}
