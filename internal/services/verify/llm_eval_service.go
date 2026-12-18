package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Limits of llm node evals (S40 §4.5, Q05). Each is a named constant, so it is easy to tune.
const (
	DefaultEvalSamples   = 5
	MaxEvalSamples       = 20
	GoldenCaseCount      = 12
	HeldOutEveryNth      = 4
	OversizedTextLength  = 50000
	MaxBoundaryLength    = 4096
	MaxInfraAttempts     = 2 // first try plus one retry
	MaxReportedFailures  = 20
	DefaultSampleTimeout = 2 * time.Minute
)

// MaxEvalStdoutBytes is the most stdout one eval run may print (S40 §4.4).
const MaxEvalStdoutBytes = 1 << 20

// Paths and file names of the eval files (06-contracts.md §2).
const (
	evalDefaultSetDirectory = "evals"
	evalDefaultSetFileName  = "cases.jsonl"
	evalIntentFileName      = "intent.yaml"
	evalMainScript          = "src/main.ts"
	// evalCredentialsDirectoryVariable names the folder of the user's credentials.json for the eval runner.
	evalCredentialsDirectoryVariable = "FORGE_CREDENTIALS_DIR"
	evalNodeFlag                     = "--eval-node"
	evalCaseFlag                     = "--case"
	evalNodeRubricHeading            = "\n## Rubric of this node\n\n"
)

// The statuses the eval runner prints on its last stdout line (S40 §4.4).
const (
	evalRunnerStatusOK         = "ok"
	evalRunnerStatusNodeError  = "node_error"
	evalRunnerStatusErrorInfra = "error_infra"
)

// Assertions an llm eval reports besides the deterministic checks.
const (
	evalAssertionNodeError       = "node_error"
	evalAssertionRubricPass      = "rubric_pass"
	evalAssertionErrorInfra      = "error_infra"
	evalAssertionEvalSet         = "eval_set"
	evalAssertionRubric          = "rubric"
	evalAssertionNodeUnavailable = "node_unavailable"
	evalAssertionGoldenCases     = "golden_cases"
	evalAssertionThreshold       = "threshold"
)

// maxNodeErrorLength is how many characters of a node's error text a failure keeps (S40 R16).
const maxNodeErrorLength = 500

// heldOutFailureMessagePrefix starts every failure message of a held-out case, which names only the assertion (D02).
const heldOutFailureMessagePrefix = "held-out case: "

// evalJudgeRunIDPrefix and evalJudgeRunIDHexLength build the judge run id "eval-" + 12 hex (S18 pattern).
const (
	evalJudgeRunIDPrefix    = "eval-"
	evalJudgeRunIDHexLength = 12
)

type llmEvalService struct {
	specService        types.SpecService
	intentRepository   types.IntentRepository
	researchRepository types.ResearchRepository
	evalRepository     types.EvalRepository
	evalSetGenerator   types.EvalSetGenerator
	nodeRunner         types.NodeRunner
	judge              types.JudgeAdapter
	promptContext      types.JudgePromptContext
	settings           types.LLMEvalSettings
	logger             *slog.Logger
	currentTime        func() time.Time
}

// NewLLMEvalService creates the LLMEvalService. Every dependency is passed in, so tests can use fakes.
func NewLLMEvalService(specService types.SpecService, intentRepository types.IntentRepository,
	researchRepository types.ResearchRepository, evalRepository types.EvalRepository,
	evalSetGenerator types.EvalSetGenerator, nodeRunner types.NodeRunner, judge types.JudgeAdapter,
	settings types.LLMEvalSettings, logger *slog.Logger, currentTime func() time.Time,
	contexts ...types.JudgePromptContext) types.LLMEvalService {
	var promptContext types.JudgePromptContext
	if len(contexts) > 0 {
		promptContext = contexts[0]
	}
	return &llmEvalService{
		specService:        specService,
		intentRepository:   intentRepository,
		researchRepository: researchRepository,
		evalRepository:     evalRepository,
		evalSetGenerator:   evalSetGenerator,
		nodeRunner:         nodeRunner,
		judge:              judge,
		promptContext:      promptContext,
		settings:           settings,
		logger:             logger,
		currentTime:        currentTime,
	}
}

// llmEvalInputs is everything one eval reads before it runs anything.
type llmEvalInputs struct {
	spec     *designmodels.WorkflowSpec
	specHash string
	node     designmodels.SpecNode
	intent   *intakemodels.IntentContract
	claims   []researchmodels.Claim // verified, not stale, about the node
}

// llmEvalRun is what every sample of one evaluation shares, plus the judge totals it collects.
type llmEvalRun struct {
	inputs                 llmEvalInputs
	sampleCount            int
	criteria               []verifymodels.EvalCriterion
	rubricText             string
	judgeCostUSD           float64
	judgeUnknownCostTokens int
	judgeCostQuality       sharedmodels.CostQuality
	judgeFellBack          bool
}

// llmEvalEarlyStop is a result decided before any sample ran: a status and the failure that explains it.
type llmEvalEarlyStop struct {
	status  sharedmodels.CheckStatus
	failure sharedmodels.CheckFailure
}

// EvaluateNode runs every case of the node's eval set k times, scores the samples and saves results.json.
func (service *llmEvalService) EvaluateNode(ctx context.Context, nodeID string, k int) (verifymodels.NodeResult, error) {
	// 1. Check the node id and k, then load the inputs and decide how many samples each case gets.
	run, err := service.prepareLLMEvalRun(nodeID, k)
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	inputs := run.inputs
	// 2b. n8n runs in its own engine and has no node eval mode: the check is not run, never a fake node pass.
	if earlyStop := n8nNodeEvalEarlyStop(inputs); earlyStop != nil {
		return service.finishWithoutSamples(run, *earlyStop)
	}
	// 3. Use the saved eval set, or generate one. A generation that cannot run, and an eval set without cases,
	//    are reported as a saved result, not returned.
	evalSet, earlyStop, err := service.findEvalSetOrEarlyStop(ctx, inputs)
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	if earlyStop != nil {
		return service.finishWithoutSamples(run, *earlyStop)
	}
	// 6. Read the rubric; a node rubric file that does not exist leaves the node unknown.
	rubricText, earlyStop, err := service.rubricOrEarlyStop(inputs.node)
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	if earlyStop != nil {
		return service.finishWithoutSamples(run, *earlyStop)
	}
	run.rubricText = rubricText
	// 7. Check that node can run at all; without it every sample would be an infrastructure failure.
	earlyStop, err = service.checkNodeRunnable(ctx, nodeID)
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	if earlyStop != nil {
		return service.finishWithoutSamples(run, *earlyStop)
	}
	// 8. Run every case k times: deterministic checks first, then the judge.
	caseResults, err := service.runEveryCase(ctx, run, evalSet)
	if err != nil {
		return verifymodels.NodeResult{}, err
	}
	// 9. Compute the metrics, check the thresholds and save results.json.
	return service.finishWithSamples(run, caseResults)
}

// checkNodeRunnable checks that the node binary can run, returning a cancelled error or an early stop.
func (service *llmEvalService) checkNodeRunnable(ctx context.Context, nodeID string) (*llmEvalEarlyStop, error) {
	if _, err := service.nodeRunner.CheckVersion(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, verifyerrors.NewErrEvalCancelled(nodeID, ctx.Err())
		}
		stop := newEarlyStop(sharedmodels.CheckStatusErrorInfra, evalAssertionNodeUnavailable, "node cannot run: "+err.Error())
		return &stop, nil
	}
	return nil, nil
}

// prepareLLMEvalRun checks the node id and k, then loads the eval inputs.
func (service *llmEvalService) prepareLLMEvalRun(nodeID string, k int) (*llmEvalRun, error) {
	if err := guardEvalRequest(nodeID, k); err != nil {
		return nil, err
	}
	return service.newLLMEvalRun(nodeID, k)
}

// n8nNodeEvalEarlyStop reports that n8n products have no node eval mode.
func n8nNodeEvalEarlyStop(inputs llmEvalInputs) *llmEvalEarlyStop {
	product, err := shared.ProductProgramFor(inputs.intent.Target)
	if err != nil || product.Runtime != shared.RuntimeN8n {
		return nil
	}
	stop := newEarlyStop(sharedmodels.CheckStatusUnknown, evalAssertionNodeUnavailable,
		"n8n products run in n8n, not with node; the LLM node eval is not checked here (use the n8n proof/test copy)")
	return &stop
}

// rubricOrEarlyStop loads the node rubric or returns the early stop for a missing rubric file.
func (service *llmEvalService) rubricOrEarlyStop(node designmodels.SpecNode) (string, *llmEvalEarlyStop, error) {
	rubricText, found, err := service.loadRubricText(node)
	if err != nil || found {
		return rubricText, nil, err
	}
	stop := newEarlyStop(sharedmodels.CheckStatusUnknown, evalAssertionRubric, "rubric file "+node.Verify.Rubric+" does not exist")
	return "", &stop, nil
}

// guardEvalRequest checks the node id and k before anything is read.
func guardEvalRequest(nodeID string, k int) error {
	if err := guardEvalNodeIdentifier(nodeID); err != nil {
		return err
	}
	return guardRequestedSampleCount(k)
}

// newLLMEvalRun loads the inputs of the node and decides how many samples each case gets.
func (service *llmEvalService) newLLMEvalRun(nodeID string, k int) (*llmEvalRun, error) {
	inputs, err := service.loadEvalInputs(nodeID)
	if err != nil {
		return nil, err
	}
	sampleCount, err := chooseSampleCount(k, inputs.node.Verify.K)
	if err != nil {
		return nil, err
	}
	return &llmEvalRun{inputs: inputs, sampleCount: sampleCount, criteria: service.buildEvalCriteria(inputs)}, nil
}

// findEvalSetOrEarlyStop uses the saved eval set or generates one. It returns an early stop when the generation
// cannot run (ErrGoldenCasesUnavailable, ErrNoValidGoldenCases: D16) or when the set has no cases, which proves nothing.
func (service *llmEvalService) findEvalSetOrEarlyStop(ctx context.Context, inputs llmEvalInputs) (*verifymodels.EvalSet, *llmEvalEarlyStop, error) {
	evalSet, err := service.findOrGenerateEvalSet(ctx, inputs)
	if err != nil {
		if earlyStop, isReported := goldenGenerationEarlyStop(err); isReported {
			return nil, &earlyStop, nil
		}
		return nil, nil, err
	}
	if len(evalSet.Visible)+len(evalSet.HeldOut) == 0 {
		earlyStop := newEarlyStop(sharedmodels.CheckStatusUnknown, evalAssertionEvalSet, "the eval set has no cases")
		return nil, &earlyStop, nil
	}
	return evalSet, nil, nil
}

// EnsureEvalSet returns the node's eval set without running samples, so the build can create it (PRD §9).
func (service *llmEvalService) EnsureEvalSet(ctx context.Context, nodeID string) (*verifymodels.EvalSet, error) {
	// 1. Check the node id.
	if err := guardEvalNodeIdentifier(nodeID); err != nil {
		return nil, err
	}
	// 2. Load the spec, the node, the intent and the claims about the node.
	inputs, err := service.loadEvalInputs(nodeID)
	if err != nil {
		return nil, err
	}
	// 3. Use the saved eval set, or generate and save a new one.
	return service.findOrGenerateEvalSet(ctx, inputs)
}

// EvalSetPath is where a node's visible eval set lives in the project folder: verify.eval_set when set, else
// evals/<node-id>/cases.jsonl (S40 D01). Other specs that read eval sets use this one rule.
func EvalSetPath(node designmodels.SpecNode) string {
	if node.Verify.Evals != "" {
		return node.Verify.Evals
	}
	return path.Join(evalDefaultSetDirectory, node.ID, evalDefaultSetFileName)
}

// loadEvalInputs loads the spec (S05 errors come back unchanged), finds the node, checks its paths, and loads the
// intent, the claims about the node and the spec hash.
func (service *llmEvalService) loadEvalInputs(nodeID string) (llmEvalInputs, error) {
	spec, err := service.specService.GetSpec("")
	if err != nil {
		return llmEvalInputs{}, err
	}
	node, err := findLLMEvalNode(spec, nodeID)
	if err != nil {
		return llmEvalInputs{}, err
	}
	if err := guardEvalNodePaths(node); err != nil {
		return llmEvalInputs{}, err
	}
	intent, err := service.loadEvalIntent()
	if err != nil {
		return llmEvalInputs{}, err
	}
	claims, err := service.loadNodeClaims(nodeID)
	if err != nil {
		return llmEvalInputs{}, err
	}
	return llmEvalInputs{spec: spec, specHash: service.hashSpec(spec), node: node, intent: intent, claims: claims}, nil
}

// hashSpec returns the spec hash results.json records. A spec that cannot be hashed (a NaN threshold has no
// JSON form) is still evaluated: its thresholds fail closed, and its results carry an empty hash.
func (service *llmEvalService) hashSpec(spec *designmodels.WorkflowSpec) string {
	specHash, err := service.specService.SpecHash(spec)
	if err != nil {
		service.logger.Warn("could not hash the spec; results.json gets an empty spec_hash", "error", err)
		return ""
	}
	return specHash
}

// loadEvalIntent reads intent.yaml: missing is ErrEvalInputMissing, any other failure ErrLoadingEvalInputs.
func (service *llmEvalService) loadEvalIntent() (*intakemodels.IntentContract, error) {
	intent, err := service.intentRepository.FindIntent()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, verifyerrors.NewErrEvalInputMissing(evalIntentFileName)
	}
	if err != nil {
		return nil, service.loadingFailed("could not read the intent", err)
	}
	return intent, nil
}

// loadNodeClaims returns the verified, fresh claims that apply to the node. No claims file means no claims.
func (service *llmEvalService) loadNodeClaims(nodeID string) ([]researchmodels.Claim, error) {
	allClaims, err := service.researchRepository.FindClaims()
	if err != nil {
		return nil, service.loadingFailed("could not read the research claims", err)
	}
	nodeClaims := []researchmodels.Claim{}
	for _, claim := range allClaims {
		if isUsableClaimForNode(claim, nodeID) {
			nodeClaims = append(nodeClaims, claim)
		}
	}
	return nodeClaims, nil
}

// loadingFailed logs a read failure and returns it as ErrLoadingEvalInputs, keeping the cause.
func (service *llmEvalService) loadingFailed(message string, err error) error {
	service.logger.Error(message, "error", err)
	return verifyerrors.NewErrLoadingEvalInputs(err)
}

// savingFailed logs a write failure and returns it as ErrSavingEvalResults, keeping the cause.
func (service *llmEvalService) savingFailed(message string, err error) error {
	service.logger.Error(message, "error", err)
	return verifyerrors.NewErrSavingEvalResults(err)
}

// buildEvalCriteria lists the judge's criteria: one three_level criterion per covered success criterion, one
// binary criterion per must or should claim, then the three fixed criteria (S40 R20). Each id appears once.
func (service *llmEvalService) buildEvalCriteria(inputs llmEvalInputs) []verifymodels.EvalCriterion {
	criteria := []verifymodels.EvalCriterion{}
	for _, criterionID := range inputs.node.Covers {
		successCriterion, found := findSuccessCriterion(inputs.intent, criterionID)
		if !found {
			service.logger.Warn("node covers a success criterion the intent does not have", "node_id", inputs.node.ID, "criterion", criterionID)
			continue
		}
		criteria = appendNewCriterion(criteria, newSuccessCriterionCriterion(successCriterion))
	}
	for _, claim := range inputs.claims {
		if claim.Level == researchmodels.ClaimLevelMust || claim.Level == researchmodels.ClaimLevelShould {
			criteria = appendNewCriterion(criteria, newClaimCriterion(claim))
		}
	}
	return appendFixedCriteria(criteria)
}

// findOrGenerateEvalSet uses the eval set on disk as it is (D03); only a missing visible file is generated.
func (service *llmEvalService) findOrGenerateEvalSet(ctx context.Context, inputs llmEvalInputs) (*verifymodels.EvalSet, error) {
	nodeID := inputs.node.ID
	visiblePath := EvalSetPath(inputs.node)
	visibleCases, err := service.evalRepository.FindEvalCases(visiblePath)
	if errors.Is(err, fs.ErrNotExist) {
		return service.generateAndSaveEvalSet(ctx, inputs, visiblePath)
	}
	if err != nil {
		return nil, service.evalSetReadFailed(err)
	}
	heldOutCases, err := service.evalRepository.FindHeldOutCases(nodeID)
	if err != nil {
		return nil, service.evalSetReadFailed(err)
	}
	if err := guardEvalCases(nodeID, visiblePath, visibleCases, verifyrepositories.EvalHeldOutPath(nodeID), heldOutCases); err != nil {
		return nil, err
	}
	return &verifymodels.EvalSet{NodeID: nodeID, Visible: visibleCases, HeldOut: heldOutCases}, nil
}

// evalSetReadFailed turns a bad line into ErrEvalSetCorrupt and any other failure into ErrLoadingEvalInputs.
func (service *llmEvalService) evalSetReadFailed(err error) error {
	var decodeError *verifyrepositories.EvalDecodeError
	if errors.As(err, &decodeError) {
		return verifyerrors.NewErrEvalSetCorrupt(decodeError.Path, decodeError.Line, decodeError.Err.Error())
	}
	return service.loadingFailed("could not read the eval set", err)
}

// generateAndSaveEvalSet asks the generator for a new set and saves it: the held-out file first, so a failed
// save never leaves a visible set without its held-out cases, and the next call generates again.
func (service *llmEvalService) generateAndSaveEvalSet(ctx context.Context, inputs llmEvalInputs, visiblePath string) (*verifymodels.EvalSet, error) {
	nodeID := inputs.node.ID
	evalSet, err := service.evalSetGenerator.GenerateEvalSet(ctx, types.EvalGenerationRequest{
		Spec:             inputs.spec,
		Node:             inputs.node,
		Intent:           inputs.intent,
		Claims:           inputs.claims,
		Model:            service.settings.GoldenCaseModel,
		WorkingDirectory: service.settings.ProjectDirectory,
	})
	if ctx.Err() != nil {
		return nil, verifyerrors.NewErrEvalCancelled(nodeID, ctx.Err())
	}
	if err != nil {
		service.logger.Warn("could not generate the eval set", "node_id", nodeID, "error", err)
		return nil, err
	}
	if evalSet == nil {
		return nil, verifyerrors.NewErrGoldenCasesUnavailable(nodeID, "the generator returned no eval set")
	}
	if err := service.evalRepository.SaveHeldOutCases(nodeID, evalSet.HeldOut); err != nil {
		return nil, service.savingFailed("could not save the held-out eval cases", err)
	}
	if err := service.evalRepository.SaveEvalCases(visiblePath, evalSet.Visible); err != nil {
		return nil, service.savingFailed("could not save the eval set", err)
	}
	service.logger.Info("eval set generated", "node_id", nodeID, "visible", len(evalSet.Visible), "held_out", len(evalSet.HeldOut))
	return evalSet, nil
}

// goldenGenerationEarlyStop turns a golden generation failure into a reported result (S40 R27, D16):
// a core that cannot run is error_infra, no valid case is unknown. Any other error is not reported.
func goldenGenerationEarlyStop(err error) (llmEvalEarlyStop, bool) {
	var unavailableError *verifyerrors.ErrGoldenCasesUnavailable
	if errors.As(err, &unavailableError) {
		return newEarlyStop(sharedmodels.CheckStatusErrorInfra, evalAssertionGoldenCases, err.Error()), true
	}
	var noValidError *verifyerrors.ErrNoValidGoldenCases
	if errors.As(err, &noValidError) {
		return newEarlyStop(sharedmodels.CheckStatusUnknown, evalAssertionGoldenCases, err.Error()), true
	}
	return llmEvalEarlyStop{}, false
}

// newEarlyStop builds a result decided before any sample ran.
func newEarlyStop(status sharedmodels.CheckStatus, assertion string, message string) llmEvalEarlyStop {
	return llmEvalEarlyStop{status: status, failure: sharedmodels.CheckFailure{Assertion: assertion, Message: message}}
}

// loadRubricText returns the embedded rubric followed by the node's verify.rubric text. found is false when
// the node names a rubric file that does not exist.
func (service *llmEvalService) loadRubricText(node designmodels.SpecNode) (string, bool, error) {
	rubricText := string(assets.LLMNodeRubricMarkdown)
	if node.Verify.Rubric == "" {
		return rubricText, true, nil
	}
	nodeRubric, err := service.evalRepository.FindProjectText(node.Verify.Rubric)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, service.loadingFailed("could not read the node rubric", err)
	}
	return rubricText + evalNodeRubricHeading + string(nodeRubric), true, nil
}

// runEveryCase runs the visible cases, then the held-out cases, one after another (D13).
func (service *llmEvalService) runEveryCase(ctx context.Context, run *llmEvalRun, evalSet *verifymodels.EvalSet) ([]verifymodels.EvalCaseResult, error) {
	allCases := append(append([]verifymodels.EvalCase{}, evalSet.Visible...), evalSet.HeldOut...)
	caseResults := []verifymodels.EvalCaseResult{}
	for _, evalCase := range allCases {
		caseResult, err := service.runOneCase(ctx, run, evalCase)
		if err != nil {
			return nil, err
		}
		caseResults = append(caseResults, caseResult)
	}
	return caseResults, nil
}

// runOneCase writes the case file, runs the case's samples and always deletes the case file again.
func (service *llmEvalService) runOneCase(ctx context.Context, run *llmEvalRun, evalCase verifymodels.EvalCase) (verifymodels.EvalCaseResult, error) {
	caseFilePath, err := service.evalRepository.WriteCaseFile(run.inputs.node.ID, evalCase)
	if err != nil {
		return verifymodels.EvalCaseResult{}, service.savingFailed("could not write the eval case file", err)
	}
	samples, runErr := service.runCaseSamples(ctx, run, evalCase, caseFilePath)
	deleteErr := service.evalRepository.DeleteCaseFile(caseFilePath)
	if runErr != nil {
		if deleteErr != nil {
			service.logger.Error("could not delete the eval case file", "path", caseFilePath, "error", deleteErr)
		}
		return verifymodels.EvalCaseResult{}, runErr
	}
	if deleteErr != nil {
		return verifymodels.EvalCaseResult{}, service.savingFailed("could not delete the eval case file", deleteErr)
	}
	return verifymodels.EvalCaseResult{CaseID: evalCase.ID, Category: evalCase.Category, HeldOut: evalCase.HeldOut, Samples: samples}, nil
}

// runCaseSamples runs k samples of one case; it stops starting samples as soon as the context is cancelled.
// A held-out case never keeps its output (D02).
func (service *llmEvalService) runCaseSamples(ctx context.Context, run *llmEvalRun, evalCase verifymodels.EvalCase, caseFilePath string) ([]verifymodels.EvalSample, error) {
	absoluteCasePath := filepath.Join(service.settings.ForgeDirectory, filepath.FromSlash(caseFilePath))
	samples := []verifymodels.EvalSample{}
	for sampleIndex := 1; sampleIndex <= run.sampleCount; sampleIndex++ {
		if ctx.Err() != nil {
			return nil, verifyerrors.NewErrEvalCancelled(run.inputs.node.ID, ctx.Err())
		}
		sample, err := service.runOneSample(ctx, run, evalCase, absoluteCasePath, sampleIndex)
		if err != nil {
			return nil, err
		}
		if evalCase.HeldOut {
			sample = redactHeldOutSample(sample)
		}
		samples = append(samples, sample)
	}
	return samples, nil
}

// redactHeldOutSample removes everything taken from a held-out case's output (D02): the output itself, the
// judge's reasons (they quote the output) and the failure messages (they name links or error text from it).
// Statuses, assertions and verdicts stay, so the metrics are unchanged.
func redactHeldOutSample(sample verifymodels.EvalSample) verifymodels.EvalSample {
	sample.Output = nil
	var redactedVerdicts []verifymodels.CriterionVerdict
	for _, verdict := range sample.Verdicts {
		redactedVerdicts = append(redactedVerdicts, verifymodels.CriterionVerdict{ID: verdict.ID, Verdict: verdict.Verdict})
	}
	sample.Verdicts = redactedVerdicts
	var redactedFailures []sharedmodels.CheckFailure
	for _, failure := range sample.Failures {
		message := heldOutFailureMessagePrefix + failure.Assertion + " failed"
		redactedFailures = append(redactedFailures, sharedmodels.CheckFailure{Assertion: failure.Assertion, Message: message})
	}
	sample.Failures = redactedFailures
	return sample
}

// runOneSample runs the node once (retrying infrastructure once), then scores the output: a node error is a
// failure, deterministic checks come before any judge, and only a clean output is judged.
func (service *llmEvalService) runOneSample(ctx context.Context, run *llmEvalRun, evalCase verifymodels.EvalCase, absoluteCasePath string, sampleIndex int) (verifymodels.EvalSample, error) {
	nodeOutput, infraReason, err := service.runNodeWithRetry(ctx, run, evalCase, absoluteCasePath)
	if err != nil {
		return verifymodels.EvalSample{}, err
	}
	if infraReason != "" {
		return verifymodels.EvalSample{Index: sampleIndex, Status: sharedmodels.CheckStatusErrorInfra, InfraReason: infraReason}, nil
	}
	if nodeOutput.Status == evalRunnerStatusNodeError {
		failure := sharedmodels.CheckFailure{Assertion: evalAssertionNodeError, Message: FirstCharacters(*nodeOutput.Error, maxNodeErrorLength)}
		return verifymodels.EvalSample{Index: sampleIndex, Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{failure}}, nil
	}
	sample := verifymodels.EvalSample{Index: sampleIndex, Output: nodeOutput.Output}
	failures := runDeterministicChecks(run.inputs, evalCase, nodeOutput.Output)
	if len(failures) > 0 {
		sample.Status = sharedmodels.CheckStatusFail
		sample.Failures = failures
		return sample, nil
	}
	return service.judgeSample(ctx, run, evalCase, sample)
}

// evalNodeOutputLine is the last stdout line of the eval runner (S40 §4.4); unknown keys are ignored.
type evalNodeOutputLine struct {
	SchemaVersion int             `json:"schema_version"`
	NodeID        string          `json:"node_id"`
	CaseID        string          `json:"case_id"`
	Status        string          `json:"status"`
	Output        json.RawMessage `json:"output"`
	Error         *string         `json:"error"`
	InfraError    string          `json:"infra_error"`
}

// evalEnvironment is Forge's environment plus FORGE_CREDENTIALS_DIR, so the eval runner finds the user's key even
// when it runs in an update workspace (ADR 0008). Without a credentials folder it is nil: Forge's own environment.
func (service *llmEvalService) evalEnvironment() []string {
	if service.settings.CredentialsDirectory == "" {
		return nil
	}
	return append(os.Environ(), evalCredentialsDirectoryVariable+"="+service.settings.CredentialsDirectory)
}

// runNodeWithRetry runs `node src/main.ts --eval-node <id> --case <file>` up to MaxInfraAttempts times.
// It returns the output line, or the last infrastructure reason when every attempt failed.
func (service *llmEvalService) runNodeWithRetry(ctx context.Context, run *llmEvalRun, evalCase verifymodels.EvalCase, absoluteCasePath string) (evalNodeOutputLine, string, error) {
	nodeID := run.inputs.node.ID
	program, err := shared.ProductProgramFor(run.inputs.intent.Target)
	if err != nil {
		return evalNodeOutputLine{}, "", err
	}
	if program.Runtime == shared.RuntimeN8n {
		return evalNodeOutputLine{}, "n8n products are not run with node", nil
	}
	if program.Status == shared.TestStatusConverted {
		// Until slices 19 to 22 finish these frameworks, verify tests today's TypeScript product.
		program, _ = shared.ProductProgramFor(nil)
	}
	request := types.NodeRunRequest{
		Directory:   program.DirectoryIn(service.settings.ProjectDirectory),
		Arguments:   program.EvalNodeArguments(nodeID, absoluteCasePath),
		Program:     service.productExecutable(ctx, program),
		Environment: service.evalEnvironment(),
		Timeout:     service.sampleTimeout(),
	}
	infraReason := ""
	for attempt := 1; attempt <= MaxInfraAttempts; attempt++ {
		result, runErr := service.nodeRunner.Run(ctx, request)
		if ctx.Err() != nil {
			return evalNodeOutputLine{}, "", verifyerrors.NewErrEvalCancelled(nodeID, ctx.Err())
		}
		outputLine, problem := readEvalNodeOutput(result, runErr, nodeID, evalCase.ID)
		if problem == "" {
			return outputLine, "", nil
		}
		infraReason = problem
	}
	return evalNodeOutputLine{}, infraReason, nil
}

// productExecutable returns the python program for a python-family product, or "" for node.
func (service *llmEvalService) productExecutable(ctx context.Context, program shared.ProductProgram) string {
	if program.Runtime != shared.RuntimePython {
		return ""
	}
	if service.settings.PythonProgram != "" {
		return service.settings.PythonProgram
	}
	if service.settings.ProductEnvironmentChecker != nil {
		environment, err := service.settings.ProductEnvironmentChecker.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: program.Framework})
		if err == nil && environment.Status == types.ProductEnvironmentReady && environment.PythonPath != "" {
			return environment.PythonPath
		}
	}
	return program.EnvironmentProgramIn(service.settings.ProjectDirectory)
}

// sampleTimeout is the settings' sample timeout, or DefaultSampleTimeout when it is not set.
func (service *llmEvalService) sampleTimeout() time.Duration {
	if service.settings.SampleTimeout > 0 {
		return service.settings.SampleTimeout
	}
	return DefaultSampleTimeout
}

// readEvalNodeOutput checks one node run and reads its last non-empty stdout line. A non-empty problem means an
// infrastructure failure: the run did not tell us anything about the node.
func readEvalNodeOutput(result types.NodeRunResult, runErr error, nodeID string, caseID string) (evalNodeOutputLine, string) {
	if runErr != nil {
		return evalNodeOutputLine{}, "node run failed: " + runErr.Error()
	}
	if result.ExitCode != 0 {
		return evalNodeOutputLine{}, fmt.Sprintf("node exited with code %d", result.ExitCode)
	}
	if len(result.Stdout) > MaxEvalStdoutBytes {
		return evalNodeOutputLine{}, "stdout over 1 MiB"
	}
	lastLine := lastNonEmptyLine(string(result.Stdout))
	if lastLine == "" {
		return evalNodeOutputLine{}, "node printed no eval output line"
	}
	var outputLine evalNodeOutputLine
	if err := json.Unmarshal([]byte(lastLine), &outputLine); err != nil {
		return evalNodeOutputLine{}, "the last stdout line is not an eval output: " + err.Error()
	}
	return outputLine, evalOutputLineProblem(outputLine, nodeID, caseID)
}

// lastNonEmptyLine returns the last line of a text that holds more than white space, trimmed.
func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		if trimmed := strings.TrimSpace(lines[index]); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// runDeterministicChecks runs the schema, canary and link checks on one output (S40 R17).
func runDeterministicChecks(inputs llmEvalInputs, evalCase verifymodels.EvalCase, output json.RawMessage) []sharedmodels.CheckFailure {
	failures := []sharedmodels.CheckFailure{}
	if inputs.node.Out.Schema != "" {
		failures = append(failures, CheckOutputSchema(output, inputs.node.Out.Schema, inputs.spec.Schemas)...)
	}
	failures = append(failures, CheckCanaryToken(output, evalCase.CanaryToken)...)
	failures = append(failures, CheckLinks(output, evalCase.AllowedLinks)...)
	return failures
}

// evalJudgeMaterials is the JSON the judge reads (S40 R19).
type evalJudgeMaterials struct {
	NodeID   string                       `json:"node_id"`
	Criteria []verifymodels.EvalCriterion `json:"criteria"`
	Case     evalJudgeCase                `json:"case"`
	Output   json.RawMessage              `json:"output"`
}

// evalJudgeCase is the part of the case the judge sees.
type evalJudgeCase struct {
	Category    string          `json:"category"`
	Expectation string          `json:"expectation"`
	Input       json.RawMessage `json:"input"`
}

// judgeSample asks the judge for a verdict, retrying a judge error or an invalid verdict once (S40 R21).
// The sample passes only when every criterion's verdict is pass.
func (service *llmEvalService) judgeSample(ctx context.Context, run *llmEvalRun, evalCase verifymodels.EvalCase, sample verifymodels.EvalSample) (verifymodels.EvalSample, error) {
	nodeID := run.inputs.node.ID
	materials := evalJudgeMaterials{NodeID: nodeID, Criteria: run.criteria, Output: sample.Output,
		Case: evalJudgeCase{Category: evalCase.Category, Expectation: evalCase.Expectation, Input: evalCase.Input}}
	materialsJSON, err := json.Marshal(materials)
	if err != nil {
		sample.Status = sharedmodels.CheckStatusErrorInfra
		sample.InfraReason = "could not encode the judge materials: " + err.Error()
		return sample, nil //nolint:nilerr // an encoding failure is recorded on the sample as an infra reason
	}
	request := types.JudgeRequest{RubricText: run.rubricText, MaterialsJSON: materialsJSON, OutputSchemaJSON: json.RawMessage(assets.EvalVerdictSchemaJSON),
		Role: types.ModelRoleLLMEval}
	request.TaskCard, request.ThinkingLevel = shared.JudgeCallPrompt(service.promptContext, shared.ThinkingTaskReviewDesign,
		"review_design: score one llm eval sample against the rubric", "Score output of node "+nodeID+".",
		"changing the rubric, the request or the output", "an output the rubric cannot judge", "JSON with the eval verdict")
	infraReason := ""
	for attempt := 1; attempt <= MaxInfraAttempts; attempt++ {
		request.RunID = evalJudgeRunID(nodeID, evalCase.ID, sample.Index, attempt)
		judgeResult, judgeErr := service.judge.Judge(ctx, request)
		if ctx.Err() != nil {
			return verifymodels.EvalSample{}, verifyerrors.NewErrEvalCancelled(nodeID, ctx.Err())
		}
		if judgeErr != nil {
			infraReason = "judge failed: " + judgeErr.Error()
			continue
		}
		run.judgeCostUSD += judgeResult.Usage.CostUSD
		run.judgeUnknownCostTokens += shared.UnknownCostTokensOf(judgeResult.Usage)
		run.judgeCostQuality = shared.MergeCostQuality(run.judgeCostQuality, shared.CostQualityOf(judgeResult.Usage))
		run.judgeFellBack = run.judgeFellBack || judgeResult.FellBack
		verdicts, problem := checkJudgeVerdict(judgeResult.VerdictJSON, run.criteria)
		if problem == "" {
			return scoreJudgedSample(sample, verdicts, judgeResult.FellBack), nil
		}
		infraReason = "invalid judge verdict: " + problem
	}
	sample.Status = sharedmodels.CheckStatusErrorInfra
	sample.InfraReason = infraReason
	return sample, nil
}

// evalJudgeRunID is "eval-" plus the first 12 hex digits of sha256(node_id/case_id/sample/attempt).
func evalJudgeRunID(nodeID string, caseID string, sampleIndex int, attempt int) string {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%d/%d", nodeID, caseID, sampleIndex, attempt)))
	return evalJudgeRunIDPrefix + hex.EncodeToString(hash[:])[:evalJudgeRunIDHexLength]
}

// scoreJudgedSample keeps the verdicts; every verdict other than pass is a rubric failure (partial never passes).
func scoreJudgedSample(sample verifymodels.EvalSample, verdicts []verifymodels.CriterionVerdict, fellBack bool) verifymodels.EvalSample {
	sample.Verdicts = verdicts
	sample.JudgeFellBack = fellBack
	sample.Status = sharedmodels.CheckStatusPass
	for _, verdict := range verdicts {
		if verdict.Verdict == verifymodels.CriterionVerdictPass {
			continue
		}
		sample.Status = sharedmodels.CheckStatusFail
		message := fmt.Sprintf("criterion %s is %s: %s", verdict.ID, verdict.Verdict, verdict.Reason)
		sample.Failures = append(sample.Failures, sharedmodels.CheckFailure{Assertion: evalAssertionRubricPass, Message: message})
	}
	return sample
}

// finishWithoutSamples saves and returns a result decided before any sample ran.
func (service *llmEvalService) finishWithoutSamples(run *llmEvalRun, earlyStop llmEvalEarlyStop) (verifymodels.NodeResult, error) {
	failures := []sharedmodels.CheckFailure{earlyStop.failure}
	return service.saveAndReturnResult(run, earlyStop.status, map[string]string{}, []verifymodels.EvalCaseResult{}, failures)
}

// finishWithSamples computes the metrics, checks every threshold and saves the results.
func (service *llmEvalService) finishWithSamples(run *llmEvalRun, caseResults []verifymodels.EvalCaseResult) (verifymodels.NodeResult, error) {
	downstreamFields := DownstreamFields(run.inputs.spec, run.inputs.node.ID)
	rates := measureEvalRates(run, caseResults, downstreamFields)
	metrics := buildEvalMetrics(run, rates, caseResults)
	thresholdStatuses, failures := checkEvalThresholds(evalThresholdsFor(run.inputs.node, run.sampleCount), rates)
	failures = append(failures, collectSampleFailures(caseResults)...)
	return service.saveAndReturnResult(run, shared.CombineCheckStatuses(thresholdStatuses), metrics, caseResults, failures)
}

// saveAndReturnResult writes results.json with every failure and returns the NodeResult with at most
// MaxReportedFailures of them, each naming the node.
func (service *llmEvalService) saveAndReturnResult(run *llmEvalRun, status sharedmodels.CheckStatus, metrics map[string]string,
	caseResults []verifymodels.EvalCaseResult, failures []sharedmodels.CheckFailure) (verifymodels.NodeResult, error) {
	nodeID := run.inputs.node.ID
	for index := range failures {
		failures[index].NodeID = nodeID
	}
	results := &verifymodels.EvalResults{
		SchemaVersion: verifymodels.CurrentEvalResultsSchemaVersion,
		NodeID:        nodeID,
		SpecHash:      run.inputs.specHash,
		K:             run.sampleCount,
		Status:        status,
		Metrics:       metrics,
		Criteria:      run.criteria,
		Cases:         caseResults,
		Failures:      failures,
		CreatedAt:     service.currentTime().UTC(),
	}
	if err := service.evalRepository.SaveEvalResults(results); err != nil {
		return verifymodels.NodeResult{}, service.savingFailed("could not save the eval results", err)
	}
	service.logger.Info("llm node evaluated", "node_id", nodeID, "status", status, "k", run.sampleCount)
	reportedFailures := failures
	if len(reportedFailures) > MaxReportedFailures {
		reportedFailures = reportedFailures[:MaxReportedFailures]
	}
	return verifymodels.NodeResult{ID: nodeID, Kind: designmodels.NodeKindLLM, Status: status, Metrics: metrics, Failures: reportedFailures}, nil
}

// llmEvalRate counts one rate: samples (or cases) that passed, that counted, and that were infrastructure failures.
type llmEvalRate struct {
	passed  int
	counted int
	infra   int
}

// Metric names of an llm eval (S40 R23, PRD §10.6).
const (
	evalMetricSchemaValid       = "schema_valid"
	evalMetricRubricPass        = "rubric_pass"
	evalMetricConsistencyPrefix = "consistency_k"
	evalMetricDownstreamFit     = "downstream_fit"
	evalMetricHeldOutRubricPass = "held_out_rubric_pass"
	evalMetricCases             = "cases"
	evalMetricSamples           = "samples"
	evalMetricInfraSamples      = "infra_samples"
	evalMetricJudgeCostUSD      = "judge_cost_usd"
	evalMetricJudgeFellBack     = "judge_fell_back"
	evalMetricNotAvailable      = "n/a"
)

// consistencyMetricName is consistency_k<k>, named with the k used.
func consistencyMetricName(sampleCount int) string {
	return evalMetricConsistencyPrefix + strconv.Itoa(sampleCount)
}

// measureEvalRates counts every rate over the visible samples (held-out ones only for their own rate).
// downstream_fit is measured only when the node sets that threshold and other nodes bind its fields (D12).
func measureEvalRates(run *llmEvalRun, caseResults []verifymodels.EvalCaseResult, downstreamFields []string) map[string]llmEvalRate {
	_, wantsDownstreamFit := run.inputs.node.Verify.Thresholds[evalMetricDownstreamFit]
	measureDownstream := wantsDownstreamFit && len(downstreamFields) > 0
	rates := map[string]llmEvalRate{}
	hasHeldOut := false
	for _, caseResult := range caseResults {
		if caseResult.HeldOut {
			hasHeldOut = true
			rates[evalMetricHeldOutRubricPass] = countSamples(rates[evalMetricHeldOutRubricPass], caseResult.Samples, sampleHasPassed)
			continue
		}
		rates[evalMetricSchemaValid] = countSamples(rates[evalMetricSchemaValid], caseResult.Samples, sampleHasValidSchema)
		rates[evalMetricRubricPass] = countSamples(rates[evalMetricRubricPass], caseResult.Samples, sampleHasPassed)
		rates[consistencyMetricName(run.sampleCount)] = countConsistentCase(rates[consistencyMetricName(run.sampleCount)], caseResult.Samples)
		if measureDownstream {
			rates[evalMetricDownstreamFit] = countDownstreamFit(rates[evalMetricDownstreamFit], caseResult.Samples, downstreamFields)
		}
	}
	if !hasHeldOut {
		delete(rates, evalMetricHeldOutRubricPass)
	}
	return rates
}

// countSamples adds samples to a rate: infra samples are counted apart, every other sample counts and passes when
// the check says so.
func countSamples(rate llmEvalRate, samples []verifymodels.EvalSample, check func(verifymodels.EvalSample) bool) llmEvalRate {
	for _, sample := range samples {
		if sample.Status == sharedmodels.CheckStatusErrorInfra {
			rate.infra++
			continue
		}
		rate.counted++
		if check(sample) {
			rate.passed++
		}
	}
	return rate
}

// sampleHasPassed reports whether the sample passed every check and every criterion.
func sampleHasPassed(sample verifymodels.EvalSample) bool {
	return sample.Status == sharedmodels.CheckStatusPass
}

// sampleHasValidSchema reports whether the sample produced an output with no schema failure. A node error
// produced no valid output, so it fails closed (D08).
func sampleHasValidSchema(sample verifymodels.EvalSample) bool {
	for _, failure := range sample.Failures {
		if failure.Assertion == evalAssertionSchemaValid || failure.Assertion == evalAssertionNodeError {
			return false
		}
	}
	return true
}

// countConsistentCase adds one case to pass^k consistency (D07): a case counts when it has no infra sample or a
// definite failure, and passes only when all its samples passed. Otherwise it is counted as infra.
func countConsistentCase(rate llmEvalRate, samples []verifymodels.EvalSample) llmEvalRate {
	hasInfra := false
	hasFailure := false
	for _, sample := range samples {
		hasInfra = hasInfra || sample.Status == sharedmodels.CheckStatusErrorInfra
		hasFailure = hasFailure || sample.Status == sharedmodels.CheckStatusFail
	}
	if hasInfra && !hasFailure {
		rate.infra++
		return rate
	}
	rate.counted++
	if !hasInfra && !hasFailure {
		rate.passed++
	}
	return rate
}

// countDownstreamFit adds samples to downstream_fit: an output fits when every bound field is present and not blank.
func countDownstreamFit(rate llmEvalRate, samples []verifymodels.EvalSample, downstreamFields []string) llmEvalRate {
	for _, sample := range samples {
		if sample.Status == sharedmodels.CheckStatusErrorInfra {
			rate.infra++
			continue
		}
		rate.counted++
		if len(sample.Output) > 0 && HasDownstreamFields(sample.Output, downstreamFields) {
			rate.passed++
		}
	}
	return rate
}

// buildEvalMetrics formats every rate and count as text (S40 §4.3, D11).
func buildEvalMetrics(run *llmEvalRun, rates map[string]llmEvalRate, caseResults []verifymodels.EvalCaseResult) map[string]string {
	metrics := map[string]string{}
	for name, rate := range rates {
		metrics[name] = formatEvalRate(rate)
	}
	visibleCases, visibleSamples, infraSamples := 0, 0, 0
	for _, caseResult := range caseResults {
		if caseResult.HeldOut {
			continue
		}
		visibleCases++
		visibleSamples += len(caseResult.Samples)
		infraSamples += countInfraSamples(caseResult.Samples)
	}
	metrics[evalMetricCases] = strconv.Itoa(visibleCases)
	metrics[evalMetricSamples] = strconv.Itoa(visibleSamples)
	metrics[evalMetricInfraSamples] = strconv.Itoa(infraSamples)
	metrics[evalMetricJudgeCostUSD] = judgeCostMetric(run.judgeCostUSD, run.judgeUnknownCostTokens, run.judgeCostQuality)
	metrics[evalMetricJudgeFellBack] = strconv.FormatBool(run.judgeFellBack)
	return metrics
}

// judgeCostMetric is the judge's known cost, "0.19", followed by the tokens without a known price when there are any.
// An estimate says so: "0.19 (estimate)".
func judgeCostMetric(knownCostUSD float64, unknownCostTokens int, quality sharedmodels.CostQuality) string {
	costText := sharedmappers.CostText(sharedmappers.CostParts{KnownUSD: knownCostUSD, UnknownTokens: unknownCostTokens,
		HasUnknown: quality.HasUnknownCost, IsEstimate: quality.CostIsEstimate})
	return strings.TrimPrefix(costText, "$")
}

// countInfraSamples counts the error_infra samples of a case.
func countInfraSamples(samples []verifymodels.EvalSample) int {
	infraCount := 0
	for _, sample := range samples {
		if sample.Status == sharedmodels.CheckStatusErrorInfra {
			infraCount++
		}
	}
	return infraCount
}

// formatEvalRate is the rate with two decimals, or "n/a" when no sample counted.
func formatEvalRate(rate llmEvalRate) string {
	if rate.counted == 0 {
		return evalMetricNotAvailable
	}
	return strconv.FormatFloat(float64(rate.passed)/float64(rate.counted), 'f', 2, 64)
}

// collectSampleFailures lists every sample failure and infrastructure failure, naming the case and sample.
func collectSampleFailures(caseResults []verifymodels.EvalCaseResult) []sharedmodels.CheckFailure {
	failures := []sharedmodels.CheckFailure{}
	for _, caseResult := range caseResults {
		for _, sample := range caseResult.Samples {
			where := fmt.Sprintf("%s sample %d: ", caseResult.CaseID, sample.Index)
			if sample.Status == sharedmodels.CheckStatusErrorInfra {
				failures = append(failures, sharedmodels.CheckFailure{Assertion: evalAssertionErrorInfra, Message: where + sample.InfraReason})
			}
			for _, failure := range sample.Failures {
				failures = append(failures, sharedmodels.CheckFailure{Assertion: failure.Assertion, Message: where + failure.Message})
			}
		}
	}
	return failures
}

// FirstCharacters cuts a text to at most limit Unicode code points, never inside a character.
func FirstCharacters(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
