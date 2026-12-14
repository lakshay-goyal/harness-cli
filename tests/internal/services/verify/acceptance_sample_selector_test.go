package verify_test

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// acceptanceSelectorPayload is the payload of an ordinary ledger entry made by acceptanceSelectorEntries.
const acceptanceSelectorPayload = `{"text":"same"}`

// acceptanceSelectorEntries returns count ledger entries of one stratum (publish, x, create_post), in time order,
// with run id fire-<i>, key key-<i> and the same payload.
func acceptanceSelectorEntries(count int) []verifymodels.LedgerEntry {
	entries := make([]verifymodels.LedgerEntry, 0, count)
	for index := 0; index < count; index++ {
		entries = append(entries, verifymodels.LedgerEntry{
			SchemaVersion:  verifymodels.CurrentSimulationSchemaVersion,
			At:             time.Date(2026, 12, 1, index, 0, 0, 0, time.UTC),
			RunID:          fmt.Sprintf("fire-%d", index),
			NodeID:         "publish",
			Connector:      "x",
			Operation:      "create_post",
			Effects:        sharedmodels.EffectExternalWrite,
			Payload:        json.RawMessage(acceptanceSelectorPayload),
			IdempotencyKey: fmt.Sprintf("key-%d", index),
		})
	}
	return entries
}

// acceptanceSelectorRun wraps entries in a completed run with seed 0.
func acceptanceSelectorRun(entries []verifymodels.LedgerEntry) verifymodels.SimulationOutputs {
	return verifymodels.SimulationOutputs{
		Summary: verifymodels.SimulationSummary{SchemaVersion: 1, RunID: "run-20261128T090000-0a1b2c", Status: verifymodels.SimulationStatusCompleted, TimeZone: "UTC"},
		Ledger:  entries,
	}
}

// acceptanceTranscriptEvent builds one transcript event with the given raw data.
func acceptanceTranscriptEvent(eventType string, data string) verifymodels.TranscriptEvent {
	return verifymodels.TranscriptEvent{SchemaVersion: 1, Type: eventType, Data: json.RawMessage(data)}
}

// acceptanceSamplesOfKind returns the samples of one kind, in the order given.
func acceptanceSamplesOfKind(samples []verifymodels.AcceptanceSample, kind string) []verifymodels.AcceptanceSample {
	var matching []verifymodels.AcceptanceSample
	for _, sample := range samples {
		if sample.Kind == kind {
			matching = append(matching, sample)
		}
	}
	return matching
}

// acceptanceLedgerIndexes returns the LedgerIndex of every sample.
func acceptanceLedgerIndexes(samples []verifymodels.AcceptanceSample) []int {
	indexes := []int{}
	for _, sample := range samples {
		indexes = append(indexes, sample.LedgerIndex)
	}
	return indexes
}

// acceptanceEdgeReasons returns the EdgeReason of every sample.
func acceptanceEdgeReasons(samples []verifymodels.AcceptanceSample) []string {
	reasons := []string{}
	for _, sample := range samples {
		reasons = append(reasons, sample.EdgeReason)
	}
	return reasons
}

// acceptanceStrataEntries returns count entries for each of the given node ids, grouped one stratum after another.
func acceptanceStrataEntries(nodeIDs []string, countEach int) []verifymodels.LedgerEntry {
	var entries []verifymodels.LedgerEntry
	for _, nodeID := range nodeIDs {
		for _, entry := range acceptanceSelectorEntries(countEach) {
			entry.NodeID = nodeID
			entry.RunID = fmt.Sprintf("%s-%s", nodeID, entry.RunID)
			entry.IdempotencyKey = fmt.Sprintf("%s-%s", nodeID, entry.IdempotencyKey)
			entries = append(entries, entry)
		}
	}
	return entries
}

// T02 (R15): a fault event whose data does not decode is ignored: no faulted_fire edge, no panic.
func TestSelectAcceptanceSamplesIgnoresTranscriptEventsWithUndecodableData(t *testing.T) {
	run := acceptanceSelectorRun(acceptanceSelectorEntries(20))
	run.Transcript = []verifymodels.TranscriptEvent{
		acceptanceTranscriptEvent("fault_injected", `"x"`),
		acceptanceTranscriptEvent("process_killed", `[1,2]`),
		acceptanceTranscriptEvent("fire_started", `nope`),
	}

	samples := verify.SelectAcceptanceSamples(run)

	for _, edge := range acceptanceSamplesOfKind(samples, verifymodels.AcceptanceSampleKindEdge) {
		if edge.EdgeReason == verifymodels.AcceptanceEdgeReasonFaultedFire {
			t.Errorf("expected no faulted_fire edge, got %+v", edge)
		}
	}
}

// T06 (R11, E11, E13): the number of representatives is min(pool, clamp(strata, 5, 10)).
func TestSelectAcceptanceSamplesSetsTargetFromStrata(t *testing.T) {
	twelveStrata := []string{"n01", "n02", "n03", "n04", "n05", "n06", "n07", "n08", "n09", "n10", "n11", "n12"}
	testCases := []struct {
		name          string
		entries       []verifymodels.LedgerEntry
		expectedCount int
	}{
		{name: "three entries one stratum", entries: acceptanceSelectorEntries(3), expectedCount: 3},
		{name: "thirty entries one stratum", entries: acceptanceSelectorEntries(30), expectedCount: 5},
		{name: "seven strata", entries: acceptanceStrataEntries([]string{"a", "b", "c", "d", "e", "f", "g"}, 2), expectedCount: 7},
		{name: "twelve strata of one and a bit", entries: acceptanceStrataEntries(twelveStrata, 3), expectedCount: 10},
		{name: "no strata at all", entries: nil, expectedCount: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			samples := verify.SelectAcceptanceSamples(acceptanceSelectorRun(testCase.entries))

			representatives := acceptanceSamplesOfKind(samples, verifymodels.AcceptanceSampleKindRepresentative)

			if len(representatives) != testCase.expectedCount {
				t.Errorf("expected %d representatives, got %d", testCase.expectedCount, len(representatives))
			}
		})
	}
}

// T07 (R12, E12, E14): quotas are shared out, capped at the stratum size and handed on.
// The spec's E12 text lists tracker positions 0 and 2 for 3 entries; the R13 formula gives 0 and 1, so this test
// uses 4 tracker entries, where both agree.
func TestSelectAcceptanceSamplesSharesQuotasAndRedistributesSpare(t *testing.T) {
	publishEntries := acceptanceStrataEntries([]string{"publish"}, 12)
	trackerEntries := acceptanceStrataEntries([]string{"tracker"}, 4)
	run := acceptanceSelectorRun(append(publishEntries, trackerEntries...))
	run.Summary.Seed = 42

	samples := verify.SelectAcceptanceSamples(run)

	representatives := acceptanceSamplesOfKind(samples, verifymodels.AcceptanceSampleKindRepresentative)
	if got := acceptanceLedgerIndexes(representatives); !reflect.DeepEqual(got, []int{2, 6, 10, 12, 14}) {
		t.Errorf("E12: expected ledger positions [2 6 10 12 14] (quotas 3 and 2), got %v", got)
	}

	smallStratum := acceptanceStrataEntries([]string{"small"}, 2)
	bigStratum := acceptanceStrataEntries([]string{"big"}, 20)
	spareRun := acceptanceSelectorRun(append(smallStratum, bigStratum...))
	spareSamples := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(spareRun), verifymodels.AcceptanceSampleKindRepresentative)
	smallPicks, bigPicks := 0, 0
	for _, sample := range spareSamples {
		if sample.NodeID == "small" {
			smallPicks++
		} else {
			bigPicks++
		}
	}
	if smallPicks != 2 || bigPicks != 3 {
		t.Errorf("E14: expected 2 picks from the small stratum and 3 from the big one, got %d and %d", smallPicks, bigPicks)
	}
}

// T08 (R13, E15, E-A11): exact positions for a seed, positions stay in [0, n) for every seed, and the result is
// the same every time.
func TestSelectAcceptanceSamplesSpreadsPicksWithTheSeedOffset(t *testing.T) {
	seeds := []int64{0, 4, 4294967295, -7, -1, math.MaxInt64, math.MinInt64}
	for _, seed := range seeds {
		run := acceptanceSelectorRun(acceptanceSelectorEntries(30))
		run.Summary.Seed = seed

		first := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindRepresentative)
		second := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindRepresentative)

		if !reflect.DeepEqual(first, second) {
			t.Errorf("seed %d: two calls gave different samples", seed)
		}
		if len(first) != 5 {
			t.Fatalf("seed %d: expected 5 representatives, got %d", seed, len(first))
		}
		seen := map[int]bool{}
		for _, sample := range first {
			if sample.LedgerIndex < 0 || sample.LedgerIndex >= 30 || seen[sample.LedgerIndex] {
				t.Errorf("seed %d: position %d is outside [0, 30) or repeated", seed, sample.LedgerIndex)
			}
			seen[sample.LedgerIndex] = true
		}
	}

	exactRun := acceptanceSelectorRun(acceptanceSelectorEntries(30))
	exactRun.Summary.Seed = 4
	exact := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(exactRun), verifymodels.AcceptanceSampleKindRepresentative)
	if got := acceptanceLedgerIndexes(exact); !reflect.DeepEqual(got, []int{4, 10, 16, 22, 28}) {
		t.Errorf("expected positions [4 10 16 22 28] for seed 4, got %v", got)
	}
}

// T09 (R13): ids are S01..., representatives come in ledger order, then the edges.
func TestSelectAcceptanceSamplesOrdersRepresentativesByLedgerThenEdges(t *testing.T) {
	entries := acceptanceSelectorEntries(20)
	entries[3].IdempotencyKey = ""
	run := acceptanceSelectorRun(entries)
	run.Summary.Failures = []verifymodels.SimulationFailure{{Fire: 7, FireRunID: "fire-7", Reason: "retry_exhausted", Message: "gave up"}}

	samples := verify.SelectAcceptanceSamples(run)

	if len(samples) != 7 {
		t.Fatalf("expected 5 representatives and 2 edges, got %d samples", len(samples))
	}
	for index, sample := range samples {
		expectedID := fmt.Sprintf("S%02d", index+1)
		if sample.ID != expectedID {
			t.Errorf("expected id %s at position %d, got %s", expectedID, index, sample.ID)
		}
	}
	if got := acceptanceLedgerIndexes(samples[:5]); !reflect.DeepEqual(got, []int{0, 4, 8, 12, 16}) {
		t.Errorf("expected representatives in ledger order, got %v", got)
	}
	if samples[0].OutputID != "ledger:1" || samples[1].OutputID != "ledger:5" {
		t.Errorf("expected 1-based ledger output ids, got %q and %q", samples[0].OutputID, samples[1].OutputID)
	}
	if samples[5].Kind != verifymodels.AcceptanceSampleKindEdge || samples[6].Kind != verifymodels.AcceptanceSampleKindEdge {
		t.Errorf("expected the last two samples to be edges, got %q and %q", samples[5].Kind, samples[6].Kind)
	}
}

// T10 (R14, E16): edges follow the rule order, one per rule, at most two.
func TestSelectAcceptanceSamplesPicksEdgesInRuleOrder(t *testing.T) {
	longPayload := json.RawMessage(`{"text":"a much longer payload than the others"}`)
	shortPayload := json.RawMessage(`1`)
	failure := verifymodels.SimulationFailure{Fire: 7, FireRunID: "fire-7", Reason: "retry_exhausted", Message: "gave up"}
	testCases := []struct {
		name            string
		change          func(run *verifymodels.SimulationOutputs)
		expectedReasons []string
		expectedIndexes []int
	}{
		{
			name: "failure first then missing key",
			change: func(run *verifymodels.SimulationOutputs) {
				run.Summary.Failures = []verifymodels.SimulationFailure{failure, failure}
				run.Ledger[1].IdempotencyKey = ""
			},
			expectedReasons: []string{"failed_fire", "missing_key"},
			expectedIndexes: []int{-1, 1},
		},
		{
			name: "second occurrence of the first duplicate key then largest",
			change: func(run *verifymodels.SimulationOutputs) {
				run.Summary.Ledger.DuplicateKeys = []string{"dup", "other"}
				run.Ledger[3].IdempotencyKey, run.Ledger[9].IdempotencyKey = "dup", "dup"
				run.Ledger[2].Payload = longPayload
			},
			expectedReasons: []string{"duplicate_key", "largest_output"},
			expectedIndexes: []int{9, 2},
		},
		{
			name: "first blank key wins, equal payloads give nothing new",
			change: func(run *verifymodels.SimulationOutputs) {
				run.Ledger[5].IdempotencyKey = ""
				run.Ledger[7].IdempotencyKey = ""
			},
			expectedReasons: []string{"missing_key"},
			expectedIndexes: []int{5},
		},
		{
			name: "largest ties go to the earliest",
			change: func(run *verifymodels.SimulationOutputs) {
				run.Ledger[6].Payload = longPayload
				run.Ledger[2].Payload = longPayload
			},
			expectedReasons: []string{"largest_output"},
			expectedIndexes: []int{2},
		},
		{
			name: "smallest ties go to the earliest",
			change: func(run *verifymodels.SimulationOutputs) {
				run.Ledger[8+1].Payload = shortPayload
				run.Ledger[3].Payload = shortPayload
			},
			expectedReasons: []string{"smallest_output"},
			expectedIndexes: []int{3},
		},
		{
			name: "at most two edges",
			change: func(run *verifymodels.SimulationOutputs) {
				run.Summary.Failures = []verifymodels.SimulationFailure{failure}
				run.Summary.Ledger.DuplicateKeys = []string{"dup"}
				run.Ledger[3].IdempotencyKey, run.Ledger[9].IdempotencyKey = "dup", "dup"
				run.Ledger[5].IdempotencyKey = ""
			},
			expectedReasons: []string{"failed_fire", "duplicate_key"},
			expectedIndexes: []int{-1, 9},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			run := acceptanceSelectorRun(acceptanceSelectorEntries(20))
			testCase.change(&run)

			edges := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindEdge)

			if got := acceptanceEdgeReasons(edges); !reflect.DeepEqual(got, testCase.expectedReasons) {
				t.Errorf("expected edge reasons %v, got %v", testCase.expectedReasons, got)
			}
			if got := acceptanceLedgerIndexes(edges); !reflect.DeepEqual(got, testCase.expectedIndexes) {
				t.Errorf("expected edge positions %v, got %v", testCase.expectedIndexes, got)
			}
		})
	}
}

// T10 (R14) the failed-fire edge carries the fire, its run id and the failure output id.
func TestSelectAcceptanceSamplesFailedFireEdgeFields(t *testing.T) {
	run := acceptanceSelectorRun(nil)
	run.Summary.Failures = []verifymodels.SimulationFailure{{Fire: 7, FireRunID: "fire-7", Reason: "retry_exhausted", Message: "gave up"}}

	samples := verify.SelectAcceptanceSamples(run)

	if len(samples) != 1 {
		t.Fatalf("expected one edge sample, got %d", len(samples))
	}
	sample := samples[0]
	if sample.OutputID != "failure:fire-7" || sample.Fire != 7 || sample.FireRunID != "fire-7" || sample.LedgerIndex != -1 || sample.ID != "S01" {
		t.Errorf("unexpected failed-fire sample %+v", sample)
	}
}

// T11 (R14, R15, E09): a fault event is matched to a ledger entry through fire_started; no transcript means no rule.
func TestSelectAcceptanceSamplesFindsFaultedFiresThroughFireStarted(t *testing.T) {
	testCases := []struct {
		name            string
		faultType       string
		expectedIndexes []int
	}{
		{name: "fault injected", faultType: "fault_injected", expectedIndexes: []int{5}},
		{name: "process killed", faultType: "process_killed", expectedIndexes: []int{5}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			run := acceptanceSelectorRun(acceptanceSelectorEntries(20))
			run.Transcript = []verifymodels.TranscriptEvent{
				acceptanceTranscriptEvent("fire_started", `{"fire":3,"fire_run_id":"fire-5"}`),
				acceptanceTranscriptEvent(testCase.faultType, `{"fire":3}`),
			}

			edges := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindEdge)

			if got := acceptanceLedgerIndexes(edges); !reflect.DeepEqual(got, testCase.expectedIndexes) {
				t.Errorf("expected edge positions %v, got %v", testCase.expectedIndexes, got)
			}
			if len(edges) == 1 && edges[0].EdgeReason != verifymodels.AcceptanceEdgeReasonFaultedFire {
				t.Errorf("expected faulted_fire, got %q", edges[0].EdgeReason)
			}
		})
	}

	noTranscript := acceptanceSelectorRun(acceptanceSelectorEntries(20))
	if edges := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(noTranscript), verifymodels.AcceptanceSampleKindEdge); len(edges) != 0 {
		t.Errorf("E09: expected no edges without a transcript, got %+v", edges)
	}
}

// T12 (R14, E11): a candidate that is already a representative is skipped, so no edge is left.
func TestSelectAcceptanceSamplesSkipsEdgeCandidatesAlreadyChosen(t *testing.T) {
	run := acceptanceSelectorRun(acceptanceSelectorEntries(3))

	samples := verify.SelectAcceptanceSamples(run)

	if len(samples) != 3 || len(acceptanceSamplesOfKind(samples, verifymodels.AcceptanceSampleKindEdge)) != 0 {
		t.Errorf("expected 3 representatives and no edge, got %+v", samples)
	}
}

// T13 (R16): an empty run selects nothing.
func TestSelectAcceptanceSamplesReturnsNothingForAnEmptyRun(t *testing.T) {
	samples := verify.SelectAcceptanceSamples(acceptanceSelectorRun(nil))

	if len(samples) != 0 {
		t.Errorf("expected no samples, got %+v", samples)
	}
}

// T44 (E-A12, E-A14, E-A15): with more strata than the target some quotas are zero; the sharing out ends and picks
// exactly the target.
func TestSelectAcceptanceSamplesEndsWhenQuotasAreZeroOrStrataAreFull(t *testing.T) {
	var nodeIDs []string
	for number := 1; number <= 14; number++ {
		nodeIDs = append(nodeIDs, fmt.Sprintf("n%02d", number))
	}
	run := acceptanceSelectorRun(acceptanceStrataEntries(nodeIDs, 1))

	representatives := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindRepresentative)

	if len(representatives) != 10 {
		t.Fatalf("expected 10 representatives from 14 one-entry strata, got %d", len(representatives))
	}
	if got := acceptanceLedgerIndexes(representatives); !reflect.DeepEqual(got, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}) {
		t.Errorf("expected the first 10 strata to get one pick each, got %v", got)
	}
}

// T45 (E-A16): strata are told apart by the three fields, not by a joined text: ("a|b","c") and ("a","b|c") differ.
func TestSelectAcceptanceSamplesKeepsStrataWithJoinedLookalikeNamesApart(t *testing.T) {
	entries := acceptanceSelectorEntries(10)
	for index := range entries {
		if index%2 == 0 {
			entries[index].NodeID, entries[index].Connector = "a|b", "c"
		} else {
			entries[index].NodeID, entries[index].Connector = "a", "b|c"
		}
	}

	representatives := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(acceptanceSelectorRun(entries)), verifymodels.AcceptanceSampleKindRepresentative)

	if got := acceptanceLedgerIndexes(representatives); !reflect.DeepEqual(got, []int{0, 1, 2, 5, 6}) {
		t.Errorf("expected two strata (positions [0 1 2 5 6]), got %v", got)
	}
}

// T47 (E-A18, E-A19): a duplicate key with no second occurrence, an empty or missing list and a blank first key give
// no duplicate_key edge.
func TestSelectAcceptanceSamplesIgnoresUnusableDuplicateKeys(t *testing.T) {
	testCases := []struct {
		name          string
		duplicateKeys []string
	}{
		{name: "key that is not in the ledger", duplicateKeys: []string{"ghost"}},
		{name: "key found only once", duplicateKeys: []string{"key-9"}},
		{name: "empty list", duplicateKeys: []string{}},
		{name: "missing list", duplicateKeys: nil},
		{name: "blank first key", duplicateKeys: []string{"", "key-9"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			run := acceptanceSelectorRun(acceptanceSelectorEntries(20))
			run.Summary.Ledger.DuplicateKeys = testCase.duplicateKeys

			edges := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindEdge)

			for _, edge := range edges {
				if edge.EdgeReason == verifymodels.AcceptanceEdgeReasonDuplicateKey {
					t.Errorf("expected no duplicate_key edge, got %+v", edge)
				}
			}
		})
	}
}

// T48 (E-A20): one entry that is both the largest and the smallest becomes an edge once only.
func TestSelectAcceptanceSamplesNeverChoosesTheSameEntryTwiceAsEdge(t *testing.T) {
	run := acceptanceSelectorRun(acceptanceSelectorEntries(20))
	run.Summary.Seed = 1 // representatives at 1, 5, 9, 13, 17: entry 0 is free and every payload is equal

	edges := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindEdge)

	if got := acceptanceEdgeReasons(edges); !reflect.DeepEqual(got, []string{"largest_output"}) {
		t.Errorf("expected only largest_output, got %v", got)
	}
	if got := acceptanceLedgerIndexes(edges); !reflect.DeepEqual(got, []int{0}) {
		t.Errorf("expected entry 0, got %v", got)
	}
}

// T50 (E-A23): payload size is the length of the compact JSON in bytes, not runes and not the indented text.
func TestSelectAcceptanceSamplesComparesPayloadsByCompactBytes(t *testing.T) {
	run := acceptanceSelectorRun(acceptanceSelectorEntries(20))
	for index := range run.Ledger {
		run.Ledger[index].Payload = json.RawMessage(`{"text":"same","more":"xxxxxxxxxxxxxxxxxxxxx"}`)
	}
	run.Ledger[2].Payload = json.RawMessage(`"` + strings.Repeat("日", 30) + `"`) // 92 bytes, 32 runes
	run.Ledger[6].Payload = json.RawMessage(`"` + strings.Repeat("x", 60) + `"`) // 62 bytes, 62 runes
	run.Ledger[1].Payload = json.RawMessage("{   \"a\"  :  1   }")               // 7 bytes once compact

	edges := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindEdge)

	if got := acceptanceEdgeReasons(edges); !reflect.DeepEqual(got, []string{"largest_output", "smallest_output"}) {
		t.Fatalf("expected largest then smallest, got %v", got)
	}
	if got := acceptanceLedgerIndexes(edges); !reflect.DeepEqual(got, []int{2, 1}) {
		t.Errorf("expected entries 2 (largest by bytes) and 1 (smallest compact), got %v", got)
	}
}

// T57 (E-A34): a fire that started more than once (retries) matches ledger entries of any of its run ids.
func TestSelectAcceptanceSamplesMatchesFaultedFireToAnyFireStartedRunID(t *testing.T) {
	entries := acceptanceSelectorEntries(20)
	entries[5].RunID = "fire-5-other"
	run := acceptanceSelectorRun(entries)
	run.Transcript = []verifymodels.TranscriptEvent{
		acceptanceTranscriptEvent("fire_started", `{"fire":3,"fire_run_id":"fire-5"}`),
		acceptanceTranscriptEvent("fire_started", `{"fire":3,"fire_run_id":"fire-6"}`),
		acceptanceTranscriptEvent("fault_injected", `{"fire":3}`),
	}

	edges := acceptanceSamplesOfKind(verify.SelectAcceptanceSamples(run), verifymodels.AcceptanceSampleKindEdge)

	if got := acceptanceLedgerIndexes(edges); len(got) == 0 || got[0] != 6 || edges[0].EdgeReason != verifymodels.AcceptanceEdgeReasonFaultedFire {
		t.Errorf("expected faulted_fire on entry 6 (the second fire_started), got %+v", edges)
	}
}
