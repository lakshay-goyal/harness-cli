package researchrepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	researchrepositories "harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// appendFailingFileStore is a memory store whose AppendFile always fails.
type appendFailingFileStore struct{ *storage.MemoryFileStore }

func (store appendFailingFileStore) AppendFile(string, []byte) error { return testutil.ErrDiskFull }

// writeFailingFileStore is a memory store whose WriteFile always fails.
type writeFailingFileStore struct{ *storage.MemoryFileStore }

func (store writeFailingFileStore) WriteFile(string, []byte) error { return testutil.ErrDiskFull }

// readFailingFileStore is a memory store whose ReadFile always fails.
type readFailingFileStore struct{ *storage.MemoryFileStore }

func (store readFailingFileStore) ReadFile(string) ([]byte, error) { return nil, testutil.ErrDiskFull }

// countingFileStore counts the AppendFile calls it sees.
type countingFileStore struct {
	*storage.MemoryFileStore
	appendCalls int
}

func (store *countingFileStore) AppendFile(relativePath string, data []byte) error {
	store.appendCalls++
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

const minimalClaimLine = `{"id":"C1"}`

func newResearchTestClaims(t *testing.T, repository types.ResearchRepository) []researchmodels.Claim {
	t.Helper()
	claims, err := repository.FindClaims()
	if err != nil {
		t.Fatalf("find claims failed: %v", err)
	}
	return claims
}

func readStoredText(t *testing.T, store types.FileStore, fileName string) string {
	t.Helper()
	data, err := store.ReadFile(fileName)
	if err != nil {
		t.Fatalf("read %s failed: %v", fileName, err)
	}
	return string(data)
}

// requireFileExists reports whether the file exists and stops the test if the check itself fails.
func requireFileExists(t *testing.T, store types.FileStore, fileName string) bool {
	t.Helper()
	exists, err := store.FileExists(fileName)
	if err != nil {
		t.Fatalf("check %s failed: %v", fileName, err)
	}
	return exists
}

// marshalForCompare turns a value into JSON text and stops the test if that fails.
func marshalForCompare(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	return string(data)
}

func writeStoredText(t *testing.T, store types.FileStore, fileName string, content string) {
	t.Helper()
	if err := store.WriteFile(fileName, []byte(content)); err != nil {
		t.Fatalf("seed %s failed: %v", fileName, err)
	}
}

func requireCorruptError(t *testing.T, err error, fileName string, lineNumber int, reasonPrefix string) {
	t.Helper()
	var corruptError *researcherrors.ErrResearchFileCorrupt
	if !errors.As(err, &corruptError) {
		t.Fatalf("expected ErrResearchFileCorrupt, got %T: %v", err, err)
	}
	if corruptError.FileName != fileName || corruptError.LineNumber != lineNumber {
		t.Errorf("expected %s line %d, got %s line %d", fileName, lineNumber, corruptError.FileName, corruptError.LineNumber)
	}
	if !strings.HasPrefix(corruptError.Reason, reasonPrefix) {
		t.Errorf("expected reason starting %q, got %q", reasonPrefix, corruptError.Reason)
	}
	if sharederrors.ExitCodeFor(err) != 1 {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

func requireUnsupportedError(t *testing.T, err error, fileName string, lineNumber int, foundVersion int) {
	t.Helper()
	var unsupportedError *researcherrors.ErrUnsupportedResearchVersion
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrUnsupportedResearchVersion, got %T: %v", err, err)
	}
	expectedSupported := 1
	if fileName == researchrepositories.ResearchClaimsFile {
		expectedSupported = researchmodels.CurrentClaimSchemaVersion
	}
	if unsupportedError.FileName != fileName || unsupportedError.LineNumber != lineNumber ||
		unsupportedError.FoundVersion != foundVersion || unsupportedError.SupportedVersion != expectedSupported {
		t.Errorf("unexpected unsupported error: %+v", *unsupportedError)
	}
	if sharederrors.ExitCodeFor(err) != 1 {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// F06: the version-1 claims fixture is migrated by the repository on load.
func TestFindClaimsMigratesTheV1Fixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "fixtures", "claims_v1.json"))
	if err != nil {
		t.Fatalf("reading the v1 claims fixture failed: %v", err)
	}
	store := storage.NewMemoryFileStore()
	writeStoredText(t, store, researchrepositories.ResearchClaimsFile, string(data))

	claims := newResearchTestClaims(t, researchrepositories.NewResearchRepository(store))

	if len(claims) != 1 || claims[0].Fact == "" || claims[0].Meaning != "" || claims[0].SchemaVersion != researchmodels.CurrentClaimSchemaVersion {
		t.Errorf("expected the v1 fixture migrated to fact and version %d, got %+v", researchmodels.CurrentClaimSchemaVersion, claims)
	}
}

// T03: the version-2 fact and meaning line round-trips byte for byte.
func TestClaimV2LineRoundTripsByteForByte(t *testing.T) {
	factClaimLine := `{"id":"C14","facet":"platform","fact":"Bulk senders to Gmail must support one-click unsubscribe","meaning":"Tell senders to add the link","level":"must","sources":[{"url":"https://example.com/sender-guidelines?lang=en&section=unsubscribe","quote":"Bulk senders must support one-click unsubscribe","retrieved":"2026-11-27","published":"2023-10"}],"corroboration":2,"confidence":"high","applies_to":["draft","send"]}`
	var claim researchmodels.Claim
	if err := json.Unmarshal([]byte(factClaimLine), &claim); err != nil {
		t.Fatalf("decode failed: %v", err)
	}

	encodedLine, err := researchrepositories.EncodeClaimLine(claim)

	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}
	if string(encodedLine) != factClaimLine+"\n" {
		t.Errorf("expected identical bytes, got %s", encodedLine)
	}
	if !strings.Contains(string(encodedLine), "lang=en&section=unsubscribe") {
		t.Errorf("expected & to stay unescaped, got %s", encodedLine)
	}
}

// T04
func TestAppendClaimsThenFindClaimsReturnsThemInOrder(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	firstBatch := []researchmodels.Claim{
		testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust),
		testutil.NewTestClaim("C2", researchmodels.ClaimFacetLegal, researchmodels.ClaimLevelShould),
	}
	secondBatch := []researchmodels.Claim{testutil.NewTestClaim("C3", researchmodels.ClaimFacetBenchmarks, researchmodels.ClaimLevelInfo)}

	if err := repository.AppendClaims(firstBatch); err != nil {
		t.Fatalf("first append failed: %v", err)
	}
	if err := repository.AppendClaims(secondBatch); err != nil {
		t.Fatalf("second append failed: %v", err)
	}
	claims := newResearchTestClaims(t, repository)

	if len(claims) != 3 {
		t.Fatalf("expected 3 claims, got %d", len(claims))
	}
	for index, expectedID := range []string{"C1", "C2", "C3"} {
		if claims[index].ID != expectedID {
			t.Errorf("claim %d: expected %s, got %s", index, expectedID, claims[index].ID)
		}
		if claims[index].SchemaVersion != 2 {
			t.Errorf("claim %d: expected schema version 2, got %d", index, claims[index].SchemaVersion)
		}
	}
	storedText := readStoredText(t, store, researchrepositories.ResearchClaimsFile)
	if !strings.HasSuffix(storedText, "\n") || strings.Count(storedText, "\n") != 3 {
		t.Errorf("expected 3 lines each ending in a newline, got %q", storedText)
	}
}

// T05
func TestAppendClaimsWritesAllLinesInOneAppend(t *testing.T) {
	store := &countingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	repository := researchrepositories.NewResearchRepository(store)
	claims := []researchmodels.Claim{
		testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust),
		testutil.NewTestClaim("C2", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust),
		testutil.NewTestClaim("C3", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust),
	}

	if err := repository.AppendClaims(claims); err != nil {
		t.Fatalf("append failed: %v", err)
	}

	if store.appendCalls != 1 {
		t.Errorf("expected exactly 1 AppendFile call, got %d", store.appendCalls)
	}
}

// T06 (E01)
func TestAppendClaimsWithNoClaimsWritesNothing(t *testing.T) {
	testCases := []struct {
		name   string
		claims []researchmodels.Claim
	}{
		{name: "nil list", claims: nil},
		{name: "empty list", claims: []researchmodels.Claim{}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := &countingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
			repository := researchrepositories.NewResearchRepository(store)

			err := repository.AppendClaims(testCase.claims)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if store.appendCalls != 0 {
				t.Errorf("expected no AppendFile call, got %d", store.appendCalls)
			}
			exists := requireFileExists(t, store, researchrepositories.ResearchClaimsFile)
			if exists {
				t.Error("expected claims file not to exist")
			}
		})
	}
}

// T07 (E03)
func TestAppendClaimsReturnsTheStorageErrorWhenAppendFails(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	writeStoredText(t, memoryStore, researchrepositories.ResearchClaimsFile, minimalClaimLine+"\n")
	repository := researchrepositories.NewResearchRepository(appendFailingFileStore{memoryStore})

	err := repository.AppendClaims([]researchmodels.Claim{testutil.NewTestClaim("C2", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)})

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrDiskFull, got %v", err)
	}
	if storedText := readStoredText(t, memoryStore, researchrepositories.ResearchClaimsFile); storedText != minimalClaimLine+"\n" {
		t.Errorf("expected earlier content unchanged, got %q", storedText)
	}
}

// T08
func TestFindClaimsWithoutAFileReturnsAnEmptyList(t *testing.T) {
	repository := researchrepositories.NewResearchRepository(storage.NewMemoryFileStore())

	claims, err := repository.FindClaims()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if claims == nil || len(claims) != 0 {
		t.Errorf("expected empty non-nil list, got %#v", claims)
	}
}

// T09 (E02, E04, E05, E13, E26)
func TestFindClaimsReadsTheAcceptedLineShapes(t *testing.T) {
	testCases := []struct {
		name            string
		content         string
		expectedIDs     []string
		expectedVersion int
	}{
		{name: "no final newline", content: `{"id":"C1"}` + "\n" + `{"id":"C2"}`, expectedIDs: []string{"C1", "C2"}, expectedVersion: 2},
		{name: "windows line ends", content: "{\"id\":\"C1\"}\r\n{\"id\":\"C2\"}\r\n", expectedIDs: []string{"C1", "C2"}, expectedVersion: 2},
		{name: "PRD line without a version", content: testutil.PRDExampleClaimLine + "\n", expectedIDs: []string{"C14"}, expectedVersion: 2},
		{name: "unknown field is ignored", content: `{"id":"C1","extra":1}` + "\n", expectedIDs: []string{"C1"}, expectedVersion: 2},
		{name: "duplicate ids are kept", content: minimalClaimLine + "\n" + minimalClaimLine + "\n", expectedIDs: []string{"C1", "C1"}, expectedVersion: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			writeStoredText(t, store, researchrepositories.ResearchClaimsFile, testCase.content)
			repository := researchrepositories.NewResearchRepository(store)

			claims, err := repository.FindClaims()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(claims) != len(testCase.expectedIDs) {
				t.Fatalf("expected %d claims, got %d", len(testCase.expectedIDs), len(claims))
			}
			for index, expectedID := range testCase.expectedIDs {
				if claims[index].ID != expectedID || claims[index].SchemaVersion != testCase.expectedVersion {
					t.Errorf("claim %d: expected %s v%d, got %s v%d", index, expectedID, testCase.expectedVersion, claims[index].ID, claims[index].SchemaVersion)
				}
			}
		})
	}
}

// T10 (E06 to E10, E12)
func TestFindClaimsRejectsACorruptLineWithItsLineNumber(t *testing.T) {
	testCases := []struct {
		name           string
		content        string
		expectedLine   int
		expectedReason string
	}{
		{name: "blank line", content: minimalClaimLine + "\n\n" + minimalClaimLine + "\n", expectedLine: 2, expectedReason: "line is blank"},
		{name: "spaces only line", content: minimalClaimLine + "\n   \n" + minimalClaimLine + "\n", expectedLine: 2, expectedReason: "line is blank"},
		{name: "truncated line", content: minimalClaimLine + "\n" + minimalClaimLine + "\n" + `{"id":"C3",` + "\n", expectedLine: 3, expectedReason: "cannot decode:"},
		{name: "null line", content: "null\n", expectedLine: 1, expectedReason: "not a JSON object"},
		{name: "array line", content: "[]\n", expectedLine: 1, expectedReason: "cannot decode:"},
		{name: "string line", content: `"text"` + "\n", expectedLine: 1, expectedReason: "cannot decode:"},
		{name: "number line", content: "7\n", expectedLine: 1, expectedReason: "cannot decode:"},
		{name: "empty id", content: `{"id":""}` + "\n", expectedLine: 1, expectedReason: "id is missing"},
		{name: "no id", content: `{"facet":"legal"}` + "\n", expectedLine: 1, expectedReason: "id is missing"},
		{name: "byte order mark", content: "\xef\xbb\xbf" + minimalClaimLine + "\n", expectedLine: 1, expectedReason: "cannot decode:"},
		{name: "negative version", content: `{"id":"C1","schema_version":-1}` + "\n", expectedLine: 1, expectedReason: "schema_version is negative"},
		{name: "fractional version", content: `{"id":"C1","schema_version":1.5}` + "\n", expectedLine: 1, expectedReason: "cannot decode:"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			writeStoredText(t, store, researchrepositories.ResearchClaimsFile, testCase.content)
			repository := researchrepositories.NewResearchRepository(store)

			claims, err := repository.FindClaims()

			requireCorruptError(t, err, researchrepositories.ResearchClaimsFile, testCase.expectedLine, testCase.expectedReason)
			if claims != nil {
				t.Errorf("expected no claims, got %v", claims)
			}
		})
	}
}

// T11 (E11)
func TestFindClaimsRejectsANewerClaimVersion(t *testing.T) {
	store := storage.NewMemoryFileStore()
	writeStoredText(t, store, researchrepositories.ResearchClaimsFile, minimalClaimLine+"\n"+`{"id":"C2","schema_version":3}`+"\n")
	repository := researchrepositories.NewResearchRepository(store)

	claims, err := repository.FindClaims()

	requireUnsupportedError(t, err, researchrepositories.ResearchClaimsFile, 2, 3)
	if claims != nil {
		t.Errorf("expected no claims, got %v", claims)
	}
}

// T12 (E14, E16)
func TestClaimsWithLongUnicodeQuotesAndTimesRoundTrip(t *testing.T) {
	repository := researchrepositories.NewResearchRepository(storage.NewMemoryFileStore())
	longQuote := strings.Repeat("é—日本", 50000)
	claim := testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
	claim.Sources[0].Quote = longQuote

	if err := repository.AppendClaims([]researchmodels.Claim{claim}); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	claims := newResearchTestClaims(t, repository)

	if len(claims) != 1 || claims[0].Sources[0].Quote != longQuote {
		t.Fatal("expected the long unicode quote to come back unchanged")
	}
	if claims[0].CheckedAt == nil || !claims[0].CheckedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected checked at %v, got %v", testutil.FixedTime, claims[0].CheckedAt)
	}
}

// T13 (E17)
func TestReplaceClaimsOverwritesTheWholeFile(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	for _, identifier := range []string{"C1", "C2", "C3"} {
		claim := testutil.NewTestClaim(identifier, researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
		if err := repository.AppendClaims([]researchmodels.Claim{claim}); err != nil {
			t.Fatalf("append failed: %v", err)
		}
	}

	replaceOne := repository.ReplaceClaims([]researchmodels.Claim{testutil.NewTestClaim("C9", researchmodels.ClaimFacetLegal, researchmodels.ClaimLevelCould)})
	claimsAfterOne := newResearchTestClaims(t, repository)
	replaceNone := repository.ReplaceClaims([]researchmodels.Claim{})
	claimsAfterNone := newResearchTestClaims(t, repository)

	if replaceOne != nil || len(claimsAfterOne) != 1 || claimsAfterOne[0].ID != "C9" {
		t.Errorf("expected only C9, got %v (err %v)", claimsAfterOne, replaceOne)
	}
	exists := requireFileExists(t, store, researchrepositories.ResearchClaimsFile)
	if replaceNone != nil || !exists || readStoredText(t, store, researchrepositories.ResearchClaimsFile) != "" {
		t.Errorf("expected an empty existing file (err %v)", replaceNone)
	}
	if claimsAfterNone == nil || len(claimsAfterNone) != 0 {
		t.Errorf("expected empty non-nil list, got %#v", claimsAfterNone)
	}
}

// T14 (E18)
func TestResearchWritesKeepThePreviousFileWhenWriteFails(t *testing.T) {
	testCases := []struct {
		name     string
		fileName string
		run      func(repository types.ResearchRepository) error
	}{
		{name: "replace claims", fileName: researchrepositories.ResearchClaimsFile, run: func(repository types.ResearchRepository) error {
			return repository.ReplaceClaims([]researchmodels.Claim{testutil.NewTestClaim("C1", researchmodels.ClaimFacetLegal, researchmodels.ClaimLevelMust)})
		}},
		{name: "save reference", fileName: researchrepositories.ResearchReferenceFile, run: func(repository types.ResearchRepository) error {
			return repository.SaveReference(testutil.NewTestReferenceWorkflow())
		}},
		{name: "save gaps", fileName: researchrepositories.ResearchGapsFile, run: func(repository types.ResearchRepository) error {
			return repository.SaveGaps(testutil.NewTestGapList(nil))
		}},
		{name: "save brief", fileName: researchrepositories.ResearchBriefFile, run: func(repository types.ResearchRepository) error {
			return repository.SaveBrief([]byte("new brief"))
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			writeStoredText(t, memoryStore, testCase.fileName, "previous bytes")
			repository := researchrepositories.NewResearchRepository(writeFailingFileStore{memoryStore})

			err := testCase.run(repository)

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected ErrDiskFull, got %v", err)
			}
			if storedText := readStoredText(t, memoryStore, testCase.fileName); storedText != "previous bytes" {
				t.Errorf("expected previous bytes, got %q", storedText)
			}
		})
	}
}

// T15
func TestSaveReferenceThenFindReferenceReturnsTheSameSteps(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	savedReference := testutil.NewTestReferenceWorkflow()

	if err := repository.SaveReference(savedReference); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	foundReference, err := repository.FindReference()

	if err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if len(foundReference.Steps) != 2 || foundReference.Steps[1].Text != "Second step" ||
		foundReference.Steps[1].Order != 2 || foundReference.Steps[1].ClaimIDs[0] != "C2" {
		t.Errorf("unexpected steps %+v", foundReference.Steps)
	}
	storedText := readStoredText(t, store, researchrepositories.ResearchReferenceFile)
	if !strings.HasPrefix(storedText, "{\n  \"schema_version\": 1,\n") || !strings.HasSuffix(storedText, "}\n") {
		t.Errorf("expected 2-space indented JSON ending in newline, got %q", storedText)
	}
}

// T16
func TestSaveGapsThenFindGapsReturnsTheSameDecisions(t *testing.T) {
	repository := researchrepositories.NewResearchRepository(storage.NewMemoryFileStore())
	savedGaps := testutil.NewTestGapList([]researchmodels.Gap{
		testutil.NewTestGap("G1", researchmodels.GapSeverityMust, researchmodels.GapDecisionRejected),
		testutil.NewTestGap("G2", researchmodels.GapSeverityCould, researchmodels.GapDecisionDeferred),
	})

	if err := repository.SaveGaps(savedGaps); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	foundGaps, err := repository.FindGaps()

	if err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if len(foundGaps.Gaps) != 2 {
		t.Fatalf("expected 2 gaps, got %d", len(foundGaps.Gaps))
	}
	for index, savedGap := range savedGaps.Gaps {
		foundGap := foundGaps.Gaps[index]
		if foundGap.ID != savedGap.ID || foundGap.Severity != savedGap.Severity ||
			foundGap.RequestSays != savedGap.RequestSays || foundGap.PracticeSays != savedGap.PracticeSays ||
			foundGap.Decision != savedGap.Decision || foundGap.Reason != savedGap.Reason ||
			foundGap.Override != savedGap.Override || len(foundGap.ClaimIDs) != 1 || foundGap.ClaimIDs[0] != "C1" {
			t.Errorf("gap %d: expected %+v, got %+v", index, savedGap, foundGap)
		}
	}
}

// T17 (E22)
func TestSaveResearchFilesWritesVersionAndEmptyListsWithoutChangingTheCaller(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	gapList := &researchmodels.GapList{}
	reference := &researchmodels.ReferenceWorkflow{}

	if err := repository.SaveGaps(gapList); err != nil {
		t.Fatalf("save gaps failed: %v", err)
	}
	if err := repository.SaveReference(reference); err != nil {
		t.Fatalf("save reference failed: %v", err)
	}

	gapsText := readStoredText(t, store, researchrepositories.ResearchGapsFile)
	referenceText := readStoredText(t, store, researchrepositories.ResearchReferenceFile)
	if !strings.Contains(gapsText, `"schema_version": 1`) || !strings.Contains(gapsText, `"gaps": []`) {
		t.Errorf("unexpected gaps file %q", gapsText)
	}
	if !strings.Contains(referenceText, `"schema_version": 1`) || !strings.Contains(referenceText, `"steps": []`) {
		t.Errorf("unexpected reference file %q", referenceText)
	}
	if gapList.SchemaVersion != 0 || gapList.Gaps != nil || reference.SchemaVersion != 0 || reference.Steps != nil {
		t.Errorf("caller values changed: %+v %+v", gapList, reference)
	}
}

// T18 (E24)
func TestFindReferenceAndGapsWithoutAFileReturnNotExist(t *testing.T) {
	repository := researchrepositories.NewResearchRepository(storage.NewMemoryFileStore())

	_, referenceError := repository.FindReference()
	_, gapsError := repository.FindGaps()

	if !errors.Is(referenceError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist for reference, got %v", referenceError)
	}
	if !errors.Is(gapsError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist for gaps, got %v", gapsError)
	}
}

func findResearchFile(repository types.ResearchRepository, fileName string) error {
	if fileName == researchrepositories.ResearchGapsFile {
		_, err := repository.FindGaps()
		return err
	}
	_, err := repository.FindReference()
	return err
}

// T19 (E19, E20, E21, E30, E31)
func TestFindGapsAndReferenceRejectCorruptOrNewerFiles(t *testing.T) {
	testCases := []struct {
		name           string
		content        string
		expectedReason string
		newerVersion   int
	}{
		{name: "no version", content: `{"gaps":[]}`, expectedReason: "schema_version is missing"},
		{name: "version zero", content: `{"schema_version":0}`, expectedReason: "schema_version is missing"},
		{name: "negative version", content: `{"schema_version":-1}`, expectedReason: "schema_version is negative"},
		{name: "fractional version", content: `{"schema_version":1.5}`, expectedReason: "cannot decode:"},
		{name: "null file", content: `null`, expectedReason: "schema_version is missing"},
		{name: "array file", content: `[]`, expectedReason: "cannot decode:"},
		{name: "truncated file", content: `{"schema_version":`, expectedReason: "cannot decode:"},
		{name: "empty file", content: ``, expectedReason: "cannot decode:"},
		{name: "trailing garbage", content: `{"schema_version":1} junk`, expectedReason: "cannot decode:"},
		{name: "newer version", content: `{"schema_version":3}`, newerVersion: 3},
	}

	for _, fileName := range []string{researchrepositories.ResearchGapsFile, researchrepositories.ResearchReferenceFile} {
		for _, testCase := range testCases {
			t.Run(fileName+" "+testCase.name, func(t *testing.T) {
				store := storage.NewMemoryFileStore()
				writeStoredText(t, store, fileName, testCase.content)
				repository := researchrepositories.NewResearchRepository(store)

				err := findResearchFile(repository, fileName)

				if testCase.newerVersion != 0 {
					requireUnsupportedError(t, err, fileName, 0, testCase.newerVersion)
					return
				}
				requireCorruptError(t, err, fileName, 0, testCase.expectedReason)
			})
		}
	}
}

// T20 (E23)
func TestSaveGapsAndReferenceWithNilReturnInvalidInput(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)

	gapsError := repository.SaveGaps(nil)
	referenceError := repository.SaveReference(nil)

	expectations := []struct {
		err           error
		expectedField string
	}{{gapsError, "gap_list"}, {referenceError, "reference"}}
	for _, expectation := range expectations {
		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(expectation.err, &invalidInput) {
			t.Fatalf("expected ErrInvalidInput, got %v", expectation.err)
		}
		if invalidInput.Field != expectation.expectedField || invalidInput.Reason != "is required" {
			t.Errorf("unexpected invalid input %+v", *invalidInput)
		}
		if sharederrors.ExitCodeFor(expectation.err) != 2 {
			t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(expectation.err))
		}
	}
	for _, fileName := range []string{researchrepositories.ResearchGapsFile, researchrepositories.ResearchReferenceFile} {
		if requireFileExists(t, store, fileName) {
			t.Errorf("expected %s not to be written", fileName)
		}
	}
}

// T21
func TestSaveBriefStoresTheMarkdownUnchanged(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	markdown := "# Brief\n\nCafé — 日本\n"

	if err := repository.SaveBrief([]byte(markdown)); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	if storedText := readStoredText(t, store, researchrepositories.ResearchBriefFile); storedText != markdown {
		t.Errorf("expected %q, got %q", markdown, storedText)
	}
}

// T22 (E25)
func TestResearchFindsReturnTheStorageErrorWhenReadFails(t *testing.T) {
	repository := researchrepositories.NewResearchRepository(readFailingFileStore{storage.NewMemoryFileStore()})

	_, claimsError := repository.FindClaims()
	_, referenceError := repository.FindReference()
	_, gapsError := repository.FindGaps()

	testCases := []struct {
		name string
		err  error
	}{{"claims", claimsError}, {"reference", referenceError}, {"gaps", gapsError}}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if !errors.Is(testCase.err, testutil.ErrDiskFull) {
				t.Errorf("expected ErrDiskFull, got %v", testCase.err)
			}
		})
	}
}

// T23
func TestResearchTestBuildersRoundTripThroughTheRepository(t *testing.T) {
	repository := researchrepositories.NewResearchRepository(storage.NewMemoryFileStore())
	claim := testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
	gapList := testutil.NewTestGapList([]researchmodels.Gap{testutil.NewTestGap("G1", researchmodels.GapSeverityShould, researchmodels.GapDecisionPending)})
	reference := testutil.NewTestReferenceWorkflow()

	if err := repository.AppendClaims([]researchmodels.Claim{claim}); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	if err := repository.SaveGaps(gapList); err != nil {
		t.Fatalf("save gaps failed: %v", err)
	}
	if err := repository.SaveReference(reference); err != nil {
		t.Fatalf("save reference failed: %v", err)
	}
	foundClaims := newResearchTestClaims(t, repository)
	foundGaps, gapsError := repository.FindGaps()
	foundReference, referenceError := repository.FindReference()

	if gapsError != nil || referenceError != nil {
		t.Fatalf("find failed: %v %v", gapsError, referenceError)
	}
	claim.SchemaVersion = researchmodels.CurrentClaimSchemaVersion
	foundClaimJSON := marshalForCompare(t, foundClaims[0])
	expectedClaimJSON := marshalForCompare(t, claim)
	if foundClaimJSON != expectedClaimJSON {
		t.Errorf("claim changed: %s vs %s", foundClaimJSON, expectedClaimJSON)
	}
	foundGapsJSON := marshalForCompare(t, foundGaps)
	expectedGapsJSON := marshalForCompare(t, gapList)
	foundReferenceJSON := marshalForCompare(t, foundReference)
	expectedReferenceJSON := marshalForCompare(t, reference)
	if foundGapsJSON != expectedGapsJSON || foundReferenceJSON != expectedReferenceJSON {
		t.Error("gap list or reference workflow changed in the round trip")
	}
}

// T24 (E05 of the edge-case list): a 0-byte file is an empty list, not a blank line.
func TestFindClaimsWithAnEmptyFileReturnsAnEmptyList(t *testing.T) {
	store := storage.NewMemoryFileStore()
	writeStoredText(t, store, researchrepositories.ResearchClaimsFile, "")
	repository := researchrepositories.NewResearchRepository(store)

	claims, err := repository.FindClaims()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if claims == nil || len(claims) != 0 {
		t.Errorf("expected empty non-nil list, got %#v", claims)
	}
}

// T25 (E06, E07 of the edge-case list): only the piece after the final newline is ignored.
func TestFindClaimsTreatsExtraNewlinesAndBareCarriageReturnsAsBlankLines(t *testing.T) {
	testCases := []struct {
		name         string
		content      string
		expectedLine int
	}{
		{name: "only a newline", content: "\n", expectedLine: 1},
		{name: "two final newlines", content: minimalClaimLine + "\n\n", expectedLine: 2},
		{name: "bare carriage return line", content: minimalClaimLine + "\r\n\r\n" + minimalClaimLine + "\r\n", expectedLine: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			writeStoredText(t, store, researchrepositories.ResearchClaimsFile, testCase.content)
			repository := researchrepositories.NewResearchRepository(store)

			_, err := repository.FindClaims()

			requireCorruptError(t, err, researchrepositories.ResearchClaimsFile, testCase.expectedLine, "line is blank")
		})
	}
}

// T26 (E10, E11, E15, E17, E18, E16 of the edge-case list): more corrupt line shapes.
func TestFindClaimsRejectsMoreCorruptLineShapes(t *testing.T) {
	testCases := []struct {
		name           string
		content        string
		expectedReason string
	}{
		{name: "null with spaces", content: " null \n", expectedReason: "not a JSON object"},
		{name: "spaces only id", content: `{"id":"  "}` + "\n", expectedReason: "id is missing"},
		{name: "text after the object", content: `{"id":"C1"} junk` + "\n", expectedReason: "cannot decode:"},
		{name: "two objects on one line", content: `{"id":"C1"}{"id":"C2"}` + "\n", expectedReason: "cannot decode:"},
		{name: "version is a string", content: `{"id":"C1","schema_version":"1"}` + "\n", expectedReason: "cannot decode:"},
		{name: "version too large", content: `{"id":"C1","schema_version":1e30}` + "\n", expectedReason: "cannot decode:"},
		{name: "fractional corroboration", content: `{"id":"C1","corroboration":1.5}` + "\n", expectedReason: "cannot decode:"},
		{name: "sources is a string", content: `{"id":"C1","sources":"x"}` + "\n", expectedReason: "cannot decode:"},
		{name: "applies_to is an object", content: `{"id":"C1","applies_to":{}}` + "\n", expectedReason: "cannot decode:"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := storage.NewMemoryFileStore()
			writeStoredText(t, store, researchrepositories.ResearchClaimsFile, minimalClaimLine+"\n"+testCase.content)
			repository := researchrepositories.NewResearchRepository(store)

			_, err := repository.FindClaims()

			requireCorruptError(t, err, researchrepositories.ResearchClaimsFile, 2, testCase.expectedReason)
		})
	}
}

// T27 (E14 of the edge-case list, decision: an explicit version 0 or null reads as 1).
func TestFindClaimsReadsAnExplicitZeroOrNullVersionAsOne(t *testing.T) {
	store := storage.NewMemoryFileStore()
	writeStoredText(t, store, researchrepositories.ResearchClaimsFile, `{"id":"C1","schema_version":0}`+"\n"+`{"id":"C2","schema_version":null}`+"\n")
	repository := researchrepositories.NewResearchRepository(store)

	claims, err := repository.FindClaims()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(claims) != 2 || claims[0].SchemaVersion != 2 || claims[1].SchemaVersion != 2 {
		t.Errorf("expected two claims with version 2, got %+v", claims)
	}
}

// T28 (E23 of the edge-case list): the caller's claims are never changed.
func TestAppendClaimsSetsVersionOneOnACopyAndLeavesTheCallerClaimsAlone(t *testing.T) {
	repository := researchrepositories.NewResearchRepository(storage.NewMemoryFileStore())
	claim := testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
	claim.SchemaVersion = 5
	claims := []researchmodels.Claim{claim}

	if err := repository.AppendClaims(claims); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	foundClaims := newResearchTestClaims(t, repository)

	if claims[0].SchemaVersion != 5 {
		t.Errorf("caller claim changed to version %d", claims[0].SchemaVersion)
	}
	if len(foundClaims) != 1 || foundClaims[0].SchemaVersion != 2 {
		t.Errorf("expected stored version 2, got %+v", foundClaims)
	}
}

// T29 (E25 of the edge-case list): newlines inside text stay on one line.
func TestClaimsWithNewlinesInTextStayOnOneLine(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	claim := testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
	claim.Fact = "first\nsecond\r\nthird"
	claim.Sources[0].Quote = "quote\nwith\rbreaks"

	if err := repository.AppendClaims([]researchmodels.Claim{claim}); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	foundClaims := newResearchTestClaims(t, repository)

	if strings.Count(readStoredText(t, store, researchrepositories.ResearchClaimsFile), "\n") != 1 {
		t.Error("expected exactly one line in the file")
	}
	if len(foundClaims) != 1 || foundClaims[0].Fact != claim.Fact || foundClaims[0].Sources[0].Quote != claim.Sources[0].Quote {
		t.Error("expected the text with newlines to come back unchanged")
	}
}

// T30 (E26 of the edge-case list): a non-UTC time keeps its offset and reads back equal.
func TestClaimCheckedAtWithAnOffsetReadsBackAsTheSameInstant(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	claim := testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
	checkedAt := time.Date(2026, 11, 28, 14, 30, 0, 0, time.FixedZone("plus0530", 5*3600+30*60))
	claim.CheckedAt = &checkedAt

	if err := repository.AppendClaims([]researchmodels.Claim{claim}); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	foundClaims := newResearchTestClaims(t, repository)

	if !strings.Contains(readStoredText(t, store, researchrepositories.ResearchClaimsFile), `"checked_at":"2026-11-28T14:30:00+05:30"`) {
		t.Error("expected the offset to be written")
	}
	if foundClaims[0].CheckedAt == nil || !foundClaims[0].CheckedAt.Equal(checkedAt) {
		t.Errorf("expected the same instant, got %v", foundClaims[0].CheckedAt)
	}
}

// T31 (E32 of the edge-case list): stored empty or null lists read back as non-nil lists.
func TestFindReferenceAndGapsReturnNonNilListsForStoredEmptyLists(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)
	writeStoredText(t, store, researchrepositories.ResearchReferenceFile, `{"schema_version":1,"steps":null}`)
	writeStoredText(t, store, researchrepositories.ResearchGapsFile, `{"schema_version":1,"gaps":null}`)

	foundReference, referenceError := repository.FindReference()
	foundGaps, gapsError := repository.FindGaps()

	if referenceError != nil || gapsError != nil {
		t.Fatalf("find failed: %v %v", referenceError, gapsError)
	}
	if foundReference.Steps == nil {
		t.Error("expected non-nil steps")
	}
	if foundGaps.Gaps == nil {
		t.Error("expected non-nil gaps")
	}
}

// T32 (E37 of the edge-case list): a nil brief writes an empty file.
func TestSaveBriefWithNilBytesWritesAnEmptyFile(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := researchrepositories.NewResearchRepository(store)

	err := repository.SaveBrief(nil)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	exists := requireFileExists(t, store, researchrepositories.ResearchBriefFile)
	if !exists || readStoredText(t, store, researchrepositories.ResearchBriefFile) != "" {
		t.Error("expected an existing empty brief file")
	}
}
