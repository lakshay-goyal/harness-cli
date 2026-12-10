package deploycommands

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
)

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

// deployCommandFakeApprovalService returns canned pending approvals.
type deployCommandFakeApprovalService struct {
	pending   []deploymodels.PendingApproval
	err       error
	listCalls int
}

// ListPendingApprovals counts the call and returns the canned list or error.
func (service *deployCommandFakeApprovalService) ListPendingApprovals() ([]deploymodels.PendingApproval, error) {
	service.listCalls++
	return service.pending, service.err
}

// DecideApproval is not used by the commands: approve and reject go through DeployService.DecideRun.
func (service *deployCommandFakeApprovalService) DecideApproval(decision deploymodels.ApprovalDecision) (deploymodels.ApprovalEntry, error) {
	return deploymodels.ApprovalEntry{}, sharederrors.NewErrInvalidInput("decision", "DecideApproval must not be called by a command")
}

// PendingNodeIDs is not used by the commands.
func (service *deployCommandFakeApprovalService) PendingNodeIDs(runID string) ([]string, error) {
	return nil, sharederrors.NewErrInvalidInput("run_id", "PendingNodeIDs must not be called by a command")
}

// deployCommandDeployment is the §4.8 example deployment: crontab, canary 0 of 3, two secret names.
func deployCommandDeployment() *deploymodels.Deployment {
	return &deploymodels.Deployment{
		SchemaVersion: 1, Target: deploymodels.DeployTargetLocalCron, Scheduler: "crontab", EntryID: "forge-1a2b3c4d5e6f",
		Status: deploymodels.DeploymentStatusCanary, Autonomy: "L2", CanaryRunsRequired: 3, GoodCanaryRuns: 0,
		Schedule: "0 9,13,18 * * 1-5", TimeZone: "Europe/Berlin", ScheduleMode: deploymodels.ScheduleModeCalendar, InstalledSchedule: "0 9,13,18 * * 1-5",
		Command:    []string{"/usr/local/bin/forge", "runs", "start", "--scheduled"},
		DeployedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), RequiredSecrets: []string{"ANTHROPIC_API_KEY", "X_API_TOKEN"},
	}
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

// deployCommandFakeProbeDeployService is a ProbeDeployService: the S51 fake for the four plain methods plus
// DeployWithProbe, which records the target and returns a canned result and error.
type deployCommandFakeProbeDeployService struct {
	*deployCommandFakeDeployService
	probed       *deploymodels.ProbedDeployment
	probeErr     error
	probeTargets []string
}

// DeployWithProbe records the target and returns the canned answer.
func (service *deployCommandFakeProbeDeployService) DeployWithProbe(ctx context.Context, target string) (*deploymodels.ProbedDeployment, error) {
	service.probeTargets = append(service.probeTargets, target)
	return service.probed, service.probeErr
}
