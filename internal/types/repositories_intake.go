package types

import (
	"harness_cli/internal/models/intakemodels"
)

// SavedAnswersRepository saves and loads answers.json (pretty JSON, atomic WriteFile).
type SavedAnswersRepository interface {
	SaveSavedAnswers(answers *intakemodels.SavedAnswers) error
	// FindSavedAnswers returns the saved answers; a missing file is an error matching fs.ErrNotExist.
	FindSavedAnswers() (*intakemodels.SavedAnswers, error)
}

// RecipeRepository reads the recipe library. It only reads: recipes are build assets.
type RecipeRepository interface {
	// ListRecipeSummaries returns every recipe's front-matter summary, sorted by id.
	ListRecipeSummaries() ([]intakemodels.RecipeSummary, error)
	// FindRecipe returns one full recipe, or (nil, nil) when the file does not exist.
	FindRecipe(id string) (*intakemodels.Recipe, error)
}

// IntentRepository saves and loads intent.yaml.
type IntentRepository interface {
	SaveIntent(intent *intakemodels.IntentContract) error
	// FindIntent returns an fs.ErrNotExist error when there is no file, and an *IntentDecodeError when it is malformed.
	FindIntent() (*intakemodels.IntentContract, error)
	IntentExists() (bool, error)
	// KeepPreviousIntent copies intent.yaml unchanged to intent/previous/<contentHash>.yaml and returns its full location.
	KeepPreviousIntent(contentHash string) (string, error)
	// StorageLocation is the full location of intent.yaml (used in messages).
	StorageLocation() string
}

// RubricRepository creates a judge criterion's rubric file in the project folder.
type RubricRepository interface {
	// SaveDefaultRubric creates relativePath with a short default rubric when no file is there yet.
	SaveDefaultRubric(relativePath string, criterionText string) error
}
