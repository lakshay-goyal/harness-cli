package agentcommands

import (
	"errors"

	"harness_cli/internal/services/shared"
)

// ModelJobs returns the saved per-job models block for /models.
func (model *SessionModel) ModelJobs() map[string]string {
	jobs := map[string]string{}
	if model.Dependencies.ConfigService == nil {
		return jobs
	}
	config, err := model.Dependencies.ConfigService.LoadConfig()
	if err != nil || config == nil {
		return jobs
	}
	jobs[shared.ModelJobDefault] = config.Models.Default
	jobs[shared.ModelJobDesign] = config.Models.Design
	jobs[shared.ModelJobBuild] = config.Models.Build
	jobs[shared.ModelJobReview] = config.Models.Review
	jobs[shared.ModelJobStronger] = config.Models.Stronger
	return jobs
}

// ModelNotice returns what OpenRouter's model list says about a model that may not work, or "".
func (model *SessionModel) ModelNotice(modelID string) string {
	return model.Dependencies.LoginService.ModelNotice(modelID)
}

// SetModelJob sets one models block job; a blank model resets that job to default.
func (model *SessionModel) SetModelJob(job string, value string) error {
	if model.Dependencies.ConfigService == nil {
		return errors.New("the project config is not available in this session")
	}
	switch job {
	case shared.ModelJobDefault, shared.ModelJobDesign, shared.ModelJobBuild, shared.ModelJobReview, shared.ModelJobStronger:
	default:
		return errors.New("model job must be default, design, build, review or stronger")
	}
	return model.Dependencies.ConfigService.SetPreferences(map[string]string{"models." + job: value})
}
