package research_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Run ids of an earlier research run, as a crash would leave them in facets.json.
const (
	researchFacetOldRunIDBestPractice = "run-20261127T080000-aaaaaa"
	researchFacetOldRunIDPlatform     = "run-20261127T080000-bbbbbb"
	researchFacetOldRunIDLegal        = "run-20261127T080000-cccccc"
	researchFacetOldRunIDFailureModes = "run-20261127T080000-dddddd"
	researchFacetOldRunIDOther        = "run-20261127T080000-eeeeee"
)

// researchFacetWriteJSON writes any value as JSON straight into the store, bypassing the production repository.
func researchFacetWriteJSON(t *testing.T, store types.FileStore, relativePath string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal %s failed: %v", relativePath, err)
	}
	if err := store.WriteFile(relativePath, data); err != nil {
		t.Fatalf("write %s failed: %v", relativePath, err)
	}
}

// researchFacetWriteText writes raw text into the store.
func researchFacetWriteText(t *testing.T, store types.FileStore, relativePath string, text string) {
	t.Helper()
	if err := store.WriteFile(relativePath, []byte(text)); err != nil {
		t.Fatalf("write %s failed: %v", relativePath, err)
	}
}

// researchFacetRequireAllAppended fails unless every facet in facets.json is appended.
func researchFacetRequireAllAppended(t *testing.T, store types.FileStore) *researchmodels.FacetProgress {
	t.Helper()
	progress := researchFacetRequireProgress(t, store)
	for _, facet := range researchFacetTestOrder() {
		researchFacetRequireStatus(t, progress, facet, researchmodels.FacetStatusAppended)
	}
	return progress
}

// T14
func TestRunFacetsCheckpointsRunningBeforeTheFanOut(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 2), readProgressFrom: fixture.memoryStore}
	}

	_, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for index, facet := range researchFacetTestOrder() {
		progress := fixture.core.progressDuringRun[index]
		if fixture.core.progressReadErrors[index] != nil || progress == nil {
			t.Fatalf("%s: facets.json was not readable during the run: %v", facet, fixture.core.progressReadErrors[index])
		}
		if progress.IntentHash != researchFacetTestHash || !progress.CreatedAt.Equal(testutil.FixedTime) {
			t.Errorf("%s: unexpected progress header %+v", facet, progress)
		}
		if len(progress.Facets) != 6 {
			t.Fatalf("%s: expected six records during the run, got %d", facet, len(progress.Facets))
		}
		for _, record := range progress.Facets {
			if record.Status != researchmodels.FacetStatusRunning || record.Attempts != 1 || record.RunID == "" {
				t.Errorf("%s: expected every record running with attempt 1 and a run id, got %+v", facet, record)
			}
			if record.StartedAt == nil || !record.StartedAt.Equal(testutil.FixedTime) {
				t.Errorf("%s: expected started_at %v, got %v", facet, testutil.FixedTime, record.StartedAt)
			}
		}
		if ownRecord := researchFacetRecord(t, progress, facet); ownRecord.RunID != fixture.core.requests[index].RunID {
			t.Errorf("%s: saved run id %q differs from the request's %q", facet, ownRecord.RunID, fixture.core.requests[index].RunID)
		}
	}
}

// T15
func TestRunFacetsResumeRunsOnlyUnfinishedFacets(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	progress := researchFacetPendingProgress()
	researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetBestPractice, Status: researchmodels.FacetStatusFailed, Attempts: 1, RunID: researchFacetOldRunIDBestPractice, FailureCode: "max_turns", FailureReason: "stopped at max_turns"})
	researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetPlatform, Status: researchmodels.FacetStatusRunning, Attempts: 1, RunID: researchFacetOldRunIDPlatform})
	researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusRunning, Attempts: 1, RunID: researchFacetOldRunIDLegal})
	researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetFailureModes, Status: researchmodels.FacetStatusFailed, Attempts: 1, RunID: researchFacetOldRunIDFailureModes, FailureCode: "adapter_error", FailureReason: "connection reset"})
	researchFacetSeedProgress(t, fixture.memoryStore, progress)
	researchFacetSeedOutput(t, fixture.memoryStore, researchmodels.ClaimFacetBestPractice, researchFacetOldRunIDBestPractice, 2)
	researchFacetSeedOutput(t, fixture.memoryStore, researchmodels.ClaimFacetPlatform, researchFacetOldRunIDPlatform, 2)

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedRuns := map[string]int{
		researchmodels.ClaimFacetBestPractice: 0, researchmodels.ClaimFacetPlatform: 0,
		researchmodels.ClaimFacetLegal: 1, researchmodels.ClaimFacetFailureModes: 1, researchmodels.ClaimFacetPriorArt: 1, researchmodels.ClaimFacetBenchmarks: 1,
	}
	for facet, expectedCount := range expectedRuns {
		if fixture.core.callsFor(facet) != expectedCount {
			t.Errorf("expected %d runs of %s, got %d", expectedCount, facet, fixture.core.callsFor(facet))
		}
	}
	if !reflect.DeepEqual(researchFacetClaimIDs(claims), researchFacetClaimIDRange(1, 12)) || claims[0].Facet != researchmodels.ClaimFacetBestPractice {
		t.Errorf("expected C1…C12 starting with the staged best_practice claims, got %v", researchFacetClaimIDs(claims))
	}
	finalProgress := researchFacetRequireAllAppended(t, fixture.memoryStore)
	expectedAttempts := map[string]int{
		researchmodels.ClaimFacetBestPractice: 1, researchmodels.ClaimFacetPlatform: 1,
		researchmodels.ClaimFacetLegal: 2, researchmodels.ClaimFacetFailureModes: 2, researchmodels.ClaimFacetPriorArt: 1, researchmodels.ClaimFacetBenchmarks: 1,
	}
	for facet, attempts := range expectedAttempts {
		if record := researchFacetRecord(t, finalProgress, facet); record.Attempts != attempts {
			t.Errorf("expected %s attempts %d, got %d", facet, attempts, record.Attempts)
		}
	}
	if legalRunID := fixture.core.requests[researchFacetTestIndex(researchmodels.ClaimFacetLegal)].RunID; legalRunID == researchFacetOldRunIDLegal {
		t.Error("expected legal to get a new run id")
	}
}

// T16
func TestRunFacetsTreatsStagedFileWithoutRecordAsDone(t *testing.T) {
	testCases := []struct {
		name              string
		legalRecord       researchmodels.FacetRecord
		stagedRunID       string
		expectedLegalRuns int
	}{
		{
			name:              "running record and a staged file with the same run id",
			legalRecord:       researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusRunning, Attempts: 1, RunID: researchFacetOldRunIDLegal},
			stagedRunID:       researchFacetOldRunIDLegal,
			expectedLegalRuns: 0,
		},
		{
			name:              "running record and a staged file of another run",
			legalRecord:       researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusRunning, Attempts: 1, RunID: researchFacetOldRunIDLegal},
			stagedRunID:       researchFacetOldRunIDOther,
			expectedLegalRuns: 1,
		},
		{
			name:              "record without a run id and a staged file without a run id",
			legalRecord:       researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusPending},
			stagedRunID:       "",
			expectedLegalRuns: 1,
		},
		{
			name:              "record without a run id and a staged file with a run id",
			legalRecord:       researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusPending},
			stagedRunID:       researchFacetOldRunIDOther,
			expectedLegalRuns: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			progress := researchFacetPendingProgress()
			researchFacetSetRecord(progress, testCase.legalRecord)
			researchFacetSeedProgress(t, fixture.memoryStore, progress)
			researchFacetWriteJSON(t, fixture.memoryStore, researchFacetOutputPath(researchmodels.ClaimFacetLegal), researchmodels.FacetOutput{
				SchemaVersion: researchmodels.CurrentFacetProgressSchemaVersion,
				Facet:         researchmodels.ClaimFacetLegal,
				RunID:         testCase.stagedRunID,
				Claims:        researchFacetStagedClaims(researchmodels.ClaimFacetLegal, 2),
			})

			claims, err := fixture.runFacets()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if fixture.core.callsFor(researchmodels.ClaimFacetLegal) != testCase.expectedLegalRuns {
				t.Errorf("expected %d runs of legal, got %d", testCase.expectedLegalRuns, fixture.core.callsFor(researchmodels.ClaimFacetLegal))
			}
			if fixture.core.totalCalls() != 5+testCase.expectedLegalRuns {
				t.Errorf("expected every other facet to run once, got %d runs", fixture.core.totalCalls())
			}
			if len(claims) != 12 {
				t.Errorf("expected 12 claims, got %d", len(claims))
			}
		})
	}

	t.Run("facets.json deleted while old staged files remain", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		for _, facet := range researchFacetTestOrder() {
			researchFacetSeedOutput(t, fixture.memoryStore, facet, researchFacetOldRunIDOther, 1)
		}

		claims, err := fixture.runFacets()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		for _, facet := range researchFacetTestOrder() {
			if fixture.core.callsFor(facet) != 1 {
				t.Errorf("expected %s to run again, got %d runs", facet, fixture.core.callsFor(facet))
			}
		}
		if len(claims) != 12 {
			t.Errorf("expected the 12 new claims, not the old staged ones, got %d", len(claims))
		}
	})
}

// T17
func TestRunFacetsFinishesAnInterruptedAppendWithoutDuplicates(t *testing.T) {
	testCases := []struct {
		name                string
		claimsAlreadyInFile int
		expectedAppendCalls int
	}{
		{name: "crash after three of five claims", claimsAlreadyInFile: 3, expectedAppendCalls: 1},
		{name: "crash after every claim was written", claimsAlreadyInFile: 5, expectedAppendCalls: 0},
		{name: "crash before any claim was written", claimsAlreadyInFile: 0, expectedAppendCalls: 1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			plannedIDs := researchFacetClaimIDRange(1, 5)
			progress := researchFacetPendingProgress()
			for _, facet := range researchFacetTestOrder() {
				researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: facet, Status: researchmodels.FacetStatusAppended, Attempts: 1, RunID: researchFacetOldRunIDOther})
			}
			researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusAppending, Attempts: 1, RunID: researchFacetOldRunIDLegal, ClaimCount: 5, PlannedClaimIDs: plannedIDs})
			researchFacetSeedProgress(t, fixture.memoryStore, progress)
			researchFacetSeedOutput(t, fixture.memoryStore, researchmodels.ClaimFacetLegal, researchFacetOldRunIDLegal, 5)
			stagedClaims := researchFacetStagedClaims(researchmodels.ClaimFacetLegal, 5)
			for index := range stagedClaims {
				stagedClaims[index].ID = plannedIDs[index]
			}
			researchFacetSeedClaims(t, fixture, stagedClaims[:testCase.claimsAlreadyInFile])
			appendCalls := 0
			fixture.fileStore = facetCountingAppendStore{FileStore: fixture.memoryStore, appendCalls: &appendCalls}

			claims, err := fixture.runFacets()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
			if appendCalls != testCase.expectedAppendCalls {
				t.Errorf("expected %d append calls, got %d", testCase.expectedAppendCalls, appendCalls)
			}
			fileClaims := researchFacetClaimsInFile(t, fixture.memoryStore)
			if !reflect.DeepEqual(fileClaims, stagedClaims) {
				t.Errorf("expected exactly the five planned claims once each\nexpected %v\ngot      %v", researchFacetClaimIDs(stagedClaims), researchFacetClaimIDs(fileClaims))
			}
			if !reflect.DeepEqual(claims, stagedClaims) {
				t.Errorf("expected the five planned claims back, got %v", researchFacetClaimIDs(claims))
			}
			researchFacetRequireAllAppended(t, fixture.memoryStore)
		})
	}
}

// T18
func TestRunFacetsAfterCompletionCallsNoAgent(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	firstClaims, firstError := fixture.runFacets()
	claimsTextBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath)

	secondClaims, secondError := fixture.runFacets()

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if fixture.core.totalCalls() != 6 {
		t.Errorf("expected no agent call on the second run, got %d calls in total", fixture.core.totalCalls())
	}
	if !reflect.DeepEqual(firstClaims, secondClaims) {
		t.Errorf("expected the same claims, got %v and %v", researchFacetClaimIDs(firstClaims), researchFacetClaimIDs(secondClaims))
	}
	if claimsTextAfter := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath); claimsTextAfter != claimsTextBefore {
		t.Error("expected claims.jsonl to be unchanged")
	}
}

// T19
func TestRunFacetsWithProgressOfAnotherIntentReturnsConflict(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	progress := researchFacetPendingProgress()
	progress.IntentHash = researchFacetTestOtherHash
	researchFacetSeedProgress(t, fixture.memoryStore, progress)
	bytesBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath)

	_, err := fixture.runFacets()

	var conflictError *researcherrors.ErrFacetProgressForOtherIntent
	if !errors.As(err, &conflictError) {
		t.Fatalf("expected ErrFacetProgressForOtherIntent, got %T: %v", err, err)
	}
	if conflictError.ProgressHash != researchFacetTestOtherHash || conflictError.IntentHash != researchFacetTestHash {
		t.Errorf("unexpected hashes %+v", *conflictError)
	}
	researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeConflict, "facet_progress_other_intent")
	expectedMessage := "research/facets.json belongs to another intent (01234567, signed intent is 9f2c4a7e); run the research from scratch (run_research with from_scratch), which asks the person first"
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	if bytesAfter := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath); bytesAfter != bytesBefore {
		t.Error("expected facets.json to be unchanged")
	}
	if fixture.core.totalCalls() != 0 {
		t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
	}
}

// T32
func TestRunFacetsOtherIntentConflictWithShortHashes(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.intentService.hash = "de"
	intent := researchFacetSignedIntent()
	intent.Signature.ContentHash = "de"
	progress := researchFacetPendingProgress()
	progress.IntentHash = "abc"
	researchFacetWriteJSON(t, fixture.memoryStore, researchFacetProgressPath, progress)

	_, err := fixture.service().RunFacets(t.Context(), intent)

	var conflictError *researcherrors.ErrFacetProgressForOtherIntent
	if !errors.As(err, &conflictError) {
		t.Fatalf("expected ErrFacetProgressForOtherIntent, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "(abc, signed intent is de)") {
		t.Errorf("expected short hashes in full, got %q", err.Error())
	}
}

// T30
func TestRunFacetsWithCorruptProgressFileStopsWithoutOverwriting(t *testing.T) {
	testCases := []struct {
		name             string
		content          string
		expectedNewerVer bool
	}{
		{name: "not JSON", content: "{"},
		{name: "empty file", content: ""},
		{name: "unknown key", content: `{"schema_version":1,"intent_hash":"` + researchFacetTestHash + `","facets":[],"surprise":true}`},
		{name: "no schema_version", content: `{"intent_hash":"` + researchFacetTestHash + `","facets":[]}`},
		{name: "newer schema_version", content: `{"schema_version":2,"intent_hash":"` + researchFacetTestHash + `","facets":[]}`, expectedNewerVer: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			researchFacetWriteText(t, fixture.memoryStore, researchFacetProgressPath, testCase.content)

			_, err := fixture.runFacets()

			if testCase.expectedNewerVer {
				var versionError *researcherrors.ErrUnsupportedFacetProgressVersion
				if !errors.As(err, &versionError) || versionError.FoundVersion != 2 || versionError.SupportedVersion != 1 {
					t.Fatalf("expected ErrUnsupportedFacetProgressVersion 2 > 1, got %v", err)
				}
				researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "facet_progress_version_unsupported")
				if !strings.HasSuffix(err.Error(), "reads up to 1 (upgrade forge)") {
					t.Errorf("unexpected message %q", err.Error())
				}
			} else {
				researchFacetRequireCorrupt(t, err, researchFacetProgressPath)
				if !strings.HasPrefix(err.Error(), "runs/current/work/research/facets.json is corrupt: ") {
					t.Errorf("unexpected message %q", err.Error())
				}
			}
			if after := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath); after != testCase.content {
				t.Errorf("expected facets.json unchanged, got %q", after)
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
		})
	}
}

// T31
func TestRunFacetsWithMalformedFacetListReturnsCorrupt(t *testing.T) {
	testCases := []struct {
		name   string
		mutate func(progress *researchmodels.FacetProgress)
	}{
		{name: "five records", mutate: func(progress *researchmodels.FacetProgress) { progress.Facets = progress.Facets[:5] }},
		{name: "seven records", mutate: func(progress *researchmodels.FacetProgress) {
			progress.Facets = append(progress.Facets, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusPending})
		}},
		{name: "a duplicate facet", mutate: func(progress *researchmodels.FacetProgress) {
			progress.Facets[3].Facet = researchmodels.ClaimFacetLegal
		}},
		{name: "an unknown facet name", mutate: func(progress *researchmodels.FacetProgress) { progress.Facets[2].Facet = "../x" }},
		{name: "an unknown status", mutate: func(progress *researchmodels.FacetProgress) { progress.Facets[0].Status = "done" }},
		{name: "facets out of PRD order", mutate: func(progress *researchmodels.FacetProgress) {
			progress.Facets[0], progress.Facets[1] = progress.Facets[1], progress.Facets[0]
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			progress := researchFacetPendingProgress()
			testCase.mutate(progress)
			researchFacetWriteJSON(t, fixture.memoryStore, researchFacetProgressPath, progress)
			bytesBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath)

			_, err := fixture.runFacets()

			researchFacetRequireCorrupt(t, err, researchFacetProgressPath)
			if after := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath); after != bytesBefore {
				t.Error("expected facets.json unchanged")
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
		})
	}
}

// T33
func TestRunFacetsWithCorruptStagedOutputReturnsCorrupt(t *testing.T) {
	legalOutputPath := researchFacetOutputPath(researchmodels.ClaimFacetLegal)
	testCases := []struct {
		name             string
		content          string
		expectedNewerVer bool
	}{
		{name: "not JSON", content: "{"},
		{name: "unknown key", content: `{"schema_version":1,"facet":"legal","run_id":"` + researchFacetOldRunIDLegal + `","claims":[],"verified":true}`},
		{name: "no schema_version", content: `{"facet":"legal","run_id":"` + researchFacetOldRunIDLegal + `","claims":[]}`},
		{name: "newer schema_version", content: `{"schema_version":3,"facet":"legal","run_id":"` + researchFacetOldRunIDLegal + `","claims":[]}`, expectedNewerVer: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			progress := researchFacetPendingProgress()
			researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusRunning, Attempts: 1, RunID: researchFacetOldRunIDLegal})
			researchFacetSeedProgress(t, fixture.memoryStore, progress)
			researchFacetWriteText(t, fixture.memoryStore, legalOutputPath, testCase.content)
			progressBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath)

			_, err := fixture.runFacets()

			if testCase.expectedNewerVer {
				var versionError *researcherrors.ErrUnsupportedFacetProgressVersion
				if !errors.As(err, &versionError) || versionError.FileName != legalOutputPath {
					t.Fatalf("expected ErrUnsupportedFacetProgressVersion for %s, got %v", legalOutputPath, err)
				}
			} else {
				researchFacetRequireCorrupt(t, err, legalOutputPath)
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
			if after := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath); after != progressBefore {
				t.Error("expected facets.json unchanged")
			}
		})
	}
}

// T34
func TestRunFacetsRerunsOnlyTheFacetThatDidNotFinish(t *testing.T) {
	t.Run("a facet that failed in the previous run", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		fixture.core.answers[researchmodels.ClaimFacetPlatform] = facetFakeAnswer{stopReason: coreadapters.StopReasonMaxTurns}
		_, firstError := fixture.runFacets()
		firstPlatformRunID := fixture.core.requests[researchFacetTestIndex(researchmodels.ClaimFacetPlatform)].RunID
		fixture.core.answers = map[string]facetFakeAnswer{}

		claims, err := fixture.runFacets()

		_ = researchFacetRequireFacetsFailed(t, firstError, []string{researchmodels.ClaimFacetPlatform})
		if err != nil {
			t.Fatalf("expected the second run to finish, got %v", err)
		}
		for _, facet := range researchFacetTestOrder() {
			expectedRuns := 1
			if facet == researchmodels.ClaimFacetPlatform {
				expectedRuns = 2
			}
			if fixture.core.callsFor(facet) != expectedRuns {
				t.Errorf("expected %d runs of %s, got %d", expectedRuns, facet, fixture.core.callsFor(facet))
			}
		}
		progress := researchFacetRequireAllAppended(t, fixture.memoryStore)
		platformRecord := researchFacetRecord(t, progress, researchmodels.ClaimFacetPlatform)
		if platformRecord.Attempts != 2 || platformRecord.RunID == firstPlatformRunID || platformRecord.FailureCode != "" {
			t.Errorf("expected platform attempt 2 with a new run id and no failure, got %+v", platformRecord)
		}
		if len(claims) != 12 {
			t.Errorf("expected 12 claims, got %d", len(claims))
		}
	})

	t.Run("a pending facet left by a cancel with an old run id", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		progress := researchFacetPendingProgress()
		for _, facet := range researchFacetTestOrder() {
			researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: facet, Status: researchmodels.FacetStatusStaged, Attempts: 1, RunID: researchFacetOldRunIDOther, ClaimCount: 2})
			researchFacetSeedOutput(t, fixture.memoryStore, facet, researchFacetOldRunIDOther, 2)
		}
		researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetPlatform, Status: researchmodels.FacetStatusPending, Attempts: 1, RunID: researchFacetOldRunIDPlatform})
		researchFacetSeedProgress(t, fixture.memoryStore, progress)
		if err := fixture.memoryStore.DeleteFile(researchFacetOutputPath(researchmodels.ClaimFacetPlatform)); err != nil {
			t.Fatalf("remove platform output failed: %v", err)
		}

		claims, err := fixture.runFacets()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if fixture.core.totalCalls() != 1 || fixture.core.callsFor(researchmodels.ClaimFacetPlatform) != 1 {
			t.Errorf("expected only platform to run, got %v", fixture.core.calls)
		}
		platformRequest := fixture.core.requests[researchFacetTestIndex(researchmodels.ClaimFacetPlatform)]
		if platformRequest.RunID == researchFacetOldRunIDPlatform || !researchFacetRunIDPattern.MatchString(platformRequest.RunID) {
			t.Errorf("expected a fresh run id, got %q", platformRequest.RunID)
		}
		finalProgress := researchFacetRequireAllAppended(t, fixture.memoryStore)
		if record := researchFacetRecord(t, finalProgress, researchmodels.ClaimFacetPlatform); record.Attempts != 2 {
			t.Errorf("expected platform attempt 2, got %d", record.Attempts)
		}
		if len(claims) != 12 {
			t.Errorf("expected 12 claims, got %d", len(claims))
		}
	})
}

// T37
func TestRunFacetsAfterAFailedProgressSaveAroundTheAppendResumesWithoutDuplicates(t *testing.T) {
	testCases := []struct {
		name                     string
		failWhenProgressContains string
		claimsWrittenBeforeError bool
	}{
		{name: "the appending checkpoint cannot be saved", failWhenProgressContains: `"appending"`, claimsWrittenBeforeError: false},
		{name: "the final appended save fails after a good append", failWhenProgressContains: `"appended"`, claimsWrittenBeforeError: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			fixture.fileStore = facetWriteFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetProgressPath, failWhenContains: testCase.failWhenProgressContains}
			_, firstError := fixture.runFacets()
			claimsExistAfterFailure := researchFacetFileExists(t, fixture.memoryStore, researchFacetClaimsPath)
			fixture.fileStore = fixture.memoryStore

			claims, err := fixture.runFacets()

			researchFacetRequireSaving(t, firstError, researchFacetProgressPath)
			if claimsExistAfterFailure != testCase.claimsWrittenBeforeError {
				t.Errorf("expected claims written before the error: %v, got %v", testCase.claimsWrittenBeforeError, claimsExistAfterFailure)
			}
			if err != nil {
				t.Fatalf("expected the rerun to finish, got %v", err)
			}
			if fixture.core.totalCalls() != 6 {
				t.Errorf("expected no new agent call, got %d calls in total", fixture.core.totalCalls())
			}
			if fileIDs := researchFacetClaimIDs(researchFacetClaimsInFile(t, fixture.memoryStore)); !reflect.DeepEqual(fileIDs, researchFacetClaimIDRange(1, 12)) {
				t.Errorf("expected C1…C12 once each, got %v", fileIDs)
			}
			if len(claims) != 12 {
				t.Errorf("expected 12 claims, got %d", len(claims))
			}
			researchFacetRequireAllAppended(t, fixture.memoryStore)
		})
	}
}

// T41
func TestRunFacetsRecoversStagedOutputsAfterTheProgressSaveFails(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.fileStore = facetWriteFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetProgressPath, failWhenContains: `"staged"`}
	_, firstError := fixture.runFacets()
	fixture.fileStore = fixture.memoryStore

	claims, err := fixture.runFacets()

	researchFacetRequireSaving(t, firstError, researchFacetProgressPath)
	if err != nil {
		t.Fatalf("expected the rerun to finish, got %v", err)
	}
	if fixture.core.totalCalls() != 6 {
		t.Errorf("expected the staged outputs to be reused without a new run, got %d calls in total", fixture.core.totalCalls())
	}
	if len(claims) != 12 {
		t.Errorf("expected 12 claims, got %d", len(claims))
	}
	researchFacetRequireAllAppended(t, fixture.memoryStore)
}

// researchFacetSeedInterruptedAppend leaves the state of a crash during the append: legal is appending with
// planned ids C1–C5, every other facet is appended, and claims.jsonl holds C1–C3. The legal staged output
// carries stagedRunID and stagedClaimCount claims; a stagedClaimCount of 0 means no staged file at all.
func researchFacetSeedInterruptedAppend(t *testing.T, fixture *researchFacetTestFixture, stagedRunID string, stagedClaimCount int) {
	t.Helper()
	plannedIDs := researchFacetClaimIDRange(1, 5)
	progress := researchFacetPendingProgress()
	for _, facet := range researchFacetTestOrder() {
		researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: facet, Status: researchmodels.FacetStatusAppended, Attempts: 1, RunID: researchFacetOldRunIDOther})
	}
	researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusAppending, Attempts: 1, RunID: researchFacetOldRunIDLegal, ClaimCount: 5, PlannedClaimIDs: plannedIDs})
	researchFacetSeedProgress(t, fixture.memoryStore, progress)
	if stagedClaimCount > 0 {
		researchFacetSeedOutput(t, fixture.memoryStore, researchmodels.ClaimFacetLegal, stagedRunID, stagedClaimCount)
	}
	claimsInFile := researchFacetStagedClaims(researchmodels.ClaimFacetLegal, 3)
	for index := range claimsInFile {
		claimsInFile[index].ID = plannedIDs[index]
	}
	researchFacetSeedClaims(t, fixture, claimsInFile)
}

// T45
func TestRunFacetsRefusesAStagedOutputThatDoesNotMatchTheInterruptedAppend(t *testing.T) {
	testCases := []struct {
		name             string
		stagedRunID      string
		stagedClaimCount int
	}{
		{name: "staged output of another run", stagedRunID: researchFacetOldRunIDOther, stagedClaimCount: 5},
		{name: "fewer staged claims than planned ids", stagedRunID: researchFacetOldRunIDLegal, stagedClaimCount: 3},
		{name: "more staged claims than planned ids", stagedRunID: researchFacetOldRunIDLegal, stagedClaimCount: 6},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			researchFacetSeedInterruptedAppend(t, fixture, testCase.stagedRunID, testCase.stagedClaimCount)
			claimsBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath)
			progressBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath)

			_, err := fixture.runFacets()

			researchFacetRequireCorrupt(t, err, researchFacetOutputPath(researchmodels.ClaimFacetLegal))
			if claimsAfter := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath); claimsAfter != claimsBefore {
				t.Errorf("expected claims.jsonl unchanged, got %q", claimsAfter)
			}
			if progressAfter := researchFacetReadText(t, fixture.memoryStore, researchFacetProgressPath); progressAfter != progressBefore {
				t.Error("expected facets.json unchanged")
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
		})
	}
}

// T46
func TestRunFacetsWithAMissingStagedOutputReturnsLoadingError(t *testing.T) {
	t.Run("an appending facet without its staged output", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		researchFacetSeedInterruptedAppend(t, fixture, researchFacetOldRunIDLegal, 0)
		claimsBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath)

		_, err := fixture.runFacets()

		researchFacetRequireLoading(t, err, researchFacetOutputPath(researchmodels.ClaimFacetLegal))
		if claimsAfter := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath); claimsAfter != claimsBefore {
			t.Errorf("expected claims.jsonl unchanged, got %q", claimsAfter)
		}
		researchFacetRequireStatus(t, researchFacetRequireProgress(t, fixture.memoryStore), researchmodels.ClaimFacetLegal, researchmodels.FacetStatusAppending)
	})

	t.Run("a staged facet without its staged output", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		progress := researchFacetPendingProgress()
		researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusStaged, Attempts: 1, RunID: researchFacetOldRunIDLegal, ClaimCount: 2})
		researchFacetSeedProgress(t, fixture.memoryStore, progress)

		_, err := fixture.runFacets()

		researchFacetRequireLoading(t, err, researchFacetOutputPath(researchmodels.ClaimFacetLegal))
		if researchFacetFileExists(t, fixture.memoryStore, researchFacetClaimsPath) {
			t.Error("expected no claim to be appended")
		}
		if fixture.core.callsFor(researchmodels.ClaimFacetLegal) != 0 {
			t.Errorf("expected legal not to run again, got %d runs", fixture.core.callsFor(researchmodels.ClaimFacetLegal))
		}
	})
}

// T47
func TestRunFacetsKeepsTheInterruptedAppendWhenAppendingFails(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	researchFacetSeedInterruptedAppend(t, fixture, researchFacetOldRunIDLegal, 5)
	claimsBefore := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath)
	fixture.fileStore = facetAppendFailingStore{FileStore: fixture.memoryStore}

	_, err := fixture.runFacets()

	var savingError *researcherrors.ErrSavingResearch
	if !errors.As(err, &savingError) || savingError.FileName != researchFacetClaimsPath || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingResearch for claims.jsonl keeping the disk error, got %T: %v", err, err)
	}
	if claimsAfter := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath); claimsAfter != claimsBefore {
		t.Errorf("expected claims.jsonl unchanged, got %q", claimsAfter)
	}
	researchFacetRequireStatus(t, researchFacetRequireProgress(t, fixture.memoryStore), researchmodels.ClaimFacetLegal, researchmodels.FacetStatusAppending)
	if fixture.core.totalCalls() != 0 {
		t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
	}
}
