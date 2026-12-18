package shared

import (
	"strings"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// Model job names and the stronger model decision (S07 step 6).
const (
	ModelJobDefault  = "default"
	ModelJobDesign   = "design"
	ModelJobBuild    = "build"
	ModelJobReview   = "review"
	ModelJobStronger = "stronger"

	// StrongerModelDecisionID is the recorded yes in config.json decisions.
	StrongerModelDecisionID = "models.stronger"
	// StrongerModelEnvName is the explicit setting a headless run needs.
	StrongerModelEnvName = "FORGE_STRONGER_MODEL"
	// StrongerModelAfterFailedRepairs is how many failed repairs come before the stronger model is allowed.
	StrongerModelAfterFailedRepairs = 2
)

// JobForProfile maps one agent profile to the model job it uses.
func JobForProfile(profileName string) string {
	switch profileName {
	case sharedmodels.ProfileArchitect:
		return ModelJobDesign
	case sharedmodels.ProfileBuilder:
		return ModelJobBuild
	case sharedmodels.ProfileSpecReviewer, sharedmodels.ProfileJudge:
		return ModelJobReview
	}
	return ModelJobDefault
}

// ModelForJob returns the model configured for a job, falling back to the default and then the login model.
func ModelForJob(config *sharedmodels.ProjectConfig, job string) string {
	if config == nil {
		return ""
	}
	models := config.Models
	specific := ""
	switch job {
	case ModelJobDesign:
		specific = models.Design
	case ModelJobBuild:
		specific = models.Build
	case ModelJobReview:
		specific = models.Review
	case ModelJobStronger:
		specific = models.Stronger
	case ModelJobDefault:
		specific = models.Default
	}
	if value := strings.TrimSpace(specific); value != "" {
		return value
	}
	if value := strings.TrimSpace(models.Default); value != "" {
		return value
	}
	return strings.TrimSpace(config.Model)
}

// PassedBenchModels lists the models that passed at least one job in the S08 bench pass table.
func PassedBenchModels(table benchmodels.BenchModelTable) []string {
	seen := map[string]bool{}
	passed := []string{}
	for _, row := range table.Rows {
		model := strings.TrimSpace(row.Model)
		if model == "" || !row.Passed || seen[model] {
			continue
		}
		seen[model] = true
		passed = append(passed, model)
	}
	return passed
}

// StrongerModelSuggestion returns the configured stronger model only when it is in the S08 bench pass table.
func StrongerModelSuggestion(config *sharedmodels.ProjectConfig, table benchmodels.BenchModelTable) string {
	if config == nil {
		return ""
	}
	configured := strings.TrimSpace(config.Models.Stronger)
	if configured == "" {
		return ""
	}
	for _, model := range PassedBenchModels(table) {
		if model == configured {
			return configured
		}
	}
	return ""
}

// StrongerModelAllowed says whether the stronger model may be used. It needs two failed repairs (checked by
// RepairModel), a configured stronger model and a recorded yes; a headless run also needs the explicit setting.
func StrongerModelAllowed(config *sharedmodels.ProjectConfig, headless bool, getenv func(string) string) bool {
	if config == nil || strings.TrimSpace(config.Models.Stronger) == "" {
		return false
	}
	if headless {
		if getenv == nil || !strings.EqualFold(strings.TrimSpace(getenv(StrongerModelEnvName)), sharedmodels.ConfirmAnswerYes) {
			return false
		}
	}
	for _, decision := range config.Decisions {
		if decision.ID != StrongerModelDecisionID {
			continue
		}
		for _, value := range decision.Values {
			if strings.EqualFold(strings.TrimSpace(value), sharedmodels.ConfirmAnswerYes) {
				return true
			}
		}
	}
	return false
}

// RepairModel picks the model for a repair after failedRepairs failed repairs. The stronger model is used only
// after two failed repairs and only when it is allowed; otherwise baseModel is kept.
func RepairModel(baseModel string, config *sharedmodels.ProjectConfig, failedRepairs int, headless bool, getenv func(string) string) string {
	if failedRepairs < StrongerModelAfterFailedRepairs || !StrongerModelAllowed(config, headless, getenv) {
		return baseModel
	}
	return strings.TrimSpace(config.Models.Stronger)
}
