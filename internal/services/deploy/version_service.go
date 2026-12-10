package deploy

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"sort"
	"time"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
)

// maxVersionTextLength is the longest trigger detail or rollback note, in characters.
const maxVersionTextLength = 500

// How the files of one version are named inside versions/<version>/, and where the store files live.
// versionIndexStorePath and versionLivePointerStorePath name the store files in errors only; they must match
// versionIndexFileName and liveVersionFileName in repositories/deployrepositories/version_repository.go.
const (
	versionStoredSpecFileName   = "spec.yaml"
	versionStoredReportFileName = "report.json"
	versionStoredLockFileName   = "forge.lock"
	versionStoredDiffFileName   = "diff.json"
	versionStoredMetaFileName   = "meta.json"
	versionIndexStorePath       = "versions/index.json"
	versionLivePointerStorePath = "versions/live.json"
	versionPromptsSourcePath    = "prompts"
	versionFirstNumber          = "v1.0.0"
)

// VersionSpecDiffer is the part of S52's SpecDiffService that the version store needs (D16).
type VersionSpecDiffer interface {
	Diff(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) designmodels.SpecDiff
}

// RecordVersionRequest asks for a new immutable version.
type RecordVersionRequest struct {
	SpecPath   string // FORGE_DIR-relative; "" = models.DefaultSpecPath
	ReportPath string // FORGE_DIR-relative, e.g. "reports/verify-2026-11-28T09-00.json"
	Bump       string // initial | major | minor | patch
	Trigger    deploymodels.VersionTrigger
}

// PromoteRequest asks to make a recorded version live.
type PromoteRequest struct {
	Version  string
	Evidence deploymodels.PromotionEvidence
}

// RollbackRequest asks to move the live pointer back. ToVersion "" means the default target (D14).
type RollbackRequest struct {
	ToVersion string
	Cause     string // user | monitor_trip
	Note      string // optional, at most 500 characters, no control characters
}

// VersionService keeps the immutable versions and the live pointer.
type VersionService interface {
	// RecordVersion stores the spec, report, lock and prompts as a new version that is never rewritten.
	RecordVersion(request RecordVersionRequest) (*deploymodels.WorkflowVersionMeta, error)
	// Promote makes a recorded version live when the promotion rule allows it.
	Promote(request PromoteRequest) (deploymodels.PromotionDecision, error)
	// CanPromote is the pure promotion rule (it delegates to the package-level CanPromote).
	CanPromote(candidate deploymodels.PromotionCandidate, live *verifymodels.VerifyReport) deploymodels.PromotionDecision
	// History lists every recorded version, newest first.
	History() (deploymodels.VersionHistory, error)
	// Rollback moves the live pointer back to a version that was live before.
	Rollback(request RollbackRequest) (deploymodels.LiveVersionChange, error)
}

type versionService struct {
	versionRepository deployrepositories.VersionRepository
	specService       design.SpecService
	reportRepository  verifyrepositories.ReportRepository
	specDiffer        VersionSpecDiffer
	logger            *slog.Logger
	currentTime       func() time.Time
}

// NewVersionService is the factory for VersionService. The report repository works on the FORGE_DIR store.
func NewVersionService(
	versionRepository deployrepositories.VersionRepository,
	specService design.SpecService,
	reportRepository verifyrepositories.ReportRepository,
	specDiffer VersionSpecDiffer,
	logger *slog.Logger,
	currentTime func() time.Time,
) VersionService {
	return &versionService{
		versionRepository: versionRepository,
		specService:       specService,
		reportRepository:  reportRepository,
		specDiffer:        specDiffer,
		logger:            logger,
		currentTime:       currentTime,
	}
}

// ---------------------------------------------------------------------------------------------
// RecordVersion
// ---------------------------------------------------------------------------------------------

// RecordVersion copies the working spec, verify report, forge.lock and prompts into a new
// versions/<version>/ folder, checks the copies, and writes meta.json last (D01).
func (service *versionService) RecordVersion(request RecordVersionRequest) (*deploymodels.WorkflowVersionMeta, error) {
	// 1. Check the trigger detail and both paths before anything is read.
	specPath, err := guardRecordVersionRequest(request)
	if err != nil {
		return nil, err
	}
	// 2. Load the numbers handed out so far and the live pointer.
	index, livePointer, err := service.loadVersionStore()
	if err != nil {
		return nil, err
	}
	// 3. Pick the next number; a finished version with that number is never rewritten.
	version, err := service.allocateVersionNumber(index, request)
	if err != nil {
		return nil, err
	}
	// 4. Read the spec, the verify report, forge.lock and the prompts.
	// 5. Copy them byte for byte into versions/<version>/.
	fileRecords, err := service.readAndCopyVersionSources(version, specPath, request.ReportPath)
	if err != nil {
		return nil, err
	}
	// 6. The stored report must decode and must have passed (checks run on the copies, D07).
	report, err := service.loadPassedStoredReport(version, request.ReportPath)
	if err != nil {
		return nil, err
	}
	// 7. The stored report must have checked exactly the stored spec.
	storedSpec, err := service.loadStoredSpecMatchingReport(version, report)
	if err != nil {
		return nil, err
	}
	// 8. When a version is live, save the spec diff from it as diff.json.
	parentVersion := liveVersionOf(livePointer)
	diffRecords, err := service.saveDiffFromParent(version, parentVersion, storedSpec)
	if err != nil {
		return nil, err
	}
	fileRecords = append(fileRecords, diffRecords...)
	// 9. Hand out the number in the index before meta.json, so it is never reused (D02).
	now := service.currentTime()
	if err := service.appendVersionToIndex(index, version, now); err != nil {
		return nil, err
	}
	// 10. Write meta.json last: from now on the version is complete.
	meta := newWorkflowVersionMeta(version, parentVersion, request, report, fileRecords, now)
	if err := service.versionRepository.SaveVersionMeta(meta); err != nil {
		return nil, service.versionSaveError(version, err)
	}
	// 11. Log the number only; the trigger detail is never logged (R30).
	service.logger.Info("version recorded", "version", version, "parent_version", parentVersion)
	return meta, nil
}

// readAndCopyVersionSources reads the spec, the verify report, forge.lock and the prompts, then copies them byte
// for byte into versions/<version>/.
func (service *versionService) readAndCopyVersionSources(version string, specPath string, reportPath string) ([]deploymodels.VersionFileRecord, error) {
	sources, err := service.readVersionSources(specPath, reportPath)
	if err != nil {
		return nil, err
	}
	return service.writeVersionCopies(version, sources)
}

// loadPassedStoredReport loads the stored report; it must decode and must have passed.
func (service *versionService) loadPassedStoredReport(version string, reportPath string) (*verifymodels.VerifyReport, error) {
	report, err := service.loadStoredReport(version, reportPath)
	if err != nil {
		return nil, err
	}
	if err := guardVersionReportPassed(report); err != nil {
		return nil, err
	}
	return report, nil
}

// guardVersionIsPromotable checks the version is known, finished and newer than the live one, then re-hashes
// every stored file.
func (service *versionService) guardVersionIsPromotable(index *deploymodels.VersionIndex, version string, liveVersion string) error {
	if err := guardVersionIsIndexed(index, version); err != nil {
		return err
	}
	meta, err := service.loadCompleteVersionMeta(version)
	if err != nil {
		return err
	}
	if err := guardVersionCanBePromoted(version, liveVersion); err != nil {
		return err
	}
	return service.verifyVersionFiles(meta)
}

// loadPromotionReports loads the candidate's stored report and the live version's stored report (nil when nothing is live).
func (service *versionService) loadPromotionReports(version string, liveVersion string) (*verifymodels.VerifyReport, *verifymodels.VerifyReport, error) {
	candidateReport, err := service.loadVersionReport(version)
	if err != nil {
		return nil, nil, err
	}
	liveReport, err := service.loadLiveVersionReport(liveVersion)
	if err != nil {
		return nil, nil, err
	}
	return candidateReport, liveReport, nil
}

// allocateVersionNumber checks the bump and trigger against the store and returns the next number.
// The first version is v1.0.0; later ones bump the highest indexed number, finished or not.
func (service *versionService) allocateVersionNumber(index *deploymodels.VersionIndex, request RecordVersionRequest) (string, error) {
	if err := guardBumpAndTriggerFitStore(index, request.Bump, request.Trigger.Kind); err != nil {
		return "", err
	}
	version, err := nextIndexedVersion(index, request.Bump)
	if err != nil {
		return "", err
	}
	metaExists, err := service.versionRepository.VersionMetaExists(version)
	if err != nil {
		return "", service.versionStoreReadError(err)
	}
	if metaExists {
		return "", deployerrors.NewErrVersionAlreadyExists(version)
	}
	return version, nil
}

// nextIndexedVersion is v1.0.0 for an empty index, or the bump of the highest indexed number.
func nextIndexedVersion(index *deploymodels.VersionIndex, bump string) (string, error) {
	if len(index.Versions) == 0 {
		return versionFirstNumber, nil
	}
	versionNumbers, err := indexedVersionNumbersNewestFirst(index)
	if err != nil {
		return "", err
	}
	nextNumber, err := NextWorkflowVersion(versionNumbers[0], bump)
	if err != nil {
		return "", err
	}
	return FormatWorkflowVersion(nextNumber), nil
}

// readVersionSources reads the files a version is made from: spec.yaml, report.json, forge.lock when the
// project has one, and every file directly in prompts/.
func (service *versionService) readVersionSources(specPath string, reportPath string) ([]deploymodels.VersionSourceFile, error) {
	specData, err := service.versionRepository.ReadSpecSource(specPath)
	if err != nil {
		return nil, service.versionSourceReadError(specPath, err)
	}
	reportData, err := service.versionRepository.ReadReportSource(reportPath)
	if err != nil {
		return nil, service.versionSourceReadError(reportPath, err)
	}
	sources := []deploymodels.VersionSourceFile{
		{Path: versionStoredSpecFileName, Data: specData},
		{Path: versionStoredReportFileName, Data: reportData},
	}
	lockData, lockFound, err := service.versionRepository.ReadLockSource()
	if err != nil {
		return nil, service.versionSourceReadError(versionStoredLockFileName, err)
	}
	if lockFound {
		sources = append(sources, deploymodels.VersionSourceFile{Path: versionStoredLockFileName, Data: lockData})
	}
	promptFiles, err := service.versionRepository.ReadPromptSources()
	if err != nil {
		return nil, service.versionSourceReadError(versionPromptsSourcePath, err)
	}
	return append(sources, promptFiles...), nil
}

// versionSourceReadError turns a failed source read into ErrVersionSourceNotFound or a logged ErrLoadingVersionSource.
func (service *versionService) versionSourceReadError(sourcePath string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return deployerrors.NewErrVersionSourceNotFound(sourcePath)
	}
	service.logger.Error("reading a version source failed", "path", sourcePath, "error", err)
	return deployerrors.NewErrLoadingVersionSource(sourcePath, err)
}

// writeVersionCopies writes every source under versions/<version>/ and returns each file's SHA-256,
// computed from the bytes written.
func (service *versionService) writeVersionCopies(version string, sources []deploymodels.VersionSourceFile) ([]deploymodels.VersionFileRecord, error) {
	fileRecords := []deploymodels.VersionFileRecord{}
	for _, source := range sources {
		if err := service.versionRepository.WriteVersionFile(version, source.Path, source.Data); err != nil {
			return nil, service.versionSaveError(version, err)
		}
		fileRecords = append(fileRecords, deploymodels.VersionFileRecord{Path: source.Path, SHA256: sha256Hex(source.Data)})
	}
	return fileRecords, nil
}

// loadStoredReport decodes the stored report.json. A report Forge cannot read is ErrVersionSourceInvalid
// naming the working report path; a storage failure is ErrLoadingVersionStore.
func (service *versionService) loadStoredReport(version string, reportPath string) (*verifymodels.VerifyReport, error) {
	report, err := service.reportRepository.FindReport(service.versionRepository.VersionFilePath(version, versionStoredReportFileName))
	if err == nil {
		return report, nil
	}
	if service.storedReportFailedOnBytes(version, err) {
		return nil, deployerrors.NewErrVersionSourceInvalid(reportPath, err)
	}
	return nil, service.versionStoreReadError(err)
}

// storedReportFailedOnBytes reports whether FindReport failed on the stored report's bytes rather than on
// storage. Besides the known decode errors, json.Unmarshal can return a plain error (for example
// "created_at": 5), so any error while the stored file itself still reads fine is blamed on the bytes.
func (service *versionService) storedReportFailedOnBytes(version string, err error) bool {
	if isVersionReportDecodeError(err) {
		return true
	}
	_, readError := service.versionRepository.ReadVersionFile(version, versionStoredReportFileName)
	return readError == nil
}

// isVersionReportDecodeError reports whether FindReport failed on the bytes rather than on storage.
// A bad created_at text (for example "yesterday") is a *time.ParseError.
func isVersionReportDecodeError(err error) bool {
	var syntaxError *json.SyntaxError
	var typeError *json.UnmarshalTypeError
	var timeParseError *time.ParseError
	var versionError *monitorerrors.ErrUnsupportedReportVersion
	return errors.As(err, &syntaxError) || errors.As(err, &typeError) || errors.As(err, &timeParseError) || errors.As(err, &versionError)
}

// loadStoredSpecMatchingReport loads the stored spec.yaml and checks that the report was made for it (R10).
// Spec errors are returned unchanged.
func (service *versionService) loadStoredSpecMatchingReport(version string, report *verifymodels.VerifyReport) (*designmodels.WorkflowSpec, error) {
	storedSpec, err := service.specService.GetSpec(service.versionRepository.VersionFilePath(version, versionStoredSpecFileName))
	if err != nil {
		return nil, err
	}
	specHash, err := service.specService.SpecHash(storedSpec)
	if err != nil {
		return nil, err
	}
	if err := guardVersionReportMatchesSpec(specHash, report.SpecHash); err != nil {
		return nil, err
	}
	return storedSpec, nil
}

// saveDiffFromParent writes diff.json from the parent's stored spec to the new stored spec (R11).
// With no parent there is no diff. The returned record hashes the bytes that were written.
func (service *versionService) saveDiffFromParent(version string, parentVersion string, newSpec *designmodels.WorkflowSpec) ([]deploymodels.VersionFileRecord, error) {
	if parentVersion == "" {
		return []deploymodels.VersionFileRecord{}, nil
	}
	parentSpec, err := service.specService.GetSpec(service.versionRepository.VersionFilePath(parentVersion, versionStoredSpecFileName))
	if err != nil {
		return nil, err
	}
	diff := service.specDiffer.Diff(parentSpec, newSpec)
	if err := service.versionRepository.SaveVersionDiff(version, diff); err != nil {
		return nil, service.versionSaveError(version, err)
	}
	diffData, err := service.versionRepository.ReadVersionFile(version, versionStoredDiffFileName)
	if err != nil {
		return nil, service.versionStoreReadError(err)
	}
	return []deploymodels.VersionFileRecord{{Path: versionStoredDiffFileName, SHA256: sha256Hex(diffData)}}, nil
}

// appendVersionToIndex adds the number to versions/index.json.
func (service *versionService) appendVersionToIndex(index *deploymodels.VersionIndex, version string, now time.Time) error {
	updatedIndex := deploymodels.VersionIndex{SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion, Versions: []deploymodels.VersionIndexEntry{}}
	updatedIndex.Versions = append(updatedIndex.Versions, index.Versions...)
	updatedIndex.Versions = append(updatedIndex.Versions, deploymodels.VersionIndexEntry{Version: version, RecordedAt: now})
	if err := service.versionRepository.SaveVersionIndex(&updatedIndex); err != nil {
		return service.versionSaveError(version, err)
	}
	return nil
}

// newWorkflowVersionMeta builds meta.json: the files sorted by path, the lock hash ("" without a lock)
// and the D20 content hash over the sorted list.
func newWorkflowVersionMeta(version string, parentVersion string, request RecordVersionRequest, report *verifymodels.VerifyReport, fileRecords []deploymodels.VersionFileRecord, now time.Time) *deploymodels.WorkflowVersionMeta {
	sort.Slice(fileRecords, func(left int, right int) bool { return fileRecords[left].Path < fileRecords[right].Path })
	return &deploymodels.WorkflowVersionMeta{
		SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion,
		Version:       version,
		ParentVersion: parentVersion,
		Bump:          request.Bump,
		Trigger:       request.Trigger,
		SpecHash:      report.SpecHash,
		LockHash:      lockHashOf(fileRecords),
		Verdict:       report.Verdict,
		Files:         fileRecords,
		ContentHash:   contentHash(fileRecords),
		CreatedAt:     now,
	}
}

// lockHashOf is the SHA-256 of the stored forge.lock, or "" when the version has none.
func lockHashOf(fileRecords []deploymodels.VersionFileRecord) string {
	for _, fileRecord := range fileRecords {
		if fileRecord.Path == versionStoredLockFileName {
			return fileRecord.SHA256
		}
	}
	return ""
}

// ---------------------------------------------------------------------------------------------
// Promote and CanPromote
// ---------------------------------------------------------------------------------------------

// Promote makes a finished version newer than the live one live, when the promotion rule allows it (R20, R21).
func (service *versionService) Promote(request PromoteRequest) (deploymodels.PromotionDecision, error) {
	// 1. The version must be a strict vX.Y.Z.
	if _, err := ParseWorkflowVersion(request.Version); err != nil {
		return deploymodels.PromotionDecision{}, err
	}
	// 2. Load the numbers handed out so far and the live pointer.
	index, livePointer, err := service.loadVersionStore()
	if err != nil {
		return deploymodels.PromotionDecision{}, err
	}
	// 3. The version must be known, finished, and newer than the live one.
	liveVersion := liveVersionOf(livePointer)
	// 4. Re-hash every stored file before the pointer moves (D15).
	if err := service.guardVersionIsPromotable(index, request.Version, liveVersion); err != nil {
		return deploymodels.PromotionDecision{}, err
	}
	// 5. Load the candidate's stored report and the live version's stored report (nil when nothing is live).
	candidateReport, liveReport, err := service.loadPromotionReports(request.Version, liveVersion)
	if err != nil {
		return deploymodels.PromotionDecision{}, err
	}
	// 6. Ask the promotion rule; a refusal leaves live.json as it is.
	candidate := deploymodels.PromotionCandidate{Version: request.Version, Report: candidateReport, Evidence: request.Evidence}
	decision := CanPromote(candidate, liveReport)
	if !decision.Allowed {
		service.logger.Info("promotion refused", "version", request.Version, "reasons", len(decision.Reasons))
		return decision, deployerrors.NewErrPromotionRefused(request.Version, promotionDecisionRules(decision))
	}
	// 7. Move the live pointer, appending one promote change.
	change := deploymodels.LiveVersionChange{At: service.currentTime(), Kind: deploymodels.LiveVersionChangePromote, FromVersion: liveVersion, ToVersion: request.Version}
	if err := service.saveLivePointerChange(livePointer, change); err != nil {
		return deploymodels.PromotionDecision{}, err
	}
	// 8. Log the version numbers only.
	service.logger.Info("version promoted", "version", request.Version, "from_version", liveVersion)
	return decision, nil
}

// CanPromote delegates to the pure promotion rule (D09).
func (service *versionService) CanPromote(candidate deploymodels.PromotionCandidate, live *verifymodels.VerifyReport) deploymodels.PromotionDecision {
	return CanPromote(candidate, live)
}

// loadVersionReport loads a finished version's stored report.json. A missing or unreadable report means
// the version is damaged, so the pointer never moves on a guess (fail closed).
func (service *versionService) loadVersionReport(version string) (*verifymodels.VerifyReport, error) {
	report, err := service.reportRepository.FindReport(service.versionRepository.VersionFilePath(version, versionStoredReportFileName))
	if err == nil {
		return report, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, deployerrors.NewErrVersionCorrupt(version, versionStoredReportFileName, versionFileMissingReason)
	}
	if service.storedReportFailedOnBytes(version, err) {
		return nil, deployerrors.NewErrVersionCorrupt(version, versionStoredReportFileName, "is not a valid verify report")
	}
	return nil, service.versionStoreReadError(err)
}

// loadLiveVersionReport loads the live version's stored report, or nil when nothing is live.
func (service *versionService) loadLiveVersionReport(liveVersion string) (*verifymodels.VerifyReport, error) {
	if liveVersion == "" {
		return nil, nil
	}
	return service.loadVersionReport(liveVersion)
}

// promotionDecisionRules lists the rule of every reason, in order.
func promotionDecisionRules(decision deploymodels.PromotionDecision) []string {
	rules := []string{}
	for _, reason := range decision.Reasons {
		rules = append(rules, reason.Rule)
	}
	return rules
}

// ---------------------------------------------------------------------------------------------
// History
// ---------------------------------------------------------------------------------------------

// History lists every indexed version newest first, with its status, details and file locations (R27).
func (service *versionService) History() (deploymodels.VersionHistory, error) {
	// 1. Load the numbers handed out so far and the live pointer.
	index, livePointer, err := service.loadVersionStore()
	if err != nil {
		return deploymodels.VersionHistory{}, err
	}
	// 2. Order the numbers newest first, compared as numbers.
	versionNumbers, err := indexedVersionNumbersNewestFirst(index)
	if err != nil {
		return deploymodels.VersionHistory{}, err
	}
	// 3. Build one entry per version from its meta.json; a version without one is incomplete.
	entries := []deploymodels.VersionHistoryEntry{}
	for _, versionNumber := range versionNumbers {
		entry, err := service.historyEntry(FormatWorkflowVersion(versionNumber), livePointer)
		if err != nil {
			return deploymodels.VersionHistory{}, err
		}
		entries = append(entries, entry)
	}
	return deploymodels.VersionHistory{LiveVersion: liveVersionOf(livePointer), Entries: entries}, nil
}

// historyEntry describes one version for forge history.
func (service *versionService) historyEntry(version string, livePointer *deploymodels.LiveVersionPointer) (deploymodels.VersionHistoryEntry, error) {
	meta, found, err := service.findVersionMeta(version)
	if err != nil {
		return deploymodels.VersionHistoryEntry{}, err
	}
	if !found {
		return deploymodels.VersionHistoryEntry{Version: version, Status: deploymodels.VersionStatusIncomplete}, nil
	}
	entry := deploymodels.VersionHistoryEntry{
		Version:        version,
		Status:         versionStatusOf(version, livePointer),
		CreatedAt:      meta.CreatedAt,
		Bump:           meta.Bump,
		Trigger:        meta.Trigger,
		ParentVersion:  meta.ParentVersion,
		Verdict:        meta.Verdict,
		ReportLocation: service.versionFileLocation(version, versionStoredReportFileName),
	}
	if versionFilesInclude(meta.Files, versionStoredDiffFileName) {
		entry.DiffLocation = service.versionFileLocation(version, versionStoredDiffFileName)
	}
	return entry, nil
}

// versionStatusOf is live for the live version, retired for one that was live before, and candidate otherwise.
func versionStatusOf(version string, livePointer *deploymodels.LiveVersionPointer) string {
	if version == liveVersionOf(livePointer) {
		return deploymodels.VersionStatusLive
	}
	if wasEverLive(livePointer, version) {
		return deploymodels.VersionStatusRetired
	}
	return deploymodels.VersionStatusCandidate
}

// versionFileLocation is where one stored file of a version is on disk.
func (service *versionService) versionFileLocation(version string, relativePath string) string {
	return service.versionRepository.StorageLocation(service.versionRepository.VersionFilePath(version, relativePath))
}

// versionFilesInclude reports whether a meta file list holds the path.
func versionFilesInclude(fileRecords []deploymodels.VersionFileRecord, relativePath string) bool {
	for _, fileRecord := range fileRecords {
		if fileRecord.Path == relativePath {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------------------------
// Rollback
// ---------------------------------------------------------------------------------------------

// Rollback moves the live pointer to an earlier live version, or to the --to target (R22–R26).
// It writes only versions/live.json; no file under versions/<semver>/ is touched (D03).
func (service *versionService) Rollback(request RollbackRequest) (deploymodels.LiveVersionChange, error) {
	// 1. Check the cause, the note and the target's format before anything is read.
	if err := guardRollbackRequest(request); err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	// 2. Load the numbers handed out so far and the live pointer.
	index, livePointer, err := service.loadVersionStore()
	if err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	// 3. Something must be live to roll back from.
	liveVersion := liveVersionOf(livePointer)
	if err := guardSomethingIsLive(liveVersion); err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	// 4. Pick the target: the one asked for, or the newest earlier version that was live (D14).
	targetVersion, err := chooseRollbackTarget(livePointer, request.ToVersion)
	if err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	// 5. The target must be known, finished, not live, and live at some time before.
	if err := guardVersionIsIndexed(index, targetVersion); err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	targetMeta, err := service.loadCompleteVersionMeta(targetVersion)
	if err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	if err := guardVersionCanBeRolledBackTo(targetVersion, livePointer); err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	// 6. Re-hash every stored file of the target before the pointer moves (D15).
	if err := service.verifyVersionFiles(targetMeta); err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	// 7. Move the live pointer, appending one rollback change.
	change := deploymodels.LiveVersionChange{
		At: service.currentTime(), Kind: deploymodels.LiveVersionChangeRollback,
		FromVersion: liveVersion, ToVersion: targetVersion, Cause: request.Cause, Note: request.Note,
	}
	if err := service.saveLivePointerChange(livePointer, change); err != nil {
		return deploymodels.LiveVersionChange{}, err
	}
	// 8. Log the version numbers and the cause; the note is never logged (R30).
	service.logger.Info("version rolled back", "version", targetVersion, "from_version", liveVersion, "cause", request.Cause)
	return change, nil
}

// ---------------------------------------------------------------------------------------------
// Store plumbing shared by every feature above
// ---------------------------------------------------------------------------------------------

// loadVersionStore loads and checks versions/index.json and versions/live.json (R15).
func (service *versionService) loadVersionStore() (*deploymodels.VersionIndex, *deploymodels.LiveVersionPointer, error) {
	index, err := service.versionRepository.FindVersionIndex()
	if err != nil {
		return nil, nil, service.versionStoreReadError(err)
	}
	if err := guardVersionIndex(index); err != nil {
		return nil, nil, err
	}
	livePointer, err := service.versionRepository.FindLivePointer()
	if err != nil {
		return nil, nil, service.versionStoreReadError(err)
	}
	if err := guardLivePointer(livePointer, index); err != nil {
		return nil, nil, err
	}
	return index, livePointer, nil
}

// findVersionMeta loads and checks one meta.json; found is false when the version has none yet.
func (service *versionService) findVersionMeta(version string) (*deploymodels.WorkflowVersionMeta, bool, error) {
	meta, err := service.versionRepository.FindVersionMeta(version)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, service.versionStoreReadError(err)
	}
	metaPath := service.versionRepository.VersionFilePath(version, versionStoredMetaFileName)
	if err := guardVersionMeta(metaPath, version, meta); err != nil {
		return nil, false, err
	}
	return meta, true, nil
}

// loadCompleteVersionMeta loads meta.json of a version that must be finished.
func (service *versionService) loadCompleteVersionMeta(version string) (*deploymodels.WorkflowVersionMeta, error) {
	meta, found, err := service.findVersionMeta(version)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, deployerrors.NewErrVersionIncomplete(version)
	}
	return meta, nil
}

// saveLivePointerChange rewrites versions/live.json whole with the change appended (D03).
func (service *versionService) saveLivePointerChange(livePointer *deploymodels.LiveVersionPointer, change deploymodels.LiveVersionChange) error {
	updatedPointer := deploymodels.LiveVersionPointer{
		SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion,
		LiveVersion:   change.ToVersion,
		UpdatedAt:     change.At,
		Changes:       []deploymodels.LiveVersionChange{},
	}
	if livePointer != nil {
		updatedPointer.Changes = append(updatedPointer.Changes, livePointer.Changes...)
	}
	updatedPointer.Changes = append(updatedPointer.Changes, change)
	if err := service.versionRepository.SaveLivePointer(&updatedPointer); err != nil {
		return service.versionSaveError(change.ToVersion, err)
	}
	return nil
}

// versionStoreReadError turns a failed store read into ErrVersionStoreCorrupt (bad JSON) or a logged
// ErrLoadingVersionStore (storage).
func (service *versionService) versionStoreReadError(err error) error {
	var decodeError *deployrepositories.VersionDecodeError
	if errors.As(err, &decodeError) {
		return deployerrors.NewErrVersionStoreCorrupt(decodeError.Path, "it is not valid JSON: "+decodeError.Err.Error())
	}
	service.logger.Error("reading the version store failed", "error", err)
	return deployerrors.NewErrLoadingVersionStore(err)
}

// versionSaveError logs a failed store write and returns ErrSavingVersion keeping the cause.
func (service *versionService) versionSaveError(version string, err error) error {
	service.logger.Error("writing the version store failed", "version", version, "error", err)
	return deployerrors.NewErrSavingVersion(version, err)
}

// liveVersionOf is the live version, or "" when nothing is live.
func liveVersionOf(livePointer *deploymodels.LiveVersionPointer) string {
	if livePointer == nil {
		return ""
	}
	return livePointer.LiveVersion
}

// indexedVersionNumbersNewestFirst parses every indexed version and sorts them newest first.
func indexedVersionNumbersNewestFirst(index *deploymodels.VersionIndex) ([]deploymodels.WorkflowVersionNumber, error) {
	versionNumbers := []deploymodels.WorkflowVersionNumber{}
	for _, entry := range index.Versions {
		versionNumber, err := ParseWorkflowVersion(entry.Version)
		if err != nil {
			return nil, err
		}
		versionNumbers = append(versionNumbers, versionNumber)
	}
	sort.Slice(versionNumbers, func(left int, right int) bool {
		return CompareWorkflowVersions(versionNumbers[left], versionNumbers[right]) > 0
	})
	return versionNumbers, nil
}
