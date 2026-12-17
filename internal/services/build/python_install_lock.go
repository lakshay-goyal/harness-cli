package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"

	"harness_cli/internal/apperrors/builderrors"
)

// installLockLimit is longer than any install of Forge may take. An older lock is left behind, also when another
// program got the same process id by now.
const installLockLimit = pythonEnvironmentCreateTimeout + 2*pythonEnvironmentInstallTimeout + pythonEnvironmentStartTimeout

const pythonEnvironmentLockStep = "lock the install"

// installLockTakeoverSuffix names the file beside the lock that guards a takeover (RunLock.ReplaceStale).
const installLockTakeoverSuffix = ".takeover"

// installLockContent is what the lock file of an install holds.
type installLockContent struct {
	ProcessID int       `json:"process_id"`
	StartedAt time.Time `json:"started_at"`
}

// takeInstallLock lets one Forge at a time install into this project. It returns what the lock file holds now, for
// releaseInstallLock. Another install that runs is ErrPythonInstallRunning at once: nobody waits. A lock that a killed
// Forge left behind is taken over.
func (service *productEnvironmentService) takeInstallLock(framework string) ([]byte, error) {
	installLock := service.dependencies.InstallLock
	if installLock == nil {
		return nil, nil
	}
	content, err := json.Marshal(installLockContent{ProcessID: os.Getpid(), StartedAt: service.dependencies.CurrentTime().UTC()})
	if err != nil {
		return nil, installLockError(framework, err)
	}
	isTaken, err := installLock.TryAcquire(content)
	if err != nil {
		return nil, installLockError(framework, err)
	}
	if isTaken {
		return content, nil
	}
	holder, err := installLock.ReadHolder()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, installLockError(framework, err)
	}
	holderProcessID, isRunning := service.installThatHolds(holder)
	if isRunning {
		return nil, builderrors.NewErrPythonInstallRunning(framework, holderProcessID)
	}
	// Two waiting commands may both see the lock of a killed install; ReplaceStale lets only one of them take it.
	isTaken, err = installLock.ReplaceStale(holder, content)
	if err != nil {
		return nil, installLockError(framework, err)
	}
	if !isTaken {
		return nil, builderrors.NewErrPythonInstallLockLeft(framework, holderProcessID, service.dependencies.InstallLockFile+installLockTakeoverSuffix)
	}
	service.dependencies.Logger.Warn("took over the lock of an install that was killed", "framework", framework, "process_id", holderProcessID)
	return content, nil
}

// installThatHolds reads the process of a lock and reports whether its install can still run.
func (service *productEnvironmentService) installThatHolds(holder []byte) (int, bool) {
	var content installLockContent
	if err := json.Unmarshal(holder, &content); err != nil {
		return 0, false // nobody can own a lock that names nobody
	}
	isTooOld := service.dependencies.CurrentTime().Sub(content.StartedAt) > installLockLimit
	if isTooOld || service.dependencies.IsProcessRunning == nil {
		return content.ProcessID, !isTooOld
	}
	return content.ProcessID, service.dependencies.IsProcessRunning(content.ProcessID)
}

// releaseInstallLock gives the lock back while it is still ours. It runs at the end of an install, so a failure is only
// logged: the next install sees that this process is gone.
func (service *productEnvironmentService) releaseInstallLock(ownContent []byte) {
	if service.dependencies.InstallLock == nil {
		return
	}
	holder, err := service.dependencies.InstallLock.ReadHolder()
	if err == nil && !bytes.Equal(holder, ownContent) {
		return
	}
	if err == nil {
		err = service.dependencies.InstallLock.Release()
	}
	if err != nil {
		service.dependencies.Logger.Error("could not release the lock of the install", "error", err)
	}
}

// installLockError is a lock file that cannot be read or written.
func installLockError(framework string, err error) error {
	return builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentLockStep, err.Error(), err)
}
