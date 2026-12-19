package shared

import (
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
	"harness_cli/internal/validators"
)

// AuditAuthorForge is the "by" of audit entries Forge writes on its own.
const AuditAuthorForge = "forge"

type phaseService struct {
	projectRepository types.ProjectRepository
	auditRepository   types.AuditRepository
	logger            *slog.Logger
	currentTime       func() time.Time
}

// NewPhaseService is the factory for PhaseService. Every dependency is passed in, so tests
// can give it an in-memory store and a clock they control.
func NewPhaseService(
	projectRepository types.ProjectRepository,
	auditRepository types.AuditRepository,
	logger *slog.Logger,
	currentTime func() time.Time,
) types.PhaseService {
	return &phaseService{
		projectRepository: projectRepository,
		auditRepository:   auditRepository,
		logger:            logger,
		currentTime:       currentTime,
	}
}

// CurrentState loads the project state.
func (service *phaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return service.loadExistingState()
}

// StartPhase makes a phase running. Starting a phase that is already running is a resume
// after a crash: it keeps its start time, so an approval from before the crash still counts.
func (service *phaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	// 1. Check the phase name and load the project.
	if err := guardKnownPhase(phase); err != nil {
		return err
	}
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}

	// 2. The phase before this one must have passed (intake has none).
	if err := guardPreviousPhasePassed(state, phase); err != nil {
		return err
	}

	// 3. Later phases that ran are now out of date: mark them stale and write that to the audit log first.
	now := service.currentTime()
	stalePhases := markLaterPhasesStale(state, phase)
	if len(stalePhases) > 0 {
		if err := service.appendAuditEntry(phasesMarkedStaleEntry(phase, stalePhases), now); err != nil {
			return err
		}
	}

	// 4. Start the phase, or resume it when it was already running.
	record := PhaseRecordOf(state, phase)
	if record.Status == sharedmodels.PhaseStatusRunning {
		service.logger.Warn("resuming a phase that was left running", "phase", phase, "attempt", record.Attempts+1)
		record = resumedPhaseRecord(record, now)
	} else {
		record = startedPhaseRecord(record, now)
	}
	setPhaseRecord(state, phase, record)
	state.Phase = phase

	// 5. Save the new state.
	return service.saveState(state, now)
}

// ContinuePhase checks that the phase is running and changes nothing. Only the events tell that it goes on
// (NewEventEmittingPhaseService).
func (service *phaseService) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}
	return guardPhaseRunning(state, phase)
}

// RecordGate saves a gate decision. The service stamps the time itself; the caller's time is ignored.
func (service *phaseService) RecordGate(gate sharedmodels.GateRecord) error {
	// 1. Check the gate, the decision and who decided.
	if err := guardValidGateRecord(gate); err != nil {
		return err
	}

	// 2. Load the project; the gate's phase must be running.
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}
	if err := guardPhaseRunning(state, phaseOfGate(gate.Gate)); err != nil {
		return err
	}

	// 3. Write the decision to the audit log first, then add it to the state and save.
	now := service.currentTime()
	gate.DecidedAt = now
	if err := service.appendAuditEntry(gateDecisionEntry(gate), now); err != nil {
		return err
	}
	state.Gates = append(state.Gates, gate)
	return service.saveState(state, now)
}

// CompletePhase marks a running phase passed. Its gate must be approved during this run
// (monitor has no gate).
func (service *phaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	// 1. Check the phase name and load the project.
	if err := guardKnownPhase(phase); err != nil {
		return err
	}
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}

	// 2. The phase must be running and its gate approved for this run.
	if err := guardPhaseRunning(state, phase); err != nil {
		return err
	}
	if err := guardGateApprovedForCurrentRun(state, phase); err != nil {
		return err
	}

	// 3. Mark it passed and save.
	now := service.currentTime()
	record := PhaseRecordOf(state, phase)
	record.Status = sharedmodels.PhaseStatusPassed
	record.FinishedAt = &now
	setPhaseRecord(state, phase, record)
	return service.saveState(state, now)
}

// BlockPhase stops a running phase and keeps the reason, so the user knows what to fix.
func (service *phaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	// 1. Check the phase name and the reason, then load the project.
	if err := guardKnownPhase(phase); err != nil {
		return err
	}
	if err := validators.RequireNotBlank("reason", reason); err != nil {
		return err
	}
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}

	// 2. Only a running phase can be blocked.
	if err := guardPhaseRunning(state, phase); err != nil {
		return err
	}

	// 3. Write the block to the audit log first.
	now := service.currentTime()
	trimmedReason := strings.TrimSpace(reason)
	if err := service.appendAuditEntry(phaseBlockedEntry(phase, trimmedReason), now); err != nil {
		return err
	}

	// 4. Mark the phase blocked and save.
	record := PhaseRecordOf(state, phase)
	record.Status = sharedmodels.PhaseStatusBlocked
	record.BlockedReason = trimmedReason
	record.FinishedAt = &now
	setPhaseRecord(state, phase, record)
	return service.saveState(state, now)
}

// CancelPhase saves the same as BlockPhase: the phase can start again and the user sees the reason. Only the events
// tell the two apart (NewEventEmittingPhaseService).
func (service *phaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.BlockPhase(phase, reason)
}

// AddBuildCost adds the cost of one model call (or other build work) to the project total. One estimate makes the total
// an estimate.
func (service *phaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	// 1. The amount must be a finite number of 0 or more.
	if err := guardValidBuildCost(costUSD); err != nil {
		return err
	}

	// 2. Load the project; the new total must still be a finite number.
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}
	newTotalUSD := state.BuildCostUSD + costUSD
	if err := guardValidBuildCost(newTotalUSD); err != nil {
		return err
	}

	// 3. Save the new total.
	state.BuildCostUSD = newTotalUSD
	state.CostIsEstimate = state.CostIsEstimate || isEstimate
	return service.saveState(state, service.currentTime())
}

// AddUnknownCostTokens adds the tokens of a run whose cost is unknown. The build cost in dollars stays as it is. A run
// without a counted token (0) is unknown too.
func (service *phaseService) AddUnknownCostTokens(tokens int) error {
	// 1. The count must be 0 or more.
	if err := guardValidTokenCount(tokens); err != nil {
		return err
	}

	// 2. Load the project and save the new total.
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}
	state.UnknownCostTokens += tokens
	state.UnknownCostRuns++
	state.HasUnknownCost = true
	return service.saveState(state, service.currentTime())
}

// AddCodexUsage counts one Codex call and its tokens. The costs stay as they are, because Codex has no price.
func (service *phaseService) AddCodexUsage(tokens int) error {
	// 1. The count must be 0 or more.
	if err := guardValidTokenCount(tokens); err != nil {
		return err
	}

	// 2. Load the project and save the new totals.
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}
	state.CodexCalls++
	state.CodexTokens += tokens
	return service.saveState(state, service.currentTime())
}

// SetDifficulty saves the difficulty score in state.json. It never touches the signed intent, so a change needs no signature.
func (service *phaseService) SetDifficulty(score sharedmodels.ComplexityScore) error {
	if score.Number < 1 || score.Number > 5 {
		return sharederrors.NewErrInvalidInput("difficulty", "must be from 1 to 5")
	}
	state, err := service.loadExistingState()
	if err != nil {
		return err
	}
	state.Difficulty = &score
	return service.saveState(state, service.currentTime())
}

// SetThinkingFallback remembers for one model the lowest thinking level it accepted when it refused off.
func (service *phaseService) SetThinkingFallback(model string, level string) error {
	_, err := service.RecordThinkingFallback(model, level)
	return err
}

// RecordThinkingFallback saves the fallback and reports whether the saved value changed.
func (service *phaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	if strings.TrimSpace(model) == "" || strings.TrimSpace(level) == "" {
		return false, sharederrors.NewErrInvalidInput("thinking_fallback", "must not be blank")
	}
	state, err := service.loadExistingState()
	if err != nil {
		return false, err
	}
	if state.ThinkingFallbacks == nil {
		state.ThinkingFallbacks = map[string]string{}
	}
	if state.ThinkingFallbacks[model] == level {
		return false, nil
	}
	state.ThinkingFallbacks[model] = level
	if err := service.saveState(state, service.currentTime()); err != nil {
		return false, err
	}
	return true, nil
}

// SetUserDifficulty saves the user's number and keeps the existing reasons, all in one state change.
func (service *phaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	if number < 1 || number > 5 {
		return sharedmodels.ComplexityScore{}, sharederrors.NewErrInvalidInput("difficulty", "must be from 1 to 5")
	}
	state, err := service.loadExistingState()
	if err != nil {
		return sharedmodels.ComplexityScore{}, err
	}
	score := sharedmodels.ComplexityScore{Number: number, Points: 0, Reasons: []sharedmodels.ComplexityReason{}, SetBy: sharedmodels.ComplexitySetByUser}
	if state.Difficulty != nil {
		score = *state.Difficulty
		score.Number = number
		score.SetBy = sharedmodels.ComplexitySetByUser
	}
	state.Difficulty = &score
	if err := service.saveState(state, service.currentTime()); err != nil {
		return sharedmodels.ComplexityScore{}, err
	}
	return score, nil
}

// AppendAudit adds a decision made by another part of Forge (for example a gap override) to the audit log.
func (service *phaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	// 1. An entry needs a kind and an author.
	if err := validators.RequireNotBlank("kind", entry.Kind); err != nil {
		return err
	}
	if err := validators.RequireNotBlank("by", entry.By); err != nil {
		return err
	}

	// 2. There must be a project to audit.
	if err := service.guardProjectExists(); err != nil {
		return err
	}

	// 3. Stamp the time and version, and append it.
	return service.appendAuditEntry(entry, service.currentTime())
}

// ListAudit reads every audit entry in file order.
func (service *phaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	// 1. There must be a project.
	if err := service.guardProjectExists(); err != nil {
		return nil, err
	}

	// 2. Read the log.
	entries, err := service.auditRepository.FindAuditEntries()
	if err != nil {
		service.logger.Error("loading the audit log failed", "error", err)
		return nil, sharederrors.NewErrLoadingAudit(err)
	}
	return entries, nil
}

// loadExistingState checks that a project exists and loads its state.
func (service *phaseService) loadExistingState() (*sharedmodels.ProjectState, error) {
	if err := service.guardProjectExists(); err != nil {
		return nil, err
	}
	state, err := service.projectRepository.FindProjectState()
	if err != nil {
		service.logger.Error("loading project state failed", "error", err)
		return nil, sharederrors.NewErrLoadingProject(err)
	}
	return state, nil
}

// saveState stamps updated_at and writes state.json.
func (service *phaseService) saveState(state *sharedmodels.ProjectState, now time.Time) error {
	state.UpdatedAt = now
	if err := service.projectRepository.SaveProjectState(state); err != nil {
		service.logger.Error("saving project state failed", "error", err)
		return sharederrors.NewErrSavingProject(err)
	}
	return nil
}

// appendAuditEntry stamps the time and schema version (caller values are ignored) and appends the entry.
func (service *phaseService) appendAuditEntry(entry sharedmodels.AuditEntry, now time.Time) error {
	entry.At = now
	entry.SchemaVersion = sharedmodels.CurrentAuditEntrySchemaVersion
	if err := service.auditRepository.AppendAuditEntry(entry); err != nil {
		service.logger.Error("appending to the audit log failed", "kind", entry.Kind, "error", err)
		return sharederrors.NewErrSavingAudit(err)
	}
	return nil
}

// phasesMarkedStaleEntry describes which phases a (re)start made stale, for example
// "design, build marked stale because research started again".
func phasesMarkedStaleEntry(phase sharedmodels.ProjectPhase, stalePhases []sharedmodels.ProjectPhase) sharedmodels.AuditEntry {
	staleNames := []string{}
	for _, stalePhase := range stalePhases {
		staleNames = append(staleNames, string(stalePhase))
	}
	detail := strings.Join(staleNames, ", ") + " marked stale because " + string(phase) + " started again"
	return sharedmodels.AuditEntry{Kind: sharedmodels.AuditKindPhasesMarkedStale, Subject: string(phase), Detail: detail, By: AuditAuthorForge}
}

// gateDecisionEntry describes a gate decision, for example "approved by user: looks good".
// A blank note adds nothing.
func gateDecisionEntry(gate sharedmodels.GateRecord) sharedmodels.AuditEntry {
	detail := gate.Decision + " by " + gate.DecidedBy
	trimmedNote := strings.TrimSpace(gate.Note)
	if trimmedNote != "" {
		detail = detail + ": " + trimmedNote
	}
	return sharedmodels.AuditEntry{Kind: sharedmodels.AuditKindGateDecision, Subject: string(gate.Gate), Detail: detail, By: gate.DecidedBy}
}

// phaseBlockedEntry records why a phase was blocked; the detail is the trimmed reason.
func phaseBlockedEntry(phase sharedmodels.ProjectPhase, trimmedReason string) sharedmodels.AuditEntry {
	return sharedmodels.AuditEntry{Kind: sharedmodels.AuditKindPhaseBlocked, Subject: string(phase), Detail: trimmedReason, By: AuditAuthorForge}
}

// startedPhaseRecord begins a fresh run: one more attempt, a new start time, and the
// finish time, resume time and block reason of the last run cleared.
func startedPhaseRecord(record sharedmodels.PhaseRecord, now time.Time) sharedmodels.PhaseRecord {
	return sharedmodels.PhaseRecord{
		Status:    sharedmodels.PhaseStatusRunning,
		Attempts:  record.Attempts + 1,
		StartedAt: &now,
	}
}

// resumedPhaseRecord continues a running phase: one more attempt, the start time kept.
func resumedPhaseRecord(record sharedmodels.PhaseRecord, now time.Time) sharedmodels.PhaseRecord {
	record.Attempts++
	record.ResumedAt = &now
	return record
}

// PhaseRecordOf returns the record of a phase. A phase missing from the file counts as pending.
func PhaseRecordOf(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase) sharedmodels.PhaseRecord {
	record, found := state.Phases[phase]
	if !found {
		return sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPending, Attempts: 0}
	}
	return record
}

// setPhaseRecord stores the record, creating the phases map when a hand-edited file had none.
func setPhaseRecord(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase, record sharedmodels.PhaseRecord) {
	if state.Phases == nil {
		state.Phases = map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{}
	}
	state.Phases[phase] = record
}

// phaseIndexOf returns the place of a phase in the pipeline, or -1 for an unknown phase.
func phaseIndexOf(phase sharedmodels.ProjectPhase) int {
	for index, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == phase {
			return index
		}
	}
	return -1
}

// gateOfPhase returns the gate a phase needs, or "" for a phase without a gate.
func gateOfPhase(phase sharedmodels.ProjectPhase) sharedmodels.GateName {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == phase {
			return phaseGate.Gate
		}
	}
	return ""
}

// phaseOfGate returns the phase a gate belongs to, or "" for an unknown (or empty) gate name.
func phaseOfGate(gate sharedmodels.GateName) sharedmodels.ProjectPhase {
	switch gate {
	case sharedmodels.GateIntentSigned:
		return sharedmodels.PhaseIntake
	case sharedmodels.GateGapsAcknowledged:
		return sharedmodels.PhaseResearch
	case sharedmodels.GateVariantPicked, sharedmodels.GateSpecRepaired, sharedmodels.GateReviewBlockOverride:
		return sharedmodels.PhaseDesign
	case sharedmodels.GateBuildCompiled:
		return sharedmodels.PhaseBuild
	case sharedmodels.GateVerifyThresholds:
		return sharedmodels.PhaseVerify
	case sharedmodels.GateSimulationAccepted:
		return sharedmodels.PhaseSimulate
	case sharedmodels.GateCanarySLO:
		return sharedmodels.PhaseDeploy
	}
	return ""
}

// LatestGateRecord returns the newest record of a gate. When two records share a time, the
// one appended last wins. found is false when the gate has no record.
func LatestGateRecord(state *sharedmodels.ProjectState, gate sharedmodels.GateName) (latest sharedmodels.GateRecord, found bool) {
	for _, gateRecord := range state.Gates {
		if gateRecord.Gate == gate {
			latest = gateRecord
			found = true
		}
	}
	return latest, found
}

// markLaterPhasesStale marks every phase after the given one that is passed, running or
// blocked as stale, and returns those phases in pipeline order. Pending and stale phases stay.
func markLaterPhasesStale(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase) []sharedmodels.ProjectPhase {
	stalePhases := []sharedmodels.ProjectPhase{}
	startIndex := phaseIndexOf(phase)
	for index, phaseGate := range sharedmodels.PipelinePhases() {
		if index <= startIndex {
			continue
		}
		record := PhaseRecordOf(state, phaseGate.Phase)
		if !phaseRanOnce(record.Status) {
			continue
		}
		record.Status = sharedmodels.PhaseStatusStale
		setPhaseRecord(state, phaseGate.Phase, record)
		stalePhases = append(stalePhases, phaseGate.Phase)
	}
	return stalePhases
}

// phaseRanOnce reports whether a status means the phase produced work that a re-run makes stale.
func phaseRanOnce(status sharedmodels.PhaseStatus) bool {
	return status == sharedmodels.PhaseStatusPassed || status == sharedmodels.PhaseStatusRunning || status == sharedmodels.PhaseStatusBlocked
}
