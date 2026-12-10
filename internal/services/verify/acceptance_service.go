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
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/shared"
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
	CollectAcceptance(ctx context.Context, simulationRunID string, prompter shared.Prompter) (models.AcceptanceResult, error)
}

type acceptanceService struct {
	phaseService           shared.PhaseService
	reportRepository       verifyrepositories.ReportRepository
	simulationOutputReader simulaterepositories.SimulationOutputReader
	acceptanceRepository   verifyrepositories.AcceptanceRepository
	secretScanner          shared.SecretScanner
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
	phaseService shared.PhaseService,
	reportRepository verifyrepositories.ReportRepository,
	simulationOutputReader simulaterepositories.SimulationOutputReader,
	acceptanceRepository verifyrepositories.AcceptanceRepository,
	secretScanner shared.SecretScanner,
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
func (service *acceptanceService) CollectAcceptance(ctx context.Context, simulationRunID string, prompter shared.Prompter) (models.AcceptanceResult, error) {
	// 1. Check the input before any file is read.
	if err := guardAcceptanceInput(simulationRunID, prompter); err != nil {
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
		return "", verifyerrors.NewErrNoSimulationRun()
	}
	if err != nil {
		service.logger.Error("loading the verify report failed", "error", err)
		return "", verifyerrors.NewErrLoadingAcceptanceInput("verify report", err)
	}
	if report == nil {
		return "", verifyerrors.NewErrNoSimulationRun()
	}
	layer, found := report.Layers[models.LayerL3]
	if !found || layer.Simulation == nil || strings.TrimSpace(layer.Simulation.RunID) == "" {
		return "", verifyerrors.NewErrNoSimulationRun()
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
	for index := range samples {
		sample := &samples[index]
		timeText := sample.At.In(location).Format(acceptanceTimeLayout)
		if sample.LedgerIndex < 0 {
			failure := outputs.Summary.Failures[0] // the selector only ever picks the first failure
			message := cutTextToRunes(shared.RedactText(failure.Message, service.secretScanner), maximumPreviewRunes)
			sample.Shown = fmt.Sprintf("%s · fire %d would fail: %s: %s", timeText, failure.Fire, failure.Reason, message)
			continue
		}
		redactedPayload := shared.RedactText(compactPayloadText(outputs.Ledger[sample.LedgerIndex].Payload), service.secretScanner)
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
func (service *acceptanceService) askAboutEverySample(ctx context.Context, samples []models.AcceptanceSample, prompter shared.Prompter) ([]acceptanceAnswer, error) {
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
func (service *acceptanceService) askForDecision(ctx context.Context, runID string, result models.AcceptanceResult, prompter shared.Prompter) (string, error) {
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
func askAcceptanceQuestion(prompter shared.Prompter, question models.Question) (string, error) {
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
		return verifyerrors.NewErrSavingAcceptanceLabels(err)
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
		if err := service.phaseService.CompletePhase(models.PhaseSimulate); err != nil {
			return models.AcceptanceResult{}, err
		}
		return result, nil
	}
	reason := fmt.Sprintf("user rejected simulation %s: %d of %d samples failed", result.SimulationRunID, result.FailedCount, totalCount)
	if err := service.phaseService.BlockPhase(models.PhaseSimulate, reason); err != nil {
		return models.AcceptanceResult{}, err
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
func SelectAcceptanceSamples(run models.SimulationOutputs) []models.AcceptanceSample {
	// 1. Pick the representative ledger positions, in ledger order.
	representativeIndexes := pickRepresentativeIndexes(run.Ledger, run.Summary.Seed)

	// 2. Pick the edge cases, skipping entries that are already representatives.
	edgeSamples := pickEdgeSamples(run, representativeIndexes)

	// 3. Representatives first, then edges, with ids S01, S02 ...
	samples := []models.AcceptanceSample{}
	for _, ledgerIndex := range representativeIndexes {
		sample := newLedgerAcceptanceSample(run.Ledger, ledgerIndex)
		sample.Kind = models.AcceptanceSampleKindRepresentative
		samples = append(samples, sample)
	}
	samples = append(samples, edgeSamples...)
	for index := range samples {
		samples[index].ID = fmt.Sprintf("S%02d", index+1)
	}
	return samples
}

// pickRepresentativeIndexes returns the chosen ledger positions in ascending order.
func pickRepresentativeIndexes(ledger []models.LedgerEntry, seed int64) []int {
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
func groupLedgerIntoStrata(ledger []models.LedgerEntry) [][]int {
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
func newLedgerAcceptanceSample(ledger []models.LedgerEntry, ledgerIndex int) models.AcceptanceSample {
	entry := ledger[ledgerIndex]
	return models.AcceptanceSample{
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
func pickEdgeSamples(run models.SimulationOutputs, representativeIndexes []int) []models.AcceptanceSample {
	alreadyChosen := map[int]bool{}
	for _, ledgerIndex := range representativeIndexes {
		alreadyChosen[ledgerIndex] = true
	}

	edges := []models.AcceptanceSample{}
	if len(run.Summary.Failures) > 0 {
		edges = append(edges, newFailedFireSample(run.Summary.Failures[0]))
	}
	// The five ledger rules, in priority order. Each helper does nothing when the edge limit is reached.
	duplicateIndex, duplicateFound := findSecondDuplicateKeyEntry(run)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, models.AcceptanceEdgeReasonDuplicateKey, duplicateIndex, duplicateFound)
	missingIndex, missingFound := findFirstMissingKeyEntry(run.Ledger)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, models.AcceptanceEdgeReasonMissingKey, missingIndex, missingFound)
	faultedIndex, faultedFound := findFirstFaultedFireEntry(run)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, models.AcceptanceEdgeReasonFaultedFire, faultedIndex, faultedFound)
	largestIndex, largestFound := findPayloadExtremeEntry(run.Ledger, true)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, models.AcceptanceEdgeReasonLargestOutput, largestIndex, largestFound)
	smallestIndex, smallestFound := findPayloadExtremeEntry(run.Ledger, false)
	edges = addLedgerEdge(edges, alreadyChosen, run.Ledger, models.AcceptanceEdgeReasonSmallestOutput, smallestIndex, smallestFound)
	return markAsEdges(edges)
}

// addLedgerEdge adds one ledger entry as an edge sample unless it was not found, is already chosen, or the limit is reached.
func addLedgerEdge(edges []models.AcceptanceSample, alreadyChosen map[int]bool, ledger []models.LedgerEntry, reason string, ledgerIndex int, found bool) []models.AcceptanceSample {
	if len(edges) >= maximumEdgeSamples || !found || alreadyChosen[ledgerIndex] {
		return edges
	}
	alreadyChosen[ledgerIndex] = true
	edge := newLedgerAcceptanceSample(ledger, ledgerIndex)
	edge.EdgeReason = reason
	return append(edges, edge)
}

// markAsEdges sets the edge kind on every sample.
func markAsEdges(edges []models.AcceptanceSample) []models.AcceptanceSample {
	for index := range edges {
		edges[index].Kind = models.AcceptanceSampleKindEdge
	}
	return edges
}

// newFailedFireSample describes a failed fire (it has no ledger entry).
func newFailedFireSample(failure models.SimulationFailure) models.AcceptanceSample {
	return models.AcceptanceSample{
		OutputID:    acceptanceFailureOutputPrefix + failure.FireRunID,
		EdgeReason:  models.AcceptanceEdgeReasonFailedFire,
		LedgerIndex: -1,
		Fire:        failure.Fire,
		FireRunID:   failure.FireRunID,
		At:          failure.ScheduledAt,
	}
}

// findSecondDuplicateKeyEntry returns the second ledger entry that has the first duplicate key of the summary.
func findSecondDuplicateKeyEntry(run models.SimulationOutputs) (int, bool) {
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
func findFirstMissingKeyEntry(ledger []models.LedgerEntry) (int, bool) {
	for ledgerIndex, entry := range ledger {
		if strings.TrimSpace(entry.IdempotencyKey) == "" {
			return ledgerIndex, true
		}
	}
	return 0, false
}

// findFirstFaultedFireEntry returns the first ledger entry whose fire had a fault_injected or process_killed event.
// An event is matched to the entry through the fire_run_id of that fire's fire_started events.
func findFirstFaultedFireEntry(run models.SimulationOutputs) (int, bool) {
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
func collectFaultedFires(transcript []models.TranscriptEvent) (map[int]bool, map[int]map[string]bool) {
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
func decodeFireEventData(event models.TranscriptEvent) (acceptanceFireEventData, bool) {
	var data acceptanceFireEventData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return acceptanceFireEventData{}, false
	}
	return data, true
}

// findPayloadExtremeEntry returns the entry with the longest (or shortest) compact payload, earliest on ties.
func findPayloadExtremeEntry(ledger []models.LedgerEntry, wantLongest bool) (int, bool) {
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
