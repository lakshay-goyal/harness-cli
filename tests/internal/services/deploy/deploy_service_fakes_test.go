package deploy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Absolute folders and programs of every deploy service fixture.
const (
	deployTestForgeDirectory   = "/Users/ana/x-poster/.forge"
	deployTestProjectDirectory = "/Users/ana/x-poster"
	deployTestForgeExecutable  = "/usr/local/bin/forge"
	deployTestNodePath         = "/opt/homebrew/bin/node"
)

// deployTestRunID is the run id the fixed clock and the first random bytes 0a 1b 2c give.
const deployTestRunID = "run-20261128T090000-0a1b2c"

// deployTestSecretValue is a fake secret value: it must never reach an index line, a log, an error or output.log.
const deployTestSecretValue = "sk-ant-deploytest-0123456789abcdef"

// deployTestFutureTimeout is a timeout_at after the fixed clock; deployTestNowTimeout is exactly the fixed clock.
const (
	deployTestFutureTimeout = "2026-11-29T09:00:00.000Z"
	deployTestNowTimeout    = "2026-11-28T09:00:00.000Z"
)

// deployTestMonday is a weekday tick three minutes after a 09:00 fire (E16).
var deployTestMonday = time.Date(2026, 11, 30, 9, 3, 10, 0, time.UTC)

// deployTestRandomBytes are 0a 1b 2c followed by enough bytes for many run ids.
func deployTestRandomBytes() []byte {
	randomBytes := []byte{0x0a, 0x1b, 0x2c}
	for index := 0; index < 90; index++ {
		randomBytes = append(randomBytes, byte(0x30+index))
	}
	return randomBytes
}

// deployFakeDeployer records Install and Uninstall and returns canned errors.
type deployFakeDeployer struct {
	name             string
	installError     error
	onInstall        func() // called during Install when set
	uninstallError   error
	installedEntries []types.SchedulerEntry
	uninstalledIDs   []string
}

// Name returns the configured scheduler name.
func (deployer *deployFakeDeployer) Name() string { return deployer.name }

// Install records the entry and returns the canned error.
func (deployer *deployFakeDeployer) Install(ctx context.Context, entry types.SchedulerEntry) error {
	deployer.installedEntries = append(deployer.installedEntries, entry)
	if deployer.onInstall != nil {
		deployer.onInstall()
	}
	return deployer.installError
}

// Uninstall records the id and returns the canned error.
func (deployer *deployFakeDeployer) Uninstall(ctx context.Context, entryID string) error {
	deployer.uninstalledIDs = append(deployer.uninstalledIDs, entryID)
	return deployer.uninstallError
}

// deployFakeProcessRunner answers LookPath from a table. The deploy service itself must never start a program with it.
type deployFakeProcessRunner struct {
	paths      map[string]string
	lookPathed []string
	requests   []types.ProcessRequest
}

// LookPath returns the path from the table, or exec's not-found error.
func (runner *deployFakeProcessRunner) LookPath(program string) (string, error) {
	runner.lookPathed = append(runner.lookPathed, program)
	path, found := runner.paths[program]
	if !found {
		return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
	}
	return path, nil
}

// Run fails; node and python runs of the workflow go through the NodeRunner.
func (runner *deployFakeProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	runner.requests = append(runner.requests, request)
	return types.ProcessResult{}, fmt.Errorf("ProcessRunner.Run must not be called by the deploy service")
}

// deployNodeStep is what the fake node does on one call.
type deployNodeStep struct {
	exitCode      int
	stdout        string // "{run_id}" is replaced by the run id of the call
	stderr        string
	err           error
	pendingNodeID string // when set, a pending approval for this node is added to approvals/<id>.json
	pendingTimout string // timeout_at of that pending entry ("" = deployTestFutureTimeout)
	numberPending bool   // when true, the pending node id gets the call number appended (approve_01 …)
	cancelContext bool   // when true, the run's context is cancelled and its error returned
}

// deployFakeNodeRunner plays its steps in order (the last step repeats) and records every request.
type deployFakeNodeRunner struct {
	forgeStore  types.FileStore
	steps       []deployNodeStep
	cancelRun   context.CancelFunc
	requests    []types.NodeRunRequest
	writeErrors []error
	clock       *testClock    // when set, each run moves the clock on by runDuration
	runDuration time.Duration // how long each fake run takes on clock
}

// Run records the request, writes the step's approval and returns the step's result.
func (runner *deployFakeNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	if runner.clock != nil {
		runner.clock.advance(runner.runDuration)
	}
	step := deployNodeStep{stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}
	if len(runner.steps) > 0 {
		stepIndex := len(runner.requests) - 1
		if stepIndex >= len(runner.steps) {
			stepIndex = len(runner.steps) - 1
		}
		step = runner.steps[stepIndex]
	}
	if step.cancelContext && runner.cancelRun != nil {
		runner.cancelRun()
		return types.NodeRunResult{}, ctx.Err()
	}
	if step.err != nil {
		return types.NodeRunResult{}, step.err
	}
	runID := deployArgumentAfter(request.Arguments, "--run-id")
	runner.addPendingApproval(step, runID)
	stdout := strings.ReplaceAll(step.stdout, "{run_id}", runID)
	return types.NodeRunResult{ExitCode: step.exitCode, Stdout: []byte(stdout), Stderr: []byte(step.stderr)}, nil
}

// addPendingApproval writes the step's pending approval, as the S27 runtime would.
func (runner *deployFakeNodeRunner) addPendingApproval(step deployNodeStep, runID string) {
	if step.pendingNodeID == "" {
		return
	}
	nodeID := step.pendingNodeID
	if step.numberPending {
		nodeID = fmt.Sprintf("%s_%02d", step.pendingNodeID, len(runner.requests))
	}
	timeoutAt := step.pendingTimout
	if timeoutAt == "" {
		timeoutAt = deployTestFutureTimeout
	}
	if err := deployAddPendingApproval(runner.forgeStore, runID, nodeID, timeoutAt); err != nil {
		runner.writeErrors = append(runner.writeErrors, err)
	}
}

// CheckVersion answers a supported node.
func (runner *deployFakeNodeRunner) CheckVersion(ctx context.Context) (string, error) {
	return "v22.18.0", nil
}

// deployArgumentAfter returns the argument after a flag, or "" when the flag is absent.
func deployArgumentAfter(arguments []string, flag string) string {
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == flag {
			return arguments[index+1]
		}
	}
	return ""
}

// deploySummaryLine is S34's RunSummary line for the call's run id ("{run_id}" is filled in by the fake node).
func deploySummaryLine(status string, failedNode string, errorCode string) string {
	summary := `{"run_id":"{run_id}","status":"` + status + `","nodes_run":2,"nodes_skipped":0`
	if failedNode != "" {
		summary += `,"failed_node":"` + failedNode + `"`
	}
	if errorCode != "" {
		summary += `,"error_code":"` + errorCode + `"`
	}
	return summary + "}\n"
}

// deployAddPendingApproval adds one pending entry to approvals/<run id>.json, creating the file when missing.
func deployAddPendingApproval(fileStore types.FileStore, runID string, nodeID string, timeoutAt string) error {
	approvalFile := deploymodels.ApprovalFile{SchemaVersion: 1, RunID: runID, Entries: []deploymodels.ApprovalEntry{}}
	existing, err := fileStore.ReadFile("approvals/" + runID + ".json")
	if err == nil {
		if decodeError := json.Unmarshal(existing, &approvalFile); decodeError != nil {
			return decodeError
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	approvalFile.Entries = append(approvalFile.Entries, deploymodels.ApprovalEntry{
		NodeID: nodeID, Status: deploymodels.ApprovalStatusPending, Channel: "cli", Summary: "would post to x: hello",
		Payload: json.RawMessage(`{"text":"hello"}`), RequestedAt: "2026-11-28T08:59:00.000Z", TimeoutAt: timeoutAt,
	})
	sort.Slice(approvalFile.Entries, func(left int, right int) bool {
		return approvalFile.Entries[left].NodeID < approvalFile.Entries[right].NodeID
	})
	data, err := json.Marshal(approvalFile)
	if err != nil {
		return err
	}
	return fileStore.WriteFile("approvals/"+runID+".json", data)
}

// deployFakeRunLock is an in-memory RunLock: holder nil means free.
type deployFakeRunLock struct {
	holder            []byte
	takeoverBlocked   bool   // ReplaceStale answers false (another process or a takeover file)
	vanishBeforeRead  bool   // the holder disappears right before the first ReadHolder (finder E26)
	takenOverBy       []byte // when set, another process holds the lock from the next ReadHolder on (review F03)
	tryAcquireCalls   int
	acquiredContents  [][]byte
	releaseCalls      int
	replaceStaleCalls int
	expectedHolders   [][]byte
}

// TryAcquire takes the lock when it is free.
func (runLock *deployFakeRunLock) TryAcquire(content []byte) (bool, error) {
	runLock.tryAcquireCalls++
	if runLock.holder != nil {
		return false, nil
	}
	runLock.holder = content
	runLock.acquiredContents = append(runLock.acquiredContents, content)
	return true, nil
}

// ReadHolder returns the holder, or fs.ErrNotExist when the lock is free.
func (runLock *deployFakeRunLock) ReadHolder() ([]byte, error) {
	if runLock.takenOverBy != nil {
		runLock.holder = runLock.takenOverBy
	}
	if runLock.vanishBeforeRead {
		runLock.vanishBeforeRead = false
		runLock.holder = nil
	}
	if runLock.holder == nil {
		return nil, fs.ErrNotExist
	}
	return runLock.holder, nil
}

// Release frees the lock.
func (runLock *deployFakeRunLock) Release() error {
	runLock.releaseCalls++
	runLock.holder = nil
	return nil
}

// ReplaceStale swaps the holder only when it still equals expectedHolder and no takeover is blocked.
func (runLock *deployFakeRunLock) ReplaceStale(expectedHolder []byte, content []byte) (bool, error) {
	runLock.replaceStaleCalls++
	runLock.expectedHolders = append(runLock.expectedHolders, expectedHolder)
	if runLock.takeoverBlocked || !bytes.Equal(runLock.holder, expectedHolder) {
		return false, nil
	}
	runLock.holder = content
	runLock.acquiredContents = append(runLock.acquiredContents, content)
	return true, nil
}

// deployFakeSecretScanner finds every copy of deployTestSecretValue.
type deployFakeSecretScanner struct{}

// FindLiteralSecrets returns one match per copy of the fake secret.
func (deployFakeSecretScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	matches := []sharedmodels.SecretMatch{}
	searchFrom := 0
	for {
		index := strings.Index(text[searchFrom:], deployTestSecretValue)
		if index < 0 {
			return matches
		}
		start := searchFrom + index
		matches = append(matches, sharedmodels.SecretMatch{Rule: sharedmodels.SecretRuleAnthropicAPIKey, Start: start, End: start + len(deployTestSecretValue)})
		searchFrom = start + len(deployTestSecretValue)
	}
}

// deployFakeSpecService returns the fixture spec; SpecHash is the real S05 hash.
type deployFakeSpecService struct {
	types.SpecService
	spec *designmodels.WorkflowSpec
}

// GetSpec returns the current spec.
func (service *deployFakeSpecService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	return service.spec, nil
}

// deployFakeIntentService returns the fixture intent; IntentHash is the real S04 hash.
type deployFakeIntentService struct {
	types.IntentService
	intent *intakemodels.IntentContract
}

// GetIntent returns the current intent.
func (service *deployFakeIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return service.intent, nil
}

// deployCountingFileStore is a memory store that counts writes, appends, deletes and reads.
type deployCountingFileStore struct {
	*storage.MemoryFileStore
	writeCalls int
	readCalls  int
}

// WriteFile counts the write.
func (store *deployCountingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writeCalls++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// AppendFile counts the append as a write.
func (store *deployCountingFileStore) AppendFile(relativePath string, data []byte) error {
	store.writeCalls++
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// DeleteFile counts the delete as a write.
func (store *deployCountingFileStore) DeleteFile(relativePath string) error {
	store.writeCalls++
	return store.MemoryFileStore.DeleteFile(relativePath)
}

// ReadFile counts the read.
func (store *deployCountingFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.readCalls++
	return store.MemoryFileStore.ReadFile(relativePath)
}

// deployPathFailingFileStore is a memory store whose WriteFile or AppendFile fails for one path.
type deployPathFailingFileStore struct {
	*storage.MemoryFileStore
	failingWritePath  string
	failingAppendPath string
}

// WriteFile fails for the chosen path.
func (store *deployPathFailingFileStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == store.failingWritePath {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// AppendFile fails for the chosen path.
func (store *deployPathFailingFileStore) AppendFile(relativePath string, data []byte) error {
	if relativePath == store.failingAppendPath {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// deployUnreadableFileStore says every file exists but fails every read.
type deployUnreadableFileStore struct {
	*storage.MemoryFileStore
}

// FileExists always says yes, so the code goes on to read.
func (deployUnreadableFileStore) FileExists(string) (bool, error) { return true, nil }

// ReadFile always fails.
func (deployUnreadableFileStore) ReadFile(string) ([]byte, error) { return nil, testutil.ErrDiskFull }

// deployXPostingSpec is the x-posting spec: weekday schedule in Berlin, an llm, a human and an action node.
func deployXPostingSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "x-scheduled-posts",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/Berlin"},
		Secrets: []string{"X_API_TOKEN"},
		Nodes: []designmodels.SpecNode{
			{ID: "draft", Kind: designmodels.NodeKindLLM},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "cli", Timeout: "24h"}},
			{ID: "publish", Kind: designmodels.NodeKindAction, Uses: "mcp:x/create_post", Effects: designmodels.NodeEffectExternalWrite},
		},
		Edges: [][2]string{{"draft", "approve"}, {"approve", "publish"}},
	}
}

// deployIntent is the job-search intent with L2 autonomy and three canary runs.
func deployIntent() *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Autonomy = intakemodels.AutonomyApproveFirstRuns
	intent.CanaryRuns = 3
	return intent
}

// deployServiceFixture holds every fake and store one deploy service test needs.
type deployServiceFixture struct {
	forgeMemory     *storage.MemoryFileStore
	forgeStore      *deployCountingFileStore
	deploymentStore types.FileStore // the store of the deployment repository; nil = forgeStore
	runStore        types.FileStore // the store of the run repository; nil = forgeStore
	projectStore    *storage.MemoryFileStore
	phaseService    types.PhaseService
	intentService   *deployFakeIntentService
	specService     *deployFakeSpecService
	deployer        *deployFakeDeployer
	nodeRunner      *deployFakeNodeRunner
	pythonRunner    *deployFakeNodeRunner // runs python-family exports (D1671)
	processRunner   *deployFakeProcessRunner
	runLock         *deployFakeRunLock
	clock           *testClock
	randomSource    io.Reader
	settings        types.DeploySettings
	logOutput       *bytes.Buffer
	loginService    *deployFakeLoginService
	// secretEnvFileService reads .env for live runs (feature 006); nil keeps Forge's environment only.
	secretEnvFileService types.SecretEnvFileService
	// frameworkChangeService checks the framework before a deploy and a run; nil skips the check.
	frameworkChangeService types.FrameworkChangeService
	// environmentChecker says whether a Python product can run; nil = ready, with the Python it was deployed with.
	environmentChecker types.ProductEnvironmentChecker
}

// deployFakeLoginService answers SavedOpenRouterAPIKey with a fixed key or error; Login is never used by deploy.
type deployFakeLoginService struct {
	types.LoginService
	apiKey string
	err    error
}

// SavedOpenRouterAPIKey returns the fixed answer.
func (service *deployFakeLoginService) SavedAgentModel() string {
	return sharedmodels.DefaultAgentModel
}

func (service *deployFakeLoginService) SavedFramework() string {
	return intakemodels.FrameworkTypeScript
}

func (service *deployFakeLoginService) FixedFramework() (string, bool) {
	return "", false
}

func (service *deployFakeLoginService) SavedOpenRouterAPIKey() (string, error) {
	return service.apiKey, service.err
}

// newDeployServiceFixture returns a project whose verify and simulate phases passed with approved gates, a built
// project folder, node on PATH and a crontab-named fake deployer.
func newDeployServiceFixture(t *testing.T) *deployServiceFixture {
	t.Helper()

	clock := newTestClock()
	forgeMemory := newInitializedStore(t)
	phaseService := newTestPhaseService(forgeMemory, clock.currentTime)
	deployPassPhasesThroughSimulate(t, phaseService)
	projectStore := storage.NewMemoryFileStore()
	if err := projectStore.WriteFile(verifymodels.CompiledEntryFile, []byte("// main\n")); err != nil {
		t.Fatalf("could not write src/main.ts: %v", err)
	}
	realSpecService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	realIntentService := intake.NewIntentService(intakerepositories.NewIntentRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	forgeStore := &deployCountingFileStore{MemoryFileStore: forgeMemory}
	return &deployServiceFixture{
		forgeMemory:   forgeMemory,
		forgeStore:    forgeStore,
		projectStore:  projectStore,
		phaseService:  phaseService,
		intentService: &deployFakeIntentService{IntentService: realIntentService, intent: deployIntent()},
		specService:   &deployFakeSpecService{SpecService: realSpecService, spec: deployXPostingSpec()},
		deployer:      &deployFakeDeployer{name: "crontab"},
		nodeRunner:    &deployFakeNodeRunner{forgeStore: forgeStore},
		pythonRunner:  &deployFakeNodeRunner{forgeStore: forgeStore},
		processRunner: &deployFakeProcessRunner{paths: map[string]string{"node": deployTestNodePath}},
		runLock:       &deployFakeRunLock{},
		clock:         clock,
		randomSource:  bytes.NewReader(deployTestRandomBytes()),
		settings: types.DeploySettings{
			ForgeDirectory:   deployTestForgeDirectory,
			ProjectDirectory: deployTestProjectDirectory,
			ForgeExecutable:  deployTestForgeExecutable,
			NodeCommand:      "node",
			PythonCommand:    "python3",
			RunTimeout:       30 * time.Minute,
			MachineZone:      deployLoadZone(t, "Europe/Berlin"),
			BaseEnvironment: []string{
				"HOME=/Users/ana", "PATH=/usr/bin:/bin", "ANTHROPIC_API_KEY=" + deployTestSecretValue, "X_API_TOKEN=x-token-value",
			},
		},
		logOutput:    &bytes.Buffer{},
		loginService: &deployFakeLoginService{apiKey: testutil.TestOpenRouterAPIKey},
	}
}

// build makes the deploy service from the fixture on real repositories.
func (fixture *deployServiceFixture) build() types.RestoringDeployService {
	deploymentStore := fixture.deploymentStore
	if deploymentStore == nil {
		deploymentStore = fixture.forgeStore
	}
	runStore := fixture.runStore
	if runStore == nil {
		runStore = fixture.forgeStore
	}
	logger := slog.New(slog.NewJSONHandler(fixture.logOutput, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if fixture.frameworkChangeService == nil {
		fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{}
	}
	if fixture.environmentChecker == nil {
		fixture.environmentChecker = &testutil.FakeProductEnvironmentService{}
	}
	approvalService := deploy.NewApprovalService(deployrepositories.NewApprovalRepository(fixture.forgeStore), deployFakeSecretScanner{}, logger, fixture.clock.currentTime)
	dependencies := types.DeployDependencies{
		PhaseService:              fixture.phaseService,
		IntentService:             fixture.intentService,
		SpecService:               fixture.specService,
		ApprovalService:           approvalService,
		DeploymentRepository:      deployrepositories.NewDeploymentRepository(deploymentStore),
		RunRepository:             deployrepositories.NewRunRepository(runStore),
		Deployer:                  fixture.deployer,
		NodeRunner:                fixture.nodeRunner,
		PythonRunner:              fixture.pythonRunner,
		ProcessRunner:             fixture.processRunner,
		RunLock:                   fixture.runLock,
		ProjectFileStore:          fixture.projectStore,
		SecretScanner:             deployFakeSecretScanner{},
		LoginService:              fixture.loginService,
		SecretEnvFileService:      fixture.secretEnvFileService,
		FrameworkChangeService:    fixture.frameworkChangeService,
		ProductEnvironmentChecker: fixture.environmentChecker,
		Logger:                    logger,
		CurrentTime:               fixture.clock.currentTime,
		RandomSource:              fixture.randomSource,
	}
	return deploy.NewDeployService(dependencies, fixture.settings)
}

// specHash returns the real S05 hash of the fixture's current spec.
func (fixture *deployServiceFixture) specHash(t *testing.T) string {
	t.Helper()

	specHash, err := fixture.specService.SpecHash(fixture.specService.spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return specHash
}

// canaryDeployment is a saved-shape canary deployment of the fixture: daily 09:00 UTC, L2, three canary runs.
func (fixture *deployServiceFixture) canaryDeployment(t *testing.T) *deploymodels.Deployment {
	t.Helper()

	return &deploymodels.Deployment{
		SchemaVersion:      deploymodels.CurrentDeploymentSchemaVersion,
		Target:             deploymodels.DeployTargetLocalCron,
		Scheduler:          "crontab",
		EntryID:            deploy.DeployEntryID(deployTestForgeDirectory),
		Status:             deploymodels.DeploymentStatusCanary,
		SpecHash:           fixture.specHash(t),
		IntentHash:         strings.Repeat("4b", 32),
		Autonomy:           string(intakemodels.AutonomyApproveFirstRuns),
		CanaryRunsRequired: 3,
		Schedule:           "0 9 * * *",
		TimeZone:           "UTC",
		ScheduleMode:       deploymodels.ScheduleModeCalendar,
		InstalledSchedule:  "0 9 * * *",
		Command:            []string{deployTestForgeExecutable, "runs", "start", "--scheduled"},
		DeployedAt:         testutil.FixedTime,
		RequiredSecrets:    []string{"X_API_TOKEN"},
	}
}

// writeDeployment saves the deployment into the forge store through the real repository.
func (fixture *deployServiceFixture) writeDeployment(t *testing.T, deployment *deploymodels.Deployment) {
	t.Helper()

	if err := deployrepositories.NewDeploymentRepository(fixture.forgeMemory).SaveDeployment(deployment); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
}

// savedDeployment reads deploy/deployment.json back, failing the test when it is missing.
func (fixture *deployServiceFixture) savedDeployment(t *testing.T) *deploymodels.Deployment {
	t.Helper()

	deployment, err := deployrepositories.NewDeploymentRepository(fixture.forgeMemory).FindDeployment()
	if err != nil {
		t.Fatalf("expected a saved deployment, got %v", err)
	}
	return deployment
}

// deploymentFileExists says whether deploy/deployment.json exists.
func (fixture *deployServiceFixture) deploymentFileExists(t *testing.T) bool {
	t.Helper()

	exists, err := fixture.forgeMemory.FileExists("deploy/deployment.json")
	if err != nil {
		t.Fatalf("could not check deployment.json: %v", err)
	}
	return exists
}

// indexEntries reads deploy/runs.jsonl back.
func (fixture *deployServiceFixture) indexEntries(t *testing.T) []deploymodels.RunIndexEntry {
	t.Helper()

	entries, err := deployrepositories.NewRunRepository(fixture.forgeMemory).ListRunIndexEntries()
	if err != nil {
		t.Fatalf("could not read the run index: %v", err)
	}
	return entries
}

// runOutput reads runs/<id>/output.log back.
func (fixture *deployServiceFixture) runOutput(t *testing.T, runID string) string {
	t.Helper()

	output, err := deployrepositories.NewRunRepository(fixture.forgeMemory).FindRunOutput(runID)
	if err != nil {
		t.Fatalf("could not read output.log: %v", err)
	}
	return output
}

// approvalFileText returns the raw approvals/<id>.json, or "" when it is missing.
func (fixture *deployServiceFixture) approvalFileText(runID string) string {
	data, err := fixture.forgeMemory.ReadFile("approvals/" + runID + ".json")
	if err != nil {
		return ""
	}
	return string(data)
}

// approvalEntry returns one entry of approvals/<id>.json, failing the test when it is missing.
func (fixture *deployServiceFixture) approvalEntry(t *testing.T, runID string, nodeID string) deploymodels.ApprovalEntry {
	t.Helper()

	approvalFile, err := deployrepositories.NewApprovalRepository(fixture.forgeMemory).FindApprovalFile(runID)
	if err != nil {
		t.Fatalf("could not read the approval file: %v", err)
	}
	for _, entry := range approvalFile.Entries {
		if entry.NodeID == nodeID {
			return entry
		}
	}
	t.Fatalf("expected an approval entry for %s, got %+v", nodeID, approvalFile.Entries)
	return deploymodels.ApprovalEntry{}
}

// phaseStatus returns the status of one phase.
func (fixture *deployServiceFixture) phaseStatus(t *testing.T, phase sharedmodels.ProjectPhase) sharedmodels.PhaseRecord {
	t.Helper()

	state, err := fixture.phaseService.CurrentState()
	if err != nil {
		t.Fatalf("could not load the state: %v", err)
	}
	return state.Phases[phase]
}

// auditKinds lists the kinds of every audit entry, oldest first.
func (fixture *deployServiceFixture) auditKinds(t *testing.T) []string {
	t.Helper()

	entries, err := fixture.phaseService.ListAudit()
	if err != nil {
		t.Fatalf("could not read the audit log: %v", err)
	}
	kinds := []string{}
	for _, entry := range entries {
		kinds = append(kinds, entry.Kind)
	}
	return kinds
}

// startDeployPhase starts phase deploy, as a successful forge deploy leaves it.
func (fixture *deployServiceFixture) startDeployPhase(t *testing.T) {
	t.Helper()

	if err := fixture.phaseService.StartPhase(sharedmodels.PhaseDeploy); err != nil {
		t.Fatalf("could not start phase deploy: %v", err)
	}
}

// deployPassPhasesThroughSimulate runs intake … simulate: start, approve the gate, complete.
func deployPassPhasesThroughSimulate(t *testing.T, phaseService types.PhaseService) {
	t.Helper()

	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseDeploy {
			return
		}
		deployPassOnePhase(t, phaseService, phaseGate)
	}
}

// deployPassOnePhase starts one phase, approves its gate and completes it.
func deployPassOnePhase(t *testing.T, phaseService types.PhaseService, phaseGate sharedmodels.PhaseGate) {
	t.Helper()

	if err := phaseService.StartPhase(phaseGate.Phase); err != nil {
		t.Fatalf("could not start %s: %v", phaseGate.Phase, err)
	}
	gate := sharedmodels.GateRecord{Gate: phaseGate.Gate, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
	if err := phaseService.RecordGate(gate); err != nil {
		t.Fatalf("could not approve %s: %v", phaseGate.Gate, err)
	}
	if err := phaseService.CompletePhase(phaseGate.Phase); err != nil {
		t.Fatalf("could not complete %s: %v", phaseGate.Phase, err)
	}
}

// deployLoadZone loads a zone, failing the test when it is unknown.
func deployLoadZone(t *testing.T, name string) *time.Location {
	t.Helper()

	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("could not load zone %s: %v", name, err)
	}
	return location
}

// deployLockHolder is the lock content of a run that started at startedAt.
func deployLockHolder(runID string, startedAt time.Time) []byte {
	return []byte(`{"run_id":"` + runID + `","started_at":"` + startedAt.UTC().Format(time.RFC3339) + `"}`)
}

// deployLogHasLevel says whether the JSON log holds a line of that level ("WARN", "ERROR").
func deployLogHasLevel(logText string, level string) bool {
	return strings.Contains(logText, `"level":"`+level+`"`)
}

// deployContains says whether the list holds the value.
func deployContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// FrameworkSettledAtSigning is false: this fake has no contract.
func (service *deployFakeLoginService) FrameworkSettledAtSigning() bool { return false }

// ModelNotice is blank: this fake knows no model list.
func (service *deployFakeLoginService) ModelNotice(string) string { return "" }
