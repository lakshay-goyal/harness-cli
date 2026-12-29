package sharedrepositories

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// RunSummaryRepository saves and loads runs/<run-id>/summary.json.
type runSummaryRepository struct {
	fileStore types.FileStore
}

// NewRunSummaryRepository creates a repository for one-page run summaries.
func NewRunSummaryRepository(fileStore types.FileStore) types.RunSummaryRepository {
	return &runSummaryRepository{fileStore: fileStore}
}

// RunSummaryPath returns runs/<run-id>/summary.json.
func RunSummaryPath(runID string) string {
	return RunFilePath(runID, RunSummaryFileName)
}

// SaveRunSummary writes the summary as two-space-indented JSON with a final newline.
func (repository *runSummaryRepository) SaveRunSummary(summary *sharedmodels.RunSummary) error {
	if summary == nil {
		return fs.ErrInvalid
	}
	if !IsSafeRunID(summary.RunID) {
		return &fs.PathError{Op: "save run summary", Path: summary.RunID, Err: fs.ErrInvalid}
	}
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	if err := AddForgeGitignoreLine(repository.fileStore, "runs/"); err != nil {
		return err
	}
	if err := RegisterRunID(repository.fileStore, summary.RunID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(RunSummaryPath(summary.RunID), append(data, '\n'))
}

// FindRunSummary reads runs/<run-id>/summary.json.
func (repository *runSummaryRepository) FindRunSummary(runID string) (*sharedmodels.RunSummary, error) {
	if !IsSafeRunID(runID) {
		return nil, &fs.PathError{Op: "find run summary", Path: runID, Err: fs.ErrInvalid}
	}
	data, err := repository.fileStore.ReadFile(RunSummaryPath(runID))
	if err != nil {
		return nil, err
	}
	var summary sharedmodels.RunSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		return nil, err
	}
	return &summary, nil
}

// RunSummaryExists reports whether a run has a summary.json.
func (repository *runSummaryRepository) RunSummaryExists(runID string) (bool, error) {
	if !IsSafeRunID(runID) {
		return false, &fs.PathError{Op: "find run summary", Path: runID, Err: fs.ErrInvalid}
	}
	return repository.fileStore.FileExists(RunSummaryPath(runID))
}

// RunProofPath returns runs/<run-id>/proof.json.
func RunProofPath(runID string) string {
	return RunFilePath(runID, RunProofFileName)
}

// NewestRunByWorkFile returns, for every work file of every run, the id of the newest run that has it. The key is the
// path inside work/. The runs are in the order of ListRunIDs, the order in which the readers look for an older copy.
func NewestRunByWorkFile(fileStore types.FileStore) (map[string]string, error) {
	runIDs, err := ListRunIDs(fileStore)
	if err != nil {
		return nil, err
	}
	newestRuns := map[string]string{}
	for _, runID := range runIDs { // oldest first, so a newer run replaces an older one
		workFiles, err := ListRunWorkFiles(fileStore, runID)
		if err != nil {
			return nil, err
		}
		for _, workFile := range workFiles {
			newestRuns[PathInsideRunWork(runID, workFile)] = runID
		}
	}
	return newestRuns, nil
}

// PathInsideRunWork turns runs/<run-id>/work/<relativePath> into <relativePath>.
func PathInsideRunWork(runID string, workFile string) string {
	return strings.TrimPrefix(workFile, RunWorkDirectory(runID)+"/")
}

// ListRunWorkFiles returns every file under runs/<run-id>/work, for reporting what was removed.
func ListRunWorkFiles(fileStore types.FileStore, runID string) ([]string, error) {
	return listRunFolderFiles(fileStore, runID, RunWorkDirectory(runID))
}

// DeleteRunOutputs removes runs/<run-id>/outputs completely. A missing folder is not an error.
func DeleteRunOutputs(fileStore types.FileStore, runID string) error {
	return deleteRunFolder(fileStore, runID, RunOutputsDirectory(runID))
}

// ListRunOutputFiles returns every file under runs/<run-id>/outputs, for reporting what was removed.
func ListRunOutputFiles(fileStore types.FileStore, runID string) ([]string, error) {
	return listRunFolderFiles(fileStore, runID, RunOutputsDirectory(runID))
}

func deleteRunFolder(fileStore types.FileStore, runID string, folderPath string) error {
	if !IsSafeRunID(runID) {
		return &fs.PathError{Op: "delete run folder", Path: runID, Err: fs.ErrInvalid}
	}
	if folderStore, canDeleteFolders := fileStore.(types.FolderDeletingStore); canDeleteFolders {
		return folderStore.DeleteFolder(folderPath)
	}
	lister, canList := fileStore.(recursiveFileLister)
	if !canList {
		return nil
	}
	files, err := lister.ListAllFiles(folderPath)
	if err != nil {
		return err
	}
	for _, filePath := range files {
		if err := fileStore.DeleteFile(filePath); err != nil {
			return err
		}
	}
	return nil
}

func listRunFolderFiles(fileStore types.FileStore, runID string, folderPath string) ([]string, error) {
	if !IsSafeRunID(runID) {
		return nil, &fs.PathError{Op: "list run folder", Path: runID, Err: fs.ErrInvalid}
	}
	lister, canList := fileStore.(recursiveFileLister)
	if !canList {
		return []string{}, nil
	}
	files, err := lister.ListAllFiles(folderPath)
	if err != nil {
		return nil, err
	}
	return files, nil
}

// ClearCache removes the cache/ folder with everything inside it and returns the removed paths.
func ClearCache(fileStore types.FileStore) ([]string, error) {
	lister, canList := fileStore.(recursiveFileLister)
	removed := []string{}
	if canList {
		files, err := lister.ListAllFiles(CacheDirectory)
		if err != nil {
			return nil, err
		}
		removed = append(removed, files...)
	}
	if folderStore, canDeleteFolders := fileStore.(types.FolderDeletingStore); canDeleteFolders {
		if err := folderStore.DeleteFolder(CacheDirectory); err != nil {
			return nil, err
		}
		return removed, nil
	}
	for _, filePath := range removed {
		if err := fileStore.DeleteFile(filePath); err != nil {
			return nil, err
		}
	}
	return removed, nil
}

// DeployedRunIDs returns the run ids named in deploy/runs.jsonl and run folders that hold a runtime run.json.
func DeployedRunIDs(fileStore types.FileStore) ([]string, error) {
	indexIDs, err := deployedIndexRunIDs(fileStore)
	if err != nil {
		return nil, err
	}
	folderIDs, err := deployedRunFolderIDs(fileStore)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, runID := range append(indexIDs, folderIDs...) {
		if runID == "" || seen[runID] {
			continue
		}
		seen[runID] = true
		ids = append(ids, runID)
	}
	return ids, nil
}

func deployedIndexRunIDs(fileStore types.FileStore) ([]string, error) {
	indexData, err := fileStore.ReadFile("deploy/runs.jsonl")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, line := range splitNonEmptyLines(indexData) {
		var entry struct {
			RunID string `json:"run_id"`
		}
		if json.Unmarshal(line, &entry) == nil {
			ids = append(ids, entry.RunID)
		}
	}
	return ids, nil
}

func deployedRunFolderIDs(fileStore types.FileStore) ([]string, error) {
	runIDs, err := listRunFolders(fileStore, RunsDirectory)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, runID := range runIDs {
		exists, existsErr := fileStore.FileExists(path.Join(RunDirectory(runID), "run.json"))
		if existsErr != nil {
			return nil, existsErr
		}
		if exists {
			ids = append(ids, runID)
		}
	}
	return ids, nil
}

// splitNonEmptyLines splits data on newlines and drops blank lines.
func splitNonEmptyLines(data []byte) [][]byte {
	lines := [][]byte{}
	start := 0
	for index := 0; index <= len(data); index++ {
		if index < len(data) && data[index] != '\n' {
			continue
		}
		line := data[start:index]
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if len(line) > 0 {
			lines = append(lines, line)
		}
		start = index + 1
	}
	return lines
}
