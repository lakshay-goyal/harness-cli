package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Limits and wording of the text shown to the user and saved with each label.
const (
	MaximumPreviewRunes      = 500
	MaximumStoredOutputBytes = 65536
	TruncationSuffix         = " … (truncated)"
	// acceptanceDecisionQuestionID is the id and slot of the final accept question.
	acceptanceDecisionQuestionID = "acceptance.decision"
	acceptanceTimeLayout         = "Mon 2006-01-02 15:04 MST"
)

type acceptanceService struct {
	phaseService           types.PhaseService
	reportRepository       types.ReportRepository
	simulationOutputReader types.SimulationOutputReader
	acceptanceRepository   types.AcceptanceRepository
	secretScanner          types.SecretScanner
	frameworkChangeService types.FrameworkChangeService // required: nil makes every use an error
	logger                 *slog.Logger
	currentTime            func() time.Time
}

// acceptanceAnswer is what the user said about one sample.
type acceptanceAnswer struct {
	verdict string
	reason  string
}

// NewAcceptanceService is the factory for AcceptanceService. A nil secretScanner means the built-in scanner, a nil
// frameworkChangeService no framework check.
func NewAcceptanceService(
	phaseService types.PhaseService,
	reportRepository types.ReportRepository,
	simulationOutputReader types.SimulationOutputReader,
	acceptanceRepository types.AcceptanceRepository,
	secretScanner types.SecretScanner,
	frameworkChangeService types.FrameworkChangeService,
	logger *slog.Logger,
	currentTime func() time.Time,
) types.AcceptanceService {
	return &acceptanceService{
		phaseService:           phaseService,
		reportRepository:       reportRepository,
		simulationOutputReader: simulationOutputReader,
		acceptanceRepository:   acceptanceRepository,
		secretScanner:          secretScanner,
		frameworkChangeService: frameworkChangeService,
		logger:                 logger,
		currentTime:            currentTime,
	}
}

// CollectAcceptance is `forge accept`: it reads a finished simulation, asks the user to rate a sample of its
// outputs, saves the ratings as labels and records the simulation_accepted gate.
func (service *acceptanceService) CollectAcceptance(ctx context.Context, simulationRunID string, prompter types.Prompter) (verifymodels.AcceptanceResult, error) {
	// 1. Check the input before any file is read.
	if err := guardAcceptanceInput(simulationRunID, prompter); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}

	// 2. Find the run: the one given, or the L3 run of the latest verify report.
	runID, err := service.resolveRunID(simulationRunID)
	if err != nil {
		return verifymodels.AcceptanceResult{}, err
	}

	// 3. Read the run, which must be a completed one, and the labels saved so far. An n8n run is proved by its proof
	//    sheet in the pinned container and writes no transcript to sample: the person accepts the proof.
	outputs, err := service.loadCompletedRun(runID)
	if err != nil {
		return service.acceptProofOrFail(ctx, runID, err, prompter)
	}
	session, err := service.nextSessionNumber(runID)
	if err != nil {
		return verifymodels.AcceptanceResult{}, err
	}

	// 4. Choose the samples and write what would happen for each one.
	samples := SelectAcceptanceSamples(*outputs)
	if err := guardSamplesFound(samples, runID); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	service.fillSampleTexts(samples, outputs)
	result := newAcceptanceResult(runID, session, samples)
	service.logger.Info("acceptance samples chosen", "run_id", runID,
		"representative_count", result.RepresentativeCount, "edge_count", result.EdgeCount)

	// 5. Make sure the simulate phase is running before asking anything.
	if err := service.makeSureSimulatePhaseIsRunning(ctx); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}

	// 6. Ask for a verdict and a reason for every sample, then for the final decision.
	answers, err := service.askAboutEverySample(ctx, samples, prompter)
	if err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	result.PassedCount, result.FailedCount = countVerdicts(answers)
	decision, err := service.askForDecision(ctx, runID, result, prompter)
	if err != nil {
		return verifymodels.AcceptanceResult{}, err
	}

	// 7. Save every label of this session in one append.
	labels := service.buildLabels(outputs.Summary, runID, session, samples, answers)
	if err := service.saveLabels(runID, session, labels); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}

	// 8. Check the framework again after a "yes", record the gate and finish or block the simulate phase.
	return service.recordDecision(ctx, result, decision)
}

// acceptProofOrFail accepts an n8n run from its proof sheet when its transcript was not found, and returns the load
// error for every other run.
func (service *acceptanceService) acceptProofOrFail(ctx context.Context, runID string, loadErr error, prompter types.Prompter) (verifymodels.AcceptanceResult, error) {
	if proof := service.proofOfRunWithoutTranscript(runID, loadErr); proof != nil {
		return service.acceptProofOnlyRun(ctx, runID, proof, prompter)
	}
	return verifymodels.AcceptanceResult{}, loadErr
}

// proofOfRunWithoutTranscript returns the proof sheet of an n8n run whose transcript was not found (loadErr), read
// from the run's own result.json, or nil for any other run or error.
func (service *acceptanceService) proofOfRunWithoutTranscript(runID string, loadErr error) *verifymodels.ProofSheet {
	var notFound *verifyerrors.ErrSimulationRunNotFound
	if !errors.As(loadErr, &notFound) {
		return nil
	}
	run, err := service.simulationOutputReader.FindRun(runID)
	if err != nil || run == nil || run.Target == nil || run.Layer.Simulation == nil {
		return nil
	}
	if !strings.EqualFold(run.Target.Framework, intakemodels.FrameworkN8n) {
		return nil
	}
	return run.Layer.Simulation.Proof
}

// acceptProofOnlyRun asks the person once whether to accept an n8n run proved by its proof sheet, then records the
// decision like any acceptance. There are no message samples to rate: the proof ran every scenario in the container.
func (service *acceptanceService) acceptProofOnlyRun(ctx context.Context, runID string, proof *verifymodels.ProofSheet, prompter types.Prompter) (verifymodels.AcceptanceResult, error) {
	if err := service.makeSureSimulatePhaseIsRunning(ctx); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	passed, total := proofRowCounts(proof)
	recommended := sharedmodels.ConfirmAnswerNo
	if passed == total {
		recommended = sharedmodels.ConfirmAnswerYes
	}
	question := sharedmodels.Question{ID: acceptanceDecisionQuestionID, Slot: acceptanceDecisionQuestionID, Kind: sharedmodels.QuestionKindConfirm,
		Text:    fmt.Sprintf("Accept simulation %s and allow deploy? The n8n workflow ran in the pinned n8n container: %d of %d proof checks passed.", runID, passed, total),
		Default: sharedmodels.ConfirmAnswerNo, Recommended: recommended, Why: "Accepting passes the simulation_accepted gate."}
	decision, err := askAcceptanceQuestion(prompter, question)
	if err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	if err := guardDecisionValue(decision); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	return service.recordDecision(ctx, newAcceptanceResult(runID, 1, nil), decision)
}

// proofRowCounts counts the passed rows and the rows that were checked (not "not done").
func proofRowCounts(proof *verifymodels.ProofSheet) (int, int) {
	passed, total := 0, 0
	for _, row := range proof.Rows {
		if row.Status == verifymodels.ProofStatusNotDone {
			continue
		}
		total++
		if row.Status == verifymodels.ProofStatusPassed {
			passed++
		}
	}
	return passed, total
}

// resolveRunID returns the given run id, or the L3 run id of the latest verify report when it is blank.
func (service *acceptanceService) resolveRunID(simulationRunID string) (string, error) {
	if strings.TrimSpace(simulationRunID) != "" {
		return simulationRunID, nil
	}
	report, err := service.reportRepository.FindLatestReport()
	if errors.Is(err, fs.ErrNotExist) {
		return "", verifyerrors.NewErrNoSimulationRun()
	}
	if err != nil {
		service.logger.Error("loading the verify report failed", "error", err)
		return "", verifyerrors.NewErrLoadingAcceptanceInput("verify report", err)
	}
	if report == nil {
		return "", verifyerrors.NewErrNoSimulationRun()
	}
	layer, found := report.Layers[verifymodels.LayerL3]
	if !found || layer.Simulation == nil || strings.TrimSpace(layer.Simulation.RunID) == "" {
		return "", verifyerrors.NewErrNoSimulationRun()
	}
	if err := guardRunIDFormat(layer.Simulation.RunID); err != nil {
		return "", err
	}
	return layer.Simulation.RunID, nil
}

// loadCompletedRun reads the three harness files of the run and checks the run is the right one and finished.
func (service *acceptanceService) loadCompletedRun(runID string) (*verifymodels.SimulationOutputs, error) {
	outputs, err := service.simulationOutputReader.FindOutputs(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, verifyerrors.NewErrSimulationRunNotFound(runID)
	}
	var unreadable *simulateerrors.ErrSimulationOutputUnreadable
	if errors.As(err, &unreadable) {
		service.logger.Error("simulation output is unreadable", "run_id", runID, "error", err)
		return nil, err
	}
	if err != nil {
		service.logger.Error("loading the simulation run failed", "run_id", runID, "error", err)
		return nil, verifyerrors.NewErrLoadingAcceptanceInput("simulation run "+runID, err)
	}
	if err := guardSummaryMatchesRun(outputs.Summary, runID); err != nil {
		return nil, err
	}
	if err := guardRunCompleted(outputs.Summary, runID); err != nil {
		return nil, err
	}
	return outputs, nil
}

// nextSessionNumber is one more than the highest session already saved for this run (1 when none).
func (service *acceptanceService) nextSessionNumber(runID string) (int, error) {
	savedLabels, err := service.acceptanceRepository.FindAcceptanceLabels()
	var decodeError *verifyrepositories.AcceptanceDecodeError
	if errors.As(err, &decodeError) {
		service.logger.Error("acceptance labels are corrupt", "run_id", runID, "path", decodeError.Path, "line", decodeError.Line)
		return 0, verifyerrors.NewErrAcceptanceLabelsCorrupt(decodeError.Path, decodeError.Line, decodeError.Err)
	}
	if err != nil {
		service.logger.Error("loading the acceptance labels failed", "error", err)
		return 0, verifyerrors.NewErrLoadingAcceptanceInput("acceptance labels", err)
	}
	highestSession := 0
	for _, label := range savedLabels {
		if label.SimulationRunID == runID && label.Session > highestSession {
			highestSession = label.Session
		}
	}
	return highestSession + 1, nil
}

// newAcceptanceResult starts the result with the sample counts.
func newAcceptanceResult(runID string, session int, samples []verifymodels.AcceptanceSample) verifymodels.AcceptanceResult {
	result := verifymodels.AcceptanceResult{SimulationRunID: runID, Session: session, LabelsPath: verifymodels.AcceptanceLabelsFile}
	for _, sample := range samples {
		if sample.Kind == verifymodels.AcceptanceSampleKindEdge {
			result.EdgeCount++
		} else {
			result.RepresentativeCount++
		}
	}
	return result
}

// fillSampleTexts sets Output and Shown on every sample: redacted first, then cut to size.
func (service *acceptanceService) fillSampleTexts(samples []verifymodels.AcceptanceSample, outputs *verifymodels.SimulationOutputs) {
	location := loadSummaryLocation(outputs.Summary.TimeZone)
	for index := range samples {
		sample := &samples[index]
		timeText := sample.At.In(location).Format(acceptanceTimeLayout)
		if sample.LedgerIndex < 0 {
			failure := outputs.Summary.Failures[0] // the selector only ever picks the first failure
			message := cutTextToRunes(shared.RedactText(failure.Message, service.secretScanner), MaximumPreviewRunes)
			sample.Shown = fmt.Sprintf("%s · fire %d would fail: %s: %s", timeText, failure.Fire, failure.Reason, message)
			continue
		}
		redactedPayload := shared.RedactText(compactPayloadText(outputs.Ledger[sample.LedgerIndex].Payload), service.secretScanner)
		sample.Output = cutTextToBytes(redactedPayload, MaximumStoredOutputBytes)
		sample.Shown = fmt.Sprintf("%s · %s would call %s.%s: %s", timeText, sample.NodeID,
			sample.Connector, sample.Operation, cutTextToRunes(redactedPayload, MaximumPreviewRunes))
	}
}

// loadSummaryLocation returns the summary's time zone, or UTC when it is blank or cannot be loaded.
func loadSummaryLocation(timeZone string) *time.Location {
	if strings.TrimSpace(timeZone) == "" {
		return time.UTC
	}
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		return time.UTC
	}
	return location
}

// cutTextToRunes keeps at most maximumRunes characters and adds the truncation suffix when it cut.
func cutTextToRunes(text string, maximumRunes int) string {
	if utf8.RuneCountInString(text) <= maximumRunes {
		return text
	}
	runesKept := 0
	for byteOffset := range text {
		if runesKept == maximumRunes {
			return text[:byteOffset] + TruncationSuffix
		}
		runesKept++
	}
	return text
}

// cutTextToBytes keeps at most maximumBytes bytes, never splitting a character, and adds the suffix when it cut.
func cutTextToBytes(text string, maximumBytes int) string {
	if len(text) <= maximumBytes {
		return text
	}
	cutAt := maximumBytes
	for cutAt > 0 && !utf8.RuneStart(text[cutAt]) {
		cutAt--
	}
	return text[:cutAt] + TruncationSuffix
}

// makeSureSimulatePhaseIsRunning starts the simulate phase unless it is already running. The phase start checks the
// framework; a phase that is already running is checked here. Accepting is a stage of its own for the check.
func (service *acceptanceService) makeSureSimulatePhaseIsRunning(ctx context.Context) error {
	if err := service.guardAcceptance(ctx, intake.FrameworkCheckStart); err != nil {
		return err
	}
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return err
	}
	if state.Phases[sharedmodels.PhaseSimulate].Status == sharedmodels.PhaseStatusRunning {
		return service.phaseService.ContinuePhase(sharedmodels.PhaseSimulate)
	}
	return service.phaseService.StartPhase(sharedmodels.PhaseSimulate)
}

// guardAcceptance checks the framework at the start or the end of the acceptance.
func (service *acceptanceService) guardAcceptance(ctx context.Context, moment string) error {
	return intake.GuardStage(ctx, service.frameworkChangeService, nil, intake.FrameworkStageAcceptance, moment)
}

// guardAcceptanceEnd checks the framework at the end of the acceptance for both decisions: a rejection is also a
// finished stage and must not mark or block anything for another product.
func (service *acceptanceService) guardAcceptanceEnd(ctx context.Context) error {
	return service.guardAcceptance(ctx, intake.FrameworkCheckEnd)
}

// askAboutEverySample asks the verdict and the reason of each sample, checking for cancel before each one.
func (service *acceptanceService) askAboutEverySample(ctx context.Context, samples []verifymodels.AcceptanceSample, prompter types.Prompter) ([]acceptanceAnswer, error) {
	answers := []acceptanceAnswer{}
	for index, sample := range samples {
		if err := guardNotCancelled(ctx); err != nil {
			return nil, err
		}
		verdictText, err := askAcceptanceQuestion(prompter, newVerdictQuestion(sample, index+1, len(samples)))
		if err != nil {
			return nil, err
		}
		if err := guardVerdictValue(verdictText); err != nil {
			return nil, err
		}
		reasonText, err := askAcceptanceQuestion(prompter, newReasonQuestion(sample))
		if err != nil {
			return nil, err
		}
		if err := guardReasonNotBlank(reasonText); err != nil {
			return nil, err
		}
		reason := shared.RedactText(strings.TrimSpace(reasonText), service.secretScanner)
		answers = append(answers, acceptanceAnswer{verdict: verdictText, reason: reason})
	}
	return answers, nil
}

// askForDecision asks the final accept question and returns "yes" or "no".
func (service *acceptanceService) askForDecision(ctx context.Context, runID string, result verifymodels.AcceptanceResult, prompter types.Prompter) (string, error) {
	if err := guardNotCancelled(ctx); err != nil {
		return "", err
	}
	totalCount := result.PassedCount + result.FailedCount
	recommended := sharedmodels.ConfirmAnswerNo
	if result.FailedCount == 0 {
		recommended = sharedmodels.ConfirmAnswerYes
	}
	question := sharedmodels.Question{
		ID:   acceptanceDecisionQuestionID,
		Slot: acceptanceDecisionQuestionID,
		Text: fmt.Sprintf("Accept simulation %s (%d of %d thumbs up) and allow deploy?", runID, result.PassedCount, totalCount),
		Kind: sharedmodels.QuestionKindConfirm, Default: sharedmodels.ConfirmAnswerNo, Recommended: recommended,
		Why: "Accepting passes the simulation_accepted gate.",
	}
	decision, err := askAcceptanceQuestion(prompter, question)
	if err != nil {
		return "", err
	}
	if err := guardDecisionValue(decision); err != nil {
		return "", err
	}
	return decision, nil
}

// askAcceptanceQuestion asks one question and returns its first answer value ("" when there is none).
func askAcceptanceQuestion(prompter types.Prompter, question sharedmodels.Question) (string, error) {
	answer, err := prompter.Ask(question)
	if err != nil {
		return "", err
	}
	if len(answer.Values) == 0 {
		return "", nil
	}
	return answer.Values[0], nil
}

// newVerdictQuestion builds the thumbs up / thumbs down question of one sample.
func newVerdictQuestion(sample verifymodels.AcceptanceSample, number int, total int) sharedmodels.Question {
	kindText := sample.Kind
	if sample.Kind == verifymodels.AcceptanceSampleKindEdge {
		kindText = sample.Kind + ", " + sample.EdgeReason
	}
	questionID := "acceptance." + sample.ID + ".verdict"
	return sharedmodels.Question{
		ID:   questionID,
		Slot: questionID,
		Text: fmt.Sprintf("%s (%d of %d, %s): %s", sample.ID, number, total, kindText, sample.Shown),
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: verifymodels.AcceptanceVerdictPass, Label: "Thumbs up", Description: "this is what I want"},
			{Value: verifymodels.AcceptanceVerdictFail, Label: "Thumbs down", Description: "this is not what I want"},
		},
		Why: "Your rating becomes a labeled example that calibrates the judge.",
	}
}

// newReasonQuestion builds the free-text "why" question of one sample.
func newReasonQuestion(sample verifymodels.AcceptanceSample) sharedmodels.Question {
	questionID := "acceptance." + sample.ID + ".reason"
	return sharedmodels.Question{
		ID:   questionID,
		Slot: questionID,
		Text: "Why? One sentence about " + sample.ID + ".",
		Kind: sharedmodels.QuestionKindFreeText,
		Why:  "The reason tells the judge what to look for.",
	}
}

// countVerdicts counts thumbs up and thumbs down.
func countVerdicts(answers []acceptanceAnswer) (int, int) {
	passedCount, failedCount := 0, 0
	for _, answer := range answers {
		if answer.verdict == verifymodels.AcceptanceVerdictPass {
			passedCount++
		} else {
			failedCount++
		}
	}
	return passedCount, failedCount
}

// buildLabels turns the samples and the answers into the labels of this session.
func (service *acceptanceService) buildLabels(summary verifymodels.SimulationSummary, runID string, session int, samples []verifymodels.AcceptanceSample, answers []acceptanceAnswer) []verifymodels.AcceptanceLabel {
	labels := []verifymodels.AcceptanceLabel{}
	for index, sample := range samples {
		labels = append(labels, verifymodels.AcceptanceLabel{
			SchemaVersion: verifymodels.CurrentAcceptanceLabelSchemaVersion, SimulationRunID: runID, Session: session,
			Workflow: summary.Workflow, WorkflowVersion: summary.WorkflowVersion,
			SampleID: sample.ID, OutputID: sample.OutputID, Kind: sample.Kind, EdgeReason: sample.EdgeReason,
			FireRunID: sample.FireRunID, NodeID: sample.NodeID, Connector: sample.Connector, Operation: sample.Operation,
			At: sample.At, Output: sample.Output, Shown: sample.Shown,
			Verdict: answers[index].verdict, Accepted: answers[index].verdict == verifymodels.AcceptanceVerdictPass,
			Reason: answers[index].reason, LabeledAt: service.currentTime(), LabeledBy: verifymodels.AcceptanceLabeledByUser,
		})
	}
	return labels
}

// saveLabels appends every label in one call and logs the outcome.
func (service *acceptanceService) saveLabels(runID string, session int, labels []verifymodels.AcceptanceLabel) error {
	if err := service.acceptanceRepository.AppendAcceptanceLabels(labels); err != nil {
		service.logger.Error("saving acceptance labels failed", "run_id", runID, "error", err)
		return verifyerrors.NewErrSavingAcceptanceLabels(err)
	}
	service.logger.Info("acceptance labels saved", "run_id", runID, "label_count", len(labels), "session", session)
	return nil
}

// recordDecision records the gate, then completes the simulate phase (yes) or blocks it (no).
func (service *acceptanceService) recordDecision(ctx context.Context, result verifymodels.AcceptanceResult, decision string) (verifymodels.AcceptanceResult, error) {
	if err := service.guardAcceptanceEnd(ctx); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	if decision != sharedmodels.ConfirmAnswerYes {
		if err := intake.GuardStage(ctx, service.frameworkChangeService, nil, intake.FrameworkStageSimulate, intake.FrameworkCheckEnd); err != nil {
			return verifymodels.AcceptanceResult{}, err
		}
	}
	totalCount := result.PassedCount + result.FailedCount
	gateDecision := sharedmodels.GateDecisionRejected
	result.Decision = verifymodels.AcceptanceDecisionRejected
	if decision == sharedmodels.ConfirmAnswerYes {
		gateDecision = sharedmodels.GateDecisionApproved
		result.Decision = verifymodels.AcceptanceDecisionApproved
	}
	service.logger.Info("acceptance decision", "run_id", result.SimulationRunID, "decision", result.Decision,
		"passed_count", result.PassedCount, "failed_count", result.FailedCount)

	gate := sharedmodels.GateRecord{
		Gate: sharedmodels.GateSimulationAccepted, Decision: gateDecision, DecidedBy: sharedmodels.GateDeciderUser,
		Note: fmt.Sprintf("%d of %d samples passed; run %s", result.PassedCount, totalCount, result.SimulationRunID),
	}
	if err := service.phaseService.RecordGate(gate); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	if gateDecision == sharedmodels.GateDecisionApproved {
		if err := service.phaseService.CompletePhase(sharedmodels.PhaseSimulate); err != nil {
			return verifymodels.AcceptanceResult{}, err
		}
		return result, nil
	}
	reason := fmt.Sprintf("user rejected simulation %s: %d of %d samples failed", result.SimulationRunID, result.FailedCount, totalCount)
	if err := service.phaseService.BlockPhase(sharedmodels.PhaseSimulate, reason); err != nil {
		return verifymodels.AcceptanceResult{}, err
	}
	return result, verifyerrors.NewErrSimulationRejected(result.SimulationRunID, result.PassedCount, totalCount)
}

// How many samples the user is shown.
const (
	minimumRepresentativeSamples = 5
	maximumRepresentativeSamples = 10
	maximumEdgeSamples           = 2
)

// Transcript event types the edge rules look at.
const (
	acceptanceFireStartedEvent    = "fire_started"
	acceptanceFaultInjectedEvent  = "fault_injected"
	acceptanceProcessKilledEvent  = "process_killed"
	acceptanceFailureOutputPrefix = "failure:"
	acceptanceLedgerOutputPrefix  = "ledger:"
)

// acceptanceStratumKey names one group of ledger entries. It is a struct of three fields (not a joined
// text), so ("a|b","c") and ("a","b|c") stay different groups.
type acceptanceStratumKey struct {
	nodeID    string
	connector string
	operation string
}

// acceptanceFireEventData is the part of a fire_started or fault event the selector reads.
type acceptanceFireEventData struct {
	Fire      int    `json:"fire"`
	FireRunID string `json:"fire_run_id"`
}

// SelectAcceptanceSamples picks representatives (stratified, spread over time) and edge cases from one
// simulation run. It is pure and deterministic: the same run always gives the same samples. The caller fills
// Output and Shown.
func SelectAcceptanceSamples(run verifymodels.SimulationOutputs) []verifymodels.AcceptanceSample {
	// 1. Pick the representative ledger positions, in ledger order.
	representativeIndexes := pickRepresentativeIndexes(run.Ledger, run.Summary.Seed)

	// 2. Pick the edge cases, skipping entries that are already representatives.
	edgeSamples := pickEdgeSamples(run, representativeIndexes)

	// 3. Representatives first, then edges, with ids S01, S02 ...
	samples := []verifymodels.AcceptanceSample{}
	for _, ledgerIndex := range representativeIndexes {
		sample := newLedgerAcceptanceSample(run.Ledger, ledgerIndex)
		sample.Kind = verifymodels.AcceptanceSampleKindRepresentative
		samples = append(samples, sample)
	}
	samples = append(samples, edgeSamples...)
	for index := range samples {
		samples[index].ID = fmt.Sprintf("S%02d", index+1)
	}
	return samples
}

// pickRepresentativeIndexes returns the chosen ledger positions in ascending order.
func pickRepresentativeIndexes(ledger []verifymodels.LedgerEntry, seed int64) []int {
	strata := groupLedgerIntoStrata(ledger)
	target := representativeTarget(len(ledger), len(strata))
	quotas := shareOutQuotas(strata, target)

	chosenIndexes := []int{}
	for stratumNumber, stratum := range strata {
		positions := spreadPositions(len(stratum), quotas[stratumNumber], seed)
		for _, position := range positions {
			chosenIndexes = append(chosenIndexes, stratum[position])
		}
	}
	sort.Ints(chosenIndexes)
	return chosenIndexes
}

// groupLedgerIntoStrata groups ledger positions by (node, connector, operation), in first-seen order.
func groupLedgerIntoStrata(ledger []verifymodels.LedgerEntry) [][]int {
	strata := [][]int{}
	stratumNumbers := map[acceptanceStratumKey]int{}
	for ledgerIndex, entry := range ledger {
		key := acceptanceStratumKey{nodeID: entry.NodeID, connector: entry.Connector, operation: entry.Operation}
		stratumNumber, found := stratumNumbers[key]
		if !found {
			stratumNumber = len(strata)
			stratumNumbers[key] = stratumNumber
			strata = append(strata, []int{})
		}
		strata[stratumNumber] = append(strata[stratumNumber], ledgerIndex)
	}
	return strata
}

// representativeTarget is min(pool size, clamp(stratum count, 5, 10)).
func representativeTarget(poolSize int, strataCount int) int {
	target := strataCount
	if target < minimumRepresentativeSamples {
		target = minimumRepresentativeSamples
	}
	if target > maximumRepresentativeSamples {
		target = maximumRepresentativeSamples
	}
	if poolSize < target {
		return poolSize
	}
	return target
}

// shareOutQuotas gives every stratum target/strata picks (the first target%strata get one more), caps each at the
// stratum size, then hands leftover picks one at a time, in stratum order, to strata with unpicked entries.
func shareOutQuotas(strata [][]int, target int) []int {
	quotas := make([]int, len(strata))
	if len(strata) == 0 {
		return quotas
	}
	baseQuota := target / len(strata)
	extraStrata := target % len(strata)
	pickedSoFar := 0
	for stratumNumber, stratum := range strata {
		quota := baseQuota
		if stratumNumber < extraStrata {
			quota++
		}
		if quota > len(stratum) {
			quota = len(stratum)
		}
		quotas[stratumNumber] = quota
		pickedSoFar += quota
	}
	return handOutLeftoverPicks(strata, quotas, target-pickedSoFar)
}

// handOutLeftoverPicks adds one pick at a time, in stratum order, until none are left or every stratum is full.
func handOutLeftoverPicks(strata [][]int, quotas []int, picksLeft int) []int {
	for picksLeft > 0 {
		handedOutThisRound := 0
		for stratumNumber, stratum := range strata {
			if picksLeft == 0 {
				break
			}
			if quotas[stratumNumber] < len(stratum) {
				quotas[stratumNumber]++
				picksLeft--
				handedOutThisRound++
			}
		}
		if handedOutThisRound == 0 {
			break // every stratum is full
		}
	}
	return quotas
}

// spreadPositions returns pickCount positions in [0, size): (j*size)/pickCount plus a seed offset smaller than
// the step, so the picks are spread evenly and always inside the stratum.
func spreadPositions(size int, pickCount int, seed int64) []int {
	positions := []int{}
	if pickCount == 0 {
		return positions
	}
	step := int64(size / pickCount)
	offset := ((seed % step) + step) % step // never negative, even for a negative seed
	for pickNumber := 0; pickNumber < pickCount; pickNumber++ {
		position := (pickNumber*size)/pickCount + int(offset)
		positions = append(positions, position)
	}
	return positions
}

// newLedgerAcceptanceSample describes one ledger entry as a sample (kind and id are set by the caller).
func newLedgerAcceptanceSample(ledger []verifymodels.LedgerEntry, ledgerIndex int) verifymodels.AcceptanceSample {
	entry := ledger[ledgerIndex]
	return verifymodels.AcceptanceSample{
		OutputID:    fmt.Sprintf("%s%d", acceptanceLedgerOutputPrefix, ledgerIndex+1),
		LedgerIndex: ledgerIndex,
		FireRunID:   entry.RunID,
		NodeID:      entry.NodeID,
		Connector:   entry.Connector,
		Operation:   entry.Operation,
		At:          entry.At,
	}
}

// pickEdgeSamples walks the six edge rules in order: at most one candidate per rule, at most two edges.
func pickEdgeSamples(run verifymodels.SimulationOutputs, representativeIndexes []int) []verifymodels.AcceptanceSample {
	alreadyChosen := map[int]bool{}
	for _, ledgerIndex := range representativeIndexes {
		alreadyChosen[ledgerIndex] = true
	}

	edges := []verifymodels.AcceptanceSample{}
	if len(run.Summary.Failures) > 0 {
		edges = append(edges, newFailedFireSample(run.Summary.Failures[0]))
	}
	// The five ledger rules, in priority order. Each helper does nothing when the edge limit is reached.
	duplicateIndex, duplicateFound := findSecondDuplicateKeyEntry(run)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, verifymodels.AcceptanceEdgeReasonDuplicateKey, duplicateIndex, duplicateFound)
	missingIndex, missingFound := findFirstMissingKeyEntry(run.Ledger)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, verifymodels.AcceptanceEdgeReasonMissingKey, missingIndex, missingFound)
	faultedIndex, faultedFound := findFirstFaultedFireEntry(run)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, verifymodels.AcceptanceEdgeReasonFaultedFire, faultedIndex, faultedFound)
	largestIndex, largestFound := findPayloadExtremeEntry(run.Ledger, true)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, verifymodels.AcceptanceEdgeReasonLargestOutput, largestIndex, largestFound)
	smallestIndex, smallestFound := findPayloadExtremeEntry(run.Ledger, false)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, verifymodels.AcceptanceEdgeReasonSmallestOutput, smallestIndex, smallestFound)
	return markAsEdges(edges)
}

// addLedgerEdge adds one ledger entry as an edge sample unless it was not found, is already chosen, or the limit is reached.
func addLedgerEdge(edges []verifymodels.AcceptanceSample, alreadyChosen map[int]bool, ledger []verifymodels.LedgerEntry, reason string, ledgerIndex int, found bool) []verifymodels.AcceptanceSample {
	if len(edges) >= maximumEdgeSamples || !found || alreadyChosen[ledgerIndex] {
		return edges
	}
	alreadyChosen[ledgerIndex] = true
	edge := newLedgerAcceptanceSample(ledger, ledgerIndex)
	edge.EdgeReason = reason
	return append(edges, edge)
}

// markAsEdges sets the edge kind on every sample.
func markAsEdges(edges []verifymodels.AcceptanceSample) []verifymodels.AcceptanceSample {
	for index := range edges {
		edges[index].Kind = verifymodels.AcceptanceSampleKindEdge
	}
	return edges
}

// newFailedFireSample describes a failed fire (it has no ledger entry).
func newFailedFireSample(failure verifymodels.SimulationFailure) verifymodels.AcceptanceSample {
	return verifymodels.AcceptanceSample{
		OutputID:    acceptanceFailureOutputPrefix + failure.FireRunID,
		EdgeReason:  verifymodels.AcceptanceEdgeReasonFailedFire,
		LedgerIndex: -1,
		Fire:        failure.Fire,
		FireRunID:   failure.FireRunID,
		At:          failure.ScheduledAt,
	}
}

// findSecondDuplicateKeyEntry returns the second ledger entry that has the first duplicate key of the summary.
func findSecondDuplicateKeyEntry(run verifymodels.SimulationOutputs) (int, bool) {
	if len(run.Summary.Ledger.DuplicateKeys) == 0 {
		return 0, false
	}
	duplicateKey := run.Summary.Ledger.DuplicateKeys[0]
	if strings.TrimSpace(duplicateKey) == "" {
		return 0, false
	}
	occurrences := 0
	for ledgerIndex, entry := range run.Ledger {
		if entry.IdempotencyKey != duplicateKey {
			continue
		}
		occurrences++
		if occurrences == 2 {
			return ledgerIndex, true
		}
	}
	return 0, false
}

// findFirstMissingKeyEntry returns the first ledger entry with a blank idempotency key.
func findFirstMissingKeyEntry(ledger []verifymodels.LedgerEntry) (int, bool) {
	for ledgerIndex, entry := range ledger {
		if strings.TrimSpace(entry.IdempotencyKey) == "" {
			return ledgerIndex, true
		}
	}
	return 0, false
}

// findFirstFaultedFireEntry returns the first ledger entry whose fire had a fault_injected or process_killed event.
// An event is matched to the entry through the fire_run_id of that fire's fire_started events.
func findFirstFaultedFireEntry(run verifymodels.SimulationOutputs) (int, bool) {
	faultedFires, runIDsOfFire := collectFaultedFires(run.Transcript)
	for ledgerIndex, entry := range run.Ledger {
		for fire := range faultedFires {
			if runIDsOfFire[fire][entry.RunID] {
				return ledgerIndex, true
			}
		}
	}
	return 0, false
}

// collectFaultedFires returns the fires that had a fault or a kill, and the fire_run_ids each fire started.
func collectFaultedFires(transcript []verifymodels.TranscriptEvent) (map[int]bool, map[int]map[string]bool) {
	faultedFires := map[int]bool{}
	runIDsOfFire := map[int]map[string]bool{}
	for _, event := range transcript {
		data, decoded := decodeFireEventData(event)
		if !decoded {
			continue
		}
		if event.Type == acceptanceFaultInjectedEvent || event.Type == acceptanceProcessKilledEvent {
			faultedFires[data.Fire] = true
		}
		if event.Type == acceptanceFireStartedEvent && data.FireRunID != "" {
			addRunIDToFire(runIDsOfFire, data)
		}
	}
	return faultedFires, runIDsOfFire
}

// addRunIDToFire remembers that a fire started a run id.
func addRunIDToFire(runIDsOfFire map[int]map[string]bool, data acceptanceFireEventData) {
	if runIDsOfFire[data.Fire] == nil {
		runIDsOfFire[data.Fire] = map[string]bool{}
	}
	runIDsOfFire[data.Fire][data.FireRunID] = true
}

// decodeFireEventData reads fire and fire_run_id from an event; data that does not decode is ignored.
func decodeFireEventData(event verifymodels.TranscriptEvent) (acceptanceFireEventData, bool) {
	var data acceptanceFireEventData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return acceptanceFireEventData{}, false
	}
	return data, true
}

// findPayloadExtremeEntry returns the entry with the longest (or shortest) compact payload, earliest on ties.
func findPayloadExtremeEntry(ledger []verifymodels.LedgerEntry, wantLongest bool) (int, bool) {
	if len(ledger) == 0 {
		return 0, false
	}
	bestIndex := 0
	bestLength := len(compactPayloadText(ledger[0].Payload))
	for ledgerIndex := 1; ledgerIndex < len(ledger); ledgerIndex++ {
		length := len(compactPayloadText(ledger[ledgerIndex].Payload))
		isBetter := length > bestLength
		if !wantLongest {
			isBetter = length < bestLength
		}
		if isBetter {
			bestIndex, bestLength = ledgerIndex, length
		}
	}
	return bestIndex, true
}

// compactPayloadText returns the payload as compact JSON. Text that is not valid JSON is returned trimmed.
func compactPayloadText(payload json.RawMessage) string {
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, payload); err != nil {
		return strings.TrimSpace(string(payload))
	}
	return compacted.String()
}
