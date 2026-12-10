package services

import (
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"path/filepath"
	"sort"
	"time"

	"harness_cli/internal/models"
	"harness_cli/internal/requests"
)

// northStarRequiredAge is the 14 days a workflow must be deployed before it is counted.
const northStarRequiredAge = models.NorthStarKeepDays * 24 * time.Hour

// northStarDay is the length used to turn an age into whole days.
const northStarDay = 24 * time.Hour

// NorthStarService measures the verified-and-kept rate of one or more project folders.
type NorthStarService interface {
	// MeasureNorthStar reads every folder and returns the measurement. The request must be validated.
	MeasureNorthStar(request requests.NorthStarRequest) (*models.NorthStarResult, error)
}

type northStarService struct {
	opener      NorthStarProjectOpener
	logger      *slog.Logger
	currentTime func() time.Time
}

// NewNorthStarService is the factory for NorthStarService.
func NewNorthStarService(opener NorthStarProjectOpener, logger *slog.Logger, currentTime func() time.Time) NorthStarService {
	return &northStarService{opener: opener, logger: logger, currentTime: currentTime}
}

// northStarInputs is everything read from one project folder. Every file is read once; a failed read is
// kept as an error, so the check that needs it can say "unknown".
type northStarInputs struct {
	state           *models.ProjectState
	stateError      error
	report          *models.VerifyReport
	reportError     error
	deployment      *models.Deployment
	deploymentError error
	runs            []models.RunIndexEntry
	runsError       error
	labels          []models.AcceptanceLabel
	labelsError     error
}

// MeasureNorthStar measures every folder in argument order and returns the counts and the rate.
func (service *northStarService) MeasureNorthStar(request requests.NorthStarRequest) (*models.NorthStarResult, error) {
	// 1. Check the input before reading anything.
	if err := request.Validate(); err != nil {
		return nil, err
	}
	now := service.currentTime()

	// 2. Measure every folder, in the order the user gave them. A folder without a project stops everything.
	workflows := []models.NorthStarWorkflow{}
	for _, projectDirectory := range request.ProjectDirectories {
		workflow, err := service.measureProject(projectDirectory, now)
		if err != nil {
			return nil, err
		}
		workflows = append(workflows, workflow)
	}

	// 3. Add up the counts and compute the rate.
	result := summariseNorthStar(workflows, now)

	// 4. Log the counts once.
	service.logger.Info("north star measured", "generated", result.Generated, "eligible", result.Eligible,
		"kept", result.Kept, "too_young", result.TooYoung, "not_deployed", result.NotDeployed)
	return result, nil
}

// measureProject decides the status of one project folder.
func (service *northStarService) measureProject(projectDirectory string, now time.Time) (models.NorthStarWorkflow, error) {
	project := service.opener.OpenNorthStarProject(projectDirectory)
	if err := service.guardNorthStarProjectExists(project, projectDirectory); err != nil {
		return models.NorthStarWorkflow{}, err
	}

	inputs := readNorthStarInputs(project)
	workflow := models.NorthStarWorkflow{Directory: projectDirectory, Name: northStarWorkflowName(inputs, projectDirectory), Reasons: []string{}}
	if errors.Is(inputs.deploymentError, errNorthStarNoDeployment) {
		workflow.Status = models.NorthStarStatusNotDeployed
		workflow.Reasons = []string{"no deployment"}
		return workflow, nil
	}
	if inputs.deploymentError == nil {
		workflow.DeployedAt = &inputs.deployment.DeployedAt
		workflow.AgeDays = northStarAgeInDays(inputs.deployment.DeployedAt, now)
		if now.Sub(inputs.deployment.DeployedAt) < northStarRequiredAge {
			eligibleAt := inputs.deployment.DeployedAt.Add(northStarRequiredAge)
			workflow.Status = models.NorthStarStatusTooYoung
			workflow.EligibleAt = &eligibleAt
			workflow.Reasons = []string{"deployed less than 14 days ago"}
			return workflow, nil
		}
	}

	workflow.Checks = evaluateNorthStarChecks(inputs, now)
	workflow.Status, workflow.Reasons = decideNorthStarStatus(workflow.Checks)
	service.warnAboutUnknownChecks(projectDirectory, workflow.Checks)
	return workflow, nil
}

// errNorthStarNoDeployment marks a project that has no deployment.json.
var errNorthStarNoDeployment = errors.New("no deployment")

// errNorthStarNoDeployedAt marks a deployment that does not say when it was deployed.
var errNorthStarNoDeployedAt = errors.New("deployment.json has no deployed_at")

// readNorthStarInputs reads every file the five checks need, once.
func readNorthStarInputs(project NorthStarProject) northStarInputs {
	inputs := northStarInputs{}
	inputs.state, inputs.stateError = project.ProjectRepository.FindProjectState()
	inputs.report, inputs.reportError = project.ReportRepository.FindLatestReport()
	inputs.deployment, inputs.deploymentError = project.DeploymentRepository.FindDeployment()
	if northStarFileIsMissing(inputs.deploymentError) {
		inputs.deploymentError = errNorthStarNoDeployment
	}
	if inputs.deploymentError == nil && inputs.deployment.DeployedAt.IsZero() {
		inputs.deploymentError = errNorthStarNoDeployedAt
	}
	inputs.runs, inputs.runsError = project.RunRepository.ListRunIndexEntries()
	inputs.labels, inputs.labelsError = project.AcceptanceRepository.FindAcceptanceLabels()
	return inputs
}

// northStarWorkflowName uses the name in state.json, or the folder name when the state cannot be read.
func northStarWorkflowName(inputs northStarInputs, projectDirectory string) string {
	if inputs.stateError == nil && inputs.state.Name != "" {
		return inputs.state.Name
	}
	return filepath.Base(filepath.Clean(projectDirectory))
}

// northStarAgeInDays is the whole days since the deployment; a deployment in the future is 0 days old.
func northStarAgeInDays(deployedAt time.Time, now time.Time) int {
	if deployedAt.After(now) {
		return 0
	}
	return int(now.Sub(deployedAt) / northStarDay)
}

// evaluateNorthStarChecks runs the five checks in report order.
func evaluateNorthStarChecks(inputs northStarInputs, now time.Time) []models.NorthStarCheck {
	return []models.NorthStarCheck{
		checkVerified(inputs),
		checkDeployedSpecMatches(inputs),
		checkDeploymentLive(inputs),
		checkStillRunning(inputs, now),
		checkOutputsAccepted(inputs),
	}
}

// decideNorthStarStatus is kept only when all five checks pass; otherwise one reason line per check that is not pass.
func decideNorthStarStatus(checks []models.NorthStarCheck) (string, []string) {
	reasons := []string{}
	for _, check := range checks {
		if check.Status != models.NorthStarCheckPass {
			reasons = append(reasons, check.Name+": "+check.Reason)
		}
	}
	if len(reasons) == 0 {
		return models.NorthStarStatusKept, reasons
	}
	return models.NorthStarStatusNotKept, reasons
}

// warnAboutUnknownChecks logs one warn line per unknown check: folder, check name and cause, never file content.
func (service *northStarService) warnAboutUnknownChecks(projectDirectory string, checks []models.NorthStarCheck) {
	for _, check := range checks {
		if check.Status == models.NorthStarCheckUnknown {
			service.logger.Warn("north star check is unknown", "directory", projectDirectory, "check", check.Name, "cause", check.Reason)
		}
	}
}

// summariseNorthStar counts the statuses and computes rate = kept / eligible (nil when nothing is eligible).
func summariseNorthStar(workflows []models.NorthStarWorkflow, now time.Time) *models.NorthStarResult {
	result := &models.NorthStarResult{MeasuredAt: now, KeepDays: models.NorthStarKeepDays, Generated: len(workflows), Workflows: workflows}
	for _, workflow := range workflows {
		switch workflow.Status {
		case models.NorthStarStatusKept:
			result.Kept++
			result.Eligible++
		case models.NorthStarStatusNotKept:
			result.Eligible++
		case models.NorthStarStatusTooYoung:
			result.TooYoung++
		case models.NorthStarStatusNotDeployed:
			result.NotDeployed++
		}
	}
	if result.Eligible > 0 {
		rate := float64(result.Kept) / float64(result.Eligible)
		result.Rate = &rate
	}
	return result
}

// latestRunPerID keeps the last index line of each run id and drops runs that started before deployedAt.
func latestRunPerID(entries []models.RunIndexEntry, deployedAt time.Time) []models.RunIndexEntry {
	positionByRunID := map[string]int{}
	latestRuns := []models.RunIndexEntry{}
	for _, entry := range entries {
		position, seenBefore := positionByRunID[entry.RunID]
		if seenBefore {
			latestRuns[position] = entry
			continue
		}
		positionByRunID[entry.RunID] = len(latestRuns)
		latestRuns = append(latestRuns, entry)
	}
	keptRuns := []models.RunIndexEntry{}
	for _, run := range latestRuns {
		if !run.StartedAt.Before(deployedAt) {
			keptRuns = append(keptRuns, run)
		}
	}
	return keptRuns
}

// finishedRunsInOrder returns succeeded/failed runs ordered by StartedAt, then run id.
func finishedRunsInOrder(runs []models.RunIndexEntry) []models.RunIndexEntry {
	finishedRuns := []models.RunIndexEntry{}
	for _, run := range runs {
		if run.Status == models.RunStatusSucceeded || run.Status == models.RunStatusFailed {
			finishedRuns = append(finishedRuns, run)
		}
	}
	sort.SliceStable(finishedRuns, func(first int, second int) bool {
		if !finishedRuns[first].StartedAt.Equal(finishedRuns[second].StartedAt) {
			return finishedRuns[first].StartedAt.Before(finishedRuns[second].StartedAt)
		}
		return finishedRuns[first].RunID < finishedRuns[second].RunID
	})
	return finishedRuns
}

// countRecentSuccesses counts the succeeded runs that started in the 14 days before now.
func countRecentSuccesses(finishedRuns []models.RunIndexEntry, now time.Time) int {
	windowStart := now.Add(-northStarRequiredAge)
	count := 0
	for _, run := range finishedRuns {
		if run.Status == models.RunStatusSucceeded && !run.StartedAt.Before(windowStart) {
			count++
		}
	}
	return count
}

// latestLabelSession returns the highest session number, and how many of its labels are thumbs up and in all.
func latestLabelSession(labels []models.AcceptanceLabel) (int, int, int) {
	latestSession := math.MinInt
	for _, label := range labels {
		if label.Session > latestSession {
			latestSession = label.Session
		}
	}
	thumbsUp := 0
	total := 0
	for _, label := range labels {
		if label.Session != latestSession {
			continue
		}
		total++
		if label.Verdict == models.AcceptanceVerdictPass {
			thumbsUp++
		}
	}
	return latestSession, thumbsUp, total
}

// northStarCheck builds one check result.
func northStarCheck(name string, status string, reason string) models.NorthStarCheck {
	return models.NorthStarCheck{Name: name, Status: status, Reason: reason}
}

// northStarShortHash shows the first 12 characters of a hash (or all of a shorter one).
func northStarShortHash(hash string) string {
	if len(hash) <= northStarHashPrefixLength {
		return hash
	}
	return hash[:northStarHashPrefixLength]
}

// northStarFileIsMissing reports whether an error means "the file is not there".
func northStarFileIsMissing(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}
