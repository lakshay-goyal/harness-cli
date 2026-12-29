package verify

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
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

// UseConfiguredFixTries means "take the tries from FixLoopSettings.Budget".
const UseConfiguredFixTries = -1

// Fixed values of the fix loop.
const (
	fixSpecPathForDefault          = "" // GetSpec("") loads the project's spec.yaml
	fixAuditKindLoopBlocked        = "fix_loop_blocked"
	fixLoopAction                  = "the verify fix loop"
	fixAuditDetailPrefix           = "fix budget spent: see "
	fixRaiseThinkingQuestionID     = "verify.raise_thinking"
	fixRaiseThinkingQuestionFormat = "Raise the thinking from %d to %d?"
	fixRaiseThinkingWhy            = "Two repairs failed. Raising the difficulty lets the builder think longer on the next repair. Say no to keep the current level."
	fixRaiseAfterFailedTries       = 2
	fixMaxDifficultyNumber         = 5
)

// How one try ended, as the loop needs to know it.
const (
	fixTryEndContinue = "continue" // the try is counted; go round again with the newest report
	fixTryEndRepaired = "repaired" // the original request passed
	fixTryEndRepeated = "repeated" // the builder repeated a body; stop
)

type fixLoopService struct {
	verifyService           types.VerifyService
	phaseService            types.PhaseService
	phaseRuns               types.PhaseRunReporter // nil without events
	specService             types.SpecService
	intentService           types.IntentService
	profileService          types.ProfileService
	coreAdapter             types.CoreAdapter
	eventSink               types.EventSink
	projectFileStore        types.FileStore
	blockedReportRepository types.BlockedReportRepository
	deploymentRepository    types.DeploymentRepository
	clock                   func() time.Time
	randomSource            io.Reader
	logger                  *slog.Logger
	configService           types.ProjectConfigService
	settings                types.FixLoopSettings
}

// NewFixLoopService returns ErrFixMisconfigured naming the first nil dependency or a bad setting.
func NewFixLoopService(dependencies types.FixLoopDependencies, settings types.FixLoopSettings) (types.FixLoopService, error) {
	if err := guardFixLoopWiring(dependencies, settings); err != nil {
		return nil, err
	}
	return &fixLoopService{
		verifyService:           dependencies.VerifyService,
		phaseService:            dependencies.PhaseService,
		phaseRuns:               dependencies.PhaseRuns,
		specService:             dependencies.SpecService,
		intentService:           dependencies.IntentService,
		profileService:          dependencies.ProfileService,
		coreAdapter:             dependencies.CoreAdapter,
		eventSink:               dependencies.EventSink,
		projectFileStore:        dependencies.ProjectFileStore,
		blockedReportRepository: dependencies.BlockedReportRepository,
		deploymentRepository:    dependencies.DeploymentRepository,
		clock:                   dependencies.Clock,
		randomSource:            dependencies.RandomSource,
		logger:                  dependencies.Logger,
		configService:           dependencies.ConfigService,
		settings:                settings,
	}, nil
}

// fixLoopRun is the state of one loop: what was loaded once, the newest verify run and what has been spent.
type fixLoopRun struct {
	request         requests.VerifyRequest // the original request, never changed
	prompter        types.Prompter
	budget          types.FixBudget
	usage           types.FixBudgetUsage
	latest          types.VerifyOutcome // the newest verify run
	attempts        []verifymodels.FixAttempt
	triedBodyHashes map[string][]string // per node: the starting body and every body tried (R14)
	answerProblem   string              // the last invalid answer's problem, "" after a valid answer
	spec            *designmodels.WorkflowSpec
	specHash        string // the hash of the whole design, for the blocked report only
	intent          *intakemodels.IntentContract
	profile         *sharedmodels.AgentProfile
	systemPrompt    string
	writer          *build.NodeBodyWriter
	raiseAsked      bool
	strongerAsked   bool
	strongerModel   string
}

// VerifyUntilGreen runs RunFixLoop with the configured tries and returns the last report, the blocked report
// (nil when none) and the error.
func (service *fixLoopService) VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, *verifymodels.BlockedReport, error) {
	outcome, err := service.RunFixLoop(ctx, types.FixLoopRequest{Verify: request, MaxTries: UseConfiguredFixTries})
	return outcome.Verify.Report, outcome.Blocked, err
}

// RunFixLoop runs verify once and, while it fails, lets the builder repair the lowest failing node, writes the new
// body and verifies again. It ends when the original request passes, or with a blocked report when the tries or
// tokens are spent, the builder repeats itself, or nothing can be repaired.
func (service *fixLoopService) RunFixLoop(ctx context.Context, request types.FixLoopRequest) (types.FixLoopOutcome, error) {
	// 1. Check the verify request's shape and the tries value.
	if err := ValidateFixLoopRequest(request); err != nil {
		return types.FixLoopOutcome{}, err
	}
	loop := service.newFixLoopRun(request)

	// 2. The repairs belong to verify: in the events the phase stays open until the loop ends (D102).
	if service.phaseRuns != nil {
		service.phaseRuns.KeepPhaseOpen(sharedmodels.PhaseVerify)
		defer service.phaseRuns.EndKeptPhase(ctx)
	}

	// 3. Run verify once with the request unchanged; an infrastructure error re-runs without using a try.
	verifyError := service.fixRunVerify(ctx, loop, loop.request)

	// 4. A pass, a blocked verdict, any other error, zero tries or a fail without a report ends here unchanged.
	if !fixIsFailWithReport(verifyError, loop.latest.Report) || loop.budget.MaxTries == 0 {
		return loop.outcome(), verifyError
	}
	return service.runFixLoopRepairs(ctx, loop)
}

// runFixLoopRepairs checks the loop may repair this project, loads its inputs and runs repair rounds.
func (service *fixLoopService) runFixLoopRepairs(ctx context.Context, loop *fixLoopRun) (types.FixLoopOutcome, error) {
	// 5. Never rewrite the node files of a canary or live deployment; forge update repairs in a workspace.
	if err := shared.GuardNoActiveDeployment(service.deploymentRepository, service.logger, fixLoopAction); err != nil {
		return loop.outcome(), err
	}

	// 6. Load the spec, the intent, the builder profile, its system prompt and the body writer once.
	if err := service.fixLoadInputs(loop); err != nil {
		return loop.outcome(), err
	}

	// 6b. The fix loop repairs TypeScript node bodies (typescript and agent-sdk); other frameworks get a blocked report.
	if framework, frameworkErr := intake.FrameworkOf(loop.intent); frameworkErr != nil || (framework != intakemodels.FrameworkTypeScript && framework != intakemodels.FrameworkAgentSDK) {
		target, _, _ := PickFixTarget(loop.latest.Report, loop.spec, loop.intent)
		outcome, err := service.fixSaveBlocked(loop, verifymodels.BlockedStopNotFixable, target,
			"the verify fix loop repairs TypeScript projects only (typescript and agent-sdk); framework "+framework+" is not supported")
		return outcome, err
	}

	// 7. Go round until a round ends the loop.
	for {
		outcome, isFinished, err := service.fixRunRound(ctx, loop)
		if isFinished {
			return outcome, err
		}
	}
}

// fixRunRound is one round of the loop: pick a node, check the budget, repair it and verify again.
// isFinished is true when the loop ends with the returned outcome and error.
func (service *fixLoopService) fixRunRound(ctx context.Context, loop *fixLoopRun) (outcome types.FixLoopOutcome, isFinished bool, err error) {
	// 8. Stop before the next step when the user cancelled, even if the last verify run still finished (R22).
	if ctx.Err() != nil {
		return loop.outcome(), true, verifyerrors.NewErrVerificationCancelled(ctx.Err())
	}

	// 9. Pick the node to repair from the newest report; block at once when nothing can be repaired.
	target, fixable, notFixableReason := PickFixTarget(loop.latest.Report, loop.spec, loop.intent)
	if !fixable {
		outcome, err = service.fixSaveBlocked(loop, verifymodels.BlockedStopNotFixable, target, notFixableReason)
		return outcome, true, err
	}

	// 10. Block when the tries or the tokens are spent.
	allowed, stopReason := FixTryAllowed(loop.budget, loop.usage)
	if !allowed {
		outcome, err = service.fixSaveBlocked(loop, stopReason, target, "")
		return outcome, true, err
	}

	// 11. Let the builder repair the node, write the new body and verify again.
	tryEnd, err := service.fixRunTry(ctx, loop, target)
	if err != nil {
		return loop.outcome(), true, err
	}

	// 12. Stop when the original request passed or the builder repeated a body; otherwise go round again.
	return service.finishFixRound(loop, target, tryEnd)
}

// finishFixRound ends the loop after a try passed or repeated, and asks for more thinking after two failures.
func (service *fixLoopService) finishFixRound(loop *fixLoopRun, target types.FixTarget, tryEnd string) (types.FixLoopOutcome, bool, error) {
	if tryEnd == fixTryEndRepaired {
		return loop.outcome(), true, nil
	}
	if tryEnd == fixTryEndRepeated {
		outcome, err := service.fixSaveBlocked(loop, verifymodels.BlockedStopRepeatedFix, target, "")
		return outcome, true, err
	}
	if err := service.askAfterFailedTries(loop); err != nil {
		return loop.outcome(), true, err
	}
	return types.FixLoopOutcome{}, false, nil
}

// askAfterFailedTries asks once to raise thinking or use the stronger model after two failed tries.
func (service *fixLoopService) askAfterFailedTries(loop *fixLoopRun) error {
	if loop.usage.TriesUsed < fixRaiseAfterFailedTries {
		return nil
	}
	if err := service.fixAskStrongerModel(loop); err != nil {
		return err
	}
	if loop.raiseAsked {
		return nil
	}
	return service.fixAskToRaiseThinking(loop)
}

// fixAskStrongerModel asks once after two failed repairs to use the stronger model, only when it passed the S08
// bench pass table. A yes is recorded in config.json; a headless run needs the explicit setting and a recorded yes.
func (service *fixLoopService) fixAskStrongerModel(loop *fixLoopRun) error {
	if loop.strongerAsked || service.configService == nil {
		return nil
	}
	loop.strongerAsked = true
	config, suggestion, ok := service.strongerModelChoice()
	if !ok {
		return nil
	}
	if !prompteradapters.AsksPerson(loop.prompter) {
		if shared.StrongerModelAllowed(config, true, os.Getenv) {
			loop.strongerModel = suggestion
		}
		return nil
	}
	if shared.StrongerModelAllowed(config, false, nil) {
		loop.strongerModel = suggestion
		return nil
	}
	question := strongerModelQuestion(suggestion)
	if !askStrongerModel(loop.prompter, question) {
		return nil
	}
	if err := service.configService.RecordDecision(sharedmodels.ConfigDecision{
		ID: shared.StrongerModelDecisionID, Slot: "confirm", Question: question.Text, Values: []string{sharedmodels.ConfirmAnswerYes},
	}); err != nil {
		return err
	}
	loop.strongerModel = suggestion
	return nil
}

// strongerModelChoice loads the config and bench table and returns the bench-passing stronger model suggestion.
func (service *fixLoopService) strongerModelChoice() (*sharedmodels.ProjectConfig, string, bool) {
	config, err := service.configService.LoadConfig()
	if err != nil || config == nil {
		return nil, "", false
	}
	table, err := shared.LoadBenchPassTable(service.projectFileStore)
	if err != nil {
		return nil, "", false
	}
	suggestion := shared.StrongerModelSuggestion(config, table)
	return config, suggestion, suggestion != ""
}

// strongerModelQuestion builds the question offering the bench-passing stronger model.
func strongerModelQuestion(suggestion string) sharedmodels.Question {
	return sharedmodels.Question{
		ID: shared.StrongerModelDecisionID, Kind: sharedmodels.QuestionKindConfirm,
		Text:    "Two repairs failed. Use the stronger model " + suggestion + " for the next repair?",
		Why:     "The stronger model passed the bench and is used only after two failed repairs with your yes.",
		Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerNo,
	}
}

// askStrongerModel asks the question and reports whether the person said yes; a prompt error counts as no.
func askStrongerModel(prompter types.Prompter, question sharedmodels.Question) bool {
	answer, err := prompter.Ask(question)
	return err == nil && isConfirmRaiseThinkingAnswer(answer)
}

// fixAskToRaiseThinking asks the person once after two failed repairs whether to raise thinking one level.
// Only a person's explicit yes raises; no answer, no person or a no keeps the saved number.
func (service *fixLoopService) fixAskToRaiseThinking(loop *fixLoopRun) error {
	if !shouldAskToRaiseThinking(loop) {
		return nil
	}
	loop.raiseAsked = true
	state, err := service.phaseService.CurrentState()
	if err != nil {
		service.logger.Warn("reading the difficulty for the fix loop failed", "error", err)
		return nil
	}
	number := shared.ThinkingNumberForState(state)
	if number >= fixMaxDifficultyNumber {
		return nil
	}
	question := sharedmodels.Question{
		ID: fixRaiseThinkingQuestionID, Kind: sharedmodels.QuestionKindConfirm,
		Text: fmt.Sprintf(fixRaiseThinkingQuestionFormat, number, number+1),
		Why:  fixRaiseThinkingWhy, Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerNo,
	}
	answer, err := loop.prompter.Ask(question)
	var inputClosedError *sharederrors.ErrPromptInputClosed
	if errors.As(err, &inputClosedError) {
		return nil
	}
	if err != nil {
		return err
	}
	if !isConfirmRaiseThinkingAnswer(answer) {
		return nil
	}
	if err := intake.SetUserDifficulty(service.phaseService, number+1); err != nil {
		return err
	}
	service.logger.Info("thinking raised after two failed repairs", "from", number, "to", number+1)
	return nil
}

// shouldAskToRaiseThinking reports whether this repair loop can ask a person about raising thinking.
func shouldAskToRaiseThinking(loop *fixLoopRun) bool {
	return !loop.raiseAsked && loop.prompter != nil && prompteradapters.AsksPerson(loop.prompter)
}

// isConfirmRaiseThinkingAnswer reports whether the answer is exactly yes.
func isConfirmRaiseThinkingAnswer(answer sharedmodels.Answer) bool {
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes
}

// newFixLoopRun starts the loop state with the tries of the request (or the settings) and the token budget.
func (service *fixLoopService) newFixLoopRun(request types.FixLoopRequest) *fixLoopRun {
	budget := service.settings.Budget
	if request.MaxTries != UseConfiguredFixTries {
		budget.MaxTries = request.MaxTries
	}
	return &fixLoopRun{request: request.Verify, prompter: request.Prompter, budget: budget, triedBodyHashes: map[string][]string{}}
}

// outcome is what the loop returns when it ends without a blocked report.
func (loop *fixLoopRun) outcome() types.FixLoopOutcome {
	return types.FixLoopOutcome{
		Verify:      loop.latest,
		TriesUsed:   loop.usage.TriesUsed,
		MaxTries:    loop.budget.MaxTries,
		TokensUsed:  loop.usage.TokensUsed,
		TokenBudget: loop.budget.TokenBudget,
	}
}

// fixRunVerify runs one verify request and keeps its outcome as the newest. An infrastructure error runs the same
// request again without using a try, while the loop's FixInfraRetryLimit lasts; then the error comes back (R04).
func (service *fixLoopService) fixRunVerify(ctx context.Context, loop *fixLoopRun, request requests.VerifyRequest) error {
	for {
		outcome, err := service.verifyService.RunVerification(ctx, request)
		loop.latest = outcome
		if !fixIsInfrastructureError(err) || loop.usage.InfraReruns >= FixInfraRetryLimit {
			return err
		}
		loop.usage.InfraReruns++
	}
}

// fixLoadInputs loads the spec and its hash, the intent, the builder profile and its system prompt, and builds the
// writer on the profile's allowlist. Every error is logged and passes through unchanged (R23).
func (service *fixLoopService) fixLoadInputs(loop *fixLoopRun) error {
	spec, err := service.specService.GetSpec(fixSpecPathForDefault)
	if err != nil {
		service.logger.Error("loading the spec for the fix loop failed", "error", err)
		return err
	}
	specHash, err := service.specService.SpecHash(spec)
	if err != nil {
		service.logger.Error("hashing the spec for the fix loop failed", "error", err)
		return err
	}
	intent, err := service.intentService.GetIntent()
	if err != nil {
		service.logger.Error("loading the intent for the fix loop failed", "error", err)
		return err
	}
	profile, err := service.profileService.GetProfile(sharedmodels.ProfileBuilder)
	if err != nil {
		service.logger.Error("loading the builder profile for the fix loop failed", "error", err)
		return err
	}
	systemPrompt, err := service.profileService.GetSystemPrompt(*profile)
	if err != nil {
		service.logger.Error("loading the builder system prompt for the fix loop failed", "error", err)
		return err
	}
	loop.spec, loop.specHash, loop.intent = spec, specHash, intent
	loop.profile, loop.systemPrompt = profile, systemPrompt
	loop.writer = fixLoopWriterFor(service.projectFileStore, profile.WriteAllowlist, intent)
	return nil
}

// fixLoopWriterFor picks the node-body writer of the framework: Agent SDK lives under exports/agent-sdk,
// while TypeScript lives at the project root.
func fixLoopWriterFor(projectFileStore types.FileStore, writeAllowlist []string, intent *intakemodels.IntentContract) *build.NodeBodyWriter {
	if framework, err := intake.FrameworkOf(intent); err == nil && framework == intakemodels.FrameworkAgentSDK {
		return build.NewPrefixedNodeBodyWriter(projectFileStore, writeAllowlist, compiletarget.ExportDirectoryOf(framework))
	}
	return build.NewNodeBodyWriter(projectFileStore, writeAllowlist)
}

// fixRunTry is one try on the target: ask the builder, judge its answer, write it and verify again.
func (service *fixLoopService) fixRunTry(ctx context.Context, loop *fixLoopRun, target types.FixTarget) (string, error) {
	// 1. Read the node's current body and prompt. They count as tried, so an echo of them is a repeated fix (R14).
	node, _ := fixFindSpecNode(loop.spec, target.NodeID)
	nodeHash := build.NodeSpecHash(loop.spec, node) // the mark of a build, so the next build reuses the repaired body
	currentBody, currentPrompt, err := service.fixReadCurrentFiles(loop, node, nodeHash)
	if err != nil {
		return "", err
	}
	hashBefore := FixBodyHash(fixBodyWithoutMarker(currentBody, node.ID, nodeHash), currentPrompt)
	loop.rememberTriedBody(node.ID, hashBefore)

	// 2. Ask the builder. A run that could not happen is sent again without using a try (R13).
	tokensBefore := loop.usage.TokensUsed
	runResult, runID, err := service.fixRunBuilder(ctx, loop, target, node, currentBody, currentPrompt)
	if err != nil {
		return "", err
	}
	loop.usage.TriesUsed++
	attempt := fixNewAttempt(loop.usage.TriesUsed, target, runID, loop.usage.TokensUsed-tokensBefore, hashBefore)

	// 3. A turn or budget stop counts the try and writes nothing (R12).
	if stopOutcome := fixBuilderStopOutcome(runResult); stopOutcome != "" {
		return service.fixRecordUnwrittenTry(loop, attempt, stopOutcome)
	}

	// 4. Read the answer. Its problem goes to the next try's prompt, and a good answer clears the old one (R11).
	output, answerProblem := fixReadBuilderAnswer(runResult, node, nodeHash, loop.intent)
	loop.answerProblem = answerProblem
	if answerProblem != "" {
		attempt.Problem = answerProblem
		return service.fixRecordUnwrittenTry(loop, attempt, verifymodels.FixOutcomeInvalidAnswer)
	}

	// 5. A body the node already had or was given stops the loop without writing (R14).
	if loop.hasTriedBody(node.ID, FixBodyHash(output.BodyTS, output.PromptMD)) {
		return service.fixRecordUnwrittenTry(loop, attempt, verifymodels.FixOutcomeRepeatedFix)
	}

	// 6. Write the new body and verify again (R15, R16).
	attempt.Diff = fixDiffSummary(fixBodyWithoutMarker(currentBody, node.ID, nodeHash), currentPrompt, output)
	return service.fixWriteAndReverify(ctx, loop, target, node, nodeHash, output, attempt)
}

// fixReadCurrentFiles reads the node's current body and, for llm nodes, its prompt.
func (service *fixLoopService) fixReadCurrentFiles(loop *fixLoopRun, node designmodels.SpecNode, nodeHash string) (string, string, error) {
	currentBody, _, err := loop.writer.CurrentBody(node.ID, nodeHash)
	if err != nil {
		service.logger.Error("reading the node's current body failed", "node_id", node.ID, "error", err)
		return "", "", err
	}
	currentPrompt, err := build.CurrentPromptOf(loop.writer, node)
	if err != nil {
		service.logger.Error("reading the node's current prompt failed", "node_id", node.ID, "error", err)
		return "", "", err
	}
	return currentBody, currentPrompt, nil
}

// rememberTriedBody adds a body hash to the node's history once.
func (loop *fixLoopRun) rememberTriedBody(nodeID string, bodyHash string) {
	if !loop.hasTriedBody(nodeID, bodyHash) {
		loop.triedBodyHashes[nodeID] = append(loop.triedBodyHashes[nodeID], bodyHash)
	}
}

// hasTriedBody says whether the node already had or was given this body.
func (loop *fixLoopRun) hasTriedBody(nodeID string, bodyHash string) bool {
	for _, triedHash := range loop.triedBodyHashes[nodeID] {
		if triedHash == bodyHash {
			return true
		}
	}
	return false
}

// fixRunBuilder sends the builder one request for the target (R09) and adds the run's tokens (R10). A failed call or
// an "error" stop is sent again without using a try, sharing FixInfraRetryLimit (R13).
func (service *fixLoopService) fixRunBuilder(ctx context.Context, loop *fixLoopRun, target types.FixTarget, node designmodels.SpecNode, currentBody string, currentPrompt string) (types.AgentRunResult, string, error) {
	allowedPaths, err := loop.writer.PathsFor(node)
	if err != nil {
		service.logger.Error("the builder may not write the node's files", "node_id", node.ID, "error", err)
		return types.AgentRunResult{}, "", err
	}
	prompt := build.BuildNodePromptWithLogger(types.NodePromptInput{
		Node: node, Spec: loop.spec, Intent: loop.intent, CurrentBody: currentBody, CurrentPrompt: currentPrompt,
		EarlierFailures: append(FixEvidenceFor(target), FixAttemptNotes(loop.attempts)...), AnswerProblem: loop.answerProblem,
		Repair: true,
	}, service.logger)
	isFirstCall := true // a call that is sent again after a failure is the same repair
	for {
		runID, err := service.fixNewRunID(node.ID)
		if err != nil {
			return types.AgentRunResult{}, "", err
		}
		if isFirstCall {
			eventadapters.EmitRepair(service.eventSink, runID, fixRepairCause(target), loop.usage.TriesUsed+1)
			isFirstCall = false
		}
		runResult, runError := shared.RunModelCall(ctx, service.coreAdapter,
			service.fixBuilderRequest(loop, runID, prompt, allowedPaths), types.ModelRoleFixLoop,
			shared.ThinkingTaskSmallFunction, service.eventSink, service.clock, service.phaseService, service.logger)
		loop.usage.TokensUsed += runResult.Usage.InputTokens + runResult.Usage.OutputTokens
		if fixBuilderCancelled(ctx, runResult, runError) {
			return types.AgentRunResult{}, "", verifyerrors.NewErrVerificationCancelled(fixCancelCause(ctx))
		}
		failure := fixBuilderFailure(runResult, runError)
		if failure == nil {
			return runResult, runID, nil
		}
		if loop.usage.InfraReruns >= FixInfraRetryLimit {
			service.logger.Error("the builder could not run for the fix loop", "node_id", node.ID, "run_id", runID, "error", failure)
			return types.AgentRunResult{}, "", verifyerrors.NewErrFixBuilderUnavailable(node.ID, failure)
		}
		loop.usage.InfraReruns++
	}
}

// fixRepairCause names the failing layer and node, and the first failure when there is one.
func fixRepairCause(target types.FixTarget) string {
	cause := target.Layer + " failed for node " + target.NodeID
	if len(target.Failures) == 0 {
		return cause
	}
	return cause + ": " + target.Failures[0].Message
}

// fixNewRunID makes "run-<UTC yyyymmddThhmmss>-<6 hex>" from the clock and the random source (06-contracts §8).
// A random source that fails is S46's ErrPreparingBuild (exit 1): the builder never ran, so it is not "unavailable".
func (service *fixLoopService) fixNewRunID(nodeID string) (string, error) {
	randomBytes := make([]byte, build.BuildRunIDRandomByteCount)
	if _, err := io.ReadFull(service.randomSource, randomBytes); err != nil {
		service.logger.Error("making a builder run id failed", "node_id", nodeID, "error", err)
		return "", builderrors.NewErrPreparingBuild(err)
	}
	return "run-" + service.clock().UTC().Format(build.BuildRunIDTimeLayout) + "-" + hex.EncodeToString(randomBytes), nil
}

// fixBuilderRequest is S46's builder request (read-only tools, the node's own paths, the node_body schema, a fresh
// session) with a token budget that never goes past what the loop has left.
func (service *fixLoopService) fixBuilderRequest(loop *fixLoopRun, runID string, prompt string, allowedPaths []string) types.AgentRunRequest {
	model := loop.profile.Model
	if loop.strongerModel != "" {
		model = loop.strongerModel
	}
	request := types.AgentRunRequest{
		RunID:            runID,
		ProfileName:      sharedmodels.ProfileBuilder,
		SystemPrompt:     loop.systemPrompt,
		Prompt:           prompt,
		Model:            model,
		WriteAllowlist:   allowedPaths,
		ReadAllowlist:    append([]string{}, allowedPaths...),
		TokenBudget:      FixTokensForTry(loop.budget, loop.usage, loop.profile.TokenBudget),
		OutputSchemaJSON: assets.NodeBodySchemaJSON,
		WorkingDirectory: service.settings.ProjectDirectory,
	}
	shared.ApplyTaskPolicy(&request, shared.TaskPolicyOptions{
		Task: shared.TaskBuilderRepair, Role: sharedmodels.ProfileBuilder, Profile: *loop.profile,
	})
	return request
}

// fixNewAttempt starts the record of a counted try; the outcome, diff and report path are filled in later.
func fixNewAttempt(number int, target types.FixTarget, runID string, tokens int, hashBefore string) verifymodels.FixAttempt {
	return verifymodels.FixAttempt{
		Number:         number,
		NodeID:         target.NodeID,
		Layer:          target.Layer,
		Assertion:      fixFirstFailure(target).Assertion,
		RunID:          runID,
		Tokens:         tokens,
		BodyHashBefore: hashBefore,
	}
}

// fixRecordUnwrittenTry records a counted try that wrote nothing. A repeated fix ends the loop; any other outcome
// lets the next try start.
func (service *fixLoopService) fixRecordUnwrittenTry(loop *fixLoopRun, attempt verifymodels.FixAttempt, outcome string) (string, error) {
	attempt.Outcome = outcome
	service.fixRecordAttempt(loop, attempt)
	if outcome == verifymodels.FixOutcomeRepeatedFix {
		return fixTryEndRepeated, nil
	}
	return fixTryEndContinue, nil
}

// fixReadBuilderAnswer parses the builder's answer with S46's rules (R11) and drops any marker lines the builder
// copied from the body it was shown, so the answer is compared and written without them (R14). It returns the
// answer, or the problem text when the answer breaks a rule.
func fixReadBuilderAnswer(runResult types.AgentRunResult, node designmodels.SpecNode, nodeHash string, intent *intakemodels.IntentContract) (buildmodels.NodeBodyOutput, string) {
	output, problem := build.ParseNodeBodyOutputWithIntent(runResult.StructuredOutputJSON, node, intent)
	if problem != nil {
		return buildmodels.NodeBodyOutput{}, problem.Error()
	}
	if strings.TrimSpace(output.Unknown) != "" {
		return buildmodels.NodeBodyOutput{}, "unknown: " + output.Unknown
	}
	output.BodyTS = fixBodyWithoutMarker(output.BodyTS, node.ID, nodeHash)
	if strings.TrimSpace(output.BodyTS) == "" {
		return buildmodels.NodeBodyOutput{}, fixProblemOnlyMarker
	}
	return output, ""
}

// fixWriteAndReverify writes the new body, verifies the failed layer and then the original request (R15), and
// records the try as passed, still_failing or moved_on (R16). A re-run error other than a fail comes back unchanged.
func (service *fixLoopService) fixWriteAndReverify(ctx context.Context, loop *fixLoopRun, target types.FixTarget, node designmodels.SpecNode, nodeHash string, output buildmodels.NodeBodyOutput, attempt verifymodels.FixAttempt) (string, error) {
	writtenPaths, err := loop.writer.WriteNodeBody(node, output, nodeHash)
	if err != nil {
		service.logger.Error("writing a fixed node body failed", "node_id", node.ID, "error", err)
		return "", err
	}
	attempt.BodyHashAfter = FixBodyHash(output.BodyTS, output.PromptMD)
	attempt.Diff.Files = writtenPaths
	loop.rememberTriedBody(node.ID, attempt.BodyHashAfter)
	if ctx.Err() != nil {
		return "", verifyerrors.NewErrVerificationCancelled(ctx.Err())
	}

	verifyError := service.fixReverify(ctx, loop, target.Layer)
	attempt.VerifyReportPath = loop.latest.ReportPath
	if verifyError == nil {
		attempt.Outcome = verifymodels.FixOutcomePassed
		service.fixRecordAttempt(loop, attempt)
		return fixTryEndRepaired, nil
	}
	if !fixIsFailWithReport(verifyError, loop.latest.Report) {
		return "", verifyError
	}
	attempt.Outcome = FixOutcomeAfterRerun(loop.latest.Report, target, loop.spec)
	service.fixRecordAttempt(loop, attempt)
	return fixTryEndContinue, nil
}

// fixDiffSummary counts the body and prompt lines the answer adds and removes; the files are added once written.
func fixDiffSummary(beforeBody string, beforePrompt string, output buildmodels.NodeBodyOutput) verifymodels.FixDiffSummary {
	bodyLinesAdded, bodyLinesRemoved := SummarizeBodyChange(beforeBody, output.BodyTS)
	promptLinesAdded, promptLinesRemoved := SummarizeBodyChange(beforePrompt, output.PromptMD)
	return verifymodels.FixDiffSummary{
		LinesAdded:   bodyLinesAdded + promptLinesAdded,
		LinesRemoved: bodyLinesRemoved + promptLinesRemoved,
	}
}

// fixReverify runs the original request with TopLayer = the target's layer, skipped when that is already the
// request's top layer, and when that passes, the original request itself (D03).
func (service *fixLoopService) fixReverify(ctx context.Context, loop *fixLoopRun, targetLayer string) error {
	if targetLayer != loop.request.EffectiveTopLayer() {
		layerRequest := loop.request
		layerRequest.TopLayer = targetLayer
		if err := service.fixRunVerify(ctx, loop, layerRequest); err != nil {
			return err
		}
	}
	return service.fixRunVerify(ctx, loop, loop.request)
}

// fixRecordAttempt keeps the attempt and logs one line about it, never the prompt, the body or a failure message.
func (service *fixLoopService) fixRecordAttempt(loop *fixLoopRun, attempt verifymodels.FixAttempt) {
	loop.attempts = append(loop.attempts, attempt)
	service.logger.Info("fix try finished", "node_id", attempt.NodeID, "layer", attempt.Layer,
		"try", attempt.Number, "outcome", attempt.Outcome, "tokens", attempt.Tokens)
}

// fixSaveBlocked saves the blocked report (R19), audits it for a full run (R20) and returns ErrFixBudgetExhausted.
func (service *fixLoopService) fixSaveBlocked(loop *fixLoopRun, stopReason string, target types.FixTarget, notFixableReason string) (types.FixLoopOutcome, error) {
	report := service.fixBlockedReport(loop, stopReason, target, notFixableReason)
	reportPath, err := service.blockedReportRepository.SaveBlockedReport(report)
	if err != nil {
		service.logger.Error("saving the blocked report failed", "stop_reason", stopReason, "error", err)
		return loop.outcome(), verifyerrors.NewErrSavingBlockedReport(err)
	}
	service.logger.Warn("the fix loop is blocked", "stop_reason", stopReason, "report_path", reportPath)

	outcome := loop.outcome()
	outcome.Blocked = report
	outcome.BlockedReportPath = reportPath
	// S54 already blocked the verify phase after the last failing full run, so only the audit entry is added.
	if loop.request.IsFullRun() {
		auditEntry := sharedmodels.AuditEntry{Kind: fixAuditKindLoopBlocked, Subject: string(sharedmodels.PhaseVerify), Detail: fixAuditDetailPrefix + reportPath, By: shared.AuditAuthorForge}
		if err := service.phaseService.AppendAudit(auditEntry); err != nil {
			service.logger.Error("appending the fix loop audit entry failed", "report_path", reportPath, "error", err)
			return outcome, err
		}
	}
	firstFailure := fixFirstFailure(target)
	return outcome, verifyerrors.NewErrFixBudgetExhausted(reportPath, stopReason, target.NodeID, target.Layer, firstFailure.Assertion, loop.usage.TriesUsed)
}

// fixBlockedReport is the hand-over for a human: the open node and failure, every attempt and the budget.
func (service *fixLoopService) fixBlockedReport(loop *fixLoopRun, stopReason string, target types.FixTarget, notFixableReason string) *verifymodels.BlockedReport {
	firstFailure := fixFirstFailure(target)
	attempts := append([]verifymodels.FixAttempt{}, loop.attempts...)
	return &verifymodels.BlockedReport{
		SchemaVersion:        verifymodels.CurrentBlockedReportSchemaVersion,
		Workflow:             loop.spec.ID,
		SpecHash:             loop.specHash,
		CreatedAt:            service.clock().UTC(),
		StopReason:           stopReason,
		Reason:               FixBlockedReason(stopReason, loop.budget, loop.usage, target, notFixableReason),
		NodeID:               target.NodeID,
		Layer:                target.Layer,
		Assertion:            firstFailure.Assertion,
		Message:              firstFailure.Message,
		Attempts:             attempts,
		TriesUsed:            loop.usage.TriesUsed,
		MaxTries:             loop.budget.MaxTries,
		TokensUsed:           loop.usage.TokensUsed,
		TokenBudget:          loop.budget.TokenBudget,
		LastVerifyReportPath: loop.latest.ReportPath,
	}
}
