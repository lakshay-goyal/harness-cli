package intake

import (
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/types"
	"harness_cli/internal/validators"
)

// recipeFrontMatterField is the field name used when a recipe file cannot be split or decoded.
const recipeFrontMatterField = "front matter"

// filePathWordTrim are the quote marks and punctuation around a goal word that is checked for being a file path.
const filePathWordTrim = "\"'`“”‘’()[]{}<>,.;:!?"

// fileNamePattern is a file name with a known file extension, such as report.md, data.csv or notes.txt.
var fileNamePattern = regexp.MustCompile(`(?i)^[\p{L}\p{N}_.-]+\.(md|markdown|txt|csv|tsv|json|jsonl|yaml|yml|xml|html|htm|pdf|doc|docx|xls|xlsx|log|png|jpg|jpeg)$`)

// localPathPattern is the start of a local file path: /, ./, ../, ~/ or a drive letter.
var localPathPattern = regexp.MustCompile(`^(/|\./|\.\./|~/|[A-Za-z]:[\\/])`)

type recipeService struct {
	recipeRepository types.RecipeRepository
	lockRepository   types.LockRepository
	logger           *slog.Logger
}

// NewRecipeService is the factory for RecipeService. Every dependency is passed in.
func NewRecipeService(
	recipeRepository types.RecipeRepository,
	lockRepository types.LockRepository,
	logger *slog.Logger,
) types.RecipeService {
	return &recipeService{recipeRepository: recipeRepository, lockRepository: lockRepository, logger: logger}
}

// ListRecipes returns the summaries of every recipe. Only the summary fields are checked here.
func (service *recipeService) ListRecipes() ([]intakemodels.RecipeSummary, error) {
	// 1. Read every recipe's front matter from the library.
	summaries, err := service.recipeRepository.ListRecipeSummaries()
	if err != nil {
		return nil, service.wrapRecipeRepositoryError(err)
	}

	// 2. Check each summary and that no id is used twice.
	for _, summary := range summaries {
		if err := guardRecipeSummaryRules(summary); err != nil {
			return nil, service.logAndReturn(err)
		}
	}
	if err := guardRecipeIDsAreUnique(summaries); err != nil {
		return nil, service.logAndReturn(err)
	}

	return summaries, nil
}

// GetRecipe loads one recipe and checks every content rule on it.
func (service *recipeService) GetRecipe(id string) (*intakemodels.Recipe, error) {
	// 1. Check the id's shape before touching the library.
	if err := guardRecipeIDShape(id); err != nil {
		return nil, err
	}

	// 2. Load the recipe.
	recipe, err := service.recipeRepository.FindRecipe(id)
	if err != nil {
		return nil, service.wrapRecipeRepositoryError(err)
	}
	if recipe == nil {
		return nil, intakeerrors.NewErrRecipeNotFound(id)
	}

	// 3. Check the recipe against every content rule.
	if err := guardRecipeContentRules(recipe); err != nil {
		return nil, service.logAndReturn(err)
	}
	return recipe, nil
}

// MatchRecipe finds the one recipe whose keywords fit the goal best. It never calls a model.
func (service *recipeService) MatchRecipe(goal string) (*intakemodels.RecipeSummary, error) {
	// 1. Check the goal is not blank.
	if err := validators.RequireNotBlank("goal", goal); err != nil {
		return nil, err
	}

	// 2. Load the summaries (progressive disclosure: no bodies).
	summaries, err := service.ListRecipes()
	if err != nil {
		return nil, err
	}

	// 3. Score every recipe against the words of the goal; a file path or file name such as /data/report.md names
	// where the result goes, not what kind of workflow it is, and "no email" is no wish for an email workflow.
	goalWords := SplitIntoWords(WithoutFilePaths(WithoutRefusedThings(goal)))
	scores := []int{}
	for _, summary := range summaries {
		scores = append(scores, scoreRecipe(summary, goalWords))
	}

	// 4. Pick the single best one; a tie or no score means no match.
	bestIndex, hasSingleBest := pickBestRecipe(scores)
	if bestIndex < 0 {
		service.logger.Info("no recipe matched", "goal_words", len(goalWords))
		return nil, nil
	}
	if !hasSingleBest {
		service.logger.Info("recipe match ambiguous", "goal_words", len(goalWords), "best_score", scores[bestIndex])
		return nil, nil
	}

	// 5. Log the id and the outcome, never the goal text.
	bestSummary := summaries[bestIndex]
	service.logger.Info("recipe matched", "recipe_id", bestSummary.ID, "goal_words", len(goalWords))
	return &bestSummary, nil
}

// GuardRecipeCanBePinned runs the checks of PinRecipe and writes nothing.
func (service *recipeService) GuardRecipeCanBePinned(id string, version string) error {
	_, _, err := service.loadRecipeAndLock(id, version)
	return err
}

// PinRecipe records the embedded recipe's version and hash in forge.lock.
func (service *recipeService) PinRecipe(id string, version string) error {
	// 1. Load the recipe and forge.lock; a wrong version or a different pin stops here.
	recipe, lock, err := service.loadRecipeAndLock(id, version)
	if err != nil {
		return err
	}

	// 2. An equal pin needs no write.
	if findPinnedRecipe(lock, recipe.ID) != nil {
		service.logger.Info("recipe already pinned", "recipe_id", recipe.ID, "version", recipe.Version)
		return nil
	}

	// 3. Add the pin, keep the list sorted by id and save.
	lock.Recipes = append(lock.Recipes, sharedmodels.LockedItem{ID: recipe.ID, Version: recipe.Version, Hash: recipe.ContentHash})
	sort.Slice(lock.Recipes, func(first int, second int) bool { return lock.Recipes[first].ID < lock.Recipes[second].ID })
	if err := service.lockRepository.SaveLock(lock); err != nil {
		service.logger.Error("saving forge.lock failed", "recipe_id", recipe.ID, "error", err)
		return intakeerrors.NewErrSavingLock(err)
	}

	service.logger.Info("recipe pinned", "recipe_id", recipe.ID, "version", recipe.Version)
	return nil
}

// ---- plumbing, in the order the features call it ----

// loadRecipeAndLock loads the recipe in the asked version and forge.lock. A lock that pins the recipe differently is a
// conflict.
func (service *recipeService) loadRecipeAndLock(id string, version string) (*intakemodels.Recipe, *sharedmodels.ForgeLock, error) {
	if err := guardRecipeIDShape(id); err != nil {
		return nil, nil, err
	}
	if err := guardRecipeVersionShape(version); err != nil {
		return nil, nil, err
	}
	recipe, err := service.GetRecipe(id)
	if err != nil {
		return nil, nil, err
	}
	if err := guardEmbeddedVersion(recipe, version); err != nil {
		return nil, nil, err
	}
	lock, err := service.loadLockOrStartNew()
	if err != nil {
		return nil, nil, err
	}
	pinnedItem := findPinnedRecipe(lock, recipe.ID)
	if pinnedItem == nil {
		return recipe, lock, nil
	}
	if err := guardPinDoesNotConflict(*pinnedItem, recipe); err != nil {
		service.logger.Error("forge.lock pins the recipe differently", "recipe_id", recipe.ID, "pinned_version", pinnedItem.Version)
		return nil, nil, err
	}
	return recipe, lock, nil
}

// wrapRecipeRepositoryError turns a bad recipe file into ErrRecipeInvalid and any other failure into ErrLoadingRecipes.
func (service *recipeService) wrapRecipeRepositoryError(err error) error {
	var decodeError *intakerepositories.RecipeDecodeError
	if errors.As(err, &decodeError) {
		return service.logAndReturn(intakeerrors.NewErrRecipeInvalid(pathInsideLibrary(decodeError.Path), recipeFrontMatterField, decodeError.Err.Error()))
	}
	return service.logAndReturn(intakeerrors.NewErrLoadingRecipes(err))
}

// pathInsideLibrary drops the library folder from a file path, so every recipe error names "<id>/RECIPE.md".
func pathInsideLibrary(filePath string) string {
	slashIndex := strings.Index(filePath, "/")
	if slashIndex < 0 {
		return filePath
	}
	return filePath[slashIndex+1:]
}

// logAndReturn logs the error at error level and returns it unchanged.
func (service *recipeService) logAndReturn(err error) error {
	service.logger.Error("recipe library problem", "error", err)
	return err
}

// loadLockOrStartNew reads forge.lock when it exists, or returns an empty lock of the current schema.
func (service *recipeService) loadLockOrStartNew() (*sharedmodels.ForgeLock, error) {
	exists, err := service.lockRepository.LockExists()
	if err != nil {
		return nil, service.logAndReturn(intakeerrors.NewErrLoadingLock(err))
	}
	if !exists {
		return &sharedmodels.ForgeLock{SchemaVersion: sharedmodels.CurrentForgeLockSchemaVersion}, nil
	}

	lock, err := service.lockRepository.FindLock()
	if err != nil {
		return nil, service.logAndReturn(intakeerrors.NewErrLoadingLock(err))
	}
	if err := guardLockSchemaVersion(lock); err != nil {
		return nil, service.logAndReturn(err)
	}
	if err := guardLockRecipesAreUnique(lock); err != nil {
		return nil, service.logAndReturn(err)
	}
	return lock, nil
}

// findPinnedRecipe returns the pin for the recipe id, or nil.
func findPinnedRecipe(lock *sharedmodels.ForgeLock, recipeID string) *sharedmodels.LockedItem {
	for index := range lock.Recipes {
		if lock.Recipes[index].ID == recipeID {
			return &lock.Recipes[index]
		}
	}
	return nil
}

// WithoutFilePaths drops every word of the text that is a local file path or a file name: a word that starts like
// a path (/, ./, ../, ~/ or a drive letter such as C:\\), or whose last part is a name with a known file extension
// such as report.md or out/report.md.
// Web addresses and domain names (x.com, docs.google.com/…) stay, because they name services.
func WithoutFilePaths(text string) string {
	kept := []string{}
	for _, word := range strings.Fields(text) {
		if !isFilePathWord(strings.Trim(word, filePathWordTrim)) {
			kept = append(kept, word)
		}
	}
	return strings.Join(kept, " ")
}

// isFilePathWord reports whether one word of a goal is a local file path or a file name.
func isFilePathWord(word string) bool {
	if strings.Contains(word, "://") {
		return false
	}
	if localPathPattern.MatchString(word) {
		return true
	}
	lastPart := word[strings.LastIndexAny(word, `/\`)+1:]
	return fileNamePattern.MatchString(lastPart)
}

// SplitIntoWords lowercases the text and splits it into runs of letters, digits and combining marks.
func SplitIntoWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), isNotRecipeWordCharacter)
}

// isNotRecipeWordCharacter is true for every character that is not a letter, digit or combining mark.
func isNotRecipeWordCharacter(character rune) bool {
	return !unicode.IsLetter(character) && !unicode.IsDigit(character) && !unicode.IsMark(character)
}

// normalizeKeyword is the stored form of a keyword: lowercase words joined by one space.
func normalizeKeyword(keyword string) string {
	return strings.Join(SplitIntoWords(keyword), " ")
}

// ContainsWordRun reports whether run appears inside words as a contiguous run of whole words.
func ContainsWordRun(words []string, run []string) bool {
	if len(run) == 0 {
		return false
	}
	for startIndex := 0; startIndex+len(run) <= len(words); startIndex++ {
		if wordsStartWith(words[startIndex:], run) {
			return true
		}
	}
	return false
}

// wordsStartWith reports whether words begins with exactly the words of run.
func wordsStartWith(words []string, run []string) bool {
	if len(words) < len(run) {
		return false
	}
	return slices.Equal(words[:len(run)], run)
}

// scoreRecipe adds the word count of every keyword found in the goal; each keyword counts once.
func scoreRecipe(summary intakemodels.RecipeSummary, goalWords []string) int {
	score := 0
	for _, keyword := range summary.Keywords {
		keywordWords := SplitIntoWords(keyword)
		if ContainsWordRun(goalWords, keywordWords) {
			score += len(keywordWords)
		}
	}
	return score
}

// pickBestRecipe returns the index of the highest score above 0 (-1 when none), and whether that score is held by one recipe only.
func pickBestRecipe(scores []int) (int, bool) {
	bestIndex := -1
	bestScore := 0
	isUnique := true
	for index, score := range scores {
		if score > bestScore {
			bestIndex = index
			bestScore = score
			isUnique = true
			continue
		}
		if score == bestScore && bestIndex >= 0 {
			isUnique = false
		}
	}
	return bestIndex, isUnique
}
