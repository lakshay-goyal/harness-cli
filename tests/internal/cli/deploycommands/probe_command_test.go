package deploycommands_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	deploycommands "harness_cli/internal/cli/deploycommands"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
)

// The printed "Record:" path must be where the repository really saves the record: the repository is the source of truth.
func TestProbeRecordPathMatchesWhereTheRepositorySavesTheRecord(t *testing.T) {
	runID := "run-20261128T090000-0a1b2c"
	liveProbeRepository := deployrepositories.NewLiveProbeRepository(storage.NewMemoryFileStore())

	printedPath := deploycommands.ProbeRecordPath(runID)

	if printedPath != liveProbeRepository.LiveProbePath(runID) {
		t.Errorf("expected %q, the repository's path, got %q", liveProbeRepository.LiveProbePath(runID), printedPath)
	}
}

// T25 (R25; spec E04, E06; §4.9, §4.10; finder E53, E54): forge probe calls ProbeLive once with trigger manual and the
// --node ids in order, prints the §4.10 text or one LiveProbeDTO, prints the result before exit 6, and passes every
// other error through; bad input is exit 2 with no service call.
func TestProbeCommandPrintsResultAndExitCodes(t *testing.T) {
	t.Run("passed text", func(t *testing.T) {
		service := &probeCommandFakeLiveProbeService{record: probeCommandPassedRecord()}

		result := clitest.RunCommand(t, deploycommands.NewProbeCommand(service), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != probeCommandPassedText {
			t.Errorf("expected exit 0 and\n%s\ngot exit %d and\n%s\n(stderr %q)", probeCommandPassedText, result.ExitCode, result.Stdout, result.Stderr)
		}
		if !reflect.DeepEqual(service.liveRequests, []requests.ProbeRequest{{Trigger: deploymodels.LiveProbeTriggerManual, NodeIDs: []string{}}}) &&
			!reflect.DeepEqual(service.liveRequests, []requests.ProbeRequest{{Trigger: deploymodels.LiveProbeTriggerManual}}) {
			t.Errorf("expected one ProbeLive with trigger manual and no node, got %+v", service.liveRequests)
		}
	})

	t.Run("failed prints the block first, then exit 6", func(t *testing.T) {
		probeError := deployerrors.NewErrLiveProbeFailed(probeCommandRunID, deploymodels.LiveProbeStatusFailed, []string{"fetch_mentions scope_missing (unauthorized 403)"})
		service := &probeCommandFakeLiveProbeService{record: probeCommandFailedRecord(), err: probeError}

		result := clitest.RunCommand(t, deploycommands.NewProbeCommand(service), "", "--node", "next_post", "--node", "fetch_mentions")

		if result.Stdout != probeCommandFailedText {
			t.Errorf("expected the §4.10 text exactly\n%s\ngot\n%s", probeCommandFailedText, result.Stdout)
		}
		if result.ExitCode != sharederrors.ExitCodeCheckFailed || !strings.Contains(result.Stderr, "did not pass") {
			t.Errorf("expected exit 6 with the error on stderr, got %d and %q", result.ExitCode, result.Stderr)
		}
		if len(service.liveRequests) != 1 || !reflect.DeepEqual(service.liveRequests[0].NodeIDs, []string{"next_post", "fetch_mentions"}) {
			t.Errorf("expected the --node ids in the order given, got %+v", service.liveRequests)
		}
	})

	t.Run("E04 no read node", func(t *testing.T) {
		record := probeCommandFailedRecord()
		record.Status = deploymodels.LiveProbeStatusNoReadNodes
		record.Nodes = []deploymodels.LiveProbeNodeResult{}
		service := &probeCommandFakeLiveProbeService{record: record, err: deployerrors.NewErrLiveProbeFailed(probeCommandRunID, deploymodels.LiveProbeStatusNoReadNodes, nil)}

		result := clitest.RunCommand(t, deploycommands.NewProbeCommand(service), "")

		wantText := "Live read probe run-20261209T100000-0a1b2c: no_read_nodes (no read node to probe)\n" +
			"Nothing was written. Record: probes/run-20261209T100000-0a1b2c.json\n"
		if result.Stdout != wantText || result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6 and\n%s\ngot exit %d and\n%s", wantText, result.ExitCode, result.Stdout)
		}
	})

	t.Run("--json prints one object", func(t *testing.T) {
		service := &probeCommandFakeLiveProbeService{record: probeCommandPassedRecord()}

		result := clitest.RunCommand(t, deploycommands.NewProbeCommand(service), "", "--json")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		object := deployCommandRequireOneJSONObject(t, result.Stdout)
		for _, key := range []string{"run_id", "trigger", "status", "spec_hash", "nodes", "record_path", "started_at", "finished_at"} {
			if _, found := object[key]; !found {
				t.Errorf("expected key %s in %s", key, result.Stdout)
			}
		}
		recordPath := ""
		if err := json.Unmarshal(object["record_path"], &recordPath); err != nil || recordPath != "probes/"+probeCommandRunID+".json" {
			t.Errorf("expected record_path probes/%s.json, got %q (%v)", probeCommandRunID, recordPath, err)
		}
	})

	t.Run("--json failure prints the object, then exit 6", func(t *testing.T) {
		probeError := deployerrors.NewErrLiveProbeFailed(probeCommandRunID, deploymodels.LiveProbeStatusFailed, []string{"fetch_mentions scope_missing (unauthorized 403)"})
		service := &probeCommandFakeLiveProbeService{record: probeCommandFailedRecord(), err: probeError}

		result := clitest.RunCommand(t, deploycommands.NewProbeCommand(service), "", "--json")

		deployCommandRequireOneJSONObject(t, result.Stdout)
		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
	})

	badInputCases := []struct {
		name      string
		arguments []string
	}{
		{name: "--node Bad", arguments: []string{"--node", "Bad"}},
		{name: "finder E54 --node a --node a", arguments: []string{"--node", "next_post", "--node", "next_post"}},
		{name: "finder E53 an extra argument", arguments: []string{"next_post"}},
		{name: "an unknown flag", arguments: []string{"--verbose"}},
	}
	for _, badInputCase := range badInputCases {
		t.Run(badInputCase.name+" is exit 2 with no service call", func(t *testing.T) {
			service := &probeCommandFakeLiveProbeService{record: probeCommandPassedRecord()}

			result := clitest.RunCommand(t, deploycommands.NewProbeCommand(service), "", badInputCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput || result.Stdout != "" || service.calls() != 0 {
				t.Errorf("expected exit 2, no stdout and no call, got %d, %q and %d calls", result.ExitCode, result.Stdout, service.calls())
			}
		})
	}

	serviceErrorCases := []struct {
		name         string
		err          error
		wantExitCode int
	}{
		{name: "a missing secret", err: deployerrors.NewErrLiveProbeSecretMissing([]string{"X_API_TOKEN"}), wantExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "no connectors.json", err: deployerrors.NewErrLiveProbeConnectorsNotFound("/Users/ana/x-poster/connectors.json"), wantExitCode: sharederrors.ExitCodeNotFound},
		{name: "cancelled", err: deployerrors.NewErrLiveProbeCancelled(probeCommandRunID), wantExitCode: sharederrors.ExitCodeCancelled},
		{name: "a node in the spec that is not a read node", err: sharederrors.NewErrInvalidInput("node", `node "publish" has effects external_write; the live read probe runs read nodes only`), wantExitCode: sharederrors.ExitCodeInvalidInput},
	}
	for _, serviceErrorCase := range serviceErrorCases {
		t.Run(serviceErrorCase.name+" passes its exit code through", func(t *testing.T) {
			service := &probeCommandFakeLiveProbeService{err: serviceErrorCase.err}

			result := clitest.RunCommand(t, deploycommands.NewProbeCommand(service), "")

			if result.ExitCode != serviceErrorCase.wantExitCode || result.Stdout != "" {
				t.Errorf("expected exit %d and no stdout, got %d and %q", serviceErrorCase.wantExitCode, result.ExitCode, result.Stdout)
			}
			if !strings.Contains(result.Stderr, serviceErrorCase.err.Error()) {
				t.Errorf("expected the error on stderr, got %q", result.Stderr)
			}
		})
	}
}
