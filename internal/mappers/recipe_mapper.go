package mappers

import (
	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// ToRecipeListDTO turns recipe summaries into the list the user sees. It is never nil, so JSON shows [].
func ToRecipeListDTO(summaries []models.RecipeSummary) dtos.RecipeListDTO {
	rows := []dtos.RecipeSummaryDTO{}
	for _, summary := range summaries {
		rows = append(rows, dtos.RecipeSummaryDTO{
			ID:          summary.ID,
			Version:     summary.Version,
			Title:       summary.Title,
			Description: summary.Description,
			Keywords:    copyRecipeTextList(summary.Keywords),
		})
	}
	return dtos.RecipeListDTO{Recipes: rows}
}

// ToRecipeDetailDTO turns a full recipe into what `forge recipes show` prints. Lists are copied and never nil.
func ToRecipeDetailDTO(recipe *models.Recipe) dtos.RecipeDetailDTO {
	slots := []dtos.RecipeSlotDTO{}
	for _, slot := range recipe.Slots {
		slots = append(slots, dtos.RecipeSlotDTO{
			ID:          slot.ID,
			Question:    slot.Question,
			Options:     copyRecipeTextList(slot.Options),
			Default:     slot.Default,
			Leverage:    slot.Leverage,
			Required:    slot.Required,
			IntentField: slot.IntentField,
		})
	}
	return dtos.RecipeDetailDTO{
		ID:          recipe.ID,
		Version:     recipe.Version,
		Title:       recipe.Title,
		Description: recipe.Description,
		Keywords:    copyRecipeTextList(recipe.Keywords),
		Slots:       slots,
		Checklist:   copyRecipeTextList(recipe.Checklist),
		KnownLimits: copyRecipeTextList(recipe.KnownLimits),
		Body:        recipe.Body,
		ContentHash: recipe.ContentHash,
	}
}

// copyRecipeTextList returns a copy of the list; nil becomes an empty list.
func copyRecipeTextList(entries []string) []string {
	copiedEntries := make([]string, len(entries))
	copy(copiedEntries, entries)
	return copiedEntries
}
