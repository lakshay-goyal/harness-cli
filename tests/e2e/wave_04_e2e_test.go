//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// waveFourGoal matches no recipe keyword and no use-policy phrase (S36 D12).
const waveFourGoal = "Summarise the Berlin weather forecast for me every morning"

// waveFourClassifierOutput is the classifier answer inside waveFourCoreScript.
const waveFourClassifierOutput = `{ "decision": "allow", "category": "none", "regulated_domain": "none", "reasons": ["A personal weather summary."] }`

// waveFourCoreScript is the scripted core of S36 section 4.3 (max_uses 0, so sign can re-run the classifier).
const waveFourCoreScript = `{
  "schema_version": 1,
  "core": [
    { "profile": "interviewer", "prompt_contains": "Classify this automation request.",
      "result": { "session_id": "sess-policy-1", "final_text": "allow",
        "structured_output": ` + waveFourClassifierOutput + `,
        "stop_reason": "completed", "num_turns": 1,
        "usage": { "model": "", "input_tokens": 100, "output_tokens": 20, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0002 } } },
    { "profile": "interviewer", "prompt_contains": "Task: propose_questions.",
      "result": { "session_id": "sess-intake-1", "final_text": "no prefills",
        "structured_output": { "prefills": [], "questions": [] },
        "stop_reason": "completed", "num_turns": 1,
        "usage": { "model": "", "input_tokens": 300, "output_tokens": 30, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0004 } } },
    { "profile": "interviewer", "prompt_contains": "Task: list_criteria_quotes.",
      "result": { "session_id": "sess-intake-quotes", "final_text": "requested quotes",
        "structured_output": { "quotes": [
          { "ask": "write a short weather summary every morning", "quote": "Summarise the Berlin weather forecast for me every morning" } ] },
        "stop_reason": "completed", "num_turns": 1,
        "usage": { "model": "", "input_tokens": 200, "output_tokens": 25, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0003 } } },
    { "profile": "interviewer", "prompt_contains": "Task: draft_criteria.",
      "result": { "session_id": "sess-intake-2", "final_text": "two criteria",
        "structured_output": { "criteria": [
          { "id": "SC1", "text": "At most 1 weather summary is written per day", "check": "deterministic", "evidence": "every morning" },
          { "id": "SC2", "text": "The summary is written in the owner time zone", "check": "simulated-clock", "evidence": "every morning" } ] },
        "stop_reason": "completed", "num_turns": 1,
        "usage": { "model": "", "input_tokens": 300, "output_tokens": 60, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0005 } } }
  ],
  "judge": []
}`

// waveFourMalformedClassifierScript answers the classifier with {"decision":"allow"} only.
var waveFourMalformedClassifierScript = strings.Replace(waveFourCoreScript, waveFourClassifierOutput, `{"decision":"allow"}`, 1)

// waveFourFullAnswers answers every required slot; owner_timezone and inputs fall back to defaults.
const waveFourFullAnswers = `{ "schema_version": 1, "answers": {
  "autonomy": "L1", "irreversible_actions": "create a Notion page", "accounts": "Notion",
  "schedule": "daily 07:00", "outputs": "a page in my Notion workspace", "budget": "$5 per month",
  "failure_notify": "forge status", "constraints": "Use only public weather data" } }`

// waveFourAnswersWithoutAccounts is waveFourFullAnswers without the accounts answer.
const waveFourAnswersWithoutAccounts = `{ "schema_version": 1, "answers": {
  "autonomy": "L1", "irreversible_actions": "create a Notion page",
  "schedule": "daily 07:00", "outputs": "a page in my Notion workspace", "budget": "$5 per month",
  "failure_notify": "forge status", "constraints": "Use only public weather data" } }`

// waveFourUseDefaultsAnswers holds only the slots that --use-defaults still asks.
const waveFourUseDefaultsAnswers = `{ "schema_version": 1, "answers": {
  "accounts": "Notion", "schedule": "daily 07:00", "outputs": "a page in my Notion workspace", "budget": "$5 per month" } }`

// waveFourFakeNodeTemplate is the fake Node of S36 section 4.3; %d is the node count, %s the spec hash.
const waveFourFakeNodeTemplate = `#!/bin/sh
if [ "$1" = "--version" ]; then echo "v22.18.0"; exit 0; fi
if [ "$1" = "src/main.ts" ] && [ "$2" = "--check" ]; then
  echo '{"ok":true,"nodes":%d,"spec_hash":"%s"}'; exit 0
fi
echo "fake node: unexpected arguments: $*" >&2; exit 64
`

// scriptedWaveFourEnvironment writes scriptJSON to <dir>/core_script.json and returns the scripted environment.
func scriptedWaveFourEnvironment(t *testing.T, workingDirectory string, scriptJSON string) []string {
	t.Helper()

	scriptPath := filepath.Join(workingDirectory, "core_script.json")
	if err := os.WriteFile(scriptPath, []byte(scriptJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	return forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_CORE=scripted",
		"FORGE_CORE_SCRIPT="+scriptPath, "FORGE_JUDGE=scripted")
}

// waveFourWriteAnswers writes an answer file in the working directory and returns its path.
func waveFourWriteAnswers(t *testing.T, workingDirectory string, answersJSON string) string {
	t.Helper()

	answersPath := filepath.Join(workingDirectory, "answers.json")
	if err := os.WriteFile(answersPath, []byte(answersJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	return answersPath
}

// waveFourRequireNoIntent fails the test when .forge/intent.yaml exists.
func waveFourRequireNoIntent(t *testing.T, workingDirectory string) {
	t.Helper()

	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "intent.yaml")); err == nil {
		t.Errorf("expected no .forge/intent.yaml, but it exists")
	}
}

// waveFourInit runs forge init in the working directory and fails the test unless it exits 0.
func waveFourInit(t *testing.T, workingDirectory string, environment []string) {
	t.Helper()

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "init", "demo", "--goal", waveFourGoal)
	if exitCode != 0 {
		t.Fatalf("forge init exited %d: %s", exitCode, errorOutput)
	}
}

// waveFourLoggedInInit is waveFourInit plus a saved OpenRouter key, as after forge login (ADR 0008).
func waveFourLoggedInInit(t *testing.T, workingDirectory string, environment []string) {
	t.Helper()

	waveFourInit(t, workingDirectory, environment)
	saveE2EOpenRouterKey(t, workingDirectory)
}

// waveFourIntakeDraft makes a new folder, runs init and a complete intake, and returns folder and environment.
func waveFourIntakeDraft(t *testing.T) (string, []string) {
	t.Helper()

	workingDirectory := t.TempDir()
	environment := scriptedWaveFourEnvironment(t, workingDirectory, waveFourCoreScript)
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)
	if exitCode != 0 {
		t.Fatalf("forge intake exited %d: %s", exitCode, errorOutput)
	}
	return workingDirectory, environment
}

// waveFourFindIntentAssumption loads .forge/intent.yaml through the real intent repository.
func waveFourFindIntentAssumption(t *testing.T, workingDirectory string, slot string) (string, bool) {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	intent, err := intakerepositories.NewIntentRepository(forgeFileStore).FindIntent()
	if err != nil {
		t.Fatalf("could not read the saved intent: %v", err)
	}
	for _, assumption := range intent.Assumptions {
		if assumption.Slot == slot {
			return assumption.Value + "|" + strconv.FormatBool(assumption.Assumed), true
		}
	}
	return "", false
}

// S36 T05 (R04): intake with a full answer file writes the draft with two assumed slots.
func TestIntakeWithAnswerFileWritesDraft(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := scriptedWaveFourEnvironment(t, workingDirectory, waveFourCoreScript)
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d: %s", exitCode, errorOutput)
	}
	if !strings.HasPrefix(standardOutput, "intent draft saved to .forge/intent.yaml") {
		t.Errorf("unexpected first line:\n%s", standardOutput)
	}
	if !strings.Contains(standardOutput, "recipe: none") {
		t.Errorf("expected recipe: none:\n%s", standardOutput)
	}
	assumedLine := ""
	for _, line := range strings.Split(standardOutput, "\n") {
		if strings.Contains(line, "assumed (defaults):") {
			assumedLine = line
		}
	}
	if !strings.Contains(assumedLine, "owner_timezone") || !strings.Contains(assumedLine, "inputs") {
		t.Errorf("expected an assumed line naming owner_timezone and inputs, got %q", assumedLine)
	}
	for _, slot := range []string{"owner_timezone", "inputs"} {
		value, found := waveFourFindIntentAssumption(t, workingDirectory, slot)
		if !found || !strings.HasSuffix(value, "|true") {
			t.Errorf("expected assumption %s with assumed true, got %q (found %v)", slot, value, found)
		}
	}
	intent, err := intakerepositories.NewIntentRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))).FindIntent()
	if err != nil {
		t.Fatal(err)
	}
	if len(intent.SuccessCriteria) != 2 {
		t.Errorf("expected 2 criteria, got %d", len(intent.SuccessCriteria))
	}
	for _, criterion := range intent.SuccessCriteria {
		if criterion.Origin != intakemodels.CriterionOriginUser || criterion.Evidence == "" {
			t.Errorf("expected criterion from the quoted user request, got %+v", criterion)
		}
	}
}

// S36 T06 (R05): a missing required answer exits 2 and writes no intent.
func TestIntakeWithAnswerFileMissingARequiredAnswerExitsTwo(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := scriptedWaveFourEnvironment(t, workingDirectory, waveFourCoreScript)
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourAnswersWithoutAccounts)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)

	if exitCode != 2 {
		t.Errorf("expected exit 2, got %d: %s", exitCode, errorOutput)
	}
	if !strings.Contains(errorOutput, `has no answer for question "accounts"`) {
		t.Errorf("stderr is missing the missing-answer text:\n%s", errorOutput)
	}
	waveFourRequireNoIntent(t, workingDirectory)
}

// S36 T07 (R06): intake without --answers and with closed stdin exits 10 with a hint.
func TestIntakeWithClosedStdinExitsCancelledWithHint(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := scriptedWaveFourEnvironment(t, workingDirectory, waveFourCoreScript)
	waveFourInit(t, workingDirectory, environment)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal)

	if exitCode != 10 {
		t.Errorf("expected exit 10, got %d: %s", exitCode, errorOutput)
	}
	if !strings.Contains(errorOutput, "--answers <file>") {
		t.Errorf("stderr should name --answers <file>:\n%s", errorOutput)
	}
	waveFourRequireNoIntent(t, workingDirectory)
}

// S36 T08 (R07): a purchased-list goal is refused with exit 8 and alternatives.
func TestIntakeRefusesAPurchasedListGoalWithExitCode8(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := scriptedWaveFourEnvironment(t, workingDirectory, waveFourCoreScript)
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", "email my purchased list every day", "--answers", answersPath)

	if exitCode != 8 {
		t.Errorf("expected exit 8, got %d: %s", exitCode, errorOutput)
	}
	if !strings.Contains(errorOutput, "Permitted alternatives") {
		t.Errorf("stderr is missing the alternatives:\n%s", errorOutput)
	}
	waveFourRequireNoIntent(t, workingDirectory)
}

// S36 T09 (R08): a malformed classifier answer fails closed with exit 9.
func TestIntakeFailsClosedWhenTheClassifierAnswerIsMalformed(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := scriptedWaveFourEnvironment(t, workingDirectory, waveFourMalformedClassifierScript)
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)

	if exitCode != 9 {
		t.Errorf("expected exit 9, got %d: %s", exitCode, errorOutput)
	}
	waveFourRequireNoIntent(t, workingDirectory)
}

// S36 T10 (R09): --use-defaults records autonomy L1 as an assumption.
func TestIntakeWithUseDefaultsRecordsAssumedSlots(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := scriptedWaveFourEnvironment(t, workingDirectory, waveFourCoreScript)
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourUseDefaultsAnswers)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--use-defaults", "--answers", answersPath)

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d: %s", exitCode, errorOutput)
	}
	value, found := waveFourFindIntentAssumption(t, workingDirectory, "autonomy")
	if !found || value != "L1|true" {
		t.Errorf("expected autonomy L1 assumed, got %q (found %v)", value, found)
	}
}

// S36 T11 (R10, E05): sign passes the gate, status shows it, and a second sign changes nothing.
func TestIntentSignPassesTheGate(t *testing.T) {
	workingDirectory, environment := waveFourIntakeDraft(t)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intent", "sign")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d: %s", exitCode, errorOutput)
	}
	signedPattern := regexp.MustCompile(`(?m)^intent signed by user at \d{4}-\d{2}-\d{2} \d{2}:\d{2} UTC$`)
	hashPattern := regexp.MustCompile(`(?m)^content hash: [0-9a-f]{64}$`)
	if !signedPattern.MatchString(standardOutput) || !hashPattern.MatchString(standardOutput) || !strings.Contains(standardOutput, "gate intent_signed: approved") {
		t.Errorf("unexpected sign output:\n%s", standardOutput)
	}
	statusOutput, _, statusExit := runForgeWithEnvironment(t, workingDirectory, environment, "status", "--json")
	if statusExit != 0 {
		t.Fatalf("status exited %d", statusExit)
	}
	var status struct {
		Phases []struct {
			Phase          string `json:"phase"`
			Status         string `json:"status"`
			LatestDecision string `json:"latest_decision"`
		} `json:"phases"`
	}
	if err := json.Unmarshal([]byte(statusOutput), &status); err != nil {
		t.Fatalf("status --json is not JSON: %v\n%s", err, statusOutput)
	}
	intakePassed := false
	for _, phase := range status.Phases {
		if phase.Phase == "intake" && phase.Status == "passed" && phase.LatestDecision == "approved by user" {
			intakePassed = true
		}
	}
	if !intakePassed {
		t.Errorf("expected intake passed with approved by user:\n%s", statusOutput)
	}

	bytesBefore := readForgeFile(t, workingDirectory, "intent.yaml")
	_, secondError, secondExit := runForgeWithEnvironment(t, workingDirectory, environment, "intent", "sign")
	if secondExit != 0 {
		t.Errorf("second sign expected exit 0, got %d: %s", secondExit, secondError)
	}
	if !bytes.Equal(readForgeFile(t, workingDirectory, "intent.yaml"), bytesBefore) {
		t.Error("second sign changed intent.yaml")
	}
}

// waveFourCompileSetup runs init, then writes the x-posting spec and the job-search intent.
func waveFourCompileSetup(t *testing.T, workingDirectory string, extraVariables ...string) []string {
	t.Helper()

	environment := forgeEnvironment(workingDirectory, append([]string{"FORGE_PROJECT_DIR=" + workingDirectory}, extraVariables...)...)
	waveFourInit(t, workingDirectory, environment)
	writeForgeFile(t, workingDirectory, "spec.yaml", testutil.SpecTestdata(t, "x_posting_valid.yaml"))
	writeForgeFile(t, workingDirectory, "intent.yaml", []byte(testutil.JobSearchIntentYAML))
	return environment
}

// waveFourWriteFakeNode computes the spec hash and node count and writes <dir>/fake-node.
func waveFourWriteFakeNode(t *testing.T, workingDirectory string) string {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	specRepository := designrepositories.NewSpecRepository(forgeFileStore)
	spec, err := specRepository.FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not read the spec: %v", err)
	}
	specHash, err := design.NewSpecService(specRepository, testutil.DiscardLogger()).SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	fakeNodePath := filepath.Join(workingDirectory, "fake-node")
	script := fmt.Sprintf(waveFourFakeNodeTemplate, len(spec.Nodes), specHash)
	if err := os.WriteFile(fakeNodePath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return fakeNodePath
}

// S36 T12 (R11): compile on the x-posting spec writes the runtime and a workflow that exports simulationWorkflow.
func TestUserCanCompileTheXPostingSpec(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFourCompileSetup(t, workingDirectory)
	fakeNodePath := waveFourWriteFakeNode(t, workingDirectory)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_NODE_COMMAND="+fakeNodePath)
	specFile, err := designrepositories.NewSpecRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))).FindSpec("spec.yaml")
	if err != nil {
		t.Fatal(err)
	}

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "compile")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d: %s", exitCode, errorOutput)
	}
	checkLine := fmt.Sprintf("check:  node v22.18.0 loaded src/main.ts (%d nodes)", len(specFile.Nodes))
	if !strings.HasPrefix(standardOutput, "Compiled spec ") || !strings.Contains(standardOutput, " to typescript in ") || !strings.Contains(standardOutput, checkLine) {
		t.Errorf("unexpected compile summary:\n%s", standardOutput)
	}
	for _, name := range []string{"clock", "cron", "retry", "errors", "llm_client"} {
		if _, err := os.Stat(filepath.Join(workingDirectory, "src", "runtime", name+".ts")); err != nil {
			t.Errorf("missing runtime file %s.ts: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, "src", "runtime", "sim", "run_simulation.ts")); err != nil {
		t.Errorf("missing run_simulation.ts: %v", err)
	}
	walkError := filepath.WalkDir(filepath.Join(workingDirectory, "src", "runtime"), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".test.ts") {
			t.Errorf("unexpected test file in compiled runtime: %s", path)
		}
		return err
	})
	if walkError != nil {
		t.Errorf("could not walk src/runtime: %v", walkError)
	}
	workflowSource, err := os.ReadFile(filepath.Join(workingDirectory, "src", "workflow.ts"))
	if err != nil || !strings.Contains(string(workflowSource), "simulationWorkflow") {
		t.Errorf("src/workflow.ts must export simulationWorkflow (error %v)", err)
	}
}

// S36 T13 (R12): compile with a missing Node exits 9 and creates no src folder.
func TestCompileWithoutNodeExitsNine(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFourCompileSetup(t, workingDirectory, "FORGE_NODE_COMMAND=/nonexistent/node")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "compile")

	if exitCode != 9 {
		t.Errorf("expected exit 9, got %d: %s", exitCode, errorOutput)
	}
	if strings.TrimSpace(errorOutput) == "" {
		t.Error("expected a message on stderr")
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, "src")); err == nil {
		t.Error("src folder must not exist")
	}
}

// S36 T14 (R13): the compiled project runs the simulation harness with real Node. It has no fixtures, so every run
// fails, and since feature 012 slice 3 (S06 Part 2) such a simulation says "failed" and exits 4.
func TestCompiledProjectRunsTheSimulationHarness(t *testing.T) {
	output, nodeError := exec.CommandContext(t.Context(), "node", "--version").Output()
	if nodeError != nil || !waveTwoVersionIsAtLeast(string(output), 22, 18) {
		t.Skip("node >= 22.18 not available")
	}
	workingDirectory := t.TempDir()
	environment := waveFourCompileSetup(t, workingDirectory)
	spec, err := designrepositories.NewSpecRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))).FindSpec("spec.yaml")
	if err != nil {
		t.Fatal(err)
	}

	_, compileError, compileExit := runForgeWithEnvironment(t, workingDirectory, environment, "compile")
	if compileExit != 0 {
		t.Fatalf("compile exited %d: %s", compileExit, compileError)
	}
	simulation := exec.CommandContext(t.Context(), "node", "src/main.ts", "--simulate", "--window", "7d", "--start", "2026-11-30T00:00:00Z", "--seed", "42")
	simulation.Dir = workingDirectory
	simulation.Env = environment
	simulationOutput, simulationError := simulation.CombinedOutput()
	var runsFailedError *exec.ExitError
	if !errors.As(simulationError, &runsFailedError) || runsFailedError.ExitCode() != 4 {
		t.Fatalf("expected exit 4, got %v\n%s", simulationError, simulationOutput)
	}

	completion := regexp.MustCompile(`(?m)^simulation (run-\d{8}T\d{6}-[0-9a-f]{6}) failed: (\d+) fires, \d+ succeeded, \d+ failed, \d+ ledger entries in \.forge/sim/run-`).FindStringSubmatch(string(simulationOutput))
	if completion == nil {
		t.Fatalf("no result line in:\n%s", simulationOutput)
	}
	fires, _ := strconv.Atoi(completion[2])
	if fires < 1 {
		t.Errorf("expected at least one fire, got %d", fires)
	}
	runDirectory := filepath.Join(workingDirectory, ".forge", "sim", completion[1])
	transcript, err := os.ReadFile(filepath.Join(runDirectory, "transcript.jsonl"))
	if err != nil {
		t.Fatalf("missing transcript.jsonl: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(transcript)), "\n")
	var first, last struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatal(err)
	}
	version, _ := first.Data["workflow_version"].(string)
	if first.Type != "simulation_started" || first.Data["workflow"] != spec.ID || !strings.HasPrefix(version, "spec-") {
		t.Errorf("unexpected first event: %s", lines[0])
	}
	if last.Type != "simulation_finished" || last.Data["status"] != "failed" {
		t.Errorf("unexpected last event: %s", lines[len(lines)-1])
	}
	if _, err := os.Stat(filepath.Join(runDirectory, "summary.json")); err != nil {
		t.Errorf("missing summary.json: %v", err)
	}

	withoutWindow := exec.CommandContext(t.Context(), "node", "src/main.ts", "--simulate", "--start", "2026-11-30T00:00:00Z", "--seed", "42")
	withoutWindow.Dir = workingDirectory
	withoutWindow.Env = environment
	err = withoutWindow.Run()
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) || exitError.ExitCode() != 2 {
		t.Errorf("expected exit 2 without --window, got %v", err)
	}
}

// S36 T16 (R15): an unknown FORGE_CORE keeps version working and makes intake exit 2 naming the setting.
func TestIntakeWithAnUnknownCoreExitsTwoNamingTheSetting(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_CORE=nope")
	_, versionError, versionExit := runForgeWithEnvironment(t, workingDirectory, environment, "version")
	if versionExit != 0 {
		t.Fatalf("version exited %d: %s", versionExit, versionError)
	}
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)

	if exitCode != 2 {
		t.Errorf("expected exit 2, got %d: %s", exitCode, errorOutput)
	}
	if !strings.Contains(errorOutput, "FORGE_CORE") {
		t.Errorf("stderr should name FORGE_CORE:\n%s", errorOutput)
	}
	waveFourRequireNoIntent(t, workingDirectory)
}

// S36 T17 (R16): sidecar-ts with an empty sidecar home starts status fine and fails intake with exit 9.
func TestIntakeWithAMissingSidecarHomeExitsNine(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_CORE=sidecar-ts", "FORGE_SIDECAR_HOME="+t.TempDir())
	waveFourLoggedInInit(t, workingDirectory, environment)
	_, statusError, statusExit := runForgeWithEnvironment(t, workingDirectory, environment, "status")
	if statusExit != 0 {
		t.Fatalf("status exited %d: %s", statusExit, statusError)
	}
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)

	if exitCode != 9 {
		t.Errorf("expected exit 9, got %d: %s", exitCode, errorOutput)
	}
	if !strings.Contains(errorOutput, "typescript/bin/forge-sidecar.mjs") {
		t.Errorf("stderr should name the sidecar entry file:\n%s", errorOutput)
	}
}
