//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// setupRepoRootPath returns the repository root, found from this test file.
func setupRepoRootPath(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not find this test file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
}

// setupCopyTypeScriptHelperWithoutNodeModules copies the TypeScript helper sources and launcher into <home>/typescript
// without node_modules, so the helper starts but its SDK package is missing.
func setupCopyTypeScriptHelperWithoutNodeModules(t *testing.T) string {
	t.Helper()
	source := filepath.Join(setupRepoRootPath(t), "sidecars", "typescript")
	sidecarHome := t.TempDir()
	target := filepath.Join(sidecarHome, "typescript")
	err := filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "node_modules" || entry.Name() == "test" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(target, relative), 0o755)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(target, relative), content, 0o644)
	})
	if err != nil {
		t.Fatalf("copy TypeScript helper: %v", err)
	}
	return sidecarHome
}

// setupCountingModelServer counts requests and never succeeds, so a model call shows up as a request.
type setupCountingModelServer struct {
	mutex    sync.Mutex
	requests int
}

func (server *setupCountingModelServer) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	_, _ = io.ReadAll(request.Body)
	server.mutex.Lock()
	server.requests++
	server.mutex.Unlock()
	http.Error(writer, "the setup check must stop before any model call", http.StatusInternalServerError)
}

func (server *setupCountingModelServer) count() int {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return server.requests
}

// T2 (S11): helper without its SDK: the first request never reaches a model stub, and the list names npm ci with
// the real helper folder.
func TestSetupCheckStopsBeforeTheFirstModelCallWhenTheHelperSDKIsMissing(t *testing.T) {
	workingDirectory := t.TempDir()
	saveE2EOpenRouterKey(t, workingDirectory)
	sidecarHome := setupCopyTypeScriptHelperWithoutNodeModules(t)
	modelStub := &setupCountingModelServer{}
	modelServer := httptest.NewServer(modelStub)
	defer modelServer.Close()
	environment := forgeEnvironment(workingDirectory,
		"FORGE_CORE=sidecar-ts", "FORGE_SIDECAR_HOME="+sidecarHome, "FORGE_AGENT_API_BASE_URL="+modelServer.URL+"/api")

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "-p", "build me a digest")

	if exitCode != 9 || modelStub.count() != 0 {
		t.Fatalf("exit = %d, model calls = %d, stdout = %q, stderr = %q; want 9 and no model call", exitCode, modelStub.count(), standardOutput, errorOutput)
	}
	helperFolder := filepath.Join(sidecarHome, "typescript")
	if !strings.Contains(standardOutput, "npm ci") || !strings.Contains(standardOutput, helperFolder) {
		t.Errorf("stdout = %q, want npm ci and the helper folder %s", standardOutput, helperFolder)
	}
	if !strings.Contains(errorOutput, "npm ci") || !strings.Contains(errorOutput, "sdk_not_installed") {
		t.Errorf("stderr = %q, want npm ci and the reason", errorOutput)
	}
}

// T3 (S11): forge -p with a missing item prints the list, exits 9 and never calls the model.
func TestPrintModeWithMissingSetupExitsNineAndCallsNoModel(t *testing.T) {
	workingDirectory := t.TempDir()
	modelStub := &setupCountingModelServer{}
	modelServer := httptest.NewServer(modelStub)
	defer modelServer.Close()
	environment := forgeEnvironment(workingDirectory,
		"FORGE_CORE=scripted", "FORGE_AGENT_API_BASE_URL="+modelServer.URL+"/api")

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "-p", "build me a digest")

	if exitCode != 9 || modelStub.count() != 0 {
		t.Fatalf("exit = %d, model calls = %d, stdout = %q, stderr = %q; want 9 and no model call", exitCode, modelStub.count(), standardOutput, errorOutput)
	}
	if !strings.Contains(standardOutput, "Checking your setup") || !strings.Contains(standardOutput, "OpenRouter key") {
		t.Errorf("stdout = %q, want the setup list", standardOutput)
	}
	resolvedBinary, err := filepath.EvalSymlinks(forgeBinaryPath)
	if err != nil {
		resolvedBinary = forgeBinaryPath
	}
	if !strings.Contains(standardOutput, resolvedBinary+" login") {
		t.Errorf("stdout = %q, want the full running program path %q", standardOutput, resolvedBinary+" login")
	}
	if !strings.Contains(errorOutput, "setup is incomplete") {
		t.Errorf("stderr = %q, want setup is incomplete", errorOutput)
	}
}

// T2: one check in order, a missing OpenRouter key gives one item with the full program path; scripted mode skips
// the helper items.
func TestSetupCheckScriptedNeedsNoNodeAndShowsTheFullProgramPath(t *testing.T) {
	workingDirectory := t.TempDir()
	fakeBin := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_CORE=scripted", "PATH="+fakeBin)

	standardOutput, _, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "-p", "hi")

	if exitCode != 9 {
		t.Fatalf("exit = %d, stdout = %q; want 9", exitCode, standardOutput)
	}
	if strings.Contains(standardOutput, "Forge's AI helper") || strings.Contains(standardOutput, "Node") {
		t.Errorf("stdout = %q, scripted mode must skip the helper items", standardOutput)
	}
	resolvedBinary, err := filepath.EvalSymlinks(forgeBinaryPath)
	if err != nil {
		resolvedBinary = forgeBinaryPath
	}
	if !strings.Contains(standardOutput, resolvedBinary+" login") {
		t.Errorf("stdout = %q, want the full program path %q", standardOutput, resolvedBinary+" login")
	}
}

// T6 (S11): CrewAI with only Python 3.15 shows the product_runtime item at the start, before any model call.
func TestSetupCheckShowsTheCrewAIPythonItemAtTheStart(t *testing.T) {
	workingDirectory, environment := pythonSignedCrewAIProject(t)
	saveE2EOpenRouterKey(t, workingDirectory)
	fakeBin := t.TempDir()
	pythonFakeProgram(t, fakeBin, "python3", `echo "Python 3.15.0"`)
	modelStub := &setupCountingModelServer{}
	modelServer := httptest.NewServer(modelStub)
	defer modelServer.Close()
	environment = append(environment, "PATH="+fakeBin, "FORGE_AGENT_API_BASE_URL="+modelServer.URL+"/api")

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "-p", "build me a digest")

	if exitCode != 9 || modelStub.count() != 0 {
		t.Fatalf("exit = %d, model calls = %d, stdout = %q, stderr = %q; want 9 and no model call", exitCode, modelStub.count(), standardOutput, errorOutput)
	}
	if !strings.Contains(standardOutput, "Workflow runtime") || !strings.Contains(standardOutput, "Python 3.12") || !strings.Contains(standardOutput, "uv python install") {
		t.Errorf("stdout = %q, want the CrewAI Python item with the S01 fix", standardOutput)
	}
}
