package monitor

import (
	"path/filepath"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// northStarForgeFolderName is the folder inside a measured project that holds Forge's files (D14).
// FORGE_DIR is not used here, because it describes only the project the user is standing in.
const northStarForgeFolderName = ".forge"

type localNorthStarProjectOpener struct{}

// NewLocalNorthStarProjectOpener opens <folder>/.forge on disk through a read-only store (R04).
func NewLocalNorthStarProjectOpener() types.NorthStarProjectOpener {
	return &localNorthStarProjectOpener{}
}

// OpenNorthStarProject builds every repository on one read-only store. Nothing is created on disk.
func (opener *localNorthStarProjectOpener) OpenNorthStarProject(projectDirectory string) types.NorthStarProject {
	localStore := storage.NewLocalFileStore(filepath.Join(projectDirectory, northStarForgeFolderName))
	readOnlyStore := NewReadOnlyFileStore(localStore)
	return types.NorthStarProject{
		ProjectRepository:    sharedrepositories.NewProjectRepository(readOnlyStore),
		ReportRepository:     verifyrepositories.NewReportRepository(readOnlyStore),
		DeploymentRepository: deployrepositories.NewDeploymentRepository(readOnlyStore),
		RunRepository:        deployrepositories.NewRunRepository(readOnlyStore),
		AcceptanceRepository: verifyrepositories.NewAcceptanceRepository(readOnlyStore),
	}
}

type readOnlyFileStore struct {
	inner types.FileStore
}

// NewReadOnlyFileStore wraps a store; ReadFile, FileExists, ListFiles and RootDirectory pass through,
// WriteFile, AppendFile and DeleteFile return apperrors.NewErrNorthStarReadOnly(path) and never call the inner store.
// It implements every method of S02's FileStore; a method added to FileStore later must be added here as
// refused unless it only reads.
func NewReadOnlyFileStore(inner types.FileStore) types.FileStore {
	return &readOnlyFileStore{inner: inner}
}

// ReadFile passes the read to the inner store.
func (store *readOnlyFileStore) ReadFile(relativePath string) ([]byte, error) {
	return store.inner.ReadFile(relativePath)
}

// FileExists passes the check to the inner store.
func (store *readOnlyFileStore) FileExists(relativePath string) (bool, error) {
	return store.inner.FileExists(relativePath)
}

// ListFiles passes the listing to the inner store.
func (store *readOnlyFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	return store.inner.ListFiles(relativeDirectory)
}

// RootDirectory passes the question to the inner store.
func (store *readOnlyFileStore) RootDirectory() string {
	return store.inner.RootDirectory()
}

// WriteFile refuses: a measured project is never changed (R04).
func (store *readOnlyFileStore) WriteFile(relativePath string, data []byte) error {
	return monitorerrors.NewErrNorthStarReadOnly(relativePath)
}

// AppendFile refuses: a measured project is never changed (R04).
func (store *readOnlyFileStore) AppendFile(relativePath string, data []byte) error {
	return monitorerrors.NewErrNorthStarReadOnly(relativePath)
}

// DeleteFile refuses: a measured project is never changed (R04).
func (store *readOnlyFileStore) DeleteFile(relativePath string) error {
	return monitorerrors.NewErrNorthStarReadOnly(relativePath)
}
