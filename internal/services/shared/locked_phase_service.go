package shared

import (
	"errors"
	"log/slog"
	"sync"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// lockedPhaseService wraps a PhaseService so that only one Forge process at a time reads state.json, changes it and
// writes it. Without this two processes that count at the same moment lose one of the two counts. Reading alone needs
// no lock, because state.json is always replaced as a whole.
//
// It also holds a second lock, phase.lock, from the first phase that this process starts or continues until its command
// or tool call ends. So two Forge windows never work on phases of one project at the same time. Only phase deploy goes
// without it (see StartPhase).
type lockedPhaseService struct {
	types.PhaseService
	stateLock types.LockingFileStore
	logger    *slog.Logger

	// waitingCounts are the costs and calls that could not be saved, because another Forge process held the lock too
	// long. The next change saves them first. waitingMutex guards them, because research workers count in parallel
	// (ADR 0005).
	waitingMutex  sync.Mutex
	waitingCounts []func() error

	// giveBackPhaseLock is set while this process holds phase.lock.
	giveBackPhaseLock func() error
	// isCandidate is true for the copy of a project that an update of this same process works on. It needs no phase.lock.
	isCandidate bool
}

// phaseLockFile is the file of the lock that a process holds while it works on phases. It stays empty.
const phaseLockFile = "phase.lock"

// phaseLockHolder is a PhaseService that holds phase.lock, or passes the call on to the one inside it.
type phaseLockHolder interface {
	// releasePhaseLock gives phase.lock back when the command or the tool call ended.
	releasePhaseLock()
	// workAsCandidate makes the service work without phase.lock.
	workAsCandidate()
}

// NewLockedPhaseService returns a PhaseService that holds the lock of the .forge folder during every change.
func NewLockedPhaseService(inner types.PhaseService, stateLock types.LockingFileStore, logger *slog.Logger) types.PhaseService {
	return &lockedPhaseService{PhaseService: inner, stateLock: stateLock, logger: logger}
}

// StartPhase starts the phase under the lock and keeps phase.lock until the run ends. Phase deploy needs no phase.lock:
// an update undeploys the live workflow and then deploys again, so a refusal would leave the user with nothing deployed.
// A deploy is still refused while an earlier phase runs, because that made phase simulate stale. The other way round is
// not covered: another window can start an earlier phase while a deploy runs.
func (service *lockedPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	start := func() error {
		return service.change(func() error { return service.PhaseService.StartPhase(phase) })
	}
	if phase == sharedmodels.PhaseDeploy {
		return start()
	}
	return service.workOnPhase(start)
}

// ContinuePhase goes on with the phase and keeps phase.lock until the run ends.
func (service *lockedPhaseService) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	return service.workOnPhase(func() error { return service.PhaseService.ContinuePhase(phase) })
}

// RecordGate saves the gate decision under the lock.
func (service *lockedPhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	return service.change(func() error { return service.PhaseService.RecordGate(gate) })
}

// CompletePhase passes the phase under the lock.
func (service *lockedPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	return service.change(func() error { return service.PhaseService.CompletePhase(phase) })
}

// BlockPhase blocks the phase under the lock.
func (service *lockedPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.change(func() error { return service.PhaseService.BlockPhase(phase, reason) })
}

// CancelPhase cancels the phase under the lock.
func (service *lockedPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.change(func() error { return service.PhaseService.CancelPhase(phase, reason) })
}

// AddBuildCost adds the cost under the lock.
func (service *lockedPhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	return service.count(func() error { return service.PhaseService.AddBuildCost(costUSD, isEstimate) })
}

// AddUnknownCostTokens adds the tokens under the lock.
func (service *lockedPhaseService) AddUnknownCostTokens(tokens int) error {
	return service.count(func() error { return service.PhaseService.AddUnknownCostTokens(tokens) })
}

// AddCodexUsage counts the Codex call under the lock.
func (service *lockedPhaseService) AddCodexUsage(tokens int) error {
	return service.count(func() error { return service.PhaseService.AddCodexUsage(tokens) })
}

// SetDifficulty saves the difficulty under the lock.
func (service *lockedPhaseService) SetDifficulty(score sharedmodels.ComplexityScore) error {
	return service.change(func() error { return service.PhaseService.SetDifficulty(score) })
}

// SetUserDifficulty reads the saved reasons and writes the user's number in one locked change.
func (service *lockedPhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	var score sharedmodels.ComplexityScore
	err := service.change(func() error {
		var changeError error
		score, changeError = service.PhaseService.SetUserDifficulty(number)
		return changeError
	})
	return score, err
}

// SetThinkingFallback saves the per-model fallback under the lock.
func (service *lockedPhaseService) SetThinkingFallback(model string, level string) error {
	return service.change(func() error { return service.PhaseService.SetThinkingFallback(model, level) })
}

// RecordThinkingFallback checks and saves the per-model fallback in one locked change.
func (service *lockedPhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	changed := false
	err := service.change(func() error {
		var changeError error
		changed, changeError = service.PhaseService.RecordThinkingFallback(model, level)
		return changeError
	})
	return changed, err
}

// workOnPhase takes phase.lock, unless this process has it already, and begins the phase. A phase that cannot begin gives
// the lock back that was taken for it.
func (service *lockedPhaseService) workOnPhase(begin func() error) error {
	hadLock := service.giveBackPhaseLock != nil
	if err := service.takePhaseLock(); err != nil {
		return err
	}
	if err := begin(); err != nil {
		if !hadLock {
			service.releasePhaseLock()
		}
		return err
	}
	if !hadLock {
		service.keepPhaseLockOutOfGit()
	}
	return nil
}

// keepPhaseLockOutOfGit adds phase.lock to the .gitignore of the .forge folder. The phase has begun, so a failure is only
// a warning.
func (service *lockedPhaseService) keepPhaseLockOutOfGit() {
	if service.giveBackPhaseLock == nil {
		return
	}
	if err := sharedrepositories.AddForgeGitignoreLine(service.stateLock, phaseLockFile); err != nil {
		service.logger.Warn("phase.lock could not be added to .gitignore", "error", err)
	}
}

// takePhaseLock takes phase.lock without waiting. The error is ErrProjectInUse when another Forge process has it.
func (service *lockedPhaseService) takePhaseLock() error {
	fileLocker, hasFileLocks := service.stateLock.(types.FileLockingStore)
	if service.giveBackPhaseLock != nil || service.isCandidate || !hasFileLocks {
		return nil
	}
	giveBack, err := fileLocker.TryLockFile(phaseLockFile)
	if errors.Is(err, storage.ErrLockHeld) {
		service.logger.Warn("another Forge process works in this project", "folder", service.stateLock.RootDirectory())
		return sharederrors.NewErrProjectInUse()
	}
	if err != nil {
		service.logger.Error("locking the project failed", "folder", service.stateLock.RootDirectory(), "error", err)
		return sharederrors.NewErrLockingProject(service.stateLock.RootDirectory(), err)
	}
	service.giveBackPhaseLock = giveBack
	return nil
}

// releasePhaseLock gives phase.lock back. A failure is only logged: the system frees the lock when this process ends.
func (service *lockedPhaseService) releasePhaseLock() {
	if service.giveBackPhaseLock == nil {
		return
	}
	if err := service.giveBackPhaseLock(); err != nil {
		service.logger.Warn("giving the project lock back failed", "folder", service.stateLock.RootDirectory(), "error", err)
	}
	service.giveBackPhaseLock = nil
}

// workAsCandidate makes the service work without phase.lock.
func (service *lockedPhaseService) workAsCandidate() {
	service.isCandidate = true
}

// change saves the waiting counts and then runs the change, both under the lock.
func (service *lockedPhaseService) change(change func() error) error {
	return ChangeStateUnderLock(service.stateLock, service.logger, func() error {
		if err := service.saveWaitingCounts(); err != nil {
			return err
		}
		return change()
	})
}

// count runs a change that counts a finished model call. When the project is busy the count waits for the next change
// and there is no error: an error here would throw away the result of the call, which is already paid.
func (service *lockedPhaseService) count(count func() error) error {
	err := service.change(count)
	var projectBusy *sharederrors.ErrProjectBusy
	if !errors.As(err, &projectBusy) {
		return err
	}
	service.logger.Warn("a cost or a call is counted later, because the project is busy")
	service.waitingMutex.Lock()
	defer service.waitingMutex.Unlock()
	service.waitingCounts = append(service.waitingCounts, count)
	return nil
}

// saveWaitingCounts saves every count that waits. A count that fails stays, and so do the ones after it.
func (service *lockedPhaseService) saveWaitingCounts() error {
	service.waitingMutex.Lock()
	defer service.waitingMutex.Unlock()
	for len(service.waitingCounts) > 0 {
		if err := service.waitingCounts[0](); err != nil {
			return err
		}
		service.waitingCounts = service.waitingCounts[1:]
	}
	return nil
}
