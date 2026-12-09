package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// slotCatalogFieldName is the Field every catalog error carries.
const slotCatalogFieldName = "intent_slots.yaml"

// slotIdentifierPattern is the shape a slot id must have.
var slotIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// LoadIntentSlotCatalog decodes and checks an intent_slots.yaml document.
func LoadIntentSlotCatalog(document []byte) (models.IntentSlotCatalog, error) {
	// 1. Decode the document; unknown keys and data after the object are errors.
	catalog, err := decodeSlotCatalog(document)
	if err != nil {
		return models.IntentSlotCatalog{}, err
	}
	// 2. Check the version, the slots and the vague terms.
	if err := checkSlotCatalogVersion(catalog); err != nil {
		return models.IntentSlotCatalog{}, err
	}
	if err := checkSlotCatalogSlots(catalog); err != nil {
		return models.IntentSlotCatalog{}, err
	}
	if err := checkSlotCatalogVagueTerms(catalog); err != nil {
		return models.IntentSlotCatalog{}, err
	}
	return catalog, nil
}

// decodeSlotCatalog reads one JSON object into a catalog and rejects anything else.
func decodeSlotCatalog(document []byte) (models.IntentSlotCatalog, error) {
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.DisallowUnknownFields()
	var catalog models.IntentSlotCatalog
	if err := decoder.Decode(&catalog); err != nil {
		return models.IntentSlotCatalog{}, apperrors.NewErrInvalidInput(slotCatalogFieldName, "is not a valid slot catalog: "+err.Error())
	}
	var extraData json.RawMessage
	if err := decoder.Decode(&extraData); err != io.EOF {
		return models.IntentSlotCatalog{}, apperrors.NewErrInvalidInput(slotCatalogFieldName, "is not a valid slot catalog: data after the JSON object")
	}
	return catalog, nil
}

// checkSlotCatalogVersion makes sure this Forge reads the catalog's version.
func checkSlotCatalogVersion(catalog models.IntentSlotCatalog) error {
	if catalog.SchemaVersion != models.CurrentIntentSlotCatalogSchemaVersion {
		reason := fmt.Sprintf("schema_version must be %d, got %d", models.CurrentIntentSlotCatalogSchemaVersion, catalog.SchemaVersion)
		return apperrors.NewErrInvalidInput(slotCatalogFieldName, reason)
	}
	return nil
}

// checkSlotCatalogSlots makes sure there is at least one slot and every slot is correct.
func checkSlotCatalogSlots(catalog models.IntentSlotCatalog) error {
	if len(catalog.Slots) == 0 {
		return apperrors.NewErrInvalidInput(slotCatalogFieldName, "has no slots")
	}
	seenIdentifiers := map[string]bool{}
	for index, slot := range catalog.Slots {
		rule := findSlotDefinitionProblem(slot, seenIdentifiers)
		if rule != "" {
			reason := fmt.Sprintf("slots[%d] (%s): %s", index, slot.ID, rule)
			return apperrors.NewErrInvalidInput(slotCatalogFieldName, reason)
		}
		seenIdentifiers[slot.ID] = true
	}
	return nil
}

// findSlotDefinitionProblem returns the first rule one slot breaks, or "" when the slot is fine.
func findSlotDefinitionProblem(slot models.IntentSlotDefinition, seenIdentifiers map[string]bool) string {
	if !slotIdentifierPattern.MatchString(slot.ID) {
		return fmt.Sprintf("id %q does not match %s", slot.ID, slotIdentifierPattern.String())
	}
	if seenIdentifiers[slot.ID] {
		return fmt.Sprintf("id %q is repeated", slot.ID)
	}
	if isBlank(slot.Question) {
		return "question is blank"
	}
	if !isIntentFieldKnown(slot.IntentField) {
		return fmt.Sprintf("unknown intent field %q", slot.IntentField)
	}
	if len(slot.Options) > 0 && slot.Default != "" && !isOneOf(slot.Default, slot.Options) {
		return fmt.Sprintf("default %q is not one of the options", slot.Default)
	}
	if slot.Leverage < 0 {
		return "leverage must not be negative"
	}
	return ""
}

// checkSlotCatalogVagueTerms makes sure no vague term is blank.
func checkSlotCatalogVagueTerms(catalog models.IntentSlotCatalog) error {
	for index, term := range catalog.VagueTerms {
		if isBlank(term) {
			return apperrors.NewErrInvalidInput(slotCatalogFieldName, fmt.Sprintf("vague_terms[%d] is blank", index))
		}
	}
	return nil
}
