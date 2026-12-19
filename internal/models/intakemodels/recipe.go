package intakemodels

// CurrentRecipeSchemaVersion is the version of the RECIPE.md front matter format.
const CurrentRecipeSchemaVersion = 1

// RecipeSummary is what is known about a recipe before it is loaded (progressive disclosure).
type RecipeSummary struct {
	ID          string   `json:"id" yaml:"id"`
	Version     string   `json:"version" yaml:"version"`
	Title       string   `json:"title" yaml:"title"`
	Description string   `json:"description" yaml:"description"`
	Keywords    []string `json:"keywords" yaml:"keywords"`
	Trigger     []string `json:"trigger,omitempty" yaml:"trigger,omitempty"`
	Source      []string `json:"source,omitempty" yaml:"source,omitempty"`
	Output      []string `json:"output,omitempty" yaml:"output,omitempty"`
	Processing  []string `json:"processing,omitempty" yaml:"processing,omitempty"`
	Framework   string   `json:"framework,omitempty" yaml:"framework,omitempty"`
}

// Recipe is one versioned domain package: front matter plus the Markdown body.
type Recipe struct {
	SchemaVersion int          `json:"schema_version" yaml:"schema_version"`
	ID            string       `json:"id" yaml:"id"`           // "social/x-posting" = its directory
	Version       string       `json:"version" yaml:"version"` // "v1.0.0"
	Title         string       `json:"title" yaml:"title"`
	Description   string       `json:"description" yaml:"description"`
	Keywords      []string     `json:"keywords" yaml:"keywords"`
	Trigger       []string     `json:"trigger,omitempty" yaml:"trigger,omitempty"`
	Source        []string     `json:"source,omitempty" yaml:"source,omitempty"`
	Output        []string     `json:"output,omitempty" yaml:"output,omitempty"`
	Processing    []string     `json:"processing,omitempty" yaml:"processing,omitempty"`
	Framework     string       `json:"framework,omitempty" yaml:"framework,omitempty"`
	Slots         []RecipeSlot `json:"slots" yaml:"slots"`
	Checklist     []string     `json:"checklist" yaml:"checklist"`
	KnownLimits   []string     `json:"known_limits" yaml:"known_limits"`
	Body          string       `json:"body" yaml:"-"`         // Markdown after the front matter
	ContentHash   string       `json:"content_hash" yaml:"-"` // 64 lowercase hex sha256 of the RECIPE.md bytes, no prefix
}

// RecipeSlot is one domain question a recipe adds to intake.
type RecipeSlot struct {
	ID          string   `json:"id" yaml:"id"`
	Question    string   `json:"question" yaml:"question"`
	Options     []string `json:"options" yaml:"options"`
	Default     string   `json:"default" yaml:"default"`
	Leverage    int      `json:"leverage" yaml:"leverage"` // higher asked first; 0-89 in recipes
	Required    bool     `json:"required" yaml:"required"`
	IntentField string   `json:"intent_field" yaml:"intent_field"` // "" = kept as an assumption only
	Ask         string   `json:"-" yaml:"-"`                       // always | when_unclear | never (base slots only)
	Derive      string   `json:"-" yaml:"-"`                       // named Go derive function (base slots only)
	Specific    string   `json:"-" yaml:"-"`                       // named specificity check (base slots only)
}
