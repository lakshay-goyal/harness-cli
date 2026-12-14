package benchrepositories

import (
	"errors"
	"io/fs"
	"syscall"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

type projectEvidenceRepository struct {
	openFileStore func(rootDirectory string) types.FileStore
}

// NewProjectEvidenceRepository creates a ProjectEvidenceRepository. openFileStore opens a store per folder,
// so tests can hand out memory stores.
func NewProjectEvidenceRepository(openFileStore func(rootDirectory string) types.FileStore) types.ProjectEvidenceRepository {
	return &projectEvidenceRepository{openFileStore: openFileStore}
}

// OpenLocalFileStore opens a real-disk file store for a folder.
func OpenLocalFileStore(rootDirectory string) types.FileStore {
	return storage.NewLocalFileStore(rootDirectory)
}

// FindProjectEvidence reads the claims and the lock of one project. Errors come back raw.
func (repository *projectEvidenceRepository) FindProjectEvidence(projectDirectory string, forgeDirectory string) (*benchmodels.ProjectEvidence, error) {
	forgeStore := repository.openFileStore(forgeDirectory)
	stateExists, err := forgeStore.FileExists(sharedrepositories.ProjectStateFileName)
	if errors.Is(err, syscall.ENOTDIR) {
		// The folder is a plain file, so it holds no state.json.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !stateExists {
		return nil, nil
	}

	claims, err := researchrepositories.NewResearchRepository(forgeStore).FindClaims()
	if err != nil {
		return nil, err
	}
	evidence := &benchmodels.ProjectEvidence{Directory: projectDirectory, Claims: claims}

	lockRepository := sharedrepositories.NewLockRepository(repository.openFileStore(projectDirectory))
	lockExists, err := lockRepository.LockExists()
	if err != nil {
		return nil, err
	}
	if !lockExists {
		evidence.LockMissing = true
		return evidence, nil
	}
	lock, err := lockRepository.FindLock()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if lock != nil {
		evidence.PinnedRecipes = lock.Recipes
	}
	return evidence, nil
}
