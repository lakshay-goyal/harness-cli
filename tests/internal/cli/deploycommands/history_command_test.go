package deploycommands_test

import (
	"strings"
	"testing"
	"time"

	deploycommands "harness_cli/internal/cli/deploycommands"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/deploy"
)

// versionCommandFakeService is a VersionService that returns fixed answers and remembers what it was asked.
type versionCommandFakeService struct {
	history          deploymodels.VersionHistory
	historyError     error
	rollbackChange   deploymodels.LiveVersionChange
	rollbackError    error
	historyCalls     int
	rollbackRequests []deploy.RollbackRequest
}

// RecordVersion is not used by the history and rollback commands.
func (service *versionCommandFakeService) RecordVersion(request deploy.RecordVersionRequest) (*deploymodels.WorkflowVersionMeta, error) {
	return nil, nil
}

// Promote is not used by the history and rollback commands.
func (service *versionCommandFakeService) Promote(request deploy.PromoteRequest) (deploymodels.PromotionDecision, error) {
	return deploymodels.PromotionDecision{}, nil
}

// CanPromote is not used by the history and rollback commands.
func (service *versionCommandFakeService) CanPromote(candidate deploymodels.PromotionCandidate, live *verifymodels.VerifyReport) deploymodels.PromotionDecision {
	return deploymodels.PromotionDecision{}
}

// History counts the call and returns the fixed timeline.
func (service *versionCommandFakeService) History() (deploymodels.VersionHistory, error) {
	service.historyCalls++
	return service.history, service.historyError
}

// Rollback remembers the request and returns the fixed change.
func (service *versionCommandFakeService) Rollback(request deploy.RollbackRequest) (deploymodels.LiveVersionChange, error) {
	service.rollbackRequests = append(service.rollbackRequests, request)
	return service.rollbackChange, service.rollbackError
}

// versionCommandForgeDirectory stands in for the forge store root in printed locations.
const versionCommandForgeDirectory = "/home/demo/my project/.forge"

// versionCommandHistory is the §4.10 example timeline: an incomplete v1.4.0, a retired v1.3.0, the live v1.2.0 and
// the first v1.0.0. v1.2.0 carries a non-UTC time that must still print in UTC.
func versionCommandHistory() deploymodels.VersionHistory {
	return deploymodels.VersionHistory{
		LiveVersion: "v1.2.0",
		Entries: []deploymodels.VersionHistoryEntry{
			{Version: "v1.4.0", Status: deploymodels.VersionStatusIncomplete},
			{Version: "v1.3.0", Status: deploymodels.VersionStatusRetired, CreatedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
				Bump: deploymodels.WorkflowVersionBumpMinor, Trigger: deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerMonitorAlert, Detail: "voice score drifting"},
				ParentVersion: "v1.2.0", Verdict: verifymodels.VerdictPassWithWarnings,
				ReportLocation: versionCommandForgeDirectory + "/versions/v1.3.0/report.json", DiffLocation: versionCommandForgeDirectory + "/versions/v1.3.0/diff.json"},
			{Version: "v1.2.0", Status: deploymodels.VersionStatusLive, CreatedAt: time.Date(2026, 11, 20, 10, 0, 0, 0, time.FixedZone("CET", 3600)),
				Bump: deploymodels.WorkflowVersionBumpPatch, Trigger: deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerResearchExpiry},
				ParentVersion: "v1.1.0", Verdict: verifymodels.VerdictPass,
				ReportLocation: versionCommandForgeDirectory + "/versions/v1.2.0/report.json", DiffLocation: versionCommandForgeDirectory + "/versions/v1.2.0/diff.json"},
			{Version: "v1.0.0", Status: deploymodels.VersionStatusRetired, CreatedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC),
				Bump: deploymodels.WorkflowVersionBumpInitial, Trigger: deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerInitial}, Verdict: verifymodels.VerdictPass,
				ReportLocation: versionCommandForgeDirectory + "/versions/v1.0.0/report.json"},
		},
	}
}

// versionCommandExpectedHistory is the exact §4.10 text for versionCommandHistory: summary lines in the
// `%-7s %-11s %s  %-6s %-16s %s` format and detail lines only for values that are set.
const versionCommandExpectedHistory = "Live version: v1.2.0\n" +
	"\n" +
	"v1.4.0  incomplete\n" +
	"v1.3.0  retired     2026-11-28 09:00 UTC  minor  monitor_alert    pass_with_warnings\n" +
	"        trigger:   voice score drifting\n" +
	"        parent:    v1.2.0\n" +
	"        spec diff: " + versionCommandForgeDirectory + "/versions/v1.3.0/diff.json\n" +
	"        report:    " + versionCommandForgeDirectory + "/versions/v1.3.0/report.json\n" +
	"v1.2.0  live        2026-11-20 09:00 UTC  patch  research_expiry  pass\n" +
	"        parent:    v1.1.0\n" +
	"        spec diff: " + versionCommandForgeDirectory + "/versions/v1.2.0/diff.json\n" +
	"        report:    " + versionCommandForgeDirectory + "/versions/v1.2.0/report.json\n" +
	"v1.0.0  retired     2026-11-01 09:00 UTC  initial initial          pass\n" +
	"        report:    " + versionCommandForgeDirectory + "/versions/v1.0.0/report.json\n"

// T32 (R28, §4.9, §4.10, D18; E32; finder E55, E57, E58, E61): forge history prints the exact timeline, `No versions
// recorded yet.` for an empty store and `Live version: none` when nothing is live; a service error prints once with
// its exit code; a positional argument is exit 2 before the service is called.
func TestHistoryCommandPrintsTimeline(t *testing.T) {
	t.Run("timeline", func(t *testing.T) {
		versionService := &versionCommandFakeService{history: versionCommandHistory()}

		result := clitest.RunCommand(t, deploycommands.NewHistoryCommand(versionService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != versionCommandExpectedHistory {
			t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, versionCommandExpectedHistory)
		}
		if versionService.historyCalls != 1 {
			t.Errorf("expected one History call, got %d", versionService.historyCalls)
		}
	})

	t.Run("empty store", func(t *testing.T) {
		versionService := &versionCommandFakeService{history: deploymodels.VersionHistory{Entries: []deploymodels.VersionHistoryEntry{}}}

		result := clitest.RunCommand(t, deploycommands.NewHistoryCommand(versionService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "No versions recorded yet.\n" {
			t.Errorf("expected `No versions recorded yet.`, got %d and %q", result.ExitCode, result.Stdout)
		}
	})

	t.Run("nothing live and a long version", func(t *testing.T) {
		versionService := &versionCommandFakeService{history: deploymodels.VersionHistory{Entries: []deploymodels.VersionHistoryEntry{
			{Version: "v10.10.10", Status: deploymodels.VersionStatusCandidate, CreatedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
				Bump: deploymodels.WorkflowVersionBumpMajor, Trigger: deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerUserRequest}, Verdict: verifymodels.VerdictPass},
		}}}

		result := clitest.RunCommand(t, deploycommands.NewHistoryCommand(versionService), "")

		wantText := "Live version: none\n\nv10.10.10 candidate   2026-11-28 09:00 UTC  major  user_request     pass\n"
		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != wantText {
			t.Errorf("unexpected output %q, want %q", result.Stdout, wantText)
		}
	})

	t.Run("service error", func(t *testing.T) {
		versionService := &versionCommandFakeService{historyError: &deployerrors.ErrVersionStoreCorrupt{Path: "versions/index.json", Reason: "not valid JSON"}}

		result := clitest.RunCommand(t, deploycommands.NewHistoryCommand(versionService), "")

		if result.ExitCode != sharederrors.ExitCodeInternalError || result.Stdout != "" {
			t.Errorf("expected exit 1 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
		if strings.Count(result.Stderr, "Error: ") != 1 || strings.Count(result.Stderr, "versions/index.json") != 1 {
			t.Errorf("expected the error printed once, got %q", result.Stderr)
		}
	})

	t.Run("positional argument", func(t *testing.T) {
		versionService := &versionCommandFakeService{history: versionCommandHistory()}

		result := clitest.RunCommand(t, deploycommands.NewHistoryCommand(versionService), "", "positional")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, "arguments") {
			t.Errorf("expected exit 2 naming arguments, got %d and %q", result.ExitCode, result.Stderr)
		}
		if versionService.historyCalls != 0 {
			t.Errorf("expected no History call, got %d", versionService.historyCalls)
		}
	})
}
