package deployrepositories

import (
	"encoding/json"
	"path/filepath"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
)

// deploymentFileName is where the deployment lives inside the forge folder.
const deploymentFileName = "deploy/deployment.json"

// deployFileMissingVersionReason is the corrupt reason of a deploy file without a schema_version.
const deployFileMissingVersionReason = "schema_version is missing"

// DeploymentRepository saves and loads deploy/deployment.json.
type DeploymentRepository interface {
	SaveDeployment(deployment *deploymodels.Deployment) error
	// FindDeployment returns an fs.ErrNotExist error when nothing was ever deployed.
	FindDeployment() (*deploymodels.Deployment, error)
	// StorageLocation says where the deployment is kept (used in error messages).
	StorageLocation() string
}

type deploymentRepository struct {
	fileStore storage.FileStore
}

// NewDeploymentRepository creates a DeploymentRepository on top of any FileStore.
func NewDeploymentRepository(fileStore storage.FileStore) DeploymentRepository {
	return &deploymentRepository{fileStore: fileStore}
}

// SaveDeployment writes the deployment as pretty JSON (atomically, through the store).
func (repository *deploymentRepository) SaveDeployment(deployment *deploymodels.Deployment) error {
	data, err := json.MarshalIndent(deployment, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(deploymentFileName, data)
}

// FindDeployment reads the deployment. Bad JSON or no schema_version is ErrDeployFileCorrupt; a newer version is
// ErrUnsupportedDeployFileVersion.
func (repository *deploymentRepository) FindDeployment() (*deploymodels.Deployment, error) {
	data, err := repository.fileStore.ReadFile(deploymentFileName)
	if err != nil {
		return nil, err
	}
	if err := checkDeployFileVersion(data, deploymentFileName, 0, deploymodels.CurrentDeploymentSchemaVersion); err != nil {
		return nil, err
	}
	var deployment deploymodels.Deployment
	if err := json.Unmarshal(data, &deployment); err != nil {
		return nil, deployerrors.NewErrDeployFileCorrupt(deploymentFileName, 0, err.Error())
	}
	return &deployment, nil
}

// StorageLocation returns the full path of deployment.json.
func (repository *deploymentRepository) StorageLocation() string {
	return filepath.Join(repository.fileStore.RootDirectory(), deploymentFileName)
}

// checkDeployFileVersion reads only the schema_version of a deploy file (or one line of it): bad JSON or a missing
// version is ErrDeployFileCorrupt, a version above supported is ErrUnsupportedDeployFileVersion. The deployment,
// run and approval repositories share it. lineNumber 0 means the whole file.
//
//nolint:unparam // every caller passes its own file's current schema version constant; they are equal today but change one at a time
func checkDeployFileVersion(data []byte, file string, lineNumber int, supported int) error {
	var versionOnly struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &versionOnly); err != nil {
		return deployerrors.NewErrDeployFileCorrupt(file, lineNumber, err.Error())
	}
	if versionOnly.SchemaVersion == nil || *versionOnly.SchemaVersion < 1 {
		return deployerrors.NewErrDeployFileCorrupt(file, lineNumber, deployFileMissingVersionReason)
	}
	if *versionOnly.SchemaVersion > supported {
		return deployerrors.NewErrUnsupportedDeployFileVersion(file, *versionOnly.SchemaVersion, supported)
	}
	return nil
}
