package monitor

import (
	"path/filepath"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/repositories"
	"harness_cli/internal/storage"
)

// northStarForgeFolderName is the folder inside a measured project that holds Forge's files (D14).
// FORGE_DIR is not used here, because it describes only the project the user is standing in.
const northStarForgeFolderName = ".forge"

// NorthStarProject holds the existing read repositories of one project folder.
type NorthStarProject struct {
	ProjectRepository    repositories.ProjectRepository    // S03: FindProjectState, ProjectStateExists
	ReportRepository     repositories.ReportRepository     // S21: FindLatestReport
	DeploymentRepository repositories.DeploymentRepository // S51: FindDeployment
	RunRepository        repositories.RunRepository        // S51: ListRunIndexEntries
	AcceptanceRepository repositories.AcceptanceRepository // S49: FindAcceptanceLabels
}

// NorthStarProjectOpener builds the read-only repositories of one project folder.
type NorthStarProjectOpener interface {
	OpenNorthStarProject(projectDirectory string) NorthStarProject
}

type localNorthStarProjectOpener struct{}

// NewLocalNorthStarProjectOpener opens <folder>/.forge on disk through a read-only store (R04).
func NewLocalNorthStarProjectOpener() NorthStarProjectOpener {
	return &localNorthStarProjectOpener{}
}

// OpenNorthStarProject builds every repository on one read-only store. Nothing is created on disk.
func (opener *localNorthStarProjectOpener) OpenNorthStarProject(projectDirectory string) NorthStarProject {
	localStore := storage.NewLocalFileStore(filepath.Join(projectDirectory, northStarForgeFolderName))
	readOnlyStore := NewReadOnlyFileStore(localStore)
	return NorthStarProject{
		ProjectRepository:    repositories.NewProjectRepository(readOnlyStore),
		ReportRepository:     repositories.NewReportRepository(readOnlyStore),
		DeploymentRepository: repositories.NewDeploymentRepository(readOnlyStore),
		RunRepository:        repositories.NewRunRepository(readOnlyStore),
		AcceptanceRepository: repositories.NewAcceptanceRepository(readOnlyStore),
	}
}

type readOnlyFileStore struct {
	inner storage.FileStore
}

// NewReadOnlyFileStore wraps a store; ReadFile, FileExists, ListFiles and RootDirectory pass through,
// WriteFile, AppendFile and DeleteFile return apperrors.NewErrNorthStarReadOnly(path) and never call the inner store.
// It implements every method of S02's FileStore; a method added to FileStore later must be added here as
// refused unless it only reads.
func NewReadOnlyFileStore(inner storage.FileStore) storage.FileStore {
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
