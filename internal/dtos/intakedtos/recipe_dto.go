package intakedtos

// RecipeSummaryDTO is one row of `forge recipes list`.
type RecipeSummaryDTO struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords"`
}

// RecipeListDTO is what `forge recipes list` shows.
type RecipeListDTO struct {
	Recipes []RecipeSummaryDTO `json:"recipes"` // [] when the library is empty
}

// RecipeSlotDTO is one question of a recipe.
type RecipeSlotDTO struct {
	ID          string   `json:"id"`
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Default     string   `json:"default"`
	Leverage    int      `json:"leverage"`
	Required    bool     `json:"required"`
	IntentField string   `json:"intent_field"`
}

// RecipeDetailDTO is what `forge recipes show` shows.
type RecipeDetailDTO struct {
	ID          string          `json:"id"`
	Version     string          `json:"version"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Keywords    []string        `json:"keywords"`
	Slots       []RecipeSlotDTO `json:"slots"`
	Checklist   []string        `json:"checklist"`
	KnownLimits []string        `json:"known_limits"`
	Body        string          `json:"body"`
	ContentHash string          `json:"content_hash"`
}
