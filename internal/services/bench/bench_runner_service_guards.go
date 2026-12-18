package bench

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
)

// The option fields named in ErrInvalidInput (the flag names of forge bench run).
const (
	benchFieldParallel    = "parallel"
	benchFieldTaskTimeout = "task-timeout"
	benchFieldFilter      = "filter"
	benchFieldLabel       = "label"
	benchFieldOut         = "out"
	benchFieldRepetitions = "repetitions"
	benchFieldModels      = "models"
	benchFieldMaxCost     = "max-cost"
)

// The limits of the new run options.
const (
	MaxBenchRepetitions   = 5
	maxBenchModelIDLength = 200
)

// The reasons of a bench task that breaks a rule (R08, R09).
const (
	benchTaskReasonBadID          = "task id must match [a-z0-9][a-z0-9-]*"
	benchTaskReasonBlankRequest   = "request is blank"
	benchTaskReasonBadCategory    = "category %q is not one of %s"
	benchTaskReasonBadDifficulty  = "difficulty %q is not easy, medium or hard"
	benchTaskReasonBadFeasibility = "feasibility %q is not feasible, underspecified or partly_infeasible"
	benchTaskReasonDuplicateID    = "task id appears twice"
)

// BenchRunnerLabelPattern is the shape of a run label, e.g. "baseline".
var BenchRunnerLabelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// benchRunnerTaskIDPattern is the shape of a task id: one safe folder name (S59's id rule).
var benchRunnerTaskIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// benchRunnerCategories are the seven ForgeBench categories.
var benchRunnerCategories = []string{
	benchmodels.BenchCategoryOutreachEmail, benchmodels.BenchCategorySocialPosting, benchmodels.BenchCategoryJobSearch,
	benchmodels.BenchCategoryInvoicing, benchmodels.BenchCategoryLeadEnrichment, benchmodels.BenchCategoryReporting,
	benchmodels.BenchCategorySupportTriage,
}

// benchRunnerDifficulties are the ForgeBench difficulties.
var benchRunnerDifficulties = []string{benchmodels.BenchDifficultyEasy, benchmodels.BenchDifficultyMedium, benchmodels.BenchDifficultyHard}

// benchRunnerFeasibilities are the ForgeBench feasibilities.
var benchRunnerFeasibilities = []string{benchmodels.BenchFeasibilityFeasible, benchmodels.BenchFeasibilityUnderspecified, benchmodels.BenchFeasibilityPartlyInfeasible}

// errBenchBinaryPathBlank is the cause when neither --binary nor the running forge binary is known.
var errBenchBinaryPathBlank = errors.New("no forge binary path is known")

// guardBenchRunOptions checks every option of R01 and names the first field that breaks a rule.
func (service *benchRunnerService) guardBenchRunOptions(options benchmodels.BenchRunOptions) error {
	if err := guardBenchRunLimits(options); err != nil {
		return err
	}
	if err := guardBenchRunText(options); err != nil {
		return err
	}
	if err := service.guardOutputDirectory(options.OutputDirectory); err != nil {
		return err
	}
	return guardBenchMaxCost(options.MaxCostUSD, options.Models, service.hasSavedOpenRouterKey())
}

func guardBenchRunLimits(options benchmodels.BenchRunOptions) error {
	if options.Parallelism < 1 || options.Parallelism > MaxBenchParallelism {
		return sharederrors.NewErrInvalidInput(benchFieldParallel, fmt.Sprintf("must be between 1 and %d", MaxBenchParallelism))
	}
	if options.TaskTimeout < MinBenchTaskTimeout || options.TaskTimeout > MaxBenchTaskTimeout {
		return sharederrors.NewErrInvalidInput(benchFieldTaskTimeout, fmt.Sprintf("must be between %s and %s", MinBenchTaskTimeout, MaxBenchTaskTimeout))
	}
	return nil
}

func guardBenchRunText(options benchmodels.BenchRunOptions) error {
	if err := guardBenchFilter(options.Filter); err != nil {
		return err
	}
	if options.Label != "" && !BenchRunnerLabelPattern.MatchString(options.Label) {
		return sharederrors.NewErrInvalidInput(benchFieldLabel, "must match [a-z0-9][a-z0-9-]{0,39}")
	}
	if err := guardBenchRepetitions(options.Repetitions); err != nil {
		return err
	}
	return guardBenchModels(options.Models)
}

// guardBenchRepetitions accepts the zero default and 1 to 5 repetitions.
func guardBenchRepetitions(repetitions int) error {
	if repetitions == 0 || (repetitions >= 1 && repetitions <= MaxBenchRepetitions) {
		return nil
	}
	return sharederrors.NewErrInvalidInput(benchFieldRepetitions, fmt.Sprintf("must be between 1 and %d", MaxBenchRepetitions))
}

// guardBenchModels accepts a comma list of short plain model ids.
func guardBenchModels(modelsText string) error {
	for _, part := range strings.Split(modelsText, ",") {
		model := strings.TrimSpace(part)
		if model == "" {
			continue
		}
		if len(model) > maxBenchModelIDLength {
			return sharederrors.NewErrInvalidInput(benchFieldModels, fmt.Sprintf("each model id must be at most %d bytes", maxBenchModelIDLength))
		}
		for _, character := range model {
			if unicode.IsSpace(character) || !unicode.IsPrint(character) {
				return sharederrors.NewErrInvalidInput(benchFieldModels, "model ids must not hold spaces or control characters")
			}
		}
	}
	return nil
}

// guardBenchMaxCost requires a positive limit whenever a paid model may be used: a model is named, or a saved
// login key lets each task call paid models. A non-positive or non-number limit is always refused.
func guardBenchMaxCost(maxCostUSD *float64, modelsText string, liveKey bool) error {
	if maxCostUSD == nil {
		if len(benchModelList(modelsText)) > 0 || liveKey {
			return sharederrors.NewErrInvalidInput(benchFieldMaxCost, "is required when a paid model may be used")
		}
		return nil
	}
	if math.IsNaN(*maxCostUSD) || math.IsInf(*maxCostUSD, 0) || *maxCostUSD <= 0 {
		return sharederrors.NewErrInvalidInput(benchFieldMaxCost, "must be a positive amount in US dollars")
	}
	return nil
}

// hasSavedOpenRouterKey reports whether a saved login key may let a task call a paid model.
func (service *benchRunnerService) hasSavedOpenRouterKey() bool {
	if service.loginService == nil {
		return false
	}
	apiKey, err := service.loginService.SavedOpenRouterAPIKey()
	return err == nil && strings.TrimSpace(apiKey) != ""
}

// guardBenchFilter allows at most 100 bytes of valid, printable UTF-8.
func guardBenchFilter(filter string) error {
	if len(filter) > maxBenchFilterLength {
		return sharederrors.NewErrInvalidInput(benchFieldFilter, fmt.Sprintf("must be at most %d bytes", maxBenchFilterLength))
	}
	if !utf8.ValidString(filter) {
		return sharederrors.NewErrInvalidInput(benchFieldFilter, "must be valid UTF-8")
	}
	for _, character := range filter {
		if !unicode.IsPrint(character) {
			return sharederrors.NewErrInvalidInput(benchFieldFilter, "must not hold control characters")
		}
	}
	return nil
}

// guardOutputDirectory allows only a clean relative folder under the project that is not inside the Forge folder.
func (service *benchRunnerService) guardOutputDirectory(outputDirectory string) error {
	if outputDirectory == "" || outputDirectory == "." {
		return sharederrors.NewErrInvalidInput(benchFieldOut, "must name a folder inside the project")
	}
	if filepath.IsAbs(outputDirectory) {
		return sharederrors.NewErrInvalidInput(benchFieldOut, "must be relative to the project folder")
	}
	if filepath.Clean(outputDirectory) != outputDirectory {
		return sharederrors.NewErrInvalidInput(benchFieldOut, "must be a clean path (no ./, no trailing slash)")
	}
	for _, element := range strings.Split(filepath.ToSlash(outputDirectory), "/") {
		if element == ".." {
			return sharederrors.NewErrInvalidInput(benchFieldOut, "must not contain ..")
		}
	}
	absoluteOutputDirectory := filepath.Join(service.settings.ProjectDirectory, outputDirectory)
	if benchRunnerPathIsInside(service.settings.ForgeDirectory, absoluteOutputDirectory) {
		return sharederrors.NewErrInvalidInput(benchFieldOut, "must not be inside the Forge folder "+service.settings.ForgeDirectory)
	}
	return nil
}

// benchRunnerPathIsInside reports whether child is parent itself or a path below it.
func benchRunnerPathIsInside(parent string, child string) bool {
	relative, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// guardBenchTaskList refuses an empty list, a repeated id, or any task that breaks a rule of R08.
func guardBenchTaskList(tasks []benchmodels.BenchTask, filter string, source string) error {
	if len(tasks) == 0 {
		return bencherrors.NewErrNoBenchTasks(filter, source)
	}
	if err := guardUniqueTaskIDs(tasks); err != nil {
		return err
	}
	for _, task := range tasks {
		if err := guardBenchTask(task); err != nil {
			return err
		}
	}
	return nil
}

// guardUniqueTaskIDs refuses two tasks with one id: they would share a folder (R09).
func guardUniqueTaskIDs(tasks []benchmodels.BenchTask) error {
	seenTaskIDs := map[string]bool{}
	for _, task := range tasks {
		if seenTaskIDs[task.ID] {
			return bencherrors.NewErrInvalidBenchTask(task.ID, benchTaskReasonDuplicateID, nil)
		}
		seenTaskIDs[task.ID] = true
	}
	return nil
}

// guardBenchTask checks one task's id, request, enums and persona (R08).
func guardBenchTask(task benchmodels.BenchTask) error {
	if !benchRunnerTaskIDPattern.MatchString(task.ID) {
		return bencherrors.NewErrInvalidBenchTask(task.ID, benchTaskReasonBadID, nil)
	}
	if strings.TrimSpace(task.Request) == "" {
		return bencherrors.NewErrInvalidBenchTask(task.ID, benchTaskReasonBlankRequest, nil)
	}
	if !benchRunnerListHolds(benchRunnerCategories, task.Category) {
		reason := fmt.Sprintf(benchTaskReasonBadCategory, task.Category, strings.Join(benchRunnerCategories, ", "))
		return bencherrors.NewErrInvalidBenchTask(task.ID, reason, nil)
	}
	if !benchRunnerListHolds(benchRunnerDifficulties, task.Difficulty) {
		return bencherrors.NewErrInvalidBenchTask(task.ID, fmt.Sprintf(benchTaskReasonBadDifficulty, task.Difficulty), nil)
	}
	if !benchRunnerListHolds(benchRunnerFeasibilities, task.Feasibility) {
		return bencherrors.NewErrInvalidBenchTask(task.ID, fmt.Sprintf(benchTaskReasonBadFeasibility, task.Feasibility), nil)
	}
	if err := prompteradapters.CheckPersona(task.Persona); err != nil {
		return bencherrors.NewErrInvalidBenchTask(task.ID, err.Error(), err)
	}
	return nil
}

// benchRunnerListHolds reports whether value is one of the allowed values.
func benchRunnerListHolds(allowedValues []string, value string) bool {
	for _, allowedValue := range allowedValues {
		if allowedValue == value {
			return true
		}
	}
	return false
}

// guardForgeBinaryRunnable makes sure the absolute forge binary can be found before anything is written (R03).
func (service *benchRunnerService) guardForgeBinaryRunnable(absoluteBinaryPath string) error {
	if absoluteBinaryPath == "" {
		return bencherrors.NewErrForgeBinaryUnavailable(absoluteBinaryPath, errBenchBinaryPathBlank)
	}
	if _, err := service.processRunner.LookPath(absoluteBinaryPath); err != nil {
		return bencherrors.NewErrForgeBinaryUnavailable(absoluteBinaryPath, err)
	}
	return nil
}

// guardBenchRunIsNew refuses a run id whose run.json is already saved (R11).
func (service *benchRunnerService) guardBenchRunIsNew(outputDirectory string, runID string) error {
	exists, err := service.benchRunRepository.BenchRunExists(outputDirectory, runID)
	if err != nil {
		return bencherrors.NewErrPreparingBenchRun(err)
	}
	if exists {
		return bencherrors.NewErrBenchRunExists(runID)
	}
	return nil
}
