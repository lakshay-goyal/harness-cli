package sharedrepositories

import (
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// forgeLockFileName is the lock file in the project root.
const forgeLockFileName = "forge.lock"

type lockRepository struct {
	projectFileStore types.FileStore
}

// NewLockRepository creates a LockRepository on top of the project file store (the project root).
func NewLockRepository(projectFileStore types.FileStore) types.LockRepository {
	return &lockRepository{projectFileStore: projectFileStore}
}

// LockExists reports whether forge.lock exists.
func (repository *lockRepository) LockExists() (bool, error) {
	return repository.projectFileStore.FileExists(forgeLockFileName)
}

// FindLock reads and strictly decodes forge.lock.
func (repository *lockRepository) FindLock() (*sharedmodels.ForgeLock, error) {
	data, err := repository.projectFileStore.ReadFile(forgeLockFileName)
	if err != nil {
		return nil, err
	}

	var lock sharedmodels.ForgeLock
	if err := DecodeYAMLStrict(data, &lock); err != nil {
		return nil, err
	}
	return &lock, nil
}

// SaveLock writes the lock as YAML. Empty lists are written as [] and never as null.
func (repository *lockRepository) SaveLock(lock *sharedmodels.ForgeLock) error {
	lockToWrite := *lock
	lockToWrite.Recipes = nonNilLockedItems(lock.Recipes)
	lockToWrite.Connectors = nonNilLockedItems(lock.Connectors)
	lockToWrite.Prompts = nonNilLockedItems(lock.Prompts)

	data, err := EncodeYAML(lockToWrite)
	if err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(forgeLockFileName, data)
}

// nonNilLockedItems returns an empty list for nil, so YAML shows [].
func nonNilLockedItems(items []sharedmodels.LockedItem) []sharedmodels.LockedItem {
	if items == nil {
		return []sharedmodels.LockedItem{}
	}
	return items
}
