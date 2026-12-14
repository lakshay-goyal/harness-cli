package deployrepositories_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	deployrepositories "harness_cli/internal/repositories/deployrepositories"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
)

// deployRunID is the run id of the run repository fixtures.
const deployRunID = "run-20261130T120002-0a1b2c"

// deployRunIndexFile is the run index the repository appends to.
const deployRunIndexFile = "deploy/runs.jsonl"

// deployRunIndexEntry returns one index entry of the fixture run with the given status.
func deployRunIndexEntry(status string) deploymodels.RunIndexEntry {
	startedAt := time.Date(2026, 11, 30, 12, 0, 2, 0, time.UTC)
	return deploymodels.RunIndexEntry{
		SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion,
		RunID:         deployRunID,
		Status:        status,
		Trigger:       deploymodels.RunTriggerSchedule,
		Canary:        true,
		StartedAt:     startedAt,
		RecordedAt:    startedAt,
	}
}

// deployRequireCorruptLine fails the test unless err is ErrDeployFileCorrupt naming the file and line.
func deployRequireCorruptLine(t *testing.T, err error, file string, lineNumber int) {
	t.Helper()

	var corruptError *deployerrors.ErrDeployFileCorrupt
	if !errors.As(err, &corruptError) {
		t.Fatalf("expected ErrDeployFileCorrupt, got %v", err)
	}
	if corruptError.File != file || corruptError.LineNumber != lineNumber {
		t.Errorf("expected %s line %d, got %s line %d", file, lineNumber, corruptError.File, corruptError.LineNumber)
	}
}

// T03 (R22, R32, R34; E41): index lines come back in file order (missing file → empty); a bad line is
// ErrDeployFileCorrupt with its line number; run.json and trace spans of S27 parse (missing → fs.ErrNotExist / empty);
// output is appended (missing → "").
func TestRunRepositoryAppendsAndReadsIndexTraceAndOutput(t *testing.T) {
	t.Run("index in file order", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := deployrepositories.NewRunRepository(fileStore)
		emptyEntries, emptyError := repository.ListRunIndexEntries()

		firstError := repository.AppendRunIndexEntry(deployRunIndexEntry(deploymodels.RunStatusRunning))
		secondError := repository.AppendRunIndexEntry(deployRunIndexEntry(deploymodels.RunStatusWaitingApproval))
		entries, listError := repository.ListRunIndexEntries()

		if emptyError != nil || len(emptyEntries) != 0 {
			t.Errorf("expected a missing index to read as empty, got %v (%v)", emptyEntries, emptyError)
		}
		if firstError != nil || secondError != nil || listError != nil {
			t.Fatalf("expected no errors, got %v %v %v", firstError, secondError, listError)
		}
		if len(entries) != 2 || entries[0].Status != deploymodels.RunStatusRunning || entries[1].Status != deploymodels.RunStatusWaitingApproval {
			t.Errorf("expected running then waiting_approval, got %+v", entries)
		}
		data, err := fileStore.ReadFile(deployRunIndexFile)
		if err != nil || strings.Count(string(data), "\n") != 2 {
			t.Errorf("expected two newline-ended lines in %s, got %q (%v)", deployRunIndexFile, data, err)
		}
	})

	t.Run("bad index line (E41)", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		goodLine := `{"schema_version":1,"run_id":"` + deployRunID + `","status":"running","trigger":"schedule","canary":true,"started_at":"2026-11-30T12:00:02Z","recorded_at":"2026-11-30T12:00:02Z"}`
		if err := fileStore.WriteFile(deployRunIndexFile, []byte(goodLine+"\n{\n")); err != nil {
			t.Fatalf("could not write the index: %v", err)
		}

		_, err := deployrepositories.NewRunRepository(fileStore).ListRunIndexEntries()

		deployRequireCorruptLine(t, err, deployRunIndexFile, 2)
	})

	t.Run("index line from a newer forge", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile(deployRunIndexFile, []byte(`{"schema_version":2,"run_id":"`+deployRunID+`"}`+"\n")); err != nil {
			t.Fatalf("could not write the index: %v", err)
		}

		_, err := deployrepositories.NewRunRepository(fileStore).ListRunIndexEntries()

		var versionError *deployerrors.ErrUnsupportedDeployFileVersion
		if !errors.As(err, &versionError) {
			t.Errorf("expected ErrUnsupportedDeployFileVersion, got %v", err)
		}
	})

	t.Run("run record and trace", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		runRecord := `{"schema_version":1,"run_id":"` + deployRunID + `","version":"1.0.0","spec_hash":"9f2c","mode":"live","status":"succeeded","started_at":"2026-11-30T12:00:02.000Z","finished_at":"2026-11-30T12:00:09.000Z"}`
		traceLines := `{"schema_version":1,"run_id":"` + deployRunID + `","node_id":"draft","started_at":"2026-11-30T12:00:03.000Z","latency_ms":1840,"inputs":{},"output":{"text":"hi"},"cost_usd":0.0123,"version":"1.0.0","status":"ok"}` + "\n" +
			`{"schema_version":1,"run_id":"` + deployRunID + `","node_id":"publish","started_at":"2026-11-30T12:00:05.000Z","latency_ms":20,"output":null,"cost_usd":0,"version":"1.0.0","status":"error","error_code":"connector_error"}` + "\n"
		if err := fileStore.WriteFile("runs/"+deployRunID+"/run.json", []byte(runRecord)); err != nil {
			t.Fatalf("could not write run.json: %v", err)
		}
		if err := fileStore.WriteFile("runs/"+deployRunID+"/trace.jsonl", []byte(traceLines)); err != nil {
			t.Fatalf("could not write trace.jsonl: %v", err)
		}
		repository := deployrepositories.NewRunRepository(fileStore)

		record, recordError := repository.FindRuntimeRunRecord(deployRunID)
		spans, spansError := repository.FindTraceSpans(deployRunID)
		_, missingRecordError := repository.FindRuntimeRunRecord("run-20261130T120002-ffffff")
		missingSpans, missingSpansError := repository.FindTraceSpans("run-20261130T120002-ffffff")

		if recordError != nil || record.Version != "1.0.0" || record.Mode != "live" || record.Status != "succeeded" {
			t.Errorf("expected the S27 run.json, got %+v (%v)", record, recordError)
		}
		if spansError != nil || len(spans) != 2 || spans[0].NodeID != "draft" || spans[0].LatencyMS != 1840 || spans[0].CostUSD != 0.0123 ||
			string(spans[0].Output) != `{"text":"hi"}` || spans[1].ErrorCode != "connector_error" {
			t.Errorf("expected two spans, got %+v (%v)", spans, spansError)
		}
		if !errors.Is(missingRecordError, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist for a missing run.json, got %v", missingRecordError)
		}
		if missingSpansError != nil || len(missingSpans) != 0 {
			t.Errorf("expected missing trace to read as empty, got %v (%v)", missingSpans, missingSpansError)
		}
	})

	t.Run("bad trace line", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		tracePath := "runs/" + deployRunID + "/trace.jsonl"
		if err := fileStore.WriteFile(tracePath, []byte(`{"schema_version":1,"node_id":"draft"}`+"\n"+`not json`+"\n")); err != nil {
			t.Fatalf("could not write the trace: %v", err)
		}

		_, err := deployrepositories.NewRunRepository(fileStore).FindTraceSpans(deployRunID)

		deployRequireCorruptLine(t, err, tracePath, 2)
	})

	t.Run("output appended", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := deployrepositories.NewRunRepository(fileStore)
		emptyOutput, emptyError := repository.FindRunOutput(deployRunID)

		firstError := repository.AppendRunOutput(deployRunID, "=== manual attempt at 2026-11-30T12:00:02Z (exit 3) ===\nfirst\n")
		secondError := repository.AppendRunOutput(deployRunID, "=== resume attempt at 2026-11-30T12:05:00Z (exit 0) ===\nsecond\n")
		output, outputError := repository.FindRunOutput(deployRunID)

		if emptyError != nil || emptyOutput != "" {
			t.Errorf("expected a missing output to read as \"\", got %q (%v)", emptyOutput, emptyError)
		}
		if firstError != nil || secondError != nil || outputError != nil {
			t.Fatalf("expected no errors, got %v %v %v", firstError, secondError, outputError)
		}
		if !strings.HasPrefix(output, "=== manual attempt") || !strings.HasSuffix(output, "second\n") {
			t.Errorf("expected both attempts in order, got %q", output)
		}
		exists, err := fileStore.FileExists("runs/" + deployRunID + "/output.log")
		if err != nil || !exists {
			t.Errorf("expected runs/<id>/output.log, got %v (%v)", exists, err)
		}
	})
}
