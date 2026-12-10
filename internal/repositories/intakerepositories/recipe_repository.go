package intakerepositories

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"sort"
	"strings"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/sharedrepositories"
)

// RecipeFileName is the name of the one file that makes a folder a recipe.
const RecipeFileName = "RECIPE.md"

// frontMatterLine opens and closes the front matter block of a RECIPE.md.
const frontMatterLine = "---"

// recipePathSegmentCount is how many folders a recipe sits in below the library: <domain>/<name>.
const recipePathSegmentCount = 2

// RecipeRepository reads the recipe library. It only reads: recipes are build assets.
type RecipeRepository interface {
	// ListRecipeSummaries returns every recipe's front-matter summary, sorted by id.
	ListRecipeSummaries() ([]intakemodels.RecipeSummary, error)
	// FindRecipe returns one full recipe, or (nil, nil) when the file does not exist.
	FindRecipe(id string) (*intakemodels.Recipe, error)
}

// RecipeDecodeError says one RECIPE.md is not a valid recipe file. Path names the file; Err is the reason.
type RecipeDecodeError struct {
	Path string
	Err  error
}

// Error names the file and gives the reason.
func (decodeError *RecipeDecodeError) Error() string {
	return decodeError.Path + ": " + decodeError.Err.Error()
}

// Unwrap returns the reason.
func (decodeError *RecipeDecodeError) Unwrap() error {
	return decodeError.Err
}

type recipeRepository struct {
	recipeFiles      fs.FS
	libraryDirectory string
}

// NewRecipeRepository creates a RecipeRepository that reads recipes from libraryDirectory inside recipeFiles.
func NewRecipeRepository(recipeFiles fs.FS, libraryDirectory string) RecipeRepository {
	return &recipeRepository{recipeFiles: recipeFiles, libraryDirectory: libraryDirectory}
}

// ListRecipeSummaries walks the library, decodes the front matter of every RECIPE.md and sorts by id.
func (repository *recipeRepository) ListRecipeSummaries() ([]intakemodels.RecipeSummary, error) {
	recipePaths, err := repository.findRecipePaths()
	if err != nil {
		return nil, err
	}

	summaries := []intakemodels.RecipeSummary{}
	for _, recipePath := range recipePaths {
		recipe, err := repository.readRecipeFile(recipePath)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, intakemodels.RecipeSummary{
			ID:          recipe.ID,
			Version:     recipe.Version,
			Title:       recipe.Title,
			Description: recipe.Description,
			Keywords:    recipe.Keywords,
		})
	}

	sort.Slice(summaries, func(first int, second int) bool { return summaries[first].ID < summaries[second].ID })
	return summaries, nil
}

// FindRecipe reads <library>/<id>/RECIPE.md. A missing file is (nil, nil).
func (repository *recipeRepository) FindRecipe(id string) (*intakemodels.Recipe, error) {
	recipePath := repository.libraryDirectory + "/" + id + "/" + RecipeFileName

	recipe, err := repository.readRecipeFile(recipePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return recipe, nil
}

// findRecipePaths walks the library and returns the path of every file named RECIPE.md, sorted.
func (repository *recipeRepository) findRecipePaths() ([]string, error) {
	recipePaths := []string{}
	walkError := fs.WalkDir(repository.recipeFiles, repository.libraryDirectory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && entry.Name() == RecipeFileName {
			recipePaths = append(recipePaths, path)
		}
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	return recipePaths, nil
}

// readRecipeFile reads one file and decodes it. Read errors come back raw; a bad file is a RecipeDecodeError.
func (repository *recipeRepository) readRecipeFile(recipePath string) (*intakemodels.Recipe, error) {
	fileBytes, err := fs.ReadFile(repository.recipeFiles, recipePath)
	if err != nil {
		return nil, err
	}

	recipe, err := decodeRecipeFile(fileBytes, repository.expectedRecipeID(recipePath))
	if err != nil {
		return nil, &RecipeDecodeError{Path: recipePath, Err: err}
	}
	return recipe, nil
}

// expectedRecipeID turns "recipes/social/x-posting/RECIPE.md" into "social/x-posting".
// A path with the wrong depth gives "" so decoding can report it.
func (repository *recipeRepository) expectedRecipeID(recipePath string) string {
	folderPath := strings.TrimPrefix(recipePath, repository.libraryDirectory+"/")
	folderPath = strings.TrimSuffix(folderPath, "/"+RecipeFileName)
	if len(strings.Split(folderPath, "/")) != recipePathSegmentCount {
		return ""
	}
	return folderPath
}

// decodeRecipeFile splits the file, decodes the front matter, checks the id and fills body and hash.
func decodeRecipeFile(fileBytes []byte, expectedID string) (*intakemodels.Recipe, error) {
	if expectedID == "" {
		return nil, errors.New("a recipe must sit in a <domain>/<name> folder")
	}

	frontMatter, body, err := SplitFrontMatter(string(fileBytes))
	if err != nil {
		return nil, err
	}

	var recipe intakemodels.Recipe
	if err := sharedrepositories.DecodeYAMLStrict([]byte(frontMatter), &recipe); err != nil {
		return nil, err
	}
	if recipe.ID != expectedID {
		return nil, errors.New("front matter id " + recipe.ID + " differs from its folder " + expectedID)
	}

	recipe.Body = body
	recipe.ContentHash = hashRecipeBytes(fileBytes)
	return &recipe, nil
}

// SplitFrontMatter returns the text between the first "---" line and the next "---" line, and the text after.
// The first line must be exactly "---" and the closing line must end with a line break. "\r\n" is accepted.
func SplitFrontMatter(text string) (string, string, error) {
	lines := strings.Split(text, "\n")
	if strings.TrimSuffix(lines[0], "\r") != frontMatterLine {
		return "", "", errors.New("front matter must start with a --- line")
	}

	for lineIndex := 1; lineIndex < len(lines)-1; lineIndex++ {
		if strings.TrimSuffix(lines[lineIndex], "\r") != frontMatterLine {
			continue
		}
		frontMatter := cleanLineEnds(lines[1:lineIndex])
		body := strings.Join(lines[lineIndex+1:], "\n")
		return frontMatter, body, nil
	}
	if strings.TrimSuffix(lines[len(lines)-1], "\r") == frontMatterLine {
		return "", "", errors.New("the closing --- line must be followed by a line break and a body")
	}
	return "", "", errors.New("front matter has no closing --- line")
}

// cleanLineEnds joins lines with "\n" after removing a trailing "\r" from each.
func cleanLineEnds(lines []string) string {
	cleanLines := make([]string, 0, len(lines))
	for _, line := range lines {
		cleanLines = append(cleanLines, strings.TrimSuffix(line, "\r"))
	}
	return strings.Join(cleanLines, "\n")
}

// hashRecipeBytes returns the sha256 of the exact file bytes as 64 lowercase hex characters, no prefix.
func hashRecipeBytes(fileBytes []byte) string {
	sum := sha256.Sum256(fileBytes)
	return hex.EncodeToString(sum[:])
}
