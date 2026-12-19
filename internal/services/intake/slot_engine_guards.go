package intake

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
)

// guardAnswerArguments makes sure there is an intent to change and a slot to fill.
func guardAnswerArguments(intent *intakemodels.IntentContract, slot intakemodels.RecipeSlot) error {
	if intent == nil {
		return sharederrors.NewErrInvalidInput("intent", "is required")
	}
	if IsBlank(slot.ID) {
		return sharederrors.NewErrInvalidInput("slot", "is required")
	}
	return nil
}

// guardAnswerBelongsToSlot stops an answer for one question from filling another slot.
func guardAnswerBelongsToSlot(slot intakemodels.RecipeSlot, answer sharedmodels.Answer) error {
	if answer.QuestionID != "" && answer.QuestionID != slot.ID {
		reason := fmt.Sprintf("%q does not belong to slot %q", answer.QuestionID, slot.ID)
		return sharederrors.NewErrInvalidInput("answer.question_id", reason)
	}
	return nil
}

// resolveAnswerValues returns the values to store: the slot default when the user took it, else the non-blank answers.
func resolveAnswerValues(slot intakemodels.RecipeSlot, answer sharedmodels.Answer) ([]string, error) {
	answerField := "answer." + slot.ID
	if answer.UsedDefault {
		if IsBlank(slot.Default) {
			return nil, sharederrors.NewErrInvalidInput(answerField, "has no default; please answer it")
		}
		return []string{slot.Default}, nil
	}
	values := []string{}
	for _, value := range answer.Values {
		if !IsBlank(value) {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return nil, sharederrors.NewErrInvalidInput(answerField, "an answer is required")
	}
	return values, nil
}

// guardValuesAreOptions makes sure every value is one of the slot's options, when the slot has options.
func guardValuesAreOptions(slot intakemodels.RecipeSlot, values []string) error {
	if len(slot.Options) == 0 || SlotTakesOtherValue(slot) {
		return nil
	}
	for _, value := range values {
		if !shared.IsOneOf(value, slot.Options) {
			reason := "must be one of: " + strings.Join(slot.Options, ", ")
			return sharederrors.NewErrInvalidInput("answer."+slot.ID, reason)
		}
	}
	return nil
}

// guardValueCount makes sure a single-value field gets exactly one value.
func guardValueCount(slot intakemodels.RecipeSlot, values []string) error {
	if isIntentFieldManyValued(slot.IntentField) || len(values) == 1 {
		return nil
	}
	reason := fmt.Sprintf("expects one value, got %d", len(values))
	return sharederrors.NewErrInvalidInput("answer."+slot.ID, reason)
}

// guardIntentFieldIsKnown makes sure the slot's intent field exists, so a recipe mistake is not blamed on the answer.
func guardIntentFieldIsKnown(slot intakemodels.RecipeSlot) error {
	if !isIntentFieldKnown(slot.IntentField) {
		reason := fmt.Sprintf("unknown intent field %q", slot.IntentField)
		return sharederrors.NewErrInvalidInput("slots."+slot.ID+".intent_field", reason)
	}
	return nil
}

// guardFieldAcceptsValues makes sure the slot's intent field can hold the values.
func guardFieldAcceptsValues(slot intakemodels.RecipeSlot, values []string) error {
	for _, value := range values {
		reason := checkIntentFieldValue(slot.IntentField, value)
		if reason != "" {
			return sharederrors.NewErrInvalidInput("answer."+slot.ID, reason)
		}
	}
	return nil
}

// checkSlotCatalogVersion makes sure this Forge reads the catalog's version.
func checkSlotCatalogVersion(catalog intakemodels.IntentSlotCatalog) error {
	if catalog.SchemaVersion != intakemodels.CurrentIntentSlotCatalogSchemaVersion {
		reason := fmt.Sprintf("schema_version must be %d, got %d", intakemodels.CurrentIntentSlotCatalogSchemaVersion, catalog.SchemaVersion)
		return sharederrors.NewErrInvalidInput(slotCatalogFieldName, reason)
	}
	return nil
}

// checkSlotCatalogSlots makes sure there is at least one slot and every slot is correct.
func checkSlotCatalogSlots(catalog intakemodels.IntentSlotCatalog) error {
	if len(catalog.Slots) == 0 {
		return sharederrors.NewErrInvalidInput(slotCatalogFieldName, "has no slots")
	}
	seenIdentifiers := map[string]bool{}
	for index, slot := range catalog.Slots {
		rule := findSlotDefinitionProblem(slot, seenIdentifiers)
		if rule != "" {
			reason := fmt.Sprintf("slots[%d] (%s): %s", index, slot.ID, rule)
			return sharederrors.NewErrInvalidInput(slotCatalogFieldName, reason)
		}
		seenIdentifiers[slot.ID] = true
	}
	return nil
}

// The ask modes and named derive/specific functions a slot definition may name.
const (
	SlotAskAlways      = "always"
	SlotAskWhenUnclear = "when_unclear"
	SlotAskNever       = "never"
)

var knownSlotAskModes = []string{SlotAskAlways, SlotAskWhenUnclear, SlotAskNever}
var knownSlotDerives = []string{"", "from_config", "from_goal", "machine_zone", "default_irreversible", "framework_hosting", "packages_needed", "process_goal", "default_budget", "default_failure_notify"}
var knownSlotSpecifics = []string{"", slotSpecificSource, "recipient", slotSpecificSchedule}

// findSlotDefinitionProblem returns the first rule one slot breaks, or "" when the slot is fine.
func findSlotDefinitionProblem(slot intakemodels.IntentSlotDefinition, seenIdentifiers map[string]bool) string {
	if !slotIdentifierPattern.MatchString(slot.ID) {
		return fmt.Sprintf("id %q does not match %s", slot.ID, slotIdentifierPattern.String())
	}
	if seenIdentifiers[slot.ID] {
		return fmt.Sprintf("id %q is repeated", slot.ID)
	}
	if IsBlank(slot.Question) {
		return "question is blank"
	}
	if rule := slotFieldProblem(slot); rule != "" {
		return rule
	}
	if rule := slotOptionProblem(slot); rule != "" {
		return rule
	}
	if slot.Leverage < 0 {
		return "leverage must not be negative"
	}
	return ""
}

// slotFieldProblem checks the field, ask, derive and specificity values of one slot.
func slotFieldProblem(slot intakemodels.IntentSlotDefinition) string {
	if !isIntentFieldKnown(slot.IntentField) {
		return fmt.Sprintf("unknown intent field %q", slot.IntentField)
	}
	if slot.Ask != "" && !shared.IsOneOf(slot.Ask, knownSlotAskModes) {
		return fmt.Sprintf("ask %q must be one of always, when_unclear, never", slot.Ask)
	}
	if !shared.IsOneOf(slot.Derive, knownSlotDerives) {
		return fmt.Sprintf("unknown derive %q", slot.Derive)
	}
	if !shared.IsOneOf(slot.Specific, knownSlotSpecifics) {
		return fmt.Sprintf("unknown specific %q", slot.Specific)
	}
	return ""
}

// slotOptionProblem checks that a default value is one of the slot's options.
func slotOptionProblem(slot intakemodels.IntentSlotDefinition) string {
	if len(slot.Options) > 0 && slot.Default != "" && !shared.IsOneOf(slot.Default, slot.Options) {
		return fmt.Sprintf("default %q is not one of the options", slot.Default)
	}
	return ""
}

// checkSlotCatalogVagueTerms makes sure no vague term is blank.
func checkSlotCatalogVagueTerms(catalog intakemodels.IntentSlotCatalog) error {
	for index, term := range catalog.VagueTerms {
		if IsBlank(term) {
			return sharederrors.NewErrInvalidInput(slotCatalogFieldName, fmt.Sprintf("vague_terms[%d] is blank", index))
		}
	}
	return nil
}

// SlotTakesOtherValue reports whether one of the slot's options is "other": the person may then type a value of
// their own instead of picking a listed option.
func SlotTakesOtherValue(slot intakemodels.RecipeSlot) bool {
	for _, option := range slot.Options {
		if strings.EqualFold(strings.TrimSpace(option), SlotOptionOther) {
			return true
		}
	}
	return false
}
