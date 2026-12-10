package researchrepositories

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/storage"
)

// Facet progress paths, relative to the forge folder.
const (
	FacetProgressFile    = "research/facets.json"
	FacetOutputDirectory = "research/facet_outputs"
)

// FacetProgressRepository saves and loads research/facets.json and the staged facet outputs.
type FacetProgressRepository interface {
	FindFacetProgress() (*researchmodels.FacetProgress, error)         // fs.ErrNotExist when missing
	SaveFacetProgress(progress *researchmodels.FacetProgress) error    // json.MarshalIndent + atomic WriteFile
	FindFacetOutput(facet string) (*researchmodels.FacetOutput, error) // fs.ErrNotExist when missing
	SaveFacetOutput(output *researchmodels.FacetOutput) error          // <FacetOutputDirectory>/<facet>.json
	DeleteFacetProgress() error                                        // facets.json + every file ListFiles finds in FacetOutputDirectory
}

type facetProgressRepository struct {
	fileStore storage.FileStore
}

// facetFileHeader reads only the schema version, so a missing or non-integer version can be told apart.
type facetFileHeader struct {
	SchemaVersion *int `json:"schema_version"`
}

// NewFacetProgressRepository creates the repository on top of any FileStore.
func NewFacetProgressRepository(fileStore storage.FileStore) FacetProgressRepository {
	return &facetProgressRepository{fileStore: fileStore}
}

// FindFacetProgress reads research/facets.json. A missing file matches fs.ErrNotExist.
func (repository *facetProgressRepository) FindFacetProgress() (*researchmodels.FacetProgress, error) {
	data, err := repository.fileStore.ReadFile(FacetProgressFile)
	if err != nil {
		return nil, err
	}
	var progress researchmodels.FacetProgress
	if err := decodeFacetFile(FacetProgressFile, data, &progress); err != nil {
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
	return repository.fileStore.WriteFile(FacetProgressFile, data)
}

// FindFacetOutput reads the staged output of one facet. A missing file matches fs.ErrNotExist.
func (repository *facetProgressRepository) FindFacetOutput(facet string) (*researchmodels.FacetOutput, error) {
	outputPath, err := facetOutputPath(facet)
	if err != nil {
		return nil, err
	}
	data, err := repository.fileStore.ReadFile(outputPath)
	if err != nil {
		return nil, err
	}
	var output researchmodels.FacetOutput
	if err := decodeFacetFile(outputPath, data, &output); err != nil {
		return nil, err
	}
	return &output, nil
}

// SaveFacetOutput writes the staged output of one facet as pretty JSON in one atomic write.
func (repository *facetProgressRepository) SaveFacetOutput(output *researchmodels.FacetOutput) error {
	outputPath, err := facetOutputPath(output.Facet)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(output, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(outputPath, data)
}

// DeleteFacetProgress removes facets.json and every file in the staged output folder. Missing files are fine.
func (repository *facetProgressRepository) DeleteFacetProgress() error {
	if err := repository.fileStore.DeleteFile(FacetProgressFile); err != nil {
		return err
	}
	outputFiles, err := repository.fileStore.ListFiles(FacetOutputDirectory)
	if err != nil {
		return err
	}
	for _, outputFile := range outputFiles {
		if err := repository.fileStore.DeleteFile(outputFile); err != nil {
			return err
		}
	}
	return nil
}

// facetOutputPath builds research/facet_outputs/<facet>.json, only for the six known facets,
// so no path can ever be built from other text.
func facetOutputPath(facet string) (string, error) {
	for _, knownFacet := range researchmodels.ResearchFacetNames() {
		if knownFacet == facet {
			return FacetOutputDirectory + "/" + facet + ".json", nil
		}
	}
	return "", researcherrors.NewErrFacetProgressCorrupt(FacetOutputDirectory, fmt.Sprintf("unknown facet %q", facet), nil)
}

// decodeFacetFile checks the schema version, then decodes the whole file strictly into target.
func decodeFacetFile(fileName string, data []byte, target any) error {
	if err := checkFacetFileVersion(fileName, data); err != nil {
		return err
	}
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

// checkFacetFileVersion accepts only schema_version 1: missing, not a whole number or below 1 is corrupt,
// above 1 was written by a newer forge.
func checkFacetFileVersion(fileName string, data []byte) error {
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
	if version > researchmodels.CurrentFacetProgressSchemaVersion {
		return researcherrors.NewErrUnsupportedFacetProgressVersion(fileName, version, researchmodels.CurrentFacetProgressSchemaVersion)
	}
	return nil
}
