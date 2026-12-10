package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"sort"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Values every update service test shares (spec S63 §4.1, §4.8).
const (
	updateTestUpdateID          = "upd-20261128T090000-0a1b2c"
	updateTestLiveVersion       = "v1.2.0"
	updateTestCandidateVersion  = "v2.0.0"
	updateTestChange            = "also post to LinkedIn CHANGETEXTMARKER"
	updateTestChangeMarker      = "CHANGETEXTMARKER"
	updateTestSystemPrompt      = "You are the Forge architect. ARCHITECTPROMPTMARKER"
	updateTestPromptMarker      = "ARCHITECTPROMPTMARKER"
	updateTestSessionID         = "sess-architect-1"
	updateTestReportPath        = "reports/verify-2026-11-28T09-00.json"
	updateTestCurrentPath       = "updates/current/update.json"
	updateTestHistoryPath       = "updates/history/" + updateTestUpdateID + ".json"
	updateTestCurrentPrefix     = "updates/current/"
	updateTestLiveSpecFile      = "x_posting_valid.yaml"
	updateTestCandidateSpecFile = "x_posting_v2_linkedin.yaml"
	updateTestSpecID            = "x-scheduled-posts"
	updateTestCanaryRuns        = 3
	updateTestMissingFile       = "<missing>"
)

// updateTestRandomBytes are the three random bytes of the spec example id (0a1b2c).
var updateTestRandomBytes = []byte{0x0a, 0x1b, 0x2c}

// updateRepeatingRandomSource returns 0a 1b 2c forever, so every update in one test gets the same id.
type updateRepeatingRandomSource struct {
	position int
}

func (source *updateRepeatingRandomSource) Read(buffer []byte) (int, error) {
	for index := range buffer {
		buffer[index] = updateTestRandomBytes[source.position%len(updateTestRandomBytes)]
		source.position++
	}
	return len(buffer), nil
}

// updateEmptyRandomSource has no bytes at all (finder E16).
type updateEmptyRandomSource struct{}

func (updateEmptyRandomSource) Read(buffer []byte) (int, error) {
	return 0, errors.New("update fake: the random source is empty")
}

// updateSteppingClock answers a later time on every call, so a test can tell one clock read from two.
type updateSteppingClock struct {
	next time.Time
	step time.Duration
}

// Now returns the next time and moves on by one step.
func (clock *updateSteppingClock) Now() time.Time {
	current := clock.next
	clock.next = clock.next.Add(clock.step)
	return current
}

// updateTrackingFileStore wraps a memory store, remembers every written path and can fail chosen paths.
type updateTrackingFileStore struct {
	inner          *storage.MemoryFileStore
	writtenPaths   map[string]bool
	deletedPaths   map[string]bool
	failWrite      map[string]error // every write of the path fails
	failWriteOnce  map[string]error // only the first write of the path fails
	failWriteOnNth map[string]int   // only write number n (1-based) of the path fails, with testutil.ErrDiskFull
	writeCounts    map[string]int
	failRead       map[string]error
	failListPrefix map[string]error
}

func newUpdateTrackingFileStore() *updateTrackingFileStore {
	return &updateTrackingFileStore{
		inner:          storage.NewMemoryFileStore(),
		writtenPaths:   map[string]bool{},
		deletedPaths:   map[string]bool{},
		failWrite:      map[string]error{},
		failWriteOnce:  map[string]error{},
		failWriteOnNth: map[string]int{},
		writeCounts:    map[string]int{},
		failRead:       map[string]error{},
		failListPrefix: map[string]error{},
	}
}

// resetTracking forgets every write so far (called after seeding).
func (store *updateTrackingFileStore) resetTracking() {
	store.writtenPaths = map[string]bool{}
	store.deletedPaths = map[string]bool{}
}

func (store *updateTrackingFileStore) RootDirectory() string { return store.inner.RootDirectory() }

func (store *updateTrackingFileStore) ReadFile(relativePath string) ([]byte, error) {
	if err, found := store.failRead[path.Clean(relativePath)]; found {
		return nil, err
	}
	return store.inner.ReadFile(relativePath)
}

func (store *updateTrackingFileStore) WriteFile(relativePath string, data []byte) error {
	cleanPath := path.Clean(relativePath)
	if err, found := store.failWrite[cleanPath]; found {
		return err
	}
	if err, found := store.failWriteOnce[cleanPath]; found {
		delete(store.failWriteOnce, cleanPath)
		return err
	}
	store.writeCounts[cleanPath]++
	if failingNumber, found := store.failWriteOnNth[cleanPath]; found && failingNumber == store.writeCounts[cleanPath] {
		return testutil.ErrDiskFull
	}
	store.writtenPaths[cleanPath] = true
	return store.inner.WriteFile(relativePath, data)
}

func (store *updateTrackingFileStore) FileExists(relativePath string) (bool, error) {
	return store.inner.FileExists(relativePath)
}

func (store *updateTrackingFileStore) AppendFile(relativePath string, data []byte) error {
	store.writtenPaths[path.Clean(relativePath)] = true
	return store.inner.AppendFile(relativePath, data)
}

func (store *updateTrackingFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	if err, found := store.failListPrefix[path.Clean(relativeDirectory)]; found {
		return nil, err
	}
	return store.inner.ListFiles(relativeDirectory)
}

func (store *updateTrackingFileStore) DeleteFile(relativePath string) error {
	store.deletedPaths[path.Clean(relativePath)] = true
	return store.inner.DeleteFile(relativePath)
}

// sortedWrittenPaths lists every path written since the last reset.
func (store *updateTrackingFileStore) sortedWrittenPaths() []string {
	paths := []string{}
	for writtenPath := range store.writtenPaths {
		paths = append(paths, writtenPath)
	}
	sort.Strings(paths)
	return paths
}

// updatePrefixFileStore shows one folder of another store as its own root (a workspace's Forge or project folder).
type updatePrefixFileStore struct {
	inner  storage.FileStore
	prefix string
}

func (store updatePrefixFileStore) full(relativePath string) string {
	return path.Join(store.prefix, relativePath)
}

func (store updatePrefixFileStore) RootDirectory() string {
	return path.Join(store.inner.RootDirectory(), store.prefix)
}

func (store updatePrefixFileStore) ReadFile(relativePath string) ([]byte, error) {
	return store.inner.ReadFile(store.full(relativePath))
}

func (store updatePrefixFileStore) WriteFile(relativePath string, data []byte) error {
	return store.inner.WriteFile(store.full(relativePath), data)
}

func (store updatePrefixFileStore) FileExists(relativePath string) (bool, error) {
	return store.inner.FileExists(store.full(relativePath))
}

func (store updatePrefixFileStore) AppendFile(relativePath string, data []byte) error {
	return store.inner.AppendFile(store.full(relativePath), data)
}

func (store updatePrefixFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	fullPaths, err := store.inner.ListFiles(store.full(relativeDirectory))
	if err != nil {
		return nil, err
	}
	paths := []string{}
	for _, fullPath := range fullPaths {
		paths = append(paths, strings.TrimPrefix(fullPath, store.prefix+"/"))
	}
	return paths, nil
}

func (store updatePrefixFileStore) DeleteFile(relativePath string) error {
	return store.inner.DeleteFile(store.full(relativePath))
}

// updateFakePhaseService records phase calls and audit entries; each call can fail.
type updateFakePhaseService struct {
	name            string
	callOrder       *[]string
	startedPhases   []models.ProjectPhase
	gates           []models.GateRecord
	completedPhases []models.ProjectPhase
	auditEntries    []models.AuditEntry
	startError      error
	recordGateError error
	completeError   error
}

func (phase *updateFakePhaseService) record(call string) {
	if phase.callOrder != nil {
		*phase.callOrder = append(*phase.callOrder, call)
	}
}

func (phase *updateFakePhaseService) CurrentState() (*models.ProjectState, error) {
	return &models.ProjectState{}, nil
}

func (phase *updateFakePhaseService) StartPhase(projectPhase models.ProjectPhase) error {
	phase.record(phase.name + " StartPhase " + string(projectPhase))
	phase.startedPhases = append(phase.startedPhases, projectPhase)
	return phase.startError
}

func (phase *updateFakePhaseService) RecordGate(gate models.GateRecord) error {
	phase.record(phase.name + " RecordGate " + string(gate.Gate))
	if phase.recordGateError != nil {
		return phase.recordGateError
	}
	phase.gates = append(phase.gates, gate)
	return nil
}

func (phase *updateFakePhaseService) CompletePhase(projectPhase models.ProjectPhase) error {
	phase.record(phase.name + " CompletePhase " + string(projectPhase))
	if phase.completeError != nil {
		return phase.completeError
	}
	phase.completedPhases = append(phase.completedPhases, projectPhase)
	return nil
}

func (phase *updateFakePhaseService) BlockPhase(projectPhase models.ProjectPhase, reason string) error {
	phase.record(phase.name + " BlockPhase " + string(projectPhase))
	return nil
}

func (phase *updateFakePhaseService) AddBuildCost(costUSD float64) error {
	return nil
}

func (phase *updateFakePhaseService) AppendAudit(entry models.AuditEntry) error {
	phase.record(phase.name + " AppendAudit " + entry.Kind)
	phase.auditEntries = append(phase.auditEntries, entry)
	return nil
}

func (phase *updateFakePhaseService) ListAudit() ([]models.AuditEntry, error) {
	return phase.auditEntries, nil
}

// auditKinds lists the kinds of every appended audit entry.
func (phase *updateFakePhaseService) auditKinds() []string {
	kinds := []string{}
	for _, entry := range phase.auditEntries {
		kinds = append(kinds, entry.Kind)
	}
	return kinds
}

// updateFakeProfileService returns the architect profile and its system prompt.
type updateFakeProfileService struct {
	profile    models.AgentProfile
	askedNames []string
}

func newUpdateFakeProfileService() *updateFakeProfileService {
	profile := testutil.TestAgentProfile(models.ProfileArchitect, models.ProfileModePlan, []string{"Read", "Grep"}, []string{".forge/**"}, []string{})
	return &updateFakeProfileService{profile: profile}
}

func (service *updateFakeProfileService) GetProfile(name string) (*models.AgentProfile, error) {
	service.askedNames = append(service.askedNames, name)
	profile := service.profile
	return &profile, nil
}

func (service *updateFakeProfileService) ListProfiles() ([]models.AgentProfile, error) {
	return []models.AgentProfile{service.profile}, nil
}

func (service *updateFakeProfileService) GetSystemPrompt(profile models.AgentProfile) (string, error) {
	return updateTestSystemPrompt, nil
}

func (service *updateFakeProfileService) GetToolCatalog() (*models.ToolCatalog, error) {
	catalog := testutil.TestToolCatalog()
	return &catalog, nil
}

// updateCoreReply scripts one architect run.
type updateCoreReply struct {
	structuredOutput string // used as is; "" means no structured output
	stopReason       string // "" means completed
	sessionID        string // "" means updateTestSessionID; use updateNoSessionID for a run without one
	costUSD          float64
	err              error
	cancel           context.CancelFunc // when set, cancel and return the context's error
}

// updateNoSessionID scripts a run that returns no session id (finder E26).
const updateNoSessionID = "-"

// updateFakeCoreAdapter answers architect runs from a queue; the last reply repeats.
type updateFakeCoreAdapter struct {
	replies  []updateCoreReply
	requests []adapters.AgentRunRequest
}

func (core *updateFakeCoreAdapter) Run(ctx context.Context, request adapters.AgentRunRequest, sink adapters.EventSink) (adapters.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	reply := core.replies[len(core.replies)-1]
	if len(core.requests) <= len(core.replies) {
		reply = core.replies[len(core.requests)-1]
	}
	if reply.cancel != nil {
		reply.cancel()
		return adapters.AgentRunResult{}, ctx.Err()
	}
	if reply.err != nil {
		return adapters.AgentRunResult{}, reply.err
	}
	return updateRunResult(reply), nil
}

// updateRunResult turns a scripted reply into the result of one run.
func updateRunResult(reply updateCoreReply) adapters.AgentRunResult {
	sessionID := reply.sessionID
	if sessionID == "" {
		sessionID = updateTestSessionID
	}
	if sessionID == updateNoSessionID {
		sessionID = ""
	}
	stopReason := reply.stopReason
	if stopReason == "" {
		stopReason = adapters.StopReasonCompleted
	}
	result := adapters.AgentRunResult{
		SessionID:  sessionID,
		StopReason: stopReason,
		NumTurns:   2,
		Usage:      adapters.Usage{Model: "claude-opus-5-5", CostUSD: reply.costUSD},
	}
	if reply.structuredOutput != "" {
		result.StructuredOutputJSON = json.RawMessage(reply.structuredOutput)
	}
	return result
}

func (core *updateFakeCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("update fake core: Fork must not be called")
}

// updateFakeBuildService records each build and can change the workspace's forge.lock first.
type updateFakeBuildService struct {
	name           string
	callOrder      *[]string
	calls          int
	err            error
	forgeStore     storage.FileStore // the workspace Forge folder, set by the factory
	projectStore   storage.FileStore // the workspace project folder, set by the factory
	lockToWrite    *models.ForgeLock
	deleteLock     bool
	generatedFiles map[string]string // project-relative files the build writes, like S46's prompts and tests
	specsAtBuild   []string
	contextsAtCall []error
}

func (build *updateFakeBuildService) Build(ctx context.Context) (models.BuildResult, error) {
	build.calls++
	*build.callOrder = append(*build.callOrder, build.name+" Build")
	build.contextsAtCall = append(build.contextsAtCall, ctx.Err())
	specBytes, _ := build.forgeStore.ReadFile(models.DefaultSpecPath)
	build.specsAtBuild = append(build.specsAtBuild, string(specBytes))
	if build.err != nil {
		return models.BuildResult{}, build.err
	}
	if build.lockToWrite != nil {
		if err := sharedrepositories.NewLockRepository(build.projectStore).SaveLock(build.lockToWrite); err != nil {
			return models.BuildResult{}, err
		}
	}
	if build.deleteLock {
		if err := build.projectStore.DeleteFile("forge.lock"); err != nil {
			return models.BuildResult{}, err
		}
	}
	for filePath, content := range build.generatedFiles {
		if err := build.projectStore.WriteFile(filePath, []byte(content)); err != nil {
			return models.BuildResult{}, err
		}
	}
	return models.BuildResult{Workflow: updateTestSpecID, Status: "passed"}, nil
}

// updateFakeVerifyService records each request, writes the report into the workspace and answers L1 per node.
type updateFakeVerifyService struct {
	name        string
	callOrder   *[]string
	forgeStore  storage.FileStore // the workspace Forge folder, set by the factory
	requests    []requests.VerifyRequest
	err         error
	l1Statuses  map[string]models.CheckStatus // node id → status; nodes not listed pass
	omitL1Nodes map[string]bool               // nodes with no L1 result at all (finder E34)
	verdict     string
}

func (fakeVerify *updateFakeVerifyService) Verify(ctx context.Context, request requests.VerifyRequest) (*models.VerifyReport, error) {
	return nil, errors.New("update fake fakeVerify: Verify must not be called")
}

func (fakeVerify *updateFakeVerifyService) RunVerification(ctx context.Context, request requests.VerifyRequest) (verify.VerifyOutcome, error) {
	fakeVerify.requests = append(fakeVerify.requests, request)
	*fakeVerify.callOrder = append(*fakeVerify.callOrder, fakeVerify.name+" RunVerification")
	if fakeVerify.err != nil {
		return verify.VerifyOutcome{}, fakeVerify.err
	}
	report := fakeVerify.report(request.ScopedNodeIDs)
	data, err := json.Marshal(report)
	if err != nil {
		return verify.VerifyOutcome{}, err
	}
	if err := fakeVerify.forgeStore.WriteFile(updateTestReportPath, data); err != nil {
		return verify.VerifyOutcome{}, err
	}
	return verify.VerifyOutcome{Report: report, ReportPath: updateTestReportPath, GateRecorded: true}, nil
}

// report builds a verify report with one L1 result per scoped node (and per scripted node).
func (fakeVerify *updateFakeVerifyService) report(scopedNodeIDs []string) *models.VerifyReport {
	nodeIDs := append([]string{}, scopedNodeIDs...)
	for nodeID := range fakeVerify.l1Statuses {
		nodeIDs = append(nodeIDs, nodeID)
	}
	nodes := []models.NodeResult{}
	seen := map[string]bool{}
	for _, nodeID := range nodeIDs {
		if seen[nodeID] || fakeVerify.omitL1Nodes[nodeID] {
			continue
		}
		seen[nodeID] = true
		status, found := fakeVerify.l1Statuses[nodeID]
		if !found {
			status = models.CheckStatusPass
		}
		nodes = append(nodes, models.NodeResult{ID: nodeID, Status: status})
	}
	verdict := fakeVerify.verdict
	if verdict == "" {
		verdict = models.VerdictPass
	}
	return &models.VerifyReport{
		SchemaVersion: 1,
		Workflow:      updateTestSpecID,
		Verdict:       verdict,
		Layers:        map[string]models.LayerResult{models.LayerL1: {Status: models.CheckStatusPass, Nodes: nodes}},
		CreatedAt:     testutil.FixedTime,
	}
}

// updateFakeSpecRepository fails SaveSpec and otherwise uses the real repository.
type updateFakeSpecRepository struct {
	designrepositories.SpecRepository
	saveError error
}

func (repository updateFakeSpecRepository) SaveSpec(specPath string, spec *models.WorkflowSpec) error {
	return repository.saveError
}

// updateFactoryOpen is one recorded OpenWorkspace call.
type updateFactoryOpen struct {
	workspace  models.UpdateWorkspace
	firstTime  time.Time
	secondTime time.Time
	services   CandidateServices
}

// updateFakeCandidateFactory builds candidate services over the workspace folders of the Forge store.
type updateFakeCandidateFactory struct {
	forgeStore     storage.FileStore
	callOrder      *[]string
	phaseServices  map[string]*updateFakePhaseService
	buildServices  map[string]*updateFakeBuildService
	verifyServices map[string]*updateFakeVerifyService
	failOpen       map[string]error // "<name>/<n>" (n = 1 for the first open of that name)
	specSaveError  error            // makes the candidate SpecRepository.SaveSpec fail
	opens          []updateFactoryOpen
}

func newUpdateFakeCandidateFactory(forgeStore storage.FileStore, callOrder *[]string) *updateFakeCandidateFactory {
	factory := &updateFakeCandidateFactory{
		forgeStore:     forgeStore,
		callOrder:      callOrder,
		phaseServices:  map[string]*updateFakePhaseService{},
		buildServices:  map[string]*updateFakeBuildService{},
		verifyServices: map[string]*updateFakeVerifyService{},
		failOpen:       map[string]error{},
	}
	for _, name := range []string{"baseline", "candidate"} {
		factory.phaseServices[name] = &updateFakePhaseService{name: name, callOrder: callOrder}
		factory.buildServices[name] = &updateFakeBuildService{name: name, callOrder: callOrder}
		factory.verifyServices[name] = &updateFakeVerifyService{name: name, callOrder: callOrder, l1Statuses: map[string]models.CheckStatus{}, omitL1Nodes: map[string]bool{}}
	}
	return factory
}

// opensOf counts the earlier opens of a workspace name.
func (factory *updateFakeCandidateFactory) opensOf(name string) int {
	count := 0
	for _, open := range factory.opens {
		if open.workspace.Name == name {
			count++
		}
	}
	return count
}

func (factory *updateFakeCandidateFactory) OpenWorkspace(workspace models.UpdateWorkspace, currentTime func() time.Time) (CandidateServices, error) {
	open := updateFactoryOpen{workspace: workspace, firstTime: currentTime(), secondTime: currentTime()}
	openNumber := factory.opensOf(workspace.Name) + 1
	*factory.callOrder = append(*factory.callOrder, fmt.Sprintf("OpenWorkspace %s/%d", workspace.Name, openNumber))
	if err, found := factory.failOpen[fmt.Sprintf("%s/%d", workspace.Name, openNumber)]; found {
		factory.opens = append(factory.opens, open)
		return CandidateServices{}, err
	}
	forgeStore := updatePrefixFileStore{inner: factory.forgeStore, prefix: workspace.ForgeDirectory}
	projectStore := updatePrefixFileStore{inner: factory.forgeStore, prefix: workspace.ProjectDirectory}
	var specRepository = designrepositories.NewSpecRepository(forgeStore)
	if factory.specSaveError != nil && workspace.Name == "candidate" {
		specRepository = updateFakeSpecRepository{SpecRepository: specRepository, saveError: factory.specSaveError}
	}
	build := factory.buildServices[workspace.Name]
	build.forgeStore = forgeStore
	build.projectStore = projectStore
	workspaceVerify := factory.verifyServices[workspace.Name]
	workspaceVerify.forgeStore = forgeStore
	open.services = CandidateServices{
		PhaseService:         factory.phaseServices[workspace.Name],
		SpecService:          design.NewSpecService(specRepository, testutil.DiscardLogger()),
		SpecRepository:       specRepository,
		BuildService:         build,
		VerifyService:        workspaceVerify,
		SimulationService:    &shadowFakeSimulationService{side: workspace.Name},
		SimulationRepository: &shadowFakeSimulationRepository{},
		LockRepository:       sharedrepositories.NewLockRepository(projectStore),
	}
	factory.opens = append(factory.opens, open)
	return open.services, nil
}

// updateFakeShadowRunService records the request and answers a scripted comparison.
type updateFakeShadowRunService struct {
	callOrder       *[]string
	requests        []simulate.ShadowRunRequest
	comparison      models.ShadowComparison
	err             error
	cancel          context.CancelFunc // when set, cancel the update's context during the run
	returnCancelled bool               // with cancel: return the context's error instead of a result
}

func (shadow *updateFakeShadowRunService) RunShadow(ctx context.Context, request simulate.ShadowRunRequest) (models.ShadowComparison, error) {
	*shadow.callOrder = append(*shadow.callOrder, "RunShadow")
	shadow.requests = append(shadow.requests, request)
	if shadow.cancel != nil {
		shadow.cancel()
		if shadow.returnCancelled {
			return models.ShadowComparison{}, ctx.Err()
		}
	}
	return shadow.comparison, shadow.err
}

// updatePassingComparison is a passed shadow with the given number of expected differences.
func updatePassingComparison(expectedDifferences int) models.ShadowComparison {
	differences := []models.ShadowDifference{}
	for index := 0; index < expectedDifferences; index++ {
		differences = append(differences, models.ShadowDifference{At: testutil.FixedTime, NodeID: "publish_linkedin", Connector: "linkedin", Operation: "create_post", CandidateCount: 1, Expected: true})
	}
	return models.ShadowComparison{
		BaselineRunID:       "run-20261128T090000-111111",
		CandidateRunID:      "run-20261128T090000-222222",
		BaselineStatus:      "pass",
		CandidateStatus:     "pass",
		ExpectedDifferences: expectedDifferences,
		Differences:         differences,
		Passed:              true,
	}
}

// updateFakeSpecDiffService delegates to the real S52 service, records its inputs and can override the plan.
type updateFakeSpecDiffService struct {
	real             design.SpecDiffService
	impactDiffs      []models.SpecDiff
	planDiffs        []models.SpecDiff
	overrideBump     string
	overrideReaccept string
	clearL1          bool
	overridePlan     *models.ReverifyPlan
}

func newUpdateFakeSpecDiffService() *updateFakeSpecDiffService {
	return &updateFakeSpecDiffService{real: design.NewSpecDiffService()}
}

func (service *updateFakeSpecDiffService) Diff(oldSpec, newSpec *models.WorkflowSpec) models.SpecDiff {
	return service.real.Diff(oldSpec, newSpec)
}

func (service *updateFakeSpecDiffService) Impact(diff models.SpecDiff, spec *models.WorkflowSpec) models.ImpactAnalysis {
	service.impactDiffs = append(service.impactDiffs, diff)
	return service.real.Impact(diff, spec)
}

func (service *updateFakeSpecDiffService) PlanReverify(diff models.SpecDiff, impact models.ImpactAnalysis) models.ReverifyPlan {
	service.planDiffs = append(service.planDiffs, diff)
	if service.overridePlan != nil {
		return *service.overridePlan
	}
	plan := service.real.PlanReverify(diff, impact)
	if service.overrideBump != "" {
		plan.Bump = service.overrideBump
	}
	if service.overrideReaccept != "" {
		plan.Reaccept = service.overrideReaccept
	}
	if service.clearL1 {
		for index := range plan.Layers {
			if plan.Layers[index].Layer == models.LayerL1 {
				plan.Layers[index].NodeIDs = []string{}
				plan.Layers[index].Scope = models.LayerScopeSkip
			}
		}
	}
	return plan
}

func (service *updateFakeSpecDiffService) NextVersion(currentVersion string, bump string) (string, error) {
	return service.real.NextVersion(currentVersion, bump)
}

// updateFakeDeployService records Undeploy and Deploy, the live spec at each call and the context state.
// A successful Deploy saves a canary deployment of the live spec.yaml, like S51.
type updateFakeDeployService struct {
	callOrder            *[]string
	forgeStore           storage.FileStore
	deploymentRepository deployrepositories.DeploymentRepository
	specService          design.SpecService
	undeployErrors       []error // per call, 1-based by index; nil = success
	deployErrors         []error
	undeployCalls        int
	deployCalls          int
	deployTargets        []string
	liveSpecAtDeploy     []string
	liveSpecAtUndeploy   []string
	contextErrorsAtCall  []error
	cancelOnUndeploy     context.CancelFunc
}

// scriptedError returns the error of call number callNumber (1-based), or nil.
func updateScriptedError(errorsByCall []error, callNumber int) error {
	if callNumber > len(errorsByCall) {
		return nil
	}
	return errorsByCall[callNumber-1]
}

func (fakeDeploy *updateFakeDeployService) liveSpec() string {
	data, err := fakeDeploy.forgeStore.ReadFile(models.DefaultSpecPath)
	if err != nil {
		return updateTestMissingFile
	}
	return string(data)
}

func (fakeDeploy *updateFakeDeployService) Undeploy(ctx context.Context) (*models.Deployment, error) {
	fakeDeploy.undeployCalls++
	*fakeDeploy.callOrder = append(*fakeDeploy.callOrder, "Undeploy")
	fakeDeploy.liveSpecAtUndeploy = append(fakeDeploy.liveSpecAtUndeploy, fakeDeploy.liveSpec())
	if fakeDeploy.cancelOnUndeploy != nil {
		fakeDeploy.cancelOnUndeploy()
	}
	fakeDeploy.contextErrorsAtCall = append(fakeDeploy.contextErrorsAtCall, ctx.Err())
	if err := updateScriptedError(fakeDeploy.undeployErrors, fakeDeploy.undeployCalls); err != nil {
		return nil, err
	}
	deployment, err := fakeDeploy.deploymentRepository.FindDeployment()
	if err != nil {
		return nil, err
	}
	deployment.Status = models.DeploymentStatusUndeployed
	return deployment, fakeDeploy.deploymentRepository.SaveDeployment(deployment)
}

func (fakeDeploy *updateFakeDeployService) Deploy(ctx context.Context, target string) (*models.Deployment, error) {
	fakeDeploy.deployCalls++
	*fakeDeploy.callOrder = append(*fakeDeploy.callOrder, "Deploy "+target)
	fakeDeploy.deployTargets = append(fakeDeploy.deployTargets, target)
	fakeDeploy.liveSpecAtDeploy = append(fakeDeploy.liveSpecAtDeploy, fakeDeploy.liveSpec())
	fakeDeploy.contextErrorsAtCall = append(fakeDeploy.contextErrorsAtCall, ctx.Err())
	if err := updateScriptedError(fakeDeploy.deployErrors, fakeDeploy.deployCalls); err != nil {
		return nil, err
	}
	spec, err := fakeDeploy.specService.GetSpec(models.DefaultSpecPath)
	if err != nil {
		return nil, err
	}
	specHash, err := fakeDeploy.specService.SpecHash(spec)
	if err != nil {
		return nil, err
	}
	deployment := updateTestDeployment(models.DeploymentStatusCanary, specHash)
	deployment.GoodCanaryRuns = 0
	return deployment, fakeDeploy.deploymentRepository.SaveDeployment(deployment)
}

func (fakeDeploy *updateFakeDeployService) StartRun(ctx context.Context, scheduled bool) (models.RunOutcome, error) {
	return models.RunOutcome{}, errors.New("update fake fakeDeploy: StartRun must not be called")
}

func (fakeDeploy *updateFakeDeployService) DecideRun(ctx context.Context, decision models.ApprovalDecision) (models.RunOutcome, error) {
	return models.RunOutcome{}, errors.New("update fake fakeDeploy: DecideRun must not be called")
}

// updateTestDeployment is a deployment of the local cron target with the given status and spec hash.
func updateTestDeployment(status string, specHash string) *models.Deployment {
	return &models.Deployment{
		SchemaVersion:      models.CurrentDeploymentSchemaVersion,
		Target:             models.DeployTargetLocalCron,
		Scheduler:          "fake",
		EntryID:            "forge-1a2b3c4d5e6f",
		Status:             status,
		SpecHash:           specHash,
		IntentHash:         strings.Repeat("4b", 32),
		Autonomy:           "L2",
		CanaryRunsRequired: updateTestCanaryRuns,
		GoodCanaryRuns:     updateTestCanaryRuns,
		Schedule:           "0 9,13,18 * * 1-5",
		TimeZone:           "Europe/London",
		ScheduleMode:       models.ScheduleModeCalendar,
		InstalledSchedule:  "0 9,13,18 * * 1-5",
		Command:            []string{"forge", "runs", "start", "--scheduled"},
		DeployedAt:         testutil.FixedTime.Add(-72 * time.Hour),
		RequiredSecrets:    []string{"X_API_TOKEN"},
	}
}

// updateFakeVersionService records RecordVersion, Promote and Rollback.
type updateFakeVersionService struct {
	callOrder        *[]string
	forgeStore       storage.FileStore
	recordRequests   []deploy.RecordVersionRequest
	liveSpecAtRecord []string
	recordError      error
	promoteRequests  []deploy.PromoteRequest
	promoteDecision  models.PromotionDecision
	promoteError     error
	rollbackRequests []deploy.RollbackRequest
}

func (service *updateFakeVersionService) RecordVersion(request deploy.RecordVersionRequest) (*models.WorkflowVersionMeta, error) {
	*service.callOrder = append(*service.callOrder, "RecordVersion")
	service.recordRequests = append(service.recordRequests, request)
	data, err := service.forgeStore.ReadFile(models.DefaultSpecPath)
	if err != nil {
		data = []byte(updateTestMissingFile)
	}
	service.liveSpecAtRecord = append(service.liveSpecAtRecord, string(data))
	if service.recordError != nil {
		return nil, service.recordError
	}
	return &models.WorkflowVersionMeta{SchemaVersion: 1, Version: updateTestCandidateVersion, Bump: request.Bump, Trigger: request.Trigger}, nil
}

func (service *updateFakeVersionService) Promote(request deploy.PromoteRequest) (models.PromotionDecision, error) {
	*service.callOrder = append(*service.callOrder, "Promote")
	service.promoteRequests = append(service.promoteRequests, request)
	return service.promoteDecision, service.promoteError
}

func (service *updateFakeVersionService) CanPromote(candidate models.PromotionCandidate, live *models.VerifyReport) models.PromotionDecision {
	return models.PromotionDecision{}
}

func (service *updateFakeVersionService) History() (models.VersionHistory, error) {
	return models.VersionHistory{}, nil
}

func (service *updateFakeVersionService) Rollback(request deploy.RollbackRequest) (models.LiveVersionChange, error) {
	*service.callOrder = append(*service.callOrder, "Rollback")
	service.rollbackRequests = append(service.rollbackRequests, request)
	return models.LiveVersionChange{}, nil
}

// updateRecordingVersionRepository records every ReadVersionFile and otherwise uses the real repository.
type updateRecordingVersionRepository struct {
	deployrepositories.VersionRepository
	callOrder     *[]string
	readFileError map[string]error
}

func (repository updateRecordingVersionRepository) ReadVersionFile(version string, relativePath string) ([]byte, error) {
	*repository.callOrder = append(*repository.callOrder, "ReadVersionFile "+relativePath)
	if err, found := repository.readFileError[relativePath]; found {
		return nil, err
	}
	return repository.VersionRepository.ReadVersionFile(version, relativePath)
}

// updateFakeMonitorService answers a scripted report and error.
type updateFakeMonitorService struct {
	callOrder *[]string
	report    models.MonitorReport
	err       error
	calls     int
}

func (service *updateFakeMonitorService) CheckMonitors(ctx context.Context) (models.MonitorReport, error) {
	service.calls++
	*service.callOrder = append(*service.callOrder, "CheckMonitors")
	return service.report, service.err
}

// updateFakeRegressionRepository fails the listing and otherwise uses the real repository (finder E33).
type updateFakeRegressionRepository struct {
	monitorrepositories.RegressionFixtureRepository
	listError error
}

func (repository updateFakeRegressionRepository) ListRegressionFixtureRunIDs() ([]string, error) {
	return nil, repository.listError
}

// updateFakePrompter answers every question with scripted values or an error.
type updateFakePrompter struct {
	answerValues []string
	err          error
	questions    []models.Question
	cancel       context.CancelFunc // when set, cancel the update's context while the question waits
}

func (prompter *updateFakePrompter) Ask(question models.Question) (models.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if prompter.cancel != nil {
		prompter.cancel()
	}
	if prompter.err != nil {
		return models.Answer{}, prompter.err
	}
	return models.Answer{QuestionID: question.ID, Values: prompter.answerValues}, nil
}

// updateTestKit is a live Forge folder and project with a live deployment of v1.2.0 and every update dependency.
type updateTestKit struct {
	forgeStore      *updateTrackingFileStore
	projectStore    *updateTrackingFileStore
	callOrder       []string
	livePhase       *updateFakePhaseService
	profileService  *updateFakeProfileService
	core            *updateFakeCoreAdapter
	factory         *updateFakeCandidateFactory
	shadow          *updateFakeShadowRunService
	specDiffService *updateFakeSpecDiffService
	deployService   *updateFakeDeployService
	versionService  *updateFakeVersionService
	monitorService  *updateFakeMonitorService
	liveProbe       *liveProbeFakeService // S77: always passed unless a test changes it
	prompter        *updateFakePrompter
	eventSink       *testutil.RecordingEventSink
	logBuffer       *bytes.Buffer
	liveSpecService design.SpecService
	liveSpecText    string
	liveSpecHash    string
	ctx             context.Context
	cancel          context.CancelFunc
	dependencies    UpdateDependencies
}

// newUpdateTestKit seeds the live folders and wires every fake; tests change fakes before kit.service(t).
func newUpdateTestKit(t *testing.T) *updateTestKit {
	t.Helper()

	kit := &updateTestKit{forgeStore: newUpdateTrackingFileStore(), projectStore: newUpdateTrackingFileStore(), logBuffer: &bytes.Buffer{}}
	kit.ctx, kit.cancel = context.WithCancel(context.Background())
	t.Cleanup(kit.cancel)
	kit.liveSpecService = design.NewSpecService(designrepositories.NewSpecRepository(kit.forgeStore), testutil.DiscardLogger())
	kit.seedLiveFolders(t)
	kit.wireFakes()
	kit.forgeStore.resetTracking()
	kit.projectStore.resetTracking()
	return kit
}

// seedLiveFolders writes the live Forge folder, project, deployment and version store.
func (kit *updateTestKit) seedLiveFolders(t *testing.T) {
	t.Helper()

	kit.liveSpecText = string(testutil.SpecTestdata(t, updateTestLiveSpecFile))
	forgeFiles := map[string]string{
		models.DefaultSpecPath:    kit.liveSpecText,
		"state.json":              `{"schema_version":2}`,
		"intent.yaml":             "intent: live",
		"profiles/architect.yaml": "name: architect",
	}
	for filePath, content := range forgeFiles {
		updateTestWrite(t, kit.forgeStore, filePath, content)
	}
	projectFiles := map[string]string{
		"src/main.ts":                "live main",
		"src/nodes/draft/index.ts":   "live draft",
		"src/nodes/publish/index.ts": "live publish",
		"prompts/draft.md":           "live draft prompt",
	}
	for filePath, content := range projectFiles {
		updateTestWrite(t, kit.projectStore, filePath, content)
	}
	if err := sharedrepositories.NewLockRepository(kit.projectStore).SaveLock(updateTestLiveLock()); err != nil {
		t.Fatalf("could not save forge.lock: %v", err)
	}
	kit.liveSpecHash = updateTestSpecHashOfText(t, kit.liveSpecText)
	if err := deployrepositories.NewDeploymentRepository(kit.forgeStore).SaveDeployment(updateTestDeployment(models.DeploymentStatusLive, kit.liveSpecHash)); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
	updateTestSeedVersion(t, kit, updateTestLiveVersion, kit.liveSpecText, kit.liveSpecHash)
	updateTestSetLivePointer(t, kit, updateTestLiveVersion)
}

// wireFakes builds every fake and the UpdateDependencies that use them.
func (kit *updateTestKit) wireFakes() {
	kit.livePhase = &updateFakePhaseService{name: "live", callOrder: &kit.callOrder}
	kit.profileService = newUpdateFakeProfileService()
	kit.core = &updateFakeCoreAdapter{replies: []updateCoreReply{{structuredOutput: "", costUSD: 0.3}}}
	kit.factory = newUpdateFakeCandidateFactory(kit.forgeStore, &kit.callOrder)
	kit.shadow = &updateFakeShadowRunService{callOrder: &kit.callOrder, comparison: updatePassingComparison(1)}
	kit.specDiffService = newUpdateFakeSpecDiffService()
	deploymentRepository := deployrepositories.NewDeploymentRepository(kit.forgeStore)
	kit.deployService = &updateFakeDeployService{callOrder: &kit.callOrder, forgeStore: kit.forgeStore, deploymentRepository: deploymentRepository, specService: kit.liveSpecService}
	kit.versionService = &updateFakeVersionService{callOrder: &kit.callOrder, forgeStore: kit.forgeStore, promoteDecision: models.PromotionDecision{Allowed: true}}
	kit.monitorService = &updateFakeMonitorService{callOrder: &kit.callOrder, report: updateTestMonitorReport(models.MonitorStatusOK)}
	kit.liveProbe = &liveProbeFakeService{callOrder: &kit.callOrder, record: liveProbeTestPassedRecord()}
	kit.prompter = &updateFakePrompter{answerValues: []string{models.ConfirmAnswerYes}}
	kit.eventSink = &testutil.RecordingEventSink{}
	logger := slog.New(slog.NewTextHandler(kit.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	kit.dependencies = UpdateDependencies{
		PhaseService:                kit.livePhase,
		SpecService:                 kit.liveSpecService,
		DeploymentRepository:        deploymentRepository,
		DeployService:               kit.deployService,
		VersionService:              kit.versionService,
		VersionRepository:           updateRecordingVersionRepository{VersionRepository: deployrepositories.NewVersionRepository(kit.forgeStore, kit.projectStore), callOrder: &kit.callOrder, readFileError: map[string]error{}},
		SpecDiffService:             kit.specDiffService,
		MonitorService:              kit.monitorService,
		RegressionFixtureRepository: monitorrepositories.NewRegressionFixtureRepository(kit.forgeStore),
		LockRepository:              sharedrepositories.NewLockRepository(kit.projectStore),
		ProfileService:              kit.profileService,
		CoreAdapter:                 kit.core,
		EventSink:                   kit.eventSink,
		WorkspaceRepository:         monitorrepositories.NewUpdateWorkspaceRepository(kit.forgeStore, kit.projectStore),
		CandidateFactory:            kit.factory,
		ShadowRunService:            kit.shadow,
		LiveProbeService:            kit.liveProbe,
		Logger:                      logger,
		CurrentTime:                 testutil.FixedClock(),
		RandomSource:                &updateRepeatingRandomSource{},
	}
}

// service builds the update service from the kit's dependencies.
func (kit *updateTestKit) service(t *testing.T) UpdateService {
	t.Helper()

	if kit.core.replies[0].structuredOutput == "" {
		kit.core.replies[0].structuredOutput = updateTestProposalJSON(t, updateTestCandidateSpec(t))
	}
	updateService, err := NewUpdateService(kit.dependencies)
	if err != nil {
		t.Fatalf("could not build the update service: %v", err)
	}
	return updateService
}

// runUpdate runs `forge update "<change>"` with the kit's prompter.
func (kit *updateTestKit) runUpdate(t *testing.T, request UpdateRequest) (models.UpdateResult, error) {
	t.Helper()

	return kit.service(t).UpdateWithRequest(kit.ctx, request, kit.prompter)
}

// runUpdateToCanary runs the default update and stops the test unless it reached the canary.
func (kit *updateTestKit) runUpdateToCanary(t *testing.T) models.UpdateResult {
	t.Helper()

	result, err := kit.runUpdate(t, UpdateRequest{Change: updateTestChange})
	if err != nil {
		t.Fatalf("expected the update to reach the canary, got %v", err)
	}
	kit.forgeStore.resetTracking()
	kit.projectStore.resetTracking()
	kit.callOrder = nil
	// Only the Undeploy count starts again: scripted deployErrors count the install's Deploy too.
	kit.deployService.undeployCalls = 0
	return result
}

// setDeployment changes the saved deployment's status and good canary runs.
func (kit *updateTestKit) setDeployment(t *testing.T, status string, goodCanaryRuns int) {
	t.Helper()

	repository := deployrepositories.NewDeploymentRepository(kit.forgeStore)
	deployment, err := repository.FindDeployment()
	if err != nil {
		t.Fatalf("could not load the deployment: %v", err)
	}
	deployment.Status = status
	deployment.GoodCanaryRuns = goodCanaryRuns
	if err := repository.SaveDeployment(deployment); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
	kit.forgeStore.resetTracking()
}

// saveRecord writes a record as updates/current/update.json through the real repository.
func (kit *updateTestKit) saveRecord(t *testing.T, record *models.UpdateRecord) {
	t.Helper()

	if err := monitorrepositories.NewUpdateWorkspaceRepository(kit.forgeStore, kit.projectStore).SaveCurrentUpdate(record); err != nil {
		t.Fatalf("could not save the record: %v", err)
	}
	kit.forgeStore.resetTracking()
}

// seedRecordWithWorkspaces copies the live folders into both workspaces and saves a record with the given status.
func (kit *updateTestKit) seedRecordWithWorkspaces(t *testing.T, status string) *models.UpdateRecord {
	t.Helper()

	repository := monitorrepositories.NewUpdateWorkspaceRepository(kit.forgeStore, kit.projectStore)
	nodeIDs := []string{"next_post", "draft", "guard", "approve", "publish", "record"}
	baseline, err := repository.CopyLive(models.UpdateWorkspace{Name: "baseline", ForgeDirectory: "updates/current/baseline/project/.forge", ProjectDirectory: "updates/current/baseline/project"}, nodeIDs)
	if err != nil {
		t.Fatalf("could not copy the baseline: %v", err)
	}
	candidate, err := repository.CopyLive(models.UpdateWorkspace{Name: "candidate", ForgeDirectory: "updates/current/candidate/project/.forge", ProjectDirectory: "updates/current/candidate/project"}, nodeIDs)
	if err != nil {
		t.Fatalf("could not copy the candidate: %v", err)
	}
	record := &models.UpdateRecord{
		SchemaVersion: models.CurrentUpdateRecordSchemaVersion,
		UpdateID:      updateTestUpdateID,
		Status:        status,
		Mode:          models.UpdateModeChange,
		Change:        updateTestChange,
		Trigger:       models.UpdateTrigger{Kind: models.VersionTriggerUserRequest},
		LiveVersion:   updateTestLiveVersion,
		LiveSpecHash:  kit.liveSpecHash,
		DeployTarget:  models.DeployTargetLocalCron,
		Baseline:      baseline,
		Candidate:     candidate,
		StartedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}
	kit.saveRecord(t, record)
	kit.projectStore.resetTracking()
	return record
}

// read returns a Forge file, or "<missing>".
func (kit *updateTestKit) read(t *testing.T, filePath string) string {
	t.Helper()

	return updateTestRead(t, kit.forgeStore, filePath)
}

// record decodes a saved record (current or history), or stops the test.
func (kit *updateTestKit) record(t *testing.T, filePath string) models.UpdateRecord {
	t.Helper()

	text := kit.read(t, filePath)
	if text == updateTestMissingFile {
		t.Fatalf("expected %s to exist", filePath)
	}
	var record models.UpdateRecord
	if err := json.Unmarshal([]byte(text), &record); err != nil {
		t.Fatalf("could not decode %s: %v", filePath, err)
	}
	return record
}

// liveSnapshot reads every live file an update may change, so a test can prove nothing changed.
func (kit *updateTestKit) liveSnapshot(t *testing.T) map[string]string {
	t.Helper()

	snapshot := map[string]string{}
	for _, filePath := range []string{models.DefaultSpecPath, "state.json", "intent.yaml", "deploy/deployment.json", "versions/live.json"} {
		snapshot["forge:"+filePath] = updateTestRead(t, kit.forgeStore, filePath)
	}
	for _, filePath := range []string{"forge.lock", "src/main.ts", "src/nodes/draft/index.ts", "src/nodes/publish/index.ts", "prompts/draft.md"} {
		snapshot["project:"+filePath] = updateTestRead(t, kit.projectStore, filePath)
	}
	return snapshot
}

// assertLiveUnchanged compares the live files with an earlier snapshot.
func (kit *updateTestKit) assertLiveUnchanged(t *testing.T, before map[string]string) {
	t.Helper()

	after := kit.liveSnapshot(t)
	for key, beforeText := range before {
		if after[key] != beforeText {
			t.Errorf("expected live %s unchanged, it went from %q to %q", key, updateTestShort(beforeText), updateTestShort(after[key]))
		}
	}
}

// assertNoCurrentFiles checks that every file written under updates/current/ is gone (workspaces and record deleted).
func (kit *updateTestKit) assertNoCurrentFiles(t *testing.T) {
	t.Helper()

	for _, writtenPath := range kit.forgeStore.sortedWrittenPaths() {
		if !strings.HasPrefix(writtenPath, updateTestCurrentPrefix) {
			continue
		}
		if kit.read(t, writtenPath) != updateTestMissingFile {
			t.Errorf("expected %s deleted", writtenPath)
		}
	}
}

// assertWorkspacesKept checks that both workspaces still hold their spec.yaml.
func (kit *updateTestKit) assertWorkspacesKept(t *testing.T) {
	t.Helper()

	for _, name := range []string{"baseline", "candidate"} {
		specPath := "updates/current/" + name + "/project/.forge/spec.yaml"
		if kit.read(t, specPath) == updateTestMissingFile {
			t.Errorf("expected the %s workspace kept (%s)", name, specPath)
		}
	}
}

// assertFailedHistory checks the archived record of a failed update and its error code.
func (kit *updateTestKit) assertFailedHistory(t *testing.T, wantErrorCode string) {
	t.Helper()

	historyRecord := kit.record(t, updateTestHistoryPath)
	if historyRecord.Status != models.UpdateStatusFailed {
		t.Errorf("expected the history record failed, got %q", historyRecord.Status)
	}
	if wantErrorCode != "" && historyRecord.ErrorCode != wantErrorCode {
		t.Errorf("expected error code %q, got %q", wantErrorCode, historyRecord.ErrorCode)
	}
	if kit.read(t, updateTestCurrentPath) != updateTestMissingFile {
		t.Error("expected updates/current/update.json deleted")
	}
}

// updateTestLiveLock is the live forge.lock: x, google-sheets and a pinned linkedin connector.
func updateTestLiveLock() *models.ForgeLock {
	return &models.ForgeLock{
		SchemaVersion: models.CurrentForgeLockSchemaVersion,
		Recipes:       []models.LockedItem{},
		Connectors: []models.LockedItem{
			{ID: "google-sheets", Version: "2.0", Hash: strings.Repeat("a", 64)},
			{ID: "linkedin", Version: "1.2", Hash: strings.Repeat("b", 64)},
			{ID: "x", Version: "1.0", Hash: strings.Repeat("c", 64)},
		},
		Prompts: []models.LockedItem{},
	}
}

// updateTestMonitorReport is a report whose five checks all have one status.
func updateTestMonitorReport(status string) models.MonitorReport {
	checks := []models.MonitorCheck{}
	for _, name := range []string{"failure_rate", "latency", "llm_cost", "judge_drift", "silent_failure"} {
		checks = append(checks, models.MonitorCheck{Name: name, Status: status, Message: name + " is " + status})
	}
	return models.MonitorReport{DeploymentStatus: models.DeploymentStatusCanary, Checks: checks, NewRegressionFixtures: []string{}, Notes: []string{}}
}

// updateTestSeedVersion writes versions/<version>/ with spec.yaml, forge.lock, a prompt and meta.json.
func updateTestSeedVersion(t *testing.T, kit *updateTestKit, version string, specText string, specHash string) {
	t.Helper()

	versionRepository := deployrepositories.NewVersionRepository(kit.forgeStore, kit.projectStore)
	files := map[string]string{
		"spec.yaml":        specText,
		"forge.lock":       "schema_version: 1\nrecipes: []\nconnectors: []\nprompts: []\n",
		"prompts/draft.md": "stored draft prompt of " + version,
	}
	records := []models.VersionFileRecord{}
	for filePath, content := range files {
		if err := versionRepository.WriteVersionFile(version, filePath, []byte(content)); err != nil {
			t.Fatalf("could not write %s of %s: %v", filePath, version, err)
		}
		records = append(records, models.VersionFileRecord{Path: filePath, SHA256: strings.Repeat("0", 64)})
	}
	sort.Slice(records, func(left, right int) bool { return records[left].Path < records[right].Path })
	meta := &models.WorkflowVersionMeta{
		SchemaVersion: models.CurrentVersionStoreSchemaVersion,
		Version:       version,
		Bump:          models.WorkflowVersionBumpInitial,
		Trigger:       models.VersionTrigger{Kind: models.VersionTriggerInitial},
		SpecHash:      specHash,
		Verdict:       models.VerdictPass,
		Files:         records,
		CreatedAt:     testutil.FixedTime.Add(-96 * time.Hour),
	}
	if err := versionRepository.SaveVersionMeta(meta); err != nil {
		t.Fatalf("could not save meta.json of %s: %v", version, err)
	}
}

// updateTestSetLivePointer makes a version live in versions/live.json.
func updateTestSetLivePointer(t *testing.T, kit *updateTestKit, version string) {
	t.Helper()

	pointer := &models.LiveVersionPointer{SchemaVersion: models.CurrentVersionStoreSchemaVersion, LiveVersion: version, UpdatedAt: testutil.FixedTime.Add(-48 * time.Hour), Changes: []models.LiveVersionChange{}}
	if err := deployrepositories.NewVersionRepository(kit.forgeStore, kit.projectStore).SaveLivePointer(pointer); err != nil {
		t.Fatalf("could not save live.json: %v", err)
	}
}

// updateTestSpecHashOfText hashes a spec given as YAML text with the real S05 service.
func updateTestSpecHashOfText(t *testing.T, specText string) string {
	t.Helper()

	store := storage.NewMemoryFileStore()
	updateTestWrite(t, store, models.DefaultSpecPath, specText)
	specService := design.NewSpecService(designrepositories.NewSpecRepository(store), testutil.DiscardLogger())
	spec, err := specService.GetSpec(models.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load the spec: %v", err)
	}
	specHash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return specHash
}

// updateTestSpecHash hashes an in-memory spec with the real S05 service.
func updateTestSpecHash(t *testing.T, spec *models.WorkflowSpec) string {
	t.Helper()

	specHash, err := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger()).SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return specHash
}

// updateTestLiveSpec is the live x-posting spec (S05 test data).
func updateTestLiveSpec(t *testing.T) *models.WorkflowSpec {
	t.Helper()

	return loadTestdataSpec(t, updateTestLiveSpecFile)
}

// updateTestCandidateSpec is the PRD §8.2 change: draft prompt @4 and a LinkedIn publish node.
func updateTestCandidateSpec(t *testing.T) *models.WorkflowSpec {
	t.Helper()

	return loadTestdataSpec(t, updateTestCandidateSpecFile)
}

// updateTestSpecWithoutNode is the live spec with one leaf node and its edges removed.
func updateTestSpecWithoutNode(t *testing.T, removedNodeID string) *models.WorkflowSpec {
	t.Helper()

	spec := updateTestLiveSpec(t)
	keptNodes := []models.SpecNode{}
	for _, node := range spec.Nodes {
		if node.ID != removedNodeID {
			keptNodes = append(keptNodes, node)
		}
	}
	keptEdges := [][2]string{}
	for _, edge := range spec.Edges {
		if edge[0] != removedNodeID && edge[1] != removedNodeID {
			keptEdges = append(keptEdges, edge)
		}
	}
	spec.Nodes = keptNodes
	spec.Edges = keptEdges
	return spec
}

// updateTestProposalJSON is the architect's structured output for a spec.
func updateTestProposalJSON(t *testing.T, spec *models.WorkflowSpec) string {
	t.Helper()

	specJSON, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("could not marshal the spec: %v", err)
	}
	return `{"schema_version":1,"summary":"Adds a LinkedIn post next to the X post.","spec":` + string(specJSON) + `}`
}

// updateTestWrite writes one file or stops the test.
func updateTestWrite(t *testing.T, fileStore storage.FileStore, filePath string, content string) {
	t.Helper()

	if err := fileStore.WriteFile(filePath, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", filePath, err)
	}
}

// updateTestRead reads one file, or returns "<missing>".
func updateTestRead(t *testing.T, fileStore storage.FileStore, filePath string) string {
	t.Helper()

	data, err := fileStore.ReadFile(filePath)
	if errors.Is(err, fs.ErrNotExist) {
		return updateTestMissingFile
	}
	if err != nil {
		t.Fatalf("could not read %s: %v", filePath, err)
	}
	return string(data)
}

// updateTestShort cuts long file text for error messages.
func updateTestShort(text string) string {
	if len(text) <= 60 {
		return text
	}
	return text[:60] + "…"
}

// updateTestContains reports whether a list holds a value.
func updateTestContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// updateTestIndexOf returns the position of the first call that starts with prefix, or -1.
func updateTestIndexOf(calls []string, prefix string) int {
	for index, call := range calls {
		if strings.HasPrefix(call, prefix) {
			return index
		}
	}
	return -1
}

// updateTestAssertExit checks an error's exit code.
func updateTestAssertExit(t *testing.T, err error, wantExitCode int) {
	t.Helper()

	if err == nil {
		t.Fatalf("expected an error with exit %d, got nil", wantExitCode)
	}
	if sharederrors.ExitCodeFor(err) != wantExitCode {
		t.Fatalf("expected exit %d, got %d (%v)", wantExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// rawService builds the update service without filling in the default proposal (for scripted architect replies).
func (kit *updateTestKit) rawService(t *testing.T) UpdateService {
	t.Helper()

	updateService, err := NewUpdateService(kit.dependencies)
	if err != nil {
		t.Fatalf("could not build the update service: %v", err)
	}
	return updateService
}

// replaceLiveSpec makes a spec the deployed live v1.2.0: spec.yaml, the deployment hash and meta.json all agree.
func (kit *updateTestKit) replaceLiveSpec(t *testing.T, spec *models.WorkflowSpec) {
	t.Helper()

	if err := designrepositories.NewSpecRepository(kit.forgeStore).SaveSpec(models.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not save the live spec: %v", err)
	}
	kit.liveSpecText = kit.read(t, models.DefaultSpecPath)
	kit.liveSpecHash = updateTestSpecHash(t, spec)
	if err := deployrepositories.NewDeploymentRepository(kit.forgeStore).SaveDeployment(updateTestDeployment(models.DeploymentStatusLive, kit.liveSpecHash)); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
	updateTestSeedVersion(t, kit, updateTestLiveVersion, kit.liveSpecText, kit.liveSpecHash)
	kit.forgeStore.resetTracking()
	kit.projectStore.resetTracking()
}

// seedRolledBackVersion stores v1.1.0 (the v2 LinkedIn spec text, with metaSpecHash in meta.json; "" = its real hash)
// and points versions/live.json at it, as `forge rollback` after a promotion leaves it. spec.yaml and the deployment
// still hold v1.2.0. It returns the stored spec text.
func (kit *updateTestKit) seedRolledBackVersion(t *testing.T, metaSpecHash string) string {
	t.Helper()

	storedSpecText := string(testutil.SpecTestdata(t, updateTestCandidateSpecFile))
	if metaSpecHash == "" {
		metaSpecHash = updateTestSpecHashOfText(t, storedSpecText)
	}
	updateTestSeedVersion(t, kit, updateTestRolledBackVersion, storedSpecText, metaSpecHash)
	updateTestSetLivePointer(t, kit, updateTestRolledBackVersion)
	kit.forgeStore.resetTracking()
	kit.projectStore.resetTracking()
	return storedSpecText
}

// finalRecord returns the archived record when there is one, else the current record.
func (kit *updateTestKit) finalRecord(t *testing.T) models.UpdateRecord {
	t.Helper()

	if kit.read(t, updateTestHistoryPath) != updateTestMissingFile {
		return kit.record(t, updateTestHistoryPath)
	}
	return kit.record(t, updateTestCurrentPath)
}

// assertNothingWritten checks that no file was written or deleted in either live store since the last reset.
func (kit *updateTestKit) assertNothingWritten(t *testing.T) {
	t.Helper()

	if written := kit.forgeStore.sortedWrittenPaths(); len(written) != 0 {
		t.Errorf("expected no Forge file written, got %v", written)
	}
	if written := kit.projectStore.sortedWrittenPaths(); len(written) != 0 {
		t.Errorf("expected no project file written, got %v", written)
	}
	if len(kit.forgeStore.deletedPaths) != 0 || len(kit.projectStore.deletedPaths) != 0 {
		t.Errorf("expected no file deleted, got %v and %v", kit.forgeStore.deletedPaths, kit.projectStore.deletedPaths)
	}
}

// updateTestRolledBackVersion is the version `forge rollback` went back to in the reinstall tests.
const updateTestRolledBackVersion = "v1.1.0"

// updateTestSaveFixture saves one S55 regression fixture in the live Forge folder.
func updateTestSaveFixture(t *testing.T, kit *updateTestKit, runID string, failedNode string) {
	t.Helper()

	fixture := &models.RegressionFixture{
		SchemaVersion: 1,
		RunID:         runID,
		SpecHash:      kit.liveSpecHash,
		Version:       updateTestLiveVersion,
		FailedNode:    failedNode,
		StartedAt:     testutil.FixedTime.Add(-24 * time.Hour),
		CapturedAt:    testutil.FixedTime.Add(-23 * time.Hour),
		Spans:         []models.RegressionSpan{},
	}
	if _, err := monitorrepositories.NewRegressionFixtureRepository(kit.forgeStore).SaveRegressionFixture(fixture); err != nil {
		t.Fatalf("could not save the regression fixture %s: %v", runID, err)
	}
	kit.forgeStore.resetTracking()
}

// updateTestLockWith is the live lock with one connector's version and hash replaced.
func updateTestLockWith(connectorID string, version string, hash string) *models.ForgeLock {
	lock := updateTestLiveLock()
	for index := range lock.Connectors {
		if lock.Connectors[index].ID == connectorID {
			lock.Connectors[index].Version = version
			lock.Connectors[index].Hash = hash
		}
	}
	return lock
}

// updateTestCountCalls counts the calls that start with prefix.
func updateTestCountCalls(calls []string, prefix string) int {
	count := 0
	for _, call := range calls {
		if strings.HasPrefix(call, prefix) {
			count++
		}
	}
	return count
}
