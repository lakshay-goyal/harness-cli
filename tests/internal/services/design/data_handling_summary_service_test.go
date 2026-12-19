package design_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// dataHandlingPathReadFailingStore is a memory store whose ReadFile fails with a plain I/O error for one path.
type dataHandlingPathReadFailingStore struct {
	types.FileStore
	failingPath string
}

// ReadFile fails for the chosen path and reads normally for every other path.
func (store dataHandlingPathReadFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if designNormalizedPath(relativePath) == designNormalizedPath(store.failingPath) {
		return nil, errors.New("input/output error")
	}
	return store.FileStore.ReadFile(relativePath)
}

// dataHandlingSpecExistsFailingStore fails FileExists for spec.yaml only.
type dataHandlingSpecExistsFailingStore struct {
	types.FileStore
}

// FileExists fails for spec.yaml and answers normally for every other path.
func (store dataHandlingSpecExistsFailingStore) FileExists(relativePath string) (bool, error) {
	if relativePath == "spec.yaml" {
		return false, errors.New("permission denied")
	}
	return store.FileStore.FileExists(relativePath)
}

// dataHandlingTestRecord builds a record of variant b for the given spec hash.
func dataHandlingTestRecord(specHash string) designmodels.DataHandlingRecord {
	return designmodels.DataHandlingRecord{
		SchemaVersion: designmodels.CurrentDataHandlingSchemaVersion,
		Variant:       designmodels.VariantLetterB,
		Style:         designmodels.VariantStyleCheapest,
		SpecHash:      specHash,
		RecordedAt:    testutil.FixedTime,
		Summary:       dataHandlingSummarize(dataHandlingTestDeclaredSpec()),
	}
}

// T11 (R08): DescribeVariant builds the record from the variant files and writes nothing.
func TestDescribeVariantBuildsARecordWithoutWritingAFile(t *testing.T) {
	harness := newDataHandlingHarness(t)
	hash := harness.saveVariant(t, designmodels.VariantLetterB, dataHandlingTestDeclaredSpec())

	record, err := harness.summaryService.DescribeVariant(designmodels.VariantLetterB)

	requireNoError(t, err, "DescribeVariant")
	if record.SchemaVersion != designmodels.CurrentDataHandlingSchemaVersion || record.Variant != "b" || record.Style != designmodels.VariantStyleCheapest || record.SpecHash != hash {
		t.Errorf("unexpected record header %+v", record)
	}
	if !record.RecordedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected the clock time, got %v", record.RecordedAt)
	}
	if !reflect.DeepEqual(record.Summary, dataHandlingSummarize(dataHandlingTestDeclaredSpec())) {
		t.Errorf("expected the summary of the variant spec, got %+v", record.Summary)
	}
	if harness.hasFile(t, "data_handling.json") {
		t.Errorf("expected DescribeVariant to write no data_handling.json")
	}
}

// T12 (R09, E11, E12, E22): DescribeVariant returns S38's errors with their exit codes.
func TestDescribeVariantReturnsTheVariantErrors(t *testing.T) {
	testCases := []struct {
		name         string
		prepare      func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService
		expectedExit int
		expectedType any
	}{
		{"variant record missing", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			if err := harness.store.DeleteFile("variants/b/variant.json"); err != nil {
				t.Fatalf("could not delete: %v", err)
			}
			return harness.summaryService
		}, sharederrors.ExitCodeNotFound, &designerrors.ErrVariantNotFound{}},
		{"variant spec missing", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			if err := harness.store.DeleteFile("variants/b/spec.yaml"); err != nil {
				t.Fatalf("could not delete: %v", err)
			}
			return harness.summaryService
		}, sharederrors.ExitCodeNotFound, &designerrors.ErrVariantNotFound{}},
		{"variant spec changed", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			changed := dataHandlingTestDeclaredSpec()
			changed.Intent = "changed after the hash was recorded"
			if err := harness.specRepository.SaveSpec("variants/b/spec.yaml", changed); err != nil {
				t.Fatalf("could not save: %v", err)
			}
			return harness.summaryService
		}, sharederrors.ExitCodeConflict, &designerrors.ErrVariantChanged{}},
		{"variant record corrupt", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			if err := harness.store.WriteFile("variants/b/variant.json", []byte("{not json")); err != nil {
				t.Fatalf("could not write: %v", err)
			}
			return harness.summaryService
		}, sharederrors.ExitCodeInvalidInput, &designerrors.ErrVariantFileCorrupt{}},
		{"variant record unreadable", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			failingStore := dataHandlingPathReadFailingStore{FileStore: harness.store, failingPath: "variants/b/variant.json"}
			failingHarness := *harness
			failingHarness.variantRepository = newDataHandlingVariantRepository(failingStore)
			return failingHarness.newSummaryServiceOn(harness.store)
		}, sharederrors.ExitCodeInternalError, &designerrors.ErrLoadingVariant{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDataHandlingHarness(t)
			harness.saveVariant(t, designmodels.VariantLetterB, dataHandlingTestDeclaredSpec())
			service := testCase.prepare(t, harness)

			_, err := service.DescribeVariant(designmodels.VariantLetterB)

			if err == nil {
				t.Fatalf("expected an error")
			}
			requireExitCode(t, err, testCase.expectedExit)
			if reflect.TypeOf(err) != reflect.TypeOf(testCase.expectedType) {
				t.Errorf("expected error type %T, got %T (%v)", testCase.expectedType, err, err)
			}
			if harness.hasFile(t, "data_handling.json") {
				t.Errorf("expected nothing written")
			}
		})
	}
}

// T13 (R17): FindRecorded returns the record when its hash equals the hash of spec.yaml.
func TestFindRecordedReturnsTheRecordForTheCurrentSpec(t *testing.T) {
	harness := newDataHandlingHarness(t)
	hash := harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
	requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord(hash)), "SaveRecord")

	record, err := harness.summaryService.FindRecorded()

	requireNoError(t, err, "FindRecorded")
	if record.Variant != "b" || record.SpecHash != hash || len(record.Summary.Flows) != 2 {
		t.Errorf("unexpected record %+v", record)
	}
}

// T14 (R17, E13, E19, E20, E25, E34, E35): missing, stale, corrupt and unreadable records and specs.
func TestFindRecordedRejectsMissingStaleAndCorruptRecords(t *testing.T) {
	testCases := []struct {
		name         string
		prepare      func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService
		expectedExit int
		expectedType any
	}{
		{"no record", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
			return harness.summaryService
		}, sharederrors.ExitCodeNotFound, &designerrors.ErrDataHandlingNotRecorded{}},
		{"spec changed after the pick", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			hash := harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
			requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord(hash)), "SaveRecord")
			changed := dataHandlingTestDeclaredSpec()
			changed.Intent = "changed by forge update"
			harness.saveProjectSpec(t, changed)
			return harness.summaryService
		}, sharederrors.ExitCodeConflict, &designerrors.ErrDataHandlingStale{}},
		{"record has schema version 2", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
			if err := harness.store.WriteFile("data_handling.json", []byte(`{"schema_version": 2}`)); err != nil {
				t.Fatalf("could not write: %v", err)
			}
			return harness.summaryService
		}, sharederrors.ExitCodeInvalidInput, &designerrors.ErrDataHandlingFileCorrupt{}},
		{"spec.yaml missing", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord("abc")), "SaveRecord")
			return harness.summaryService
		}, sharederrors.ExitCodeNotFound, &designerrors.ErrDataHandlingNotRecorded{}},
		{"record unreadable", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			hash := harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
			requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord(hash)), "SaveRecord")
			return harness.newSummaryServiceOn(dataHandlingPathReadFailingStore{FileStore: harness.store, failingPath: "data_handling.json"})
		}, sharederrors.ExitCodeInternalError, &designerrors.ErrLoadingDataHandling{}},
		{"spec.yaml cannot be checked", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			hash := harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
			requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord(hash)), "SaveRecord")
			failingSpecRepository := designrepositories.NewSpecRepository(dataHandlingSpecExistsFailingStore{FileStore: harness.store})
			return design.NewDataHandlingSummaryService(types.DataHandlingSummaryServiceDependencies{
				SpecRepository:         failingSpecRepository,
				SpecService:            harness.specService,
				VariantRepository:      harness.variantRepository,
				DataHandlingRepository: harness.dataHandlingRepository,
				Logger:                 testutil.DiscardLogger(),
				Clock:                  func() time.Time { return harness.clockTime },
			})
		}, sharederrors.ExitCodeInternalError, &designerrors.ErrLoadingSpec{}},
		{"spec.yaml malformed", func(t *testing.T, harness *dataHandlingHarness) types.DataHandlingSummaryService {
			t.Helper()

			requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord("abc")), "SaveRecord")
			if err := harness.store.WriteFile("spec.yaml", []byte("nodes: [unclosed")); err != nil {
				t.Fatalf("could not write: %v", err)
			}
			return harness.summaryService
		}, sharederrors.ExitCodeInvalidInput, &designerrors.ErrSpecMalformed{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDataHandlingHarness(t)
			service := testCase.prepare(t, harness)

			_, err := service.FindRecorded()

			if err == nil {
				t.Fatalf("expected an error")
			}
			requireExitCode(t, err, testCase.expectedExit)
			if reflect.TypeOf(err) != reflect.TypeOf(testCase.expectedType) {
				t.Errorf("expected error type %T, got %T (%v)", testCase.expectedType, err, err)
			}
		})
	}
}

// T56 (E36): a missing record wins over a malformed spec.yaml, because the record is checked first (R17).
func TestFindRecordedReportsAMissingRecordBeforeAMalformedSpec(t *testing.T) {
	harness := newDataHandlingHarness(t)
	if err := harness.store.WriteFile("spec.yaml", []byte("nodes: [unclosed")); err != nil {
		t.Fatalf("could not write: %v", err)
	}

	_, err := harness.summaryService.FindRecorded()

	requireExitCode(t, err, sharederrors.ExitCodeNotFound)
}

// T57 (E38): a blank or non-hex record hash never equals the spec hash, so the record is stale.
func TestFindRecordedTreatsABlankOrNonHexHashAsStale(t *testing.T) {
	for _, badHash := range []string{"", "   ", "not-a-hash", "ZZZZ"} {
		harness := newDataHandlingHarness(t)
		harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
		requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord(badHash)), "SaveRecord")

		_, err := harness.summaryService.FindRecorded()

		var staleError *designerrors.ErrDataHandlingStale
		if !errors.As(err, &staleError) {
			t.Errorf("hash %q: expected ErrDataHandlingStale, got %v", badHash, err)
		}
	}
}

// T48 (E15): the saved JSON keeps the original node id, control characters included.
func TestSaveRecordKeepsTheOriginalNodeIDInTheSavedFile(t *testing.T) {
	harness := newDataHandlingHarness(t)
	spec := dataHandlingTestSpec(designmodels.SpecNode{ID: "se\x1b[31mnd\nx", Kind: designmodels.NodeKindLLM, DataEgress: []string{"api.x.com"}})
	record := dataHandlingTestRecord("abc")
	record.Summary = harness.summaryService.SummarizeSpec(spec)

	requireNoError(t, harness.summaryService.SaveRecord(record), "SaveRecord")

	saved, err := harness.dataHandlingRepository.FindDataHandling()
	requireNoError(t, err, "FindDataHandling")
	if saved.Summary.Flows[0].NodeID != "se\x1b[31mnd\nx" {
		t.Errorf("expected the original node id, got %q", saved.Summary.Flows[0].NodeID)
	}
	if strings.Contains(harness.fileText("data_handling.json"), "\x1b") {
		t.Errorf("expected control characters to stay escaped in the JSON file")
	}
}

// T58 (E39): a clock in another time zone gives a record time that is the same instant.
func TestDescribeVariantUsesTheInjectedClockInstant(t *testing.T) {
	harness := newDataHandlingHarness(t)
	harness.saveVariant(t, designmodels.VariantLetterB, dataHandlingTestDeclaredSpec())
	harness.clockTime = testutil.FixedTime.In(mustLoadFixedZone())

	record, err := harness.summaryService.DescribeVariant(designmodels.VariantLetterB)

	requireNoError(t, err, "DescribeVariant")
	if !record.RecordedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected the same instant as the clock, got %v", record.RecordedAt)
	}
}

// mustLoadFixedZone returns a fixed +05:30 zone, so the test needs no time zone database.
func mustLoadFixedZone() *time.Location {
	return time.FixedZone("test-plus-0530", 5*60*60+30*60)
}

// newDataHandlingVariantRepository builds the real S38 variant repository on any store.
func newDataHandlingVariantRepository(fileStore types.FileStore) types.VariantRepository {
	return designrepositories.NewVariantRepository(fileStore)
}
