package sharedrepositories

import (
	"errors"
	"io/fs"
	"path"
	"sort"
	"strings"

	"harness_cli/internal/types"
)

// The new .forge layout (S08 section 3). Files that used to sit at the top of .forge or in old folders
// live in runs/<run-id>/ or cache/ now. Each repository reads the new path first, then the old one, and
// writes only the new path.
const (
	RunsDirectory           = "runs"
	RunWorkDirectoryName    = "work"
	RunOutputsDirectoryName = "outputs"
	RunSummaryFileName      = "summary.json"
	RunEventsFileName       = "events.jsonl"
	RunProofFileName        = "proof.json"
	CacheDirectory          = "cache"
	ResearchFileName        = "research.md"
	// DefaultRunID is the folder used when a repository is built without a run id, as in old tests and tools.
	DefaultRunID = "current"
)

// recursiveFileLister is implemented by the local and memory stores, so a repository can find run folders.
type recursiveFileLister interface {
	ListAllFiles(relativeDirectory string) ([]string, error)
}

// directoryLister is implemented by the local and memory stores without walking the files inside each folder.
type directoryLister interface {
	ListDirectories(relativeDirectory string) ([]string, error)
}

// NormalizeRunID trims a run id and turns an empty one into DefaultRunID.
func NormalizeRunID(runID string) string {
	trimmed := strings.TrimSpace(runID)
	if trimmed == "" {
		return DefaultRunID
	}
	return trimmed
}

// IsSafeRunID reports whether runID names one folder directly inside runs/.
func IsSafeRunID(runID string) bool {
	if runID == "" || runID == "." || runID == ".." {
		return false
	}
	return !strings.ContainsAny(runID, `/\`)
}

// RunDirectory returns runs/<run-id>.
func RunDirectory(runID string) string {
	return path.Join(RunsDirectory, NormalizeRunID(runID))
}

// RunFilePath returns runs/<run-id>/<fileName>.
func RunFilePath(runID string, fileName string) string {
	return path.Join(RunDirectory(runID), fileName)
}

// RunWorkDirectory returns runs/<run-id>/work.
func RunWorkDirectory(runID string) string {
	return path.Join(RunDirectory(runID), RunWorkDirectoryName)
}

// RunWorkPath returns runs/<run-id>/work/<relativePath>.
func RunWorkPath(runID string, relativePath string) string {
	return path.Join(RunWorkDirectory(runID), relativePath)
}

// RunOutputsDirectory returns runs/<run-id>/outputs, the saved step outputs of one run.
func RunOutputsDirectory(runID string) string {
	return path.Join(RunDirectory(runID), RunOutputsDirectoryName)
}

// CachePath returns cache/<relativePath>.
func CachePath(relativePath string) string {
	return path.Join(CacheDirectory, relativePath)
}

// runIndexFileName lists every run id written, so a store wrapper without recursive listing still finds runs.
const runIndexFileName = "index.jsonl"

// RegisterRunID records the run id in runs/index.jsonl once.
func RegisterRunID(fileStore types.FileStore, runID string) error {
	if !IsSafeRunID(runID) {
		return nil
	}
	indexPath := path.Join(RunsDirectory, runIndexFileName)
	existing, err := fileStore.ReadFile(indexPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == runID {
			return nil
		}
	}
	line := runID + "\n"
	content := string(existing)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
		line = "\n" + line
	}
	if err := fileStore.WriteFile(indexPath, []byte(content+runID+"\n")); err != nil {
		return fileStore.AppendFile(indexPath, []byte(line))
	}
	return nil
}

// ListRunIDs returns the run ids under runs/: recorded in runs/index.jsonl order first, then any unindexed run
// folders found directly in runs/ (sorted). It never walks the files inside a run folder.
func ListRunIDs(fileStore types.FileStore) ([]string, error) {
	indexedRunIDs, _, err := readRunIndex(fileStore)
	if err != nil {
		return nil, err
	}
	folderRunIDs, err := listRunFolders(fileStore, RunsDirectory)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	runIDs := make([]string, 0, len(indexedRunIDs)+len(folderRunIDs))
	for _, runID := range indexedRunIDs {
		seen[runID] = true
		runIDs = append(runIDs, runID)
	}
	for _, runID := range folderRunIDs {
		if seen[runID] {
			continue
		}
		seen[runID] = true
		runIDs = append(runIDs, runID)
	}
	return runIDs, nil
}

// listRunFolders returns the run folder names directly inside runs/, sorted, without walking their files.
func listRunFolders(fileStore types.FileStore, runsDirectory string) ([]string, error) {
	if lister, canList := fileStore.(directoryLister); canList {
		directories, err := lister.ListDirectories(runsDirectory)
		if errors.Is(err, fs.ErrNotExist) {
			return []string{}, nil
		}
		if err != nil {
			return nil, err
		}
		prefix := runsDirectory + "/"
		runIDs := []string{}
		for _, directory := range directories {
			runID := strings.TrimPrefix(directory, prefix)
			if runID == directory || !IsSafeRunID(runID) {
				continue
			}
			runIDs = append(runIDs, runID)
		}
		sort.Strings(runIDs)
		return runIDs, nil
	}
	files, listErr := listRunFiles(fileStore, runsDirectory)
	if listErr != nil {
		return nil, listErr
	}
	return runIDsFromFiles(files), nil
}

// readRunIndex reads runs/index.jsonl in recorded order once per id.
func readRunIndex(fileStore types.FileStore) ([]string, bool, error) {
	indexPath := path.Join(RunsDirectory, runIndexFileName)
	indexExists, indexExistsErr := fileStore.FileExists(indexPath)
	if indexExistsErr != nil {
		return nil, false, indexExistsErr
	}
	if !indexExists {
		return []string{}, false, nil
	}
	indexData, err := fileStore.ReadFile(indexPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, true, err
	}
	seen := map[string]bool{}
	runIDs := []string{}
	for _, line := range strings.Split(string(indexData), "\n") {
		runID := strings.TrimSpace(line)
		if !IsSafeRunID(runID) || seen[runID] {
			continue
		}
		seen[runID] = true
		runIDs = append(runIDs, runID)
	}
	return runIDs, true, nil
}

// listRunFiles lists every file under a directory when the store supports recursive listing.
func listRunFiles(fileStore types.FileStore, directory string) ([]string, error) {
	lister, canList := fileStore.(recursiveFileLister)
	if !canList {
		return []string{}, nil
	}
	files, err := lister.ListAllFiles(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	return files, err
}

// runIDsFromFiles extracts the run id folders from files below runs/, sorted by id.
func runIDsFromFiles(files []string) []string {
	seen := map[string]bool{}
	runIDs := []string{}
	for _, filePath := range files {
		rest := strings.TrimPrefix(filePath, RunsDirectory+"/")
		runID, _, found := strings.Cut(rest, "/")
		if !found || runID == "" || strings.ContainsAny(runID, `/\`) || seen[runID] {
			continue
		}
		seen[runID] = true
		runIDs = append(runIDs, runID)
	}
	sort.Strings(runIDs)
	return runIDs
}

// ListProjectRunIDs returns the project runs (ones with a summary, proof or work) in recorded order, excluding
// event-only child folders and the default current folder.
func ListProjectRunIDs(fileStore types.FileStore) ([]string, error) {
	candidates, err := ListRunIDs(fileStore)
	if err != nil {
		return nil, err
	}
	additionalRunIDs, listErr := listRunFolders(fileStore, RunsDirectory)
	if listErr != nil {
		return nil, listErr
	}
	seen := map[string]bool{}
	for _, runID := range candidates {
		seen[runID] = true
	}
	for _, runID := range additionalRunIDs {
		if !seen[runID] {
			seen[runID] = true
			candidates = append(candidates, runID)
		}
	}
	projectRunIDs := []string{}
	for _, runID := range candidates {
		if runID == DefaultRunID {
			continue
		}
		isProject, projectErr := isProjectRun(fileStore, runID)
		if projectErr != nil {
			return nil, projectErr
		}
		if isProject {
			projectRunIDs = append(projectRunIDs, runID)
		}
	}
	return projectRunIDs, nil
}

// isProjectRun reports whether a run folder holds anything beyond child events.jsonl.
func isProjectRun(fileStore types.FileStore, runID string) (bool, error) {
	for _, fileName := range []string{RunSummaryFileName, RunProofFileName} {
		exists, err := fileStore.FileExists(RunFilePath(runID, fileName))
		if err != nil || exists {
			return exists, err
		}
	}
	workFiles, err := listRunFiles(fileStore, RunWorkDirectory(runID))
	if err != nil {
		return false, err
	}
	return len(workFiles) > 0, nil
}

// ReadFileNewThenOld reads newPath and falls back to oldPath only when newPath does not exist.
func ReadFileNewThenOld(fileStore types.FileStore, newPath string, oldPath string) ([]byte, string, error) {
	data, err := fileStore.ReadFile(newPath)
	if err == nil {
		return data, newPath, nil
	}
	if !errors.Is(err, fs.ErrNotExist) || oldPath == "" || oldPath == newPath {
		return nil, newPath, err
	}
	oldData, oldErr := fileStore.ReadFile(oldPath)
	if oldErr != nil {
		return nil, oldPath, oldErr
	}
	return oldData, oldPath, nil
}

// FileExistsNewOrOld reports whether either path exists; the new path is checked first.
func FileExistsNewOrOld(fileStore types.FileStore, newPath string, oldPath string) (bool, error) {
	exists, err := fileStore.FileExists(newPath)
	if err != nil || exists {
		return exists, err
	}
	if oldPath == "" || oldPath == newPath {
		return false, nil
	}
	return fileStore.FileExists(oldPath)
}

// ReadRunWorkFile reads relativePath from the preferred run's work folder, then from the newest earlier run
// work folder, then from the old top-level path. It returns the path it read and the bytes.
func ReadRunWorkFile(fileStore types.FileStore, preferredRunID string, relativePath string, oldPath string) ([]byte, string, error) {
	preferredPath := RunWorkPath(preferredRunID, relativePath)
	data, err := fileStore.ReadFile(preferredPath)
	if err == nil {
		return data, preferredPath, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, preferredPath, err
	}
	data, candidatePath, found, earlierErr := readEarlierRunWorkFile(fileStore, preferredRunID, relativePath)
	if earlierErr != nil {
		return nil, candidatePath, earlierErr
	}
	if found {
		return data, candidatePath, nil
	}
	if oldPath != "" && oldPath != preferredPath {
		oldData, oldErr := fileStore.ReadFile(oldPath)
		if oldErr == nil {
			return oldData, oldPath, nil
		}
		return nil, oldPath, oldErr
	}
	return nil, preferredPath, err
}

// readEarlierRunWorkFile reads relativePath from the newest earlier run work folder that has it.
func readEarlierRunWorkFile(fileStore types.FileStore, preferredRunID string, relativePath string) ([]byte, string, bool, error) {
	runIDs, err := ListRunIDs(fileStore)
	if err != nil {
		return nil, "", false, err
	}
	preferred := NormalizeRunID(preferredRunID)
	for index := len(runIDs) - 1; index >= 0; index-- {
		runID := runIDs[index]
		if runID == preferred {
			continue
		}
		candidatePath := RunWorkPath(runID, relativePath)
		candidateData, candidateErr := fileStore.ReadFile(candidatePath)
		if candidateErr == nil {
			return candidateData, candidatePath, true, nil
		}
		if !errors.Is(candidateErr, fs.ErrNotExist) {
			return nil, candidatePath, false, candidateErr
		}
	}
	return nil, "", false, nil
}

// RunWorkFileExists reports whether ReadRunWorkFile would find the file, checking existence without reading.
func RunWorkFileExists(fileStore types.FileStore, preferredRunID string, relativePath string, oldPath string) (bool, error) {
	preferredPath := RunWorkPath(preferredRunID, relativePath)
	exists, err := fileStore.FileExists(preferredPath)
	if err != nil || exists {
		return exists, err
	}
	runIDs, listErr := ListRunIDs(fileStore)
	if listErr != nil {
		return false, listErr
	}
	preferred := NormalizeRunID(preferredRunID)
	for index := len(runIDs) - 1; index >= 0; index-- {
		runID := runIDs[index]
		if runID == preferred {
			continue
		}
		exists, err = fileStore.FileExists(RunWorkPath(runID, relativePath))
		if err != nil || exists {
			return exists, err
		}
	}
	if oldPath != "" && oldPath != preferredPath {
		return fileStore.FileExists(oldPath)
	}
	return false, nil
}

// ListFilesNewOrOld lists the files of newDir; when it is empty and oldDir exists, lists oldDir too.
func ListFilesNewOrOld(fileStore types.FileStore, newDir string, oldDir string) ([]string, error) {
	newFiles, err := fileStore.ListFiles(newDir)
	if err != nil {
		return nil, err
	}
	if len(newFiles) > 0 || oldDir == "" || oldDir == newDir {
		return newFiles, nil
	}
	return fileStore.ListFiles(oldDir)
}
