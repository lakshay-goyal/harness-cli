package deploy_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"path"
	"strings"
	"testing"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// versionTestReportPath is where the working verify report lives in the forge store.
const versionTestReportPath = "reports/verify-2026-11-28T09-00.json"

// versionTestLockContent and versionTestPromptContent are the project files a version copies.
// The prompt holds a NUL and a 0xff byte, so a copy that is not byte for byte shows up.
var (
	versionTestLockContent   = []byte("lockfile_version: 1\npackages: []\n")
	versionTestPromptContent = []byte("Draft a post.\x00\xff\n")
)

// versionTestStore is a memory store that records every write and read, and can fail one write or one read by path.
type versionTestStore struct {
	*storage.MemoryFileStore
	writtenPaths     []string
	readCount        int
	failingWritePath string
	failingReadPath  string
}

// newVersionTestStore returns an empty recording store.
func newVersionTestStore() *versionTestStore {
	return &versionTestStore{MemoryFileStore: storage.NewMemoryFileStore()}
}

// WriteFile records the path, or fails for the chosen path.
func (store *versionTestStore) WriteFile(relativePath string, data []byte) error {
	if store.failingWritePath != "" && path.Clean(relativePath) == store.failingWritePath {
		return testutil.ErrDiskFull
	}
	store.writtenPaths = append(store.writtenPaths, path.Clean(relativePath))
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// AppendFile records the path as a write.
func (store *versionTestStore) AppendFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, path.Clean(relativePath))
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// DeleteFile records the path as a write.
func (store *versionTestStore) DeleteFile(relativePath string) error {
	store.writtenPaths = append(store.writtenPaths, path.Clean(relativePath))
	return store.MemoryFileStore.DeleteFile(relativePath)
}

// ReadFile counts the read, or fails for the chosen path.
func (store *versionTestStore) ReadFile(relativePath string) ([]byte, error) {
	store.readCount++
	if store.failingReadPath != "" && path.Clean(relativePath) == store.failingReadPath {
		return nil, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// FileExists counts the check as a read, or fails for the chosen read path.
func (store *versionTestStore) FileExists(relativePath string) (bool, error) {
	store.readCount++
	if store.failingReadPath != "" && path.Clean(relativePath) == store.failingReadPath {
		return false, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.FileExists(relativePath)
}

// ListFiles counts the listing as a read.
func (store *versionTestStore) ListFiles(relativeDirectory string) ([]string, error) {
	store.readCount++
	return store.MemoryFileStore.ListFiles(relativeDirectory)
}

// versionTestDiffer is a fake S52 differ that remembers the specs it got and returns a fixed diff.
type versionTestDiffer struct {
	diff     designmodels.SpecDiff
	oldSpecs []*designmodels.WorkflowSpec
	newSpecs []*designmodels.WorkflowSpec
}

// Diff records both specs and returns the fixed diff.
func (differ *versionTestDiffer) Diff(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) designmodels.SpecDiff {
	differ.oldSpecs = append(differ.oldSpecs, oldSpec)
	differ.newSpecs = append(differ.newSpecs, newSpec)
	return differ.diff
}

// versionTestHarness is a version service on two recording stores, with a fake differ and a JSON log buffer.
type versionTestHarness struct {
	forgeStore   *versionTestStore
	projectStore *versionTestStore
	differ       *versionTestDiffer
	logBuffer    *bytes.Buffer
	service      types.VersionService
	specHash     string
}

// newVersionTestHarness builds the service with working sources in place: spec.yaml (x_posting_valid), a passing
// report for it, forge.lock and prompts/draft.md.
func newVersionTestHarness(t *testing.T) *versionTestHarness {
	t.Helper()

	harness := &versionTestHarness{
		forgeStore:   newVersionTestStore(),
		projectStore: newVersionTestStore(),
		differ:       &versionTestDiffer{diff: designmodels.SpecDiff{SchemaVersion: 1, AddedNodes: []designmodels.NodeSummary{{ID: "post_linkedin", Kind: "action", Effects: "external_write"}}}},
		logBuffer:    &bytes.Buffer{},
	}
	logger := slog.New(slog.NewJSONHandler(harness.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	versionRepository := deployrepositories.NewVersionRepository(harness.forgeStore, harness.projectStore)
	specService := design.NewSpecService(designrepositories.NewSpecRepository(harness.forgeStore), testutil.DiscardLogger())
	reportRepository := verifyrepositories.NewReportRepository(harness.forgeStore)
	harness.service = deploy.NewVersionService(versionRepository, specService, reportRepository, harness.differ, logger, testutil.FixedClock())

	harness.useSpec(t, "x_posting_valid.yaml", verifymodels.VerdictPass, "0.92")
	harness.writeProjectFile(t, "forge.lock", versionTestLockContent)
	harness.writeProjectFile(t, "prompts/draft.md", versionTestPromptContent)
	harness.resetRecording()
	return harness
}

// useSpec puts a test-data spec at spec.yaml and a report for it with the given verdict and draft rubric_pass.
func (harness *versionTestHarness) useSpec(t *testing.T, fileName string, verdict string, rubricPass string) {
	t.Helper()

	harness.writeForgeFile(t, designmodels.DefaultSpecPath, testutil.SpecTestdata(t, fileName))
	harness.specHash = versionTestSpecHash(t, fileName)
	harness.writeForgeFile(t, versionTestReportPath, versionTestReportBytes(t, harness.specHash, verdict, rubricPass))
}

// writeForgeFile puts a file in the forge store without recording it.
func (harness *versionTestHarness) writeForgeFile(t *testing.T, relativePath string, data []byte) {
	t.Helper()

	if err := harness.forgeStore.MemoryFileStore.WriteFile(relativePath, data); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// writeProjectFile puts a file in the project store without recording it.
func (harness *versionTestHarness) writeProjectFile(t *testing.T, relativePath string, data []byte) {
	t.Helper()

	if err := harness.projectStore.MemoryFileStore.WriteFile(relativePath, data); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// deleteForgeFile removes a file from the forge store without recording it.
func (harness *versionTestHarness) deleteForgeFile(t *testing.T, relativePath string) {
	t.Helper()

	if err := harness.forgeStore.MemoryFileStore.DeleteFile(relativePath); err != nil {
		t.Fatalf("could not delete %s: %v", relativePath, err)
	}
}

// deleteProjectFile removes a file from the project store without recording it.
func (harness *versionTestHarness) deleteProjectFile(t *testing.T, relativePath string) {
	t.Helper()

	if err := harness.projectStore.MemoryFileStore.DeleteFile(relativePath); err != nil {
		t.Fatalf("could not delete %s: %v", relativePath, err)
	}
}

// readForgeFile reads a forge store file without counting it; a missing file fails the test.
func (harness *versionTestHarness) readForgeFile(t *testing.T, relativePath string) []byte {
	t.Helper()

	data, err := harness.forgeStore.MemoryFileStore.ReadFile(relativePath)
	if err != nil {
		t.Fatalf("expected %s in the forge store, got %v", relativePath, err)
	}
	return data
}

// forgeFileExists reports whether the forge store holds the file, without counting it.
func (harness *versionTestHarness) forgeFileExists(relativePath string) bool {
	exists, err := harness.forgeStore.MemoryFileStore.FileExists(relativePath)
	return err == nil && exists
}

// resetRecording forgets every write and read recorded so far.
func (harness *versionTestHarness) resetRecording() {
	harness.forgeStore.writtenPaths = nil
	harness.forgeStore.readCount = 0
	harness.projectStore.writtenPaths = nil
	harness.projectStore.readCount = 0
}

// recordVersion records a version from the working files and fails the test on an error.
func (harness *versionTestHarness) recordVersion(t *testing.T, bump string, triggerKind string) *deploymodels.WorkflowVersionMeta {
	t.Helper()

	meta, err := harness.service.RecordVersion(versionTestRecordRequest(bump, triggerKind))
	if err != nil {
		t.Fatalf("recording a %s version failed: %v", bump, err)
	}
	return meta
}

// promote promotes a version with passing evidence and fails the test on an error.
func (harness *versionTestHarness) promote(t *testing.T, version string) {
	t.Helper()

	if _, err := harness.service.Promote(types.PromoteRequest{Version: version, Evidence: promotionGoodEvidence()}); err != nil {
		t.Fatalf("promoting %s failed: %v", version, err)
	}
}

// seedPromotedVersions records and promotes count versions: v1.0.0, then one minor bump each (v1.1.0, v1.2.0 …).
func (harness *versionTestHarness) seedPromotedVersions(t *testing.T, count int) {
	t.Helper()

	harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
	harness.promote(t, "v1.0.0")
	for index := 1; index < count; index++ {
		meta := harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
		harness.promote(t, meta.Version)
	}
	harness.resetRecording()
}

// appendIndexEntry adds a handed-out number without any version files, so the version is incomplete.
func (harness *versionTestHarness) appendIndexEntry(t *testing.T, version string) {
	t.Helper()

	index := deploymodels.VersionIndex{SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion, Versions: []deploymodels.VersionIndexEntry{}}
	if harness.forgeFileExists("versions/index.json") {
		if err := json.Unmarshal(harness.readForgeFile(t, "versions/index.json"), &index); err != nil {
			t.Fatalf("index.json is not JSON: %v", err)
		}
	}
	index.Versions = append(index.Versions, deploymodels.VersionIndexEntry{Version: version, RecordedAt: testutil.FixedTime})
	harness.writeForgeFile(t, "versions/index.json", versionTestJSON(t, index))
	harness.resetRecording()
}

// livePointer decodes versions/live.json.
func (harness *versionTestHarness) livePointer(t *testing.T) deploymodels.LiveVersionPointer {
	t.Helper()

	var pointer deploymodels.LiveVersionPointer
	if err := json.Unmarshal(harness.readForgeFile(t, "versions/live.json"), &pointer); err != nil {
		t.Fatalf("live.json is not JSON: %v", err)
	}
	return pointer
}

// indexedVersions lists the versions of versions/index.json in file order; a missing index gives none.
func (harness *versionTestHarness) indexedVersions(t *testing.T) []string {
	t.Helper()

	versions := []string{}
	if !harness.forgeFileExists("versions/index.json") {
		return versions
	}
	var index deploymodels.VersionIndex
	if err := json.Unmarshal(harness.readForgeFile(t, "versions/index.json"), &index); err != nil {
		t.Fatalf("index.json is not JSON: %v", err)
	}
	for _, entry := range index.Versions {
		versions = append(versions, entry.Version)
	}
	return versions
}

// versionTestRecordRequest asks for a version from spec.yaml (the default path) and the working report.
func versionTestRecordRequest(bump string, triggerKind string) types.RecordVersionRequest {
	return types.RecordVersionRequest{
		SpecPath:   "",
		ReportPath: versionTestReportPath,
		Bump:       bump,
		Trigger:    deploymodels.VersionTrigger{Kind: triggerKind, Detail: "voice score drifting"},
	}
}

// versionTestLoadSpec decodes one test-data spec with the real spec service.
func versionTestLoadSpec(t *testing.T, fileName string) *designmodels.WorkflowSpec {
	t.Helper()

	specService := design.NewSpecService(designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, fileName, designmodels.DefaultSpecPath)), testutil.DiscardLogger())
	spec, err := specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load %s: %v", fileName, err)
	}
	return spec
}

// versionTestSpecHash is S05's SpecHash of one test-data spec.
func versionTestSpecHash(t *testing.T, fileName string) string {
	t.Helper()

	specService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	specHash, err := specService.SpecHash(versionTestLoadSpec(t, fileName))
	if err != nil {
		t.Fatalf("could not hash %s: %v", fileName, err)
	}
	return specHash
}

// versionTestReportBytes is a verify report for specHash with one L1 node "draft" and one passing criterion SC1.
func versionTestReportBytes(t *testing.T, specHash string, verdict string, rubricPass string) []byte {
	t.Helper()

	report := verifymodels.VerifyReport{
		SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:      "x-scheduled-posts",
		SpecHash:      specHash,
		Verdict:       verdict,
		Layers: map[string]verifymodels.LayerResult{
			verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{
				{ID: "draft", Kind: "llm", Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"rubric_pass": rubricPass}},
			}},
			verifymodels.LayerL4: {Status: sharedmodels.CheckStatusPass, Criteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}}},
		},
		CreatedAt: testutil.FixedTime,
	}
	return versionTestJSON(t, report)
}

// versionTestJSON encodes a value as indented JSON.
func versionTestJSON(t *testing.T, value any) []byte {
	t.Helper()

	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("could not encode %T: %v", value, err)
	}
	return data
}

// versionTestSHA256 is the 64-character lowercase hex SHA-256 of data (D20).
func versionTestSHA256(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// versionTestFilePaths lists the paths of a meta file list, in order.
func versionTestFilePaths(files []deploymodels.VersionFileRecord) []string {
	paths := []string{}
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	return paths
}

// versionTestErrorCode is the ErrorCode of a typed error, or "" when the error has none.
func versionTestErrorCode(err error) string {
	var errorCoder types.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return ""
}

// versionTestRequireCode checks the error code and the exit code of a typed error.
func versionTestRequireCode(t *testing.T, err error, wantCode string, wantExitCode int) {
	t.Helper()

	if versionTestErrorCode(err) != wantCode {
		t.Fatalf("expected error code %q, got %q (%v)", wantCode, versionTestErrorCode(err), err)
	}
	if sharederrors.ExitCodeFor(err) != wantExitCode {
		t.Errorf("expected exit code %d, got %d", wantExitCode, sharederrors.ExitCodeFor(err))
	}
}

// versionTestRequireNoVersionWrites fails when anything under versions/ was written since the last reset.
func versionTestRequireNoVersionWrites(t *testing.T, harness *versionTestHarness) {
	t.Helper()

	for _, writtenPath := range harness.forgeStore.writtenPaths {
		if strings.HasPrefix(writtenPath, "versions/") {
			t.Errorf("expected no write under versions/, got %s", writtenPath)
		}
	}
}
