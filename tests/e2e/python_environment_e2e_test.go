//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// pythonFakeProgram writes a small shell script that prints versionLine whatever it is asked, and returns its path.
func pythonFakeProgram(t *testing.T, directory string, name string, body string) string {
	t.Helper()

	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("could not write the fake %s: %v", name, err)
	}
	return path
}

// pythonSignedCrewAIProject seeds the signed x-posting project, then signs its contract again for CrewAI and
// writes CrewAI to config.json, so research is the next stage for a CrewAI product.
func pythonSignedCrewAIProject(t *testing.T) (string, []string) {
	t.Helper()

	return pythonSignedCrewAIProjectWithScript(t, `{"schema_version":1,"core":[],"judge":[]}`)
}

// pythonSignedCrewAIProjectWithScript is pythonSignedCrewAIProject with its own scripted model answers.
func pythonSignedCrewAIProjectWithScript(t *testing.T, scriptJSON string) (string, []string) {
	t.Helper()

	return pythonSignedProjectWithScript(t, "crewai", scriptJSON)
}

// pythonSignedProjectWithScript is the same project for any framework that runs on Python.
func pythonSignedProjectWithScript(t *testing.T, framework string, scriptJSON string) (string, []string) {
	t.Helper()

	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, scriptJSON)
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	intentRepository := intakerepositories.NewIntentRepository(forgeFileStore)
	intentService := intake.NewIntentService(intentRepository, testutil.DiscardLogger())
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	intent.Assumptions = append(intent.Assumptions, intakemodels.Assumption{Slot: intakemodels.FrameworkSlot, Value: framework})
	contentHash, err := intentService.IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Now().UTC(), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	frameworkWriteConfig(t, workingDirectory, framework)
	return workingDirectory, environment
}

// pythonPortBodies are the Python bodies the scripted builder answers for plain Python and legacy ports,
// one per body node of the x-posting spec. The guard catches the three known-bad mutants of the design.
var pythonPortBodies = map[string]string{
	"draft": "def build_prompt(prompt_text, inputs):\n    return prompt_text\n",
	"guard": "def body(inputs, context):\n" +
		"    draft = inputs.get(\"draft\") or {}\n" +
		"    row = inputs.get(\"row\") or {}\n" +
		"    text = str(draft.get(\"text\", \"\"))\n" +
		"    link = str(draft.get(\"link\", \"\"))\n" +
		"    failures = []\n" +
		"    if row.get(\"status\") == \"posted\":\n        failures.append(\"no_duplicate_last_30d\")\n" +
		"    if \".invalid\" in link:\n        failures.append(\"links_resolve_200\")\n" +
		"    if \"banned\" in text.lower():\n        failures.append(\"banned_terms\")\n" +
		"    return {\"passed\": len(failures) == 0, \"failures\": failures}\n",
}

// pythonBuildScript is the wave 6 script plus one port per body node. Every builder entry can be used once, so a build
// that pays twice for one body has no answer and fails.
func pythonBuildScript(t *testing.T) string {
	t.Helper()

	var script map[string]any
	if err := json.Unmarshal([]byte(waveSixBuildScript(t)), &script); err != nil {
		t.Fatalf("could not decode the script: %v", err)
	}
	coreEntries := script["core"].([]any)
	for _, node := range waveSixBodyNodes {
		directPrompt := ""
		if node.kind == "llm" {
			directPrompt = "Write one post of at most 280 characters in the brand voice.\n"
		}
		entry := waveFiveCoreEntry("builder", fmt.Sprintf("Port the verified TypeScript body of workflow node %q", node.id), "ported",
			"sess-port-"+node.id, map[string]any{
				"node_id": node.id, "body_py": pythonPortBodies[node.id], "prompt_md": directPrompt, "notes": "e2e fixture"})
		entry["max_uses"] = 1
		coreEntries = append(coreEntries, entry)
		directEntry := waveFiveCoreEntry("builder", fmt.Sprintf("Write the body of workflow node %q (kind %s) in Python", node.id, node.kind),
			"body written", "sess-direct-"+node.id, map[string]any{
				"node_id": node.id, "body_py": pythonPortBodies[node.id], "prompt_md": directPrompt, "notes": "e2e fixture"})
		directEntry["max_uses"] = 1
		coreEntries = append(coreEntries, directEntry)
	}
	script["core"] = coreEntries
	encoded, err := json.Marshal(script)
	if err != nil {
		t.Fatalf("could not encode the script: %v", err)
	}
	return string(encoded)
}

// pythonHoldInstallFile in exports/<framework> keeps a fake install busy, so a test can look at the product meanwhile.
// It sits inside .crewai, which update workspaces do not copy, so only the live install waits on it.
const pythonHoldInstallFile = ".crewai/hold-install"

// pythonFakeInstaller puts a python3.12 on a new PATH folder that makes a "virtual environment" without a network: its
// `pip install` copies empty packages with the pinned versions into .venv/packages, where a test can break them. It waits
// as long as the export folder holds pythonHoldInstallFile, and gives up when that file is taken away. Its python runs on the computer's real python3 and says that it is 3.12.4; its start check does not see the
// packages of that real python3.
func pythonFakeInstaller(t *testing.T) string {
	t.Helper()

	realPython, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	nodeProgram, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	packages := t.TempDir()
	for path, content := range map[string]string{
		"crewai/__init__.py": `import types

class BaseLLM:
    def __init__(self, **settings):
        self.settings = settings
        self.usage = {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0}
    def _track_token_usage_internal(self, usage):
        for name in self.usage:
            self.usage[name] += int(usage.get(name, 0) or 0)
    def get_token_usage_summary(self):
        return types.SimpleNamespace(**self.usage)
    def call(self, messages, tools=None, callbacks=None, available_functions=None, from_task=None, from_agent=None, response_model=None):
        self._track_token_usage_internal({"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2})
        return "fake model answer"

class Agent:
    def __init__(self, **settings):
        self.__dict__.update(settings)

class Task:
    def __init__(self, **settings):
        self.__dict__.update(settings)

class Crew:
    def __init__(self, **settings):
        self.tasks = settings.get("tasks", [])
    def kickoff(self):
        raws = []
        for task in self.tasks:
            raws.append(str(task.agent.llm.call(messages=[{"role": "user", "content": task.description}])))
        usage = types.SimpleNamespace(prompt_tokens=1, completion_tokens=1, total_tokens=2)
        return types.SimpleNamespace(raw=raws[-1] if raws else "", tasks_output=[types.SimpleNamespace(raw=raw) for raw in raws], token_usage=usage)

def LLM(**settings):
    return BaseLLM(**settings)
`,
		"crewai-1.15.52.dist-info/METADATA": "Metadata-Version: 2.1\nName: crewai\nVersion: 1.15.52\n",
		"mcp-1.30.0.dist-info/METADATA":     "Metadata-Version: 2.1\nName: mcp\nVersion: 1.30.0\n",
		"mcp/__init__.py":                   "",
		"mcp/client/__init__.py":            "",
		"mcp/client/stdio.py":               "",
		"openai-2.0.0.dist-info/METADATA":   "Metadata-Version: 2.1\nName: openai\nVersion: 2.0.0\n", // an AI step loads it late
		"openai/__init__.py":                "",
	} {
		fullPath := filepath.Join(packages, path)
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fakeBin := t.TempDir()
	environmentPython := pythonFakeProgram(t, t.TempDir(), "environment-python", `packages="${0%/*}/../packages"
export PYTHONDONTWRITEBYTECODE=1 PYTHONPATH="$packages"
case "$1" in
"--version") echo "Python 3.12.4" ;;
"-m") hold="${0%/*}/../../`+pythonHoldInstallFile+`"
case "$0" in *"/.forge/updates/"*) hold=/nonexistent ;; esac
if [ -f "$hold" ]; then while [ -f "$hold" ]; do /bin/sleep 0.05; done; exit 1; fi
/bin/rm -rf "$packages"; /bin/cp -R "`+packages+`" "$packages" ;;
"-I") shift; "`+realPython+`" -S "$@" >/dev/null; exitCode=$?; echo "Python 3.12.4"; exit $exitCode ;;
*) exec "`+realPython+`" "$@" ;;
esac`)
	pythonFakeProgram(t, fakeBin, "python3.12", `if [ "$1" = "--version" ]; then echo "Python 3.12.4"; exit 0; fi
if [ "$1" = "-m" ] && [ "$2" = "venv" ]; then
for last in "$@"; do :; done
/bin/rm -rf "$last"; /bin/mkdir -p "$last/bin" && /bin/cp "`+environmentPython+`" "$last/bin/python" && printf 'home = /usr/bin\nversion = 3.12.4\n' > "$last/pyvenv.cfg"; exit 0
fi
exit 1`)
	for name, target := range map[string]string{"python3": realPython, "node": nodeProgram} {
		if err := os.Symlink(target, filepath.Join(fakeBin, name)); err != nil {
			t.Fatal(err)
		}
	}
	return fakeBin
}

// pythonRequireNoEnvironment fails the test when Forge made an environment or an export folder.
func pythonRequireNoEnvironment(t *testing.T, workingDirectory string) {
	t.Helper()

	if _, err := os.Stat(filepath.Join(workingDirectory, "exports", "crewai", ".venv")); err == nil {
		t.Errorf("expected no .venv to be made")
	}
}

// T2 (S01-026, S01-132, S01-150): with only a Python 3.15 and no uv, `forge research` for CrewAI stops with exit 9
// before any model call, and says what to install. The scripted core has no entry, so a model call would fail the run
// with another exit code.
func TestResearchForCrewAIWithOnlyPython315AndNoUvStopsWithExitNine(t *testing.T) {
	workingDirectory, environment := pythonSignedCrewAIProject(t)
	fakeBin := t.TempDir()
	pythonFakeProgram(t, fakeBin, "python3", `echo "Python 3.15.0"`)
	environment = append(environment, "PATH="+fakeBin)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "research")

	if exitCode != 9 {
		t.Fatalf("exit = %d, stderr = %q; want 9", exitCode, errorOutput)
	}
	if !strings.Contains(errorOutput, "3.12") || !strings.Contains(errorOutput, "uv") {
		t.Errorf("stderr = %q; want Python 3.12 and uv named", errorOutput)
	}
	pythonRequireNoEnvironment(t, workingDirectory)
}

// T3 (S01-133): FORGE_PYTHON_COMMAND that points to a 3.15 stops CrewAI with exit 9 and is not replaced by the
// 3.12 on PATH.
func TestResearchForCrewAIWithAForcedPython315StopsWithExitNine(t *testing.T) {
	workingDirectory, environment := pythonSignedCrewAIProject(t)
	fakeBin := t.TempDir()
	pythonFakeProgram(t, fakeBin, "python3.12", `echo "Python 3.12.4"`)
	forced := pythonFakeProgram(t, fakeBin, "forced-python", `echo "Python 3.15.0"`)
	environment = append(environment, "PATH="+fakeBin, "FORGE_PYTHON_COMMAND="+forced)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "research")

	if exitCode != 9 || !strings.Contains(errorOutput, "FORGE_PYTHON_COMMAND") {
		t.Errorf("exit = %d, stderr = %q; want 9 and FORGE_PYTHON_COMMAND named", exitCode, errorOutput)
	}
}

// T1/T2 (S01-100, S01-132): Python 3.15 on PATH, and uv that finds a 3.12: the check passes and research starts
// (the empty script then fails the facets, which is a different exit code from 9).
func TestResearchForCrewAIWithUvPython312PassesThePythonCheck(t *testing.T) {
	workingDirectory, environment := pythonSignedCrewAIProject(t)
	fakeBin := t.TempDir()
	pythonFakeProgram(t, fakeBin, "python3", `echo "Python 3.15.0"`)
	uvPython := pythonFakeProgram(t, t.TempDir(), "python3.12", `echo "Python 3.12.7"`)
	pythonFakeProgram(t, fakeBin, "uv", `if [ "$1" = "python" ] && [ "$2" = "find" ]; then echo "`+uvPython+`"; exit 0; fi
exit 1`)
	environment = append(environment, "PATH="+fakeBin)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "research")

	if exitCode == 9 || strings.Contains(errorOutput, "framework_runtime_missing") {
		t.Errorf("exit = %d, stderr = %q; want the Python check to pass", exitCode, errorOutput)
	}
}

// D71: without a recorded yes the build of a CrewAI product stops with exit 7, approves nothing and says how to allow
// the install. After the yes is written into config.json, a second build installs, finishes and pays nothing again.
func TestBuildForCrewAIWithoutTheYesStaysOpenAndTheSecondBuildPaysNothing(t *testing.T) {
	waveSixRequireNode(t)
	fakeBin := pythonFakeInstaller(t)
	workingDirectory, environment := pythonSignedCrewAIProjectWithScript(t, pythonBuildScript(t))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	gapsAnswers := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", gapsAnswers)
	designAnswers := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--answers", designAnswers)
	waveSixWriteFixtures(t, workingDirectory)
	environment = append(environment, "PATH="+fakeBin)

	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")

	if exitCode != 7 || !strings.Contains(errorOutput, "built, not run") || !strings.Contains(errorOutput, `{"id":"python_environment.crewai","values":["yes"]}`) {
		t.Fatalf("exit = %d, stderr = %q; want 7 and how to allow the install", exitCode, errorOutput)
	}
	if strings.Contains(output, "forge verify") || waveSixGateIsApproved(t, workingDirectory, environment, "build_compiled") {
		t.Errorf("the gate must stay open and nothing may point to verify:\n%s", output)
	}
	pythonRequireNoEnvironment(t, workingDirectory)

	config := `{"schema_version":1,"framework":"crewai","answers":[],"decisions":[{"id":"python_environment.crewai","values":["yes"]}]}`
	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	output, errorOutput, exitCode = runForgeWithEnvironment(t, workingDirectory, environment, "build")

	if exitCode != 0 || !strings.Contains(output, "load check passed") || !strings.Contains(output, "Builder cost this run: $0.00") || !strings.Contains(output, "Next: forge verify") {
		t.Fatalf("exit = %d, stdout = %s, stderr = %s; want a finished build for $0.00", exitCode, output, errorOutput)
	}
	if !waveSixGateIsApproved(t, workingDirectory, environment, "build_compiled") {
		t.Errorf("want build_compiled approved after the second build")
	}
	if !strings.Contains(errorOutput, "Installing the Python packages of crewai into exports/crewai/.venv: about 570 MB") {
		t.Errorf("stderr = %s; want the size said before the install", errorOutput)
	}
	pythonRequireHonestRebuilds(t, workingDirectory, environment)
}

// pythonRequireHonestRebuilds builds the finished product again with a broken environment and nobody's yes (V02, V03),
// with a FORGE_PYTHON_COMMAND that does not fit (V05), and with a recorded yes (V08).
func pythonRequireHonestRebuilds(t *testing.T, workingDirectory string, environment []string) {
	t.Helper()

	environmentDirectory := filepath.Join(workingDirectory, "exports", "crewai", ".venv")
	pythonWriteConfig(t, workingDirectory, `{"schema_version":1,"framework":"crewai","answers":[],"decisions":[]}`)
	for _, broken := range []struct{ path, wantReason string }{
		{path: filepath.Join("packages", "mcp"), wantReason: "mcp cannot be imported"},
		{path: "forge-ready.txt", wantReason: "never finished"},
	} {
		if err := os.RemoveAll(filepath.Join(environmentDirectory, broken.path)); err != nil {
			t.Fatal(err)
		}
		output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")
		if exitCode != 7 || !strings.Contains(errorOutput, broken.wantReason) || strings.Contains(output, "load check passed") {
			t.Errorf("without %s: exit = %d, stdout = %s, stderr = %s; want 7 and %q", broken.path, exitCode, output, errorOutput, broken.wantReason)
		}
		// The approval of the finished build stays in the history, but the phase is open again: verify may not start.
		if _, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "verify"); exitCode != 5 {
			t.Errorf("without %s: verify exit = %d, stderr = %s; want 5, build has not passed", broken.path, exitCode, errorOutput)
		}
	}

	pythonWriteConfig(t, workingDirectory, pythonYesConfig)
	forcedPython := pythonFakeProgram(t, t.TempDir(), "python3.15", `echo "Python 3.15.0"`)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, append(environment, "FORGE_PYTHON_COMMAND="+forcedPython), "build")
	if exitCode != 9 || !strings.Contains(errorOutput, "FORGE_PYTHON_COMMAND") {
		t.Errorf("exit = %d, stderr = %s; want 9 and FORGE_PYTHON_COMMAND named", exitCode, errorOutput)
	}

	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")
	if exitCode != 0 || !strings.Contains(output, "load check passed") {
		t.Errorf("exit = %d, stdout = %s, stderr = %s; want the packages installed again", exitCode, output, errorOutput)
	}
}

// V04: plain Python whose workflow uses a connector needs the MCP client, so its build follows the same rule: without a
// yes it is built, not run, and the gate stays open.
func TestBuildForPlainPythonWithPackagesWithoutTheYesStaysOpen(t *testing.T) {
	waveSixRequireNode(t)
	fakeBin := pythonFakeInstaller(t)
	workingDirectory, environment := pythonSignedProjectWithScript(t, "python", pythonBuildScript(t))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	gapsAnswers := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", gapsAnswers)
	designAnswers := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--answers", designAnswers)
	waveSixWriteFixtures(t, workingDirectory)
	environment = append(environment, "PATH="+fakeBin)

	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")

	if exitCode != 7 || !strings.Contains(errorOutput, `{"id":"python_environment.python","values":["yes"]}`) || strings.Contains(output, "load check passed") {
		t.Fatalf("exit = %d, stdout = %s, stderr = %s; want 7 and how to allow the install", exitCode, output, errorOutput)
	}
	if waveSixGateIsApproved(t, workingDirectory, environment, "build_compiled") {
		t.Errorf("the gate must stay open")
	}
}

// Slice 17 blocker: a plain Python product's simulate run goes through main.py --simulate and writes a summary the
// Go simulation service accepts.
func TestSimulatePlainPythonProductRunsThroughMainPy(t *testing.T) {
	waveSixRequireNode(t)
	fakeBin := pythonFakeInstaller(t)
	workingDirectory, environment := pythonSignedProjectWithScript(t, "python", pythonBuildScript(t))
	environment = append(environment, "PATH="+fakeBin)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	gapsAnswers := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", gapsAnswers)
	designAnswers := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--answers", designAnswers)
	waveSixWriteFixtures(t, workingDirectory)
	pythonWriteConfig(t, workingDirectory, `{"schema_version":1,"framework":"python","answers":[],"decisions":[{"id":"python_environment.python","values":["yes"]}]}`)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "build")
	waveSixSeedVerifyPassed(t, workingDirectory)

	_, runID := waveSixSimulate(t, workingDirectory, environment)

	summaryBytes, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "sim", runID, "summary.json"))
	if err != nil {
		t.Fatalf("summary.json was not written by main.py --simulate: %v", err)
	}
	var summary struct {
		Status string `json:"status"`
		Fires  struct {
			Planned   int `json:"planned"`
			Succeeded int `json:"succeeded"`
		} `json:"fires"`
	}
	if err := json.Unmarshal(summaryBytes, &summary); err != nil {
		t.Fatalf("summary.json is not JSON: %v", err)
	}
	if summary.Status != "completed" || summary.Fires.Planned == 0 || summary.Fires.Succeeded != summary.Fires.Planned {
		t.Errorf("summary = %+v; want completed with every planned fire succeeded", summary)
	}
}
