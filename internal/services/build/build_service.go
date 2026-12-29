package build

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Fixed values of a build (S46 §4.4).
const (
	buildProgressLabel        = "build nodes"
	BuildRunIDRandomByteCount = 3
	BuildRunIDTimeLayout      = "20060102T150405"
	buildSpecPathForDefault   = "" // GetSpec("") loads the project's spec.yaml
	buildCompileDefaultTarget = "" // Compile's "" target is typescript
	buildCompileDefaultFolder = "" // Compile's "" folder is the project store
	buildAction               = "the build"
	buildGateNoteFormat       = "%d nodes, %d built, %d reused, L1 pass on %d tested nodes"
	stepTimeLimitAssertion    = "step tests finish"
	stepTimeLimitReason       = "its tests reached the time limit, so the step may never end"
)

type buildService struct {
	phaseService          types.PhaseService
	specService           types.SpecService
	intentService         types.IntentService
	profileService        types.ProfileService
	compileService        types.CompileService
	testGenerationService types.TestGenerationService
	l1RunnerService       types.L1RunnerService
	coreAdapter           types.CoreAdapter
	eventSink             types.EventSink
	eventRunID            func() string
	projectFileStore      types.FileStore
	deploymentRepository  types.DeploymentRepository
	environmentService    types.ProductEnvironmentService
	exportService         types.FrameworkExportService
	secretEnvFileService  types.SecretEnvFileService
	pythonRunner          types.NodeRunner
	nodeRunner            types.NodeRunner
	strategies            map[string]types.BuildStrategy
	specRepairService     types.SpecRepairService
	repairPrompter        types.Prompter
	configService         types.ProjectConfigService
	causeChooser          CauseChooser
	settings              types.BuildSettings
	logger                *slog.Logger
	currentTime           func() time.Time
}

// NewBuildService is the factory for BuildService.
func NewBuildService(dependencies types.BuildDependencies, settings types.BuildSettings, logger *slog.Logger, currentTime func() time.Time) types.BuildService {
	service := newBuildService(dependencies, settings, logger, currentTime)
	if dependencies.BuildStrategies == nil {
		service.strategies = strategyMapOf(defaultBuildStrategies(service))
		return service
	}
	service.strategies = strategyMapOf(dependencies.BuildStrategies)
	return service
}

// NewBuildStrategies builds the six built-in build strategies for the app factory to register.
func NewBuildStrategies(dependencies types.BuildDependencies, settings types.BuildSettings, logger *slog.Logger, currentTime func() time.Time) []types.BuildStrategy {
	service := newBuildService(dependencies, settings, logger, currentTime)
	return defaultBuildStrategies(service)
}

// newBuildService constructs the concrete build service without a strategy registry.
func newBuildService(dependencies types.BuildDependencies, settings types.BuildSettings, logger *slog.Logger, currentTime func() time.Time) *buildService {
	return &buildService{
		phaseService:          dependencies.PhaseService,
		specService:           dependencies.SpecService,
		intentService:         dependencies.IntentService,
		profileService:        dependencies.ProfileService,
		compileService:        dependencies.CompileService,
		testGenerationService: dependencies.TestGenerationService,
		l1RunnerService:       dependencies.L1RunnerService,
		coreAdapter:           dependencies.CoreAdapter,
		eventSink:             dependencies.EventSink,
		eventRunID:            dependencies.EventRunID,
		projectFileStore:      dependencies.ProjectFileStore,
		deploymentRepository:  dependencies.DeploymentRepository,
		environmentService:    dependencies.ProductEnvironmentService,
		exportService:         dependencies.ExportService,
		secretEnvFileService:  dependencies.SecretEnvFileService,
		pythonRunner:          dependencies.PythonRunner,
		nodeRunner:            dependencies.NodeRunner,
		specRepairService:     dependencies.SpecRepairService,
		repairPrompter:        dependencies.RepairPrompter,
		configService:         dependencies.ConfigService,
		causeChooser:          dependencies.CauseChooser,
		settings:              settings,
		logger:                logger,
		currentTime:           currentTime,
	}
}

// strategyMapOf turns a strategy list into the registry the build looks up by framework name. The last strategy of
// a framework wins.
func strategyMapOf(strategies []types.BuildStrategy) map[string]types.BuildStrategy {
	strategiesByFramework := map[string]types.BuildStrategy{}
	for _, strategy := range strategies {
		strategiesByFramework[strategy.Framework()] = strategy
	}
	return strategiesByFramework
}

// buildRun is what every node of one build shares: the loaded inputs, the writer and the compiled spec hash.
type buildRun struct {
	spec                 *designmodels.WorkflowSpec
	intent               *intakemodels.IntentContract
	profile              *sharedmodels.AgentProfile
	systemPrompt         string
	writer               *NodeBodyWriter
	specHash             string
	productPythonProgram string          // the prepared Python of a direct Python build; "" uses the runner's own
	testFileStore        types.FileStore // where node tests and fixtures are generated; the project root by default
	testFolder           string          // folder of the L1 tests inside the project; "" is the root
	repairsByNode        map[string]int  // repairs done for each node (max 2)
	repairsTotal         int             // repairs done in this build (max 6)
	environmentRetried   map[string]bool // environment transient failures already retried once
	strongerForNode      map[string]bool // node may use the stronger model after two failed repairs
}

// Build is `forge build`: compile, generate tests, then for each node in spec order let the builder write the body
// and run the node's L1 tests, stopping at the first node that does not pass. When every node passed, the project is
// compiled again (load check), exported to the framework the user picked in intake, and the build_compiled gate is
// recorded. When the person says yes to a design change during the build, the build starts again by itself.
func (service *buildService) Build(ctx context.Context) (buildmodels.BuildResult, error) {
	repairs := newBuildRepairs()
	earlierTries := buildmodels.BuildResult{}
	for {
		// 1. Build with the saved design. Every outcome except a changed design ends the build.
		result, err := service.buildOnce(ctx, repairs)
		result = addEarlierTries(result, earlierTries)
		var designChanged *builderrors.ErrBuildDesignChanged
		if !errors.As(err, &designChanged) {
			return result, err
		}
		// 2. The design changed: start again. Finished steps that did not change are reused, and the repair counts go
		//    on, so this ends after two changes for one step and six for the whole build.
		service.logger.Info("the design changed during the build, so the build starts again", "node_id", designChanged.NodeID)
		earlierTries = result
	}
}

// addEarlierTries adds the builder runs, the cost and the warnings of the tries before a design change to the result.
func addEarlierTries(result buildmodels.BuildResult, earlier buildmodels.BuildResult) buildmodels.BuildResult {
	result.BuilderRuns += earlier.BuilderRuns
	result.CostUSD += earlier.CostUSD
	result.UnknownCostTokens += earlier.UnknownCostTokens
	result.CostQuality = shared.MergeCostQuality(result.CostQuality, earlier.CostQuality)
	for _, warning := range earlier.Warnings {
		if !slices.Contains(result.Warnings, warning) {
			result.Warnings = append(result.Warnings, warning)
		}
	}
	return result
}

// buildOnce runs one build from the saved design to the build_compiled gate.
func (service *buildService) buildOnce(ctx context.Context, repairs *types.BuildRepairs) (buildmodels.BuildResult, error) {
	// 1. Check the settings, and that no canary or live deployment runs the files a build rewrites.
	if err := service.guardBuildCanStart(); err != nil {
		return buildmodels.BuildResult{}, err
	}
	// 2. Start (or resume) the build phase; its error passes through unchanged.
	if err := service.phaseService.StartPhase(sharedmodels.PhaseBuild); err != nil {
		return buildmodels.BuildResult{}, err
	}
	// 3. Load the spec, the intent, the builder profile and its system prompt.
	run, err := service.loadBuildRun()
	if err != nil {
		return buildmodels.BuildResult{}, err
	}
	// 4. Pick the registered build strategy of the framework the signed contract names. Never fall back to another.
	framework, err := intake.FrameworkOf(run.intent)
	if err != nil {
		return buildmodels.BuildResult{}, err
	}
	strategy, isRegistered := service.strategies[framework]
	if !isRegistered {
		service.logger.Error("no build strategy is registered", "framework", framework)
		return buildmodels.BuildResult{}, sharederrors.NewErrFrameworkHasNoStrategy(framework)
	}
	// 5. Let the strategy build the product in its own runtime family.
	result, err := strategy.Build(ctx, &types.BuildRun{
		Spec: run.spec, Intent: run.intent, Profile: run.profile, SystemPrompt: run.systemPrompt, Framework: framework, Repairs: repairs,
	})
	if err != nil {
		return service.finishBuild(result, buildCancelledWhenContextEnded(ctx, err))
	}
	// 6. List the secrets the workflow needs in .env.example and an .env the user fills in (Forge never asks for
	//    them; the pipeline waits for them before verify, feature 006). Then stop when the product could not run,
	//    else record the build_compiled gate and complete the phase.
	if err := service.writeSecretsAndCompletePhase(run, &result); err != nil {
		return service.finishBuild(result, err)
	}
	result.GateApproved = true
	return service.finishBuild(result, nil)
}

// generateBuildNodeTests writes the first build's tests, keeping the check model call for the refresh.
func (service *buildService) generateBuildNodeTests(spec *designmodels.WorkflowSpec, out types.FileStore) ([]string, error) {
	if preparer, ok := service.testGenerationService.(buildNodeTestPreparer); ok {
		return preparer.GenerateBuildNodeTests(spec, out)
	}
	return service.testGenerationService.GenerateNodeTests(spec, out)
}

// buildTypeScript is today's TypeScript build moved into the Node strategy with its output unchanged.
func (service *buildService) buildTypeScript(ctx context.Context, run *buildRun) (buildmodels.BuildResult, error) {
	// 1. Refuse before any builder run when the allowlist misses a path the build must write, or when the
	//    framework picked in intake cannot be built from this spec or has no Python to run on. With a recorded
	//    yes the framework's packages are installed here; without one the build goes on and says "built, not run".
	if err := service.guardBuildRunCanPay(ctx, run); err != nil {
		return buildmodels.BuildResult{}, buildCancelledWhenContextEnded(ctx, err)
	}
	// 2. Compile the project: templates, plus stubs for bodies and prompts that do not exist yet.
	compileResult, err := service.compileWithoutBrokenBodies(ctx, run, buildCompileDefaultTarget, run.writer)
	if err != nil {
		return buildmodels.BuildResult{}, buildCancelledWhenContextEnded(ctx, err)
	}
	run.specHash = compileResult.SpecHash
	result := newBuildResult(run, compileResult)
	// 3. Run the whole workflow once with sample data before the builder writes any body (S06 part 3).
	if err := service.runWholeWorkflowSample(ctx, run, buildmodels.CompileTargetTypeScript, preflightStage, allNodeIDs(run.spec)); err != nil {
		return result, err
	}
	// 4. Generate every node's L1 tests; a check node's model call waits until its earlier bodies exist.
	testFiles, err := service.generateBuildNodeTests(run.spec, run.testFileStore)
	if err != nil {
		return result, err
	}
	result.TestFiles = testFiles
	// 5. Build and test each node in spec order; after each finished step run the whole workflow with that step real
	//    and the remaining steps stubbed (S06 part 3). Stop at the first node that does not pass.
	finished := map[string]bool{}
	if err := service.buildEveryNode(ctx, run, &result, func(node designmodels.SpecNode) error {
		return service.runSampleAfterStep(ctx, run, &result, buildmodels.CompileTargetTypeScript, finished, node)
	}); err != nil {
		return result, err
	}
	// 6. Compile again, so the load check runs with the bodies the builder wrote, then export the verified build to
	//    the framework the user picked in intake (nothing to do for typescript).
	if err := service.compileAgainAndExport(ctx, run, &result); err != nil {
		return result, buildCancelledWhenContextEnded(ctx, err)
	}
	return result, nil
}

// buildRunOf turns the public run passed to a strategy into the internal build state.
func (service *buildService) buildRunOf(run *types.BuildRun) *buildRun {
	writer := NewNodeBodyWriter(service.projectFileStore, run.Profile.WriteAllowlist)
	repairs := run.Repairs
	if repairs == nil {
		repairs = newBuildRepairs()
	}
	repairsTotal := 0
	for _, nodeRepairs := range repairs.ByNode {
		repairsTotal += nodeRepairs
	}
	return &buildRun{spec: run.Spec, intent: run.Intent, profile: run.Profile, systemPrompt: run.SystemPrompt, writer: writer,
		testFileStore: service.projectFileStore, repairsByNode: repairs.ByNode, repairsTotal: repairsTotal,
		environmentRetried: repairs.EnvironmentRetried, strongerForNode: repairs.StrongerForNode}
}

// newBuildRepairs is a build that used no repair yet.
func newBuildRepairs() *types.BuildRepairs {
	return &types.BuildRepairs{ByNode: map[string]int{}, EnvironmentRetried: map[string]bool{}, StrongerForNode: map[string]bool{}}
}

// guardBuildRunCanPay runs the checks that must pass before the first paid builder run: every body path is on the
// builder's allowlist, the framework picked in intake can be exported from this spec, and its Python environment is
// ready or may stay uninstalled. Build asks nobody: a caller with a prompter asks before it calls Build.
func (service *buildService) guardBuildRunCanPay(ctx context.Context, run *buildRun) error {
	if err := guardBuilderMayWriteEveryBody(run.writer, run.spec); err != nil {
		return err
	}
	if err := service.exportService.CheckFrameworkCanExport(run.spec, run.intent); err != nil {
		return err
	}
	return PrepareEnvironmentOfIntent(ctx, service.environmentService, run.intent, nil)
}

// compileAgainAndExport recompiles the TypeScript project (load check with the written bodies) and then exports
// it to the picked framework; the export goes into the result even when it fails half way.
func (service *buildService) compileAgainAndExport(ctx context.Context, run *buildRun, result *buildmodels.BuildResult) error {
	if _, err := service.compileService.Compile(ctx, buildCompileDefaultTarget, buildCompileDefaultFolder); err != nil {
		return err
	}
	export, err := service.exportService.ExportFramework(ctx, run.spec, run.intent)
	result.Export = export
	return err
}

// writeSecretsAndCompletePhase writes the secret files, then records the gate and completes the phase. A failed
// write stops before the gate, so a build is never passed without the .env names to fill in. A product that was built
// but not run stops there too (D71).
func (service *buildService) writeSecretsAndCompletePhase(run *buildRun, result *buildmodels.BuildResult) error {
	if err := service.writeSecretEnvFiles(run, result); err != nil {
		return err
	}
	if result.Export.BuiltNotRun {
		return service.blockBuildThatWasNotRun(result.Export)
	}
	return service.recordGateAndCompletePhase(*result)
}

// blockBuildThatWasNotRun blocks the build phase, so the phase status says what is missing, and returns the same reason.
func (service *buildService) blockBuildThatWasNotRun(export buildmodels.FrameworkExport) error {
	notRunError := builderrors.NewErrBuiltNotRun(export.Framework, compiletarget.PackageInstallDirectoryOf(export.Framework),
		pythonEnvironmentQuestionPrefix+export.Framework, export.NotRunReason)
	service.logger.Warn("the product was built but not run", "framework", export.Framework, "reason", export.NotRunReason)
	if err := service.phaseService.BlockPhase(sharedmodels.PhaseBuild, notRunError.Error()); err != nil {
		return err
	}
	return notRunError
}

// writeSecretEnvFiles writes the secret files and keeps what it wrote in the result. Without the service it does
// nothing.
func (service *buildService) writeSecretEnvFiles(run *buildRun, result *buildmodels.BuildResult) error {
	if service.secretEnvFileService == nil {
		return nil
	}
	secretFiles, err := service.secretEnvFileService.WriteSecretEnvFiles(run.spec)
	result.Secrets = secretFiles
	return err
}

// guardBuildCanStart checks the settings, and that no canary or live deployment runs the files a build rewrites.
func (service *buildService) guardBuildCanStart() error {
	if err := service.guardBuildSettings(); err != nil {
		return err
	}
	return shared.GuardNoActiveDeployment(service.deploymentRepository, service.logger, buildAction)
}

// recordGateAndCompletePhase records the build_compiled gate, then completes the build phase.
func (service *buildService) recordGateAndCompletePhase(result buildmodels.BuildResult) error {
	if err := service.phaseService.RecordGate(service.buildCompiledGate(result)); err != nil {
		return err
	}
	return service.phaseService.CompletePhase(sharedmodels.PhaseBuild)
}

// loadBuildRun loads the spec, the intent, the builder profile and its system prompt; errors pass through unchanged.
func (service *buildService) loadBuildRun() (*buildRun, error) {
	spec, err := service.specService.GetSpec(buildSpecPathForDefault)
	if err != nil {
		return nil, err
	}
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return nil, err
	}
	profile, err := service.profileService.GetProfile(sharedmodels.ProfileBuilder)
	if err != nil {
		return nil, err
	}
	systemPrompt, err := service.profileService.GetSystemPrompt(*profile)
	if err != nil {
		return nil, err
	}
	writer := NewNodeBodyWriter(service.projectFileStore, profile.WriteAllowlist)
	return &buildRun{spec: spec, intent: intent, profile: profile, systemPrompt: systemPrompt, writer: writer,
		testFileStore: service.projectFileStore, repairsByNode: map[string]int{}, environmentRetried: map[string]bool{}, strongerForNode: map[string]bool{}}, nil
}

// newBuildResult is the result after the compile step: every node listed in spec order, not started yet.
func newBuildResult(run *buildRun, compileResult buildmodels.CompileResult) buildmodels.BuildResult {
	nodeRecords := []buildmodels.NodeBuildRecord{}
	for _, node := range run.spec.Nodes {
		nodeRecords = append(nodeRecords, buildmodels.NodeBuildRecord{NodeID: node.ID, Kind: node.Kind, Action: buildmodels.NodeBuildNotStarted})
	}
	return buildmodels.BuildResult{
		Workflow:       run.spec.ID,
		Target:         run.intent.Target,
		SpecHash:       compileResult.SpecHash,
		Nodes:          nodeRecords,
		TemplatedFiles: compileResult.TemplatedFiles,
		LLMFiles:       compileResult.LLMFiles,
		TestFiles:      []string{},
		Warnings:       compileResult.Warnings,
	}
}

// buildNodeTestPreparer writes the first build's tests without the check model call.
type buildNodeTestPreparer interface {
	GenerateBuildNodeTests(spec *designmodels.WorkflowSpec, out types.FileStore) ([]string, error)
}

// checkExampleRefresher regenerates one check node's generated examples once the earlier step bodies exist.
type checkExampleRefresher interface {
	RefreshCheckExamples(ctx context.Context, spec *designmodels.WorkflowSpec, out types.FileStore, nodeID string) error
}

// buildEveryNode builds the nodes in spec order and stops at the first one that does not pass. afterNode runs after
// each finished step so the strategy can run the whole workflow again with that step in place.
func (service *buildService) buildEveryNode(ctx context.Context, run *buildRun, result *buildmodels.BuildResult, afterNode func(designmodels.SpecNode) error) error {
	for index, node := range run.spec.Nodes {
		// A cancel between nodes stops before the next node's work starts.
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		if err := service.buildNodeWithWriter(ctx, run, result, &result.Nodes[index], node, afterNode); err != nil {
			result.FailedNodeID = node.ID
			return err
		}
		service.emitBuildProgress(index+1, len(run.spec.Nodes))
	}
	return nil
}

// emitBuildProgress reports how many nodes of the build are done.
func (service *buildService) emitBuildProgress(done int, total int) {
	runID := ""
	if service.eventRunID != nil {
		runID = service.eventRunID()
	}
	shared.EmitProgress(service.eventSink, runID, buildProgressLabel, done, total)
}

// buildOneNode is one node's step: reuse a marked body that still passes, else ask the builder, write and test.
func (service *buildService) buildOneNode(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	if err := service.refreshCheckExamplesForNode(ctx, run, node); err != nil {
		return err
	}
	// Templated nodes have no body: only their L1 tests run.
	if !NodeKindHasBody(node.Kind) {
		record.Action = buildmodels.NodeBuildTemplated
		return service.testNode(ctx, run, node, record, result)
	}
	// A body this node's builder already wrote is reused while it still passes; repairs of other steps keep it.
	nodeHash := NodeSpecHash(run.spec, node)
	currentBody, marked, err := run.writer.CurrentBody(node.ID, nodeHash)
	if err != nil {
		service.logger.Error("reading a node body failed", "node_id", node.ID, "error", err)
		return err
	}
	reused, earlierFailures, err := service.reuseMarkedBody(ctx, run, node, marked, record)
	if err != nil || reused {
		return err
	}
	// Ask the builder for the body (and prompt), and write its answer.
	if err := service.writeBodyFromBuilder(ctx, run, node, nodeHash, currentBody, earlierFailures, record); err != nil {
		return err
	}
	record.Action = buildmodels.NodeBuildBuilt
	if marked {
		record.Action = buildmodels.NodeBuildRebuilt
	}
	// A verified missing_file or impossible_input problem starts a diagnosis before the tests run.
	if problemError := service.diagnoseVerifiedProblems(ctx, run, node, record, result); problemError != nil {
		return problemError
	}
	// Test the new body.
	return service.testNode(ctx, run, node, record, result)
}

// refreshCheckExamplesForNode regenerates a check node's examples from the earlier step bodies.
func (service *buildService) refreshCheckExamplesForNode(ctx context.Context, run *buildRun, node designmodels.SpecNode) error {
	if node.Kind != designmodels.NodeKindCheck {
		return nil
	}
	refresher, ok := service.testGenerationService.(checkExampleRefresher)
	if !ok {
		return nil
	}
	if err := refresher.RefreshCheckExamples(ctx, run.spec, run.testFileStore, node.ID); err != nil {
		service.logger.Error("refreshing check examples failed", "node_id", node.ID, "error", err)
		return err
	}
	return nil
}

// reuseMarkedBody decides whether a marked body is kept. A kind without L1 tests is reused at once; otherwise the
// tests run first, and a failing body comes back with its failures so the builder can see them.
func (service *buildService) reuseMarkedBody(ctx context.Context, run *buildRun, node designmodels.SpecNode, marked bool, record *buildmodels.NodeBuildRecord) (bool, []sharedmodels.CheckFailure, error) {
	if !marked {
		return false, nil, nil
	}
	if !NodeKindHasL1Tests(node.Kind) {
		record.Action = buildmodels.NodeBuildReused
		return true, nil, nil
	}
	layer, err := service.runNodeL1(ctx, run, node.ID)
	if err != nil {
		return false, nil, err
	}
	if layer.Nodes[0].Status == sharedmodels.CheckStatusFail {
		return false, layer.Nodes[0].Failures, nil
	}
	recordL1Result(record, layer)
	if err := service.stopUnlessL1Passed(node.ID, layer); err != nil {
		return false, nil, err
	}
	record.Action = buildmodels.NodeBuildReused
	return true, nil, nil
}

// writeBodyFromBuilder asks the builder for the node's files and writes the valid answer (prompt first, then body).
func (service *buildService) writeBodyFromBuilder(ctx context.Context, run *buildRun, node designmodels.SpecNode, nodeHash string, currentBody string, earlierFailures []sharedmodels.CheckFailure, record *buildmodels.NodeBuildRecord) error {
	currentPrompt, err := CurrentPromptOf(run.writer, node)
	if err != nil {
		service.logger.Error("reading a node prompt failed", "node_id", node.ID, "error", err)
		return err
	}
	allowedPaths, err := run.writer.PathsFor(node)
	if err != nil {
		return err
	}
	promptInput := types.NodePromptInput{
		Node: node, Spec: run.spec, Intent: run.intent,
		CurrentBody: currentBody, CurrentPrompt: currentPrompt, EarlierFailures: earlierFailures,
		Repair: len(earlierFailures) > 0,
	}
	output, err := service.askBuilderForBody(ctx, run, promptInput, allowedPaths, record)
	if err != nil {
		return err
	}
	record.Problems = output.Problems
	writtenPaths, err := run.writer.WriteNodeBody(node, output, nodeHash)
	if err != nil {
		service.logger.Error("writing a node body failed", "node_id", node.ID, "error", err)
		return err
	}
	record.Files = writtenPaths
	return nil
}

// CurrentPromptOf returns the node's current prompt file for llm nodes, and "" for every other kind.
func CurrentPromptOf(writer *NodeBodyWriter, node designmodels.SpecNode) (string, error) {
	if !NodeKindHasPrompt(node.Kind) {
		return "", nil
	}
	return writer.CurrentPrompt(node.ID)
}

// askBuilderForBody runs the builder, and once more with the problem quoted when the first answer breaks a rule
// or gives a legal unknown reason. A second unknown stops with a typed block; nothing is written.
func (service *buildService) askBuilderForBody(ctx context.Context, run *buildRun, promptInput types.NodePromptInput, allowedPaths []string, record *buildmodels.NodeBuildRecord) (buildmodels.NodeBodyOutput, error) {
	problem := ""
	for attempt := 1; attempt <= 2; attempt++ {
		output, answerProblem, err := service.runBuilderOnce(ctx, run, promptInput, allowedPaths, record)
		if err != nil {
			return buildmodels.NodeBodyOutput{}, err
		}
		if strings.TrimSpace(output.Unknown) != "" {
			if attempt == 2 {
				service.logger.Error("the builder gave unknown twice", "node_id", promptInput.Node.ID, "reason", output.Unknown)
				return buildmodels.NodeBodyOutput{}, builderrors.NewErrBuilderUnknown(promptInput.Node.ID, output.Unknown)
			}
			promptInput.AnswerProblem = "unknown: " + output.Unknown + "; write one function with a real body and plan"
			problem = promptInput.AnswerProblem
			continue
		}
		done, nextProblem := service.acceptBuilderAnswer(&promptInput, output, answerProblem, attempt, record)
		if done {
			return output, nil
		}
		problem = nextProblem
		promptInput.AnswerProblem = problem
	}
	service.logger.Error("the builder's answer is invalid twice", "node_id", promptInput.Node.ID, "reason", problem)
	return buildmodels.NodeBodyOutput{}, builderrors.NewErrBuilderOutputInvalid(promptInput.Node.ID, problem)
}

// acceptBuilderAnswer reports whether the answer is accepted, else the problem text for another try.
func (service *buildService) acceptBuilderAnswer(promptInput *types.NodePromptInput, output buildmodels.NodeBodyOutput, answerProblem string, attempt int, record *buildmodels.NodeBuildRecord) (bool, string) {
	if answerProblem != "" {
		return false, answerProblem
	}
	hidingProblem := firstHidingProblemForInput(*promptInput, output.BodyTS)
	if hidingProblem == nil {
		return true, ""
	}
	if attempt == 1 {
		return false, HidingProblemText(*hidingProblem)
	}
	record.Warnings = append(record.Warnings, "hiding error: "+HidingProblemText(*hidingProblem))
	return true, ""
}

// firstHidingProblemForInput checks TypeScript builder answers for code that hides an error.
func firstHidingProblemForInput(promptInput types.NodePromptInput, body string) *BodyHidingProblem {
	framework := inputFrameworkFor(promptInput.Spec, promptInput.Intent)
	if framework != "typescript" && framework != "agent-sdk" {
		return nil
	}
	problems := FindHidingProblems("typescript", body, promptInput.Node.Rules)
	if len(problems) == 0 {
		return nil
	}
	return &problems[0]
}

// runBuilderOnce runs one builder call. It returns the checked answer, or the answer's problem text (the rule it
// broke, "" when the answer is valid), or the error that stops the build (a stop reason, a core error, a cancel).
func (service *buildService) runBuilderOnce(ctx context.Context, run *buildRun, promptInput types.NodePromptInput, allowedPaths []string, record *buildmodels.NodeBuildRecord) (buildmodels.NodeBodyOutput, string, error) {
	nodeID := promptInput.Node.ID
	runID, err := service.newBuildRunID()
	if err != nil {
		service.logger.Error("making a builder run id failed", "node_id", nodeID, "error", err)
		return buildmodels.NodeBodyOutput{}, "", err
	}
	request := service.builderRequest(run, runID, BuildNodePromptWithLogger(promptInput, service.logger), allowedPaths, promptInput.Repair, promptInput.Node.ID)
	runResult, runError := shared.RunModelCall(ctx, service.coreAdapter, request, types.ModelRoleBuildNode,
		shared.ThinkingTaskSmallFunction, service.eventSink, service.currentTime, service.phaseService, service.logger)
	// Every run counts, even a failed one. The event sink already adds its cost to the project (D07).
	record.BuilderRuns++
	record.CostUSD += runResult.Usage.CostUSD
	record.UnknownCostTokens += shared.UnknownCostTokensOf(runResult.Usage)
	record.CostQuality = shared.MergeCostQuality(record.CostQuality, shared.CostQualityOf(runResult.Usage))
	if err := guardBuilderRunFinished(ctx, nodeID, runResult, runError); err != nil {
		service.logger.Error("the builder run stopped", "node_id", nodeID, "run_id", runID, "stop_reason", runResult.StopReason, "error", err)
		return buildmodels.NodeBodyOutput{}, "", err
	}
	output, problem := ParseNodeBodyOutputWithIntent(runResult.StructuredOutputJSON, promptInput.Node, promptInput.Intent)
	if problem != nil {
		return buildmodels.NodeBodyOutput{}, problem.Error(), nil //nolint:nilerr // an unparsable builder answer is a problem text for the retry, not a failure
	}
	return output, "", nil
}

// newBuildRunID makes "run-<UTC yyyymmddThhmmss>-<6 hex>" from the clock and the random source.
func (service *buildService) newBuildRunID() (string, error) {
	randomBytes := make([]byte, BuildRunIDRandomByteCount)
	if _, err := io.ReadFull(service.settings.RandomSource, randomBytes); err != nil {
		return "", builderrors.NewErrPreparingBuild(err)
	}
	return "run-" + service.currentTime().UTC().Format(BuildRunIDTimeLayout) + "-" + hex.EncodeToString(randomBytes), nil
}

// builderRequest is the §4.4 request: read-only tools (none for a new step, Read for a repair), the node's own
// paths, the node_body schema, a fresh session.
func (service *buildService) builderRequest(run *buildRun, runID string, prompt string, allowedPaths []string, repair bool, nodeID string) types.AgentRunRequest {
	request := types.AgentRunRequest{
		RunID:            runID,
		ProfileName:      sharedmodels.ProfileBuilder,
		SystemPrompt:     run.systemPrompt,
		Prompt:           prompt,
		Model:            service.repairModelFor(run, nodeID),
		WriteAllowlist:   allowedPaths,
		TokenBudget:      run.profile.TokenBudget,
		OutputSchemaJSON: assets.NodeBodySchemaJSON,
		WorkingDirectory: service.settings.ProjectDirectory,
	}
	task := shared.TaskBuilderNewStep
	if repair {
		task = shared.TaskBuilderRepair
		request.ReadAllowlist = append([]string{}, allowedPaths...)
	}
	shared.ApplyTaskPolicy(&request, shared.TaskPolicyOptions{
		Task: task, Role: sharedmodels.ProfileBuilder, Profile: *run.profile,
	})
	return request
}

// testNode runs the L1 tests of a node whose kind has them and repairs a failing step (S07 step 3).
func (service *buildService) testNode(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	if !NodeKindHasL1Tests(node.Kind) {
		return nil
	}
	layer, err := service.runNodeL1(ctx, run, node.ID)
	if err != nil {
		return err
	}
	recordL1Result(record, layer)
	return service.repairUntilL1Passed(ctx, run, node, record, layer, result)
}

// runNodeL1 runs one node's L1 tests in the run's test folder. The layer that comes back always holds exactly that node.
func (service *buildService) runNodeL1(ctx context.Context, run *buildRun, nodeID string) (verifymodels.LayerResult, error) {
	layer, err := service.runNodeTests(ctx, run, nodeID)
	if err != nil && ctx.Err() != nil {
		return verifymodels.LayerResult{}, builderrors.NewErrBuildCancelled(ctx.Err())
	}
	if err != nil {
		service.logger.Error("running a node's L1 tests failed", "node_id", nodeID, "error", err)
		return verifymodels.LayerResult{}, err
	}
	nodeLayer := layerForOneNode(nodeID, layer)
	if !reachedTimeLimit(nodeLayer.Nodes[0]) {
		return nodeLayer, nil
	}
	reason, err := service.writeStepAgainAfterTimeLimit(run.writer, nodeID)
	if err != nil {
		return verifymodels.LayerResult{}, err
	}
	nodeLayer.Nodes[0].Failures = []sharedmodels.CheckFailure{{Assertion: stepTimeLimitAssertion, Message: reason, NodeID: nodeID}}
	return nodeLayer, nil
}

// reachedTimeLimit reports whether the step's own tests were stopped at their time limit.
func reachedTimeLimit(nodeResult verifymodels.NodeResult) bool {
	if nodeResult.Status != sharedmodels.CheckStatusErrorInfra {
		return false
	}
	for _, failure := range nodeResult.Failures {
		if strings.Contains(failure.Message, context.DeadlineExceeded.Error()) {
			return true
		}
	}
	return false
}

// writeStepAgainAfterTimeLimit deletes the builder's body of a step whose tests never ended, and returns what the
// person reads. A body that runs forever would stop every later build at the same place, and one that does so while it
// loads would stop the compile; without the body the next build writes the step again.
func (service *buildService) writeStepAgainAfterTimeLimit(remover builderBodyRemover, nodeID string) (string, error) {
	removed, err := remover.RemoveBuilderBody(nodeID)
	if err != nil {
		service.logger.Error("removing the body of a step that never ends failed", "node_id", nodeID, "error", err)
		return "", err
	}
	if !removed {
		return stepTimeLimitReason, nil
	}
	service.logger.Warn("the tests of a step reached their time limit, so the next build writes the step again", "node_id", nodeID)
	return stepTimeLimitReason + ". The next build writes this step again", nil
}

// runNodeTests calls the folder-aware L1 runner when the run's tests live in an export folder.
func (service *buildService) runNodeTests(ctx context.Context, run *buildRun, nodeID string) (verifymodels.LayerResult, error) {
	if folderRunner, ok := service.l1RunnerService.(folderL1Runner); ok && run.testFolder != "" {
		return folderRunner.RunNodeTestsInFolder(ctx, run.testFolder, []string{nodeID})
	}
	return service.l1RunnerService.RunNodeTests(ctx, []string{nodeID})
}

// folderL1Runner is the optional part of an L1 runner that can run node tests in an export folder.
type folderL1Runner interface {
	RunNodeTestsInFolder(ctx context.Context, folder string, nodeIDs []string) (verifymodels.LayerResult, error)
}

// recordL1Result copies the node's L1 status and failures into its record.
func recordL1Result(record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult) {
	record.L1Status = layer.Nodes[0].Status
	record.Failures = layer.Nodes[0].Failures
}

// stopUnlessL1Passed returns nil for pass or warn; otherwise it blocks the phase when the stop needs a human
// (fail, unknown, skipped) and returns the stop's error. A BlockPhase error is returned instead.
func (service *buildService) stopUnlessL1Passed(nodeID string, layer verifymodels.LayerResult) error {
	blockReason, stopError := l1StopFor(nodeID, layer)
	if stopError == nil || blockReason == "" {
		return stopError
	}
	if err := service.phaseService.BlockPhase(sharedmodels.PhaseBuild, blockReason); err != nil {
		service.logger.Error("blocking the build phase failed", "node_id", nodeID, "error", err)
		return err
	}
	return stopError
}

// buildCompiledGate is the verifier's approval of the build, with the node counts as its note.
func (service *buildService) buildCompiledGate(result buildmodels.BuildResult) sharedmodels.GateRecord {
	builtCount := countNodeActions(result, buildmodels.NodeBuildBuilt) + countNodeActions(result, buildmodels.NodeBuildRebuilt)
	note := fmt.Sprintf(buildGateNoteFormat, len(result.Nodes), builtCount, countNodeActions(result, buildmodels.NodeBuildReused), countTestedNodes(result))
	return sharedmodels.GateRecord{
		Gate:      sharedmodels.GateBuildCompiled,
		Decision:  sharedmodels.GateDecisionApproved,
		DecidedBy: sharedmodels.GateDeciderVerifier,
		DecidedAt: service.currentTime().UTC(),
		Note:      note,
	}
}

// countNodeActions counts the nodes whose action is the given one.
func countNodeActions(result buildmodels.BuildResult, action string) int {
	total := 0
	for _, record := range result.Nodes {
		if record.Action == action {
			total++
		}
	}
	return total
}

// countTestedNodes counts the nodes that have an L1 status (kinds without L1 tests have none).
func countTestedNodes(result buildmodels.BuildResult) int {
	total := 0
	for _, record := range result.Nodes {
		if record.L1Status != "" {
			total++
		}
	}
	return total
}

// buildCancelledWhenContextEnded turns a compile error caused by Ctrl-C (the compile's node check returns the raw
// context error) into ErrBuildCancelled, exit 10 (R17). Any other error comes back unchanged.
func buildCancelledWhenContextEnded(ctx context.Context, err error) error {
	var cancelled *builderrors.ErrBuildCancelled
	if errors.As(err, &cancelled) {
		return err
	}
	if ctx.Err() != nil && compiletarget.IsContextError(err) {
		return builderrors.NewErrBuildCancelled(ctx.Err())
	}
	return err
}

// finishBuild adds up the runs and cost, sets the status from the error, logs one info line and returns.
func (service *buildService) finishBuild(result buildmodels.BuildResult, err error) (buildmodels.BuildResult, error) {
	for _, record := range result.Nodes {
		result.BuilderRuns += record.BuilderRuns
		result.CostUSD += record.CostUSD
		result.UnknownCostTokens += record.UnknownCostTokens
		result.CostQuality = shared.MergeCostQuality(result.CostQuality, record.CostQuality)
	}
	result.BuilderRuns += result.Export.BuilderRuns
	result.CostUSD += result.Export.CostUSD
	result.UnknownCostTokens += result.Export.UnknownCostTokens
	result.CostQuality = shared.MergeCostQuality(result.CostQuality, result.Export.CostQuality)
	for _, record := range result.Nodes {
		result.Warnings = append(result.Warnings, record.Warnings...)
	}
	result.Status = buildStatusFor(err)
	service.logger.Info("build finished",
		"workflow", result.Workflow,
		"status", result.Status,
		"nodes", len(result.Nodes),
		"built", countNodeActions(result, buildmodels.NodeBuildBuilt)+countNodeActions(result, buildmodels.NodeBuildRebuilt),
		"reused", countNodeActions(result, buildmodels.NodeBuildReused),
		"builder_runs", result.BuilderRuns,
		"cost_usd", result.CostUSD,
		"unknown_cost_tokens", result.UnknownCostTokens,
		"has_unknown_cost", result.HasUnknownCost,
		"cost_is_estimate", result.CostIsEstimate,
	)
	return result, err
}
