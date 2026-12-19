//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// waveSixAnswersText answers every sample pass and the decision yes (S53 section 4.4).
func waveSixAnswersText(decision string) string {
	answers := map[string]string{"acceptance.decision": decision}
	for sampleNumber := 1; sampleNumber <= 7; sampleNumber++ {
		sampleID := fmt.Sprintf("S%02d", sampleNumber)
		answers["acceptance."+sampleID+".verdict"] = "pass"
		answers["acceptance."+sampleID+".reason"] = "looks right"
	}
	encoded, err := json.Marshal(map[string]any{"schema_version": 1, "answers": answers})
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

// waveSixSkipReason is the one skip reason of every row that runs generated TypeScript (R16).
const waveSixSkipReason = "node >= 22.18 not available"

// waveSixSimulationRunPattern finds the run id in "Simulation <id> · window ...".
var waveSixSimulationRunPattern = regexp.MustCompile(`Simulation (\S+) ·`)

// waveSixWaitingRunPattern finds the run id in "Run <id> waiting_approval".
var waveSixWaitingRunPattern = regexp.MustCompile(`Run (\S+) waiting_approval`)

// waveSixRequireNode is the one skip helper of every R16 row (T06): it skips with the exact reason of the spec.
func waveSixRequireNode(t *testing.T) {
	t.Helper()

	waveFiveNodeIsReady(t) // skips with waveSixSkipReason; the string is checked by TestWaveSixSkipReasonIsTheSpecWording
}

// waveSixBodyNodes lists the x-posting nodes that have a body, with their kind and body text.
var waveSixBodyNodes = []struct{ id, kind, bodyTS string }{
	{"draft", "llm", "export function buildPrompt(promptText: string, inputs: Record<string, unknown>): string {\n" +
		"  return `${promptText.trimEnd()}\\n\\n<<<FORGE_INPUT_DATA\\n${JSON.stringify(inputs, null, 2)}\\nFORGE_INPUT_DATA>>>\\n`;\n}\n"},
	{"guard", "check", waveSixGuardBodyTS},
}

// waveSixGuardBodyTS is the guard body: it catches the three known-bad inputs of the guard's verify.mutants
// (a row already posted, a link on the never-resolving .invalid domain, a banned word) and passes everything else.
// S39 generates a mutant test that must see each of them caught, so a guard that passes everything fails L1.
const waveSixGuardBodyTS = "export async function body(inputs: Record<string, unknown>, context: unknown): Promise<unknown> {\n" +
	"  const draft = (inputs.draft ?? {}) as Record<string, unknown>;\n" +
	"  const row = (inputs.row ?? {}) as Record<string, unknown>;\n" +
	"  const text = String(draft.text ?? \"\");\n" +
	"  const link = String(draft.link ?? \"\");\n" +
	"  const failures: string[] = [];\n" +
	"  if (row.status === \"posted\") {\n    failures.push(\"no_duplicate_last_30d\");\n  }\n" +
	"  if (link.includes(\".invalid\")) {\n    failures.push(\"links_resolve_200\");\n  }\n" +
	"  if (text.toLowerCase().includes(\"banned\")) {\n    failures.push(\"banned_terms\");\n  }\n" +
	"  return { passed: failures.length === 0, failures };\n}\n"

// waveSixGuardMutants are the known-bad guard inputs named in the x-posting spec's verify.mutants.
var waveSixGuardMutants = map[string]map[string]any{
	"duplicate_post": {"draft": map[string]any{"text": "Fixture post"}, "row": map[string]any{"row_id": "row-1", "text": "Fixture post", "status": "posted", "scheduled_for": "2026-01-01T09:00:00Z"}},
	"dead_link":      {"draft": map[string]any{"text": "Read this", "link": "https://dead.invalid/post"}, "row": map[string]any{"row_id": "row-2", "text": "Read this", "status": "queued", "scheduled_for": "2026-01-01T09:00:00Z"}},
	"banned_term":    {"draft": map[string]any{"text": "A banned word"}, "row": map[string]any{"row_id": "row-3", "text": "A banned word", "status": "queued", "scheduled_for": "2026-01-01T09:00:00Z"}},
}

// waveSixBuildScript returns the design script with one builder entry per body node appended to "core" (S53 section 4.4).
func waveSixBuildScript(t *testing.T) string {
	t.Helper()

	var script map[string]any
	if err := json.Unmarshal([]byte(waveFiveBuildDesignScript(t, false)), &script); err != nil {
		t.Fatalf("could not decode the design script: %v", err)
	}
	coreEntries := script["core"].([]any)
	buildableSpec := waveSixBuildableSpec(t)
	for _, coreEntry := range coreEntries {
		result := coreEntry.(map[string]any)["result"].(map[string]any)
		proposal, isProposal := result["structured_output"].(map[string]any)
		if isProposal && proposal["spec"] != nil {
			proposal["spec"] = buildableSpec
		}
	}
	for _, node := range waveSixBodyNodes {
		promptText := ""
		if node.kind == "llm" {
			promptText = "Write one post of at most 280 characters in the brand voice.\n"
		}
		entry := waveFiveCoreEntry("builder", fmt.Sprintf("TASK: small_function: write one function with a sample input and output for node %s", node.id),
			"body written", "sess-build-"+node.id, map[string]any{
				"node_id": node.id, "body_ts": node.bodyTS, "prompt_md": promptText, "notes": "e2e fixture",
				"plan": map[string]any{
					"plan":      []any{map[string]any{"step": "implement", "serves": []string{"R1", "R2", "R3"}, "because": "writes the one function"}},
					"conflicts": []any{}, "missing": []any{},
				},
			})
		entry["max_uses"] = 1
		coreEntries = append(coreEntries, entry)
	}
	script["core"] = coreEntries
	encoded, err := json.Marshal(script)
	if err != nil {
		t.Fatalf("could not encode the script: %v", err)
	}
	return string(encoded)
}

// waveSixBuildableSpec is the x-posting fixture with the next_post verify block in the forms S39 supports
// (orchestrator decision on S53): the "<= now()" assert is dropped and the calendar.csv path becomes the bare
// fixture name "calendar". S05 and S39 stay as written; only the wave-6 journey uses this copy.
func waveSixBuildableSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()

	spec := waveFiveFixtureSpec(t, false)
	for nodeIndex := range spec.Nodes {
		node := &spec.Nodes[nodeIndex]
		if node.ID == "next_post" || node.ID == "draft" {
			node.Retry = waveSixReadRetryPolicy()
		}
		if node.ID == "next_post" {
			node.Verify.Assert = []string{"out.status == 'queued'"}
			node.Verify.Fixtures = []string{waveSixCalendarFixtureName}
		}
	}
	// A failed fire must name a notify connector, so the failures_notified assertion is decidable (decision C).
	spec.OnError = &designmodels.SpecErrorPolicy{Notify: waveSixNotifyTarget}
	return spec
}

// waveSixNotifyTarget is the failure notification target of the buildable copy: connector "slack", channel #ops.
const waveSixNotifyTarget = "slack:#ops"

// waveSixReadRetryPolicy is the retry policy the buildable copy gives next_post and draft (orchestrator decision C on
// S53): an injected 429 or timeout on a read or an LLM call is retried the way a real workflow would, honouring
// Retry-After, instead of failing the fire on the first fault.
func waveSixReadRetryPolicy() *designmodels.RetryPolicy {
	return &designmodels.RetryPolicy{On: []string{"429", "5xx", "timeout"}, Max: 3,
		Backoff: designmodels.RetryBackoffExponential, RespectRetryAfter: true}
}

// waveSixCalendarFixtureName is the bare fixture name that replaces tests/fixtures/calendar.csv.
const waveSixCalendarFixtureName = "calendar"

// waveSixWriteFixtures writes the recorded LLM answers, the one calendar row the simulation reads (D09) and the
// next_post recording that S39's generated L1 test reads.
func waveSixWriteFixtures(t *testing.T, workingDirectory string) {
	t.Helper()

	llmResponses := []map[string]any{}
	for index := 1; index <= 20; index++ {
		postText := fmt.Sprintf("Fixture post number %02d%s", index, strings.Repeat("!", waveSixPostPadding(index)))
		llmResponses = append(llmResponses, map[string]any{
			"text": "post", "json": map[string]any{"text": postText, "link": fmt.Sprintf("https://example.com/posts/%02d", index)},
			"model": "fixture", "stopReason": "end_turn", "inputTokens": 10, "outputTokens": 10})
	}
	connectorFixtures := map[string]any{"schema_version": 1, "connector": "google-sheets", "calls": []any{
		map[string]any{"operation": "read_rows", "repeat": true, "result": map[string]any{
			"row_id": "row-1", "text": "Hello", "status": "queued", "scheduled_for": "2026-01-01T09:00:00Z"}},
	}}
	// The next_post recording is the one S39 generates an L1 test for (bare name "calendar", orchestrator decision).
	calendarRecording := filepath.Join("next_post", "recorded", waveSixCalendarFixtureName+".json")
	fixtureFiles := map[string]any{"llm_responses.json": llmResponses, "connector_responses.json": waveSixSimulationCalendar(),
		calendarRecording: connectorFixtures}
	// Filled guard mutants: S39 keeps a fixture that exists, so its generated mutant test reads these inputs.
	for mutantName, inputs := range waveSixGuardMutants {
		fixtureFiles[filepath.Join("guard", "mutants", mutantName+".json")] = map[string]any{
			"schema_version": 1, "node_id": "guard", "name": mutantName, "inputs": inputs}
	}
	// Filled guard good example: the new L0-14 rule asks for one, and Python shared cases need its inputs.
	fixtureFiles[filepath.Join("guard", "cases", "good_example.json")] = map[string]any{
		"schema_version": 1, "node_id": "guard", "name": "good_example", "origin": "generated",
		"inputs": map[string]any{
			"draft": map[string]any{"text": "Fixture post", "link": "https://example.com/post"},
			"row":   map[string]any{"row_id": "row-1", "text": "Fixture post", "status": "queued", "scheduled_for": "2026-01-01T09:00:00Z"},
		},
		"expected": nil,
	}
	for fileName, content := range fixtureFiles {
		encoded, err := json.MarshalIndent(content, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		fixturePath := filepath.Join(workingDirectory, "tests", "fixtures", fileName)
		if err := os.MkdirAll(filepath.Dir(fixturePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fixturePath, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Recorded draft answers have distinct lengths (orchestrator decision D on S53). S35 shares one fixture LLM client per
// simulation, so fire N publishes answer N. With 15 posts the representatives are ledger positions 0, 3, 6, 9 and 12
// (seed 42), so the shortest answer is number 2 and the longest is number 14: the smallest-output and largest-output
// edges then pick two entries that are not representatives, and forge accept shows 5 + 2 = 7 samples.
const (
	waveSixShortestPostNumber  = 2
	waveSixLongestPostNumber   = 14
	waveSixLongestPostPadding  = 30 // longer than every other answer's padding (at most 20)
	waveSixShortestPostPadding = 0
)

// waveSixPostPadding is how many "!" answer number index gets: its own number, except the shortest and the longest.
func waveSixPostPadding(index int) int {
	if index == waveSixShortestPostNumber {
		return waveSixShortestPostPadding
	}
	if index == waveSixLongestPostNumber {
		return waveSixLongestPostPadding
	}
	return index
}

// waveSixCalendarRowCount is how many distinct queued rows the simulation's calendar holds: a 7-day window has 15
// fires, and each fire may run up to three attempts (two restarts after kills), so 45 rows never run out.
const waveSixCalendarRowCount = 45

// waveSixSimulationCalendar is the connector fixture the simulation reads: one queued calendar row per read_rows call,
// each used once. S35 shares one fixture connector across the fires of a simulation, so every fire reads the next row
// and publish gets a new idempotency key (orchestrator decision on S53, fix B).
func waveSixSimulationCalendar() map[string]any {
	calls := []any{}
	for rowNumber := 1; rowNumber <= waveSixCalendarRowCount; rowNumber++ {
		calls = append(calls, map[string]any{"operation": "read_rows", "result": map[string]any{
			"row_id": fmt.Sprintf("row-%d", rowNumber), "text": fmt.Sprintf("Queued post %d", rowNumber),
			"status": "queued", "scheduled_for": "2026-01-01T09:00:00Z"}})
	}
	return map[string]any{"schema_version": 1, "connector": "google-sheets", "calls": calls}
}

// waveSixPrepareBuiltXPostingProject seeds the project, runs gaps, decide, design (pick b) and build with the real binary.
// It skips without Node >= 22.18 and returns the environment it used.
func waveSixPrepareBuiltXPostingProject(t *testing.T, workingDirectory string) []string {
	t.Helper()

	waveSixRequireNode(t)
	environment := waveSixDesignedProject(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "build")
	return environment
}

// waveSixDesignedProject seeds the project and runs gaps, gaps decide and design (pick b); the script also holds the builder entries.
func waveSixDesignedProject(t *testing.T, workingDirectory string) []string {
	t.Helper()

	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveSixBuildScript(t))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	gapsAnswers := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", gapsAnswers)
	designAnswers := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", designAnswers)
	return environment
}

// waveSixSeedVerifyPassed passes the verify phase through PhaseService on <dir>/.forge (D07).
func waveSixSeedVerifyPassed(t *testing.T, workingDirectory string) {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	phaseService := shared.NewPhaseService(sharedrepositories.NewProjectRepository(forgeFileStore),
		sharedrepositories.NewAuditRepository(forgeFileStore), testutil.DiscardLogger(), time.Now)
	if err := phaseService.StartPhase(sharedmodels.PhaseVerify); err != nil {
		t.Fatalf("could not start verify: %v", err)
	}
	gate := sharedmodels.GateRecord{Gate: sharedmodels.GateVerifyThresholds, Decision: sharedmodels.GateDecisionApproved,
		DecidedBy: sharedmodels.GateDeciderVerifier, DecidedAt: time.Now().UTC()}
	if err := phaseService.RecordGate(gate); err != nil {
		t.Fatalf("could not record the verify gate: %v", err)
	}
	if err := phaseService.CompletePhase(sharedmodels.PhaseVerify); err != nil {
		t.Fatalf("could not complete verify: %v", err)
	}
}

// waveSixSimulate runs forge simulate with the given extra arguments and returns the output and the run id.
func waveSixSimulate(t *testing.T, workingDirectory string, environment []string, extraArguments ...string) (string, string) {
	t.Helper()

	arguments := append([]string{"simulate", "--window", "7d", "--seed", "42"}, extraArguments...)
	output := waveFiveRunExpecting(t, workingDirectory, environment, 0, arguments...)
	match := waveSixSimulationRunPattern.FindStringSubmatch(output)
	if match == nil {
		t.Fatalf("no run id in the simulate output:\n%s", output)
	}
	return output, match[1]
}

// waveSixSimulatedProject builds the project, passes verify and simulates; it returns the environment and the run id.
func waveSixSimulatedProject(t *testing.T, workingDirectory string) ([]string, string) {
	t.Helper()

	environment := waveSixPrepareBuiltXPostingProject(t, workingDirectory)
	waveSixSeedVerifyPassed(t, workingDirectory)
	_, runID := waveSixSimulate(t, workingDirectory, environment)
	return environment, runID
}

// waveSixAcceptedProject goes on to forge accept with every sample passed.
func waveSixAcceptedProject(t *testing.T, workingDirectory string) ([]string, string) {
	t.Helper()

	environment, runID := waveSixSimulatedProject(t, workingDirectory)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_answers.json", waveSixAnswersText("yes"))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", answersPath)
	return environment, runID
}

// waveSixGateIsApproved reports whether forge status --json lists the gate with decision approved.
func waveSixGateIsApproved(t *testing.T, workingDirectory string, environment []string, gateName string) bool {
	t.Helper()

	statusOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "status", "--json")
	var status struct {
		Gates []struct {
			Gate     string `json:"gate"`
			Decision string `json:"decision"`
		} `json:"gates"`
	}
	if err := json.Unmarshal([]byte(statusOutput), &status); err != nil {
		t.Fatalf("status --json is not JSON: %v", err)
	}
	for _, gate := range status.Gates {
		if gate.Gate == gateName && gate.Decision == "approved" {
			return true
		}
	}
	return false
}

// waveSixWriteForgeSubfolderFile writes <dir>/.forge/<relativePath>, creating the sub folder first.
func waveSixWriteForgeSubfolderFile(t *testing.T, workingDirectory string, relativePath string, content string) {
	t.Helper()

	fullPath := filepath.Join(workingDirectory, ".forge", relativePath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waveSixReadLines returns the non-empty lines of a project file.
func waveSixReadLines(t *testing.T, path string) []string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("could not read %s: %v", path, err)
	}
	lines := []string{}
	for _, line := range strings.Split(string(content), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// waveSixWriteFakeCrontab writes the fake crontab script of section 4.4 and returns its path and the stored table path.
func waveSixWriteFakeCrontab(t *testing.T) (string, string) {
	t.Helper()

	temporaryDirectory := t.TempDir()
	storedPath := filepath.Join(temporaryDirectory, "crontab.txt")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"-l\" ]; then\n" +
		"  if [ -f '" + storedPath + "' ]; then cat '" + storedPath + "'; exit 0; fi\n" +
		"  echo 'no crontab for user' >&2; exit 1\n" +
		"fi\n" +
		"if [ \"$1\" = \"-\" ]; then cat > '" + storedPath + "'; exit 0; fi\n" +
		"exit 2\n"
	scriptPath := filepath.Join(temporaryDirectory, "fake-crontab")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath, storedPath
}

// S53 T06 (R16, E35): the skip helper uses the exact reason of the spec, and every Node row goes through it.
func TestWaveSixSkipReasonIsTheSpecWording(t *testing.T) {
	if waveSixSkipReason != "node >= 22.18 not available" {
		t.Errorf("unexpected skip reason %q", waveSixSkipReason)
	}
	source, err := os.ReadFile("wave_05_e2e_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), `t.Skip("`+waveSixSkipReason+`")`) {
		t.Errorf("waveFiveNodeIsReady must skip with %q", waveSixSkipReason)
	}
}

// S53 T07 (R08): a narrowed write allowlist makes forge build exit 2 and write no file under src/ or prompts/.
func TestBuildRefusesNarrowedWriteAllowlist(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixDesignedProject(t, workingDirectory)
	narrowedProfile := "schema_version: 1\nname: builder\nmodel: claude-opus-5-5\nsystem_prompt_file: builder.md\nmode: build\n" +
		"allowed_tools: [Read, Glob, Grep, Write, Edit]\nwrite_allowlist:\n  - src/nodes/*/body.ts\n" +
		"read_denylist:\n  - .forge/judge/**\nmax_turns: 6\nmax_tool_calls: 4\ntoken_budget: 300000\nexternal_writes: capture\n"
	waveSixWriteForgeSubfolderFile(t, workingDirectory, filepath.Join("profiles", "builder.yaml"), narrowedProfile)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")

	if exitCode != 2 {
		t.Fatalf("expected exit 2, got %d: %s", exitCode, errorOutput)
	}
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, "src"))
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, "prompts"))
}

// S53 T08 (R06): forge build writes marked bodies and approves the build_compiled gate.
func TestBuildWithScriptedBuilderWritesBodiesAndApprovesGate(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixPrepareBuiltXPostingProject(t, workingDirectory)

	for _, node := range waveSixBodyNodes {
		body, err := os.ReadFile(filepath.Join(workingDirectory, "src", "nodes", node.id, "body.ts"))
		if err != nil {
			t.Fatalf("missing body of %s: %v", node.id, err)
		}
		firstLine := strings.SplitN(string(body), "\n", 2)[0]
		if !strings.HasPrefix(firstLine, "// forge:builder node="+node.id+" spec=") {
			t.Errorf("body of %s does not start with the marker: %q", node.id, firstLine)
		}
	}
	if !waveSixGateIsApproved(t, workingDirectory, environment, "build_compiled") {
		t.Error("expected gate build_compiled approved")
	}
}

// S53 T09 (R07, E27): a second build exits 0, marks every body reused and never calls the builder again.
func TestBuildRerunReusesBodies(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixPrepareBuiltXPostingProject(t, workingDirectory)

	output := waveFiveRunExpecting(t, workingDirectory, environment, 0, "build")

	for _, node := range waveSixBodyNodes {
		foundReused := false
		for _, line := range strings.Split(output, "\n") {
			if strings.Contains(line, node.id) && strings.Contains(line, "reused") {
				foundReused = true
			}
		}
		if !foundReused {
			t.Errorf("expected node %s marked reused in:\n%s", node.id, output)
		}
	}
}

// S53 T10 (R09, E37): a seven day simulation shows 15 weekday posts and a ledger of 15 simulate entries.
func TestSimulateCompiledXPostingWeekShowsFifteenWeekdayPosts(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixPrepareBuiltXPostingProject(t, workingDirectory)
	waveSixSeedVerifyPassed(t, workingDirectory)

	output, runID := waveSixSimulate(t, workingDirectory, environment)

	if count := strings.Count(output, "it would call"); count != 15 {
		t.Errorf("expected 15 'it would call' lines, got %d:\n%s", count, output)
	}
	if !strings.Contains(output, "0 on weekends") {
		t.Errorf("expected '0 on weekends' in:\n%s", output)
	}
	simulationDirectory := filepath.Join(workingDirectory, ".forge", "sim", runID)
	for _, fileName := range []string{"transcript.jsonl", "summary.json", "ledger.jsonl", "result.json"} {
		if _, err := os.Stat(filepath.Join(simulationDirectory, fileName)); err != nil {
			t.Errorf("missing %s: %v", fileName, err)
		}
	}
	ledgerLines := waveSixReadLines(t, filepath.Join(simulationDirectory, "ledger.jsonl"))
	if len(ledgerLines) != 15 {
		t.Fatalf("expected 15 ledger lines, got %d", len(ledgerLines))
	}
	if postCount := waveSixCountSimulatedPosts(t, ledgerLines); postCount != 15 {
		t.Errorf("expected 15 simulated x.create_post entries, got %d", postCount)
	}
}

// waveSixCountSimulatedPosts counts the ledger lines that are S27 simulated writes of x.create_post. S27's ledger entry
// has no mode field: sim/<run-id>/ledger.jsonl holds only writes the simulate-mode effect gate captured, so "entries with
// mode simulate" (R09) are the entries of this file that decode as S27 ledger entries (orchestrator decision on S53).
func waveSixCountSimulatedPosts(t *testing.T, ledgerLines []string) int {
	t.Helper()

	postCount := 0
	for _, line := range ledgerLines {
		var entry verifymodels.LedgerEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("ledger line is not an S27 ledger entry: %v: %s", err, line)
		}
		if entry.SchemaVersion != 1 || entry.Effects != "external_write" || entry.IdempotencyKey == "" {
			t.Errorf("expected a captured external write with a key, got %s", line)
		}
		if entry.Connector == "x" && entry.Operation == "create_post" {
			postCount++
		}
	}
	return postCount
}

// S53 T11 (R10, E38): a faulted simulation keeps the ledger free of duplicates and records a killed process.
func TestSimulateWithFaultsKeepsLedgerFreeOfDuplicates(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixPrepareBuiltXPostingProject(t, workingDirectory)
	waveSixSeedVerifyPassed(t, workingDirectory)

	output, runID := waveSixSimulate(t, workingDirectory, environment, "--faults")

	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "sim", "fault-plans", runID+".json")); err != nil {
		t.Errorf("missing fault plan: %v", err)
	}
	if !strings.Contains(output, "no_duplicate_effects") || !strings.Contains(output, "failures_notified") {
		t.Errorf("expected both assertions in:\n%s", output)
	}
	transcript := string(readForgeFile(t, workingDirectory, filepath.Join("sim", runID, "transcript.jsonl")))
	if !strings.Contains(transcript, "process_killed") {
		t.Error("expected a process_killed event in the transcript")
	}
}

// S53 T12 (R11): forge accept saves one label per sample and approves the simulation_accepted gate.
func TestAcceptAfterSimulationApprovesTheGate(t *testing.T) {
	workingDirectory := t.TempDir()

	environment, _ := waveSixAcceptedProject(t, workingDirectory)

	labelLines := waveSixReadLines(t, filepath.Join(workingDirectory, ".forge", "acceptance", "labels.jsonl"))
	if len(labelLines) != 7 {
		t.Errorf("expected 7 label lines, got %d", len(labelLines))
	}
	if !waveSixGateIsApproved(t, workingDirectory, environment, "simulation_accepted") {
		t.Error("expected gate simulation_accepted approved")
	}
}

// S53 T13 (R12, E39): a "no" decision exits 7, keeps the labels and blocks the simulate phase.
func TestAcceptRejectedBlocksTheSimulatePhase(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, runID := waveSixSimulatedProject(t, workingDirectory)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "reject_answers.json", waveSixAnswersText("no"))

	waveFiveRunExpecting(t, workingDirectory, environment, 7, "accept", "--run", runID, "--answers", answersPath)

	if len(waveSixReadLines(t, filepath.Join(workingDirectory, ".forge", "acceptance", "labels.jsonl"))) != 7 {
		t.Error("expected 7 saved labels")
	}
	status, _ := waveFiveReadStatus(t, workingDirectory, environment)
	for _, phase := range status.Phases {
		if phase.Phase == "simulate" && phase.Status != "blocked" {
			t.Errorf("expected phase simulate blocked, got %s", phase.Status)
		}
	}
}

// waveSixCanonicalReportJSON is the canonical test report (schema_version 1) encoded exactly the way the S21
// report repository's SaveReport writes it, so FindLatestReport reads it back (orchestrator decision on S53 T14).
func waveSixCanonicalReportJSON(t *testing.T) string {
	t.Helper()

	encoded, err := json.MarshalIndent(testutil.NewTestVerifyReport(), "", "  ")
	if err != nil {
		t.Fatalf("could not encode the canonical report: %v", err)
	}
	return string(encoded)
}

// S53 T14 (R13, E40): forge report writes an HTML page for the latest report; with no report it exits 3.
func TestReportWritesAnHTMLPageForTheLatestReport(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "init", "demo", "--goal", waveFiveGoal)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "report")
	if exitCode != 3 || !strings.Contains(errorOutput, "reports") {
		t.Errorf("without a report expected exit 3 naming reports, got %d: %s", exitCode, errorOutput)
	}
	waveSixWriteForgeSubfolderFile(t, workingDirectory, filepath.Join("reports", "verify-2026-11-28T09-00.json"), waveSixCanonicalReportJSON(t))

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "report")

	page := string(readForgeFile(t, workingDirectory, "reports/verify-2026-11-28T09-00.html"))
	if !strings.HasPrefix(page, "<!DOCTYPE html>") {
		t.Errorf("expected an HTML page, got %.40q", page)
	}
}

// S53 T15 (R14): deploy with the fake crontab stores one Forge block, also after undeploy and a second deploy.
func TestDeployWithCrontabInstallsOneForgeBlock(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	crontabScript, storedPath := waveSixWriteFakeCrontab(t)
	environment = append(environment, "FORGE_DEPLOYER=crontab", "FORGE_CRONTAB_COMMAND="+crontabScript)

	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	firstTable, _ := os.ReadFile(storedPath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "undeploy")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	secondTable, _ := os.ReadFile(storedPath)

	if strings.Count(string(firstTable), "# BEGIN ") != 1 || strings.Count(string(secondTable), "# BEGIN ") != 1 {
		t.Errorf("expected one Forge block each time:\n%s\n---\n%s", firstTable, secondTable)
	}
}

// S53 T16 (R15, E10): a fake deploy run waits for approval, then succeeds, and the run queries show it.
func TestFakeDeployRunWaitsForApprovalThenSucceeds(t *testing.T) {
	// Orchestrator decision E on S53: `forge runs start` runs src/main.ts --run-once, which is always live (MCP
	// connectors, the Anthropic client) and needs real secrets (S51 R39). Neither the generated project nor S51's runner
	// has a fixture mode, and this suite never fakes secrets or calls a live service.
	t.Skip("NOT RUN: a deployed run-once executes live connectors; there is no fixture mode for deployed runs yet (open item for S73 closeout)")
	workingDirectory := t.TempDir()
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	environment = append(environment, "FORGE_DEPLOYER=fake")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")

	startOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "runs", "start")

	match := waveSixWaitingRunPattern.FindStringSubmatch(startOutput)
	if match == nil {
		t.Fatalf("expected a waiting_approval run in:\n%s", startOutput)
	}
	runID := match[1]
	if approvals := waveFiveRunExpecting(t, workingDirectory, environment, 0, "approvals"); !strings.Contains(approvals, runID) {
		t.Errorf("expected approvals to list %s:\n%s", runID, approvals)
	}
	if approveOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "approve", runID); !strings.Contains(approveOutput, "run succeeded") {
		t.Errorf("expected 'run succeeded' in %q", approveOutput)
	}
	if runsOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "runs"); !strings.Contains(runsOutput, "succeeded") {
		t.Errorf("expected a succeeded run in:\n%s", runsOutput)
	}
	if logsOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "logs", runID); !strings.Contains(logsOutput, "succeeded") {
		t.Errorf("expected the logs to show succeeded:\n%s", logsOutput)
	}
}

// S53 T27 (E03, E10): a bad FORGE_DEPLOYER leaves forge version working and makes deploy exit 2 naming the variable.
func TestBadDeployerSettingKeepsVersionAndFailsDeployWithTheBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_DEPLOYER=bogus")

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "version")
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "deploy")

	if exitCode != 2 || !strings.Contains(errorOutput, "FORGE_DEPLOYER") {
		t.Errorf("expected exit 2 naming FORGE_DEPLOYER, got %d: %s", exitCode, errorOutput)
	}
}

// S53 T28 (E26): deploy on a project that never passed simulate acceptance fails closed and installs nothing.
func TestDeployBeforeAcceptanceFailsClosed(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_DEPLOYER=fake")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "init", "demo", "--goal", waveFiveGoal)

	_, _, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "deploy")

	if exitCode != 5 {
		t.Errorf("expected exit 5 (gate not passed), got %d", exitCode)
	}
}

// S53 T29 (E28): accepting the same run twice appends a second session, so the labels file holds 14 lines.
func TestAcceptTwiceAppendsASecondSession(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, runID := waveSixAcceptedProject(t, workingDirectory)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_again.json", waveSixAnswersText("yes"))

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", answersPath)

	if lines := waveSixReadLines(t, filepath.Join(workingDirectory, ".forge", "acceptance", "labels.jsonl")); len(lines) != 14 {
		t.Errorf("expected 14 label lines after two sessions, got %d", len(lines))
	}
}

// S53 T30 (E15): a project folder with a space in its name still deploys with the fake crontab.
func TestDeployWorksInAProjectFolderWithASpace(t *testing.T) {
	workingDirectory := filepath.Join(t.TempDir(), "my project")
	if err := os.MkdirAll(workingDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	crontabScript, storedPath := waveSixWriteFakeCrontab(t)
	environment = append(environment, "FORGE_DEPLOYER=crontab", "FORGE_CRONTAB_COMMAND="+crontabScript)

	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")

	table, _ := os.ReadFile(storedPath)
	if !strings.Contains(string(table), "my project") && !strings.Contains(string(table), `my\ project`) {
		t.Errorf("expected the quoted project folder in the table:\n%s", table)
	}
}
