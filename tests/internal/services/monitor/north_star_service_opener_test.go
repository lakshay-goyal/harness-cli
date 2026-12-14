package monitor_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
)

// northStarCountingStore wraps a store and counts every call, so a test can prove nothing was written.
type northStarCountingStore struct {
	inner        types.FileStore
	writeCalls   int
	appendCalls  int
	deleteCalls  int
	readCalls    int
	existsCalls  int
	listCalls    int
	rootCalls    int
	lastReadPath string
}

// RootDirectory counts the call and passes it on.
func (store *northStarCountingStore) RootDirectory() string {
	store.rootCalls++
	return store.inner.RootDirectory()
}

// ReadFile counts the call and passes it on.
func (store *northStarCountingStore) ReadFile(relativePath string) ([]byte, error) {
	store.readCalls++
	store.lastReadPath = relativePath
	return store.inner.ReadFile(relativePath)
}

// WriteFile counts the call and passes it on.
func (store *northStarCountingStore) WriteFile(relativePath string, data []byte) error {
	store.writeCalls++
	return store.inner.WriteFile(relativePath, data)
}

// FileExists counts the call and passes it on.
func (store *northStarCountingStore) FileExists(relativePath string) (bool, error) {
	store.existsCalls++
	return store.inner.FileExists(relativePath)
}

// AppendFile counts the call and passes it on.
func (store *northStarCountingStore) AppendFile(relativePath string, data []byte) error {
	store.appendCalls++
	return store.inner.AppendFile(relativePath, data)
}

// ListFiles counts the call and passes it on.
func (store *northStarCountingStore) ListFiles(relativeDirectory string) ([]string, error) {
	store.listCalls++
	return store.inner.ListFiles(relativeDirectory)
}

// DeleteFile counts the call and passes it on.
func (store *northStarCountingStore) DeleteFile(relativePath string) error {
	store.deleteCalls++
	return store.inner.DeleteFile(relativePath)
}

// northStarWriteCallCount adds up the write, append and delete calls.
func northStarWriteCallCount(store *northStarCountingStore) int {
	return store.writeCalls + store.appendCalls + store.deleteCalls
}

// northStarSnapshotFolder returns every file under a folder (relative path to bytes) and every folder path.
func northStarSnapshotFolder(t *testing.T, root string) (map[string]string, []string) {
	t.Helper()
	files := map[string]string{}
	folders := []string{}
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relativePath, relativeError := filepath.Rel(root, path)
		if relativeError != nil {
			return relativeError
		}
		if entry.IsDir() {
			folders = append(folders, relativePath)
			return nil
		}
		data, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		files[relativePath] = string(data)
		return nil
	})
	if walkError != nil {
		t.Fatalf("could not walk %s: %v", root, walkError)
	}
	return files, folders
}

// northStarAssertSnapshotsEqual fails when two snapshots differ.
func northStarAssertSnapshotsEqual(t *testing.T, beforeFiles map[string]string, beforeFolders []string, afterFiles map[string]string, afterFolders []string) {
	t.Helper()
	if len(beforeFiles) != len(afterFiles) {
		t.Fatalf("file list changed: before %v, after %v", beforeFiles, afterFiles)
	}
	for path, before := range beforeFiles {
		if after, found := afterFiles[path]; !found || after != before {
			t.Errorf("file %s changed (found=%v)", path, found)
		}
	}
	if len(beforeFolders) != len(afterFolders) {
		t.Errorf("folder list changed: before %v, after %v", beforeFolders, afterFolders)
	}
}

// T02 (R04, E32): write, append and delete are refused with the typed error and never reach the inner store.
func TestReadOnlyFileStoreRefusesWriteAppendAndDelete(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	if err := memoryStore.WriteFile("state.json", []byte(`{"keep":"me"}`)); err != nil {
		t.Fatalf("could not prepare the file: %v", err)
	}
	testCases := []struct {
		name string
		run  func(store types.FileStore) error
	}{
		{name: "WriteFile", run: func(store types.FileStore) error { return store.WriteFile("state.json", []byte("new")) }},
		{name: "AppendFile", run: func(store types.FileStore) error { return store.AppendFile("state.json", []byte("more")) }},
		{name: "DeleteFile", run: func(store types.FileStore) error { return store.DeleteFile("state.json") }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			countingStore := &northStarCountingStore{inner: memoryStore}
			readOnlyStore := monitor.NewReadOnlyFileStore(countingStore)

			err := testCase.run(readOnlyStore)

			var readOnlyError *monitorerrors.ErrNorthStarReadOnly
			if !errors.As(err, &readOnlyError) {
				t.Fatalf("expected ErrNorthStarReadOnly, got %T: %v", err, err)
			}
			if readOnlyError.Path != "state.json" {
				t.Errorf("expected path state.json, got %q", readOnlyError.Path)
			}
			if err.(types.ExitCoder).ExitCode() != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", err.(types.ExitCoder).ExitCode())
			}
			if northStarWriteCallCount(countingStore) != 0 {
				t.Errorf("expected zero write calls on the inner store, got %d", northStarWriteCallCount(countingStore))
			}
			data, readError := memoryStore.ReadFile("state.json")
			if readError != nil || string(data) != `{"keep":"me"}` {
				t.Errorf("expected the file to be unchanged, got %q (%v)", data, readError)
			}
		})
	}
}

// T02 (R04): the read methods pass through to the inner store, a missing folder lists as empty.
func TestReadOnlyFileStorePassesReadsThrough(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	if err := memoryStore.WriteFile("reports/a.json", []byte("A")); err != nil {
		t.Fatalf("could not prepare the file: %v", err)
	}
	countingStore := &northStarCountingStore{inner: memoryStore}
	readOnlyStore := monitor.NewReadOnlyFileStore(countingStore)

	data, readError := readOnlyStore.ReadFile("reports/a.json")
	exists, existsError := readOnlyStore.FileExists("reports/a.json")
	listed, listError := readOnlyStore.ListFiles("reports")
	missingList, missingListError := readOnlyStore.ListFiles("nothing-here")
	_, missingReadError := readOnlyStore.ReadFile("nope.json")
	rootDirectory := readOnlyStore.RootDirectory()

	if readError != nil || string(data) != "A" {
		t.Errorf("expected to read A, got %q (%v)", data, readError)
	}
	if existsError != nil || !exists {
		t.Errorf("expected the file to exist, got %v (%v)", exists, existsError)
	}
	if listError != nil || len(listed) != 1 {
		t.Errorf("expected one listed file, got %v (%v)", listed, listError)
	}
	if missingListError != nil || len(missingList) != 0 {
		t.Errorf("expected an empty list for a missing folder, got %v (%v)", missingList, missingListError)
	}
	if !errors.Is(missingReadError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist for a missing file, got %v", missingReadError)
	}
	if rootDirectory != memoryStore.RootDirectory() {
		t.Errorf("expected root %q, got %q", memoryStore.RootDirectory(), rootDirectory)
	}
	if countingStore.readCalls != 2 || countingStore.existsCalls != 1 || countingStore.listCalls != 2 || countingStore.rootCalls != 1 {
		t.Errorf("expected every read to reach the inner store, got %+v", countingStore)
	}
}

// northStarWriteLocalProject creates <root>/.forge with a state file and a deployment file.
func northStarWriteLocalProject(t *testing.T, projectDirectory string) {
	t.Helper()
	forgeDirectory := filepath.Join(projectDirectory, ".forge")
	if err := os.MkdirAll(filepath.Join(forgeDirectory, "deploy"), 0o755); err != nil {
		t.Fatalf("could not create the project: %v", err)
	}
	stateText := `{"schema_version":2,"name":"local-demo","goal":"g","phase":"intake","phases":{},"gates":[],"build_cost_usd":0,"created_at":"2026-11-01T00:00:00Z","updated_at":"2026-11-01T00:00:00Z"}`
	if err := os.WriteFile(filepath.Join(forgeDirectory, "state.json"), []byte(stateText), 0o600); err != nil {
		t.Fatalf("could not write state.json: %v", err)
	}
	deploymentText := `{"schema_version":1,"status":"live","spec_hash":"abc","deployed_at":"2026-10-01T00:00:00Z"}`
	if err := os.WriteFile(filepath.Join(forgeDirectory, "deploy", "deployment.json"), []byte(deploymentText), 0o600); err != nil {
		t.Fatalf("could not write deployment.json: %v", err)
	}
}

// T03 (R04, R03, E10): the local opener reads <folder>/.forge, ignores FORGE_DIR, and changes nothing.
func TestLocalOpenerReadsTheForgeFolderOfAProjectWithoutChangingIt(t *testing.T) {
	projectDirectory := t.TempDir()
	northStarWriteLocalProject(t, projectDirectory)
	t.Setenv("FORGE_DIR", "somewhere/else/entirely")
	beforeFiles, beforeFolders := northStarSnapshotFolder(t, projectDirectory)
	opener := monitor.NewLocalNorthStarProjectOpener()

	project := opener.OpenNorthStarProject(projectDirectory)
	exists, existsError := project.ProjectRepository.ProjectStateExists()
	state, stateError := project.ProjectRepository.FindProjectState()
	deployment, deploymentError := project.DeploymentRepository.FindDeployment()
	_, reportError := project.ReportRepository.FindLatestReport()
	labels, labelsError := project.AcceptanceRepository.FindAcceptanceLabels()
	_, runsError := project.RunRepository.ListRunIndexEntries()

	if existsError != nil || !exists {
		t.Fatalf("expected the project to exist, got %v (%v)", exists, existsError)
	}
	if stateError != nil || state.Name != "local-demo" {
		t.Errorf("expected the state of local-demo, got %+v (%v)", state, stateError)
	}
	if deploymentError != nil || deployment.Status != deploymodels.DeploymentStatusLive {
		t.Errorf("expected a live deployment, got %+v (%v)", deployment, deploymentError)
	}
	if !errors.Is(reportError, fs.ErrNotExist) {
		t.Errorf("expected a missing report to be fs.ErrNotExist, got %v", reportError)
	}
	if labelsError != nil || len(labels) != 0 {
		t.Errorf("expected no labels and no error, got %v (%v)", labels, labelsError)
	}
	if runsError != nil && !errors.Is(runsError, fs.ErrNotExist) {
		t.Errorf("expected a missing run index to be absent or empty, got %v", runsError)
	}
	afterFiles, afterFolders := northStarSnapshotFolder(t, projectDirectory)
	northStarAssertSnapshotsEqual(t, beforeFiles, beforeFolders, afterFiles, afterFolders)
}

// T39 (R04, E40): measuring a folder that has no .forge folder creates nothing (no .forge, no .tmp file).
func TestLocalOpenerCreatesNothingInAFolderWithoutAForgeFolder(t *testing.T) {
	projectDirectory := t.TempDir()
	beforeFiles, beforeFolders := northStarSnapshotFolder(t, projectDirectory)
	opener := monitor.NewLocalNorthStarProjectOpener()

	project := opener.OpenNorthStarProject(projectDirectory)
	exists, existsError := project.ProjectRepository.ProjectStateExists()
	_, deploymentError := project.DeploymentRepository.FindDeployment()
	_, runsError := project.RunRepository.ListRunIndexEntries()
	_, labelsError := project.AcceptanceRepository.FindAcceptanceLabels()

	if existsError != nil || exists {
		t.Errorf("expected no project and no error, got %v (%v)", exists, existsError)
	}
	if !errors.Is(deploymentError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist for the deployment, got %v", deploymentError)
	}
	if runsError != nil && !errors.Is(runsError, fs.ErrNotExist) {
		t.Errorf("expected no run index to be absent or empty, got %v", runsError)
	}
	if labelsError != nil {
		t.Errorf("expected no labels and no error, got %v", labelsError)
	}
	afterFiles, afterFolders := northStarSnapshotFolder(t, projectDirectory)
	northStarAssertSnapshotsEqual(t, beforeFiles, beforeFolders, afterFiles, afterFolders)
}
