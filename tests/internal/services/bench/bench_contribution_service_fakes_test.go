package bench_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"path"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The run, task and home directory of the bench contribution service tests (S76 §4.2 example).
const (
	benchContributionTestRunID         = "run-20261128T130000-a1b2c3"
	benchContributionTestTaskID        = "prod-157f0f67e47d"
	benchContributionTestHomeDirectory = "/Users/janedoe"
)

// errBenchContributionTestDeleteError is the failure of a delete during cleanup, distinct from testutil.ErrDiskFull.
var errBenchContributionTestDeleteError = errors.New("delete refused")

// benchContributionTestAnthropicKey is an Anthropic-shaped test key, built by concatenation (S13 practice).
var benchContributionTestAnthropicKey = "sk-ant-" + "a1B2a1B2a1B2a1B2a1B2a1B2"

// benchContributionTestDraftFileNames are the four files of a complete draft, in write order.
var benchContributionTestDraftFileNames = []string{"task.yaml", "persona.yaml", "reference_spec.yaml", "contribution.json"}

// benchContributionTestSeededValues are personal or secret values seeded into the inputs; none may reach a draft
// file or a log line. They are compared without regard to letter case.
var benchContributionTestSeededValues = []string{
	"jane.doe@example.com", "jane doe", "janedoe", "7946", "sk-ant", "a1b2a1b2", "token=abc", "services/t0",
	"acme corp", "span output canary", "leak.me",
}

// benchContributionStoreCall is one FileStore call the recording store saw.
type benchContributionStoreCall struct {
	method string
	path   string
}

// benchContributionRecordingStore records every FileStore call and can fail chosen ones. RootDirectory is not
// recorded: it reads no file.
type benchContributionRecordingStore struct {
	types.FileStore
	calls            []benchContributionStoreCall
	failWriteSuffix  string // a WriteFile of a path with this suffix fails with testutil.ErrDiskFull
	failDelete       bool   // every DeleteFile fails with errBenchContributionTestDeleteError
	failReadPath     string // ReadFile of this path fails with testutil.ErrDiskFull; FileExists says it exists
	failExistsSuffix string // FileExists of a path with this suffix fails with testutil.ErrDiskFull
}

// ReadFile records the call and fails for failReadPath.
func (store *benchContributionRecordingStore) ReadFile(relativePath string) ([]byte, error) {
	store.calls = append(store.calls, benchContributionStoreCall{"ReadFile", relativePath})
	if store.failReadPath != "" && relativePath == store.failReadPath {
		return nil, testutil.ErrDiskFull
	}
	return store.FileStore.ReadFile(relativePath)
}

// WriteFile records the call and fails for a path with failWriteSuffix.
func (store *benchContributionRecordingStore) WriteFile(relativePath string, data []byte) error {
	store.calls = append(store.calls, benchContributionStoreCall{"WriteFile", relativePath})
	if store.failWriteSuffix != "" && strings.HasSuffix(relativePath, store.failWriteSuffix) {
		return testutil.ErrDiskFull
	}
	return store.FileStore.WriteFile(relativePath, data)
}

// FileExists records the call, fails for failExistsSuffix and says failReadPath exists.
func (store *benchContributionRecordingStore) FileExists(relativePath string) (bool, error) {
	store.calls = append(store.calls, benchContributionStoreCall{"FileExists", relativePath})
	if store.failExistsSuffix != "" && strings.HasSuffix(relativePath, store.failExistsSuffix) {
		return false, testutil.ErrDiskFull
	}
	if store.failReadPath != "" && relativePath == store.failReadPath {
		return true, nil
	}
	return store.FileStore.FileExists(relativePath)
}

// AppendFile records the call.
func (store *benchContributionRecordingStore) AppendFile(relativePath string, data []byte) error {
	store.calls = append(store.calls, benchContributionStoreCall{"AppendFile", relativePath})
	return store.FileStore.AppendFile(relativePath, data)
}

// ListFiles records the call.
func (store *benchContributionRecordingStore) ListFiles(relativeDirectory string) ([]string, error) {
	store.calls = append(store.calls, benchContributionStoreCall{"ListFiles", relativeDirectory})
	return store.FileStore.ListFiles(relativeDirectory)
}

// DeleteFile records the call and fails when failDelete is set.
func (store *benchContributionRecordingStore) DeleteFile(relativePath string) error {
	store.calls = append(store.calls, benchContributionStoreCall{"DeleteFile", relativePath})
	if store.failDelete {
		return errBenchContributionTestDeleteError
	}
	return store.FileStore.DeleteFile(relativePath)
}

// writeCount is the number of WriteFile and AppendFile calls.
func (store *benchContributionRecordingStore) writeCount() int {
	count := 0
	for _, call := range store.calls {
		if call.method == "WriteFile" || call.method == "AppendFile" {
			count++
		}
	}
	return count
}

// benchContributionClock is the injected clock; it counts how often it was read.
type benchContributionClock struct {
	calls int
}

// currentTime counts the read and returns testutil.FixedTime.
func (clock *benchContributionClock) currentTime() time.Time {
	clock.calls++
	return testutil.FixedTime
}

// benchContributionCountingScanner is the real S13 scanner that counts its calls.
type benchContributionCountingScanner struct {
	calls int
}

// FindLiteralSecrets counts the call and asks the real scanner.
func (scanner *benchContributionCountingScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	scanner.calls++
	return shared.NewSecretScanner().FindLiteralSecrets(text)
}

// benchContributionFindIntentRepository is the real intent repository whose FindIntent returns a fixed intent.
type benchContributionFindIntentRepository struct {
	types.IntentRepository
	intent *intakemodels.IntentContract
}

// FindIntent returns the fixed intent.
func (repository *benchContributionFindIntentRepository) FindIntent() (*intakemodels.IntentContract, error) {
	return repository.intent, nil
}

// benchContributionFailingTaskRepository is a contribution task opener result whose FindTask returns a fixed answer.
type benchContributionFailingTaskRepository struct {
	task *benchmodels.BenchTask
	err  error
}

// ListTaskIDs is not used by the contribution service.
func (repository *benchContributionFailingTaskRepository) ListTaskIDs() ([]string, error) {
	return nil, repository.err
}

// FindTask returns the fixed task and error.
func (repository *benchContributionFailingTaskRepository) FindTask(taskID string) (*benchmodels.BenchTask, error) {
	return repository.task, repository.err
}

// FindPersona is not used by the contribution service.
func (repository *benchContributionFailingTaskRepository) FindPersona(personaPath string) (*sharedmodels.Persona, error) {
	return nil, repository.err
}

// benchContributionTaskFiles copies the draft folder of the test task from the memory store into a MapFS rooted at
// contributions/bench, the way wiring's os.DirFS opener sees the folder.
func benchContributionTaskFiles(memoryStore types.FileStore) fstest.MapFS {
	taskFiles := fstest.MapFS{}
	filePaths, err := memoryStore.ListFiles(path.Join(benchrepositories.BenchContributionsDirectory, benchContributionTestTaskID))
	if err != nil {
		return taskFiles
	}
	for _, filePath := range filePaths {
		data, err := memoryStore.ReadFile(filePath)
		if err != nil {
			continue
		}
		taskFiles[strings.TrimPrefix(filePath, benchrepositories.BenchContributionsDirectory+"/")] = &fstest.MapFile{Data: data}
	}
	return taskFiles
}

// benchContributionHarness holds one service under test, its stores, clock, scanner and log buffer.
type benchContributionHarness struct {
	memoryStore  *storage.MemoryFileStore
	store        *benchContributionRecordingStore
	logBuffer    *bytes.Buffer
	clock        *benchContributionClock
	scanner      *benchContributionCountingScanner
	dependencies types.BenchContributionDependencies
	settings     types.BenchContributionSettings
}

// newBenchContributionHarness builds every §4.7 dependency on one recording store over a memory store.
// Seeding goes to the memory store directly, so the recording store sees only the service's own calls.
func newBenchContributionHarness() *benchContributionHarness {
	memoryStore := storage.NewMemoryFileStore()
	recordingStore := &benchContributionRecordingStore{FileStore: memoryStore}
	logBuffer := &bytes.Buffer{}
	clock := &benchContributionClock{}
	scanner := &benchContributionCountingScanner{}
	specRepository := designrepositories.NewSpecRepository(recordingStore)
	logger := slog.New(slog.NewJSONHandler(logBuffer, nil))
	harness := &benchContributionHarness{memoryStore: memoryStore, store: recordingStore, logBuffer: logBuffer, clock: clock, scanner: scanner,
		settings: types.BenchContributionSettings{HomeDirectory: benchContributionTestHomeDirectory}}
	harness.dependencies = types.BenchContributionDependencies{
		RunRepository:               deployrepositories.NewRunRepository(recordingStore),
		RegressionFixtureRepository: monitorrepositories.NewRegressionFixtureRepository(recordingStore),
		IntentRepository:            intakerepositories.NewIntentRepository(recordingStore),
		SpecService:                 design.NewSpecService(specRepository, logger),
		SpecRepository:              specRepository,
		BenchContributionRepository: benchrepositories.NewBenchContributionRepository(recordingStore),
		OpenContributionTasks: func() types.BenchTaskRepository {
			return benchrepositories.NewBenchTaskRepository(benchContributionTaskFiles(memoryStore), ".")
		},
		SecretScanner: scanner,
		Logger:        logger,
		CurrentTime:   clock.currentTime,
	}
	return harness
}

// benchContributionTestRequest is a validated request with consent for the test run.
func benchContributionTestRequest() requests.BenchContributeRequest {
	return requests.BenchContributeRequest{
		RunID: benchContributionTestRunID, ArgumentCount: 1, Consent: true,
		Category: benchmodels.BenchCategorySocialPosting, Difficulty: benchmodels.BenchDifficultyMedium, Feasibility: benchmodels.BenchFeasibilityFeasible,
		RedactTerms: []string{"Acme Corp"},
	}
}

// benchContributionTestIntent is the x-posting intent with personal data in the goal, constraints, signer and input:
// an email, a phone number, a known name, a URL with a token, an S13 key, the home directory and a --redact term.
func benchContributionTestIntent() *intakemodels.IntentContract {
	intent := testutil.NewXPostingIntent()
	intent.Goal = "Post my content calendar to X 3x a day for jane.doe@example.com using " + benchContributionTestAnthropicKey
	intent.Inputs = []intakemodels.NamedSource{{Name: "calendar", Value: "google_sheets://Jane Doe/Content Q1"}}
	intent.Constraints = []string{
		"never post on weekends",
		"Call +44 20 7946 0958 if it breaks",
		"Send reports to Jane Doe at https://hooks.example.com/services/T0/B0?token=abc",
		"Keep logs in /Users/janedoe/forge for Acme Corp",
	}
	intent.Assumptions = []intakemodels.Assumption{{Slot: "timezone", Value: "Europe/London", Assumed: false}}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "Jane Doe", SignedAt: testutil.FixedTime, ContentHash: "0a1b2c"}
	return intent
}

// benchContributionTestSpec is the S05 x-posting spec with a ledger assert on its publish node.
func benchContributionTestSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()
	specRepository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))
	spec, err := specRepository.FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the x-posting spec: %v", err)
	}
	for nodeIndex := range spec.Nodes {
		if spec.Nodes[nodeIndex].ID == "publish" {
			spec.Nodes[nodeIndex].Verify.Assert = []string{"ledger: at most 3 posts per day"}
		}
	}
	return spec
}

// benchContributionTestFixture is the S55 fixture of the test run; its one span holds text that must never be copied.
func benchContributionTestFixture(specHash string) *monitormodels.RegressionFixture {
	return &monitormodels.RegressionFixture{
		SchemaVersion: 1, RunID: benchContributionTestRunID, SpecHash: specHash,
		FailedNode: "publish", ErrorCode: "unauthorized", Reason: "x/create_post answered 401",
		StartedAt: testutil.FixedTime, CapturedAt: testutil.FixedTime,
		Spans: []monitormodels.RegressionSpan{{NodeID: "publish", Status: "failed", ErrorCode: "unauthorized",
			OutputText: "span output canary for leak.me@example.com"}},
	}
}

// benchContributionTestRunEntry is one run index line of the test run with the given status.
func benchContributionTestRunEntry(status string) deploymodels.RunIndexEntry {
	return deploymodels.RunIndexEntry{SchemaVersion: 1, RunID: benchContributionTestRunID, Status: status, Trigger: deploymodels.RunTriggerSchedule,
		StartedAt: testutil.FixedTime, RecordedAt: testutil.FixedTime}
}

// seedRunEntries appends index lines to deploy/runs.jsonl.
func (harness *benchContributionHarness) seedRunEntries(t *testing.T, entries ...deploymodels.RunIndexEntry) {
	t.Helper()
	runRepository := deployrepositories.NewRunRepository(harness.memoryStore)
	for _, entry := range entries {
		if err := runRepository.AppendRunIndexEntry(entry); err != nil {
			t.Fatalf("could not seed the run index: %v", err)
		}
	}
}

// seedSpec saves the spec as spec.yaml and returns its S05 hash.
func (harness *benchContributionHarness) seedSpec(t *testing.T, spec *designmodels.WorkflowSpec) string {
	t.Helper()
	specRepository := designrepositories.NewSpecRepository(harness.memoryStore)
	if err := specRepository.SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not seed spec.yaml: %v", err)
	}
	specService := design.NewSpecService(specRepository, testutil.DiscardLogger())
	loadedSpec, err := specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load the seeded spec: %v", err)
	}
	specHash, err := specService.SpecHash(loadedSpec)
	if err != nil {
		t.Fatalf("could not hash the seeded spec: %v", err)
	}
	return specHash
}

// seedFixture saves regressions/<run-id>.json.
func (harness *benchContributionHarness) seedFixture(t *testing.T, fixture *monitormodels.RegressionFixture) {
	t.Helper()
	if _, err := monitorrepositories.NewRegressionFixtureRepository(harness.memoryStore).SaveRegressionFixture(fixture); err != nil {
		t.Fatalf("could not seed the fixture: %v", err)
	}
}

// seedIntent saves intent.yaml.
func (harness *benchContributionHarness) seedIntent(t *testing.T, intent *intakemodels.IntentContract) {
	t.Helper()
	if err := intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not seed intent.yaml: %v", err)
	}
}

// seedFailedRun seeds one failed run with a matching fixture, the test intent and the test spec.
func (harness *benchContributionHarness) seedFailedRun(t *testing.T) {
	t.Helper()
	harness.seedRunEntries(t, benchContributionTestRunEntry(deploymodels.RunStatusFailed))
	specHash := harness.seedSpec(t, benchContributionTestSpec(t))
	harness.seedFixture(t, benchContributionTestFixture(specHash))
	harness.seedIntent(t, benchContributionTestIntent())
}

// writeRaw puts raw bytes into the memory store, for corrupt or hand-made files.
func (harness *benchContributionHarness) writeRaw(t *testing.T, relativePath string, data string) {
	t.Helper()
	if err := harness.memoryStore.WriteFile(relativePath, []byte(data)); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// deleteRaw removes one file from the memory store.
func (harness *benchContributionHarness) deleteRaw(t *testing.T, relativePath string) {
	t.Helper()
	if err := harness.memoryStore.DeleteFile(relativePath); err != nil {
		t.Fatalf("could not delete %s: %v", relativePath, err)
	}
}

// service builds the service from the harness dependencies.
func (harness *benchContributionHarness) service() types.BenchContributionService {
	return bench.NewBenchContributionService(harness.dependencies, harness.settings)
}

// contribute runs the feature once with the standard request.
func (harness *benchContributionHarness) contribute() (*benchmodels.BenchContributionResult, error) {
	return harness.service().ContributeProductionFailure(benchContributionTestRequest())
}

// draftFiles returns the draft files that exist, by file name.
func (harness *benchContributionHarness) draftFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, fileName := range benchContributionTestDraftFileNames {
		data, err := harness.memoryStore.ReadFile(benchrepositories.BenchContributionFilePath(benchContributionTestTaskID, fileName))
		if err == nil {
			files[fileName] = string(data)
		}
	}
	return files
}

// logRecords decodes every JSON log line.
func (harness *benchContributionHarness) logRecords(t *testing.T) []map[string]any {
	t.Helper()
	records := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(harness.logBuffer.String()), "\n") {
		if line == "" {
			continue
		}
		record := map[string]any{}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		records = append(records, record)
	}
	return records
}

// benchContributionRequireNoSeededValue fails the test when the text holds a seeded value (any letter case).
func benchContributionRequireNoSeededValue(t *testing.T, where string, text string) {
	t.Helper()
	lowerText := strings.ToLower(text)
	for _, seededValue := range benchContributionTestSeededValues {
		if strings.Contains(lowerText, seededValue) {
			t.Errorf("%s holds the seeded value %q:\n%s", where, seededValue, text)
		}
	}
}
