package repositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/storage"
)

// Research file paths, relative to the forge folder. Exported so services can name them in errors.
const (
	ResearchClaimsFile    = "research/claims.jsonl"
	ResearchReferenceFile = "research/reference.json"
	ResearchGapsFile      = "research/gaps.json"
	ResearchBriefFile     = "research/brief.md"
)

// ResearchRepository saves and loads the research artifacts in .forge/research/.
type ResearchRepository interface {
	AppendClaims(claims []models.Claim) error
	FindClaims() ([]models.Claim, error)
	ReplaceClaims(claims []models.Claim) error
	SaveReference(reference *models.ReferenceWorkflow) error
	FindReference() (*models.ReferenceWorkflow, error)
	SaveGaps(gapList *models.GapList) error
	FindGaps() (*models.GapList, error)
	SaveBrief(markdown []byte) error
}

type researchRepository struct {
	fileStore storage.FileStore
}

// NewResearchRepository creates a ResearchRepository on top of any FileStore.
func NewResearchRepository(fileStore storage.FileStore) ResearchRepository {
	return &researchRepository{fileStore: fileStore}
}

// AppendClaims adds every claim as one JSON line, with one append call.
func (repository *researchRepository) AppendClaims(claims []models.Claim) error {
	if len(claims) == 0 {
		return nil
	}
	data, err := encodeClaimLines(claims)
	if err != nil {
		return err
	}
	return repository.fileStore.AppendFile(ResearchClaimsFile, data)
}

// FindClaims reads every claim in file order. A missing file means no claims yet.
func (repository *researchRepository) FindClaims() ([]models.Claim, error) {
	data, err := repository.fileStore.ReadFile(ResearchClaimsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return []models.Claim{}, nil
	}
	if err != nil {
		return nil, err
	}

	claims := []models.Claim{}
	lines := strings.Split(string(data), "\n")
	for index, line := range lines {
		isEmptyPieceAfterFinalNewline := index == len(lines)-1 && line == ""
		if isEmptyPieceAfterFinalNewline {
			continue
		}
		claim, err := decodeClaimLine(index+1, []byte(line))
		if err != nil {
			return nil, err
		}
		claims = append(claims, claim)
	}
	return claims, nil
}

// ReplaceClaims rewrites the whole claims file in one atomic write.
func (repository *researchRepository) ReplaceClaims(claims []models.Claim) error {
	data, err := encodeClaimLines(claims)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ResearchClaimsFile, data)
}

// SaveReference writes reference.json as pretty JSON. The caller's value is not changed.
func (repository *researchRepository) SaveReference(reference *models.ReferenceWorkflow) error {
	if reference == nil {
		return sharederrors.NewErrInvalidInput("reference", "is required")
	}
	copied := *reference
	copied.SchemaVersion = models.CurrentReferenceWorkflowSchemaVersion
	if copied.Steps == nil {
		copied.Steps = []models.ReferenceStep{}
	}
	data, err := encodePrettyJSON(copied)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ResearchReferenceFile, data)
}

// FindReference reads reference.json. A missing file matches fs.ErrNotExist.
func (repository *researchRepository) FindReference() (*models.ReferenceWorkflow, error) {
	data, err := repository.fileStore.ReadFile(ResearchReferenceFile)
	if err != nil {
		return nil, err
	}
	var reference models.ReferenceWorkflow
	if err := decodeWholeFile(ResearchReferenceFile, data, &reference); err != nil {
		return nil, err
	}
	if err := checkFileSchemaVersion(ResearchReferenceFile, reference.SchemaVersion); err != nil {
		return nil, err
	}
	if reference.Steps == nil {
		reference.Steps = []models.ReferenceStep{} // callers never see a nil list
	}
	return &reference, nil
}

// SaveGaps writes gaps.json as pretty JSON. The caller's value is not changed.
func (repository *researchRepository) SaveGaps(gapList *models.GapList) error {
	if gapList == nil {
		return sharederrors.NewErrInvalidInput("gap_list", "is required")
	}
	copied := *gapList
	copied.SchemaVersion = models.CurrentGapListSchemaVersion
	if copied.Gaps == nil {
		copied.Gaps = []models.Gap{}
	}
	data, err := encodePrettyJSON(copied)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ResearchGapsFile, data)
}

// FindGaps reads gaps.json. A missing file matches fs.ErrNotExist.
func (repository *researchRepository) FindGaps() (*models.GapList, error) {
	data, err := repository.fileStore.ReadFile(ResearchGapsFile)
	if err != nil {
		return nil, err
	}
	var gapList models.GapList
	if err := decodeWholeFile(ResearchGapsFile, data, &gapList); err != nil {
		return nil, err
	}
	if err := checkFileSchemaVersion(ResearchGapsFile, gapList.SchemaVersion); err != nil {
		return nil, err
	}
	if gapList.Gaps == nil {
		gapList.Gaps = []models.Gap{} // callers never see a nil list
	}
	return &gapList, nil
}

// SaveBrief writes the brief Markdown unchanged.
func (repository *researchRepository) SaveBrief(markdown []byte) error {
	return repository.fileStore.WriteFile(ResearchBriefFile, markdown)
}

// encodeClaimLine turns one claim into one JSON line ending in a newline.
func encodeClaimLine(claim models.Claim) ([]byte, error) {
	return encodeJSON(claim, "")
}

// encodeClaimLines turns many claims into lines, stamping the current schema version on each copy.
func encodeClaimLines(claims []models.Claim) ([]byte, error) {
	var allLines bytes.Buffer
	for _, claim := range claims {
		claim.SchemaVersion = models.CurrentClaimSchemaVersion // claim is a copy
		line, err := encodeClaimLine(claim)
		if err != nil {
			return nil, err
		}
		allLines.Write(line)
	}
	return allLines.Bytes(), nil
}

// decodeClaimLine reads one line and says exactly what is wrong with it if it is bad.
func decodeClaimLine(lineNumber int, line []byte) (models.Claim, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return models.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "line is blank", nil)
	}
	if string(trimmed) == "null" {
		return models.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "not a JSON object", nil)
	}
	var claim models.Claim
	if err := json.Unmarshal(line, &claim); err != nil {
		return models.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "cannot decode: "+err.Error(), err)
	}
	if strings.TrimSpace(claim.ID) == "" {
		return models.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "id is missing", nil)
	}
	if claim.SchemaVersion < 0 {
		return models.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "schema_version is negative", nil)
	}
	if claim.SchemaVersion > models.CurrentClaimSchemaVersion {
		return models.Claim{}, researcherrors.NewErrUnsupportedResearchVersion(
			ResearchClaimsFile, lineNumber, claim.SchemaVersion, models.CurrentClaimSchemaVersion)
	}
	if claim.SchemaVersion == 0 {
		claim.SchemaVersion = models.CurrentClaimSchemaVersion // old lines have no version
	}
	return claim, nil
}

// encodePrettyJSON writes 2-space-indented JSON ending in a newline, without escaping & < >.
func encodePrettyJSON(value any) ([]byte, error) {
	return encodeJSON(value, "  ")
}

// encodeJSON is the one place that sets up the JSON encoder.
func encodeJSON(value any, indent string) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if indent != "" {
		encoder.SetIndent("", indent)
	}
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// decodeWholeFile decodes a whole-file JSON object, turning bad bytes into a corrupt-file error.
func decodeWholeFile(fileName string, data []byte, target any) error {
	if err := json.Unmarshal(data, target); err != nil {
		return researcherrors.NewErrResearchFileCorrupt(fileName, 0, "cannot decode: "+err.Error(), err)
	}
	return nil
}

// checkFileSchemaVersion accepts only the version this forge reads for reference.json or gaps.json.
func checkFileSchemaVersion(fileName string, version int) error {
	supportedVersion := models.CurrentGapListSchemaVersion
	if fileName == ResearchReferenceFile {
		supportedVersion = models.CurrentReferenceWorkflowSchemaVersion
	}
	if version == 0 {
		return researcherrors.NewErrResearchFileCorrupt(fileName, 0, "schema_version is missing", nil)
	}
	if version < 0 {
		return researcherrors.NewErrResearchFileCorrupt(fileName, 0, "schema_version is negative", nil)
	}
	if version > supportedVersion {
		return researcherrors.NewErrUnsupportedResearchVersion(fileName, 0, version, supportedVersion)
	}
	return nil
}
