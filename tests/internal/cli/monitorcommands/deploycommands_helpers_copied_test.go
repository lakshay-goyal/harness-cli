package monitorcommands_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
)

// Test helpers copied from the deploycommands package tests, because a test can only use helpers of its own package.

// deployCommandRunID is the run id of the command fixtures.
const deployCommandRunID = "run-20261130T120002-0a1b2c"

// deployCommandFakeDeployService records every call and returns canned results.
type deployCommandFakeDeployService struct {
	deployment       *deploymodels.Deployment
	outcome          deploymodels.RunOutcome
	err              error
	deployTargets    []string
	undeployCalls    int
	startScheduled   []bool
	decisions        []deploymodels.ApprovalDecision
	rejectBadTargets bool // when true, a target other than local-cron is ErrInvalidInput field target (as the service does)
}

// Deploy records the target and returns the canned deployment or error.
func (service *deployCommandFakeDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	service.deployTargets = append(service.deployTargets, target)
	if service.rejectBadTargets && target != deploymodels.DeployTargetLocalCron {
		return nil, sharederrors.NewErrInvalidInput("target", "must be local-cron")
	}
	return service.deployment, service.err
}

// Undeploy counts the call and returns the canned deployment or error.
func (service *deployCommandFakeDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	service.undeployCalls++
	return service.deployment, service.err
}

// StartRun records the scheduled flag and returns the canned outcome or error.
func (service *deployCommandFakeDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	service.startScheduled = append(service.startScheduled, scheduled)
	return service.outcome, service.err
}

// DecideRun records the decision and returns the canned outcome or error.
func (service *deployCommandFakeDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	service.decisions = append(service.decisions, decision)
	return service.outcome, service.err
}

// totalCalls counts every service call.
func (service *deployCommandFakeDeployService) totalCalls() int {
	return len(service.deployTargets) + service.undeployCalls + len(service.startScheduled) + len(service.decisions)
}

// deployCommandFakeRunQueryService records every call and returns canned results.
type deployCommandFakeRunQueryService struct {
	runs         []deploymodels.RunIndexEntry
	runLog       *deploymodels.RunLog
	err          error
	limits       []int
	loggedRunIDs []string
}

// ListRuns records the limit and returns the canned runs or error.
func (service *deployCommandFakeRunQueryService) ListRuns(limit int) ([]deploymodels.RunIndexEntry, error) {
	service.limits = append(service.limits, limit)
	return service.runs, service.err
}

// GetRunLog records the run id and returns the canned log or error.
func (service *deployCommandFakeRunQueryService) GetRunLog(runID string) (*deploymodels.RunLog, error) {
	service.loggedRunIDs = append(service.loggedRunIDs, runID)
	return service.runLog, service.err
}

// deployCommandRequireOneJSONObject fails the test unless stdout is exactly one JSON object (indented by 2 spaces) and
// returns its keys.
func deployCommandRequireOneJSONObject(t *testing.T, stdout string) map[string]json.RawMessage {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(stdout))
	object := map[string]json.RawMessage{}
	if err := decoder.Decode(&object); err != nil {
		t.Fatalf("expected one JSON object, got %v: %q", err, stdout)
	}
	if decoder.More() {
		t.Errorf("expected nothing after the JSON object, got %q", stdout)
	}
	if !strings.HasPrefix(stdout, "{\n  \"") {
		t.Errorf("expected JSON indented by 2 spaces, got %q", stdout)
	}
	return object
}

// deployCommandNormalisedLines splits stdout into lines whose words are joined by one space.
func deployCommandNormalisedLines(stdout string) []string {
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
		lines = append(lines, strings.Join(strings.Fields(line), " "))
	}
	return lines
}
