package deploy_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The three runs of the run query fixture, oldest first.
const (
	deployQueryOldRunID    = "run-20261128T070000-111111"
	deployQueryMiddleRunID = "run-20261128T080000-222222"
	deployQueryNewRunID    = "run-20261128T085000-333333"
)

// deployQueryStore holds an index where every run has a running line and a final line (written out of order), plus
// run.json, a trace and an output with a secret for the middle run.
func deployQueryStore(t *testing.T) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	runRepository := deployrepositories.NewRunRepository(fileStore)
	lines := []struct {
		runID     string
		status    string
		startedAt time.Time
	}{
		{runID: deployQueryOldRunID, status: deploymodels.RunStatusRunning, startedAt: time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC)},
		{runID: deployQueryNewRunID, status: deploymodels.RunStatusRunning, startedAt: time.Date(2026, 11, 28, 8, 50, 0, 0, time.UTC)},
		{runID: deployQueryMiddleRunID, status: deploymodels.RunStatusRunning, startedAt: time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)},
		{runID: deployQueryOldRunID, status: deploymodels.RunStatusSucceeded, startedAt: time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC)},
		{runID: deployQueryMiddleRunID, status: deploymodels.RunStatusFailed, startedAt: time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)},
	}
	for _, line := range lines {
		entry := deploymodels.RunIndexEntry{SchemaVersion: 1, RunID: line.runID, Status: line.status, Trigger: deploymodels.RunTriggerSchedule,
			StartedAt: line.startedAt, RecordedAt: line.startedAt}
		if err := runRepository.AppendRunIndexEntry(entry); err != nil {
			t.Fatalf("could not write the index: %v", err)
		}
	}
	middleFolder := "runs/" + deployQueryMiddleRunID + "/"
	files := map[string]string{
		middleFolder + "run.json": `{"schema_version":1,"run_id":"` + deployQueryMiddleRunID + `","version":"1.0.0","spec_hash":"9f2c","mode":"live","status":"failed","started_at":"2026-11-28T08:00:00.000Z"}`,
		middleFolder + "trace.jsonl": `{"schema_version":1,"run_id":"` + deployQueryMiddleRunID + `","node_id":"draft","started_at":"2026-11-28T08:00:01.000Z","latency_ms":1840,"output":{"text":"` +
			deployTestSecretValue + `"},"cost_usd":0.0123,"version":"1.0.0","status":"ok"}` + "\n",
		middleFolder + "output.log": "=== schedule attempt at 2026-11-28T08:00:00Z (exit 1) ===\nkey " + deployTestSecretValue + "\n",
	}
	for path, content := range files {
		if err := fileStore.WriteFile(path, []byte(content)); err != nil {
			t.Fatalf("could not write %s: %v", path, err)
		}
	}
	return fileStore
}

// deployNewRunQueryService builds the real run query service on the store.
func deployNewRunQueryService(t *testing.T, fileStore types.FileStore) types.RunQueryService {
	t.Helper()
	return deploy.NewRunQueryService(deployrepositories.NewRunRepository(fileStore), deployFakeSecretScanner{}, testutil.NewCostServiceWithPrices(t, deployQueryPrices()), testutil.DiscardLogger())
}

// T41 (R32, R33, R29, D14; E42; finder E43): runs lists the latest line of each run, newest started_at first, at most
// limit (1–1000, else field limit); the log holds the run's index lines, run.json, spans and output, with span outputs
// and output redacted; an unknown run is ErrRunNotFound (exit 3) and a bad id is field run_id.
func TestRunQueryServiceListsLatestEntriesAndBuildsLogs(t *testing.T) {
	runQueryService := deployNewRunQueryService(t, deployQueryStore(t))

	t.Run("latest per run, newest first", func(t *testing.T) {
		runs, err := runQueryService.ListRuns(deploy.DefaultRunListLimit)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(runs) != 3 || runs[0].RunID != deployQueryNewRunID || runs[1].RunID != deployQueryMiddleRunID || runs[2].RunID != deployQueryOldRunID {
			t.Fatalf("expected new, middle, old, got %+v", runs)
		}
		if runs[0].Status != deploymodels.RunStatusRunning || runs[1].Status != deploymodels.RunStatusFailed || runs[2].Status != deploymodels.RunStatusSucceeded {
			t.Errorf("expected the latest status of each run, got %+v", runs)
		}
		if deploy.DefaultRunListLimit != 20 || deploy.MaxRunListLimit != 1000 {
			t.Errorf("expected limits 20 and 1000, got %d and %d", deploy.DefaultRunListLimit, deploy.MaxRunListLimit)
		}
	})

	t.Run("limit", func(t *testing.T) {
		runs, err := runQueryService.ListRuns(2)
		maxRuns, maxError := runQueryService.ListRuns(deploy.MaxRunListLimit)

		if err != nil || len(runs) != 2 || runs[0].RunID != deployQueryNewRunID {
			t.Errorf("expected the two newest runs, got %+v (%v)", runs, err)
		}
		if maxError != nil || len(maxRuns) != 3 {
			t.Errorf("expected 1000 to be allowed, got %v", maxError)
		}
	})

	for _, badLimit := range []int{0, -1, 1001} {
		_, err := runQueryService.ListRuns(badLimit)

		deployRequireInvalidField(t, err, "limit")
	}

	t.Run("no index", func(t *testing.T) {
		runs, err := deployNewRunQueryService(t, storage.NewMemoryFileStore()).ListRuns(deploy.DefaultRunListLimit)

		if err != nil || len(runs) != 0 {
			t.Errorf("expected no runs and no error, got %v (%v)", runs, err)
		}
	})

	t.Run("log", func(t *testing.T) {
		runLog, err := runQueryService.GetRunLog(deployQueryMiddleRunID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if runLog.RunID != deployQueryMiddleRunID || len(runLog.Entries) != 2 || runLog.Record == nil || runLog.Record.Version != "1.0.0" {
			t.Errorf("expected two index lines and run.json, got %+v", runLog)
		}
		if len(runLog.Spans) != 1 || runLog.Spans[0].NodeID != "draft" || strings.Contains(string(runLog.Spans[0].Output), deployTestSecretValue) {
			t.Errorf("expected one redacted span, got %+v", runLog.Spans)
		}
		if strings.Contains(runLog.Output, deployTestSecretValue) || !strings.Contains(runLog.Output, sharedmodels.SecretRedactionMarker) {
			t.Errorf("expected the output redacted, got %q", runLog.Output)
		}
	})

	t.Run("index only", func(t *testing.T) {
		runLog, err := runQueryService.GetRunLog(deployQueryNewRunID)

		if err != nil || runLog.Record != nil || len(runLog.Entries) != 1 || runLog.Output != "" {
			t.Errorf("expected a log from the index alone, got %+v (%v)", runLog, err)
		}
	})

	t.Run("unknown run", func(t *testing.T) {
		_, err := runQueryService.GetRunLog("run-20261128T060000-999999")

		var notFoundError *deployerrors.ErrRunNotFound
		if !errors.As(err, &notFoundError) {
			t.Fatalf("expected ErrRunNotFound, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeNotFound)
	})

	t.Run("bad run id", func(t *testing.T) {
		_, err := runQueryService.GetRunLog("../state")

		deployRequireInvalidField(t, err, "run_id")
	})

	t.Run("corrupt index (E41)", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile("deploy/runs.jsonl", []byte("{\n")); err != nil {
			t.Fatalf("could not write the index: %v", err)
		}

		_, err := deployNewRunQueryService(t, fileStore).ListRuns(deploy.DefaultRunListLimit)

		var corruptError *deployerrors.ErrDeployFileCorrupt
		if !errors.As(err, &corruptError) {
			t.Fatalf("expected ErrDeployFileCorrupt, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	})
}

// deployQueryPrices knows one model: $1 per million input tokens and $2 per million output tokens.
func deployQueryPrices() testutil.FakeModelPrices {
	return testutil.FakeModelPrices{"cheap/model": {Model: "cheap/model", InputPerMillionUSD: 1, OutputPerMillionUSD: 2, Source: types.CostSourceOpenRouterListPrice}}
}

// D40: `forge logs` shows the dollars of a span whose model has a price, not "unknown".
func TestGetRunLogPricesTheModelCallsOfASpan(t *testing.T) {
	fileStore := deployQueryStore(t)
	span := `{"schema_version":1,"run_id":"` + deployQueryMiddleRunID + `","node_id":"draft","started_at":"2026-11-28T08:00:01.000Z","latency_ms":1840,"output":null,` +
		`"cost_usd":0,"cost_source":"unknown","tokens":30000,"model_calls":[{"model":"cheap/model","input_tokens":20000,"output_tokens":10000}],"version":"1.0.0","status":"ok"}` + "\n"
	if err := fileStore.WriteFile("runs/"+deployQueryMiddleRunID+"/trace.jsonl", []byte(span)); err != nil {
		t.Fatalf("could not write the trace: %v", err)
	}

	runLog, err := deployNewRunQueryService(t, fileStore).GetRunLog(deployQueryMiddleRunID)

	if err != nil || len(runLog.Spans) != 1 {
		t.Fatalf("expected one span, got %+v, %v", runLog, err)
	}
	if priced := runLog.Spans[0]; priced.CostUSD < 0.0399 || priced.CostUSD > 0.0401 || priced.CostSource != types.CostSourceOpenRouterListPrice {
		t.Errorf("expected $0.04 from the list, got %+v", priced)
	}
}
