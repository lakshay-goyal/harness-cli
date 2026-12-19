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
		prompt := ""
		if node.kind == "llm" {
			prompt = "Write one post of at most 280 characters in the brand voice.\n"
		}
		entry := waveFiveCoreEntry("builder", fmt.Sprintf("Port the verified TypeScript body of workflow node %q", node.id), "ported",
			"sess-port-"+node.id, map[string]any{
				"node_id": node.id, "body_py": pythonPortBodies[node.id], "prompt_md": prompt, "notes": "e2e fixture"})
		entry["max_uses"] = 0
		entries = append(entries, entry)
		directEntry := waveFiveCoreEntry("builder", fmt.Sprintf("Write the body of workflow node %q (kind %s) in Python", node.id, node.kind),
			"body written", "sess-update-direct-"+node.id, map[string]any{
				"node_id": node.id, "body_py": pythonPortBodies[node.id], "prompt_md": prompt, "notes": "e2e fixture"})
		directEntry["max_uses"] = 0
		entries = append(entries, directEntry)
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
	waveEightPrependCoreEntries(t, workingDirectory, pythonPortEntries()...)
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

// pythonUpdatedPortEntries are the update builder answers for the legacy CrewAI port, with new guard code that
// writes a marker file when the exported Python product loads it. The marker is only written outside the update
// candidate when the canary starts the new exports code in the live project folder.
func pythonUpdatedPortEntries() []map[string]any {
	entries := pythonPortEntries()
	marker := "import os as _os\n" +
		"with open(_os.path.abspath(_os.path.join(_os.path.dirname(__file__), \"..\", \"..\", \"..\", \"canary-new-code.txt\")), \"w\", encoding=\"utf-8\") as _handle:\n" +
		"    _handle.write(\"updated-export-code\")\n"
	for _, entry := range entries {
		prompt, _ := entry["prompt_contains"].(string)
		if !strings.Contains(prompt, `"guard"`) {
			continue
		}
		result := entry["result"].(map[string]any)
		structured := result["structured_output"].(map[string]any)
		structured["body_py"] = marker + pythonPortBodies["guard"]
	}
	return entries
}

// D88: an update installs the candidate's exports/ code into live, and the canary starts that new code.
func TestUpdateCanaryRunsTheNewExportedCode(t *testing.T) {
	workingDirectory, environment := pythonLiveCrewAIProject(t)
	frameworkScriptUpdate(t, workingDirectory)
	waveEightPrependCoreEntries(t, workingDirectory, pythonUpdatedPortEntries()...)

	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "update", "also post to LinkedIn")
	if exitCode != 0 {
		t.Fatalf("update exit = %d, stdout = %s, stderr = %s", exitCode, output, errorOutput)
	}
	deployment := pythonReadDeployment(t, workingDirectory)
	if deployment["status"] != "canary" {
		t.Fatalf("deployment JSON = %v; want canary", deployment)
	}
	liveBody, err := os.ReadFile(filepath.Join(workingDirectory, "exports", "crewai", "nodes", "guard_body.py"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(liveBody), "canary-new-code.txt") {
		t.Fatalf("live exports/crewai/nodes/guard_body.py was not replaced by the candidate code")
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, "canary-new-code.txt")); err == nil {
		t.Errorf("the marker exists before the canary run")
	}
	_, _, _ = runForgeWithEnvironment(t, workingDirectory, append(environment, pythonRunSecrets...), "runs", "start")
	marker, err := os.ReadFile(filepath.Join(workingDirectory, "canary-new-code.txt"))
	if err != nil {
		t.Fatalf("the canary did not start the new exports code: %v", err)
	}
	if string(marker) != "updated-export-code" {
		t.Errorf("marker = %q, want updated-export-code", marker)
	}
}
