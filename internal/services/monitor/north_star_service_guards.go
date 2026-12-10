package monitor

import (
	"errors"
	"fmt"
	"io/fs"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models"
)

// northStarHashPrefixLength is how many characters of a spec hash are shown in a reason.
const northStarHashPrefixLength = 12

// northStarNoRunReason is the reason when no finished run exists since the deployment.
const northStarNoRunReason = "no finished run since deploy"

// northStarNoDeploymentReason is the reason for a workflow that was never deployed.
const northStarNoDeploymentReason = "no deployment"

// northStarTooYoungReason is the reason for a workflow deployed less than the keep window ago.
var northStarTooYoungReason = fmt.Sprintf("deployed less than %d days ago", models.NorthStarKeepDays)

// northStarNoRecentSuccessReason is the reason when no run succeeded inside the keep window.
var northStarNoRecentSuccessReason = fmt.Sprintf("no succeeded run in the last %d days", models.NorthStarKeepDays)

// guardNorthStarProjectExists makes sure the folder holds a forge project (R03).
func (service *northStarService) guardNorthStarProjectExists(project NorthStarProject, projectDirectory string) error {
	exists, err := project.ProjectRepository.ProjectStateExists()
	if err != nil {
		service.logger.Error("checking for a forge project failed", "directory", projectDirectory, "error", err)
		return monitorerrors.NewErrReadingNorthStarProject(projectDirectory, err)
	}
	if !exists {
		return monitorerrors.NewErrNorthStarProjectNotFound(projectDirectory)
	}
	return nil
}

// checkVerified passes when the latest verify report has the verdict pass or pass_with_warnings (R08).
func checkVerified(inputs northStarInputs) models.NorthStarCheck {
	if errors.Is(inputs.reportError, fs.ErrNotExist) {
		return northStarCheck(models.NorthStarCheckVerified, models.NorthStarCheckFail, "no verify report")
	}
	if inputs.reportError != nil {
		return northStarCheck(models.NorthStarCheckVerified, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not read the verify report: %v", inputs.reportError))
	}
	verdictReason := "verdict " + inputs.report.Verdict
	if inputs.report.Verdict == models.VerdictPass || inputs.report.Verdict == models.VerdictPassWithWarnings {
		return northStarCheck(models.NorthStarCheckVerified, models.NorthStarCheckPass, verdictReason)
	}
	return northStarCheck(models.NorthStarCheckVerified, models.NorthStarCheckFail, verdictReason)
}

// checkDeployedSpecMatches passes when the verified spec is the deployed spec (R09).
func checkDeployedSpecMatches(inputs northStarInputs) models.NorthStarCheck {
	if inputs.deploymentError != nil {
		return northStarCheck(models.NorthStarCheckDeployedSpecMatches, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not compare: %v", inputs.deploymentError))
	}
	if errors.Is(inputs.reportError, fs.ErrNotExist) {
		return northStarCheck(models.NorthStarCheckDeployedSpecMatches, models.NorthStarCheckFail, "no verify report to compare")
	}
	if inputs.reportError != nil {
		return northStarCheck(models.NorthStarCheckDeployedSpecMatches, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not compare: %v", inputs.reportError))
	}
	reportHash := inputs.report.SpecHash
	deployedHash := inputs.deployment.SpecHash
	if reportHash == "" || deployedHash == "" {
		return northStarCheck(models.NorthStarCheckDeployedSpecMatches, models.NorthStarCheckFail, "a spec hash is missing, so the specs cannot be compared")
	}
	if reportHash != deployedHash {
		return northStarCheck(models.NorthStarCheckDeployedSpecMatches, models.NorthStarCheckFail,
			fmt.Sprintf("report spec %s differs from deployed spec %s", northStarShortHash(reportHash), northStarShortHash(deployedHash)))
	}
	return northStarCheck(models.NorthStarCheckDeployedSpecMatches, models.NorthStarCheckPass, "spec hash "+northStarShortHash(reportHash))
}

// checkDeploymentLive passes only when the deployment status is live (R10).
func checkDeploymentLive(inputs northStarInputs) models.NorthStarCheck {
	if inputs.deploymentError != nil {
		return northStarCheck(models.NorthStarCheckDeploymentLive, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not read the deployment: %v", inputs.deploymentError))
	}
	status := inputs.deployment.Status
	if status == models.DeploymentStatusLive {
		return northStarCheck(models.NorthStarCheckDeploymentLive, models.NorthStarCheckPass, "status live")
	}
	if status == "" {
		status = "(empty)"
	}
	return northStarCheck(models.NorthStarCheckDeploymentLive, models.NorthStarCheckFail, "status "+status+", not live")
}

// checkStillRunning passes when the latest run succeeded, one run succeeded in the last 14 days and the
// success rate is healthy (R11). Only the first failing part is reported.
func checkStillRunning(inputs northStarInputs, now time.Time) models.NorthStarCheck {
	if inputs.deploymentError != nil {
		return northStarCheck(models.NorthStarCheckStillRunning, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not read the deployment: %v", inputs.deploymentError))
	}
	if inputs.runsError != nil {
		return northStarCheck(models.NorthStarCheckStillRunning, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not read the run index: %v", inputs.runsError))
	}
	finishedRuns := finishedRunsInOrder(latestRunPerID(inputs.runs, inputs.deployment.DeployedAt))
	if len(finishedRuns) == 0 {
		return northStarCheck(models.NorthStarCheckStillRunning, models.NorthStarCheckFail, northStarNoRunReason)
	}
	latestRun := finishedRuns[len(finishedRuns)-1]
	if latestRun.Status != models.RunStatusSucceeded {
		return northStarCheck(models.NorthStarCheckStillRunning, models.NorthStarCheckFail,
			fmt.Sprintf("the latest finished run %s failed", latestRun.RunID))
	}
	recentSuccesses := countRecentSuccesses(finishedRuns, now)
	if recentSuccesses == 0 {
		return northStarCheck(models.NorthStarCheckStillRunning, models.NorthStarCheckFail, northStarNoRecentSuccessReason)
	}
	return checkNorthStarSuccessRate(latestRun, recentSuccesses, finishedRuns)
}

// checkNorthStarSuccessRate applies S55's success-rate check, the last part of still_running.
func checkNorthStarSuccessRate(latestRun models.RunIndexEntry, recentSuccesses int, finishedRuns []models.RunIndexEntry) models.NorthStarCheck {
	rateCheck := CheckSuccessRate(finishedRuns, DefaultMonitorThresholds())
	if rateCheck.Status == models.MonitorStatusTripped {
		return northStarCheck(models.NorthStarCheckStillRunning, models.NorthStarCheckFail,
			fmt.Sprintf("success rate %s is below the minimum", rateCheck.Value))
	}
	rateText := rateCheck.Value
	if rateCheck.Status == models.MonitorStatusUnknown {
		rateText = "unknown: " + rateCheck.Message
	}
	return northStarCheck(models.NorthStarCheckStillRunning, models.NorthStarCheckPass,
		fmt.Sprintf("latest run %s succeeded; %d succeeded in the last %d days; success rate %s", latestRun.RunID, recentSuccesses, models.NorthStarKeepDays, rateText))
}

// checkOutputsAccepted passes when the latest simulation_accepted gate was approved by the user
// and the latest label session holds at least one label (R12).
func checkOutputsAccepted(inputs northStarInputs) models.NorthStarCheck {
	if inputs.stateError != nil {
		return northStarCheck(models.NorthStarCheckOutputsAccepted, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not read the project state: %v", inputs.stateError))
	}
	gateFailure := northStarGateFailure(inputs.state.Gates)
	if gateFailure != "" {
		return northStarCheck(models.NorthStarCheckOutputsAccepted, models.NorthStarCheckFail, gateFailure)
	}
	if inputs.labelsError != nil {
		return northStarCheck(models.NorthStarCheckOutputsAccepted, models.NorthStarCheckUnknown,
			fmt.Sprintf("could not read the acceptance labels: %v", inputs.labelsError))
	}
	session, thumbsUp, total := latestLabelSession(inputs.labels)
	if total == 0 {
		return northStarCheck(models.NorthStarCheckOutputsAccepted, models.NorthStarCheckFail, "no acceptance labels")
	}
	return northStarCheck(models.NorthStarCheckOutputsAccepted, models.NorthStarCheckPass,
		fmt.Sprintf("gate simulation_accepted approved by user; %d of %d labels thumbs up (session %d)", thumbsUp, total, session))
}

// northStarGateFailure returns why the latest simulation_accepted record is not a user approval, or "" when it is one.
func northStarGateFailure(gateRecords []models.GateRecord) string {
	var latestRecord *models.GateRecord
	for index := range gateRecords {
		if gateRecords[index].Gate == models.GateSimulationAccepted {
			latestRecord = &gateRecords[index]
		}
	}
	if latestRecord == nil {
		return "no simulation_accepted gate decision"
	}
	if latestRecord.Decision != models.GateDecisionApproved {
		return "gate simulation_accepted was rejected"
	}
	if latestRecord.DecidedBy != models.GateDeciderUser {
		return "gate simulation_accepted was decided by " + latestRecord.DecidedBy + ", not by the user"
	}
	return ""
}

// decideNorthStarEligibility says whether a workflow is old enough to be measured (R05, R06). When it is not,
// it returns the status (not_deployed or too_young), the date it becomes eligible (too_young only) and the reason.
func decideNorthStarEligibility(inputs northStarInputs, now time.Time) (string, *time.Time, string, bool) {
	if inputs.deploymentMissing {
		return models.NorthStarStatusNotDeployed, nil, northStarNoDeploymentReason, false
	}
	if inputs.deploymentError != nil {
		return "", nil, "", true
	}
	deployedAt := inputs.deployment.DeployedAt
	if now.Sub(deployedAt) >= northStarRequiredAge {
		return "", nil, "", true
	}
	eligibleAt := deployedAt.Add(northStarRequiredAge)
	return models.NorthStarStatusTooYoung, &eligibleAt, northStarTooYoungReason, false
}
