//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pythonYesConfig is config.json after the person allowed the install of CrewAI's packages.
const pythonYesConfig = `{"schema_version":1,"framework":"crewai","answers":[],"decisions":[{"id":"python_environment.crewai","values":["yes"]}]}`

// pythonPortEntries are the scripted builder answers that port every body to Python, each usable without a limit.
func pythonPortEntries() []map[string]any {
	entries := []map[string]any{}
	for _, node := range waveSixBodyNodes {
		entry := waveFiveCoreEntry("builder", fmt.Sprintf("Port the verified TypeScript body of workflow node %q", node.id), "ported",
			"sess-port-"+node.id, map[string]any{"node_id": node.id, "body_py": pythonPortBodies[node.id], "notes": "e2e fixture"})
		entry["max_uses"] = 0
		entries = append(entries, entry)
	}
	return entries
}

// pythonLiveCrewAIProject goes from a signed CrewAI contract to a live deployment with the real binary: build (with the
// recorded yes and the fake installer), verify, simulate, accept and deploy. It returns the folder and the environment.
func pythonLiveCrewAIProject(t *testing.T) (string, []string) {
	t.Helper()

	waveSixRequireNode(t)
	searchPath := "PATH=" + pythonFakeInstaller(t) + ":/usr/bin:/bin"
	workingDirectory, environment := pythonSignedCrewAIProjectWithScript(t, pythonBuildScript(t))
	environment = append(environment, searchPath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	gapsAnswers := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", gapsAnswers)
	designAnswers := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--answers", designAnswers)
	waveSixWriteFixtures(t, workingDirectory)
	pythonWriteConfig(t, workingDirectory, pythonYesConfig)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "build")

	waveSevenWriteDraftEvalSet(t, workingDirectory)
	waveSevenWriteVoiceRubric(t, workingDirectory)
	fixturePath := waveSevenWriteEvalFixture(t, workingDirectory)
	environment = scriptedWaveSevenEnvironment(t, workingDirectory, waveSevenVerifyScript(t), "FORGE_EVAL_LLM_FIXTURE="+fixturePath, "FORGE_DEPLOYER=fake", searchPath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "verify")
	_, runID := waveSixSimulate(t, workingDirectory, environment)
	acceptAnswers := waveFiveWriteAnswers(t, workingDirectory, "accept_answers.json", waveSixAnswersText("yes"))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", acceptAnswers)
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	waveEightMarkDeploymentLive(t, workingDirectory)
	return workingDirectory, environment
}

// pythonWriteConfig writes .forge/config.json like the user does with an editor.
func pythonWriteConfig(t *testing.T, workingDirectory string, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "config.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pythonReadDeployment returns deploy/deployment.json.
func pythonReadDeployment(t *testing.T, workingDirectory string) map[string]any {
	t.Helper()

	var deployment map[string]any
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("deploy", "deployment.json")), &deployment); err != nil {
		t.Fatalf("deployment.json is not JSON: %v", err)
	}
	return deployment
}

// V01, D76: the canary of an update is aborted after the product's .venv was deleted, without any recorded yes and
// without any Python that fits. The old version is deployed again with the Python it had, and the person reads what is
// broken and the one command that repairs it.
func TestAbortBringsTheOldVersionBackWhenItsPythonEnvironmentIsGone(t *testing.T) {
	workingDirectory, environment := pythonLiveCrewAIProject(t)
	liveBefore := pythonReadDeployment(t, workingDirectory)
	frameworkScriptUpdate(t, workingDirectory)
	waveEightAppendCoreEntries(t, workingDirectory, pythonPortEntries()...)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "also post to LinkedIn")

	if err := os.RemoveAll(filepath.Join(workingDirectory, "exports", "crewai", ".venv")); err != nil {
		t.Fatal(err)
	}
	pythonWriteConfig(t, workingDirectory, `{"schema_version":1,"framework":"crewai","answers":[],"decisions":[]}`)
	emptyBin := t.TempDir()
	pythonFakeProgram(t, emptyBin, "python3", `if [ "$1" = "--version" ]; then echo "Python 3.15.0"; exit 0; fi
exit 3`)
	nodePath, err := filepath.EvalSymlinks(filepath.Join(strings.Split(strings.TrimPrefix(environment[len(environment)-1], "PATH="), ":")[0], "node"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(nodePath, filepath.Join(emptyBin, "node")); err != nil {
		t.Fatal(err)
	}
	liveEnvironment := append([]string{}, environment...)
	environment = append(environment, "PATH="+emptyBin+":/bin")

	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "update", "--abort")

	if exitCode != 0 {
		t.Fatalf("exit = %d, stdout = %s, stderr = %s; want 0", exitCode, output, errorOutput)
	}
	deployment := pythonReadDeployment(t, workingDirectory)
	if deployment["status"] != "canary" || deployment["spec_hash"] != liveBefore["spec_hash"] || deployment["python_path"] != liveBefore["python_path"] {
		t.Errorf("deployment = %v; want the old version deployed with Python %v", deployment, liveBefore["python_path"])
	}
	if !strings.Contains(output, "not ready") || !strings.Contains(output, "forge update --reinstall") {
		t.Errorf("stdout = %s; want the warning and the one repair command", output)
	}
	pythonRequireNoEnvironment(t, workingDirectory)
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "updates", "current", "candidate", "project", "exports")); err == nil {
		t.Errorf("the candidate's environment is still in .forge/updates/current after the abort") // V11
	}

	// The one command of the warning repairs the deployed version, after the yes.
	_, errorOutput, exitCode = runForgeWithEnvironment(t, workingDirectory, liveEnvironment, "update", "--reinstall")
	if exitCode != 7 || !strings.Contains(errorOutput, `{"id":"python_environment.crewai","values":["yes"]}`) {
		t.Errorf("exit = %d, stderr = %s; want 7 and how to record the yes", exitCode, errorOutput)
	}
	pythonWriteConfig(t, workingDirectory, pythonYesConfig)
	output = waveFiveRunExpecting(t, workingDirectory, liveEnvironment, 0, "update", "--reinstall")
	if !strings.Contains(output, "Installed the Python packages of the deployed version again") {
		t.Errorf("stdout = %s; want the repair confirmed", output)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, "exports", "crewai", ".venv", "forge-ready.txt")); err != nil {
		t.Errorf("the environment is not ready after the repair: %v", err)
	}
}

// V06, D87: an update without the yes stops before the architect is paid. Live stays up, and the message gives the exact
// text that allows the install, not a build that a deployed product refuses.
func TestUpdateWithoutTheYesStopsBeforeLiveIsTouched(t *testing.T) {
	workingDirectory, environment := pythonLiveCrewAIProject(t)
	liveBefore := pythonReadDeployment(t, workingDirectory)
	pythonWriteConfig(t, workingDirectory, `{"schema_version":1,"framework":"crewai","answers":[],"decisions":[]}`)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "update", "also post to LinkedIn")

	if exitCode != 7 || !strings.Contains(errorOutput, `{"id":"python_environment.crewai","values":["yes"]}`) || strings.Contains(errorOutput, "build again") {
		t.Errorf("exit = %d, stderr = %s; want 7 and how to record the yes", exitCode, errorOutput)
	}
	if liveAfter := pythonReadDeployment(t, workingDirectory); liveAfter["status"] != "live" || liveAfter["spec_hash"] != liveBefore["spec_hash"] {
		t.Errorf("deployment = %v; want live untouched", liveAfter)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "updates", "current", "update.json")); err == nil {
		t.Errorf("the refused update left a record")
	}
}
