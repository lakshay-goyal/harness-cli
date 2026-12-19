package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/types"
)

// Fixed settings of the pipeline (spec S69 §4.2, D12).
const (
	pipelineDesignVariantCount   = 1
	pipelineDefaultProjectName   = "workflow"
	maxPipelineProjectNameLength = 60
	pipelineFinishedHint         = "forge deploy --target local-cron"
	// PipelineSignQuestionID is the id of the one question the pipeline asks itself: sign the intent.
	PipelineSignQuestionID = "pipeline.sign_intent"
)

// The sign question's text and explanation (§4.5).
const (
	pipelineSignQuestionPrompt    = "Sign the intent contract in .forge/intent.yaml and start research?"
	pipelineSignQuestionWhyFormat = "%d success criteria · autonomy %s · trigger %s. Signing fixes what Forge will build; review it with \"forge intent show\"."
)

type pipelineService struct {
	dependencies types.PipelineDependencies
	settings     types.PipelineSettings
}

// NewPipelineService builds the orchestrator.
func NewPipelineService(dependencies types.PipelineDependencies, settings types.PipelineSettings) types.PipelineService {
	return &pipelineService{dependencies: dependencies, settings: settings}
}

// pipelineRun is what one run carries from step to step.
type pipelineRun struct {
	request  pipelinemodels.PipelineRequest
	prompter types.Prompter
	sink     types.EventSink
	goal     string // the interview goal: the request's for forge new, the saved one for resume
	result   pipelinemodels.PipelineResult
}

// pipelinePlan is which phases one run walks and how it ends when they all pass.
type pipelinePlan struct {
	phases         []sharedmodels.ProjectPhase
	lastPhase      sharedmodels.ProjectPhase     // the phase the run ends after
	endStatus      pipelinemodels.PipelineStatus // finished, or stopped_after when the run stops early on purpose
	projectMissing bool                          // forge new in a folder with no project yet
}

// RunNew creates the project if needed and runs every phase from intake.
func (service *pipelineService) RunNew(ctx context.Context, goal string, prompter types.Prompter, sink types.EventSink) error {
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: goal}
	_, err := service.RunPipeline(ctx, request, prompter, sink)
	return err
}

// Resume continues from the first phase that has not passed.
func (service *pipelineService) Resume(ctx context.Context, prompter types.Prompter, sink types.EventSink) error {
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume}
	_, err := service.RunPipeline(ctx, request, prompter, sink)
	return err
}

// RunResearch re-runs the research phase from scratch and stops after it.
func (service *pipelineService) RunResearch(ctx context.Context, prompter types.Prompter, sink types.EventSink) error {
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResearch}
	_, err := service.RunPipeline(ctx, request, prompter, sink)
	return err
}

// RunPipeline walks the pipeline phases in order. Each phase's own services do the work and ask their user gates;
// the pipeline only calls them, checks state.json after every step, reports progress and never deploys.
func (service *pipelineService) RunPipeline(ctx context.Context, request pipelinemodels.PipelineRequest, prompter types.Prompter, sink types.EventSink) (pipelinemodels.PipelineResult, error) {
	// 1. Check the request before anything is written.
	if err := guardPipelineRequest(request, prompter, sink); err != nil {
		return pipelinemodels.PipelineResult{}, err
	}

	// 2. Give the run its id, so every event of this run can be found together.
	run, err := service.startPipelineRun(request, prompter, sink)
	if err != nil {
		return pipelinemodels.PipelineResult{}, err
	}

	// 3. When the user edited the framework after signing, ask before any phase works for the wrong one. A yes makes
	//    the later phases stale, so this comes before the plan. forge new has no signed contract yet.
	if err := service.checkFrameworkBeforeRun(ctx, run); err != nil {
		return service.endPipelineRun(run, err)
	}

	// 4. Read the project. Only forge new may start in a folder without one (forge resume exits 3).
	state, projectMissing, err := service.readStateAtStart(run)
	if err != nil {
		return service.endPipelineRun(run, err)
	}

	// 5. forge new refuses a project that already started (exit 4): the user wants forge resume.
	if err := guardPipelineNotStarted(run.request.Mode, state); err != nil {
		return service.endPipelineRun(run, err)
	}

	// 6. Plan the phases to walk: from intake for forge new, from the first phase not passed for forge resume,
	// and only research for forge research.
	plan := service.planPipelineRun(run, state, projectMissing)

	// 7. forge new in an empty folder creates the project first (never after Ctrl-C).
	if err := service.createProjectWhenMissing(ctx, run, plan); err != nil {
		return service.endPipelineRun(run, err)
	}

	// 8. Run each phase in order. A step that fails, pauses or blocks ends the run with its error.
	for _, phase := range plan.phases {
		if err := service.runPipelineStep(ctx, run, phase); err != nil {
			return service.endPipelineRun(run, err)
		}
	}

	// 9. Report how the run ended and the next command to type: deploying is the user's choice.
	service.emitPipelineFinished(run, plan)
	return run.result, nil
}

// startPipelineRun makes the run id and fills the parts of the result known at the start.
func (service *pipelineService) startPipelineRun(request pipelinemodels.PipelineRequest, prompter types.Prompter, sink types.EventSink) (*pipelineRun, error) {
	startedAt := service.dependencies.Clock()
	runID, err := deploy.NewLiveRunID(startedAt, service.dependencies.RandomSource)
	if err != nil {
		service.dependencies.Logger.Error("could not make the pipeline run id", "error", err)
		return nil, pipelineerrors.NewErrPreparingPipeline(err)
	}
	run := &pipelineRun{request: request, prompter: prompter, sink: sink, goal: request.Goal}
	run.result = pipelinemodels.PipelineResult{RunID: runID, Mode: request.Mode, StartedAt: startedAt, Steps: []pipelinemodels.PipelineStepData{}}
	return run, nil
}

// checkFrameworkBeforeRun compares the framework in config.json with the signed contract and asks the run's prompter.
func (service *pipelineService) checkFrameworkBeforeRun(ctx context.Context, run *pipelineRun) error {
	if run.request.Mode == pipelinemodels.PipelineModeNew {
		return nil
	}
	return intake.CheckFramework(ctx, service.dependencies.FrameworkChangeService, run.prompter)
}

// readStateAtStart loads state.json and reports whether the project is missing. Only forge new may start without
// a project; every other error is returned unchanged (for example exit 3 for forge resume in an empty folder).
func (service *pipelineService) readStateAtStart(run *pipelineRun) (*sharedmodels.ProjectState, bool, error) {
	state, err := service.dependencies.PhaseService.CurrentState()
	if err == nil {
		return state, false, nil
	}
	var notFoundError *sharederrors.ErrProjectNotFound
	if run.request.Mode == pipelinemodels.PipelineModeNew && errors.As(err, &notFoundError) {
		return nil, true, nil
	}
	return nil, false, err
}

// planPipelineRun chooses the phases to walk from the state read at the start, and takes the cost so far (and,
// for forge resume, the saved goal) from that state.
func (service *pipelineService) planPipelineRun(run *pipelineRun, state *sharedmodels.ProjectState, projectMissing bool) pipelinePlan {
	run.recordTotalCost(pipelineTotalCost(state))

	// forge new starts at intake, so that is the default.
	startPhase := sharedmodels.PhaseIntake
	// found is false only when forge resume finds every phase passed: then there is nothing left to run.
	found := true
	switch run.request.Mode {
	case pipelinemodels.PipelineModeResume:
		startPhase, found = NextPipelinePhase(state)
		run.goal = pipelineSavedGoal(state)
	case pipelinemodels.PipelineModeResearch:
		startPhase = sharedmodels.PhaseResearch
	default:
		// forge new keeps the default start phase.
	}

	plan := pipelinePlan{lastPhase: pipelineLastPhase(run.request), endStatus: pipelinemodels.PipelineStatusStoppedAfter, projectMissing: projectMissing}
	if plan.lastPhase == sharedmodels.PhaseSimulate {
		plan.endStatus = pipelinemodels.PipelineStatusFinished
	}
	plan.phases = pipelinePhasesToRun(startPhase, found, plan.lastPhase)
	return plan
}

// pipelineLastPhase returns the phase a run ends after: research for forge research, else StopAfter or simulate.
func pipelineLastPhase(request pipelinemodels.PipelineRequest) sharedmodels.ProjectPhase {
	if request.Mode == pipelinemodels.PipelineModeResearch {
		return sharedmodels.PhaseResearch
	}
	if request.StopAfter == "" {
		return sharedmodels.PhaseSimulate
	}
	return request.StopAfter
}

// pipelinePhasesToRun lists the phases from startPhase up to and including lastPhase. It is empty when every
// phase passed (found is false) or when lastPhase comes before startPhase.
func pipelinePhasesToRun(startPhase sharedmodels.ProjectPhase, found bool, lastPhase sharedmodels.ProjectPhase) []sharedmodels.ProjectPhase {
	phasesToRun := []sharedmodels.ProjectPhase{}
	if !found {
		return phasesToRun
	}
	started := false
	for _, phase := range pipelinemodels.PipelineStepPhases() {
		if phase == startPhase {
			started = true
		}
		if started {
			phasesToRun = append(phasesToRun, phase)
		}
		if phase == lastPhase {
			return phasesToRun
		}
	}
	return phasesToRun
}

// createProjectWhenMissing creates the project for forge new in a folder with none (R02). It checks for Ctrl-C
// first, so a cancelled run leaves no project behind. Errors pass through unchanged.
func (service *pipelineService) createProjectWhenMissing(ctx context.Context, run *pipelineRun, plan pipelinePlan) error {
	if !plan.projectMissing {
		return nil
	}
	if err := service.stopWhenCancelled(ctx, run, sharedmodels.PhaseIntake); err != nil {
		return err
	}
	request := requests.InitProjectRequest{Name: PipelineProjectName(service.settings.ProjectDirectory), Goal: run.goal}
	if err := request.Validate(); err != nil {
		return err
	}
	_, err := service.dependencies.ProjectService.InitProject(ctx, request) // the outcome is not printed (D23)
	return err
}

// PipelineProjectName turns a folder path into a project name: base name, lower case, every run of
// characters outside [a-z0-9] becomes one "-", trimmed of "-", cut to 60; "" → "workflow".
func PipelineProjectName(projectDirectory string) string {
	baseName := strings.ToLower(filepath.Base(projectDirectory))
	var projectName strings.Builder
	lastWasDash := false
	for _, character := range baseName {
		isSimple := (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9')
		if isSimple {
			projectName.WriteRune(character)
			lastWasDash = false
			continue
		}
		if !lastWasDash {
			projectName.WriteRune('-')
			lastWasDash = true
		}
	}
	simpleName := strings.Trim(projectName.String(), "-")
	if len(simpleName) > maxPipelineProjectNameLength {
		simpleName = strings.TrimRight(simpleName[:maxPipelineProjectNameLength], "-")
	}
	if simpleName == "" {
		return pipelineDefaultProjectName
	}
	return simpleName
}

// runPipelineStep runs one phase: it reports the start, calls the phase's services, reports a change of status
// and checks that the phase passed. Any error ends the run.
func (service *pipelineService) runPipelineStep(ctx context.Context, run *pipelineRun, phase sharedmodels.ProjectPhase) error {
	// Ctrl-C between steps: start nothing new (R17).
	if err := service.stopWhenCancelled(ctx, run, phase); err != nil {
		return err
	}
	stateBefore, err := service.dependencies.PhaseService.CurrentState()
	if err != nil {
		return err
	}
	costBefore := pipelineTotalCost(stateBefore)
	service.emitStepEvent(run, pipelineStepData(phase, pipelinemodels.PipelineStepStatusStarted, costBefore, costBefore))

	stepError := service.runStep(ctx, run, phase)

	stateAfter, stateError := service.dependencies.PhaseService.CurrentState()
	service.emitPhaseChanged(run, phase, stateBefore, stateAfter, stateError)
	costAfter := costBefore
	if stateError == nil {
		costAfter = pipelineTotalCost(stateAfter)
	}
	run.recordTotalCost(costAfter)
	return service.endPipelineStep(run, phase, costBefore, costAfter, pipelineStepEndError(stepError, stateError, phase, stateAfter))
}

// pipelineStepEndError picks the error that decides how a step ended: the step's own error first (R13), then a
// failed state read, then the post-step check of R14–R16. nil means the phase passed.
func pipelineStepEndError(stepError error, stateError error, phase sharedmodels.ProjectPhase, stateAfter *sharedmodels.ProjectState) error {
	if stepError != nil {
		return stepError
	}
	if stateError != nil {
		return stateError
	}
	return checkPhaseAfterStep(phase, stateAfter)
}

// runStep calls the services of one phase (spec S69 §4.4).
func (service *pipelineService) runStep(ctx context.Context, run *pipelineRun, phase sharedmodels.ProjectPhase) error {
	switch phase {
	case sharedmodels.PhaseIntake:
		return service.runIntakeStep(ctx, run)
	case sharedmodels.PhaseResearch:
		return service.runResearchStep(ctx, run)
	case sharedmodels.PhaseDesign:
		return service.runDesignStep(ctx, run)
	case sharedmodels.PhaseBuild:
		return service.runBuildStep(ctx, run)
	case sharedmodels.PhaseVerify:
		if err := service.waitForFilledSecrets(run, phase); err != nil {
			return err
		}
		return service.runVerifyStep(ctx)
	case sharedmodels.PhaseSimulate:
		if err := service.waitForFilledSecrets(run, phase); err != nil {
			return err
		}
		return service.runSimulateStep(ctx, run)
	default:
		return nil
	}
}

// runIntakeStep interviews the user when there is no intent yet, then signs it after the user says yes.
// A signed intent is signed again without asking: S29 repairs the gate and completes the phase (R08).
func (service *pipelineService) runIntakeStep(ctx context.Context, run *pipelineRun) error {
	intent, err := service.loadOrInterviewIntent(ctx, run)
	if err != nil {
		return err
	}
	signRequest := requests.SignIntentRequest{SignedBy: requests.DefaultSignerName, Prompter: run.prompter}
	if intent.Signature == nil {
		shownFramework, approved, err := service.askToSignIntent(intent, run.prompter)
		if err != nil {
			return err
		}
		if !approved {
			// Not signing leaves intake running; the post-step check turns that into a pause.
			return nil
		}
		// The yes covers the framework the question named, but only a person's yes counts (D89, F1).
		if prompteradapters.AsksPerson(run.prompter) {
			signRequest.ConfirmedFramework = shownFramework
		}
	}
	_, err = service.dependencies.IntakeService.SignIntent(ctx, signRequest)
	return err
}

// loadOrInterviewIntent returns the saved intent, or runs the interview when there is none (never twice).
func (service *pipelineService) loadOrInterviewIntent(ctx context.Context, run *pipelineRun) (*intakemodels.IntentContract, error) {
	intent, err := service.dependencies.IntentService.GetIntent()
	var intentNotFoundError *intakeerrors.ErrIntentNotFound
	if err != nil && !errors.As(err, &intentNotFoundError) {
		return nil, err
	}
	if err == nil && intent != nil {
		return intent, nil
	}
	intakeRequest := requests.IntakeRequest{
		Goal:             run.goal,
		AnswersPath:      run.request.AnswersPath,
		AnswersFlagGiven: run.request.AnswersPath != "",
		UseDefaults:      run.request.UseDefaults,
	}
	return service.dependencies.IntakeService.RunIntake(ctx, intakeRequest, run.prompter)
}

// askToSignIntent asks the sign question (default no). It returns the framework the question named, and whether the
// answer was exactly yes.
func (service *pipelineService) askToSignIntent(intent *intakemodels.IntentContract, prompter types.Prompter) (string, bool, error) {
	question := pipelineSignQuestion(intent)
	framework, isFromLogin, err := intake.FrameworkToSign(service.dependencies.FrameworkChangeService, intent)
	if err != nil {
		return "", false, err
	}
	question.Why = shared.FrameworkSignLine(framework, isFromLogin) + " · " + question.Why
	addSignQuestionComplexity(&question, service.dependencies.PhaseService)
	answer, err := prompter.Ask(question)
	if err != nil {
		return "", false, err
	}
	changed, err := service.applyPersonDifficultyAnswer(prompter, answer)
	if err != nil {
		return "", false, err
	}
	if changed {
		return framework, true, nil
	}
	return framework, pipelineSignAnswerIsYes(answer), nil
}

// addSignQuestionComplexity adds the current difficulty explanation to the sign question.
func addSignQuestionComplexity(question *sharedmodels.Question, phaseService types.PhaseService) {
	if phaseService == nil {
		return
	}
	state, stateError := phaseService.CurrentState()
	if stateError != nil || state == nil || state.Difficulty == nil {
		return
	}
	question.Why += "\n" + intake.FormatComplexity(state.Difficulty)
}

// applyPersonDifficultyAnswer saves a "use N" answer from a person and reports whether it signed the intent.
func (service *pipelineService) applyPersonDifficultyAnswer(prompter types.Prompter, answer sharedmodels.Answer) (bool, error) {
	if !prompteradapters.AsksPerson(prompter) {
		return false, nil
	}
	number, isChange := intake.ParseUseDifficulty(answer.Values)
	if !isChange {
		return false, nil
	}
	if service.dependencies.PhaseService != nil {
		if err := intake.SetUserDifficulty(service.dependencies.PhaseService, number); err != nil {
			return false, err
		}
	}
	return true, nil
}

// pipelineSignQuestion builds the one confirm question the pipeline asks itself (§4.5).
func pipelineSignQuestion(intent *intakemodels.IntentContract) sharedmodels.Question {
	return sharedmodels.Question{
		ID:          PipelineSignQuestionID,
		Kind:        sharedmodels.QuestionKindConfirm,
		Text:        pipelineSignQuestionPrompt,
		Why:         fmt.Sprintf(pipelineSignQuestionWhyFormat, len(intent.SuccessCriteria), intent.Autonomy, intent.Trigger.Type),
		Default:     sharedmodels.ConfirmAnswerNo,
		Recommended: sharedmodels.ConfirmAnswerYes,
	}
}

// runResearchStep runs the research phase: facets, quote checks, gap analysis and the gap decisions (R10).
// forge research first forgets the old facets and re-analyses the gaps (R11).
func (service *pipelineService) runResearchStep(ctx context.Context, run *pipelineRun) error {
	// 1. Compare the framework again (config.json may have changed during the run), then make sure it has a Python to
	//    run on, before anything is spent, forgotten or marked stale.
	if err := intake.CheckFramework(ctx, service.dependencies.FrameworkChangeService, nil); err != nil {
		return err
	}
	if err := research.GuardResearchCanStart(ctx, service.dependencies.ProductPythonGuard, service.dependencies.IntentService, run.prompter); err != nil {
		return err
	}
	// 2. Start (or resume) research. Restarting a passed research marks the later phases stale.
	if err := service.dependencies.PhaseService.StartPhase(sharedmodels.PhaseResearch); err != nil {
		return err
	}
	// 3. forge research starts from scratch.
	startFromScratch := run.request.Mode == pipelinemodels.PipelineModeResearch
	if startFromScratch {
		if err := service.dependencies.ResearchFacetService.ResetFacets(); err != nil {
			return err
		}
	}
	// 4. Run the research facets on the intent.
	intent, err := service.dependencies.IntentService.GetIntent()
	if err != nil {
		return err
	}
	researchContext := shared.WithPrompter(shared.WithPersonRequest(ctx, prompteradapters.AsksPerson(run.prompter)), run.prompter)
	if err := research.RunFocusedOrFacets(researchContext,
		service.dependencies.FocusedResearcherService, service.dependencies.ResearchFacetService, intent); err != nil {
		return err
	}
	// 5. Check the quote of every claim not verified yet, also those a crash left behind (D11).
	if err := service.verifyUnverifiedClaims(ctx); err != nil {
		return err
	}
	// 6. Compare with the reference workflow, then let the user decide the gaps.
	if _, err := service.dependencies.GapService.LoadOrAnalyzeGaps(ctx, startFromScratch); err != nil {
		return err
	}
	return service.decideGapsUnlessResearchPassed(run)
}

// verifyUnverifiedClaims sends every claim with a blank or unverified status to the quote verifier, and makes
// no call when there is none.
func (service *pipelineService) verifyUnverifiedClaims(ctx context.Context) error {
	claims, err := service.dependencies.ResearchRepository.FindClaims()
	if err != nil {
		return err
	}
	unverifiedClaims := []researchmodels.Claim{}
	for _, claim := range claims {
		if claim.Status == "" || claim.Status == researchmodels.ClaimStatusUnverified {
			unverifiedClaims = append(unverifiedClaims, claim)
		}
	}
	if len(unverifiedClaims) == 0 {
		return nil
	}
	_, err = service.dependencies.QuoteVerifierService.VerifyClaims(ctx, unverifiedClaims)
	return err
}

// decideGapsUnlessResearchPassed asks the gap decisions, unless research already passed: S37 would refuse a
// second decision with ErrGapsAlreadyDecided (E33).
func (service *pipelineService) decideGapsUnlessResearchPassed(run *pipelineRun) error {
	state, err := service.dependencies.PhaseService.CurrentState()
	if err != nil {
		return err
	}
	if pipelinePhaseStatus(state, sharedmodels.PhaseResearch) == sharedmodels.PhaseStatusPassed {
		return nil
	}
	return service.dependencies.GapService.DecideGaps(run.prompter)
}

// runDesignStep proposes one variant and lets the user accept, change or ask for alternatives through the prompter.
func (service *pipelineService) runDesignStep(ctx context.Context, run *pipelineRun) error {
	_, err := service.dependencies.DesignService.RunDesign(ctx, pipelineDesignVariantCount, run.prompter)
	return err
}

// runBuildStep builds the workflow from the picked spec. It first asks, once per project, whether the packages of a
// Python product may be installed; after a no the build stops with "built, not run". The framework is
// compared again first, so a config.json edited during the run never installs packages for the wrong framework.
func (service *pipelineService) runBuildStep(ctx context.Context, run *pipelineRun) error {
	if err := intake.CheckFramework(ctx, service.dependencies.FrameworkChangeService, nil); err != nil {
		return err
	}
	state, err := service.dependencies.PhaseService.CurrentState()
	if err != nil {
		return err
	}
	if err := shared.GuardPhaseCanStart(state, sharedmodels.PhaseBuild); err != nil {
		return err
	}
	if err := build.AskBeforeBuild(ctx, service.dependencies.ProductEnvironmentService, service.dependencies.IntentService, run.prompter); err != nil {
		return err
	}
	_, err = service.dependencies.BuildService.Build(ctx)
	return err
}

// waitForFilledSecrets pauses the run before verify and simulate while a secret the spec needs has no value in
// .env or the shell (feature 006). Forge never asks for a secret: the user fills .env and runs forge resume.
// An unattended run (forge exec) still gets the files written, but does not pause: nobody is there to fill them.
func (service *pipelineService) waitForFilledSecrets(run *pipelineRun, phase sharedmodels.ProjectPhase) error {
	if service.dependencies.SecretEnvFileService == nil {
		return nil
	}
	// Writing the files here too means a project built before .env existed still gets the names to fill in.
	secretFiles, err := service.dependencies.SecretEnvFileService.PrepareSecretEnvFiles()
	if err != nil {
		return err
	}
	if run.request.SkipSecretsWait {
		return nil
	}
	return GuardSecretsFilled(phase, secretFiles.MissingNames)
}

// runVerifyStep verifies the build and lets the fix loop repair it within its own budget (D13).
func (service *pipelineService) runVerifyStep(ctx context.Context) error {
	_, _, err := service.dependencies.FixLoopService.VerifyUntilGreen(ctx, requests.VerifyRequest{})
	return err
}

// runSimulateStep simulates a week with faults on, then asks the user to accept samples of that simulation.
func (service *pipelineService) runSimulateStep(ctx context.Context, run *pipelineRun) error {
	simulateRequest := requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: true, Seed: simulate.DefaultSimulationSeed}
	simulationRun, err := service.dependencies.SimulationService.SimulatePhase(ctx, simulateRequest)
	if err != nil {
		return err
	}
	simulationRunID := ""
	if simulationRun != nil {
		simulationRunID = simulationRun.RunID
	}
	_, err = service.dependencies.AcceptanceService.CollectAcceptance(ctx, simulationRunID, run.prompter)
	return err
}

// stopWhenCancelled ends the run before a step when the user pressed Ctrl-C (R17).
func (service *pipelineService) stopWhenCancelled(ctx context.Context, run *pipelineRun, phase sharedmodels.ProjectPhase) error {
	if ctx.Err() == nil {
		return nil
	}
	cancelledError := pipelineerrors.NewErrPipelineCancelled(string(phase))
	total := pipelineCost{knownUSD: run.result.TotalCostUSD, unknownTokens: run.result.TotalUnknownCostTokens,
		codexCalls: run.result.TotalCodexCalls, codexTokens: run.result.TotalCodexTokens, quality: run.result.CostQuality}
	service.emitStepEvent(run, pipelineEndedStepData(phase, total, total, cancelledError))
	return cancelledError
}

// endPipelineStep reports how one step ended: passed, paused (exit 5) or stopped with the error's own exit code.
func (service *pipelineService) endPipelineStep(run *pipelineRun, phase sharedmodels.ProjectPhase, costBefore pipelineCost, costAfter pipelineCost, outcome error) error {
	service.emitStepEvent(run, pipelineEndedStepData(phase, costBefore, costAfter, outcome))
	return outcome
}

// endPipelineRun logs the error that ended the run, fills the result and returns both. The error itself is
// returned unchanged, so `forge new` exits with the phase's own code (D04).
func (service *pipelineService) endPipelineRun(run *pipelineRun, err error) (pipelinemodels.PipelineResult, error) {
	var pausedError *pipelineerrors.ErrPipelinePaused
	if errors.As(err, &pausedError) {
		// A pause waits for the user at a gate: that is expected, so it is not logged as a failure.
		service.dependencies.Logger.Info("pipeline run paused", "run_id", run.result.RunID, "phase", run.result.LastPhase, "reason", err)
		run.result.Status = pipelinemodels.PipelineStatusPaused
	} else {
		service.dependencies.Logger.Error("pipeline run ended early", "run_id", run.result.RunID, "phase", run.result.LastPhase, "error", err)
		run.result.Status = pipelinemodels.PipelineStatusStopped
	}
	run.result.FinishedAt = service.dependencies.Clock()
	return run.result, err
}

// emitPipelineFinished reports a run that walked every planned phase: finished with the deploy hint, or
// stopped_after when StopAfter or forge research ended it early.
func (service *pipelineService) emitPipelineFinished(run *pipelineRun, plan pipelinePlan) {
	data := pipelinemodels.PipelineStepData{
		Step:                   pipelineStepNumber(plan.lastPhase),
		StepCount:              len(pipelinemodels.PipelineStepPhases()),
		Phase:                  string(plan.lastPhase),
		Status:                 string(plan.endStatus),
		TotalCostUSD:           run.result.TotalCostUSD,
		TotalUnknownCostTokens: run.result.TotalUnknownCostTokens,
		TotalCodexCalls:        run.result.TotalCodexCalls,
		TotalCodexTokens:       run.result.TotalCodexTokens,
		CostQuality:            run.result.CostQuality,
	}
	if len(run.result.Steps) > 0 {
		lastStep := run.result.Steps[len(run.result.Steps)-1]
		data.PhaseCostUSD = lastStep.PhaseCostUSD
		data.PhaseUnknownCostTokens = lastStep.PhaseUnknownCostTokens
		data.PhaseHasUnknownCost = lastStep.PhaseHasUnknownCost
		data.PhaseCodexCalls = lastStep.PhaseCodexCalls
		data.PhaseCodexTokens = lastStep.PhaseCodexTokens
	}
	if plan.endStatus == pipelinemodels.PipelineStatusFinished {
		data.Hint = pipelineFinishedHint
	}
	run.result.Status = plan.endStatus
	run.result.LastPhase = plan.lastPhase
	run.result.FinishedAt = service.dependencies.Clock()
	service.emitPipelineEvent(run, pipelinemodels.PipelineEventTypeFinished, data)
}

// emitStepEvent sends one pipeline_step event and keeps it in the result.
func (service *pipelineService) emitStepEvent(run *pipelineRun, data pipelinemodels.PipelineStepData) {
	run.result.Steps = append(run.result.Steps, data)
	run.result.LastPhase = sharedmodels.ProjectPhase(data.Phase)
	service.emitPipelineEvent(run, pipelinemodels.PipelineEventTypeStep, data)
}

// emitPhaseChanged sends one S07 phase_changed event when the step moved its phase to another status (R27).
// When the state could not be read, the change is unknown: it logs a warning and sends nothing.
func (service *pipelineService) emitPhaseChanged(run *pipelineRun, phase sharedmodels.ProjectPhase, stateBefore *sharedmodels.ProjectState, stateAfter *sharedmodels.ProjectState, stateError error) {
	if stateError != nil {
		service.dependencies.Logger.Warn("could not read the project state after a step", "phase", phase, "error", stateError)
		return
	}
	statusAfter := pipelinePhaseStatus(stateAfter, phase)
	if statusAfter == pipelinePhaseStatus(stateBefore, phase) {
		return
	}
	service.emitPipelineEvent(run, eventadapters.EventTypePhaseChanged, types.PhaseChangedData{Phase: string(phase), Status: string(statusAfter)})
}

// emitPipelineEvent sends one event to the caller's sink and to the event log. A failing receiver is logged and
// ignored: state.json is the record, events are only a view of it (D14).
func (service *pipelineService) emitPipelineEvent(run *pipelineRun, eventType string, data any) {
	encodedData, err := json.Marshal(data)
	if err != nil {
		service.dependencies.Logger.Warn("could not encode a pipeline event", "type", eventType, "error", err)
		return
	}
	event := types.Event{At: service.dependencies.Clock(), RunID: run.result.RunID, Type: eventType, Data: encodedData, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
	if err := run.sink.Emit(event); err != nil {
		service.dependencies.Logger.Warn("could not send a pipeline event to the caller", "type", eventType, "error", err)
	}
	if service.dependencies.EventLog == nil {
		return
	}
	if err := service.dependencies.EventLog.Emit(event); err != nil {
		service.dependencies.Logger.Warn("could not write a pipeline event to the event log", "type", eventType, "error", err)
	}
}

// pipelineStepData builds the data of one pipeline_step event. The phase cost is never negative.
func pipelineStepData(phase sharedmodels.ProjectPhase, status pipelinemodels.PipelineStepStatus, costBefore pipelineCost, costAfter pipelineCost) pipelinemodels.PipelineStepData {
	return pipelinemodels.PipelineStepData{
		Step:                   pipelineStepNumber(phase),
		StepCount:              len(pipelinemodels.PipelineStepPhases()),
		Phase:                  string(phase),
		Status:                 string(status),
		PhaseCostUSD:           max(0, costAfter.knownUSD-costBefore.knownUSD),
		TotalCostUSD:           costAfter.knownUSD,
		PhaseUnknownCostTokens: max(0, costAfter.unknownTokens-costBefore.unknownTokens),
		TotalUnknownCostTokens: costAfter.unknownTokens,
		PhaseHasUnknownCost:    costAfter.unknownRuns > costBefore.unknownRuns,
		PhaseCodexCalls:        max(0, costAfter.codexCalls-costBefore.codexCalls),
		PhaseCodexTokens:       max(0, costAfter.codexTokens-costBefore.codexTokens),
		TotalCodexCalls:        costAfter.codexCalls,
		TotalCodexTokens:       costAfter.codexTokens,
		CostQuality:            costAfter.quality,
	}
}

// pipelineEndedStepData builds the end event of a step: passed with no error, paused with the resume hint for
// ErrPipelinePaused, otherwise stopped with the error's message, exit code and error code.
func pipelineEndedStepData(phase sharedmodels.ProjectPhase, costBefore pipelineCost, costAfter pipelineCost, outcome error) pipelinemodels.PipelineStepData {
	if outcome == nil {
		return pipelineStepData(phase, pipelinemodels.PipelineStepStatusPassed, costBefore, costAfter)
	}
	data := pipelineStepData(phase, pipelinemodels.PipelineStepStatusStopped, costBefore, costAfter)
	var pausedError *pipelineerrors.ErrPipelinePaused
	if errors.As(outcome, &pausedError) {
		data.Status = string(pipelinemodels.PipelineStepStatusPaused)
		data.Hint = pausedError.Hint
	} else {
		data.Message = outcome.Error()
	}
	data.ExitCode = sharederrors.ExitCodeFor(outcome)
	var errorCoder types.ErrorCoder
	if errors.As(outcome, &errorCoder) {
		data.ErrorCode = errorCoder.ErrorCode()
	}
	return data
}

// pipelineCost is a build cost: the known dollars, and the tokens whose price is unknown.
type pipelineCost struct {
	knownUSD      float64
	unknownTokens int
	unknownRuns   int
	codexCalls    int // Codex has no price, so its calls are counted next to the costs
	codexTokens   int
	quality       sharedmodels.CostQuality
}

// recordTotalCost keeps the project's cost so far in the run's result.
func (run *pipelineRun) recordTotalCost(cost pipelineCost) {
	run.result.TotalCostUSD = cost.knownUSD
	run.result.TotalUnknownCostTokens = cost.unknownTokens
	run.result.TotalCodexCalls = cost.codexCalls
	run.result.TotalCodexTokens = cost.codexTokens
	run.result.CostQuality = cost.quality
}

// pipelineTotalCost returns the project's build cost so far, nothing without a state (D07).
func pipelineTotalCost(state *sharedmodels.ProjectState) pipelineCost {
	if state == nil {
		return pipelineCost{}
	}
	return pipelineCost{knownUSD: state.BuildCostUSD, unknownTokens: state.UnknownCostTokens, unknownRuns: state.UnknownCostRuns,
		codexCalls: state.CodexCalls, codexTokens: state.CodexTokens, quality: state.CostQuality}
}

// pipelineSavedGoal returns the goal saved in state.json, "" without a state.
func pipelineSavedGoal(state *sharedmodels.ProjectState) string {
	if state == nil {
		return ""
	}
	return state.Goal
}
