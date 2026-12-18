package researchrepositories

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/migrations"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Facet progress paths of the default run, relative to the forge folder.
const (
	FacetProgressFile    = "runs/current/work/research/facets.json"
	FacetOutputDirectory = "runs/current/work/research/facet_outputs"
)

// Legacy facet paths at the top of .forge, still read for two releases.
const (
	legacyFacetProgressFile    = "research/facets.json"
	legacyFacetOutputDirectory = "research/facet_outputs"
)

type facetProgressRepository struct {
	fileStore types.FileStore
	runID     string
}

// facetFileHeader reads only the schema version, so a missing or non-integer version can be told apart.
type facetFileHeader struct {
	SchemaVersion *int `json:"schema_version"`
}

// NewFacetProgressRepository creates the repository on top of any FileStore. The optional run id names
// runs/<run-id>/work; without one, runs/current/work is used.
func NewFacetProgressRepository(fileStore types.FileStore, runID ...string) types.FacetProgressRepository {
	return &facetProgressRepository{fileStore: fileStore, runID: firstRunID(runID)}
}

// progressPath is runs/<run-id>/work/research/facets.json.
func (repository *facetProgressRepository) progressPath() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/facets.json")
}

// outputDirectory is runs/<run-id>/work/research/facet_outputs.
func (repository *facetProgressRepository) outputDirectory() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/facet_outputs")
}

// FindFacetProgress reads research/facets.json. A missing file matches fs.ErrNotExist.
func (repository *facetProgressRepository) FindFacetProgress() (*researchmodels.FacetProgress, error) {
	data, pathRead, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		"research/facets.json", legacyFacetProgressFile)
	if err != nil {
		return nil, err
	}
	var progress researchmodels.FacetProgress
	if err := decodeFacetFile(pathRead, data, &progress, researchmodels.CurrentFacetProgressSchemaVersion); err != nil {
		return nil, err
	}
	return &progress, nil
}

// SaveFacetProgress writes research/facets.json as pretty JSON in one atomic write.
func (repository *facetProgressRepository) SaveFacetProgress(progress *researchmodels.FacetProgress) error {
	data, err := json.MarshalIndent(progress, "", "  ")
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.progressPath(), data)
}

// FindFacetOutput reads the staged output of one facet. A missing file matches fs.ErrNotExist.
func (repository *facetProgressRepository) FindFacetOutput(facet string) (*researchmodels.FacetOutput, error) {
	outputRel, err := facetOutputPath(facet)
	if err != nil {
		return nil, err
	}
	data, outputPath, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		outputRel, path.Join(legacyFacetOutputDirectory, path.Base(outputRel)))
	if err != nil {
		return nil, err
	}
	if err := checkFacetFileVersion(outputPath, data, researchmodels.CurrentFacetOutputSchemaVersion); err != nil {
		return nil, err
	}
	upgradedData, err := migrations.UpgradeFacetOutput(data)
	if err != nil {
		return nil, researcherrors.NewErrFacetProgressCorrupt(outputPath, "cannot decode: "+err.Error(), err)
	}
	var output researchmodels.FacetOutput
	if err := decodeFacetJSON(outputPath, upgradedData, &output); err != nil {
		return nil, err
	}
	return &output, nil
}

// SaveFacetOutput writes the staged output of one facet as pretty JSON in one atomic write.
func (repository *facetProgressRepository) SaveFacetOutput(output *researchmodels.FacetOutput) error {
	outputRel, err := facetOutputPath(output.Facet)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(path.Join(repository.outputDirectory(), path.Base(outputRel)), data)
}

// DeleteFacetProgress removes facets.json and every file in the staged output folder, in the current run, every
// earlier run work folder (which a later run would otherwise read as fallback) and the old legacy paths. Missing
// files are fine.
func (repository *facetProgressRepository) DeleteFacetProgress() error {
	runIDs, err := sharedrepositories.ListRunIDs(repository.fileStore)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	locations := []struct{ progressPath, outputDirectory string }{
		{repository.progressPath(), repository.outputDirectory()},
		{legacyFacetProgressFile, legacyFacetOutputDirectory},
	}
	for _, runID := range runIDs {
		seen[runID] = true
		locations = append(locations, struct{ progressPath, outputDirectory string }{
			sharedrepositories.RunWorkPath(runID, "research/facets.json"),
			sharedrepositories.RunWorkPath(runID, "research/facet_outputs"),
		})
	}
	if !seen[repository.runID] {
		locations = append(locations, struct{ progressPath, outputDirectory string }{
			sharedrepositories.RunWorkPath(repository.runID, "research/facets.json"),
			sharedrepositories.RunWorkPath(repository.runID, "research/facet_outputs"),
		})
	}
	for _, location := range locations {
		if err := repository.fileStore.DeleteFile(location.progressPath); err != nil {
			return err
		}
		outputFiles, err := repository.fileStore.ListFiles(location.outputDirectory)
		if err != nil {
			return err
		}
		for _, outputFile := range outputFiles {
			if err := repository.fileStore.DeleteFile(outputFile); err != nil {
				return err
			}
		}
	}
	return nil
}

// facetOutputPath builds research/facet_outputs/<facet>.json, only for the six known facets,
// so no path can ever be built from other text.
func facetOutputPath(facet string) (string, error) {
	for _, knownFacet := range researchmodels.ResearchFacetNames() {
		if knownFacet == facet {
			return "research/facet_outputs/" + facet + ".json", nil
		}
	}
	return "", researcherrors.NewErrFacetProgressCorrupt("research/facet_outputs", fmt.Sprintf("unknown facet %q", facet), nil)
}

// decodeFacetFile checks the schema version, then decodes the whole file strictly into target.
func decodeFacetFile(fileName string, data []byte, target any, supportedVersion int) error {
	if err := checkFacetFileVersion(fileName, data, supportedVersion); err != nil {
		return err
	}
	return decodeFacetJSON(fileName, data, target)
}

// decodeFacetJSON decodes one whole JSON object strictly into target.
func decodeFacetJSON(fileName string, data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return researcherrors.NewErrFacetProgressCorrupt(fileName, "cannot decode: "+err.Error(), err)
	}
	var trailingValue json.RawMessage
	if err := decoder.Decode(&trailingValue); err != io.EOF {
		return researcherrors.NewErrFacetProgressCorrupt(fileName, "unexpected data after the JSON object", nil)
	}
	return nil
}

// checkFacetFileVersion accepts versions up to supportedVersion: missing, not a whole number or below 1 is
// corrupt, and a newer version was written by a later forge.
func checkFacetFileVersion(fileName string, data []byte, supportedVersion int) error {
	var header facetFileHeader
	if err := json.Unmarshal(data, &header); err != nil {
		return researcherrors.NewErrFacetProgressCorrupt(fileName, "cannot decode: "+err.Error(), err)
	}
	if header.SchemaVersion == nil {
		return researcherrors.NewErrFacetProgressCorrupt(fileName, "schema_version is missing", nil)
	}
	version := *header.SchemaVersion
	if version < 1 {
		return researcherrors.NewErrFacetProgressCorrupt(fileName, fmt.Sprintf("schema_version %d is not valid", version), nil)
	}
	if version > supportedVersion {
		return researcherrors.NewErrUnsupportedFacetProgressVersion(fileName, version, supportedVersion)
	}
	return nil
}
