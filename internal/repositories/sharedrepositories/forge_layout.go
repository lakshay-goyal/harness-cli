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
	RunsDirectory        = "runs"
	RunWorkDirectoryName = "work"
	RunSummaryFileName   = "summary.json"
	RunEventsFileName    = "events.jsonl"
	RunProofFileName     = "proof.json"
	CacheDirectory       = "cache"
	ResearchFileName     = "research.md"
	// DefaultRunID is the folder used when a repository is built without a run id, as in old tests and tools.
	DefaultRunID = "current"
)

// recursiveFileLister is implemented by the local and memory stores, so a repository can find run folders.
type recursiveFileLister interface {
	ListAllFiles(relativeDirectory string) ([]string, error)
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
	content := string(existing)
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return fileStore.WriteFile(indexPath, []byte(content+runID+"\n"))
}

// ListRunIDs returns the run ids present under runs/, newest names first. A missing folder gives none.
func ListRunIDs(fileStore types.FileStore) ([]string, error) {
	seen := map[string]bool{}
	runIDs := []string{}
	add := func(runID string) {
		if runID == "" || runID == "." || runID == ".." || strings.ContainsAny(runID, `/\`) || seen[runID] {
			return
		}
		seen[runID] = true
		runIDs = append(runIDs, runID)
	}
	indexPath := path.Join(RunsDirectory, runIndexFileName)
	indexExists, indexExistsErr := fileStore.FileExists(indexPath)
	if indexExistsErr != nil {
		return nil, indexExistsErr
	}
	if indexExists {
		indexData, err := fileStore.ReadFile(indexPath)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, line := range strings.Split(string(indexData), "\n") {
			add(strings.TrimSpace(line))
		}
	}
	lister, canList := fileStore.(recursiveFileLister)
	if canList {
		files, listErr := lister.ListAllFiles(RunsDirectory)
		if listErr != nil && !errors.Is(listErr, fs.ErrNotExist) {
			return nil, listErr
		}
		for _, filePath := range files {
			rest := strings.TrimPrefix(filePath, RunsDirectory+"/")
			runID, _, found := strings.Cut(rest, "/")
			if found && runID != "" {
				add(runID)
			}
		}
	}
	sort.Strings(runIDs)
	return runIDs, nil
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
	data, readPath, err := ReadFileNewThenOld(fileStore, preferredPath, oldPath)
	if err == nil {
		return data, readPath, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, readPath, err
	}
	runIDs, listErr := ListRunIDs(fileStore)
	if listErr != nil {
		return nil, preferredPath, err
	}
	for index := len(runIDs) - 1; index >= 0; index-- {
		runID := runIDs[index]
		if runID == NormalizeRunID(preferredRunID) {
			continue
		}
		candidatePath := RunWorkPath(runID, relativePath)
		candidateData, candidateErr := fileStore.ReadFile(candidatePath)
		if candidateErr == nil {
			return candidateData, candidatePath, nil
		}
		if !errors.Is(candidateErr, fs.ErrNotExist) {
			return nil, candidatePath, candidateErr
		}
	}
	return nil, oldPath, err
}

// RunWorkFileExists reports whether ReadRunWorkFile would find the file, checking existence without reading.
func RunWorkFileExists(fileStore types.FileStore, preferredRunID string, relativePath string, oldPath string) (bool, error) {
	preferredPath := RunWorkPath(preferredRunID, relativePath)
	exists, err := fileStore.FileExists(preferredPath)
	if err != nil || exists {
		return exists, err
	}
	if oldPath != "" {
		exists, err = fileStore.FileExists(oldPath)
		if err != nil || exists {
			return exists, err
		}
	}
	runIDs, listErr := ListRunIDs(fileStore)
	if listErr != nil {
		return false, listErr
	}
	for _, runID := range runIDs {
		if runID == NormalizeRunID(preferredRunID) {
			continue
		}
		exists, err = fileStore.FileExists(RunWorkPath(runID, relativePath))
		if err != nil || exists {
			return exists, err
		}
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
