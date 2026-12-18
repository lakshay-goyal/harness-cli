//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// pythonRefusedRunExitCode is the exit code of a run whose Python cannot run the product.
const pythonRefusedRunExitCode = 9

// pythonRunSecrets are the secrets a run of the x-posting product needs.
var pythonRunSecrets = []string{"GOOGLE_SHEETS_TOKEN=test-value", "X_API_TOKEN=test-value"}

// pythonOutsideProgram is a Python that the person keeps outside the project, with the packages of the given folder. It
// runs the real start check, makes a new environment with the fake installer, and plays a finished run of the product.
func pythonOutsideProgram(t *testing.T, packages string) string {
	t.Helper()

	realPython, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	return pythonFakeProgram(t, t.TempDir(), "python", `export PYTHONDONTWRITEBYTECODE=1 PYTHONPATH="`+packages+`"
case "$1" in
"--version") echo "Python 3.12.4" ;;
"-I") shift; exec "`+realPython+`" -S "$@" ;;
"-m") exec python3.12 "$@" ;;
*) while [ "$1" != "--run-id" ]; do shift; done
echo "{\"run_id\":\"$2\",\"status\":\"succeeded\",\"nodes_run\":2,\"nodes_skipped\":0}" ;;
esac`)
}

// pythonEditDeployment changes fields of deploy/deployment.json; a nil value removes the field.
func pythonEditDeployment(t *testing.T, workingDirectory string, changes map[string]any) {
	t.Helper()

	deployment := pythonReadDeployment(t, workingDirectory)
	for name, value := range changes {
		if value == nil {
			delete(deployment, name)
			continue
		}
		deployment[name] = value
	}
	content, err := json.Marshal(deployment)
	if err != nil {
		t.Fatal(err)
	}
	waveSixWriteForgeSubfolderFile(t, workingDirectory, filepath.Join("deploy", "deployment.json"), string(content))
}

// pythonMoveEnvironmentOutside moves the product's .venv out of the project and returns its new place.
func pythonMoveEnvironmentOutside(t *testing.T, workingDirectory string) string {
	t.Helper()

	outsideDirectory := filepath.Join(t.TempDir(), "my-environment")
	if err := os.Rename(filepath.Join(workingDirectory, "exports", "crewai", ".venv"), outsideDirectory); err != nil {
		t.Fatal(err)
	}
	return outsideDirectory
}

// N1: the .venv is a link to a folder of the person. While it is ready it is used. When it must be installed, the repair
// is refused with a text that says what to do, and nothing in the folder is touched. After the link is removed, the same
// command repairs the product.
func TestAnInstallNeverEmptiesAFolderThroughALink(t *testing.T) {
	workingDirectory, environment := pythonLiveCrewAIProject(t)
	outsideDirectory := pythonMoveEnvironmentOutside(t, workingDirectory)
	notesPath, linkPath := filepath.Join(outsideDirectory, "my-notes.txt"), filepath.Join(workingDirectory, "exports", "crewai", ".venv")
	if err := os.WriteFile(notesPath, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDirectory, linkPath); err != nil {
		t.Fatal(err)
	}
	environment = append(environment, pythonRunSecrets...)
	if _, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start"); exitCode == pythonRefusedRunExitCode {
		t.Errorf("exit = %d, stderr = %s; want the linked environment used while it is ready", exitCode, errorOutput)
	}
	if err := os.Remove(filepath.Join(outsideDirectory, "forge-ready.txt")); err != nil {
		t.Fatal(err)
	}

	for _, arguments := range [][]string{{"update", "--reinstall"}, {"update", "also post to LinkedIn"}} {
		output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)
		if exitCode != 7 || !strings.Contains(errorOutput, "exports/crewai/.venv is a link") || !strings.Contains(errorOutput, "Remove the link") {
			t.Errorf("%v: exit = %d, stdout = %s, stderr = %s; want 7 and what to do with the link", arguments, exitCode, output, errorOutput)
		}
	}
	for _, path := range []string{notesPath, filepath.Join(outsideDirectory, "bin", "python"), filepath.Join(outsideDirectory, "packages", "crewai", "__init__.py")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a file of the person is gone: %v", err)
		}
	}

	if err := os.Remove(linkPath); err != nil {
		t.Fatal(err)
	}
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--reinstall")
	if _, err := os.Stat(notesPath); err != nil {
		t.Errorf("the person's file is gone: %v", err)
	}
}

// N2: a product that an older Forge deployed has no saved Python and runs with one outside the project. Its runs work
// while an update installs into .venv, after that update was killed, and after --abort, which has nothing to warn about.
func TestTheLiveProductRunsWhileAnUpdateInstallsAndAfterItWasKilled(t *testing.T) {
	workingDirectory, environment := pythonLiveCrewAIProject(t)
	outsideDirectory := pythonMoveEnvironmentOutside(t, workingDirectory)
	outsidePython := pythonOutsideProgram(t, filepath.Join(outsideDirectory, "packages"))
	pythonEditDeployment(t, workingDirectory, map[string]any{"python_path": nil})
	environment = append(append(environment, pythonRunSecrets...), "FORGE_PYTHON_COMMAND="+outsidePython)
	frameworkScriptUpdate(t, workingDirectory)
	waveEightPrependCoreEntries(t, workingDirectory, pythonPortEntries()...)
	pythonRequireRunSucceeds(t, workingDirectory, environment, "before the update")

	holdPath := filepath.Join(workingDirectory, "exports", "crewai", filepath.FromSlash(pythonHoldInstallFile))
	if err := os.MkdirAll(filepath.Dir(holdPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(holdPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	update := exec.CommandContext(t.Context(), forgeBinaryPath, "update", "also post to LinkedIn")
	update.Dir, update.Env = workingDirectory, withInternalCommands(environment)
	updateOutput, err := os.Create(filepath.Join(t.TempDir(), "update-output.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer updateOutput.Close()
	update.Stdout, update.Stderr = updateOutput, updateOutput
	if err := update.Start(); err != nil {
		t.Fatal(err)
	}
	pythonWaitForFile(t, filepath.Join(workingDirectory, "exports", "crewai", ".venv", "bin", "python"), updateOutput.Name())
	pythonRequireRunSucceeds(t, workingDirectory, environment, "during the install")
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "update", "--reinstall")
	if exitCode == 0 {
		t.Errorf("a second command worked during the update: %s", errorOutput)
	}
	if err := update.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = update.Wait() // it was killed, so it always reports an error
	if err := os.Remove(holdPath); err != nil {
		t.Fatal(err)
	}

	pythonRequireRunSucceeds(t, workingDirectory, environment, "after the killed update")
	output := waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--abort")
	if strings.Contains(output, "Warning") {
		t.Errorf("stdout = %s; want no warning while live works", output)
	}
	pythonRequireRunSucceeds(t, workingDirectory, environment, "after --abort")
	if savedPython := pythonReadDeployment(t, workingDirectory)["python_path"]; savedPython != outsidePython {
		t.Errorf("python_path = %v, want %s", savedPython, outsidePython)
	}
}

// pythonRequireRunSucceeds starts one run of the live product by hand.
func pythonRequireRunSucceeds(t *testing.T, workingDirectory string, environment []string, when string) {
	t.Helper()

	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	if exitCode != 0 || !strings.Contains(output, "succeeded") {
		t.Errorf("%s: exit = %d, stdout = %s, stderr = %s; want the run to succeed", when, exitCode, output, errorOutput)
	}
}

// pythonWaitForFile waits until another program wrote a file, and shows that program's output when it never does. The
// time is long: an update builds and verifies first.
func pythonWaitForFile(t *testing.T, path string, outputPath string) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if output, _ := os.ReadFile(outputPath); strings.Contains(string(output), "Error:") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	output, err := os.ReadFile(outputPath)
	t.Fatalf("%s was never written; output (%v):\n%s", path, err, output)
}

// N3: a live product uses MCP only for the notice of a failed run, and its Python has no mcp. The run starts and works,
// and the person reads what is missing and the one command that repairs it. A product that uses MCP in a step is still
// refused.
func TestALiveRunWithoutTheNoticePackageWarnsAndRuns(t *testing.T) {
	workingDirectory, environment := pythonLiveCrewAIProject(t)
	packages := filepath.Join(pythonMoveEnvironmentOutside(t, workingDirectory), "packages")
	for _, name := range []string{"mcp", "mcp-1.30.0.dist-info"} {
		if err := os.RemoveAll(filepath.Join(packages, name)); err != nil {
			t.Fatal(err)
		}
	}
	pythonEditDeployment(t, workingDirectory, map[string]any{"python_path": pythonOutsideProgram(t, packages)})
	environment = append(environment, pythonRunSecrets...)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	if exitCode != pythonRefusedRunExitCode || !strings.Contains(errorOutput, "mcp is not installed") {
		t.Errorf("a step uses mcp: exit = %d, stderr = %s; want 9 and the missing package", exitCode, errorOutput)
	}

	pythonUseConnectorsOnlyForTheNotice(t, workingDirectory)
	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	if exitCode != 0 || !strings.Contains(output, "succeeded") || !strings.Contains(output, "Warning: mcp is not installed") || !strings.Contains(output, "forge update --reinstall") {
		t.Errorf("only the notice uses mcp: exit = %d, stdout = %s, stderr = %s; want the run and the warning", exitCode, output, errorOutput)
	}
}

// pythonUseConnectorsOnlyForTheNotice makes the deployed spec one whose steps use no connector and whose failures are
// reported to Slack.
func pythonUseConnectorsOnlyForTheNotice(t *testing.T, workingDirectory string) {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")))
	specService := design.NewSpecService(specRepository, testutil.DiscardLogger())
	spec, err := specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatal(err)
	}
	for nodeIndex := range spec.Nodes {
		spec.Nodes[nodeIndex].Uses = ""
	}
	spec.OnError = &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}
	specHash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := specRepository.SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatal(err)
	}
	productLabelPath := filepath.Join(workingDirectory, "exports", "crewai", "forge_workflow.json")
	productLabel, err := os.ReadFile(productLabelPath)
	if err != nil {
		t.Fatal(err)
	}
	var label map[string]any
	if err := json.Unmarshal(productLabel, &label); err != nil {
		t.Fatal(err)
	}
	label["spec_hash"] = specHash
	updatedLabel, err := json.Marshal(label)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(productLabelPath, updatedLabel, 0o600); err != nil {
		t.Fatal(err)
	}
	pythonEditDeployment(t, workingDirectory, map[string]any{"spec_hash": specHash})
}
