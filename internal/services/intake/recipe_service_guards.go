package intake

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/validators"
)

// Limits and shapes the recipe rules use.
const (
	maxRecipeIDLength          = 64
	maxRecipeDescriptionLength = 1024
	maxRecipeSlotLeverage      = 89 // base slots use 90 and up, so they are asked first
	minRecipeSlotLeverage      = 0
)

var (
	recipeIDPattern          = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*/[a-z0-9]+(-[a-z0-9]+)*$`)
	recipeVersionPattern     = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
	recipeSlotIDPattern      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	recipeIntentFieldPattern = regexp.MustCompile(`^[a-z_]+(\.[a-z_]+)?$`)
)

// ---- shape checks on what the user gives (ErrInvalidInput, exit 2) ----

// guardRecipeIDShape checks the id a user gave: domain/name, lowercase, at most 64 characters.
func guardRecipeIDShape(recipeID string) error {
	if err := validators.RequireNotBlank("recipe id", recipeID); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("recipe id", recipeID, maxRecipeIDLength); err != nil {
		return err
	}
	if !recipeIDPattern.MatchString(recipeID) {
		return sharederrors.NewErrInvalidInput("recipe id", "must look like domain/name")
	}
	return nil
}

// guardRecipeVersionShape checks the version a user gave: vMAJOR.MINOR.PATCH.
func guardRecipeVersionShape(version string) error {
	if !recipeVersionPattern.MatchString(version) {
		return sharederrors.NewErrInvalidInput("recipe version", "must look like v1.0.0")
	}
	return nil
}

// ---- content rules of a recipe (ErrRecipeInvalid, exit 1) ----

// guardRecipeSummaryRules checks the fields a summary has: id, version, title, description, keywords.
func guardRecipeSummaryRules(summary intakemodels.RecipeSummary) error {
	path := recipePathForMessages(summary.ID)
	if !recipeIDPattern.MatchString(summary.ID) || len(summary.ID) > maxRecipeIDLength {
		return intakeerrors.NewErrRecipeInvalid(path, "id", "must look like domain/name")
	}
	if !recipeVersionPattern.MatchString(summary.Version) {
		return intakeerrors.NewErrRecipeInvalid(path, "version", "must look like v1.0.0")
	}
	if strings.TrimSpace(summary.Title) == "" {
		return intakeerrors.NewErrRecipeInvalid(path, "title", "is required")
	}
	if err := guardRecipeDescription(path, summary.Description); err != nil {
		return err
	}
	return guardRecipeKeywords(path, summary.Keywords)
}

// guardRecipeDescription checks the description is not blank, not too long and free of angle brackets.
func guardRecipeDescription(path string, description string) error {
	if strings.TrimSpace(description) == "" {
		return intakeerrors.NewErrRecipeInvalid(path, "description", "is required")
	}
	if utf8.RuneCountInString(description) > maxRecipeDescriptionLength {
		return intakeerrors.NewErrRecipeInvalid(path, "description", fmt.Sprintf("must be at most %d characters", maxRecipeDescriptionLength))
	}
	if strings.ContainsAny(description, "<>") {
		return intakeerrors.NewErrRecipeInvalid(path, "description", "must not contain < or >")
	}
	return nil
}

// guardRecipeKeywords checks there is one keyword or more, each already normalized, none repeated.
func guardRecipeKeywords(path string, keywords []string) error {
	if len(keywords) == 0 {
		return intakeerrors.NewErrRecipeInvalid(path, "keywords", "need at least one entry")
	}
	seenKeywords := map[string]bool{}
	for _, keyword := range keywords {
		if normalizeKeyword(keyword) != keyword || keyword == "" {
			return intakeerrors.NewErrRecipeInvalid(path, "keywords", fmt.Sprintf("%q must be lowercase words separated by single spaces", keyword))
		}
		if seenKeywords[keyword] {
			return intakeerrors.NewErrRecipeInvalid(path, "keywords", fmt.Sprintf("%q is repeated", keyword))
		}
		seenKeywords[keyword] = true
	}
	return nil
}

// guardRecipeIDsAreUnique makes sure no two summaries share an id.
func guardRecipeIDsAreUnique(summaries []intakemodels.RecipeSummary) error {
	seenIDs := map[string]bool{}
	for _, summary := range summaries {
		if seenIDs[summary.ID] {
			return intakeerrors.NewErrRecipeInvalid(recipePathForMessages(summary.ID), "id", "is used by two recipes")
		}
		seenIDs[summary.ID] = true
	}
	return nil
}

// guardRecipeContentRules runs the whole rule table of a recipe: summary fields, slots, lists and body.
func guardRecipeContentRules(recipe *intakemodels.Recipe) error {
	path := recipePathForMessages(recipe.ID)
	if recipe.SchemaVersion != intakemodels.CurrentRecipeSchemaVersion {
		return intakeerrors.NewErrRecipeInvalid(path, "schema_version", "must be 1")
	}
	summary := intakemodels.RecipeSummary{ID: recipe.ID, Version: recipe.Version, Title: recipe.Title, Description: recipe.Description, Keywords: recipe.Keywords}
	if err := guardRecipeSummaryRules(summary); err != nil {
		return err
	}
	if err := guardRecipeSlots(path, recipe.Slots); err != nil {
		return err
	}
	if err := guardRecipeTextList(path, "checklist", recipe.Checklist); err != nil {
		return err
	}
	if err := guardRecipeTextList(path, "known_limits", recipe.KnownLimits); err != nil {
		return err
	}
	if strings.TrimSpace(recipe.Body) == "" {
		return intakeerrors.NewErrRecipeInvalid(path, "body", "is required")
	}
	return nil
}

// guardRecipeSlots checks every slot, and that slot ids are not repeated.
func guardRecipeSlots(path string, slots []intakemodels.RecipeSlot) error {
	seenSlotIDs := map[string]bool{}
	for slotIndex, slot := range slots {
		if err := guardRecipeSlot(path, slotIndex, slot); err != nil {
			return err
		}
		if seenSlotIDs[slot.ID] {
			return intakeerrors.NewErrRecipeInvalid(path, slotField(slotIndex, "id"), fmt.Sprintf("%q is repeated", slot.ID))
		}
		seenSlotIDs[slot.ID] = true
	}
	return nil
}

// guardRecipeSlot checks the id, question, default, leverage and intent field of one slot.
func guardRecipeSlot(path string, slotIndex int, slot intakemodels.RecipeSlot) error {
	if !recipeSlotIDPattern.MatchString(slot.ID) {
		return intakeerrors.NewErrRecipeInvalid(path, slotField(slotIndex, "id"), "must be lowercase letters, digits and _")
	}
	if strings.TrimSpace(slot.Question) == "" {
		return intakeerrors.NewErrRecipeInvalid(path, slotField(slotIndex, "question"), "is required")
	}
	if !slotDefaultIsAllowed(slot) {
		return intakeerrors.NewErrRecipeInvalid(path, slotField(slotIndex, "default"), "must be one of the options")
	}
	if slot.Leverage < minRecipeSlotLeverage || slot.Leverage > maxRecipeSlotLeverage {
		return intakeerrors.NewErrRecipeInvalid(path, slotField(slotIndex, "leverage"), "must be between 0 and 89")
	}
	if slot.IntentField != "" && !recipeIntentFieldPattern.MatchString(slot.IntentField) {
		return intakeerrors.NewErrRecipeInvalid(path, slotField(slotIndex, "intent_field"), "must be empty or a dotted lowercase name")
	}
	return nil
}

// slotDefaultIsAllowed is true for an empty default, any default without options, or a default that is one of the options.
func slotDefaultIsAllowed(slot intakemodels.RecipeSlot) bool {
	if slot.Default == "" || len(slot.Options) == 0 {
		return true
	}
	for _, option := range slot.Options {
		if option == slot.Default {
			return true
		}
	}
	return false
}

// slotField names a slot field the way messages show it, for example "slots[0].default".
func slotField(slotIndex int, fieldName string) string {
	return fmt.Sprintf("slots[%d].%s", slotIndex, fieldName)
}

// guardRecipeTextList checks a list has one entry or more and no blank entry.
func guardRecipeTextList(path string, fieldName string, entries []string) error {
	if len(entries) == 0 {
		return intakeerrors.NewErrRecipeInvalid(path, fieldName, "need at least one entry")
	}
	for _, entry := range entries {
		if strings.TrimSpace(entry) == "" {
			return intakeerrors.NewErrRecipeInvalid(path, fieldName, "has a blank entry")
		}
	}
	return nil
}

// recipePathForMessages is how a recipe is named in error messages: "<id>/RECIPE.md".
func recipePathForMessages(recipeID string) string {
	return recipeID + "/RECIPE.md"
}

// ---- rules for pinning (forge.lock) ----

// guardEmbeddedVersion makes sure the asked version is the one this build holds.
func guardEmbeddedVersion(recipe *intakemodels.Recipe, version string) error {
	if recipe.Version != version {
		return intakeerrors.NewErrRecipeVersionNotFound(recipe.ID, version, recipe.Version)
	}
	return nil
}

// guardLockSchemaVersion makes sure forge.lock has the schema version this build understands.
func guardLockSchemaVersion(lock *sharedmodels.ForgeLock) error {
	if lock.SchemaVersion != sharedmodels.CurrentForgeLockSchemaVersion {
		return intakeerrors.NewErrLockInvalid(fmt.Sprintf("schema_version must be %d", sharedmodels.CurrentForgeLockSchemaVersion))
	}
	return nil
}

// guardLockRecipesAreUnique makes sure forge.lock pins each recipe id once.
func guardLockRecipesAreUnique(lock *sharedmodels.ForgeLock) error {
	seenIDs := map[string]bool{}
	for _, item := range lock.Recipes {
		if seenIDs[item.ID] {
			return intakeerrors.NewErrLockInvalid(fmt.Sprintf("recipe %q is pinned twice", item.ID))
		}
		seenIDs[item.ID] = true
	}
	return nil
}

// guardPinDoesNotConflict refuses to change a pin: the same id at another version or hash is a conflict.
func guardPinDoesNotConflict(pinnedItem sharedmodels.LockedItem, recipe *intakemodels.Recipe) error {
	if pinnedItem.Version == recipe.Version && pinnedItem.Hash == recipe.ContentHash {
		return nil
	}
	return intakeerrors.NewErrRecipeLockConflict(recipe.ID, pinnedItem.Version, pinnedItem.Hash, recipe.Version)
}
