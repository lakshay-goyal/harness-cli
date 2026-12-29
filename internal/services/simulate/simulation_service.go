package simulate

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// DefaultSimulationHarnessTimeout bounds one harness run when SimulationSettings.HarnessTimeout is not set (D14).
const DefaultSimulationHarnessTimeout = 10 * time.Minute

// Fixed values of a simulation run.
const (
	simulationRandomByteCount             = 3
	simulationRunIDTimeLayout             = "20060102T150405"
	simulationLocalTimeLayout             = "Mon 02 Jan 15:04"
	simulationMovedWindowLayout           = "2006-01-02 15:04"
	simulationFallbackZone                = "UTC"
	maxPayloadPreviewRunes                = 120
	HarnessExitAborted                    = 1
	harnessExitRefused                    = 2
	harnessExitRunsFailed                 = 4 // ran to the end, but no run worked or one failed for a reason of its own
	simulationStateFolderName             = ".forge"
	emptyStderrDescription                = "the harness printed nothing on stderr"
	simulationControlCharacterReplacement = '?'
	simulationSpecPathForDefault          = ""
	outdatedProjectNote                   = `the built project is older than this version of Forge and does not know its fault plan; build it again (run_build), then run the simulation again (run_simulation)`
	nextRunSearchYears                    = 9 // a run on the 29th of February can be eight years away
	untriedFaultsNote                     = "the faults 429 (too many requests) and timeout were not tried, because the time window has only one run; use a longer window to try them"
	untriedFaultsAndKillNote              = "the faults 429 (too many requests), timeout and kill were not tried, because the time window has only one run and that run had no safe call left for the kill; use a longer window to try them"
)

const (
	simulationProgressLabel = "simulation"
)

type simulationService struct {
	phaseService           types.PhaseService
	specService            types.SpecService
	intentService          types.IntentService
	simulationRepository   types.SimulationRepository
	nodeRunner             types.NodeRunner
	secretEnvFileService   types.SecretEnvFileService
	frameworkChangeService types.FrameworkChangeService
	eventSink              types.EventSink
	eventRunID             func() string
	environmentChecker     types.ProductEnvironmentChecker
	proofService           types.ProofService
	n8nContainer           types.N8nContainerRunner
	projectFileStore       types.FileStore
	runProofRepository     types.RunProofRepository
	settings               types.SimulationSettings
	logger                 *slog.Logger
	currentTime            func() time.Time
}

// NewSimulationService is the factory for SimulationService.
func NewSimulationService(dependencies types.SimulationDependencies, settings types.SimulationSettings, logger *slog.Logger, currentTime func() time.Time) types.SimulationService {
	return &simulationService{
		phaseService:           dependencies.PhaseService,
		specService:            dependencies.SpecService,
		intentService:          dependencies.IntentService,
		simulationRepository:   dependencies.SimulationRepository,
		nodeRunner:             dependencies.NodeRunner,
		secretEnvFileService:   dependencies.SecretEnvFileService,
		frameworkChangeService: dependencies.FrameworkChangeService,
		eventSink:              dependencies.EventSink,
		eventRunID:             dependencies.EventRunID,
		environmentChecker:     dependencies.ProductEnvironmentChecker,
		proofService:           dependencies.ProofService,
		n8nContainer:           dependencies.N8nContainer,
		projectFileStore:       dependencies.ProjectFileStore,
		runProofRepository:     dependencies.RunProofRepository,
		settings:               settings,
		logger:                 logger,
		currentTime:            currentTime,
	}
}

// Simulate runs one simulation for the verify ladder and returns its L3 layer and run id.
func (service *simulationService) Simulate(ctx context.Context, request requests.SimulateRequest) (verifymodels.LayerResult, string, error) {
	run, err := service.runSimulation(ctx, request)
	if err != nil {
		return verifymodels.LayerResult{}, "", err
	}
	return run.Layer, run.RunID, nil
}

// SimulatePhase is `forge simulate`: start the phase, simulate, then block the phase when the simulation
// failed or was inconclusive. The run comes back together with the error, so the user still sees the forecast.
func (service *simulationService) SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	// 1. Start (or resume) the simulate phase; its error passes through unchanged.
	if err := service.phaseService.StartPhase(sharedmodels.PhaseSimulate); err != nil {
		return nil, err
	}
	// 2. Run the simulation.
	run, err := service.runSimulation(ctx, request)
	if err != nil {
		return nil, err
	}
	// 3. Turn the layer status into the exit error, and block the phase on fail or unknown.
	blockReason, outcomeError := simulationPhaseOutcome(run)
	if blockReason == "" {
		return run, outcomeError
	}
	if err := intake.GuardStage(ctx, service.frameworkChangeService, nil, intake.FrameworkStageSimulate, intake.FrameworkCheckEnd); err != nil {
		return run, err
	}
	if err := service.phaseService.BlockPhase(sharedmodels.PhaseSimulate, blockReason); err != nil {
		service.logger.Error("blocking the simulate phase failed", "run_id", run.RunID, "error", err)
		return run, err
	}
	return run, outcomeError
}

// FindLatestSimulation loads the run sim/latest.json points at.
func (service *simulationService) FindLatestSimulation() (*verifymodels.SimulationRun, error) {
	run, err := service.simulationRepository.FindLatestRun()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, simulateerrors.NewErrSimulationNotFound()
	}
	if err != nil {
		service.logger.Error("loading the latest simulation failed", "error", err)
		return nil, simulateerrors.NewErrLoadingSimulation(err)
	}
	return run, nil
}

// runSimulation is the story of one simulation, from the request to the saved run.
// simulationPreparation is everything runSimulation needs before it chooses a run identity and a window.
type simulationPreparation struct {
	spec     *designmodels.WorkflowSpec
	intent   *intakemodels.IntentContract
	program  shared.ProductProgram
	location *time.Location
}

// prepareSimulation checks the input, loads the spec and intent, and makes sure the product program is ready.
func (service *simulationService) prepareSimulation(ctx context.Context, request requests.SimulateRequest) (simulationPreparation, error) {
	// 1. Check the input and the settings.
	if err := service.guardSimulationInput(request); err != nil {
		return simulationPreparation{}, err
	}
	// 2. Load the spec and the intent; their errors pass through unchanged.
	spec, intent, err := service.loadSpecAndIntent()
	if err != nil {
		return simulationPreparation{}, err
	}
	// 3. Make sure the product program was built and node is new enough.
	program, err := simulationExecutionProgram(intent)
	if err != nil {
		return simulationPreparation{}, err
	}
	if err := service.guardProjectAndNodeAreReady(ctx, program); err != nil {
		return simulationPreparation{}, err
	}
	// 4. Choose the time zone.
	location, err := chooseSimulationZone(spec, intent)
	if err != nil {
		return simulationPreparation{}, err
	}
	return simulationPreparation{spec: spec, intent: intent, program: program, location: location}, nil
}

// runSimulation is the story of one simulation, from the request to the saved run.
func (service *simulationService) runSimulation(ctx context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	prepared, err := service.prepareSimulation(ctx, request)
	if err != nil {
		return nil, err
	}
	spec, intent, executionProgram, location := prepared.spec, prepared.intent, prepared.program, prepared.location
	runID, start, err := service.makeRunIdentity()
	if err != nil {
		return nil, err
	}
	window := chooseSimulationWindow(request, spec.Trigger, location, start)
	// 4b. An n8n product runs in the pinned temporary n8n container check (S02), never node on workflow.json.
	if executionProgram.Runtime == shared.RuntimeN8n {
		return service.runN8nSimulation(ctx, request, spec, intent, executionProgram, runID, window)
	}
	// 5. Save the fault plan before the harness starts, when faults are on.
	faultPlanPath, err := service.saveFaultPlanWhenAsked(request, spec, runID, window)
	if err != nil {
		return nil, err
	}
	// 6. Run the harness once, with the secrets the user filled in .env, and hide those values in what it printed.
	//    Only a cancel by the caller stops here; other problems are judged below.
	service.emitSimulationProgress(0)
	harness, err := service.runHarnessWithSecrets(ctx, request, runID, window.Start, faultPlanPath, executionProgram)
	if err != nil {
		return nil, err
	}
	service.emitSimulationProgress(1)
	harnessResult, runError := harness.result, harness.runError
	// 7. Judge what the harness did and wrote: layer status, assertions and timeline.
	run := service.newSimulationRun(request, runID, window, faultPlanPath)
	run.Target = intent.Target
	run.TestedFolder, run.TestStatus = executionProgram.TestedFolder, executionProgram.Status
	assertionInputs := simulationAssertionInputs{spec: spec, intent: intent, window: window, notifyConnector: findNotifyConnector(spec, intent), secretValues: harness.secretValues, explicitWindow: request.ExplicitWindow, plannedFires: expectedPlannedFires(spec.Trigger, window)}
	service.judgeHarnessRun(run, harnessResult, runError, assertionInputs)
	// 7b. Run the fixed S06 proof scenarios when a proof service is wired. A failed proof row fails the layer.
	if err := service.runProofSheet(ctx, run, spec); err != nil {
		return nil, err
	}
	// The simulated project is the TypeScript one: the result of an export says that the export was not tested. It is
	// the last note, because the first one after the settings explains the status in the error line.
	run.Layer.Notes = append(run.Layer.Notes, intake.FrameworkTestNotes(intent)...)
	// 8. Save the run (result.json, then latest.json) and log how it went.
	if err := service.saveSimulationRun(run); err != nil {
		return nil, err
	}
	return run, nil
}

// runN8nSimulation proves the n8n product with the S02 import/test-copy container check instead of a node harness.
// A passing check is the only passing layer; unavailable docker or the pinned image is unknown (not checked).
func (service *simulationService) runN8nSimulation(ctx context.Context, request requests.SimulateRequest, spec *designmodels.WorkflowSpec,
	intent *intakemodels.IntentContract, program shared.ProductProgram, runID string, window types.SimulationWindow) (*verifymodels.SimulationRun, error) {
	specHash, hashErr := service.specService.SpecHash(spec)
	if hashErr != nil {
		return nil, hashErr
	}
	service.emitSimulationProgress(0)
	report, checkErr := CheckN8nProduct(ctx, service.projectFileStore, program.TestedFolder, service.n8nContainer, specHash)
	if ctx.Err() != nil {
		return nil, simulateerrors.NewErrSimulationCancelled(ctx.Err())
	}
	service.emitSimulationProgress(1)
	run := service.newSimulationRun(request, runID, window, "")
	run.Target = intent.Target
	// Only a passing container check proves the exported n8n product was tested; unknown or failed leaves it unset.
	if checkErr == nil && report.Passed() {
		run.TestedFolder, run.TestStatus = program.TestedFolder, program.Status
	}
	service.judgeN8nCheckRun(run, report, checkErr)
	if err := service.runProofSheet(ctx, run, spec); err != nil {
		return nil, err
	}
	run.Layer.Notes = append(run.Layer.Notes, intake.FrameworkTestNotes(intent)...)
	if err := service.saveSimulationRun(run); err != nil {
		return nil, err
	}
	return run, nil
}

// judgeN8nCheckRun turns the S02 check report into the L3 layer and one assertion. Never passes a not-checked row.
func (service *simulationService) judgeN8nCheckRun(run *verifymodels.SimulationRun, report N8nCheckReport, checkErr error) {
	settingsNote := simulationSettingsNote(run)
	layer := verifymodels.LayerResult{
		Simulation: &verifymodels.SimulationResult{RunID: run.RunID, Window: run.Window, Target: run.Target, Ledger: map[string]string{}},
		Notes:      []string{settingsNote},
	}
	assertion := verifymodels.LedgerAssertionResult{ID: "n8n_check", Source: verifymodels.AssertionSourceBuiltIn, Text: "n8n temporary container check"}
	switch {
	case checkErr != nil:
		message := checkErr.Error()
		layer.Status = sharedmodels.CheckStatusFail
		layer.Failures = []sharedmodels.CheckFailure{{Assertion: "n8n_check", Message: message}}
		layer.Notes = append(layer.Notes, "n8n product check failed: "+cleanSimulationNoteText(message))
		layer.Simulation.Ledger["n8n_check"] = N8nCheckFailed
		assertion.Status = sharedmodels.CheckStatusFail
		assertion.Message = message
	case report.Passed():
		layer.Status = sharedmodels.CheckStatusPass
		layer.Notes = append(layer.Notes, "n8n product check passed: the pinned temporary n8n imported workflow.json and ran the test copy")
		layer.Simulation.Ledger["n8n_check"] = "passed"
		assertion.Status = sharedmodels.CheckStatusPass
		assertion.Observed = "rules, import and test-copy runs passed in the pinned temporary n8n"
	default:
		detail := firstNotCheckedN8nDetail(report)
		layer.Status = sharedmodels.CheckStatusUnknown
		layer.Notes = append(layer.Notes, "n8n product check not done: "+detail)
		layer.Simulation.Ledger["n8n_check"] = "not checked"
		assertion.Status = sharedmodels.CheckStatusUnknown
		assertion.Observed = detail
		assertion.Message = detail
	}
	if run.TestedFolder != "" {
		layer.Notes = append(layer.Notes, "tested folder: "+run.TestedFolder+" ("+run.TestStatus+")")
	}
	run.Assertions = append(run.Assertions, assertion)
	run.Layer = layer
}

// firstNotCheckedN8nDetail returns the reason of the first n8n check level that was not passed, or the shared
// block cases reason when every level passed but they were not checked.
func firstNotCheckedN8nDetail(report N8nCheckReport) string {
	for _, level := range report.Levels {
		if level.Status != N8nCheckPassed {
			if level.Detail != "" {
				return level.Detail
			}
			return "level " + fmt.Sprint(level.Level) + " " + level.Status
		}
	}
	if report.SharedBlockCases != "" && !strings.HasPrefix(report.SharedBlockCases, N8nCheckPassed+":") {
		return report.SharedBlockCases
	}
	return "n8n product check did not pass"
}

// runProofSheet runs the S06 proof service when it is wired, attaches the sheet to the run and layer, and fails
// the layer when any proof row failed.
func (service *simulationService) runProofSheet(ctx context.Context, run *verifymodels.SimulationRun, spec *designmodels.WorkflowSpec) error {
	if service.proofService == nil || !specUsesBlocks(spec) {
		return nil
	}
	sheet, err := service.proofService.RunProof(ctx)
	if err != nil {
		return service.recordProofRunFailure(ctx, run, err)
	}
	run.Proof = sheet
	if service.runProofRepository != nil {
		proofRunID := run.RunID
		if service.eventRunID != nil && service.eventRunID() != "" {
			proofRunID = service.eventRunID()
		}
		if saveErr := service.runProofRepository.SaveProofSheet(proofRunID, sheet); saveErr != nil {
			service.logger.Warn("saving the proof sheet failed", "run_id", proofRunID, "error", saveErr)
		}
	}
	attachProofSheetToSimulation(run, sheet)
	service.recordProductCheckAssertion(run, sheet)
	applyProofSheetStatus(run, sheet)
	return nil
}

// applyProofSheetStatus changes the layer when the proof sheet failed, did not run fully or left a step untested.
func applyProofSheetStatus(run *verifymodels.SimulationRun, sheet *verifymodels.ProofSheet) {
	switch {
	case sheet.Failed():
		applyProofSheetFailure(run, sheet)
	case sheet.HasUnrun():
		applyProofSheetUnrun(run, sheet)
	case len(sheet.UntestedSteps) > 0:
		applyUntestedSteps(run, sheet)
	}
}

// recordProofRunFailure turns a proof service error into a cancelled run error or an error_infra layer.
func (service *simulationService) recordProofRunFailure(ctx context.Context, run *verifymodels.SimulationRun, proofErr error) error {
	if ctx.Err() != nil {
		return simulateerrors.NewErrSimulationCancelled(ctx.Err())
	}
	service.logger.Error("running the proof sheet failed", "run_id", run.RunID, "error", proofErr)
	run.Layer.Status = sharedmodels.CheckStatusErrorInfra
	insertSimulationNoteAfterSettings(run, "proof sheet could not run: "+proofErr.Error())
	return nil
}

// attachProofSheetToSimulation records the sheet and its counts on the simulation result.
func attachProofSheetToSimulation(run *verifymodels.SimulationRun, sheet *verifymodels.ProofSheet) {
	if run.Layer.Simulation == nil {
		return
	}
	run.Layer.Simulation.Proof = sheet
	if run.Layer.Simulation.Ledger == nil {
		run.Layer.Simulation.Ledger = map[string]string{}
	}
	passed, failed, notDone := sheet.Counts()
	run.Layer.Simulation.Ledger["proof_passed"] = fmt.Sprint(passed)
	run.Layer.Simulation.Ledger["proof_failed"] = fmt.Sprint(failed)
	run.Layer.Simulation.Ledger["proof_not_done"] = fmt.Sprint(notDone)
}

// recordProductCheckAssertion records the S02 product check levels 1 and 2 on the run and simulation ledger.
func (service *simulationService) recordProductCheckAssertion(run *verifymodels.SimulationRun, sheet *verifymodels.ProofSheet) {
	if sheet.ProductCheck == nil {
		return
	}
	status := sharedmodels.CheckStatusPass
	observed := "product check levels passed"
	ledgerValue := "passed"
	switch {
	case sheet.ProductCheck.Failed():
		status = sharedmodels.CheckStatusFail
		observed = sheet.ProductCheck.FirstFailure()
		ledgerValue = ProductCheckFailed
	case sheet.ProductCheck.NotCheckedDetail() != "":
		status = sharedmodels.CheckStatusUnknown
		observed = sheet.ProductCheck.NotCheckedDetail()
		ledgerValue = "not checked"
	}
	if run.Layer.Simulation != nil {
		if run.Layer.Simulation.Ledger == nil {
			run.Layer.Simulation.Ledger = map[string]string{}
		}
		run.Layer.Simulation.Ledger["product_check"] = ledgerValue
	}
	run.Assertions = append(run.Assertions, verifymodels.LedgerAssertionResult{
		ID: "product_check", Source: verifymodels.AssertionSourceBuiltIn,
		Text: "S02 product check (rules and loads)", Status: status, Observed: observed, Message: observed,
	})
}

// applyProofSheetFailure marks the layer failed and records the first failing proof row.
func applyProofSheetFailure(run *verifymodels.SimulationRun, sheet *verifymodels.ProofSheet) {
	failure := sheet.FirstFailure()
	run.Layer.Status = sharedmodels.CheckStatusFail
	run.Assertions = append(run.Assertions, verifymodels.LedgerAssertionResult{
		ID: "proof_sheet", Source: verifymodels.AssertionSourceBuiltIn, Text: "S06 proof sheet",
		Status: sharedmodels.CheckStatusFail, Observed: proofCountsText(sheet), Message: failure,
	})
	if run.Layer.Simulation != nil {
		run.Layer.Simulation.Failures = append(run.Layer.Simulation.Failures, sharedmodels.CheckFailure{
			Assertion: "proof_sheet", Message: failure,
		})
	}
	insertSimulationNoteAfterSettings(run, "proof sheet failed: "+failure)
}

// applyProofSheetUnrun marks a passing layer unknown when some proof rows did not run.
func applyProofSheetUnrun(run *verifymodels.SimulationRun, sheet *verifymodels.ProofSheet) {
	if run.Layer.Status == sharedmodels.CheckStatusPass || run.Layer.Status == sharedmodels.CheckStatusWarn || run.Layer.Status == "" {
		run.Layer.Status = sharedmodels.CheckStatusUnknown
	}
	insertSimulationNoteAfterSettings(run, "proof sheet is not done: "+firstUnrunProofDetail(sheet))
}

// applyUntestedSteps makes a passing layer a warning when a step stopped on made-up web data in the proof runs.
func applyUntestedSteps(run *verifymodels.SimulationRun, sheet *verifymodels.ProofSheet) {
	if run.Layer.Status == sharedmodels.CheckStatusPass || run.Layer.Status == "" {
		run.Layer.Status = sharedmodels.CheckStatusWarn
	}
	insertSimulationNoteAfterSettings(run, untestedStepsNote(sheet.UntestedSteps))
}

// proofCountsText is "6 passed, 1 failed, 1 not done" of a proof sheet's rows.
func proofCountsText(sheet *verifymodels.ProofSheet) string {
	passed, failed, notDone := sheet.Counts()
	return fmt.Sprintf("%d passed, %d failed, %d not done", passed, failed, notDone)
}

// firstUnrunProofDetail is the reason of the first scenario row that did not run.
func firstUnrunProofDetail(sheet *verifymodels.ProofSheet) string {
	if sheet.ProductCheck != nil && sheet.ProductCheck.NotCheckedDetail() != "" {
		return sheet.ProductCheck.NotCheckedDetail()
	}
	for _, row := range sheet.Rows {
		if row.ID != verifymodels.ProofRowRealEmail && row.Status != verifymodels.ProofStatusPassed && row.Status != verifymodels.ProofStatusFailed {
			if row.Detail != "" {
				return row.Detail
			}
			return row.Label + " not done"
		}
	}
	return "a proof check did not run"
}

// specUsesBlocks reports whether a workflow is built from ready-made blocks, which is the case the fixed S06
// news-email proof scenarios can run.
func specUsesBlocks(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if node.Block != "" {
			return true
		}
	}
	return false
}

// insertSimulationNoteAfterSettings puts note right after the settings line so the error line names the cause.
func insertSimulationNoteAfterSettings(run *verifymodels.SimulationRun, note string) {
	notes := run.Layer.Notes
	if len(notes) <= 1 {
		run.Layer.Notes = append(run.Layer.Notes, note)
		return
	}
	updated := append([]string{}, notes[:1]...)
	updated = append(updated, note)
	updated = append(updated, notes[1:]...)
	run.Layer.Notes = updated
}

// simulationExecutionProgram returns the program whose product a simulation runs: the framework's own program
// when it is tested, or today's TypeScript test product for frameworks not yet built directly.
func simulationExecutionProgram(intent *intakemodels.IntentContract) (shared.ProductProgram, error) {
	program, err := shared.ProductProgramFor(intent.Target)
	if err != nil {
		return shared.ProductProgram{}, err
	}
	if program.Status != shared.TestStatusConverted {
		return program, nil
	}
	executionProgram, _ := shared.ProductProgramFor(nil)
	executionProgram.Framework = program.Framework
	executionProgram.Status = shared.TestStatusConverted
	executionProgram.TestedFolder = "src"
	return executionProgram, nil
}

// emitSimulationProgress reports how much of the one harness run is done.
func (service *simulationService) emitSimulationProgress(done int) {
	runID := ""
	if service.eventRunID != nil {
		runID = service.eventRunID()
	}
	shared.EmitProgress(service.eventSink, runID, simulationProgressLabel, done, 1)
}

// guardSimulationInput checks the request and the settings.
func (service *simulationService) guardSimulationInput(request requests.SimulateRequest) error {
	if err := request.Validate(); err != nil {
		return err
	}
	return service.guardSimulationSettings()
}

// loadSpecAndIntent loads the spec and the intent; their errors pass through unchanged.
func (service *simulationService) loadSpecAndIntent() (*designmodels.WorkflowSpec, *intakemodels.IntentContract, error) {
	spec, err := service.specService.GetSpec(simulationSpecPathForDefault)
	if err != nil {
		return nil, nil, err
	}
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return nil, nil, err
	}
	return spec, intent, nil
}

// guardProjectAndNodeAreReady makes sure the product program was built and node is new enough.
func (service *simulationService) guardProjectAndNodeAreReady(ctx context.Context, program shared.ProductProgram) error {
	if err := service.guardProjectIsBuilt(program); err != nil {
		return err
	}
	if program.Runtime == shared.RuntimeN8n {
		return nil
	}
	return service.checkNodeIsReady(ctx)
}

// checkNodeIsReady asks node for its version and refuses a missing, unreadable or too old node (R06).
func (service *simulationService) checkNodeIsReady(ctx context.Context) error {
	nodeCommand := service.nodeCommandName()
	versionText, err := service.nodeRunner.CheckVersion(ctx)
	if err == nil {
		return compiletarget.GuardNodeVersion(nodeCommand, versionText)
	}
	service.logger.Error("checking the node version failed", "node_command", nodeCommand, "error", err)
	if ctx.Err() != nil {
		return simulateerrors.NewErrSimulationCancelled(ctx.Err())
	}
	var unreadableError *builderrors.ErrNodeVersionUnreadable
	if errors.As(err, &unreadableError) {
		return err
	}
	return builderrors.NewErrNodeNotInstalled(nodeCommand, err)
}

// nodeCommandName is the node program named in error messages.
func (service *simulationService) nodeCommandName() string {
	if strings.TrimSpace(service.settings.NodeCommand) == "" {
		return compiletarget.DefaultNodeProgramName
	}
	return service.settings.NodeCommand
}

// chooseSimulationZone takes the spec's tz, else the intent's owner_timezone, else UTC (blank text counts as unset).
func chooseSimulationZone(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (*time.Location, error) {
	zoneName := strings.TrimSpace(spec.Trigger.Timezone)
	if zoneName == "" {
		zoneName = strings.TrimSpace(intent.OwnerTimezone)
	}
	if zoneName == "" {
		zoneName = simulationFallbackZone
	}
	location, err := cron.LoadZone(zoneName)
	if err != nil {
		return nil, simulateerrors.NewErrSimulationMisconfigured("time_zone", fmt.Sprintf("%q cannot be loaded: %v", zoneName, err))
	}
	return location, nil
}

// makeRunIdentity returns run-<UTC yyyymmddThhmmss>-<6 hex> and the start: the clock in UTC, cut to the minute.
func (service *simulationService) makeRunIdentity() (string, time.Time, error) {
	randomBytes := make([]byte, simulationRandomByteCount)
	if _, err := io.ReadFull(service.settings.RandomSource, randomBytes); err != nil {
		service.logger.Error("reading the random source failed", "error", err)
		return "", time.Time{}, simulateerrors.NewErrPreparingSimulation(err)
	}
	now := service.currentTime().UTC()
	runID := "run-" + now.Format(simulationRunIDTimeLayout) + "-" + hex.EncodeToString(randomBytes)
	return runID, now.Truncate(time.Minute), nil
}

// saveFaultPlanWhenAsked saves the seeded fault plan when faults are on and returns its .forge-relative path.
func (service *simulationService) saveFaultPlanWhenAsked(request requests.SimulateRequest, spec *designmodels.WorkflowSpec, runID string, window types.SimulationWindow) (string, error) {
	if !request.Faults {
		return "", nil
	}
	plan := BuildFaultPlan(request.Seed, countSimulationPlannedFires(spec.Trigger, window))
	planPath, err := service.simulationRepository.SaveFaultPlan(runID, plan)
	if err != nil {
		service.logger.Error("saving the fault plan failed", "run_id", runID, "error", err)
		return "", simulateerrors.NewErrPreparingSimulation(err)
	}
	return planPath, nil
}

// chooseSimulationWindow is the window from start for the request's length. A default window without a planned run
// starts just before the next planned run instead (D58), so that every schedule is simulated at least once. A window
// the user chose stays as given.
func chooseSimulationWindow(request requests.SimulateRequest, trigger designmodels.SpecTrigger, location *time.Location, start time.Time) types.SimulationWindow {
	window := types.SimulationWindow{Start: start, End: start.Add(request.WindowDuration()), Location: location}
	if request.ExplicitWindow || countSimulationPlannedFires(trigger, window) > 0 {
		return window
	}
	nextRun, found := findNextPlannedRun(trigger, location, window.End)
	if !found {
		return window
	}
	movedStart := nextRun.Add(-time.Minute).UTC()
	return types.SimulationWindow{Start: movedStart, End: movedStart.Add(request.WindowDuration()), Location: location, MovedToNextRun: true}
}

// findNextPlannedRun returns the first planned run after the given time, or false when the schedule does not fire in
// the next few years or does not parse.
func findNextPlannedRun(trigger designmodels.SpecTrigger, location *time.Location, after time.Time) (time.Time, bool) {
	scheduleText := simulationTriggerScheduleText(trigger)
	if scheduleText == "" {
		return time.Time{}, false
	}
	schedule, err := cron.Parse(scheduleText)
	if err != nil {
		return time.Time{}, false
	}
	plannedRuns := cron.NextFireTimes(schedule, location, after, after.AddDate(nextRunSearchYears, 0, 0))
	if len(plannedRuns) == 0 {
		return time.Time{}, false
	}
	return plannedRuns[0], true
}

// simulationWindowText is the window as the run records it: "7d", or "7d from 2026-12-15 08:59" for a moved window,
// so the evidence says which window was simulated.
func simulationWindowText(request requests.SimulateRequest, window types.SimulationWindow) string {
	if !window.MovedToNextRun {
		return request.Window
	}
	return request.Window + " from " + window.Start.In(window.Location).Format(simulationMovedWindowLayout)
}

// simulationMovedWindowNotes is the note that says why the window moved, or nothing when it did not.
func simulationMovedWindowNotes(window types.SimulationWindow) []string {
	if !window.MovedToNextRun {
		return nil
	}
	nextRunTime := window.Start.Add(time.Minute).In(window.Location).Format(simulationMovedWindowLayout)
	return []string{fmt.Sprintf("no run was planned in the first %s, so the window starts just before the next planned run (%s)", requests.DefaultSimulationWindow, nextRunTime)}
}

// countSimulationPlannedFires counts the schedule's fire times in (start, end]; 0 when there is no schedule or it
// does not parse.
func countSimulationPlannedFires(trigger designmodels.SpecTrigger, window types.SimulationWindow) int {
	scheduleText := simulationTriggerScheduleText(trigger)
	if scheduleText == "" {
		return 0
	}
	schedule, err := cron.Parse(scheduleText)
	if err != nil {
		return 0
	}
	return cron.CountFireTimes(schedule, window.Location, window.Start, window.End)
}

// expectedPlannedFires is what the schedule plans in the window, or -1 when the trigger has no schedule to count: a
// webhook or manual trigger plans its runs from its own events, so Forge cannot say how many to expect.
func expectedPlannedFires(trigger designmodels.SpecTrigger, window types.SimulationWindow) int {
	scheduleText := simulationTriggerScheduleText(trigger)
	if scheduleText == "" {
		return -1
	}
	if _, err := cron.Parse(scheduleText); err != nil {
		return -1
	}
	return countSimulationPlannedFires(trigger, window)
}

// simulationTriggerScheduleText is the trigger's cron, else its every text: the same choice the harness makes
// (simulation_adapter.ts runs on `trigger.cron ?? trigger.every`).
func simulationTriggerScheduleText(trigger designmodels.SpecTrigger) string {
	cronText := strings.TrimSpace(trigger.Cron)
	if cronText != "" {
		return cronText
	}
	return strings.TrimSpace(trigger.Every)
}

// harnessRunRequest builds the one node run of §4.5 through the product program: `node src/main.ts --simulate …`
// or `<environment>/python main.py --simulate …` for a python-family product, no shell involved.
// Its environment is Forge's own plus the filled .env values (feature 006); nil also means Forge's own.
func (service *simulationService) harnessRunRequest(ctx context.Context, request requests.SimulateRequest, runID string, start time.Time, faultPlanPath string, environment []string, program shared.ProductProgram) types.NodeRunRequest {
	modeArguments := []string{
		"--simulate",
		"--window", request.Window,
		"--start", start.Format(time.RFC3339),
		"--run-id", runID,
		"--seed", strconv.FormatInt(request.Seed, 10),
		"--project", service.settings.ProjectDirectory,
	}
	if faultPlanPath != "" {
		absolutePlanPath := filepath.Join(filepath.Clean(service.settings.StateDirectory), filepath.FromSlash(faultPlanPath))
		modeArguments = append(modeArguments, "--faults", absolutePlanPath)
	}
	timeout := service.settings.HarnessTimeout
	if timeout <= 0 {
		timeout = DefaultSimulationHarnessTimeout
	}
	return types.NodeRunRequest{
		Program:     service.productExecutable(ctx, program),
		Directory:   program.DirectoryIn(service.settings.ProjectDirectory),
		Arguments:   program.SimulateArguments(modeArguments),
		Timeout:     timeout,
		Environment: environment,
	}
}

// productExecutable returns the python program for a python-family product, or "" for node.
func (service *simulationService) productExecutable(ctx context.Context, program shared.ProductProgram) string {
	if program.Runtime != shared.RuntimePython {
		return ""
	}
	if service.settings.PythonProgram != "" {
		return service.settings.PythonProgram
	}
	if service.environmentChecker != nil {
		environment, err := service.environmentChecker.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: program.Framework})
		if err == nil && environment.Status == types.ProductEnvironmentReady && environment.PythonPath != "" {
			return environment.PythonPath
		}
	}
	if service.settings.FallbackPythonProgram != "" {
		return service.settings.FallbackPythonProgram
	}
	return program.EnvironmentProgramIn(service.settings.ProjectDirectory)
}

// simulationHarnessRun is one harness run: what it printed and wrote, and the error of the run itself, which is
// judged rather than returned.
type simulationHarnessRun struct {
	result       types.NodeRunResult
	runError     error
	secretValues []string
}

// runHarnessWithSecrets runs the harness with the filled .env values and hides them in its stderr. It returns an
// error only when .env cannot be read or the caller cancelled; every other problem is left for the judge.
func (service *simulationService) runHarnessWithSecrets(ctx context.Context, request requests.SimulateRequest, runID string, start time.Time, faultPlanPath string, program shared.ProductProgram) (simulationHarnessRun, error) {
	secretEnvironment, err := service.loadSecretEnvironment()
	if err != nil {
		return simulationHarnessRun{}, err
	}
	harnessRequest := service.harnessRunRequest(ctx, request, runID, start, faultPlanPath, secretEnvironment.Variables, program)
	harnessResult, runError := service.nodeRunner.Run(ctx, harnessRequest)
	harnessResult.Stderr = []byte(build.HideSecrets(string(harnessResult.Stderr), secretEnvironment.SecretValues))
	if runError != nil && ctx.Err() != nil {
		service.logger.Info("simulation cancelled", "run_id", runID)
		return simulationHarnessRun{}, simulateerrors.NewErrSimulationCancelled(ctx.Err())
	}
	return simulationHarnessRun{result: harnessResult, runError: runError, secretValues: secretEnvironment.SecretValues}, nil
}

// loadSecretEnvironment returns no variables (Forge's own environment) and no values without the secret service,
// else Forge's environment plus the filled .env values.
func (service *simulationService) loadSecretEnvironment() (buildmodels.SecretEnvironment, error) {
	if service.secretEnvFileService == nil {
		return buildmodels.SecretEnvironment{}, nil
	}
	return service.secretEnvFileService.SecretEnvironment()
}

// newSimulationRun returns the run record before the harness outcome is judged.
func (service *simulationService) newSimulationRun(request requests.SimulateRequest, runID string, window types.SimulationWindow, faultPlanPath string) *verifymodels.SimulationRun {
	return &verifymodels.SimulationRun{
		SchemaVersion: verifymodels.CurrentSimulationSchemaVersion,
		RunID:         runID,
		Window:        simulationWindowText(request, window),
		Start:         window.Start,
		End:           window.End,
		TimeZone:      window.Location.String(),
		Seed:          request.Seed,
		Faults:        request.Faults,
		FaultPlanPath: faultPlanPath,
		Assertions:    []verifymodels.LedgerAssertionResult{},
		Timeline:      []verifymodels.TimelineEntry{},
		CreatedAt:     service.currentTime().UTC(),
	}
}

// judgeHarnessRun fills the run's exit code, layer, assertions and timeline. Harness problems become a layer
// status (error_infra or unknown), never an error (D02), and then no assertion runs.
func (service *simulationService) judgeHarnessRun(run *verifymodels.SimulationRun, harnessResult types.NodeRunResult, runError error, inputs simulationAssertionInputs) {
	run.HarnessExitCode = harnessResult.ExitCode
	problemStatus, problemNote := describeSimulationHarnessProblem(harnessResult, runError)
	if problemNote != "" {
		run.Layer = buildSimulationProblemLayer(run, problemStatus, problemNote)
		return
	}
	outputs, outputsNote := service.readHarnessOutputs(run.RunID)
	if outputsNote != "" {
		run.Layer = buildSimulationProblemLayer(run, sharedmodels.CheckStatusErrorInfra, outputsNote)
		return
	}
	secretTexts := build.SecretTextsInJSON(inputs.secretValues)
	hideSecretsInSummary(&outputs.Summary, secretTexts)
	if !run.Faults {
		dropFaultClaims(&outputs.Summary)
	}
	run.Timeline = buildSimulationTimeline(outputs.Ledger, inputs.window, secretTexts)
	if summaryNote := describeSummaryProblem(outputs.Summary, harnessResult.ExitCode); summaryNote != "" {
		run.Layer = buildSimulationProblemLayer(run, sharedmodels.CheckStatusErrorInfra, summaryNote)
		return
	}
	run.UntriedFaults = findUntriedFaults(run, outputs.Summary, inputs)
	inputs.outputs = outputs
	run.Assertions = buildLedgerAssertions(inputs)
	hideSecretsInAssertions(run.Assertions, secretTexts)
	run.Layer = buildAssertionLayer(run, outputs, inputs)
}

// dropFaultClaims forgets which failures the summary blames on an injected fault. A run without faults injected none,
// so such a claim is wrong, and no failure of the run is excused by it.
func dropFaultClaims(summary *verifymodels.SimulationSummary) {
	for index := range summary.Failures {
		summary.Failures[index].FaultInjected = false
		summary.Failures[index].Fault = nil
	}
}

// findUntriedFaults lists the fault kinds a finished run with faults did not try. The plan leaves some out when the
// window has only one run. The kill is missing too when that run had no call at which it could be tried: every call
// from the planned one on was a write with replay "unsafe", or there was none (D41).
func findUntriedFaults(run *verifymodels.SimulationRun, summary verifymodels.SimulationSummary, inputs simulationAssertionInputs) []string {
	if !run.Faults {
		return nil
	}
	untriedFaults := UntriedFaultKinds(countSimulationPlannedFires(inputs.spec.Trigger, inputs.window))
	if len(untriedFaults) > 0 && summary.FaultsInjected[verifymodels.FaultKindKill] == 0 {
		untriedFaults = append(untriedFaults, verifymodels.FaultKindKill)
	}
	return untriedFaults
}

// hideSecretsInSummary hides .env values in the summary's error and in every text of its failures, because they are
// printed and saved in result.json, state.json and audit.jsonl. Messages and errors can have been cut, so starts go
// too (build.HideSecrets); names, codes and keys are complete, so only whole values go (build.RedactSecretValues).
func hideSecretsInSummary(summary *verifymodels.SimulationSummary, secretTexts []string) {
	summary.Error = build.HideSecrets(summary.Error, secretTexts)
	for index, duplicateKey := range summary.Ledger.DuplicateKeys {
		summary.Ledger.DuplicateKeys[index] = build.RedactSecretValues(duplicateKey, secretTexts)
	}
	for index := range summary.Failures {
		failure := &summary.Failures[index]
		failure.FireRunID = build.RedactSecretValues(failure.FireRunID, secretTexts)
		failure.Reason = build.RedactSecretValues(failure.Reason, secretTexts)
		failure.Message = build.HideSecrets(failure.Message, secretTexts)
		failure.NodeID = build.RedactSecretValues(failure.NodeID, secretTexts)
		failure.ErrorCode = build.RedactSecretValues(failure.ErrorCode, secretTexts)
		if failure.Fault != nil {
			failure.Fault.NodeID = build.RedactSecretValues(failure.Fault.NodeID, secretTexts)
			failure.Fault.Connector = build.RedactSecretValues(failure.Fault.Connector, secretTexts)
			failure.Fault.Operation = build.RedactSecretValues(failure.Fault.Operation, secretTexts)
			failure.Fault.IdempotencyKey = build.RedactSecretValues(failure.Fault.IdempotencyKey, secretTexts)
			failure.Fault.Message = build.HideSecrets(failure.Fault.Message, secretTexts)
		}
	}
}

// hideSecretsInAssertions hides .env values in what the assertions say about the ledger, such as a duplicate key.
func hideSecretsInAssertions(assertions []verifymodels.LedgerAssertionResult, secretTexts []string) {
	for index := range assertions {
		assertions[index].Observed = build.HideSecrets(assertions[index].Observed, secretTexts)
		assertions[index].Message = build.HideSecrets(assertions[index].Message, secretTexts)
	}
}

// describeSimulationHarnessProblem returns the layer status and note for a runner error or an exit that left no usable
// result. It returns "" for exit 0 and for exit 4 (runs failed), because the assertions judge those.
func describeSimulationHarnessProblem(harnessResult types.NodeRunResult, runError error) (sharedmodels.CheckStatus, string) {
	if runError != nil {
		return sharedmodels.CheckStatusErrorInfra, "the harness could not run: " + cleanSimulationNoteText(runError.Error())
	}
	switch harnessResult.ExitCode {
	case 0, harnessExitRunsFailed:
		return sharedmodels.CheckStatusPass, ""
	case HarnessExitAborted:
		return sharedmodels.CheckStatusErrorInfra, "simulation aborted: " + lastHarnessStderrLine(harnessResult.Stderr)
	case harnessExitRefused:
		if harnessDoesNotKnowFaultPlan(harnessResult.Stderr) {
			return sharedmodels.CheckStatusUnknown, outdatedProjectNote
		}
		return sharedmodels.CheckStatusUnknown, "the harness refused the input: " + lastHarnessStderrLine(harnessResult.Stderr)
	}
	return sharedmodels.CheckStatusErrorInfra, fmt.Sprintf("the harness exited with code %d", harnessResult.ExitCode)
}

// harnessDoesNotKnowFaultPlan reports whether the harness refused a key of the fault plan. Forge wrote that plan, so the
// project was built by an older Forge.
func harnessDoesNotKnowFaultPlan(stderr []byte) bool {
	line := compiletarget.LastNonBlankLine(string(stderr))
	return strings.Contains(line, "invalid fault plan") && strings.HasSuffix(line, "unknown key")
}

// lastHarnessStderrLine is the last non-blank stderr line, at most 200 characters, with control characters as '?'.
func lastHarnessStderrLine(stderr []byte) string {
	line := compiletarget.LastNonBlankLine(string(stderr))
	if line == "" {
		return emptyStderrDescription
	}
	return replaceSimulationControlCharacters(line)
}

// cleanSimulationNoteText cuts text from outside Forge to 200 characters and writes control characters as '?',
// because the note is also printed in the single `Error:` line (R36).
func cleanSimulationNoteText(text string) string {
	return replaceSimulationControlCharacters(compiletarget.FirstCharactersOfCheckOutput(text))
}

// replaceSimulationControlCharacters writes every control character as '?', so a note cannot move the terminal.
func replaceSimulationControlCharacters(text string) string {
	var cleanText strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			cleanText.WriteRune(simulationControlCharacterReplacement)
			continue
		}
		cleanText.WriteRune(character)
	}
	return cleanText.String()
}

// readHarnessOutputs reads the run's three files and returns a note instead when they cannot be used.
func (service *simulationService) readHarnessOutputs(runID string) (*verifymodels.SimulationOutputs, string) {
	outputs, err := service.simulationRepository.FindOutputs(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "cannot read " + verifymodels.SimulationSummaryFileName + ": the harness did not write it"
	}
	if err != nil {
		service.logger.Warn("reading the simulation outputs failed", "run_id", runID, "error", err)
		return nil, err.Error()
	}
	if outputs.Summary.RunID != runID {
		return nil, fmt.Sprintf("cannot read %s: it belongs to run %q, not %s", verifymodels.SimulationSummaryFileName, outputs.Summary.RunID, runID)
	}
	return outputs, ""
}

// describeSummaryProblem returns a note when the summary says the run did not reach its end, or when its status, its
// failures and the exit code do not tell the same story; else "".
func describeSummaryProblem(summary verifymodels.SimulationSummary, exitCode int) string {
	if summary.Status == verifymodels.SimulationStatusAborted {
		return "simulation aborted: " + cleanSimulationNoteText(summary.Error)
	}
	if summary.Status != verifymodels.SimulationStatusCompleted && summary.Status != verifymodels.SimulationStatusFailed {
		return fmt.Sprintf("cannot read %s: unknown status %q", verifymodels.SimulationSummaryFileName, summary.Status)
	}
	saysFailed := summary.Status == verifymodels.SimulationStatusFailed
	if saysFailed != (exitCode == harnessExitRunsFailed) {
		return fmt.Sprintf("cannot trust %s: its status is %q but the harness exited with code %d", verifymodels.SimulationSummaryFileName, summary.Status, exitCode)
	}
	if saysFailed && !plannedRunsFailed(summary) {
		return fmt.Sprintf("cannot trust %s: its status is %q but no run failed for a reason of its own", verifymodels.SimulationSummaryFileName, summary.Status)
	}
	return ""
}

// buildSimulationProblemLayer is the layer of a run whose assertions could not run.
func buildSimulationProblemLayer(run *verifymodels.SimulationRun, status sharedmodels.CheckStatus, note string) verifymodels.LayerResult {
	notes := []string{simulationSettingsNote(run), note}
	if run.TestedFolder != "" {
		notes = append(notes, "tested folder: "+run.TestedFolder+" ("+run.TestStatus+")")
	}
	return verifymodels.LayerResult{
		Status:     status,
		Simulation: &verifymodels.SimulationResult{RunID: run.RunID, Window: run.Window, Target: run.Target},
		Notes:      notes,
	}
}

// buildAssertionLayer combines every assertion status into the layer, with metrics, failures and criteria.
func buildAssertionLayer(run *verifymodels.SimulationRun, outputs *verifymodels.SimulationOutputs, inputs simulationAssertionInputs) verifymodels.LayerResult {
	statuses := []sharedmodels.CheckStatus{}
	failures := []sharedmodels.CheckFailure{}
	criteria := []verifymodels.CriterionResult{}
	notes := []string{simulationSettingsNote(run)}
	for _, assertion := range run.Assertions {
		statuses = append(statuses, assertion.Status)
		if assertion.Status == sharedmodels.CheckStatusFail {
			failures = append(failures, sharedmodels.CheckFailure{Assertion: assertion.ID, Message: assertion.Message, NodeID: assertion.NodeID})
		}
		if assertion.Status == sharedmodels.CheckStatusUnknown {
			notes = append(notes, assertion.ID+": "+assertion.Message)
		}
		if assertion.Source == verifymodels.AssertionSourceCriterion {
			criteria = append(criteria, verifymodels.CriterionResult{ID: assertion.ID, Status: assertion.Status, Note: simulationCriterionNote(assertion)})
		}
	}
	return verifymodels.LayerResult{
		Status: shared.CombineCheckStatuses(statuses),
		Simulation: &verifymodels.SimulationResult{
			RunID: run.RunID, Window: run.Window, Target: run.Target, Failures: failures,
			Ledger: buildSimulationMetrics(outputs, inputs.notifyConnector, inputs.window),
		},
		Criteria: criteria,
		Notes:    simulationLayerNotes(run, notes, inputs),
	}
}

// simulationLayerNotes appends the moved-window, untried-fault and tested-folder notes at the end, so notes[1]
// still explains the layer status.
func simulationLayerNotes(run *verifymodels.SimulationRun, notes []string, inputs simulationAssertionInputs) []string {
	notes = append(notes, simulationMovedWindowNotes(inputs.window)...)
	notes = append(notes, untriedFaultsNotes(run.UntriedFaults)...)
	if run.TestedFolder != "" {
		notes = append(notes, "tested folder: "+run.TestedFolder+" ("+run.TestStatus+")")
	}
	return notes
}

// simulationCriterionNote is the message of a failed or unknown criterion, else what was observed.
func simulationCriterionNote(assertion verifymodels.LedgerAssertionResult) string {
	if assertion.Message != "" {
		return assertion.Message
	}
	return assertion.Observed
}

// untriedFaultsNotes is the note about the faults that were not tried, or nothing when all were. It comes last, because
// the first note after the settings explains the status in the error line.
func untriedFaultsNotes(untriedFaults []string) []string {
	if len(untriedFaults) == 0 {
		return nil
	}
	if slices.Contains(untriedFaults, verifymodels.FaultKindKill) {
		return []string{untriedFaultsAndKillNote}
	}
	return []string{untriedFaultsNote}
}

// simulationSettingsNote is "zone <name> · seed <n> · faults on|off".
func simulationSettingsNote(run *verifymodels.SimulationRun) string {
	faultsState := "off"
	if run.Faults {
		faultsState = "on"
	}
	return fmt.Sprintf("zone %s · seed %d · faults %s", run.TimeZone, run.Seed, faultsState)
}

// buildSimulationTimeline makes one "it would …" entry per ledger entry, in file order, in the workflow's zone, with
// the .env values hidden.
func buildSimulationTimeline(entries []verifymodels.LedgerEntry, window types.SimulationWindow, secretTexts []string) []verifymodels.TimelineEntry {
	timeline := []verifymodels.TimelineEntry{}
	for _, entry := range entries {
		timeline = append(timeline, verifymodels.TimelineEntry{
			At:             entry.At,
			LocalTime:      entry.At.In(simulationWindowLocation(window)).Format(simulationLocalTimeLayout),
			NodeID:         build.RedactSecretValues(entry.NodeID, secretTexts),
			Connector:      build.RedactSecretValues(entry.Connector, secretTexts),
			Operation:      build.RedactSecretValues(entry.Operation, secretTexts),
			Effects:        entry.Effects,
			PayloadPreview: previewLedgerPayload(entry.Payload, secretTexts),
		})
	}
	return timeline
}

// previewLedgerPayload is the payload as compact JSON, cut after 120 characters with "…". The .env values are hidden
// before the cut, so no part of one is left at the end.
func previewLedgerPayload(payload json.RawMessage, secretTexts []string) string {
	previewText := string(payload)
	var compactPayload bytes.Buffer
	if err := json.Compact(&compactPayload, payload); err == nil {
		previewText = compactPayload.String()
	}
	previewText = build.HideSecrets(previewText, secretTexts)
	previewRunes := []rune(previewText)
	if len(previewRunes) <= maxPayloadPreviewRunes {
		return previewText
	}
	return string(previewRunes[:maxPayloadPreviewRunes]) + simulationEllipsis
}

// saveSimulationRun writes result.json and latest.json, and logs the outcome.
func (service *simulationService) saveSimulationRun(run *verifymodels.SimulationRun) error {
	if err := service.simulationRepository.SaveRun(run); err != nil {
		service.logger.Error("saving the simulation failed", "run_id", run.RunID, "error", err)
		return simulateerrors.NewErrSavingSimulation(err)
	}
	service.logger.Info("simulation finished", "run_id", run.RunID, "status", string(run.Layer.Status))
	return nil
}
