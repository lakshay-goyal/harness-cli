package researchrepositories_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	researchrepositories "harness_cli/internal/repositories/researchrepositories"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Facet progress paths, written out so the test checks the contract.
const (
	facetProgressTestFile      = "runs/current/work/research/facets.json"
	facetProgressTestLegalFile = "runs/current/work/research/facet_outputs/legal.json"
	facetProgressTestHash      = "9f2c4a7e1b3d5f60718293a4b5c6d7e8f9012345678901234567890abcdef012"
	facetProgressTestRunID     = "run-20261128T090000-a1b2c3"
)

// facetProgressTestProgress is a version-1 progress with one record of every status.
func facetProgressTestProgress() *researchmodels.FacetProgress {
	startedAt := testutil.FixedTime
	return &researchmodels.FacetProgress{
		SchemaVersion: researchmodels.CurrentFacetProgressSchemaVersion,
		IntentHash:    facetProgressTestHash,
		CreatedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
		Facets: []researchmodels.FacetRecord{
			{Facet: researchmodels.ClaimFacetBestPractice, Status: researchmodels.FacetStatusAppended, Attempts: 1, RunID: facetProgressTestRunID, SessionID: "sess-1", StartedAt: &startedAt, FinishedAt: &startedAt, ClaimCount: 2, PlannedClaimIDs: []string{"C1", "C2"}, CostUSD: 0.42},
			{Facet: researchmodels.ClaimFacetPlatform, Status: researchmodels.FacetStatusAppending, Attempts: 1, RunID: "run-20261128T090000-d4e5f6", ClaimCount: 1, PlannedClaimIDs: []string{"C3"}, CostUSD: 0.51},
			{Facet: researchmodels.ClaimFacetLegal, Status: researchmodels.FacetStatusRunning, Attempts: 1, RunID: "run-20261128T090000-0a0b0c", StartedAt: &startedAt},
			{Facet: researchmodels.ClaimFacetFailureModes, Status: researchmodels.FacetStatusFailed, Attempts: 2, RunID: "run-20261128T090000-112233", CostUSD: 0.3, FailureCode: "max_turns", FailureReason: "stopped at max_turns"},
			{Facet: researchmodels.ClaimFacetPriorArt, Status: researchmodels.FacetStatusStaged, Attempts: 1, RunID: "run-20261128T090000-445566", ClaimCount: 0},
			{Facet: researchmodels.ClaimFacetBenchmarks, Status: researchmodels.FacetStatusPending},
		},
	}
}

// facetProgressTestOutput is a staged legal output with one claim and no id.
func facetProgressTestOutput() *researchmodels.FacetOutput {
	claim := testutil.NewTestClaim("", researchmodels.ClaimFacetLegal, researchmodels.ClaimLevelMust)
	claim.Status = researchmodels.ClaimStatusUnverified
	claim.CheckedAt = nil
	claim.SchemaVersion = researchmodels.CurrentClaimSchemaVersion
	return &researchmodels.FacetOutput{
		SchemaVersion: researchmodels.CurrentFacetOutputSchemaVersion,
		Facet:         researchmodels.ClaimFacetLegal,
		RunID:         facetProgressTestRunID,
		Claims:        []researchmodels.Claim{claim},
	}
}

// facetProgressRequireCorrupt fails unless err is ErrFacetProgressCorrupt for the file with exit 1.
func facetProgressRequireCorrupt(t *testing.T, err error, fileName string) *researcherrors.ErrFacetProgressCorrupt {
	t.Helper()
	var corruptError *researcherrors.ErrFacetProgressCorrupt
	if !errors.As(err, &corruptError) {
		t.Fatalf("expected ErrFacetProgressCorrupt, got %T: %v", err, err)
	}
	if corruptError.FileName != fileName {
		t.Errorf("expected file %q, got %q", fileName, corruptError.FileName)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
	if !strings.HasPrefix(err.Error(), fileName+" is corrupt: ") {
		t.Errorf("unexpected message %q", err.Error())
	}
	return corruptError
}

// facetProgressRequireUnsupported fails unless err is ErrUnsupportedFacetProgressVersion for the file.
func facetProgressRequireUnsupported(t *testing.T, err error, fileName string, foundVersion int) {
	t.Helper()
	var versionError *researcherrors.ErrUnsupportedFacetProgressVersion
	if !errors.As(err, &versionError) {
		t.Fatalf("expected ErrUnsupportedFacetProgressVersion, got %T: %v", err, err)
	}
	expectedSupported := 1
	if strings.Contains(fileName, "facet_outputs") {
		expectedSupported = researchmodels.CurrentFacetOutputSchemaVersion
	}
	if versionError.FileName != fileName || versionError.FoundVersion != foundVersion || versionError.SupportedVersion != expectedSupported {
		t.Errorf("unexpected version error %+v", *versionError)
	}
	expectedMessage := fileName + " has schema_version " + fmt.Sprint(foundVersion) + ", but this forge reads up to " + fmt.Sprint(expectedSupported) + " (upgrade forge)"
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T02
func TestFacetProgressRepositoryRoundTripsAndRejectsBadFiles(t *testing.T) {
	t.Run("progress and staged output round trip", func(t *testing.T) {
		store := storage.NewMemoryFileStore()
		repository := researchrepositories.NewFacetProgressRepository(store)
		progress := facetProgressTestProgress()
		output := facetProgressTestOutput()

		saveProgressError := repository.SaveFacetProgress(progress)
		saveOutputError := repository.SaveFacetOutput(output)
		foundProgress, findProgressError := repository.FindFacetProgress()
		foundOutput, findOutputError := repository.FindFacetOutput(researchmodels.ClaimFacetLegal)

		if saveProgressError != nil || saveOutputError != nil || findProgressError != nil || findOutputError != nil {
			t.Fatalf("expected no errors, got %v, %v, %v, %v", saveProgressError, saveOutputError, findProgressError, findOutputError)
		}
		if marshalForCompare(t, foundProgress) != marshalForCompare(t, progress) {
			t.Errorf("progress did not round trip\nsaved %s\nfound %s", marshalForCompare(t, progress), marshalForCompare(t, foundProgress))
		}
		if !reflect.DeepEqual(foundOutput, output) {
			t.Errorf("output did not round trip\nsaved %+v\nfound %+v", output, foundOutput)
		}
		if text := readStoredText(t, store, facetProgressTestFile); !strings.Contains(text, "\n  \"schema_version\": 1") {
			t.Errorf("expected indented JSON in facets.json, got %s", text)
		}
		if !requireFileExists(t, store, facetProgressTestLegalFile) {
			t.Error("expected the staged output in research/facet_outputs/legal.json")
		}
	})

	t.Run("missing files are fs.ErrNotExist", func(t *testing.T) {
		repository := researchrepositories.NewFacetProgressRepository(storage.NewMemoryFileStore())

		_, progressError := repository.FindFacetProgress()
		_, outputError := repository.FindFacetOutput(researchmodels.ClaimFacetLegal)

		if !errors.Is(progressError, fs.ErrNotExist) || !errors.Is(outputError, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist twice, got %v and %v", progressError, outputError)
		}
	})

	badProgressFiles := []struct {
		name            string
		content         string
		expectedVersion int // 0 means corrupt, 2 means unsupported version
	}{
		{name: "not JSON", content: "{"},
		{name: "empty file", content: ""},
		{name: "unknown key", content: `{"schema_version":1,"intent_hash":"x","facets":[],"extra":1}`},
		{name: "no schema_version", content: `{"intent_hash":"x","facets":[]}`},
		{name: "schema_version 0", content: `{"schema_version":0,"intent_hash":"x","facets":[]}`},
		{name: "negative schema_version", content: `{"schema_version":-1,"intent_hash":"x","facets":[]}`},
		{name: "schema_version as text", content: `{"schema_version":"1","intent_hash":"x","facets":[]}`},
		{name: "schema_version 2", content: `{"schema_version":2,"intent_hash":"x","facets":[]}`, expectedVersion: 2},
	}
	for _, testCase := range badProgressFiles {
		t.Run("facets.json "+testCase.name, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			writeStoredText(t, store, facetProgressTestFile, testCase.content)

			progress, err := researchrepositories.NewFacetProgressRepository(store).FindFacetProgress()

			if progress != nil {
				t.Errorf("expected no progress, got %+v", progress)
			}
			if testCase.expectedVersion != 0 {
				facetProgressRequireUnsupported(t, err, facetProgressTestFile, testCase.expectedVersion)
				return
			}
			_ = facetProgressRequireCorrupt(t, err, facetProgressTestFile)
		})
	}

	badOutputFiles := []struct {
		name            string
		content         string
		expectedVersion int
	}{
		{name: "not JSON", content: "{"},
		{name: "unknown key", content: `{"schema_version":1,"facet":"legal","run_id":"r","claims":[],"verified":true}`},
		{name: "no schema_version", content: `{"facet":"legal","run_id":"r","claims":[]}`},
		{name: "schema_version 3", content: `{"schema_version":3,"facet":"legal","run_id":"r","claims":[]}`, expectedVersion: 3},
	}
	for _, testCase := range badOutputFiles {
		t.Run("legal.json "+testCase.name, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			writeStoredText(t, store, facetProgressTestLegalFile, testCase.content)

			output, err := researchrepositories.NewFacetProgressRepository(store).FindFacetOutput(researchmodels.ClaimFacetLegal)

			if output != nil {
				t.Errorf("expected no output, got %+v", output)
			}
			if testCase.expectedVersion != 0 {
				facetProgressRequireUnsupported(t, err, facetProgressTestLegalFile, testCase.expectedVersion)
				return
			}
			_ = facetProgressRequireCorrupt(t, err, facetProgressTestLegalFile)
		})
	}

	t.Run("unknown facet names never become a path", func(t *testing.T) {
		store := storage.NewMemoryFileStore()
		repository := researchrepositories.NewFacetProgressRepository(store)
		output := facetProgressTestOutput()
		output.Facet = "../x"

		_, findError := repository.FindFacetOutput("../x")
		saveError := repository.SaveFacetOutput(output)
		storedFiles, listError := store.ListFiles("runs/current/work/research")

		for _, err := range []error{findError, saveError} {
			var corruptError *researcherrors.ErrFacetProgressCorrupt
			if !errors.As(err, &corruptError) || corruptError.Reason != `unknown facet "../x"` {
				t.Errorf("expected ErrFacetProgressCorrupt with reason unknown facet \"../x\", got %v", err)
			}
		}
		if listError != nil || len(storedFiles) != 0 || requireFileExists(t, store, "x.json") || requireFileExists(t, store, "runs/current/work/research/x.json") {
			t.Errorf("expected nothing written, got %v (%v)", storedFiles, listError)
		}
	})

	t.Run("read failures are returned raw", func(t *testing.T) {
		repository := researchrepositories.NewFacetProgressRepository(readFailingFileStore{storage.NewMemoryFileStore()})

		_, progressError := repository.FindFacetProgress()
		_, outputError := repository.FindFacetOutput(researchmodels.ClaimFacetLegal)

		if !errors.Is(progressError, testutil.ErrDiskFull) || !errors.Is(outputError, testutil.ErrDiskFull) {
			t.Errorf("expected the disk error twice, got %v and %v", progressError, outputError)
		}
	})
}

// F06/S04-039: an old version-1 staged facet output with "claim" still loads and gets the new shape.
func TestFindFacetOutputMigratesTheV1Fixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "fixtures", "facet_output_v1.json"))
	if err != nil {
		t.Fatalf("reading the v1 facet output fixture failed: %v", err)
	}
	store := storage.NewMemoryFileStore()
	writeStoredText(t, store, facetProgressTestLegalFile, string(data))

	output, err := researchrepositories.NewFacetProgressRepository(store).FindFacetOutput(researchmodels.ClaimFacetLegal)

	if err != nil {
		t.Fatalf("expected the old staged output to load, got %v", err)
	}
	if output.SchemaVersion != researchmodels.CurrentFacetOutputSchemaVersion || len(output.Claims) != 1 || output.Claims[0].Fact == "" || output.Claims[0].Meaning != "" {
		t.Errorf("expected the v1 output migrated with its fact, got %+v", output)
	}
}

// T03
func TestDeleteFacetProgressRemovesProgressAndStagedOutputs(t *testing.T) {
	t.Run("progress and every staged output are removed, claims stay", func(t *testing.T) {
		store := storage.NewMemoryFileStore()
		repository := researchrepositories.NewFacetProgressRepository(store)
		if err := repository.SaveFacetProgress(facetProgressTestProgress()); err != nil {
			t.Fatalf("seed progress failed: %v", err)
		}
		if err := repository.SaveFacetOutput(facetProgressTestOutput()); err != nil {
			t.Fatalf("seed output failed: %v", err)
		}
		writeStoredText(t, store, "runs/current/work/research/facet_outputs/platform.json", `{"schema_version":1}`)
		writeStoredText(t, store, "runs/current/work/research/facet_outputs/notes.txt", "left by hand")
		writeStoredText(t, store, researchrepositories.ResearchClaimsFile, minimalClaimLine+"\n")

		err := repository.DeleteFacetProgress()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if requireFileExists(t, store, facetProgressTestFile) {
			t.Error("expected facets.json to be deleted")
		}
		if leftFiles, listError := store.ListFiles("runs/current/work/research/facet_outputs"); listError != nil || len(leftFiles) != 0 {
			t.Errorf("expected no staged outputs left, got %v (%v)", leftFiles, listError)
		}
		if readStoredText(t, store, researchrepositories.ResearchClaimsFile) != minimalClaimLine+"\n" {
			t.Error("expected claims.jsonl untouched")
		}
	})

	t.Run("missing files are not an error", func(t *testing.T) {
		repository := researchrepositories.NewFacetProgressRepository(storage.NewMemoryFileStore())

		firstError := repository.DeleteFacetProgress()
		secondError := repository.DeleteFacetProgress()

		if firstError != nil || secondError != nil {
			t.Errorf("expected no errors, got %v and %v", firstError, secondError)
		}
	})
}

// A from-scratch reset also removes fashion progress left in an earlier run work folder.
func TestDeleteFacetProgressRemovesEarlierRunProgressAndOutputs(t *testing.T) {
	store := storage.NewMemoryFileStore()
	earlierRun := "run-20261128T080000-abcdef"
	earlier := researchrepositories.NewFacetProgressRepository(store, earlierRun)
	if err := earlier.SaveFacetProgress(facetProgressTestProgress()); err != nil {
		t.Fatalf("seed earlier progress failed: %v", err)
	}
	if err := earlier.SaveFacetOutput(facetProgressTestOutput()); err != nil {
		t.Fatalf("seed earlier output failed: %v", err)
	}
	current := researchrepositories.NewFacetProgressRepository(store, "run-20261128T090000-123456")

	if err := current.DeleteFacetProgress(); err != nil {
		t.Fatalf("DeleteFacetProgress failed: %v", err)
	}

	if requireFileExists(t, store, "runs/"+earlierRun+"/work/research/facets.json") {
		t.Error("expected the earlier run facets.json to be deleted")
	}
	if left, err := store.ListFiles("runs/" + earlierRun + "/work/research/facet_outputs"); err != nil || len(left) != 0 {
		t.Errorf("expected no earlier run staged outputs left, got %v (%v)", left, err)
	}
}
