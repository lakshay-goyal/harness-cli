package monitorrepositories

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"sort"
	"strings"
	"syscall"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Where an update keeps its record (FORGE_DIR-relative, spec S63 §4.2). The workspaces' folders come from the
// UpdateWorkspace the service passes in.
const (
	currentUpdatePath      = "updates/current/update.json"
	updateHistoryDirectory = "updates/history"
	// updateCurrentDirectoryPrefix holds both workspaces; DeleteWorkspace deletes nothing outside it.
	updateCurrentDirectoryPrefix = "updates/current/"
	updateTraceabilityFileName   = "traceability.json"
)

// The copy lists of spec S63 §4.3. Paths are relative to the live Forge folder or the live project folder.
var (
	updateRequiredForgeFiles = []string{"state.json", "intent.yaml", "spec.yaml"}
	updateOptionalForgeFiles = []string{"config.json", "research.md", "acceptance/labels.jsonl",
		"runs/index.jsonl", "runs/current/work/research/claims.jsonl", "runs/current/work/research/reference.json",
		"runs/current/work/research/gaps.json", "runs/current/work/traceability.json", "runs/current/work/data_handling.json",
		updateTraceabilityFileName, "research/claims.jsonl", "research/reference.json", "research/gaps.json"}
	updateForgeDirectories = []string{"profiles", "judge", "regressions",
		"runs/current/work/research/facet_outputs", "runs/current/work/variants/a", "runs/current/work/variants/b", "runs/current/work/variants/c"}
	updateOptionalProjectFiles = []string{"package.json", "tsconfig.json", "forge.lock"}
	updateProjectDirectories   = []string{"src", "src/forge", "src/runtime", "src/runtime/sim", "prompts", "tests/nodes", "tests/edges", "tests/evals", "tests/fixtures", "rubrics"}
	updateInstalledForgeFiles  = []string{"spec.yaml", "state.json", updateTraceabilityFileName,
		"runs/current/work/traceability.json", "runs/current/work/data_handling.json"}
	updatePerNodeProjectPrefixes = []string{"src/nodes/", "evals/", "tests/fixtures/"}
	// updateSweptForgeDirectories are the workspace Forge folders a sweep empties: the folder itself ("") and every
	// folder CopyLive, the build and the verification write files directly into.
	updateSweptForgeDirectories = []string{"", "research", "acceptance", "profiles", "judge", "judge/holistic", "regressions", "reports", "sessions",
		"runs/current/work", "runs/current/work/research", "runs/current/work/research/facet_outputs",
		"runs/current/work/variants/a", "runs/current/work/variants/b", "runs/current/work/variants/c"}
)

// The node fixture folders that sit one level below tests/fixtures/<node>.
const updateFixturesPrefix = "tests/fixtures/"

var updateFixtureSubfolders = []string{"/cases", "/recorded", "/mutants"}

// The per-node Forge folders the judge and the evals write: judge/<id>, judge/<id>/run and evals/<id>.
const (
	updateJudgeDirectoryPrefix = "judge/"
	updateJudgeRunFolderSuffix = "/run"
	updateEvalsDirectoryPrefix = "evals/"
)

// Report files copied into a workspace: reports/verify-*.json only.
const (
	updateReportsDirectory   = "reports"
	updateReportPrefix       = "reports/verify-"
	updateReportJSONSuffix   = ".json"
	updateReportHTMLSuffix   = ".html"
	updateSpecFileName       = "spec.yaml"
	updateLockFileName       = "forge.lock"
	updatePromptsDirectory   = "prompts"
	updateExportsDirectory   = "exports"
	updatePromptsPrefix      = "prompts/"
	updateHistoryFileSuffix  = ".json"
	updateRecordSchemaReason = "schema_version is missing"
)

type updateWorkspaceRepository struct {
	forgeFileStore   types.FileStore
	projectFileStore types.FileStore
}

// NewUpdateWorkspaceRepository creates an UpdateWorkspaceRepository over the live Forge store and the live project store.
// Workspaces live inside the Forge store.
func NewUpdateWorkspaceRepository(forgeFileStore types.FileStore, projectFileStore types.FileStore) types.UpdateWorkspaceRepository {
	return &updateWorkspaceRepository{forgeFileStore: forgeFileStore, projectFileStore: projectFileStore}
}

// FindCurrentUpdate reads the current record, checking its schema version before the whole record.
func (repository *updateWorkspaceRepository) FindCurrentUpdate() (*monitormodels.UpdateRecord, error) {
	data, err := repository.forgeFileStore.ReadFile(currentUpdatePath)
	if err != nil {
		return nil, err
	}
	if err := checkUpdateRecordVersion(data); err != nil {
		return nil, err
	}
	var record monitormodels.UpdateRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, monitorerrors.NewErrUpdateRecordCorrupt(currentUpdatePath, err.Error())
	}
	return &record, nil
}

// checkUpdateRecordVersion reads only schema_version: bad JSON or a missing or zero version is corrupt,
// a version above 1 is unsupported.
func checkUpdateRecordVersion(data []byte) error {
	var versionOnly struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &versionOnly); err != nil {
		return monitorerrors.NewErrUpdateRecordCorrupt(currentUpdatePath, err.Error())
	}
	if versionOnly.SchemaVersion == nil || *versionOnly.SchemaVersion < 1 {
		return monitorerrors.NewErrUpdateRecordCorrupt(currentUpdatePath, updateRecordSchemaReason)
	}
	if *versionOnly.SchemaVersion > monitormodels.CurrentUpdateRecordSchemaVersion {
		return monitorerrors.NewErrUnsupportedUpdateRecordVersion(currentUpdatePath, *versionOnly.SchemaVersion)
	}
	return nil
}

// SaveCurrentUpdate writes updates/current/update.json.
func (repository *updateWorkspaceRepository) SaveCurrentUpdate(record *monitormodels.UpdateRecord) error {
	return repository.writeRecord(currentUpdatePath, record)
}

// ArchiveCurrentUpdate moves the finished record into updates/history/.
func (repository *updateWorkspaceRepository) ArchiveCurrentUpdate(record *monitormodels.UpdateRecord) error {
	historyPath := updateHistoryDirectory + "/" + record.UpdateID + updateHistoryFileSuffix
	if err := repository.writeRecord(historyPath, record); err != nil {
		return err
	}
	return repository.forgeFileStore.DeleteFile(currentUpdatePath)
}

// writeRecord writes one record as 2-space indented JSON with a final newline.
func (repository *updateWorkspaceRepository) writeRecord(recordPath string, record *monitormodels.UpdateRecord) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return repository.forgeFileStore.WriteFile(recordPath, append(data, '\n'))
}

// CopyLive first empties the workspace folders, so a file an earlier update left behind can never reach a new
// candidate, then copies the live files into the workspace. When a copy fails halfway, Files lists what was already
// written, so the caller can delete it and no half workspace is left behind.
func (repository *updateWorkspaceRepository) CopyLive(workspace monitormodels.UpdateWorkspace, nodeIDs []string) (monitormodels.UpdateWorkspace, error) {
	workspace.NodeIDs = addUpdateNodeIDs(workspace.NodeIDs, nodeIDs)
	if err := repository.sweepWorkspace(workspace); err != nil {
		return workspace, err
	}
	written, err := repository.copyLiveFiles(workspace, nodeIDs)
	sort.Strings(written)
	workspace.Files = written
	return workspace, err
}

// copyLiveFiles copies every listed file and returns the workspace paths it wrote, also on error.
func (repository *updateWorkspaceRepository) copyLiveFiles(workspace monitormodels.UpdateWorkspace, nodeIDs []string) ([]string, error) {
	forgeCopy := updateFileCopy{from: repository.forgeFileStore, to: repository.forgeFileStore, toPrefix: workspace.ForgeDirectory, written: []string{}}
	for _, requiredPath := range updateRequiredForgeFiles {
		found, err := forgeCopy.copyFile(requiredPath)
		if err != nil {
			return forgeCopy.written, err
		}
		if !found {
			return forgeCopy.written, monitorerrors.NewErrUpdateSourceMissing(requiredPath)
		}
	}
	runIDs, err := liveRunIDs(repository.forgeFileStore)
	if err != nil {
		return forgeCopy.written, err
	}
	optionalForgeFiles := append(append([]string{}, updateOptionalForgeFiles...), runWorkFilePaths(runIDs)...)
	if err := forgeCopy.copyOptionalFiles(optionalForgeFiles); err != nil {
		return forgeCopy.written, err
	}
	forgeDirectories := append(append([]string{}, updateForgeDirectories...), runWorkDirectories(runIDs)...)
	if err := forgeCopy.copyDirectories(forgeDirectories); err != nil {
		return forgeCopy.written, err
	}
	if err := forgeCopy.copyVerifyReports(); err != nil {
		return forgeCopy.written, err
	}
	projectCopy := updateFileCopy{from: repository.projectFileStore, to: repository.forgeFileStore, toPrefix: workspace.ProjectDirectory, written: forgeCopy.written}
	if err := projectCopy.copyOptionalFiles(updateOptionalProjectFiles); err != nil {
		return projectCopy.written, err
	}
	if err := projectCopy.copyDirectories(updateProjectDirectoriesFor(nodeIDs)); err != nil {
		return projectCopy.written, err
	}
	copyError := projectCopy.copyTree(updateExportsDirectory, workspace.ProjectDirectory)
	return projectCopy.written, copyError
}

// recursiveFileLister is implemented by the local and memory stores; old fakes without it keep today's files.
type recursiveFileLister interface {
	ListAllFiles(relativeDirectory string) ([]string, error)
}

// isEnvironmentFile reports whether an export path belongs to an installed environment or cache that is never
// copied between workspaces and live. Every computer keeps its own environment (ADR 0010).
func isEnvironmentFile(relativePath string) bool {
	for _, part := range strings.Split(relativePath, "/") {
		switch part {
		case ".venv", "node_modules", ".crewai", "__pycache__", ".git", ".forge-proof":
			return true
		}
	}
	return false
}

// updateFileCopy copies files from one store into a folder of another store and remembers what it wrote.
type updateFileCopy struct {
	from     types.FileStore
	to       types.FileStore
	toPrefix string
	written  []string
}

// copyTree copies the export product files of one folder recursively, skipping environments.
func (fileCopy *updateFileCopy) copyTree(directory string, toPrefix string) error {
	lister, canList := fileCopy.from.(recursiveFileLister)
	if !canList {
		return nil
	}
	paths, err := lister.ListAllFiles(directory)
	if err != nil {
		return err
	}
	for _, relativePath := range paths {
		if isEnvironmentFile(relativePath) {
			continue
		}
		sourceData, readError := fileCopy.from.ReadFile(relativePath)
		if readError != nil {
			return readError
		}
		targetPath := path.Join(toPrefix, relativePath)
		if err := fileCopy.to.WriteFile(targetPath, sourceData); err != nil {
			return err
		}
		fileCopy.written = append(fileCopy.written, targetPath)
	}
	return nil
}

// updateProjectDirectoriesFor lists the fixed project folders plus the three folders of every node.
func updateProjectDirectoriesFor(nodeIDs []string) []string {
	directories := append([]string{}, updateProjectDirectories...)
	for _, nodeID := range nodeIDs {
		for _, prefix := range updatePerNodeProjectPrefixes {
			directories = append(directories, prefix+nodeID)
		}
		// Recorded connector answers and filled mutants live one folder deeper, and a listing is not recursive.
		for _, subfolder := range updateFixtureSubfolders {
			directories = append(directories, updateFixturesPrefix+nodeID+subfolder)
		}
	}
	return directories
}

// liveRunIDs returns the run folders in the live Forge store.
func liveRunIDs(fileStore types.FileStore) ([]string, error) {
	runIDs, err := sharedrepositories.ListRunIDs(fileStore)
	if err != nil {
		return nil, err
	}
	return runIDs, nil
}

// runWorkFilePaths lists the per-run work files an update copies for the given runs.
func runWorkFilePaths(runIDs []string) []string {
	paths := []string{}
	for _, runID := range runIDs {
		for _, relativePath := range []string{"research/claims.jsonl", "research/reference.json", "research/gaps.json",
			updateTraceabilityFileName, "data_handling.json"} {
			paths = append(paths, path.Join(sharedrepositories.RunWorkDirectory(runID), relativePath))
		}
	}
	return paths
}

// runWorkDirectories lists the per-run work folders an update copies for the given runs.
func runWorkDirectories(runIDs []string) []string {
	directories := []string{}
	for _, runID := range runIDs {
		for _, relativePath := range []string{"research/facet_outputs", "variants/a", "variants/b", "variants/c"} {
			directories = append(directories, path.Join(sharedrepositories.RunWorkDirectory(runID), relativePath))
		}
	}
	return directories
}

// runIDsInDirectory reads the run folder names directly under one runs directory.
func runIDsInDirectory(fileStore types.FileStore, runsDirectory string) ([]string, error) {
	lister, canList := fileStore.(recursiveFileLister)
	if !canList {
		return []string{}, nil
	}
	files, err := lister.ListAllFiles(runsDirectory)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	runIDs := []string{}
	prefix := runsDirectory + "/"
	for _, filePath := range files {
		rest := strings.TrimPrefix(filePath, prefix)
		runID, _, found := strings.Cut(rest, "/")
		if !found || runID == "" || seen[runID] || !sharedrepositories.IsSafeRunID(runID) {
			continue
		}
		seen[runID] = true
		runIDs = append(runIDs, runID)
	}
	sort.Strings(runIDs)
	return runIDs, nil
}

// copyFile copies one file; a missing source file gives found false and no error.
func (fileCopy *updateFileCopy) copyFile(relativePath string) (bool, error) {
	data, err := fileCopy.from.ReadFile(relativePath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	targetPath := path.Join(fileCopy.toPrefix, relativePath)
	if err := fileCopy.to.WriteFile(targetPath, data); err != nil {
		return false, err
	}
	fileCopy.written = append(fileCopy.written, targetPath)
	return true, nil
}

// copyOptionalFiles copies every file that exists and skips the rest.
func (fileCopy *updateFileCopy) copyOptionalFiles(relativePaths []string) error {
	for _, relativePath := range relativePaths {
		if _, err := fileCopy.copyFile(relativePath); err != nil {
			return err
		}
	}
	return nil
}

// copyDirectories copies every file directly in each folder; a missing folder is skipped.
func (fileCopy *updateFileCopy) copyDirectories(directories []string) error {
	for _, directory := range directories {
		filePaths, err := fileCopy.from.ListFiles(directory)
		if err != nil {
			return err
		}
		if err := fileCopy.copyOptionalFiles(filePaths); err != nil {
			return err
		}
	}
	return nil
}

// copyVerifyReports copies reports/verify-*.json only.
func (fileCopy *updateFileCopy) copyVerifyReports() error {
	reportPaths, err := fileCopy.from.ListFiles(updateReportsDirectory)
	if err != nil {
		return err
	}
	for _, reportPath := range reportPaths {
		if !strings.HasPrefix(reportPath, updateReportPrefix) || !strings.HasSuffix(reportPath, updateReportJSONSuffix) {
			continue
		}
		if _, err := fileCopy.copyFile(reportPath); err != nil {
			return err
		}
	}
	return nil
}

// FindState reads the state.json of a workspace, or of the live Forge folder when forgeDirectory is "".
func (repository *updateWorkspaceRepository) FindState(forgeDirectory string) (*sharedmodels.ProjectState, error) {
	data, err := repository.forgeFileStore.ReadFile(path.Join(forgeDirectory, sharedrepositories.ProjectStateFileName))
	if err != nil {
		return nil, err
	}
	return sharedrepositories.DecodeProjectState(data)
}

// SaveState writes the state.json of a workspace.
func (repository *updateWorkspaceRepository) SaveState(forgeDirectory string, state *sharedmodels.ProjectState) error {
	data, err := sharedrepositories.EncodeProjectState(state)
	if err != nil {
		return err
	}
	return repository.forgeFileStore.WriteFile(path.Join(forgeDirectory, sharedrepositories.ProjectStateFileName), data)
}

// InstallIntoLive copies spec.yaml, state.json and traceability.json, the report and its HTML page, then mirrors
// every listed project file and folder. research/, intent.yaml, profiles/, judge/ and regressions/ are never written.
func (repository *updateWorkspaceRepository) InstallIntoLive(source monitormodels.UpdateWorkspace, sourceNodeIDs []string, otherNodeIDs []string, reportPath string) error {
	forgeMirror := updateMirror{from: repository.forgeFileStore, fromPrefix: source.ForgeDirectory, to: repository.forgeFileStore}
	installedForgeFiles := append([]string{}, updateInstalledForgeFiles...)
	sourceRunIDs, err := runIDsInDirectory(repository.forgeFileStore, path.Join(source.ForgeDirectory, sharedrepositories.RunsDirectory))
	if err != nil {
		return err
	}
	for _, runID := range sourceRunIDs {
		for _, relativePath := range []string{updateTraceabilityFileName, "data_handling.json"} {
			installedForgeFiles = append(installedForgeFiles, path.Join(sharedrepositories.RunWorkDirectory(runID), relativePath))
		}
	}
	if err := forgeMirror.mirrorFiles(installedForgeFiles); err != nil {
		return err
	}
	if err := forgeMirror.copyReport(reportPath); err != nil {
		return err
	}
	projectMirror := updateMirror{from: repository.forgeFileStore, fromPrefix: source.ProjectDirectory, to: repository.projectFileStore}
	if err := projectMirror.mirrorFiles(updateOptionalProjectFiles); err != nil {
		return err
	}
	allNodeIDs := append(append([]string{}, sourceNodeIDs...), otherNodeIDs...)
	for _, directory := range updateProjectDirectoriesFor(allNodeIDs) {
		if err := projectMirror.mirrorDirectory(directory); err != nil {
			return err
		}
	}
	return projectMirror.mirrorTree(updateExportsDirectory)
}

// updateMirror makes files of a live store equal to the files of a workspace folder.
type updateMirror struct {
	from       types.FileStore
	fromPrefix string
	to         types.FileStore
}

// mirrorFiles copies each file; a file the source lacks is deleted in live.
func (mirror updateMirror) mirrorFiles(relativePaths []string) error {
	for _, relativePath := range relativePaths {
		if err := mirror.mirrorFile(relativePath); err != nil {
			return err
		}
	}
	return nil
}

// mirrorFile copies one file, or deletes it in live when the source lacks it.
func (mirror updateMirror) mirrorFile(relativePath string) error {
	data, err := mirror.from.ReadFile(path.Join(mirror.fromPrefix, relativePath))
	if errors.Is(err, fs.ErrNotExist) {
		return mirror.to.DeleteFile(relativePath)
	}
	if err != nil {
		return err
	}
	return mirror.to.WriteFile(relativePath, data)
}

// mirrorTree mirrors one product folder recursively, skipping environments: new product code reaches live and old
// files the candidate no longer has are deleted, while the live environment stays untouched (D88).
func (mirror updateMirror) mirrorTree(directory string) error {
	sourceLister, sourceCanList := mirror.from.(recursiveFileLister)
	liveLister, liveCanList := mirror.to.(recursiveFileLister)
	if !sourceCanList || !liveCanList {
		return nil
	}
	sourcePaths, err := sourceLister.ListAllFiles(path.Join(mirror.fromPrefix, directory))
	if err != nil {
		return err
	}
	sourceByLivePath, err := mirror.copySourceFiles(sourcePaths)
	if err != nil {
		return err
	}
	livePaths, err := liveLister.ListAllFiles(directory)
	if err != nil {
		return err
	}
	return mirror.deleteMissingLiveFiles(livePaths, sourceByLivePath)
}

// copySourceFiles writes each source product file that is not an environment and returns which paths it wrote.
func (mirror updateMirror) copySourceFiles(sourcePaths []string) (map[string]bool, error) {
	sourceByLivePath := map[string]bool{}
	sourcePrefix := mirror.fromPrefix + "/"
	for _, sourcePath := range sourcePaths {
		relativePath := strings.TrimPrefix(sourcePath, sourcePrefix)
		if isEnvironmentFile(relativePath) {
			continue
		}
		sourceByLivePath[relativePath] = true
		data, err := mirror.from.ReadFile(sourcePath)
		if err != nil {
			return nil, err
		}
		if err := mirror.to.WriteFile(relativePath, data); err != nil {
			return nil, err
		}
	}
	return sourceByLivePath, nil
}

// deleteMissingLiveFiles deletes every live file the candidate no longer has, skipping live environments.
func (mirror updateMirror) deleteMissingLiveFiles(livePaths []string, sourceByLivePath map[string]bool) error {
	for _, livePath := range livePaths {
		if sourceByLivePath[livePath] || isEnvironmentFile(livePath) {
			continue
		}
		if err := mirror.to.DeleteFile(livePath); err != nil {
			return err
		}
	}
	return nil
}

// copyReport copies the verify report and, when present, the .html page beside it. "" copies nothing.
func (mirror updateMirror) copyReport(reportPath string) error {
	if reportPath == "" {
		return nil
	}
	data, err := mirror.from.ReadFile(path.Join(mirror.fromPrefix, reportPath))
	if err != nil {
		return err
	}
	if err := mirror.to.WriteFile(reportPath, data); err != nil {
		return err
	}
	htmlPath := strings.TrimSuffix(reportPath, updateReportJSONSuffix) + updateReportHTMLSuffix
	htmlData, err := mirror.from.ReadFile(path.Join(mirror.fromPrefix, htmlPath))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return mirror.to.WriteFile(htmlPath, htmlData)
}

// mirrorDirectory writes every source file of one folder, then deletes every live file of it the source lacks.
func (mirror updateMirror) mirrorDirectory(directory string) error {
	sourcePaths, err := mirror.from.ListFiles(path.Join(mirror.fromPrefix, directory))
	if err != nil {
		return err
	}
	sourceNames := map[string]bool{}
	for _, sourcePath := range sourcePaths {
		relativePath := strings.TrimPrefix(sourcePath, mirror.fromPrefix+"/")
		sourceNames[relativePath] = true
		if err := mirror.mirrorFile(relativePath); err != nil {
			return err
		}
	}
	livePaths, err := mirror.to.ListFiles(directory)
	if err != nil {
		return err
	}
	for _, livePath := range livePaths {
		if sourceNames[livePath] {
			continue
		}
		if err := mirror.to.DeleteFile(livePath); err != nil {
			return err
		}
	}
	return nil
}

// DeleteWorkspace deletes every file in Files, then sweeps the workspace folders, so the files the build and the
// verification generated go too. A path outside updates/current/ (a damaged or edited record) is refused before
// anything is deleted, so a record can never delete live files.
func (repository *updateWorkspaceRepository) DeleteWorkspace(workspace monitormodels.UpdateWorkspace) error {
	if err := checkInsideUpdateWorkspaces(workspace.Files); err != nil {
		return err
	}
	if err := checkInsideUpdateWorkspaces(workspaceSweepDirectories(workspace)); err != nil {
		return err
	}
	for _, filePath := range workspace.Files {
		if err := repository.forgeFileStore.DeleteFile(filePath); err != nil {
			return err
		}
	}
	if err := repository.sweepWorkspace(workspace); err != nil {
		return err
	}
	return repository.deleteExports(workspace)
}

// deleteExports removes the exports/ folder of a workspace. The build of a Python product puts a whole environment in
// it, with files no list names. A store that cannot remove folders keeps them.
func (repository *updateWorkspaceRepository) deleteExports(workspace monitormodels.UpdateWorkspace) error {
	exportsDirectory := path.Join(workspace.ProjectDirectory, updateExportsDirectory)
	if err := checkInsideUpdateWorkspaces([]string{exportsDirectory}); err != nil {
		return err
	}
	folderStore, canDeleteFolders := repository.forgeFileStore.(types.FolderDeletingStore)
	if !canDeleteFolders {
		return nil
	}
	err := folderStore.DeleteFolder(exportsDirectory)
	if errors.Is(err, syscall.ENOTEMPTY) {
		return nil // a killed installer still writes there; the files are left behind and are harmless
	}
	return err
}

// checkInsideUpdateWorkspaces refuses any path that is not written in clean form under updates/current/.
func checkInsideUpdateWorkspaces(workspacePaths []string) error {
	for _, workspacePath := range workspacePaths {
		if path.Clean(workspacePath) != workspacePath || !strings.HasPrefix(workspacePath, updateCurrentDirectoryPrefix) {
			return monitorerrors.NewErrUpdateRecordCorrupt(currentUpdatePath, "workspace path "+workspacePath+" is outside updates/current/")
		}
	}
	return nil
}

// sweepWorkspace deletes every file directly in each workspace folder an update writes. The folders are checked
// first, so nothing is deleted when one of them lies outside updates/current/.
func (repository *updateWorkspaceRepository) sweepWorkspace(workspace monitormodels.UpdateWorkspace) error {
	sweepDirectories := workspaceSweepDirectories(workspace)
	if err := checkInsideUpdateWorkspaces(sweepDirectories); err != nil {
		return err
	}
	for _, directory := range sweepDirectories {
		filePaths, err := repository.forgeFileStore.ListFiles(directory)
		if err != nil {
			return err
		}
		for _, filePath := range filePaths {
			if err := repository.forgeFileStore.DeleteFile(filePath); err != nil {
				return err
			}
		}
	}
	return repository.sweepWorkspaceRuns(workspace)
}

// sweepWorkspaceRuns deletes every file in the workspace's runs/ folder, including real run-id work folders.
func (repository *updateWorkspaceRepository) sweepWorkspaceRuns(workspace monitormodels.UpdateWorkspace) error {
	lister, canList := repository.forgeFileStore.(recursiveFileLister)
	if !canList {
		return nil
	}
	files, err := lister.ListAllFiles(path.Join(workspace.ForgeDirectory, sharedrepositories.RunsDirectory))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := checkInsideUpdateWorkspaces(files); err != nil {
		return err
	}
	for _, filePath := range files {
		if err := repository.forgeFileStore.DeleteFile(filePath); err != nil {
			return err
		}
	}
	return nil
}

// workspaceSweepDirectories lists, FORGE_DIR-relative, the workspace's Forge and project folders an update writes:
// the fixed folders plus the per-node folders of the workspace's nodes.
func workspaceSweepDirectories(workspace monitormodels.UpdateWorkspace) []string {
	directories := []string{}
	forgeDirectories := append([]string{}, updateSweptForgeDirectories...)
	for _, nodeID := range workspace.NodeIDs {
		judgeDirectory := updateJudgeDirectoryPrefix + nodeID
		forgeDirectories = append(forgeDirectories, judgeDirectory, judgeDirectory+updateJudgeRunFolderSuffix, updateEvalsDirectoryPrefix+nodeID)
	}
	for _, directory := range forgeDirectories {
		directories = append(directories, path.Join(workspace.ForgeDirectory, directory))
	}
	projectDirectories := append([]string{""}, updateProjectDirectoriesFor(workspace.NodeIDs)...)
	for _, directory := range projectDirectories {
		directories = append(directories, path.Join(workspace.ProjectDirectory, directory))
	}
	return directories
}

// addUpdateNodeIDs adds each node id once, keeping the order.
func addUpdateNodeIDs(nodeIDs []string, addedNodeIDs []string) []string {
	merged := append([]string{}, nodeIDs...)
	for _, nodeID := range addedNodeIDs {
		found := false
		for _, existing := range merged {
			if existing == nodeID {
				found = true
				break
			}
		}
		if !found {
			merged = append(merged, nodeID)
		}
	}
	return merged
}

// RestoreVersionFiles checks every path first, so nothing is written when one path is unsafe.
func (repository *updateWorkspaceRepository) RestoreVersionFiles(workspace monitormodels.UpdateWorkspace, files []deploymodels.VersionSourceFile) (monitormodels.UpdateWorkspace, error) {
	for _, file := range files {
		if !isRestorableVersionPath(file.Path) {
			return workspace, monitorerrors.NewErrUpdateVersionFileUnsafe(file.Path)
		}
	}
	keptPaths := map[string]bool{}
	for _, file := range files {
		targetPath := restoredFilePath(workspace, file.Path)
		if err := repository.forgeFileStore.WriteFile(targetPath, file.Data); err != nil {
			return workspace, err
		}
		keptPaths[targetPath] = true
		workspace.Files = addUpdateWorkspaceFile(workspace.Files, targetPath)
	}
	if err := repository.deleteStaleVersionFiles(workspace, keptPaths); err != nil {
		return workspace, err
	}
	return workspace, nil
}

// isRestorableVersionPath allows exactly spec.yaml, forge.lock and prompts/<name>, written in clean form.
func isRestorableVersionPath(filePath string) bool {
	if filePath == updateSpecFileName || filePath == updateLockFileName {
		return true
	}
	if path.Clean(filePath) != filePath || !strings.HasPrefix(filePath, updatePromptsPrefix) {
		return false
	}
	promptName := strings.TrimPrefix(filePath, updatePromptsPrefix)
	return promptName != "" && promptName != ".." && !strings.Contains(promptName, "/")
}

// restoredFilePath puts spec.yaml into the workspace Forge folder and everything else into its project folder.
func restoredFilePath(workspace monitormodels.UpdateWorkspace, filePath string) string {
	if filePath == updateSpecFileName {
		return path.Join(workspace.ForgeDirectory, filePath)
	}
	return path.Join(workspace.ProjectDirectory, filePath)
}

// deleteStaleVersionFiles deletes the workspace prompts and forge.lock that the stored version does not have.
func (repository *updateWorkspaceRepository) deleteStaleVersionFiles(workspace monitormodels.UpdateWorkspace, keptPaths map[string]bool) error {
	candidatePaths, err := repository.forgeFileStore.ListFiles(path.Join(workspace.ProjectDirectory, updatePromptsDirectory))
	if err != nil {
		return err
	}
	candidatePaths = append(candidatePaths, path.Join(workspace.ProjectDirectory, updateLockFileName))
	for _, candidatePath := range candidatePaths {
		if keptPaths[candidatePath] {
			continue
		}
		if err := repository.forgeFileStore.DeleteFile(candidatePath); err != nil {
			return err
		}
	}
	return nil
}

// addUpdateWorkspaceFile adds a path to a sorted list once.
func addUpdateWorkspaceFile(files []string, filePath string) []string {
	for _, existing := range files {
		if existing == filePath {
			return files
		}
	}
	files = append(files, filePath)
	sort.Strings(files)
	return files
}
