package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
)

// holisticExpectedPRDMaterials is the §4.4 example materials for the standard project with one ledger line
// (the PRD one), the one failure and the standard transcript.
const holisticExpectedPRDMaterials = `{
  "workflow": "x_posting",
  "simulation_run_id": "run-20261130T000000-a1b2c3",
  "intent": {
    "goal": "Post three times each weekday about my product",
    "autonomy": "L1",
    "constraints": ["never post on weekends"],
    "success_criteria": [
      { "id": "SC1", "text": "no post is published twice", "check": "deterministic", "rubric": "" },
      { "id": "SC2", "text": "drafts keep a professional tone", "check": "judge", "rubric": "rubric/voice.md" }
    ]
  },
  "gaps_recorded": true,
  "adopted_gaps": [
    { "id": "G2", "severity": "must", "request_says": "post at 9:00", "practice_says": "honor X rate limits (C7)" }
  ],
  "simulation": {
    "summary": { "status": "completed", "window": "7d", "fires": { "planned": 15, "succeeded": 14, "failed": 1 }, "restarts": 1 },
    "ledger_total": 1,
    "ledger_shown": 1,
    "outputs": [
      { "output_id": "ledger:1", "entry": { "schema_version": 1, "at": "2026-11-30T09:00:30Z", "run_id": "run-20261130T090000-5f0c3e", "node_id": "publish", "connector": "x", "operation": "posts.create", "effects": "external_write", "payload": { "text": "Shipping v2 today." }, "idempotency_key": "9f2c" } }
    ],
    "failures": [
      { "output_id": "failure:run-20261202T130000-9a41d2", "reason": "retry_exhausted", "message": "RetryExhaustedError: gave up after 4 attempts" }
    ],
    "transcript_total": 3,
    "transcript_excerpt": [
      { "schema_version": 1, "seq": 3, "at": "2026-11-30T09:00:00Z", "type": "fault_injected", "data": { "kind": "429" } }
    ]
  }
}`

// holisticPRDLedgerLine is the §4.4 example ledger line.
const holisticPRDLedgerLine = `{"schema_version":1,"at":"2026-11-30T09:00:30Z","run_id":"run-20261130T090000-5f0c3e","node_id":"publish","connector":"x","operation":"posts.create","effects":"external_write","payload":{"text":"Shipping v2 today."},"idempotency_key":"9f2c"}`

// holisticCompactJSON removes insignificant whitespace, keeping key order and text unchanged.
func holisticCompactJSON(t *testing.T, data []byte) string {
	t.Helper()

	var compacted bytes.Buffer
	if err := json.Compact(&compacted, bytes.TrimSpace(data)); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, data)
	}
	return compacted.String()
}

// holisticMaterialsForProject runs the service on a store and returns the raw materials of attempt 1.
func holisticMaterialsForProject(t *testing.T, memoryStore *storage.MemoryFileStore) []byte {
	t.Helper()

	rig := newHolisticRigOnStore(memoryStore, memoryStore, holisticVerdictAnswer(holisticAllPassVerdict(t)))
	if _, err := rig.service.JudgeSimulation(context.Background(), holisticTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(rig.judge.requests) != 1 {
		t.Fatalf("expected one judge call, got %d", len(rig.judge.requests))
	}
	return rig.judge.requests[0].MaterialsJSON
}

// holisticWritePRDProject writes the §4.4 project: intent, three gaps (one adopted), the PRD ledger line,
// one failure with the given message, and the given transcript lines (nil leaves the file out).
func holisticWritePRDProject(t *testing.T, memoryStore *storage.MemoryFileStore, ledgerLines []string, failureMessage string, transcriptLines []string) {
	t.Helper()

	holisticSaveIntent(t, memoryStore, newHolisticTestIntent())
	holisticSaveGaps(t, memoryStore, holisticStandardGaps())
	failures := holisticStandardFailures()
	failures[0].Message = failureMessage
	summaryJSON := holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusCompleted, failures)
	holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, ledgerLines, transcriptLines, summaryJSON)
}

// T06 (R07, R05; E05, E06, E08, finder E21): the materials hold the intent, the adopted gaps and the simulation
// only, in §4.4 key order, without HTML escaping.
func TestBuildJudgeMaterialsHoldsIntentAdoptedGapsAndSimulationOnly(t *testing.T) {
	t.Run("the §4.4 example, with only the adopted gap", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticWritePRDProject(t, memoryStore, []string{holisticPRDLedgerLine}, "RetryExhaustedError: gave up after 4 attempts", holisticStandardTranscriptLines())

		materials := holisticMaterialsForProject(t, memoryStore)

		expected := holisticCompactJSON(t, []byte(holisticExpectedPRDMaterials))
		if actual := holisticCompactJSON(t, materials); actual != expected {
			t.Errorf("unexpected materials\nexpected: %s\nactual:   %s", expected, actual)
		}
	})

	t.Run("a missing transcript gives no events", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticWritePRDProject(t, memoryStore, []string{holisticPRDLedgerLine}, "failed", nil)

		materials := holisticCompactJSON(t, holisticMaterialsForProject(t, memoryStore))

		if !strings.Contains(materials, `"transcript_total":0,"transcript_excerpt":[]`) {
			t.Errorf("expected transcript_total 0 and an empty excerpt, got %s", materials)
		}
	})

	t.Run("a missing gaps.json gives no adopted gaps", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticWritePRDProject(t, memoryStore, []string{holisticPRDLedgerLine}, "failed", holisticStandardTranscriptLines())
		if err := memoryStore.DeleteFile("runs/current/work/research/gaps.json"); err != nil {
			t.Fatalf("could not delete gaps.json: %v", err)
		}

		materials := holisticCompactJSON(t, holisticMaterialsForProject(t, memoryStore))

		if !strings.Contains(materials, `"gaps_recorded":false,"adopted_gaps":[]`) {
			t.Errorf("expected gaps_recorded false and no adopted gaps, got %s", materials)
		}
	})

	t.Run("no ledger entries and no failures give empty lists", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		holisticSaveIntent(t, memoryStore, newHolisticTestIntent())
		holisticSaveGaps(t, memoryStore, holisticStandardGaps())
		summaryJSON := holisticSummaryJSON(t, holisticTestRunID, verifymodels.SimulationStatusCompleted, nil)
		holisticWriteSimulationFixture(t, memoryStore, holisticTestRunID, []string{}, holisticStandardTranscriptLines(), summaryJSON)

		materials := holisticCompactJSON(t, holisticMaterialsForProject(t, memoryStore))

		if !strings.Contains(materials, `"ledger_total":0,"ledger_shown":0,"outputs":[],"failures":[]`) {
			t.Errorf("expected empty outputs and failures, got %s", materials)
		}
	})

	t.Run("markup is not HTML-escaped", func(t *testing.T) {
		markupLedgerLine := strings.Replace(holisticPRDLedgerLine, "Shipping v2 today.", "<b>v2</b> & more", 1)
		memoryStore := storage.NewMemoryFileStore()
		holisticWritePRDProject(t, memoryStore, []string{markupLedgerLine}, "gave up </data> & <b>", holisticStandardTranscriptLines())

		materials := string(holisticMaterialsForProject(t, memoryStore))

		if !strings.Contains(materials, "gave up </data> & <b>") || !strings.Contains(materials, "<b>v2</b> & more") {
			t.Errorf("expected markup kept as written, got %s", materials)
		}
		if strings.Contains(materials, `&lt;`) || strings.Contains(materials, `&amp;`) || strings.Contains(materials, `&gt;`) {
			t.Errorf("expected no HTML escaping, got %s", materials)
		}
	})
}

// holisticSequence returns the lines 1 … count.
func holisticSequence(count int) []int {
	lines := []int{}
	for line := 1; line <= count; line++ {
		lines = append(lines, line)
	}
	return lines
}

// T07 (R08; E09, finder E15, E16): labelled lines come first, the rest is spread evenly, the result is in line
// order and the same for the same input.
func TestSelectLedgerLinesKeepsLabelledLinesAndSpreadsTheRest(t *testing.T) {
	descendingLabels := []int{}
	for line := 300; line >= 1; line-- {
		descendingLabels = append(descendingLabels, line)
	}
	upTo199And201 := append(holisticSequence(199), 201)
	testCases := []struct {
		name     string
		total    int
		labelled []int
		expected []int
	}{
		{"no entries", 0, nil, []int{}},
		{"fewer than 200 are all kept", 3, []int{2}, []int{1, 2, 3}},
		{"exactly 200 are all kept", 200, nil, holisticSequence(200)},
		{"201 entries keep the first 200", 201, nil, holisticSequence(200)},
		{"201 entries with line 201 labelled", 201, []int{201}, upTo199And201},
		{"more than 200 labelled lines keep the lowest 200", 1500, descendingLabels, holisticSequence(200)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			selected := verify.SelectLedgerLines(testCase.total, testCase.labelled)

			if len(selected) != len(testCase.expected) || (len(selected) > 0 && !reflect.DeepEqual(selected, testCase.expected)) {
				t.Errorf("expected %v, got %v", testCase.expected, selected)
			}
		})
	}

	t.Run("1 500 entries with lines 7 and 1 400 labelled", func(t *testing.T) {
		selected := verify.SelectLedgerLines(1500, []int{7, 1400})

		if len(selected) != 200 {
			t.Fatalf("expected 200 lines, got %d", len(selected))
		}
		if !reflect.DeepEqual(selected[:6], []int{1, 7, 8, 16, 23, 31}) {
			t.Errorf("expected the selection to start 1 7 8 16 23 31, got %v", selected[:6])
		}
		if !reflect.DeepEqual(selected[197:], []int{1463, 1471, 1478}) {
			t.Errorf("expected the selection to end 1463 1471 1478, got %v", selected[197:])
		}
		holisticExpectAscendingWithin(t, selected, 1500)
		if !holisticContainsLine(selected, 1400) {
			t.Errorf("expected labelled line 1400 to be selected")
		}
		if again := verify.SelectLedgerLines(1500, []int{7, 1400}); !reflect.DeepEqual(again, selected) {
			t.Errorf("expected the same selection on a second call")
		}
	})

	t.Run("label order, duplicates and out-of-range labels do not change the selection", func(t *testing.T) {
		reference := verify.SelectLedgerLines(1500, []int{7, 1400})

		reordered := verify.SelectLedgerLines(1500, []int{1400, 7})
		duplicated := verify.SelectLedgerLines(1500, []int{7, 7, 1400, 1400})
		outOfRange := verify.SelectLedgerLines(1500, []int{0, -3, 7, 9999, 1400, 1501})

		if !reflect.DeepEqual(reordered, reference) || !reflect.DeepEqual(duplicated, reference) || !reflect.DeepEqual(outOfRange, reference) {
			t.Errorf("expected the same selection, got reordered %v…, duplicated %v…, out of range %v…", holisticFirstLines(reordered), holisticFirstLines(duplicated), holisticFirstLines(outOfRange))
		}
	})
}

// holisticExpectAscendingWithin checks lines are strictly ascending and inside 1 … total.
func holisticExpectAscendingWithin(t *testing.T, lines []int, total int) {
	t.Helper()

	for index, line := range lines {
		if line < 1 || line > total {
			t.Errorf("line %d is outside 1 … %d", line, total)
		}
		if index > 0 && line <= lines[index-1] {
			t.Errorf("expected ascending lines, got %d after %d", line, lines[index-1])
		}
	}
}

// holisticContainsLine reports whether lines holds wanted.
func holisticContainsLine(lines []int, wanted int) bool {
	for _, line := range lines {
		if line == wanted {
			return true
		}
	}
	return false
}

// holisticFirstLines returns at most the first 6 lines, for short failure messages.
func holisticFirstLines(lines []int) []int {
	if len(lines) <= 6 {
		return lines
	}
	return lines[:6]
}

// holisticLedgerEntryWithText is the §4.4 ledger entry with a different payload text.
func holisticLedgerEntryWithText(text string) verifymodels.LedgerEntry {
	return verifymodels.LedgerEntry{
		SchemaVersion:  1,
		At:             time.Date(2026, 11, 30, 9, 0, 30, 0, time.UTC),
		RunID:          "run-20261130T090000-5f0c3e",
		NodeID:         "publish",
		Connector:      "x",
		Operation:      "posts.create",
		Effects:        "external_write",
		Payload:        json.RawMessage(`{"text":"` + text + `"}`),
		IdempotencyKey: "9f2c",
	}
}

// holisticEntryJSON is json.Marshal of an entry (its texts hold no characters HTML escaping would change).
func holisticEntryJSON(t *testing.T, entry verifymodels.LedgerEntry) []byte {
	t.Helper()

	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("could not encode the entry: %v", err)
	}
	return data
}

// holisticLedgerOutputObject runs ledgerOutput and decodes its JSON form.
func holisticLedgerOutputObject(t *testing.T, line int, entry verifymodels.LedgerEntry) map[string]any {
	t.Helper()

	output, err := verify.LedgerOutput(line, entry)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(output); err != nil {
		t.Fatalf("could not encode the output: %v", err)
	}
	object := map[string]any{}
	if err := json.Unmarshal(encoded.Bytes(), &object); err != nil {
		t.Fatalf("the output is not one JSON object: %v", err)
	}
	return object
}

// holisticEntryOfSize returns an entry whose JSON is exactly size bytes long.
func holisticEntryOfSize(t *testing.T, size int) verifymodels.LedgerEntry {
	t.Helper()

	baseSize := len(holisticEntryJSON(t, holisticLedgerEntryWithText("")))
	return holisticLedgerEntryWithText(strings.Repeat("x", size-baseSize))
}

// T08 (R09; E10, finder E17, E18): entries up to 4096 bytes are kept whole; larger ones become a truncated form
// whose prefix is valid UTF-8.
func TestLedgerOutputTruncatesLargeEntriesOnARuneBoundary(t *testing.T) {
	t.Run("a small entry is kept whole", func(t *testing.T) {
		output := holisticLedgerOutputObject(t, 3, holisticLedgerEntryWithText("hello"))

		entry, isObject := output["entry"].(map[string]any)
		if output["output_id"] != "ledger:3" || !isObject {
			t.Fatalf("expected output ledger:3 with its entry, got %#v", output)
		}
		payload, _ := entry["payload"].(map[string]any)
		if payload["text"] != "hello" || entry["node_id"] != "publish" {
			t.Errorf("expected the entry unchanged, got %#v", entry)
		}
		if _, truncated := output["truncated"]; truncated {
			t.Errorf("expected no truncated key, got %#v", output)
		}
	})

	t.Run("an entry of exactly 4096 bytes is kept whole", func(t *testing.T) {
		entry := holisticEntryOfSize(t, 4096)

		output := holisticLedgerOutputObject(t, 3, entry)

		if _, hasEntry := output["entry"]; !hasEntry {
			t.Errorf("expected the whole entry, got keys %v", holisticObjectKeys(output))
		}
		if _, truncated := output["truncated"]; truncated {
			t.Errorf("expected no truncated key")
		}
	})

	t.Run("an entry of 4097 bytes is truncated to 4096", func(t *testing.T) {
		entry := holisticEntryOfSize(t, 4097)
		entryJSON := holisticEntryJSON(t, entry)

		output := holisticLedgerOutputObject(t, 3, entry)

		holisticExpectTruncatedOutput(t, output, len(entryJSON), string(entryJSON[:4096]))
	})

	t.Run("a multi-byte rune across byte 4096 is left out of the prefix", func(t *testing.T) {
		sentinelJSON := holisticEntryJSON(t, holisticLedgerEntryWithText("SENTINEL"))
		textStart := bytes.Index(sentinelJSON, []byte("SENTINEL"))
		baseSize := len(holisticEntryJSON(t, holisticLedgerEntryWithText("")))
		leadingCount := 4094 - textStart
		trailingCount := 10000 - baseSize - leadingCount - len("日")
		entry := holisticLedgerEntryWithText(strings.Repeat("a", leadingCount) + "日" + strings.Repeat("b", trailingCount))
		entryJSON := holisticEntryJSON(t, entry)
		if len(entryJSON) != 10000 || string(entryJSON[4094:4097]) != "日" {
			t.Fatalf("fixture: expected 10000 bytes with 日 at byte 4094, got %d bytes", len(entryJSON))
		}

		output := holisticLedgerOutputObject(t, 3, entry)

		holisticExpectTruncatedOutput(t, output, 10000, string(entryJSON[:4094]))
	})
}

// holisticExpectTruncatedOutput checks the R09 truncated form.
func holisticExpectTruncatedOutput(t *testing.T, output map[string]any, entryBytes int, expectedPrefix string) {
	t.Helper()

	if output["output_id"] != "ledger:3" || !isJSONTrue(output["truncated"]) {
		t.Errorf("expected a truncated ledger:3 output, got keys %v", holisticObjectKeys(output))
	}
	if output["entry_bytes"] != float64(entryBytes) {
		t.Errorf("expected entry_bytes %d, got %#v", entryBytes, output["entry_bytes"])
	}
	prefix, _ := output["entry_prefix"].(string)
	if prefix != expectedPrefix {
		t.Errorf("expected a prefix of %d bytes, got %d bytes", len(expectedPrefix), len(prefix))
	}
	if !utf8.ValidString(prefix) {
		t.Errorf("expected a valid UTF-8 prefix")
	}
	if _, hasEntry := output["entry"]; hasEntry {
		t.Errorf("expected the truncated form in place of the entry")
	}
}

// holisticObjectKeys lists the keys of a decoded object, for failure messages.
func holisticObjectKeys(object map[string]any) []string {
	keys := []string{}
	for key := range object {
		keys = append(keys, key)
	}
	return keys
}

// holisticTranscriptEvent builds one transcript event with raw data.
func holisticTranscriptEvent(seq int, eventType string, data string) verifymodels.TranscriptEvent {
	return verifymodels.TranscriptEvent{
		SchemaVersion: 1,
		Seq:           seq,
		At:            time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC),
		Type:          eventType,
		Data:          json.RawMessage(data),
	}
}

// holisticFaultEvents returns count fault_injected events with seq 1 … count.
func holisticFaultEvents(count int) []verifymodels.TranscriptEvent {
	events := []verifymodels.TranscriptEvent{}
	for seq := 1; seq <= count; seq++ {
		events = append(events, holisticTranscriptEvent(seq, "fault_injected", `{"kind":"429"}`))
	}
	return events
}

// holisticEventSeqs lists the seq of every event, in order.
func holisticEventSeqs(events []verifymodels.TranscriptEvent) []int {
	seqs := []int{}
	for _, event := range events {
		seqs = append(seqs, event.Seq)
	}
	return seqs
}

// T09 (R10; E11, finder E19): only faults, kills, restarts, approvals and failed fires are kept, the first 100
// in seq order; the total counts every event; odd fire_finished data never crashes.
func TestTranscriptExcerptKeepsFaultsAndFailuresOnly(t *testing.T) {
	succeeded := `{"fire":1,"fire_run_id":"run-20261130T090000-5f0c3e","attempt":1,"status":"succeeded"}`
	failed := `{"fire":2,"fire_run_id":"run-20261130T130000-5f0c3e","attempt":1,"status":"failed"}`
	mixedEvents := []verifymodels.TranscriptEvent{
		holisticTranscriptEvent(1, "run_started", `{}`),
		holisticTranscriptEvent(2, "fault_injected", `{"kind":"429"}`),
		holisticTranscriptEvent(3, "fire_finished", succeeded),
		holisticTranscriptEvent(4, "process_killed", `{}`),
		holisticTranscriptEvent(5, "process_restarted", `{}`),
		holisticTranscriptEvent(6, "approval_decided", `{"decision":"approve"}`),
		holisticTranscriptEvent(7, "fire_finished", failed),
		holisticTranscriptEvent(8, "fire_finished", `{}`),
		holisticTranscriptEvent(9, "fire_finished", `{bad`),
		holisticTranscriptEvent(10, "fire_finished", `"failed"`),
		holisticTranscriptEvent(11, "fire_started", `{}`),
	}
	manyFaultsAndSuccesses := holisticFaultEvents(150)
	for seq := 151; seq <= 160; seq++ {
		manyFaultsAndSuccesses = append(manyFaultsAndSuccesses, holisticTranscriptEvent(seq, "fire_finished", succeeded))
	}
	outOfOrder := []verifymodels.TranscriptEvent{
		holisticTranscriptEvent(5, "fault_injected", `{}`),
		holisticTranscriptEvent(3, "process_killed", `{}`),
		holisticTranscriptEvent(4, "fire_finished", failed),
	}
	testCases := []struct {
		name          string
		events        []verifymodels.TranscriptEvent
		expectedSeqs  []int
		expectedTotal int
	}{
		{"no events", []verifymodels.TranscriptEvent{}, []int{}, 0},
		{"the five kept kinds and nothing else", mixedEvents, []int{2, 4, 5, 6, 7}, 11},
		{"150 faults and 10 successes keep the first 100 faults", manyFaultsAndSuccesses, holisticSequence(100), 160},
		{"exactly 100 events are all kept", holisticFaultEvents(100), holisticSequence(100), 100},
		{"101 events keep the first 100", holisticFaultEvents(101), holisticSequence(100), 101},
		{"events come back in seq order", outOfOrder, []int{3, 4, 5}, 3},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			excerpt, total := verify.TranscriptExcerpt(testCase.events)

			if seqs := holisticEventSeqs(excerpt); !reflect.DeepEqual(seqs, testCase.expectedSeqs) {
				t.Errorf("expected seqs %v, got %v", testCase.expectedSeqs, seqs)
			}
			if total != testCase.expectedTotal {
				t.Errorf("expected total %d, got %d", testCase.expectedTotal, total)
			}
		})
	}
}
