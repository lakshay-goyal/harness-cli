package assets

import "embed"

// RecipeLibraryDirectory is the folder inside RecipeFiles that holds <domain>/<name>/RECIPE.md files.
const RecipeLibraryDirectory = "recipes"

// RecipeFiles holds the recipe library. A recipe is added by adding a folder; there is no list to update.
//
//go:embed recipes
var RecipeFiles embed.FS
