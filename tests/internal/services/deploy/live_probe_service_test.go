package deploy_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// liveProbeMustReportLine builds one report line or stops the test.
func liveProbeMustReportLine(t *testing.T, runID string, status string, nodes []deploymodels.LiveProbeNodeResult) string {
	t.Helper()

	line, err := liveProbeReportLine(runID, status, nodes)
	if err != nil {
		t.Fatalf("could not build the report line: %v", err)
	}
	return line
}

// liveProbeRequireExit checks that there is an error and that it has the wanted exit code.
func liveProbeRequireExit(t *testing.T, err error, wantExitCode int) {
	t.Helper()

	if err == nil {
		t.Fatalf("expected an error with exit %d, got nil", wantExitCode)
	}
	if sharederrors.ExitCodeFor(err) != wantExitCode {
		t.Fatalf("expected exit %d, got %d (%v)", wantExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// T12 (R21; finder E37): a nil dependency, a relative folder or a timeout of 0 or less is ErrLiveProbeMisconfigured
// naming the first bad field, in LiveProbeDependencies then LiveProbeSettings order.
func TestNewLiveProbeServiceRejectsMissingDependencies(t *testing.T) {
	testCases := []struct {
		name      string
		change    func(fixture *liveProbeFixture)
		wantField string
	}{
		{name: "no spec service", change: func(f *liveProbeFixture) { f.dependencies.SpecService = nil }, wantField: "SpecService"},
		{name: "no repository", change: func(f *liveProbeFixture) { f.dependencies.LiveProbeRepository = nil }, wantField: "LiveProbeRepository"},
		{name: "no node runner", change: func(f *liveProbeFixture) { f.dependencies.NodeRunner = nil }, wantField: "NodeRunner"},
		{name: "no project store", change: func(f *liveProbeFixture) { f.dependencies.ProjectFileStore = nil }, wantField: "ProjectFileStore"},
		{name: "no forge store", change: func(f *liveProbeFixture) { f.dependencies.ForgeFileStore = nil }, wantField: "ForgeFileStore"},
		{name: "no secret scanner", change: func(f *liveProbeFixture) { f.dependencies.SecretScanner = nil }, wantField: "SecretScanner"},
		{name: "no environment lookup", change: func(f *liveProbeFixture) { f.dependencies.LookupEnvironment = nil }, wantField: "LookupEnvironment"},
		{name: "no logger", change: func(f *liveProbeFixture) { f.dependencies.Logger = nil }, wantField: "Logger"},
		{name: "no clock", change: func(f *liveProbeFixture) { f.dependencies.CurrentTime = nil }, wantField: "CurrentTime"},
		{name: "no random source", change: func(f *liveProbeFixture) { f.dependencies.RandomSource = nil }, wantField: "RandomSource"},
		{name: "empty forge folder", change: func(f *liveProbeFixture) { f.settings.ForgeDirectory = "" }, wantField: "ForgeDirectory"},
		{name: "relative forge folder", change: func(f *liveProbeFixture) { f.settings.ForgeDirectory = "x-poster/.forge" }, wantField: "ForgeDirectory"},
		{name: "empty project folder", change: func(f *liveProbeFixture) { f.settings.ProjectDirectory = "" }, wantField: "ProjectDirectory"},
		{name: "relative project folder", change: func(f *liveProbeFixture) { f.settings.ProjectDirectory = "x-poster" }, wantField: "ProjectDirectory"},
		{name: "zero timeout", change: func(f *liveProbeFixture) { f.settings.Timeout = 0 }, wantField: "Timeout"},
		{name: "negative timeout", change: func(f *liveProbeFixture) { f.settings.Timeout = -time.Second }, wantField: "Timeout"},
		{name: "finder E37 everything missing names the first field", change: func(f *liveProbeFixture) {
			f.dependencies = types.LiveProbeDependencies{}
			f.settings = types.LiveProbeSettings{}
		}, wantField: "SpecService"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			testCase.change(fixture)

			liveProbeService, err := deploy.NewLiveProbeService(fixture.dependencies, fixture.settings)

			var misconfiguredError *deployerrors.ErrLiveProbeMisconfigured
			if !errors.As(err, &misconfiguredError) || misconfiguredError.Field != testCase.wantField {
				t.Fatalf("expected ErrLiveProbeMisconfigured naming %s, got %v", testCase.wantField, err)
			}
			if liveProbeService != nil {
				t.Error("expected no service")
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || misconfiguredError.ErrorCode() != "live_probe_misconfigured" {
				t.Errorf("expected exit 1 and live_probe_misconfigured, got %d and %s", sharederrors.ExitCodeFor(err), misconfiguredError.ErrorCode())
			}
		})
	}

	t.Run("every dependency set", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)

		_, err := deploy.NewLiveProbeService(fixture.dependencies, fixture.settings)

		if err != nil {
			t.Errorf("expected a service, got %v", err)
		}
	})
}

// T13 (R13; spec E05, E06; finder E32): ProbeLive returns spec errors unchanged, and refuses unknown nodes and nodes
// that are not read nodes with ErrInvalidInput field node, before any node process starts.
func TestProbeLiveRejectsUnknownAndWriteNodesBeforeRunning(t *testing.T) {
	testCases := []struct {
		name        string
		arrange     func(t *testing.T, fixture *liveProbeFixture)
		nodeIDs     []string
		wantMessage string // "" = only the field is checked
	}{
		{name: "E05 an external_write node", nodeIDs: []string{"publish"}, wantMessage: `node "publish" has effects external_write; the live read probe runs read nodes only`},
		{name: "a write node", nodeIDs: []string{"record"}, wantMessage: `node "record" has effects write; the live read probe runs read nodes only`},
		{name: "finder E32 an llm node", nodeIDs: []string{"draft"}},
		{name: "E06 an unknown node", nodeIDs: []string{"ghost"}, wantMessage: `no node "ghost" in spec.yaml`},
		{name: "E06 a node listed twice", nodeIDs: []string{"next_post", "next_post"}},
		{name: "an unknown node after a good one", nodeIDs: []string{"next_post", "ghost"}, wantMessage: `no node "ghost" in spec.yaml`},
		{name: "finder E32 a read action with a blank uses", nodeIDs: []string{"next_post"}, arrange: func(t *testing.T, fixture *liveProbeFixture) {
			t.Helper()

			spec := loadTestdataSpec(t, "x_posting_valid.yaml")
			spec.Nodes[0].Uses = "  "
			fixture.replaceSpec(t, spec)
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			if testCase.arrange != nil {
				testCase.arrange(t, fixture)
			}

			record, err := fixture.probeLive(t, testCase.nodeIDs...)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "node" {
				t.Fatalf("expected ErrInvalidInput field node, got %v", err)
			}
			if testCase.wantMessage != "" && invalidInputError.Reason != testCase.wantMessage {
				t.Errorf("expected reason %q, got %q", testCase.wantMessage, invalidInputError.Reason)
			}
			if record != nil || len(fixture.runner.requests) != 0 || len(fixture.savedProbeFiles(t)) != 0 {
				t.Errorf("expected no record, no node process and no file, got %v, %d runs, %v", record, len(fixture.runner.requests), fixture.savedProbeFiles(t))
			}
		})
	}

	t.Run("spec errors come back unchanged", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		fixture.dependencies.SpecService = design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())

		_, err := fixture.probeLive(t)

		var notFoundError *designerrors.ErrSpecNotFound
		if !errors.As(err, &notFoundError) {
			t.Fatalf("expected ErrSpecNotFound unchanged, got %v", err)
		}
		if len(fixture.runner.requests) != 0 {
			t.Error("expected no node process")
		}
	})

	t.Run("an unreadable spec comes back as the spec service's error", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		unreadableStore := testutil.UnreadableSpecFileStore{FileStore: storage.NewMemoryFileStore()}
		specService := design.NewSpecService(designrepositories.NewSpecRepository(unreadableStore), testutil.DiscardLogger())
		fixture.dependencies.SpecService = specService
		_, wantError := specService.GetSpec(designmodels.DefaultSpecPath)

		_, err := fixture.probeLive(t)

		if err == nil || wantError == nil || err.Error() != wantError.Error() || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeFor(wantError) {
			t.Errorf("expected the GetSpec error %v unchanged, got %v", wantError, err)
		}
	})
}

// T14 (R14, R32; spec E14, E15, E16; finder E35): the entry, then connectors.json, then every secret is checked, in
// that order, before any node process; missing secret names are sorted and listed once; no value is ever shown.
func TestProbeLiveChecksEntryConnectorsAndSecretsBeforeRunning(t *testing.T) {
	t.Run("E15 no src/probe.ts is checked first", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		liveProbeDelete(t, fixture.projectStore, liveProbeTestEntryPath)
		liveProbeDelete(t, fixture.projectStore, liveProbeTestConnectorsPath)
		delete(fixture.environment, "X_API_TOKEN")

		_, err := fixture.probeLive(t)

		var entryError *deployerrors.ErrLiveProbeEntryNotFound
		if !errors.As(err, &entryError) {
			t.Fatalf("expected ErrLiveProbeEntryNotFound, got %v", err)
		}
		liveProbeRequireExit(t, err, sharederrors.ExitCodeNotFound)
		if entryError.ErrorCode() != "live_probe_entry_not_found" || !strings.Contains(err.Error(), "run forge build") {
			t.Errorf("expected live_probe_entry_not_found with the forge build hint, got %s: %v", entryError.ErrorCode(), err)
		}
		if len(fixture.runner.requests) != 0 {
			t.Error("expected no node process")
		}
	})

	t.Run("E14 no connectors.json is checked second", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		liveProbeDelete(t, fixture.projectStore, liveProbeTestConnectorsPath)
		delete(fixture.environment, "X_API_TOKEN")

		_, err := fixture.probeLive(t)

		var connectorsError *deployerrors.ErrLiveProbeConnectorsNotFound
		if !errors.As(err, &connectorsError) {
			t.Fatalf("expected ErrLiveProbeConnectorsNotFound, got %v", err)
		}
		liveProbeRequireExit(t, err, sharederrors.ExitCodeNotFound)
		if connectorsError.ErrorCode() != "live_probe_connectors_not_found" || !strings.Contains(err.Error(), "connectors.json") {
			t.Errorf("expected live_probe_connectors_not_found naming connectors.json, got %v", err)
		}
		if len(fixture.runner.requests) != 0 {
			t.Error("expected no node process")
		}
	})

	for _, failPath := range []string{liveProbeTestEntryPath, liveProbeTestConnectorsPath} {
		t.Run("a storage error while looking for "+failPath+" is exit 1", func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			fixture.dependencies.ProjectFileStore = liveProbeExistsFailingStore{FileStore: fixture.projectStore, failPath: failPath}

			_, err := fixture.probeLive(t)

			liveProbeRequireFileCheckFailure(t, fixture, err, failPath)
		})
	}

	secretCases := []struct {
		name        string
		secrets     []string // nil = keep the x-posting secrets
		environment map[string]string
		wantNames   []string
	}{
		{name: "E16 one unset", environment: map[string]string{"GOOGLE_SHEETS_TOKEN": liveProbeTestSecretValue}, wantNames: []string{"X_API_TOKEN"}},
		{name: "E16 spaces only", environment: map[string]string{"X_API_TOKEN": "   ", "GOOGLE_SHEETS_TOKEN": liveProbeTestSecretValue}, wantNames: []string{"X_API_TOKEN"}},
		{name: "finder E35 a tab and a newline only", environment: map[string]string{"X_API_TOKEN": "\t\n", "GOOGLE_SHEETS_TOKEN": liveProbeTestSecretValue}, wantNames: []string{"X_API_TOKEN"}},
		{name: "finder E35 an empty value", environment: map[string]string{"X_API_TOKEN": "", "GOOGLE_SHEETS_TOKEN": liveProbeTestSecretValue}, wantNames: []string{"X_API_TOKEN"}},
		{name: "both unset, sorted", environment: map[string]string{}, wantNames: []string{"GOOGLE_SHEETS_TOKEN", "X_API_TOKEN"}},
		{name: "finder E35 a name listed twice is named once", secrets: []string{"X_API_TOKEN", "X_API_TOKEN"}, environment: map[string]string{}, wantNames: []string{"X_API_TOKEN"}},
	}
	for _, secretCase := range secretCases {
		t.Run(secretCase.name, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			if secretCase.secrets != nil {
				spec := loadTestdataSpec(t, "x_posting_valid.yaml")
				spec.Secrets = secretCase.secrets
				fixture.replaceSpec(t, spec)
			}
			fixture.environment = secretCase.environment

			_, err := fixture.probeLive(t)

			var secretError *deployerrors.ErrLiveProbeSecretMissing
			if !errors.As(err, &secretError) {
				t.Fatalf("expected ErrLiveProbeSecretMissing, got %v", err)
			}
			liveProbeRequireExit(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if !reflect.DeepEqual(secretError.Names, secretCase.wantNames) || secretError.ErrorCode() != "live_probe_secret_missing" {
				t.Errorf("expected names %v, got %v (%s)", secretCase.wantNames, secretError.Names, secretError.ErrorCode())
			}
			for _, name := range secretCase.wantNames {
				if !strings.Contains(err.Error(), name) {
					t.Errorf("expected the message to name %s, got %q", name, err.Error())
				}
			}
			if strings.Contains(err.Error(), liveProbeTestSecretValue) || strings.Contains(fixture.logBuffer.String(), liveProbeTestSecretValue) {
				t.Error("a present secret's value must appear in no error and no log line")
			}
			if len(fixture.runner.requests) != 0 || len(fixture.savedProbeFiles(t)) != 0 {
				t.Error("expected no node process and no record")
			}
		})
	}

	t.Run("finder E35 a spec with no secrets needs none", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		spec := loadTestdataSpec(t, "x_posting_valid.yaml")
		spec.Secrets = nil
		fixture.replaceSpec(t, spec)
		fixture.environment = map[string]string{}

		_, err := fixture.probeLive(t)

		if err != nil || len(fixture.runner.requests) != 1 {
			t.Errorf("expected one probe run and no error, got %d runs and %v", len(fixture.runner.requests), err)
		}
	})
}

// liveProbeRequireFileCheckFailure checks that a failed existence check is ErrCheckingLiveProbeFile (exit 1, D17)
// naming the path and wrapping the storage error, that it was logged at Error, and that no node process started.
func liveProbeRequireFileCheckFailure(t *testing.T, fixture *liveProbeFixture, err error, wantPath string) {
	t.Helper()

	var checkError *deployerrors.ErrCheckingLiveProbeFile
	if !errors.As(err, &checkError) || checkError.Path != wantPath {
		t.Fatalf("expected ErrCheckingLiveProbeFile for %s, got %v", wantPath, err)
	}
	liveProbeRequireExit(t, err, sharederrors.ExitCodeInternalError)
	if !errors.Is(err, testutil.ErrDiskFull) || checkError.ErrorCode() != "live_probe_file_check_failed" {
		t.Errorf("expected live_probe_file_check_failed wrapping the storage error, got %s: %v", checkError.ErrorCode(), err)
	}
	if len(liveProbeLogLines(fixture.logBuffer.String(), "level=ERROR")) == 0 {
		t.Error("expected an Error log line")
	}
	if len(fixture.runner.requests) != 0 || len(fixture.savedProbeFiles(t)) != 0 {
		t.Error("expected no node process and no record")
	}
}

// liveProbeDelete removes one file or stops the test.
func liveProbeDelete(t *testing.T, fileStore types.FileStore, filePath string) {
	t.Helper()

	if err := fileStore.DeleteFile(filePath); err != nil {
		t.Fatalf("could not delete %s: %v", filePath, err)
	}
}

// T15 (R15; finder E36): node runs src/probe.ts in the absolute project folder with the run id, the live project as
// connectors folder (one argument even with spaces) and --node per requested id in request order, with Forge's
// environment and the configured timeout.
func TestProbeLiveRunsProbeEntryWithRunIDAndConnectorsFolder(t *testing.T) {
	testCases := []struct {
		name             string
		projectDirectory string
		nodeIDs          []string
		wantNodeFlags    []string
	}{
		{name: "every read node", projectDirectory: liveProbeTestProjectDirectory, nodeIDs: nil, wantNodeFlags: []string{}},
		{name: "request order, not spec order", projectDirectory: liveProbeTestProjectDirectory, nodeIDs: []string{"fetch_mentions", "next_post"}, wantNodeFlags: []string{"--node", "fetch_mentions", "--node", "next_post"}},
		{name: "finder E36 a project folder with spaces", projectDirectory: "/Users/ana/my projects/x-poster", nodeIDs: []string{"next_post"}, wantNodeFlags: []string{"--node", "next_post"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			fixture.replaceSpec(t, liveProbeSpecWithMentions(t))
			fixture.settings.ProjectDirectory = testCase.projectDirectory
			fixture.runner.reportNodes = []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", "google-sheets", "read_rows")}

			_, err := fixture.probeLive(t, testCase.nodeIDs...)

			if err != nil {
				t.Fatalf("expected a passed probe, got %v", err)
			}
			if len(fixture.runner.requests) != 1 {
				t.Fatalf("expected one node run, got %d", len(fixture.runner.requests))
			}
			request := fixture.runner.requests[0]
			wantArguments := append([]string{"src/probe.ts", "--run-id", liveProbeTestRunID, "--connectors-from", testCase.projectDirectory}, testCase.wantNodeFlags...)
			if !reflect.DeepEqual(request.Arguments, wantArguments) {
				t.Errorf("expected arguments %q, got %q", wantArguments, request.Arguments)
			}
			if request.Directory != testCase.projectDirectory || request.Environment != nil || request.Timeout != liveProbeTestTimeout {
				t.Errorf("expected directory %s, nil environment and %v, got %s, %v and %v", testCase.projectDirectory, liveProbeTestTimeout, request.Directory, request.Environment, request.Timeout)
			}
			if !regexp.MustCompile(deploy.LiveRunIDPattern).MatchString(liveProbeArgumentAfter(request.Arguments, "--run-id")) {
				t.Errorf("expected a run id matching %s, got %q", deploy.LiveRunIDPattern, liveProbeArgumentAfter(request.Arguments, "--run-id"))
			}
		})
	}
}

// T17 (R16; spec E19, E20; finder E46): a timeout is timed_out (exit 9), a cancelled context is ErrLiveProbeCancelled
// (exit 10) even when the runner reports a deadline, and any other start error is node_not_started keeping the cause;
// none of them saves a record.
func TestProbeLiveMapsRunnerErrorsToTypedErrors(t *testing.T) {
	startError := errors.New("exec: node: not found")
	testCases := []struct {
		name          string
		runnerError   error
		cancel        bool
		wantCancelled bool
		wantReason    string
	}{
		{name: "E19 the runner timed out", runnerError: fmt.Errorf("run node: %w", context.DeadlineExceeded), wantReason: "timed_out"},
		{name: "E20 the user pressed Ctrl-C", runnerError: context.Canceled, cancel: true, wantCancelled: true},
		{name: "finder E46 cancelled while the runner reports a deadline", runnerError: context.DeadlineExceeded, cancel: true, wantCancelled: true},
		{name: "node could not start", runnerError: startError, wantReason: "node_not_started"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			fixture.runner.err = testCase.runnerError
			if testCase.cancel {
				fixture.runner.beforeAnswer = cancel
			}

			record, err := fixture.service(t).ProbeLive(ctx, liveProbeManualRequest())

			if record != nil || len(fixture.savedProbeFiles(t)) != 0 {
				t.Errorf("expected no record, got %+v and %v", record, fixture.savedProbeFiles(t))
			}
			if testCase.wantCancelled {
				var cancelledError *deployerrors.ErrLiveProbeCancelled
				if !errors.As(err, &cancelledError) || cancelledError.RunID != liveProbeTestRunID {
					t.Fatalf("expected ErrLiveProbeCancelled for %s, got %v", liveProbeTestRunID, err)
				}
				liveProbeRequireExit(t, err, sharederrors.ExitCodeCancelled)
				return
			}
			var runError *deployerrors.ErrLiveProbeRunFailed
			if !errors.As(err, &runError) || runError.Reason != testCase.wantReason {
				t.Fatalf("expected ErrLiveProbeRunFailed %s, got %v", testCase.wantReason, err)
			}
			liveProbeRequireExit(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if !errors.Is(err, testCase.runnerError) || errors.Unwrap(runError) == nil {
				t.Errorf("expected the runner error kept as the cause, got %v", err)
			}
		})
	}
}

// liveProbeManualRequest is `forge probe` with no --node.
func liveProbeManualRequest() requests.ProbeRequest {
	return requests.ProbeRequest{Trigger: deploymodels.LiveProbeTriggerManual}
}

// T18 (R17, R18; finder E52, E65): an accepted report is saved with the clock's times; passed returns no error, every
// other status returns the record and ErrLiveProbeFailed (exit 6) listing at most 10 problems.
func TestProbeLiveSavesRecordAndFailsUnlessPassed(t *testing.T) {
	elevenErrors := []deploymodels.LiveProbeNodeResult{}
	for index := 1; index <= 11; index++ {
		elevenErrors = append(elevenErrors, liveProbeFailedNode(fmt.Sprintf("node_%02d", index), deploymodels.LiveProbeNodeError, "connector_error", 0))
	}
	testCases := []struct {
		name         string
		status       string
		nodes        []deploymodels.LiveProbeNodeResult
		exitCode     int
		wantFailed   bool
		wantContains []string
		wantMissing  []string
	}{
		{name: "passed", status: deploymodels.LiveProbeStatusPassed, nodes: []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", "google-sheets", "read_rows")}},
		{name: "failed", status: deploymodels.LiveProbeStatusFailed, exitCode: 1, wantFailed: true,
			nodes:        []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", "google-sheets", "read_rows"), liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeScopeMissing, "unauthorized", 403)},
			wantContains: []string{liveProbeTestRunID, "did not pass (failed)", "fetch_mentions scope_missing (unauthorized 403)", "nothing was written"},
			wantMissing:  []string{"next_post ok"}},
		{name: "finder E52 a problem without http status omits it", status: deploymodels.LiveProbeStatusFailed, exitCode: 1, wantFailed: true,
			nodes:        []deploymodels.LiveProbeNodeResult{liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeError, "timeout", 0)},
			wantContains: []string{"fetch_mentions error (timeout)"}},
		{name: "incomplete", status: deploymodels.LiveProbeStatusIncomplete, exitCode: 1, wantFailed: true,
			nodes:        []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", "google-sheets", "read_rows"), liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeSkipped, "missing_input", 0)},
			wantContains: []string{"did not pass (incomplete)", "fetch_mentions skipped (missing_input)"}},
		{name: "no_read_nodes", status: deploymodels.LiveProbeStatusNoReadNodes, exitCode: 1, wantFailed: true, nodes: []deploymodels.LiveProbeNodeResult{},
			wantContains: []string{"found no read node to probe; nothing was confirmed"}},
		{name: "11 problems", status: deploymodels.LiveProbeStatusFailed, exitCode: 1, wantFailed: true, nodes: elevenErrors,
			wantContains: []string{"node_01 error (connector_error)", "node_10 error (connector_error)", "… and 1 more"},
			wantMissing:  []string{"node_11"}},
		{name: "finder E52 exactly 10 problems", status: deploymodels.LiveProbeStatusFailed, exitCode: 1, wantFailed: true, nodes: elevenErrors[:10],
			wantContains: []string{"node_10 error (connector_error)"},
			wantMissing:  []string{"more"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			fixture.runner.reportStatus = testCase.status
			fixture.runner.reportNodes = testCase.nodes
			fixture.runner.exitCode = testCase.exitCode

			record, err := fixture.probeLive(t)

			if record == nil {
				t.Fatalf("expected the record back, got nil and %v", err)
			}
			savedRecord, findError := deployrepositories.NewLiveProbeRepository(fixture.forgeStore).FindLiveProbe(liveProbeTestRunID)
			if findError != nil || !reflect.DeepEqual(savedRecord, record) {
				t.Errorf("expected the returned record saved as probes/%s.json, got %+v (%v)", liveProbeTestRunID, savedRecord, findError)
			}
			wantRecord := &deploymodels.LiveProbeRecord{
				SchemaVersion: 1, RunID: liveProbeTestRunID, Trigger: deploymodels.LiveProbeTriggerManual, ProjectDirectory: ".",
				SpecHash: liveProbeTestSpecHash, Version: liveProbeTestVersion, Status: testCase.status, Nodes: testCase.nodes,
				StartedAt: testutil.FixedTime, FinishedAt: testutil.FixedTime,
			}
			if !reflect.DeepEqual(record, wantRecord) {
				t.Errorf("expected record\n%+v\ngot\n%+v", wantRecord, record)
			}
			if !testCase.wantFailed {
				if err != nil {
					t.Errorf("expected no error for passed, got %v", err)
				}
				return
			}
			var failedError *deployerrors.ErrLiveProbeFailed
			if !errors.As(err, &failedError) || failedError.RunID != liveProbeTestRunID || failedError.Status != testCase.status {
				t.Fatalf("expected ErrLiveProbeFailed %s %s, got %v", liveProbeTestRunID, testCase.status, err)
			}
			liveProbeRequireExit(t, err, sharederrors.ExitCodeCheckFailed)
			if failedError.ErrorCode() != "live_probe_failed" {
				t.Errorf("expected live_probe_failed, got %s", failedError.ErrorCode())
			}
			for _, wanted := range testCase.wantContains {
				if !strings.Contains(err.Error(), wanted) {
					t.Errorf("expected %q in %q", wanted, err.Error())
				}
			}
			for _, unwanted := range testCase.wantMissing {
				if strings.Contains(err.Error(), unwanted) {
					t.Errorf("expected no %q in %q", unwanted, err.Error())
				}
			}
		})
	}

	t.Run("finder E65 the times come from CurrentTime, in UTC, finish not before start", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		berlin := time.FixedZone("CET", 60*60)
		clock := &updateSteppingClock{next: time.Date(2026, 12, 9, 11, 0, 0, 0, berlin), step: time.Second}
		fixture.dependencies.CurrentTime = clock.Now

		record, err := fixture.probeLive(t)

		if err != nil || record == nil {
			t.Fatalf("expected a passed probe, got %v", err)
		}
		if record.FinishedAt.Before(record.StartedAt) || record.StartedAt.Before(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)) {
			t.Errorf("expected clock times with finish not before start, got %v and %v", record.StartedAt, record.FinishedAt)
		}
		if record.StartedAt.Location() != time.UTC || record.FinishedAt.Location() != time.UTC {
			t.Errorf("expected UTC times, got %v and %v", record.StartedAt.Location(), record.FinishedAt.Location())
		}
	})
}

// T19 (R17; spec E21; finder E48): a failed save is logged and returns ErrSavingLiveProbe (exit 1) keeping the cause;
// no record is left behind.
func TestProbeLiveReturnsSavingErrorWhenStorageFails(t *testing.T) {
	fixture := newLiveProbeFixture(t)
	fixture.dependencies.LiveProbeRepository = deployrepositories.NewLiveProbeRepository(testutil.FailingFileStore{})

	record, err := fixture.probeLive(t)

	var savingError *deployerrors.ErrSavingLiveProbe
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingLiveProbe wrapping the disk error, got %v", err)
	}
	liveProbeRequireExit(t, err, sharederrors.ExitCodeInternalError)
	if savingError.ErrorCode() != "live_probe_save_failed" {
		t.Errorf("expected live_probe_save_failed, got %s", savingError.ErrorCode())
	}
	if record != nil {
		t.Errorf("expected no record when nothing was saved, got %+v", record)
	}
	if len(fixture.savedProbeFiles(t)) != 0 {
		t.Errorf("expected no probe file, got %v", fixture.savedProbeFiles(t))
	}
	if len(liveProbeLogLines(fixture.logBuffer.String(), "level=ERROR")) == 0 {
		t.Errorf("expected an Error log line, got:\n%s", fixture.logBuffer.String())
	}
}

// T20 (R20; spec E30; finder E61, E67): ProbeWorkspace checks src/probe.ts in the Forge store under the workspace,
// runs node in <FORGE_DIR>/<workspace> with the live project as connectors folder and the target's nodes and secrets,
// and refuses a workspace folder that is not local.
func TestProbeWorkspaceProbesCandidateWithLiveConnectors(t *testing.T) {
	workspaceTarget := func(workspaceDirectory string) deploymodels.LiveProbeTarget {
		return deploymodels.LiveProbeTarget{
			Trigger: deploymodels.LiveProbeTriggerUpdate, TriggerDetail: "upd-20261128T090000-0a1b2c", WorkspaceProjectDirectory: workspaceDirectory,
			NodeIDs: []string{"next_post"}, SecretNames: []string{"X_API_TOKEN"},
		}
	}

	for _, workspaceDirectory := range []string{liveProbeTestWorkspace, "updates/current/candidate project/project"} {
		t.Run("probes "+workspaceDirectory, func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			liveProbeDelete(t, fixture.projectStore, liveProbeTestEntryPath)
			liveProbeWrite(t, fixture.forgeStore, workspaceDirectory+"/src/probe.ts", "// candidate probe entry")

			record, err := fixture.service(t).ProbeWorkspace(context.Background(), workspaceTarget(workspaceDirectory))

			if err != nil || record == nil {
				t.Fatalf("expected a passed workspace probe, got %+v and %v", record, err)
			}
			if len(fixture.runner.requests) != 1 {
				t.Fatalf("expected one node run, got %d", len(fixture.runner.requests))
			}
			request := fixture.runner.requests[0]
			wantDirectory := filepath.Join(liveProbeTestForgeDirectory, workspaceDirectory)
			wantArguments := []string{"src/probe.ts", "--run-id", liveProbeTestRunID, "--connectors-from", liveProbeTestProjectDirectory, "--node", "next_post"}
			if request.Directory != wantDirectory || !reflect.DeepEqual(request.Arguments, wantArguments) {
				t.Errorf("expected %s with %q, got %s with %q", wantDirectory, wantArguments, request.Directory, request.Arguments)
			}
			if record.Trigger != deploymodels.LiveProbeTriggerUpdate || record.TriggerDetail != "upd-20261128T090000-0a1b2c" || record.ProjectDirectory != workspaceDirectory {
				t.Errorf("expected an update record of %s, got %+v", workspaceDirectory, record)
			}
		})
	}

	t.Run("E67 the entry is looked up in the Forge store, not the live project", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)

		_, err := fixture.service(t).ProbeWorkspace(context.Background(), workspaceTarget(liveProbeTestWorkspace))

		var entryError *deployerrors.ErrLiveProbeEntryNotFound
		if !errors.As(err, &entryError) || len(fixture.runner.requests) != 0 {
			t.Errorf("expected ErrLiveProbeEntryNotFound and no node run, got %v and %d runs", err, len(fixture.runner.requests))
		}
	})

	t.Run("a storage error while looking for the workspace entry is exit 1", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		workspaceEntryPath := liveProbeTestWorkspace + "/src/probe.ts"
		liveProbeWrite(t, fixture.forgeStore, workspaceEntryPath, "// candidate probe entry")
		fixture.dependencies.ForgeFileStore = liveProbeExistsFailingStore{FileStore: fixture.forgeStore, failPath: workspaceEntryPath}

		_, err := fixture.service(t).ProbeWorkspace(context.Background(), workspaceTarget(liveProbeTestWorkspace))

		liveProbeRequireFileCheckFailure(t, fixture, err, workspaceEntryPath)
	})

	t.Run("the target's secret names are checked, not the spec's", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		liveProbeWrite(t, fixture.forgeStore, liveProbeTestWorkspace+"/src/probe.ts", "// candidate probe entry")
		fixture.environment = map[string]string{"X_API_TOKEN": liveProbeTestSecretValue}
		target := workspaceTarget(liveProbeTestWorkspace)
		target.SecretNames = []string{"LINKEDIN_TOKEN", "X_API_TOKEN"}

		_, err := fixture.service(t).ProbeWorkspace(context.Background(), target)

		var secretError *deployerrors.ErrLiveProbeSecretMissing
		if !errors.As(err, &secretError) || !reflect.DeepEqual(secretError.Names, []string{"LINKEDIN_TOKEN"}) {
			t.Errorf("expected ErrLiveProbeSecretMissing naming LINKEDIN_TOKEN, got %v", err)
		}
	})

	for _, badDirectory := range []string{"../outside", "/tmp/x", "", "updates/../../outside"} {
		t.Run(fmt.Sprintf("E30 workspace %q is refused", badDirectory), func(t *testing.T) {
			fixture := newLiveProbeFixture(t)

			_, err := fixture.service(t).ProbeWorkspace(context.Background(), workspaceTarget(badDirectory))

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "project_directory" {
				t.Fatalf("expected ErrInvalidInput field project_directory, got %v", err)
			}
			if len(fixture.runner.requests) != 0 || len(fixture.savedProbeFiles(t)) != 0 {
				t.Error("expected no node process and no record")
			}
		})
	}
}

// T21 (R19, R32; spec E29): Info when a probe starts and ends, Error on a bad report; the log never holds the stderr
// text of a connector, an environment value or anything a node printed.
func TestProbeLiveLogsOutcomesWithoutValues(t *testing.T) {
	t.Run("start and end", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		fixture.runner.stderr = liveProbeTestStderrMarker + " {\"email\":\"jane@example.com\"}\n"

		_, err := fixture.probeLive(t, "next_post")

		if err != nil {
			t.Fatalf("expected a passed probe, got %v", err)
		}
		logText := fixture.logBuffer.String()
		infoLines := liveProbeLogLines(logText, "level=INFO", liveProbeTestRunID)
		if len(infoLines) < 2 {
			t.Fatalf("expected Info lines at start and end with the run id, got:\n%s", logText)
		}
		if len(liveProbeLogLines(logText, "level=INFO", liveProbeTestRunID, deploymodels.LiveProbeTriggerManual)) == 0 {
			t.Errorf("expected the start line to name the trigger, got:\n%s", logText)
		}
		if len(liveProbeLogLines(logText, "level=INFO", liveProbeTestRunID, deploymodels.LiveProbeStatusPassed)) == 0 {
			t.Errorf("expected the end line to name the status, got:\n%s", logText)
		}
		for _, secret := range []string{liveProbeTestSecretValue, "sheets-token-value", liveProbeTestStderrMarker, "jane@example.com"} {
			if strings.Contains(logText, secret) {
				t.Errorf("the log must not hold %q:\n%s", secret, logText)
			}
		}
	})

	t.Run("an Error line on a bad report, without stderr text", func(t *testing.T) {
		fixture := newLiveProbeFixture(t)
		fixture.runner.stdout = "not json " + liveProbeTestStderrMarker + "\n"
		fixture.runner.stderr = liveProbeTestStderrMarker + "\n"

		_, err := fixture.probeLive(t)

		var runError *deployerrors.ErrLiveProbeRunFailed
		if !errors.As(err, &runError) {
			t.Fatalf("expected ErrLiveProbeRunFailed, got %v", err)
		}
		logText := fixture.logBuffer.String()
		if len(liveProbeLogLines(logText, "level=ERROR")) == 0 {
			t.Errorf("expected an Error line, got:\n%s", logText)
		}
		if strings.Contains(logText, liveProbeTestStderrMarker) || strings.Contains(err.Error(), liveProbeTestStderrMarker) {
			t.Errorf("node output and stderr must reach neither log nor error:\n%s\n%v", logText, err)
		}
	})
}

// T40 (R15; finder E38): when no run id can be made (the random source fails) the probe stops before any node process,
// saves nothing, logs the failure and returns a typed error.
func TestProbeLiveFailsBeforeRunningWhenNoRunIDCanBeMade(t *testing.T) {
	fixture := newLiveProbeFixture(t)
	fixture.dependencies.RandomSource = updateEmptyRandomSource{}

	record, err := fixture.probeLive(t)

	if err == nil || record != nil {
		t.Fatalf("expected an error and no record, got %+v and %v", record, err)
	}
	var errorCoder types.ErrorCoder
	if !errors.As(err, &errorCoder) || sharederrors.ExitCodeFor(err) == sharederrors.ExitCodeSuccess {
		t.Errorf("expected a typed error with a non-zero exit, got %v", err)
	}
	if len(fixture.runner.requests) != 0 || len(fixture.savedProbeFiles(t)) != 0 {
		t.Error("expected no node process and no record")
	}
	if len(liveProbeLogLines(fixture.logBuffer.String(), "level=ERROR")) == 0 {
		t.Errorf("expected an Error log line, got:\n%s", fixture.logBuffer.String())
	}
}
