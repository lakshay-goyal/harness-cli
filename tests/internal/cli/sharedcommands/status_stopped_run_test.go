package sharedcommands_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	sharedcommands "harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/models/deploymodels"
)

// statusFakeRunQueryService returns fixed runs, newest first.
type statusFakeRunQueryService struct {
	types.RunQueryService
	runs []deploymodels.RunIndexEntry
	err  error
}

func (service statusFakeRunQueryService) ListRuns(limit int) ([]deploymodels.RunIndexEntry, error) {
	if len(service.runs) > limit {
		return service.runs[:limit], service.err
	}
	return service.runs, service.err
}

// m4: status shows that the last run was stopped, with its reason. Any later run, or no run, shows nothing.
func TestStatusShowsTheLastRunWhenItWasStopped(t *testing.T) {
	refusedRun := deploymodels.RunIndexEntry{RunID: "run-2", Status: deploymodels.RunStatusRefused, Reason: "the signed contract is for n8n",
		StartedAt: time.Date(2026, 11, 30, 12, 0, 2, 0, time.UTC)}
	testCases := []struct {
		name         string
		runs         []deploymodels.RunIndexEntry
		expectedLine string
	}{
		{"the last run was stopped", []deploymodels.RunIndexEntry{refusedRun}, "Stopped: run-2 at 2026-11-30 12:00 UTC did not start: the signed contract is for n8n\n"},
		{"a later run succeeded", []deploymodels.RunIndexEntry{{RunID: "run-3", Status: deploymodels.RunStatusSucceeded}, refusedRun}, ""},
		{"no run", nil, ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectService := newTestProjectService(newStatusTestStore(t))
			runQueryService := statusFakeRunQueryService{runs: testCase.runs}

			text := runCommandForTest(t, sharedcommands.NewStatusCommandWithRuns(projectService, runQueryService), "")
			asJSON := runCommandForTest(t, sharedcommands.NewStatusCommandWithRuns(projectService, runQueryService), "", "--json")

			if testCase.expectedLine == "" && (strings.Contains(text.Stdout, "Stopped:") || strings.Contains(asJSON.Stdout, "stopped_run")) {
				t.Errorf("text = %q, JSON = %s; want no stopped run", text.Stdout, asJSON.Stdout)
			}
			if testCase.expectedLine != "" && (!strings.HasSuffix(text.Stdout, testCase.expectedLine) || !strings.Contains(asJSON.Stdout, `"reason": "the signed contract is for n8n"`)) {
				t.Errorf("text = %q, JSON = %s; want %q and its reason", text.Stdout, asJSON.Stdout, testCase.expectedLine)
			}
		})
	}
}

// F03: a run index that cannot be read (one torn line) never hides the project's status. The status is shown, and it
// says that the runs could not be read and why; it does not claim there is no stopped run.
func TestStatusShowsTheProjectAndSaysThatTheRunIndexCannotBeRead(t *testing.T) {
	readError := errors.New("permission denied")
	command := func() *cobra.Command {
		return sharedcommands.NewStatusCommandWithRuns(newTestProjectService(newStatusTestStore(t)), statusFakeRunQueryService{err: readError})
	}

	text := runCommandForTest(t, command(), "")
	asJSON := runCommandForTest(t, command(), "", "--json")

	if text.ExitCode != 0 || !strings.Contains(text.Stdout, "PHASE") || !strings.Contains(text.Stdout, "Runs:") || !strings.Contains(text.Stdout, "could not be read: "+readError.Error()) {
		t.Errorf("exit = %d, stdout = %q, stderr = %q; want the status and the notice", text.ExitCode, text.Stdout, text.Stderr)
	}
	if asJSON.ExitCode != 0 || !strings.Contains(asJSON.Stdout, `"runs_error": "permission denied"`) {
		t.Errorf("exit = %d, JSON = %s; want runs_error", asJSON.ExitCode, asJSON.Stdout)
	}
}

// fakeFrameworkNotice returns a fixed framework notice.
type fakeFrameworkNotice string

func (notice fakeFrameworkNotice) FrameworkNotice() string { return string(notice) }

// D62, D63: status shows one line when config.json does not agree with the signed framework, in text and in JSON, and
// no line when everything agrees.
func TestStatusShowsTheFrameworkNoticeOnlyWhenConfigDisagrees(t *testing.T) {
	const notice = "Framework  typescript (signed) · config.json says python, used only after you sign again"
	command := func(text string) *cobra.Command {
		return sharedcommands.NewStatusCommandWithFramework(newTestProjectService(newStatusTestStore(t)), nil, fakeFrameworkNotice(text))
	}

	text := runCommandForTest(t, command(notice), "")
	asJSON := runCommandForTest(t, command(notice), "", "--json")
	agreeing := runCommandForTest(t, command(""), "")
	agreeingJSON := runCommandForTest(t, command(""), "", "--json")

	if !strings.Contains(text.Stdout, notice+"\n") || !strings.Contains(asJSON.Stdout, `"framework_notice": "`+notice+`"`) {
		t.Errorf("text = %q, JSON = %s; want the notice", text.Stdout, asJSON.Stdout)
	}
	if strings.Contains(agreeing.Stdout, "Framework  ") || strings.Contains(agreeingJSON.Stdout, "framework_notice") {
		t.Errorf("text = %q, JSON = %s; want no notice", agreeing.Stdout, agreeingJSON.Stdout)
	}
}
