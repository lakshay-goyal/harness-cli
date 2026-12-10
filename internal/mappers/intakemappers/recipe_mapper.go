package intakemappers

import (
	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/models/intakemodels"
)

// ToRecipeListDTO turns recipe summaries into the list the user sees. It is never nil, so JSON shows [].
func ToRecipeListDTO(summaries []intakemodels.RecipeSummary) intakedtos.RecipeListDTO {
	rows := []intakedtos.RecipeSummaryDTO{}
	for _, summary := range summaries {
		rows = append(rows, intakedtos.RecipeSummaryDTO{
			ID:          summary.ID,
			Version:     summary.Version,
			Title:       summary.Title,
			Description: summary.Description,
			Keywords:    copyRecipeTextList(summary.Keywords),
		})
	}
	return intakedtos.RecipeListDTO{Recipes: rows}
}

// ToRecipeDetailDTO turns a full recipe into what `forge recipes show` prints. Lists are copied and never nil.
func ToRecipeDetailDTO(recipe *intakemodels.Recipe) intakedtos.RecipeDetailDTO {
	slots := []intakedtos.RecipeSlotDTO{}
	for _, slot := range recipe.Slots {
		slots = append(slots, intakedtos.RecipeSlotDTO{
			ID:          slot.ID,
			Question:    slot.Question,
			Options:     copyRecipeTextList(slot.Options),
			Default:     slot.Default,
			Leverage:    slot.Leverage,
			Required:    slot.Required,
			IntentField: slot.IntentField,
		})
	}
	return intakedtos.RecipeDetailDTO{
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
