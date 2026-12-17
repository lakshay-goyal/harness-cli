package researchrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Research file paths, relative to the forge folder. Exported so services can name them in errors.
const (
	ResearchClaimsFile    = "research/claims.jsonl"
	ResearchReferenceFile = "research/reference.json"
	ResearchGapsFile      = "research/gaps.json"
	ResearchBriefFile     = "research/brief.md"
)

type researchRepository struct {
	fileStore types.FileStore
}

// NewResearchRepository creates a ResearchRepository on top of any FileStore.
func NewResearchRepository(fileStore types.FileStore) types.ResearchRepository {
	return &researchRepository{fileStore: fileStore}
}

// AppendClaims adds every claim as one JSON line, with one append call.
func (repository *researchRepository) AppendClaims(claims []researchmodels.Claim) error {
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
func (repository *researchRepository) FindClaims() ([]researchmodels.Claim, error) {
	data, err := repository.fileStore.ReadFile(ResearchClaimsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return []researchmodels.Claim{}, nil
	}
	if err != nil {
		return nil, err
	}

	claims := []researchmodels.Claim{}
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
func (repository *researchRepository) ReplaceClaims(claims []researchmodels.Claim) error {
	data, err := encodeClaimLines(claims)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ResearchClaimsFile, data)
}

// SaveReference writes reference.json as pretty JSON. The caller's value is not changed.
func (repository *researchRepository) SaveReference(reference *researchmodels.ReferenceWorkflow) error {
	if reference == nil {
		return sharederrors.NewErrInvalidInput("reference", "is required")
	}
	copied := *reference
	copied.SchemaVersion = researchmodels.CurrentReferenceWorkflowSchemaVersion
	if copied.Steps == nil {
		copied.Steps = []researchmodels.ReferenceStep{}
	}
	data, err := sharedrepositories.EncodePrettyJSON(copied)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ResearchReferenceFile, data)
}

// FindReference reads reference.json. A missing file matches fs.ErrNotExist.
func (repository *researchRepository) FindReference() (*researchmodels.ReferenceWorkflow, error) {
	data, err := repository.fileStore.ReadFile(ResearchReferenceFile)
	if err != nil {
		return nil, err
	}
	var reference researchmodels.ReferenceWorkflow
	if err := decodeWholeFile(ResearchReferenceFile, data, &reference); err != nil {
		return nil, err
	}
	if err := checkFileSchemaVersion(ResearchReferenceFile, reference.SchemaVersion); err != nil {
		return nil, err
	}
	if reference.Steps == nil {
		reference.Steps = []researchmodels.ReferenceStep{} // callers never see a nil list
	}
	return &reference, nil
}

// SaveGaps writes gaps.json as pretty JSON. The caller's value is not changed.
func (repository *researchRepository) SaveGaps(gapList *researchmodels.GapList) error {
	if gapList == nil {
		return sharederrors.NewErrInvalidInput("gap_list", "is required")
	}
	copied := *gapList
	copied.SchemaVersion = researchmodels.CurrentGapListSchemaVersion
	if copied.Gaps == nil {
		copied.Gaps = []researchmodels.Gap{}
	}
	data, err := sharedrepositories.EncodePrettyJSON(copied)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ResearchGapsFile, data)
}

// FindGaps reads gaps.json. A missing file matches fs.ErrNotExist.
func (repository *researchRepository) FindGaps() (*researchmodels.GapList, error) {
	data, err := repository.fileStore.ReadFile(ResearchGapsFile)
	if err != nil {
		return nil, err
	}
	var gapList researchmodels.GapList
	if err := decodeWholeFile(ResearchGapsFile, data, &gapList); err != nil {
		return nil, err
	}
	if err := checkFileSchemaVersion(ResearchGapsFile, gapList.SchemaVersion); err != nil {
		return nil, err
	}
	if gapList.Gaps == nil {
		gapList.Gaps = []researchmodels.Gap{} // callers never see a nil list
	}
	return &gapList, nil
}

// SaveBrief writes the brief Markdown unchanged.
func (repository *researchRepository) SaveBrief(markdown []byte) error {
	return repository.fileStore.WriteFile(ResearchBriefFile, markdown)
}

// EncodeClaimLine turns one claim into one JSON line ending in a newline.
func EncodeClaimLine(claim researchmodels.Claim) ([]byte, error) {
	return sharedrepositories.EncodeJSON(claim, "")
}

// encodeClaimLines turns many claims into lines, stamping the current schema version on each copy.
func encodeClaimLines(claims []researchmodels.Claim) ([]byte, error) {
	var allLines bytes.Buffer
	for _, claim := range claims {
		claim.SchemaVersion = researchmodels.CurrentClaimSchemaVersion // claim is a copy
		line, err := EncodeClaimLine(claim)
		if err != nil {
			return nil, err
		}
		allLines.Write(line)
	}
	return allLines.Bytes(), nil
}

// storedClaimLine reads both the current claim shape and the version-1 "claim" field.
type storedClaimLine struct {
	researchmodels.Claim
	LegacyClaim string `json:"claim"`
}

// decodeClaimLine reads one line and says exactly what is wrong with it if it is bad.
func decodeClaimLine(lineNumber int, line []byte) (researchmodels.Claim, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "line is blank", nil)
	}
	if string(trimmed) == "null" {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "not a JSON object", nil)
	}
	var storedClaim storedClaimLine
	if err := json.Unmarshal(line, &storedClaim); err != nil {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "cannot decode: "+err.Error(), err)
	}
	claim := storedClaim.Claim
	if strings.TrimSpace(claim.ID) == "" {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "id is missing", nil)
	}
	if claim.SchemaVersion < 0 {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(ResearchClaimsFile, lineNumber, "schema_version is negative", nil)
	}
	if claim.SchemaVersion > researchmodels.CurrentClaimSchemaVersion {
		return researchmodels.Claim{}, researcherrors.NewErrUnsupportedResearchVersion(
			ResearchClaimsFile, lineNumber, claim.SchemaVersion, researchmodels.CurrentClaimSchemaVersion)
	}
	// Version 1 stored the checked text as "claim". The migration copies it into fact; meaning stays empty.
	if strings.TrimSpace(claim.Fact) == "" && storedClaim.LegacyClaim != "" {
		claim.Fact = storedClaim.LegacyClaim
	}
	claim.SchemaVersion = researchmodels.CurrentClaimSchemaVersion
	return claim, nil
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
	supportedVersion := researchmodels.CurrentGapListSchemaVersion
	if fileName == ResearchReferenceFile {
		supportedVersion = researchmodels.CurrentReferenceWorkflowSchemaVersion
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
