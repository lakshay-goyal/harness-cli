package researchrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/migrations"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Research file paths of the default run, relative to the forge folder. Exported so services can name them in errors.
const (
	ResearchClaimsFile    = "runs/current/work/research/claims.jsonl"
	ResearchReferenceFile = "runs/current/work/research/reference.json"
	ResearchGapsFile      = "runs/current/work/research/gaps.json"
	ResearchBriefFile     = "research.md"
)

// Legacy research paths at the top of .forge, still read for two releases.
const (
	legacyResearchClaimsFile    = "research/claims.jsonl"
	legacyResearchReferenceFile = "research/reference.json"
	legacyResearchGapsFile      = "research/gaps.json"
	legacyResearchBriefFile     = "research/brief.md"
)

type researchRepository struct {
	fileStore types.FileStore
	runID     string
}

// NewResearchRepository creates a ResearchRepository on top of any FileStore. The optional run id names
// runs/<run-id>/work; without one, runs/current/work is used.
func NewResearchRepository(fileStore types.FileStore, runID ...string) types.ResearchRepository {
	return &researchRepository{fileStore: fileStore, runID: firstRunID(runID)}
}

// RunWorkLocation returns the actual path of a work file in this repository's run folder.
func (repository *researchRepository) RunWorkLocation(relativePath string) string {
	return sharedrepositories.RunWorkPath(repository.runID, relativePath)
}

// ClaimsLocation returns the run path of claims.jsonl for this repository; fakes without a run id keep the default.
func ClaimsLocation(repository types.ResearchRepository) string {
	return researchWorkLocation(repository, "research/claims.jsonl", ResearchClaimsFile)
}

// ReferenceLocation returns the run path of reference.json for this repository.
func ReferenceLocation(repository types.ResearchRepository) string {
	return researchWorkLocation(repository, "research/reference.json", ResearchReferenceFile)
}

// GapsLocation returns the run path of gaps.json for this repository.
func GapsLocation(repository types.ResearchRepository) string {
	return researchWorkLocation(repository, "research/gaps.json", ResearchGapsFile)
}

// researchWorkLocation asks a real repository for its run path; fakes without one get the default path.
func researchWorkLocation(repository types.ResearchRepository, relativePath string, defaultPath string) string {
	if locator, ok := repository.(interface{ RunWorkLocation(string) string }); ok {
		return locator.RunWorkLocation(relativePath)
	}
	return defaultPath
}

// firstRunID returns the first given run id, normalised.
func firstRunID(runIDs []string) string {
	if len(runIDs) > 0 {
		return sharedrepositories.NormalizeRunID(runIDs[0])
	}
	return sharedrepositories.NormalizeRunID("")
}

// claimsPath is runs/<run-id>/work/research/claims.jsonl.
func (repository *researchRepository) claimsPath() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/claims.jsonl")
}

// referencePath is runs/<run-id>/work/research/reference.json.
func (repository *researchRepository) referencePath() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/reference.json")
}

// gapsPath is runs/<run-id>/work/research/gaps.json.
func (repository *researchRepository) gapsPath() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/gaps.json")
}

// briefPath is research.md at the top of .forge.
func (repository *researchRepository) briefPath() string {
	return sharedrepositories.ResearchFileName
}

// AppendClaims adds every claim as one JSON line. A new log is appended to in one AppendFile call. When only an
// older run work log or the old research/claims.jsonl exists, its lines are copied to the new path together with
// the new claims.
func (repository *researchRepository) AppendClaims(claims []researchmodels.Claim) error {
	if len(claims) == 0 {
		return nil
	}
	data, err := encodeClaimLines(claims)
	if err != nil {
		return err
	}
	newPath := repository.claimsPath()
	newExists, err := repository.fileStore.FileExists(newPath)
	if err != nil {
		return err
	}
	if !newExists {
		handled, err := repository.writeClaimsWithPriorData(newPath, data)
		if err != nil {
			return err
		}
		if handled {
			return nil
		}
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.AppendFile(newPath, data)
}

// writeClaimsWithPriorData copies older run-work claims and the new claims into a new claims log.
func (repository *researchRepository) writeClaimsWithPriorData(newPath string, data []byte) (bool, error) {
	priorData, _, priorErr := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		"research/claims.jsonl", legacyResearchClaimsFile)
	if errors.Is(priorErr, fs.ErrNotExist) {
		return false, nil
	}
	if priorErr != nil {
		return false, priorErr
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return false, err
	}
	return true, repository.fileStore.WriteFile(newPath, append(append([]byte{}, priorData...), data...))
}

// FindClaims reads every claim in file order. New path first, then the newest run work, then the old path.
// A missing file means no claims yet.
func (repository *researchRepository) FindClaims() ([]researchmodels.Claim, error) {
	data, pathRead, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		"research/claims.jsonl", legacyResearchClaimsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return []researchmodels.Claim{}, nil
	}
	if err != nil {
		return nil, err
	}
	upgradedData, err := migrations.UpgradeClaims(data)
	if err != nil {
		return nil, researcherrors.NewErrResearchFileCorrupt(pathRead, 0, "cannot decode: "+err.Error(), err)
	}
	claims := []researchmodels.Claim{}
	lines := strings.Split(string(upgradedData), "\n")
	for index, line := range lines {
		isEmptyPieceAfterFinalNewline := index == len(lines)-1 && line == ""
		if isEmptyPieceAfterFinalNewline {
			continue
		}
		claim, err := decodeClaimLine(pathRead, index+1, []byte(line))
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
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.claimsPath(), data)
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
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.referencePath(), data)
}

// FindReference reads reference.json. A missing file matches fs.ErrNotExist.
func (repository *researchRepository) FindReference() (*researchmodels.ReferenceWorkflow, error) {
	data, pathRead, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		"research/reference.json", legacyResearchReferenceFile)
	if err != nil {
		return nil, err
	}
	var reference researchmodels.ReferenceWorkflow
	if err := decodeWholeFile(pathRead, data, &reference); err != nil {
		return nil, err
	}
	if err := checkFileSchemaVersion(pathRead, reference.SchemaVersion); err != nil {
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
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.gapsPath(), data)
}

// FindGaps reads gaps.json. A missing file matches fs.ErrNotExist.
func (repository *researchRepository) FindGaps() (*researchmodels.GapList, error) {
	data, pathRead, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		"research/gaps.json", legacyResearchGapsFile)
	if err != nil {
		return nil, err
	}
	var gapList researchmodels.GapList
	if err := decodeWholeFile(pathRead, data, &gapList); err != nil {
		return nil, err
	}
	if err := checkFileSchemaVersion(pathRead, gapList.SchemaVersion); err != nil {
		return nil, err
	}
	if gapList.Gaps == nil {
		gapList.Gaps = []researchmodels.Gap{} // callers never see a nil list
	}
	return &gapList, nil
}

// SaveBrief writes the research Markdown to research.md, replacing research/brief.md.
func (repository *researchRepository) SaveBrief(markdown []byte) error {
	return repository.fileStore.WriteFile(repository.briefPath(), markdown)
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

// decodeClaimLine reads one line and says exactly what is wrong with it if it is bad.
func decodeClaimLine(fileName string, lineNumber int, line []byte) (researchmodels.Claim, error) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(fileName, lineNumber, "line is blank", nil)
	}
	if string(trimmed) == "null" {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(fileName, lineNumber, "not a JSON object", nil)
	}
	var claim researchmodels.Claim
	if err := json.Unmarshal(line, &claim); err != nil {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(fileName, lineNumber, "cannot decode: "+err.Error(), err)
	}
	if strings.TrimSpace(claim.ID) == "" {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(fileName, lineNumber, "id is missing", nil)
	}
	if claim.SchemaVersion < 0 {
		return researchmodels.Claim{}, researcherrors.NewErrResearchFileCorrupt(fileName, lineNumber, "schema_version is negative", nil)
	}
	if claim.SchemaVersion > researchmodels.CurrentClaimSchemaVersion {
		return researchmodels.Claim{}, researcherrors.NewErrUnsupportedResearchVersion(
			fileName, lineNumber, claim.SchemaVersion, researchmodels.CurrentClaimSchemaVersion)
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
	if strings.HasSuffix(fileName, "research/reference.json") {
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

// templateMatchPath is runs/<run-id>/work/research/template_match.json.
func (repository *researchRepository) templateMatchPath() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/template_match.json")
}

// SaveTemplateMatch writes the best template match as pretty JSON in one atomic write.
func (repository *researchRepository) SaveTemplateMatch(match *researchmodels.TemplateMatch) error {
	if match == nil {
		return sharederrors.NewErrInvalidInput("template_match", "is required")
	}
	copied := *match
	copied.SchemaVersion = researchmodels.CurrentTemplateMatchSchemaVersion
	data, err := sharedrepositories.EncodePrettyJSON(copied)
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.templateMatchPath(), data)
}

// FindTemplateMatch reads template_match.json. A missing file matches fs.ErrNotExist.
func (repository *researchRepository) FindTemplateMatch() (*researchmodels.TemplateMatch, error) {
	data, pathRead, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		"research/template_match.json", "research/template_match.json")
	if err != nil {
		return nil, err
	}
	var match researchmodels.TemplateMatch
	if err := decodeWholeFile(pathRead, data, &match); err != nil {
		return nil, err
	}
	if match.SchemaVersion > researchmodels.CurrentTemplateMatchSchemaVersion {
		return nil, researcherrors.NewErrUnsupportedResearchVersion(pathRead, 0, match.SchemaVersion, researchmodels.CurrentTemplateMatchSchemaVersion)
	}
	return &match, nil
}
