package monitorrepositories

import (
	"encoding/json"
	"io/fs"
	"path"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/storage"
)

// The reasons ErrRegressionFixtureCorrupt gives.
const regressionFixtureVersionUnknownReason = "schema_version is missing or not 1"

// RegressionFixtureRepository saves and loads regressions/<run-id>.json.
type RegressionFixtureRepository interface {
	// SaveRegressionFixture writes the fixture atomically as indented JSON and returns "regressions/<run-id>.json".
	// A run id that could leave the regressions folder (empty, ".", "..", "/" or "\") is refused before any write.
	SaveRegressionFixture(fixture *monitormodels.RegressionFixture) (path string, err error)
	// FindRegressionFixture returns an fs.ErrNotExist error when the fixture is missing, and
	// ErrRegressionFixtureCorrupt for bad JSON or a schema version other than 1.
	FindRegressionFixture(runID string) (*monitormodels.RegressionFixture, error)
	// ListRegressionFixtureRunIDs returns the run ids of regressions/*.json, sorted. A missing folder is empty.
	ListRegressionFixtureRunIDs() ([]string, error)
}

type regressionFixtureRepository struct {
	fileStore storage.FileStore
}

// NewRegressionFixtureRepository creates a RegressionFixtureRepository on top of any FileStore.
func NewRegressionFixtureRepository(fileStore storage.FileStore) RegressionFixtureRepository {
	return &regressionFixtureRepository{fileStore: fileStore}
}

// SaveRegressionFixture writes the fixture with one WriteFile call (the store writes atomically).
func (repository *regressionFixtureRepository) SaveRegressionFixture(fixture *monitormodels.RegressionFixture) (string, error) {
	if fixture == nil {
		return "", fs.ErrInvalid
	}
	fixturePath, err := regressionFixturePath(fixture.RunID)
	if err != nil {
		return "", err
	}

	data, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		return "", err
	}
	if err := repository.fileStore.WriteFile(fixturePath, data); err != nil {
		return "", err
	}
	return fixturePath, nil
}

// FindRegressionFixture reads and decodes one fixture. Store errors come back unchanged.
func (repository *regressionFixtureRepository) FindRegressionFixture(runID string) (*monitormodels.RegressionFixture, error) {
	fixturePath, err := regressionFixturePath(runID)
	if err != nil {
		return nil, err
	}
	data, err := repository.fileStore.ReadFile(fixturePath)
	if err != nil {
		return nil, err
	}

	var fixture monitormodels.RegressionFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		return nil, monitorerrors.NewErrRegressionFixtureCorrupt(runID, err.Error())
	}
	if fixture.SchemaVersion != monitormodels.CurrentRegressionFixtureSchemaVersion {
		return nil, monitorerrors.NewErrRegressionFixtureCorrupt(runID, regressionFixtureVersionUnknownReason)
	}
	return &fixture, nil
}

// ListRegressionFixtureRunIDs lists regressions/ and keeps the *.json names. The store already leaves out *.tmp.
func (repository *regressionFixtureRepository) ListRegressionFixtureRunIDs() ([]string, error) {
	listedFiles, err := repository.fileStore.ListFiles(regressionsDirectory)
	if err != nil {
		return nil, err
	}

	runIDs := []string{}
	for _, listedFile := range listedFiles {
		fileName := path.Base(listedFile)
		if !strings.HasSuffix(fileName, regressionFileExtension) {
			continue
		}
		runIDs = append(runIDs, strings.TrimSuffix(fileName, regressionFileExtension))
	}
	// Removing the extension can change the order ("a-b.json" sorts before "a.json"), so sort again.
	sort.Strings(runIDs)
	return runIDs, nil
}

// regressionFixturePath is regressions/<run-id>.json. A run id that is empty, "." or "..", or that holds a
// slash or a backslash, could name a file outside regressions/, so it is refused.
func regressionFixturePath(runID string) (string, error) {
	isUnsafe := runID == "" || runID == "." || runID == ".." || strings.ContainsAny(runID, `/\`)
	if isUnsafe {
		return "", &fs.PathError{Op: "regression fixture", Path: runID, Err: fs.ErrInvalid}
	}
	return path.Join(regressionsDirectory, runID+regressionFileExtension), nil
}
