package services

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
)

// Limits and wording of the text shown to the user and saved with each label.
const (
	maximumPreviewRunes      = 500
	maximumStoredOutputBytes = 65536
	truncationSuffix         = " … (truncated)"
	acceptanceTimeLayout     = "Mon 2006-01-02 15:04 MST"
)

// AcceptanceService shows the user a sample of a simulation's outputs and records their labels and the gate.
type AcceptanceService interface {
	// CollectAcceptance asks about every sample of one simulation run, saves the labels and records the
	// simulation_accepted gate. A blank run id means the L3 run of the latest verify report.
	CollectAcceptance(ctx context.Context, simulationRunID string, prompter Prompter) (models.AcceptanceResult, error)
}

type acceptanceService struct {
	phaseService           PhaseService
	reportRepository       repositories.ReportRepository
	simulationOutputReader repositories.SimulationOutputReader
	acceptanceRepository   repositories.AcceptanceRepository
	secretScanner          SecretScanner
	logger                 *slog.Logger
	currentTime            func() time.Time
}

// acceptanceAnswer is what the user said about one sample.
type acceptanceAnswer struct {
	verdict string
	reason  string
}

// NewAcceptanceService is the factory for AcceptanceService. A nil secretScanner means the built-in scanner.
func NewAcceptanceService(
	phaseService PhaseService,
	reportRepository repositories.ReportRepository,
	simulationOutputReader repositories.SimulationOutputReader,
	acceptanceRepository repositories.AcceptanceRepository,
	secretScanner SecretScanner,
	logger *slog.Logger,
	currentTime func() time.Time,
) AcceptanceService {
	return &acceptanceService{
		phaseService:           phaseService,
		reportRepository:       reportRepository,
		simulationOutputReader: simulationOutputReader,
		acceptanceRepository:   acceptanceRepository,
		secretScanner:          secretScanner,
		logger:                 logger,
		currentTime:            currentTime,
	}
}

// CollectAcceptance is `forge accept`: it reads a finished simulation, asks the user to rate a sample of its
// outputs, saves the ratings as labels and records the simulation_accepted gate.
func (service *acceptanceService) CollectAcceptance(ctx context.Context, simulationRunID string, prompter Prompter) (models.AcceptanceResult, error) {
	// 1. Check the input before any file is read.
	if strings.TrimSpace(simulationRunID) != "" {
		if err := guardRunIDFormat(simulationRunID); err != nil {
			return models.AcceptanceResult{}, err
		}
	}
	if err := guardPrompterIsPresent(prompter); err != nil {
		return models.AcceptanceResult{}, err
	}

	// 2. Find the run: the one given, or the L3 run of the latest verify report.
	runID, err := service.resolveRunID(simulationRunID)
	if err != nil {
		return models.AcceptanceResult{}, err
	}

	// 3. Read the run, which must be a completed one, and the labels saved so far.
	outputs, err := service.loadCompletedRun(runID)
	if err != nil {
		return models.AcceptanceResult{}, err
	}
	session, err := service.nextSessionNumber(runID)
	if err != nil {
		return models.AcceptanceResult{}, err
	}

	// 4. Choose the samples and write what would happen for each one.
	samples := SelectAcceptanceSamples(*outputs)
	if err := guardSamplesFound(samples, runID); err != nil {
		return models.AcceptanceResult{}, err
	}
	service.fillSampleTexts(samples, outputs)
	result := newAcceptanceResult(runID, session, samples)
	service.logger.Info("acceptance samples chosen", "run_id", runID,
		"representative_count", result.RepresentativeCount, "edge_count", result.EdgeCount)

	// 5. Make sure the simulate phase is running before asking anything.
	if err := service.makeSureSimulatePhaseIsRunning(); err != nil {
		return models.AcceptanceResult{}, err
	}

	// 6. Ask for a verdict and a reason for every sample, then for the final decision.
	answers, err := service.askAboutEverySample(ctx, samples, prompter)
	if err != nil {
		return models.AcceptanceResult{}, err
	}
	result.PassedCount, result.FailedCount = countVerdicts(answers)
	decision, err := service.askForDecision(ctx, runID, result, prompter)
	if err != nil {
		return models.AcceptanceResult{}, err
	}

	// 7. Save every label of this session in one append.
	labels := service.buildLabels(outputs.Summary, runID, session, samples, answers)
	if err := service.saveLabels(runID, session, labels); err != nil {
		return models.AcceptanceResult{}, err
	}

	// 8. Record the gate and finish or block the simulate phase.
	return service.recordDecision(result, decision)
}

// resolveRunID returns the given run id, or the L3 run id of the latest verify report when it is blank.
func (service *acceptanceService) resolveRunID(simulationRunID string) (string, error) {
	if strings.TrimSpace(simulationRunID) != "" {
		return simulationRunID, nil
	}
	report, err := service.reportRepository.FindLatestReport()
	if errors.Is(err, fs.ErrNotExist) {
		return "", apperrors.NewErrNoSimulationRun()
	}
	if err != nil {
		service.logger.Error("loading the verify report failed", "error", err)
		return "", apperrors.NewErrLoadingAcceptanceInput("verify report", err)
	}
	if report == nil {
		return "", apperrors.NewErrNoSimulationRun()
	}
	layer, found := report.Layers[models.LayerL3]
	if !found || layer.Simulation == nil || strings.TrimSpace(layer.Simulation.RunID) == "" {
		return "", apperrors.NewErrNoSimulationRun()
	}
	if err := guardRunIDFormat(layer.Simulation.RunID); err != nil {
		return "", err
	}
	return layer.Simulation.RunID, nil
}

// loadCompletedRun reads the three harness files of the run and checks the run is the right one and finished.
func (service *acceptanceService) loadCompletedRun(runID string) (*models.SimulationOutputs, error) {
	outputs, err := service.simulationOutputReader.FindOutputs(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, apperrors.NewErrSimulationRunNotFound(runID)
	}
	var unreadable *apperrors.ErrSimulationOutputUnreadable
	if errors.As(err, &unreadable) {
		return nil, err
	}
	if err != nil {
		service.logger.Error("loading the simulation run failed", "run_id", runID, "error", err)
		return nil, apperrors.NewErrLoadingAcceptanceInput("simulation run "+runID, err)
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
	var decodeError *repositories.AcceptanceDecodeError
	if errors.As(err, &decodeError) {
		return 0, apperrors.NewErrAcceptanceLabelsCorrupt(decodeError.Path, decodeError.Line, decodeError.Err)
	}
	if err != nil {
		service.logger.Error("loading the acceptance labels failed", "error", err)
		return 0, apperrors.NewErrLoadingAcceptanceInput("acceptance labels", err)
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
func newAcceptanceResult(runID string, session int, samples []models.AcceptanceSample) models.AcceptanceResult {
	result := models.AcceptanceResult{SimulationRunID: runID, Session: session, LabelsPath: models.AcceptanceLabelsFile}
	for _, sample := range samples {
		if sample.Kind == models.AcceptanceSampleKindEdge {
			result.EdgeCount++
		} else {
			result.RepresentativeCount++
		}
	}
	return result
}

// fillSampleTexts sets Output and Shown on every sample: redacted first, then cut to size.
func (service *acceptanceService) fillSampleTexts(samples []models.AcceptanceSample, outputs *models.SimulationOutputs) {
	location := loadSummaryLocation(outputs.Summary.TimeZone)
	failuresByRunID := map[string]models.SimulationFailure{}
	for _, failure := range outputs.Summary.Failures {
		failuresByRunID[failure.FireRunID] = failure
	}
	for index := range samples {
		sample := &samples[index]
		timeText := sample.At.In(location).Format(acceptanceTimeLayout)
		if sample.LedgerIndex < 0 {
			failure := failuresByRunID[sample.FireRunID]
			message := RedactText(failure.Message, service.secretScanner)
			sample.Shown = fmt.Sprintf("%s · fire %d would fail: %s: %s", timeText, failure.Fire, failure.Reason, message)
			continue
		}
		redactedPayload := RedactText(compactPayloadText(outputs.Ledger[sample.LedgerIndex].Payload), service.secretScanner)
		sample.Output = cutTextToBytes(redactedPayload, maximumStoredOutputBytes)
		sample.Shown = fmt.Sprintf("%s · %s would call %s.%s: %s", timeText, sample.NodeID,
			sample.Connector, sample.Operation, cutTextToRunes(redactedPayload, maximumPreviewRunes))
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
			return text[:byteOffset] + truncationSuffix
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
	return text[:cutAt] + truncationSuffix
}

// makeSureSimulatePhaseIsRunning starts the simulate phase unless it is already running.
func (service *acceptanceService) makeSureSimulatePhaseIsRunning() error {
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return err
	}
	if state.Phases[models.PhaseSimulate].Status == models.PhaseStatusRunning {
		return nil
	}
	return service.phaseService.StartPhase(models.PhaseSimulate)
}

// askAboutEverySample asks the verdict and the reason of each sample, checking for cancel before each one.
func (service *acceptanceService) askAboutEverySample(ctx context.Context, samples []models.AcceptanceSample, prompter Prompter) ([]acceptanceAnswer, error) {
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
		reason := RedactText(strings.TrimSpace(reasonText), service.secretScanner)
		answers = append(answers, acceptanceAnswer{verdict: verdictText, reason: reason})
	}
	return answers, nil
}

// askForDecision asks the final accept question and returns "yes" or "no".
func (service *acceptanceService) askForDecision(ctx context.Context, runID string, result models.AcceptanceResult, prompter Prompter) (string, error) {
	if err := guardNotCancelled(ctx); err != nil {
		return "", err
	}
	totalCount := result.PassedCount + result.FailedCount
	recommended := models.ConfirmAnswerNo
	if result.FailedCount == 0 {
		recommended = models.ConfirmAnswerYes
	}
	question := models.Question{
		ID:   "acceptance.decision",
		Slot: "acceptance.decision",
		Text: fmt.Sprintf("Accept simulation %s (%d of %d thumbs up) and allow deploy?", runID, result.PassedCount, totalCount),
		Kind: models.QuestionKindConfirm, Default: models.ConfirmAnswerNo, Recommended: recommended,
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
func askAcceptanceQuestion(prompter Prompter, question models.Question) (string, error) {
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
func newVerdictQuestion(sample models.AcceptanceSample, number int, total int) models.Question {
	kindText := sample.Kind
	if sample.Kind == models.AcceptanceSampleKindEdge {
		kindText = sample.Kind + ", " + sample.EdgeReason
	}
	questionID := "acceptance." + sample.ID + ".verdict"
	return models.Question{
		ID:   questionID,
		Slot: questionID,
		Text: fmt.Sprintf("%s (%d of %d, %s): %s", sample.ID, number, total, kindText, sample.Shown),
		Kind: models.QuestionKindSingleChoice,
		Options: []models.QuestionOption{
			{Value: models.AcceptanceVerdictPass, Label: "Thumbs up", Description: "this is what I want"},
			{Value: models.AcceptanceVerdictFail, Label: "Thumbs down", Description: "this is not what I want"},
		},
		Why: "Your rating becomes a labeled example that calibrates the judge.",
	}
}

// newReasonQuestion builds the free-text "why" question of one sample.
func newReasonQuestion(sample models.AcceptanceSample) models.Question {
	questionID := "acceptance." + sample.ID + ".reason"
	return models.Question{
		ID:   questionID,
		Slot: questionID,
		Text: "Why? One sentence about " + sample.ID + ".",
		Kind: models.QuestionKindFreeText,
		Why:  "The reason tells the judge what to look for.",
	}
}

// countVerdicts counts thumbs up and thumbs down.
func countVerdicts(answers []acceptanceAnswer) (int, int) {
	passedCount, failedCount := 0, 0
	for _, answer := range answers {
		if answer.verdict == models.AcceptanceVerdictPass {
			passedCount++
		} else {
			failedCount++
		}
	}
	return passedCount, failedCount
}

// buildLabels turns the samples and the answers into the labels of this session.
func (service *acceptanceService) buildLabels(summary models.SimulationSummary, runID string, session int, samples []models.AcceptanceSample, answers []acceptanceAnswer) []models.AcceptanceLabel {
	labels := []models.AcceptanceLabel{}
	for index, sample := range samples {
		labels = append(labels, models.AcceptanceLabel{
			SchemaVersion: models.CurrentAcceptanceLabelSchemaVersion, SimulationRunID: runID, Session: session,
			Workflow: summary.Workflow, WorkflowVersion: summary.WorkflowVersion,
			SampleID: sample.ID, OutputID: sample.OutputID, Kind: sample.Kind, EdgeReason: sample.EdgeReason,
			FireRunID: sample.FireRunID, NodeID: sample.NodeID, Connector: sample.Connector, Operation: sample.Operation,
			At: sample.At, Output: sample.Output, Shown: sample.Shown,
			Verdict: answers[index].verdict, Accepted: answers[index].verdict == models.AcceptanceVerdictPass,
			Reason: answers[index].reason, LabeledAt: service.currentTime(), LabeledBy: models.AcceptanceLabeledByUser,
		})
	}
	return labels
}

// saveLabels appends every label in one call and logs the outcome.
func (service *acceptanceService) saveLabels(runID string, session int, labels []models.AcceptanceLabel) error {
	if err := service.acceptanceRepository.AppendAcceptanceLabels(labels); err != nil {
		service.logger.Error("saving acceptance labels failed", "run_id", runID, "error", err)
		return apperrors.NewErrSavingAcceptanceLabels(err)
	}
	service.logger.Info("acceptance labels saved", "run_id", runID, "label_count", len(labels), "session", session)
	return nil
}

// recordDecision records the gate, then completes the simulate phase (yes) or blocks it (no).
func (service *acceptanceService) recordDecision(result models.AcceptanceResult, decision string) (models.AcceptanceResult, error) {
	totalCount := result.PassedCount + result.FailedCount
	gateDecision := models.GateDecisionRejected
	result.Decision = models.AcceptanceDecisionRejected
	if decision == models.ConfirmAnswerYes {
		gateDecision = models.GateDecisionApproved
		result.Decision = models.AcceptanceDecisionApproved
	}
	service.logger.Info("acceptance decision", "run_id", result.SimulationRunID, "decision", result.Decision,
		"passed_count", result.PassedCount, "failed_count", result.FailedCount)

	gate := models.GateRecord{
		Gate: models.GateSimulationAccepted, Decision: gateDecision, DecidedBy: models.GateDeciderUser,
		Note: fmt.Sprintf("%d of %d samples passed; run %s", result.PassedCount, totalCount, result.SimulationRunID),
	}
	if err := service.phaseService.RecordGate(gate); err != nil {
		return models.AcceptanceResult{}, err
	}
	if gateDecision == models.GateDecisionApproved {
		return result, service.phaseService.CompletePhase(models.PhaseSimulate)
	}
	reason := fmt.Sprintf("user rejected simulation %s: %d of %d samples failed", result.SimulationRunID, result.FailedCount, totalCount)
	if err := service.phaseService.BlockPhase(models.PhaseSimulate, reason); err != nil {
		return models.AcceptanceResult{}, err
	}
	return result, apperrors.NewErrSimulationRejected(result.SimulationRunID, result.PassedCount, totalCount)
}
