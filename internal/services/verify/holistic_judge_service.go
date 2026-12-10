package verify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
)

// Limits of the L4 holistic judge (spec S48 §4.3).
const (
	holisticJudgeAttempts      = 3    // attempts in all, retries included (R13)
	maxJudgedLedgerEntries     = 200  // ledger entries shown to the judge (R08)
	maxJudgedEntryBytes        = 4096 // larger ledger entries are shown truncated (R09)
	maxTranscriptExcerptEvents = 100  // transcript events shown to the judge (R10)
	maxJudgedFailures          = 50   // summary failures shown to the judge (§4.4)
	maxVerdictTextRunes        = 1000 // longest evidence, risk or reason text in a verdict (§4.5)
	maxVerdictRisks            = 20   // most unstated expectation risks in a verdict (§4.5)
	maxCriterionNoteRunes      = 300  // longest criterion note in the layer (R16)
	maxInfraDetailRunes        = 200  // longest error text in an error_infra note (R14)
)

// holisticJudgeRecordSchemaVersion is the schema_version of judge/holistic/<id>.json (§4.7).
const holisticJudgeRecordSchemaVersion = 1

// How a judge run ended, as saved in the record's status (§4.7).
const (
	holisticRunJudged     = "judged"
	holisticRunErrorInfra = "error_infra"
	holisticRunError      = "error"
	holisticRunCancelled  = "cancelled"
)

// How one attempt ended, as saved in the record's attempts[].outcome (§4.7).
const (
	holisticAttemptVerdict        = "verdict"
	holisticAttemptInvalidVerdict = "invalid_verdict"
	holisticAttemptInfraError     = "infra_error"
	holisticAttemptError          = "error"
	holisticAttemptCancelled      = "cancelled"
)

// Output id prefixes the judge cites (D11): ledger:<1-based line> and failure:<fire_run_id>.
const (
	holisticLedgerOutputPrefix  = "ledger:"
	holisticFailureOutputPrefix = "failure:"
)

// The fixed layer notes of R03 and §4.6.
const (
	holisticNoCriteriaLayerNote  = "the intent has no success criteria, so there is nothing to judge"
	holisticMissingGapsLayerNote = "research/gaps.json is missing, so no adopted gaps were given to the judge"
	holisticUnknownAgreementNote = "no human labels could be compared for this run, so judge–human agreement is unknown"
	holisticInfraCriterionPrefix = "the holistic judge could not run: "
)

// HolisticJudgeService runs the L4 holistic judge on one completed simulation (PRD §10.4).
type HolisticJudgeService interface {
	// JudgeWorkflow returns only the L4 layer part of JudgeSimulation.
	JudgeWorkflow(ctx context.Context, simulationRunID string) (verifymodels.LayerResult, error)
	// JudgeSimulation judges one simulation run and returns the layer part plus what the report needs.
	JudgeSimulation(ctx context.Context, simulationRunID string) (HolisticJudgeOutcome, error)
}

// HolisticJudgeOutcome is the judge's L4 layer part plus what the report needs about the judge.
type HolisticJudgeOutcome struct {
	Layer       verifymodels.LayerResult // Status, Criteria, Notes, JudgeHumanAgreement
	FellBack    bool
	ModelFamily string // adapters.ModelFamilyOpenAI | ModelFamilyAnthropic | "" when the judge never answered
	Attempts    int
	RecordPath  string // "judge/holistic/<id>.json"; "" when the judge was not called
	Usage       eventadapters.Usage
}

// HumanLabel is one human thumbs-up or thumbs-down on a simulation output.
type HumanLabel struct {
	OutputID string // ledger:<n> or failure:<fire_run_id>
	Accepted bool
}

// HumanLabelSource gives the human labels of one simulation run; none gives an empty list and no error.
type HumanLabelSource interface {
	FindHumanLabels(simulationRunID string) ([]HumanLabel, error)
}

// HolisticVerdict is a checked judge answer.
type HolisticVerdict struct {
	Criteria []HolisticCriterionVerdict
	Risks    []UnstatedExpectationRisk
	Outputs  []HolisticOutputRating
}

// HolisticCriterionVerdict is the judge's answer for one success criterion.
type HolisticCriterionVerdict struct {
	ID        string
	Status    sharedmodels.CheckStatus
	Evidence  string
	OutputIDs []string
}

// UnstatedExpectationRisk is something the user likely expects but did not write down, which the outputs put at risk.
type UnstatedExpectationRisk struct {
	Risk      string
	Evidence  string
	OutputIDs []string
}

// HolisticOutputRating says whether the user would find one output acceptable.
type HolisticOutputRating struct {
	OutputID   string
	Acceptable bool
	Reason     string
}

type holisticJudgeService struct {
	intentService           intake.IntentService
	researchRepository      researchrepositories.ResearchRepository
	simulationOutputReader  simulaterepositories.SimulationOutputReader
	holisticJudgeRepository verifyrepositories.HolisticJudgeRepository
	humanLabelSource        HumanLabelSource
	judgeAdapter            judgeadapters.JudgeAdapter
	logger                  *slog.Logger
	currentTime             func() time.Time
}

// NewHolisticJudgeService builds the service. It takes no core, session or event dependency on purpose (D02).
func NewHolisticJudgeService(
	intentService intake.IntentService,
	researchRepository researchrepositories.ResearchRepository,
	simulationOutputReader simulaterepositories.SimulationOutputReader,
	holisticJudgeRepository verifyrepositories.HolisticJudgeRepository,
	humanLabelSource HumanLabelSource,
	judgeAdapter judgeadapters.JudgeAdapter,
	logger *slog.Logger,
	currentTime func() time.Time,
) HolisticJudgeService {
	return &holisticJudgeService{
		intentService:           intentService,
		researchRepository:      researchRepository,
		simulationOutputReader:  simulationOutputReader,
		holisticJudgeRepository: holisticJudgeRepository,
		humanLabelSource:        humanLabelSource,
		judgeAdapter:            judgeAdapter,
		logger:                  logger,
		currentTime:             currentTime,
	}
}

// JudgeWorkflow returns JudgeSimulation's layer and the same error (R20).
func (service *holisticJudgeService) JudgeWorkflow(ctx context.Context, simulationRunID string) (verifymodels.LayerResult, error) {
	outcome, err := service.JudgeSimulation(ctx, simulationRunID)
	return outcome.Layer, err
}

// JudgeSimulation asks an isolated judge whether a completed simulation meets the user's intent, and
// returns the L4 layer part. Infrastructure failures give an error_infra layer, never a pass or a fail.
func (service *holisticJudgeService) JudgeSimulation(ctx context.Context, simulationRunID string) (HolisticJudgeOutcome, error) {
	// 1. Check the run id, and stop at once when the caller already gave up (R01, R15).
	if err := requests.ValidateSimulationRunID(simulationRunID); err != nil {
		return HolisticJudgeOutcome{}, err
	}
	if err := ctx.Err(); err != nil {
		return HolisticJudgeOutcome{}, service.logHolisticJudgeStopped(simulationRunID, err)
	}
	// 2. Load what the judge may see: the intent, the gaps and the simulation output (R02, R05, R06).
	inputs, err := service.loadJudgeInputs(simulationRunID)
	if err != nil {
		return HolisticJudgeOutcome{}, service.logHolisticJudgeStopped(simulationRunID, err)
	}
	// 3. The judge needs a completed simulation of this very run (R04).
	if err := guardSimulationCanBeJudged(simulationRunID, inputs.simulation.Summary); err != nil {
		return HolisticJudgeOutcome{}, service.logHolisticJudgeStopped(simulationRunID, err)
	}
	// 4. Load the human labels. They are compared after the verdict and never shown to the judge (D03).
	humanLabels, err := service.humanLabelSource.FindHumanLabels(simulationRunID)
	if err != nil {
		return HolisticJudgeOutcome{}, service.logHolisticJudgeStopped(simulationRunID, err)
	}
	// 5. Without success criteria there is nothing to judge (R03).
	if len(inputs.intent.SuccessCriteria) == 0 {
		return service.finishWithoutCriteria(simulationRunID), nil
	}
	// 6. Build the materials: intent, adopted gaps and a capped sample of the simulation (R07–R10).
	inputs.selectedLedgerLines = selectLedgerLines(len(inputs.simulation.Ledger), labelledLedgerLines(humanLabels))
	request, err := service.newHolisticJudgeRequest(inputs)
	if err != nil {
		return HolisticJudgeOutcome{}, service.logHolisticJudgeStopped(simulationRunID, err)
	}
	// 7. Ask the judge, retrying infrastructure failures and invalid verdicts (R11–R15).
	judgeRun := service.askHolisticJudge(ctx, request, holisticCriterionIDs(inputs.intent), holisticMaterialOutputIDs(inputs))
	// 8. Turn the answer into the L4 layer and compare it with the human labels (R14, R16–R18).
	outcome, agreement := buildHolisticOutcome(judgeRun, inputs, humanLabels)
	// 9. Save the record of this judge run whatever happened, then log one summary line (R19, R21).
	saveError := service.saveHolisticJudgeRecord(judgeRun, inputs, request, agreement)
	service.logHolisticJudgeFinished(simulationRunID, judgeRun, outcome)
	// 10. A judge error or a cancellation wins over a failed save, so the real reason is never hidden.
	if judgeRun.stopError != nil {
		return HolisticJudgeOutcome{}, judgeRun.stopError
	}
	if saveError != nil {
		return HolisticJudgeOutcome{}, saveError
	}
	return outcome, nil
}

// judgeInputs is everything loaded for one judge run.
type judgeInputs struct {
	simulationRunID     string
	intent              *intakemodels.IntentContract
	gapList             *researchmodels.GapList // nil when research/gaps.json is missing
	simulation          *verifymodels.SimulationOutputs
	selectedLedgerLines []int // the 1-based ledger lines shown to the judge (R08)
}

// loadJudgeInputs loads the intent, the gap list and the simulation output, in that order (R02).
func (service *holisticJudgeService) loadJudgeInputs(simulationRunID string) (judgeInputs, error) {
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return judgeInputs{}, err
	}
	gapList, err := service.findHolisticGapList()
	if err != nil {
		return judgeInputs{}, err
	}
	simulation, err := service.findHolisticSimulationOutputs(simulationRunID)
	if err != nil {
		return judgeInputs{}, err
	}
	return judgeInputs{simulationRunID: simulationRunID, intent: intent, gapList: gapList, simulation: simulation}, nil
}

// findHolisticGapList loads research/gaps.json. A missing file is nil (no adopted gaps); a corrupt or newer
// file comes back unchanged; any other read error becomes ErrLoadingResearch (R05, R06).
func (service *holisticJudgeService) findHolisticGapList() (*researchmodels.GapList, error) {
	gapList, err := service.researchRepository.FindGaps()
	if err == nil {
		return gapList, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var corruptError *researcherrors.ErrResearchFileCorrupt
	var versionError *researcherrors.ErrUnsupportedResearchVersion
	if errors.As(err, &corruptError) || errors.As(err, &versionError) {
		return nil, err
	}
	return nil, service.logHolisticFailure("loading research/gaps.json failed", researcherrors.NewErrLoadingResearch(researchrepositories.ResearchGapsFile, err))
}

// findHolisticSimulationOutputs reads the simulation through S44's reader (R05, R06, D13).
func (service *holisticJudgeService) findHolisticSimulationOutputs(simulationRunID string) (*verifymodels.SimulationOutputs, error) {
	simulation, err := service.simulationOutputReader.FindOutputs(simulationRunID)
	if err == nil {
		return simulation, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		summaryPath := holisticSimulationFilePath(simulationRunID, verifymodels.SimulationSummaryFileName)
		return nil, verifyerrors.NewErrSimulationOutputNotFound(simulationRunID, summaryPath)
	}
	var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
	if errors.As(err, &unreadableError) {
		return nil, err
	}
	// The reader does not say which of the three files failed, so the error names the run folder.
	simulationFolder := holisticSimulationFilePath(simulationRunID, "")
	return nil, service.logHolisticFailure("loading the simulation output failed", verifyerrors.NewErrLoadingSimulationOutput(simulationFolder, err))
}

// finishWithoutCriteria is the R03 outcome: unknown, one note, no judge call and no record.
func (service *holisticJudgeService) finishWithoutCriteria(simulationRunID string) HolisticJudgeOutcome {
	layer := verifymodels.LayerResult{Status: sharedmodels.CheckStatusUnknown, Notes: []string{holisticNoCriteriaLayerNote}}
	service.logger.Info("holistic judge finished", "simulation_run_id", simulationRunID, "judge_run_id", "",
		"status", layer.Status, "attempts", 0, "fell_back", false, "model_family", "")
	return HolisticJudgeOutcome{Layer: layer}
}

// labelledLedgerLines returns the line numbers of every human label of the form ledger:<n>.
// Malformed labels are skipped; selectLedgerLines drops lines out of range.
func labelledLedgerLines(humanLabels []HumanLabel) []int {
	lines := []int{}
	for _, label := range humanLabels {
		if !strings.HasPrefix(label.OutputID, holisticLedgerOutputPrefix) {
			continue
		}
		line, err := strconv.Atoi(strings.TrimPrefix(label.OutputID, holisticLedgerOutputPrefix))
		if err != nil {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

// newHolisticJudgeRequest builds the one request every attempt sends, with a new judge run id (R11).
func (service *holisticJudgeService) newHolisticJudgeRequest(inputs judgeInputs) (judgeadapters.JudgeRequest, error) {
	materialsJSON, err := buildJudgeMaterials(inputs)
	if err != nil {
		return judgeadapters.JudgeRequest{}, service.logHolisticFailure("building the judge materials failed", verifyerrors.NewErrPreparingJudge(err))
	}
	judgeRunID, err := newHolisticJudgeRunID(service.currentTime())
	if err != nil {
		return judgeadapters.JudgeRequest{}, service.logHolisticFailure("making the judge run id failed", verifyerrors.NewErrPreparingJudge(err))
	}
	return judgeadapters.JudgeRequest{
		RunID:            judgeRunID,
		RubricText:       assets.HolisticJudgeRubric,
		MaterialsJSON:    materialsJSON,
		OutputSchemaJSON: assets.HolisticVerdictSchemaJSON,
		Model:            "",
	}, nil
}

// newHolisticJudgeRunID builds a run id like run-20261128T090000-a1b2c3 from the UTC time and 3 random bytes.
func newHolisticJudgeRunID(now time.Time) (string, error) {
	randomBytes := make([]byte, 3)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}
	return "run-" + now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(randomBytes), nil
}

// holisticCriterionIDs lists the intent's success criterion ids in intent order.
func holisticCriterionIDs(intent *intakemodels.IntentContract) []string {
	criterionIDs := []string{}
	for _, criterion := range intent.SuccessCriteria {
		criterionIDs = append(criterionIDs, criterion.ID)
	}
	return criterionIDs
}

// holisticMaterialOutputIDs lists every output id the materials hold: the shown ledger lines, then the failures.
func holisticMaterialOutputIDs(inputs judgeInputs) []string {
	outputIDs := []string{}
	for _, line := range inputs.selectedLedgerLines {
		outputIDs = append(outputIDs, holisticLedgerOutputPrefix+strconv.Itoa(line))
	}
	for _, failure := range judgedSimulationFailures(inputs.simulation.Summary.Failures) {
		outputIDs = append(outputIDs, failure.OutputID)
	}
	return outputIDs
}

// holisticJudgeRun is what happened while asking the judge: every attempt, the last answer and how it ended.
type holisticJudgeRun struct {
	judgeRunID  string
	status      string // holisticRunJudged | holisticRunErrorInfra | holisticRunError | holisticRunCancelled
	attempts    []holisticAttemptRecord
	lastResult  judgeadapters.JudgeResult // the last answer the judge gave, valid or not
	verdict     HolisticVerdict           // set when status is judged
	lastProblem error                     // the last infra failure or invalid verdict (error_infra)
	stopError   error                     // the error to return (error, cancelled)
}

// holisticAttemptRecord is one attempts[] entry of the judge record.
type holisticAttemptRecord struct {
	Attempt int    `json:"attempt"`
	Outcome string `json:"outcome"`
	Error   string `json:"error"`
}

// askHolisticJudge asks the judge up to holisticJudgeAttempts times. Infra failures and invalid verdicts are
// retried at once; a missing judge is not; any other error or a cancellation stops the run (R13–R15).
func (service *holisticJudgeService) askHolisticJudge(ctx context.Context, request judgeadapters.JudgeRequest, criterionIDs []string, outputIDs []string) holisticJudgeRun {
	judgeRun := holisticJudgeRun{judgeRunID: request.RunID, status: holisticRunErrorInfra}
	for attemptNumber := 1; attemptNumber <= holisticJudgeAttempts; attemptNumber++ {
		if err := ctx.Err(); err != nil {
			judgeRun.status = holisticRunCancelled
			judgeRun.stopError = err
			return judgeRun
		}
		result, judgeError := service.judgeAdapter.Judge(ctx, request)
		verdict, outcome, problem := checkHolisticJudgeAnswer(ctx, result, judgeError, criterionIDs, outputIDs)
		judgeRun.attempts = append(judgeRun.attempts, holisticAttemptRecord{Attempt: attemptNumber, Outcome: outcome, Error: holisticErrorText(problem)})
		if judgeError == nil {
			judgeRun.lastResult = result
		}
		switch outcome {
		case holisticAttemptVerdict:
			judgeRun.status = holisticRunJudged
			judgeRun.verdict = verdict
			return judgeRun
		case holisticAttemptCancelled:
			judgeRun.status = holisticRunCancelled
			judgeRun.stopError = ctx.Err()
			return judgeRun
		case holisticAttemptError:
			judgeRun.status = holisticRunError
			judgeRun.stopError = judgeError
			return judgeRun
		}
		judgeRun.lastProblem = problem
		service.logger.Warn("holistic judge attempt failed", "judge_run_id", request.RunID, "attempt", attemptNumber, "outcome", outcome, "error", problem)
		if isMissingHolisticJudge(judgeError) {
			return judgeRun
		}
	}
	return judgeRun
}

// checkHolisticJudgeAnswer classifies one attempt: a valid verdict, an invalid verdict, an infra failure,
// a cancellation or another error. problem is the error that made the attempt fail, if any.
func checkHolisticJudgeAnswer(ctx context.Context, result judgeadapters.JudgeResult, judgeError error, criterionIDs []string, outputIDs []string) (HolisticVerdict, string, error) {
	if judgeError == nil {
		verdict, verdictProblem := ParseHolisticVerdict(result.VerdictJSON, criterionIDs, outputIDs)
		if verdictProblem != nil {
			return HolisticVerdict{}, holisticAttemptInvalidVerdict, verdictProblem
		}
		return verdict, holisticAttemptVerdict, nil
	}
	if ctx.Err() != nil {
		return HolisticVerdict{}, holisticAttemptCancelled, judgeError
	}
	if isHolisticJudgeInfraFailure(judgeError) {
		return HolisticVerdict{}, holisticAttemptInfraError, judgeError
	}
	return HolisticVerdict{}, holisticAttemptError, judgeError
}

// holisticErrorText is the error's text, or "" for no error.
func holisticErrorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// buildHolisticOutcome turns a judge run into the outcome and the agreement counts for the record.
func buildHolisticOutcome(judgeRun holisticJudgeRun, inputs judgeInputs, humanLabels []HumanLabel) (HolisticJudgeOutcome, holisticAgreementRecord) {
	outcome := HolisticJudgeOutcome{
		FellBack:    judgeRun.lastResult.FellBack,
		ModelFamily: judgeRun.lastResult.ModelFamily,
		Attempts:    len(judgeRun.attempts),
		RecordPath:  holisticJudgeRecordPath(inputs.simulationRunID),
		Usage:       judgeRun.lastResult.Usage,
	}
	agreement := holisticAgreementRecord{}
	switch judgeRun.status {
	case holisticRunJudged:
		agreement = compareJudgeWithHumanLabels(judgeRun.verdict.Outputs, humanLabels)
		outcome.Layer = holisticVerdictLayer(judgeRun, inputs, agreement)
	case holisticRunErrorInfra:
		outcome.Layer = holisticErrorInfraLayer(inputs.intent, len(judgeRun.attempts), judgeRun.lastProblem)
	}
	return outcome, agreement
}

// holisticVerdictLayer maps a valid verdict to the L4 layer part (R16–R18).
func holisticVerdictLayer(judgeRun holisticJudgeRun, inputs judgeInputs, agreement holisticAgreementRecord) verifymodels.LayerResult {
	criteria := []verifymodels.CriterionResult{}
	statuses := []sharedmodels.CheckStatus{}
	for _, criterion := range judgeRun.verdict.Criteria {
		criterionResult := verifymodels.CriterionResult{ID: criterion.ID, Status: criterion.Status}
		if criterion.Status != sharedmodels.CheckStatusPass {
			criterionResult.Note = holisticShortenText(criterion.Evidence, maxCriterionNoteRunes)
		}
		criteria = append(criteria, criterionResult)
		statuses = append(statuses, criterion.Status)
	}
	if len(judgeRun.verdict.Risks) > 0 {
		statuses = append(statuses, sharedmodels.CheckStatusWarn)
	}
	return verifymodels.LayerResult{
		Status:              shared.CombineCheckStatuses(statuses),
		Criteria:            criteria,
		Notes:               holisticLayerNotes(judgeRun, inputs, agreement),
		JudgeHumanAgreement: agreement.Value,
	}
}

// holisticLayerNotes writes the §4.6 notes, in order, each only when it applies.
func holisticLayerNotes(judgeRun holisticJudgeRun, inputs judgeInputs, agreement holisticAgreementRecord) []string {
	notes := []string{}
	for _, risk := range judgeRun.verdict.Risks {
		notes = append(notes, fmt.Sprintf("unstated expectation risk: %s (%s)", risk.Risk, risk.Evidence))
	}
	if judgeRun.lastResult.FellBack {
		notes = append(notes, fmt.Sprintf("the judge fell back to the core judge (%s) because codex is missing", judgeRun.lastResult.ModelFamily))
	}
	ledgerTotal := len(inputs.simulation.Ledger)
	if len(inputs.selectedLedgerLines) < ledgerTotal {
		notes = append(notes, fmt.Sprintf("the judge saw %d of %d ledger entries", len(inputs.selectedLedgerLines), ledgerTotal))
	}
	if inputs.gapList == nil {
		notes = append(notes, holisticMissingGapsLayerNote)
	}
	if agreement.Value == nil {
		return append(notes, holisticUnknownAgreementNote)
	}
	return append(notes, fmt.Sprintf("judge–human agreement %.2f over %d labelled outputs", *agreement.Value, agreement.Compared))
}

// holisticErrorInfraLayer is the R14 layer: every status error_infra, with the last error in every note.
func holisticErrorInfraLayer(intent *intakemodels.IntentContract, attempts int, lastProblem error) verifymodels.LayerResult {
	detail := holisticShortenText(holisticErrorText(lastProblem), maxInfraDetailRunes)
	criteria := []verifymodels.CriterionResult{}
	for _, criterion := range intent.SuccessCriteria {
		criteria = append(criteria, verifymodels.CriterionResult{ID: criterion.ID, Status: sharedmodels.CheckStatusErrorInfra, Note: holisticInfraCriterionPrefix + detail})
	}
	return verifymodels.LayerResult{
		Status:   sharedmodels.CheckStatusErrorInfra,
		Criteria: criteria,
		Notes:    []string{fmt.Sprintf("holistic judge: error_infra after %d attempt(s): %s", attempts, detail)},
	}
}

// holisticShortenText keeps text of at most maxRunes runes; longer text is cut to maxRunes-1 runes plus "…".
func holisticShortenText(text string, maxRunes int) string {
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	return string(runes[:maxRunes-1]) + "…"
}

// holisticAgreementRecord is the record's agreement object: the 2×2 counts and the share that matched (D09).
type holisticAgreementRecord struct {
	Compared               int      `json:"compared"`
	BothAccept             int      `json:"both_accept"`
	BothReject             int      `json:"both_reject"`
	JudgeAcceptHumanReject int      `json:"judge_accept_human_reject"`
	JudgeRejectHumanAccept int      `json:"judge_reject_human_accept"`
	Value                  *float64 `json:"value"` // nil when nothing was compared
}

// compareJudgeWithHumanLabels compares the first label of every output the judge rated (R17).
func compareJudgeWithHumanLabels(ratings []HolisticOutputRating, humanLabels []HumanLabel) holisticAgreementRecord {
	judgeAccepts := map[string]bool{}
	for _, rating := range ratings {
		judgeAccepts[rating.OutputID] = rating.Acceptable
	}
	agreement := holisticAgreementRecord{}
	comparedIDs := map[string]bool{}
	for _, label := range humanLabels {
		judgeAccepted, judgeRated := judgeAccepts[label.OutputID]
		if !judgeRated || comparedIDs[label.OutputID] {
			continue
		}
		comparedIDs[label.OutputID] = true
		countHolisticAgreement(&agreement, judgeAccepted, label.Accepted)
	}
	agreement.Value = holisticAgreementValue(agreement)
	return agreement
}

// countHolisticAgreement adds one compared label to the 2×2 counts.
func countHolisticAgreement(agreement *holisticAgreementRecord, judgeAccepted bool, humanAccepted bool) {
	agreement.Compared++
	switch {
	case judgeAccepted && humanAccepted:
		agreement.BothAccept++
	case !judgeAccepted && !humanAccepted:
		agreement.BothReject++
	case judgeAccepted:
		agreement.JudgeAcceptHumanReject++
	default:
		agreement.JudgeRejectHumanAccept++
	}
}

// holisticAgreementValue is the share of matching labels rounded half up to 2 decimals, or nil when none
// were compared. It rounds with whole numbers, so 57/200 = 0.285 gives 0.29 (no float rounding error).
func holisticAgreementValue(agreement holisticAgreementRecord) *float64 {
	if agreement.Compared == 0 {
		return nil
	}
	matches := agreement.BothAccept + agreement.BothReject
	hundredths := (matches*200 + agreement.Compared) / (2 * agreement.Compared)
	value := float64(hundredths) / 100
	return &value
}

// holisticJudgeRecord is judge/holistic/<simulation run id>.json (§4.7), keys in this order.
type holisticJudgeRecord struct {
	SchemaVersion   int                     `json:"schema_version"`
	SimulationRunID string                  `json:"simulation_run_id"`
	JudgeRunID      string                  `json:"judge_run_id"`
	Workflow        string                  `json:"workflow"`
	RubricSHA256    string                  `json:"rubric_sha256"`
	MaterialsSHA256 string                  `json:"materials_sha256"`
	Status          string                  `json:"status"`
	ModelFamily     string                  `json:"model_family"`
	FellBack        bool                    `json:"fell_back"`
	Attempts        []holisticAttemptRecord `json:"attempts"`
	Verdict         json.RawMessage         `json:"verdict"` // nil is written as null
	Agreement       holisticAgreementRecord `json:"agreement"`
	Usage           eventadapters.Usage     `json:"usage"`
	JudgedAt        time.Time               `json:"judged_at"`
}

// saveHolisticJudgeRecord saves the record of a run that made at least one attempt (R19). A failed save is
// logged and returned as ErrSavingHolisticJudgeRecord.
func (service *holisticJudgeService) saveHolisticJudgeRecord(judgeRun holisticJudgeRun, inputs judgeInputs, request judgeadapters.JudgeRequest, agreement holisticAgreementRecord) error {
	if len(judgeRun.attempts) == 0 {
		return nil
	}
	record := holisticJudgeRecord{
		SchemaVersion:   holisticJudgeRecordSchemaVersion,
		SimulationRunID: inputs.simulationRunID,
		JudgeRunID:      judgeRun.judgeRunID,
		Workflow:        inputs.simulation.Summary.Workflow,
		RubricSHA256:    holisticSHA256Hex([]byte(assets.HolisticJudgeRubric)),
		MaterialsSHA256: holisticSHA256Hex(request.MaterialsJSON),
		Status:          judgeRun.status,
		ModelFamily:     judgeRun.lastResult.ModelFamily,
		FellBack:        judgeRun.lastResult.FellBack,
		Attempts:        judgeRun.attempts,
		Agreement:       agreement,
		Usage:           judgeRun.lastResult.Usage,
		JudgedAt:        service.currentTime().UTC(),
	}
	if judgeRun.status == holisticRunJudged {
		record.Verdict = judgeRun.lastResult.VerdictJSON
	}
	recordPath := holisticJudgeRecordPath(inputs.simulationRunID)
	recordJSON, err := encodeHolisticJSON(record, "  ")
	if err == nil {
		err = service.holisticJudgeRepository.SaveVerdictRecord(inputs.simulationRunID, recordJSON)
	}
	if err != nil {
		return service.logHolisticFailure("saving the holistic judge record failed", verifyerrors.NewErrSavingHolisticJudgeRecord(recordPath, err))
	}
	return nil
}

// logHolisticJudgeFinished logs the one summary line of a judge run. It never logs materials, verdict text
// or label reasons (R21). status is the layer status, or the record status when the run ended with an error.
func (service *holisticJudgeService) logHolisticJudgeFinished(simulationRunID string, judgeRun holisticJudgeRun, outcome HolisticJudgeOutcome) {
	status := string(outcome.Layer.Status)
	if judgeRun.stopError != nil {
		status = judgeRun.status
	}
	service.logger.Info("holistic judge finished", "simulation_run_id", simulationRunID, "judge_run_id", judgeRun.judgeRunID,
		"status", status, "attempts", len(judgeRun.attempts), "fell_back", judgeRun.lastResult.FellBack, "model_family", judgeRun.lastResult.ModelFamily)
}

// logHolisticJudgeStopped logs the summary line for a call that ended before the judge was asked, and returns
// the same error (R21). The status is the error's code, "cancelled" for a cancellation, or "error".
func (service *holisticJudgeService) logHolisticJudgeStopped(simulationRunID string, err error) error {
	service.logger.Info("holistic judge finished", "simulation_run_id", simulationRunID, "judge_run_id", "",
		"status", holisticStoppedStatus(err), "attempts", 0, "fell_back", false, "model_family", "")
	return err
}

// holisticStoppedStatus is the status logged for a call that stopped early.
func holisticStoppedStatus(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return holisticRunCancelled
	}
	var errorCoder sharederrors.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return holisticRunError
}

// logHolisticFailure logs a failure and returns the same error, so a caller can log and return in one line.
func (service *holisticJudgeService) logHolisticFailure(message string, err error) error {
	service.logger.Error(message, "error", err)
	return err
}

// holisticJudgeRecordPath is judge/holistic/<simulation run id>.json inside FORGE_DIR.
func holisticJudgeRecordPath(simulationRunID string) string {
	return path.Join(verifyrepositories.HolisticJudgeRecordDirectory, simulationRunID+".json")
}

// holisticSimulationFilePath is sim/<run id>/<file>, as shown in error messages; an empty file name gives the folder.
func holisticSimulationFilePath(simulationRunID string, fileName string) string {
	return verifymodels.SimulationDirectory + "/" + simulationRunID + "/" + fileName
}

// holisticSHA256Hex is the lowercase hex SHA-256 of data.
func holisticSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// encodeHolisticJSON encodes value with HTML escaping off, indented when indent is not empty. The record
// ends with a newline; compact output (the materials) does not.
func encodeHolisticJSON(value any, indent string) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", indent)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if indent == "" {
		return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
	}
	return buffer.Bytes(), nil
}

// The materials the judge sees (§4.4). Only these types are encoded, so nothing else can reach the judge.

// judgeMaterials is the whole materials object, keys in §4.4 order.
type judgeMaterials struct {
	Workflow        string           `json:"workflow"`
	SimulationRunID string           `json:"simulation_run_id"`
	Intent          judgedIntent     `json:"intent"`
	GapsRecorded    bool             `json:"gaps_recorded"`
	AdoptedGaps     []judgedGap      `json:"adopted_gaps"`
	Simulation      judgedSimulation `json:"simulation"`
}

// judgedIntent is the part of the Intent Contract the judge sees.
type judgedIntent struct {
	Goal            string                     `json:"goal"`
	Autonomy        intakemodels.AutonomyLevel `json:"autonomy"`
	Constraints     []string                   `json:"constraints"`
	SuccessCriteria []judgedCriterion          `json:"success_criteria"`
}

// judgedCriterion is one success criterion; the rubric reference is sent as written (Q02).
type judgedCriterion struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Check  string `json:"check"`
	Rubric string `json:"rubric"`
}

// judgedGap is one gap the user adopted.
type judgedGap struct {
	ID           string `json:"id"`
	Severity     string `json:"severity"`
	RequestSays  string `json:"request_says"`
	PracticeSays string `json:"practice_says"`
}

// judgedSimulation is the simulation part of the materials.
type judgedSimulation struct {
	Summary           judgedSummary                  `json:"summary"`
	LedgerTotal       int                            `json:"ledger_total"`
	LedgerShown       int                            `json:"ledger_shown"`
	Outputs           []any                          `json:"outputs"`
	Failures          []judgedFailure                `json:"failures"`
	TranscriptTotal   int                            `json:"transcript_total"`
	TranscriptExcerpt []verifymodels.TranscriptEvent `json:"transcript_excerpt"`
}

// judgedSummary keeps only status, window, fires and restarts of summary.json.
type judgedSummary struct {
	Status   string                            `json:"status"`
	Window   string                            `json:"window"`
	Fires    verifymodels.SimulationFireCounts `json:"fires"`
	Restarts int                               `json:"restarts"`
}

// judgedFailure is one failed fire, shown as output failure:<fire_run_id>.
type judgedFailure struct {
	OutputID string `json:"output_id"`
	Reason   string `json:"reason"`
	Message  string `json:"message"`
}

// judgedLedgerEntry is one ledger output shown whole.
type judgedLedgerEntry struct {
	OutputID string                   `json:"output_id"`
	Entry    verifymodels.LedgerEntry `json:"entry"`
}

// judgedTruncatedLedgerEntry is one ledger output too large to show whole (R09).
type judgedTruncatedLedgerEntry struct {
	OutputID    string `json:"output_id"`
	Truncated   bool   `json:"truncated"`
	EntryBytes  int    `json:"entry_bytes"`
	EntryPrefix string `json:"entry_prefix"`
}

// buildJudgeMaterials encodes the §4.4 materials: the intent, the adopted gaps and the simulation (R07).
// Human labels are not an input, so a label can never reach the judge.
func buildJudgeMaterials(inputs judgeInputs) ([]byte, error) {
	simulation := inputs.simulation
	outputs, err := judgedLedgerOutputs(simulation.Ledger, inputs.selectedLedgerLines)
	if err != nil {
		return nil, err
	}
	excerpt, transcriptTotal := transcriptExcerpt(simulation.Transcript)
	materials := judgeMaterials{
		Workflow:        simulation.Summary.Workflow,
		SimulationRunID: inputs.simulationRunID,
		Intent:          judgedIntentOf(inputs.intent),
		GapsRecorded:    inputs.gapList != nil,
		AdoptedGaps:     adoptedGaps(inputs.gapList),
		Simulation: judgedSimulation{
			Summary:           judgedSummary{Status: simulation.Summary.Status, Window: simulation.Summary.Window, Fires: simulation.Summary.Fires, Restarts: simulation.Summary.Restarts},
			LedgerTotal:       len(simulation.Ledger),
			LedgerShown:       len(outputs),
			Outputs:           outputs,
			Failures:          judgedSimulationFailures(simulation.Summary.Failures),
			TranscriptTotal:   transcriptTotal,
			TranscriptExcerpt: excerpt,
		},
	}
	return encodeHolisticJSON(materials, "")
}

// judgedIntentOf copies the goal, autonomy, constraints and success criteria of the intent.
func judgedIntentOf(intent *intakemodels.IntentContract) judgedIntent {
	constraints := []string{}
	constraints = append(constraints, intent.Constraints...)
	criteria := []judgedCriterion{}
	for _, criterion := range intent.SuccessCriteria {
		criteria = append(criteria, judgedCriterion{ID: criterion.ID, Text: criterion.Text, Check: criterion.Check, Rubric: criterion.Rubric})
	}
	return judgedIntent{Goal: intent.Goal, Autonomy: intent.Autonomy, Constraints: constraints, SuccessCriteria: criteria}
}

// adoptedGaps keeps only the gaps the user adopted; no gap list gives none.
func adoptedGaps(gapList *researchmodels.GapList) []judgedGap {
	gaps := []judgedGap{}
	if gapList == nil {
		return gaps
	}
	for _, gap := range gapList.Gaps {
		if gap.Decision == researchmodels.GapDecisionAdopted {
			gaps = append(gaps, judgedGap{ID: gap.ID, Severity: gap.Severity, RequestSays: gap.RequestSays, PracticeSays: gap.PracticeSays})
		}
	}
	return gaps
}

// judgedLedgerOutputs turns the selected 1-based lines into outputs; ledger:<n> is Ledger[n-1] (D13).
func judgedLedgerOutputs(ledger []verifymodels.LedgerEntry, selectedLines []int) ([]any, error) {
	outputs := []any{}
	for _, line := range selectedLines {
		output, err := ledgerOutput(line, ledger[line-1])
		if err != nil {
			return nil, err
		}
		outputs = append(outputs, output)
	}
	return outputs, nil
}

// judgedSimulationFailures keeps the first maxJudgedFailures failures, each as output failure:<fire_run_id>.
func judgedSimulationFailures(failures []verifymodels.SimulationFailure) []judgedFailure {
	judged := []judgedFailure{}
	for _, failure := range failures {
		if len(judged) == maxJudgedFailures {
			break
		}
		judged = append(judged, judgedFailure{OutputID: holisticFailureOutputPrefix + failure.FireRunID, Reason: failure.Reason, Message: failure.Message})
	}
	return judged
}

// selectLedgerLines picks at most maxJudgedLedgerEntries 1-based ledger lines: every labelled line first
// (lowest first), then lines spread evenly over the ledger. The result is in line order and depends only on
// its input, so the same files always give the same selection (R08).
func selectLedgerLines(total int, labelled []int) []int {
	chosen := map[int]bool{}
	if total <= maxJudgedLedgerEntries {
		for line := 1; line <= total; line++ {
			chosen[line] = true
		}
		return sortedHolisticLines(chosen)
	}
	sortedLabelled := append([]int{}, labelled...)
	sort.Ints(sortedLabelled)
	for _, line := range sortedLabelled {
		if line >= 1 && line <= total && len(chosen) < maxJudgedLedgerEntries {
			chosen[line] = true
		}
	}
	// Spread lines 1 + i*total/200 are all different (total > 200), so 200 of them always fill the selection.
	for spreadIndex := 0; spreadIndex < maxJudgedLedgerEntries && len(chosen) < maxJudgedLedgerEntries; spreadIndex++ {
		chosen[1+spreadIndex*total/maxJudgedLedgerEntries] = true
	}
	return sortedHolisticLines(chosen)
}

// sortedHolisticLines returns the chosen lines in ascending order.
func sortedHolisticLines(chosen map[int]bool) []int {
	lines := []int{}
	for line := range chosen {
		lines = append(lines, line)
	}
	sort.Ints(lines)
	return lines
}

// ledgerOutput is one ledger entry as the judge sees it: whole when its JSON is at most maxJudgedEntryBytes
// bytes, otherwise a truncated form whose prefix ends on a whole UTF-8 character (R09).
func ledgerOutput(line int, entry verifymodels.LedgerEntry) (any, error) {
	outputID := holisticLedgerOutputPrefix + strconv.Itoa(line)
	entryJSON, err := encodeHolisticJSON(entry, "")
	if err != nil {
		return nil, err
	}
	if len(entryJSON) <= maxJudgedEntryBytes {
		return judgedLedgerEntry{OutputID: outputID, Entry: entry}, nil
	}
	prefixEnd := maxJudgedEntryBytes
	for prefixEnd > 0 && !utf8.RuneStart(entryJSON[prefixEnd]) {
		prefixEnd--
	}
	return judgedTruncatedLedgerEntry{OutputID: outputID, Truncated: true, EntryBytes: len(entryJSON), EntryPrefix: string(entryJSON[:prefixEnd])}, nil
}

// The transcript event types the judge sees (R10); fire_finished only when the fire failed.
const (
	holisticFaultInjectedEvent    = "fault_injected"
	holisticProcessKilledEvent    = "process_killed"
	holisticProcessRestartedEvent = "process_restarted"
	holisticApprovalDecidedEvent  = "approval_decided"
)

// transcriptExcerpt keeps, in seq order, the first maxTranscriptExcerptEvents faults, kills, restarts,
// approvals and failed fires. It also returns how many events the transcript has in all.
func transcriptExcerpt(events []verifymodels.TranscriptEvent) ([]verifymodels.TranscriptEvent, int) {
	eventsBySeq := append([]verifymodels.TranscriptEvent{}, events...)
	sort.SliceStable(eventsBySeq, func(first int, second int) bool {
		return eventsBySeq[first].Seq < eventsBySeq[second].Seq
	})
	excerpt := []verifymodels.TranscriptEvent{}
	for _, event := range eventsBySeq {
		if len(excerpt) == maxTranscriptExcerptEvents {
			break
		}
		if isHolisticExcerptEvent(event) {
			excerpt = append(excerpt, event)
		}
	}
	return excerpt, len(events)
}

// isHolisticExcerptEvent reports whether the judge should see this transcript event.
func isHolisticExcerptEvent(event verifymodels.TranscriptEvent) bool {
	switch event.Type {
	case holisticFaultInjectedEvent, holisticProcessKilledEvent, holisticProcessRestartedEvent, holisticApprovalDecidedEvent:
		return true
	case verifymodels.TranscriptFireFinished:
		var fireData verifymodels.FireFinishedData
		if err := json.Unmarshal(event.Data, &fireData); err != nil {
			return false
		}
		return fireData.Status == verifymodels.FireStatusFailed
	}
	return false
}
