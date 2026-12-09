package services

import (
	"strings"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// RoundOneQuestionBudget is the most questions the first interview round may ask (PRD §8 phase 0).
const RoundOneQuestionBudget = 8

// slotAnswerSeparator joins several answer values into one recorded assumption value.
const slotAnswerSeparator = ", "

// SlotEngine is the deterministic part of intake: which slots are open, how ambiguous the intent is,
// what to ask next, how an answer lands in the intent, and which criteria are untestable.
type SlotEngine interface {
	OpenSlots(intent *models.IntentContract, recipe *models.Recipe) []models.SlotState
	AmbiguityScore(states []models.SlotState) int
	NextQuestions(states []models.SlotState, budgetLeft int) []models.Question
	ApplyAnswer(intent *models.IntentContract, slot models.RecipeSlot, answer models.Answer) error
	UntestableCriteria(intent *models.IntentContract) []string
	// AssumeDefaults answers every unfilled slot that has a default and returns those slot ids.
	AssumeDefaults(intent *models.IntentContract, states []models.SlotState) ([]string, error)
	// FindUntestableCriteria lists each success criterion that cannot be tested yet, with the reason.
	FindUntestableCriteria(intent *models.IntentContract) []models.UntestableCriterion
}

type slotEngine struct {
	baseSlots  []models.RecipeSlot // converted from the catalog, catalog order
	vagueTerms [][]string          // each term split into lower-case words
}

// NewSlotEngine builds the engine from a catalog that LoadIntentSlotCatalog returned.
func NewSlotEngine(catalog models.IntentSlotCatalog) SlotEngine {
	baseSlots := []models.RecipeSlot{}
	for _, definition := range catalog.Slots {
		baseSlots = append(baseSlots, models.RecipeSlot{
			ID: definition.ID, Question: definition.Question, Options: copyTexts(definition.Options), Default: definition.Default,
			Leverage: definition.Leverage, Required: definition.Required, IntentField: definition.IntentField,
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
func (engine *slotEngine) OpenSlots(intent *models.IntentContract, recipe *models.Recipe) []models.SlotState {
	// 1. Merge the base checklist with the recipe's slots.
	slots := engine.mergeRecipeSlots(recipe)
	// 2. Read each slot's value from the intent.
	states := []models.SlotState{}
	for _, slot := range slots {
		states = append(states, buildSlotState(intent, slot))
	}
	return states
}

// mergeRecipeSlots returns copies of the base slots, with recipe overrides applied and new recipe slots appended.
func (engine *slotEngine) mergeRecipeSlots(recipe *models.Recipe) []models.RecipeSlot {
	slots := []models.RecipeSlot{}
	for _, baseSlot := range engine.baseSlots {
		baseSlot.Options = copyTexts(baseSlot.Options)
		slots = append(slots, baseSlot)
	}
	if recipe == nil {
		return slots
	}
	seenRecipeIdentifiers := map[string]bool{}
	for _, recipeSlot := range recipe.Slots {
		if isBlank(recipeSlot.ID) || seenRecipeIdentifiers[recipeSlot.ID] {
			continue
		}
		seenRecipeIdentifiers[recipeSlot.ID] = true
		slots = applyRecipeSlot(slots, recipeSlot)
	}
	return slots
}

// applyRecipeSlot replaces the matching slot's settings, or appends the recipe slot as a new slot.
func applyRecipeSlot(slots []models.RecipeSlot, recipeSlot models.RecipeSlot) []models.RecipeSlot {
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
func overrideSlot(baseSlot models.RecipeSlot, recipeSlot models.RecipeSlot) models.RecipeSlot {
	if !isBlank(recipeSlot.Question) {
		baseSlot.Question = recipeSlot.Question
	}
	if len(recipeSlot.Options) > 0 {
		baseSlot.Options = recipeSlot.Options
	}
	if !isBlank(recipeSlot.Default) {
		baseSlot.Default = recipeSlot.Default
	}
	if recipeSlot.Leverage != 0 {
		baseSlot.Leverage = recipeSlot.Leverage
	}
	baseSlot.Required = baseSlot.Required || recipeSlot.Required
	return baseSlot
}

// buildSlotState reads one slot's value from the intent. A nil intent leaves the slot open.
func buildSlotState(intent *models.IntentContract, slot models.RecipeSlot) models.SlotState {
	state := models.SlotState{Slot: slot, Confidence: models.SlotConfidenceLow}
	if intent == nil {
		return state
	}
	state.Filled, state.Value = readSlotValue(intent, slot)
	if !state.Filled {
		return state
	}
	state.Confidence = models.SlotConfidenceHigh
	assumption, found := findAssumption(intent, slot.ID)
	state.Assumed = found && assumption.Assumed
	return state
}

// readSlotValue reads the slot from its intent field, or from the recorded assumption when it has no field.
func readSlotValue(intent *models.IntentContract, slot models.RecipeSlot) (bool, string) {
	if slot.IntentField != intentFieldNone && isIntentFieldKnown(slot.IntentField) {
		return readIntentField(intent, slot.IntentField)
	}
	assumption, found := findAssumption(intent, slot.ID)
	if !found || isBlank(assumption.Value) {
		return false, ""
	}
	return true, assumption.Value
}

// AmbiguityScore counts the required slots that are unfilled or not high confidence.
func (engine *slotEngine) AmbiguityScore(states []models.SlotState) int {
	score := 0
	for _, state := range states {
		if state.Slot.Required && isSlotStateOpen(state) {
			score++
		}
	}
	return score
}

// isSlotStateOpen is true for a slot that is unfilled or filled with a confidence that is not high.
func isSlotStateOpen(state models.SlotState) bool {
	return !state.Filled || state.Confidence != models.SlotConfidenceHigh
}

// ApplyAnswer writes one answer into the intent and records it as an assumption.
func (engine *slotEngine) ApplyAnswer(intent *models.IntentContract, slot models.RecipeSlot, answer models.Answer) error {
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
		writeIntentField(intent, slot.IntentField, values)
	}
	upsertAssumption(intent, slot.ID, strings.Join(values, slotAnswerSeparator), answer.UsedDefault)
	return nil
}

// AssumeDefaults answers every unfilled slot that has a default, in state order, and returns the slot ids.
func (engine *slotEngine) AssumeDefaults(intent *models.IntentContract, states []models.SlotState) ([]string, error) {
	if intent == nil {
		return nil, apperrors.NewErrInvalidInput("intent", "is required")
	}
	assumedSlotIDs := []string{}
	for _, state := range states {
		if state.Filled || isBlank(state.Slot.Default) {
			continue
		}
		answer := models.Answer{QuestionID: state.Slot.ID, UsedDefault: true}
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
