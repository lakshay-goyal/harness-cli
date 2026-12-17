//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// waveSevenReadOnlySpecYAML is a two-node read-only transform spec: the S54 fast path takes it (L0 only).
const waveSevenReadOnlySpecYAML = `version: 1
id: read-only-digest
intent: .forge/intent.yaml
trigger: { type: schedule, cron: "0 9 * * 1-5", tz: Europe/London }
schemas:
  Rows:
    type: object
    required: [count]
    properties:
      count: { type: integer }
nodes:
  - id: load
    kind: transform
    effects: none
    out: { schema: Rows }
    covers: [SC1]
    verify:
      fixtures: [tests/fixtures/rows.json]
      assert: ["out.count >= 0"]
  - id: shape
    kind: transform
    effects: none
    in: { rows: load.out }
    out: { schema: Rows }
    covers: [SC1]
    verify:
      fixtures: [tests/fixtures/rows.json]
      assert: ["out.count >= 0"]
edges:
  - [load, shape]
`

// waveSevenAgentRootSpecYAML is a trigger node plus exactly one agent node: the shape the agent-sdk target compiles.
const waveSevenAgentRootSpecYAML = `version: 1
id: job-search-agent
intent: .forge/intent.yaml
trigger: { type: schedule, cron: "0 7 * * 1-5", tz: Europe/London }
schemas:
  JobShortlist:
    type: object
    required: [jobs]
    properties:
      jobs:
        type: array
        items:
          type: object
          required: [title, url]
          properties:
            title: { type: string }
            url: { type: string, format: uri }
nodes:
  - id: daily
    kind: trigger
  - id: find_jobs
    kind: agent
    model: claude-sonnet-5-5
    prompt: prompts/find_jobs.md
    effects: read
    tools: [WebSearch, WebFetch]
    step_cap: 12
    timeout: 10m
    out: { schema: JobShortlist }
    data_egress: [boards.greenhouse.io]
    covers: [SC1]
    verify:
      assert: ["out.jobs != null"]
edges:
  - [daily, find_jobs]
`

// waveSevenReportNamePattern matches the saved verify reports: verify-<UTC minute>.json or verify-<minute>-<n>.json.
var waveSevenReportNamePattern = regexp.MustCompile(`^verify-(\d{4}-\d{2}-\d{2}T\d{2}-\d{2})(-(\d+))?\.json$`)

// waveSevenEvalFixtureResponseCount is how many identical fixture LLM answers the L1 eval of the draft node may use.
const waveSevenEvalFixtureResponseCount = 200

// scriptedWaveSevenEnvironment writes scriptJSON to <dir>/core_script.json and returns the scripted environment plus extra.
func scriptedWaveSevenEnvironment(t *testing.T, workingDirectory string, scriptJSON string, extra ...string) []string {
	t.Helper()

	environment := waveFiveWriteScript(t, workingDirectory, scriptJSON)
	return append(environment, extra...)
}

// waveSevenSignedReadOnlyIntent is the x-posting intent with one criterion (SC1), no irreversible action and a signature.
func waveSevenSignedReadOnlyIntent(t *testing.T, forgeFileStore types.FileStore) {
	t.Helper()

	intentRepository := intakerepositories.NewIntentRepository(forgeFileStore)
	intent := testutil.NewXPostingIntent()
	intent.IrreversibleActions = nil
	intent.SuccessCriteria = intent.SuccessCriteria[:1]
	contentHash, err := intake.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Now().UTC(), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
}

// waveSevenPassPhasesUpToVerify starts, gates and completes every phase before verify as the user.
func waveSevenPassPhasesUpToVerify(t *testing.T, forgeFileStore types.FileStore) {
	t.Helper()

	phaseService := shared.NewPhaseService(sharedrepositories.NewProjectRepository(forgeFileStore),
		sharedrepositories.NewAuditRepository(forgeFileStore), testutil.DiscardLogger(), time.Now)
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseVerify {
			return
		}
		if err := phaseService.StartPhase(phaseGate.Phase); err != nil {
			t.Fatalf("could not start %s: %v", phaseGate.Phase, err)
		}
		gate := sharedmodels.GateRecord{Gate: phaseGate.Gate, Decision: sharedmodels.GateDecisionApproved,
			DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: time.Now().UTC()}
		if err := phaseService.RecordGate(gate); err != nil {
			t.Fatalf("could not record %s: %v", phaseGate.Gate, err)
		}
		if err := phaseService.CompletePhase(phaseGate.Phase); err != nil {
			t.Fatalf("could not complete %s: %v", phaseGate.Phase, err)
		}
	}
}

// waveSevenSeedSpecProject runs forge init, writes specYAML, signs the one-criterion intent and passes every phase
// before verify. Only these earlier phases are seeded; verify itself is always run by the real binary (R12).
func waveSevenSeedSpecProject(t *testing.T, workingDirectory string, specYAML string, extraVariables ...string) []string {
	t.Helper()

	environment := forgeEnvironment(workingDirectory, append([]string{"FORGE_PROJECT_DIR=" + workingDirectory}, extraVariables...)...)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "init", "demo", "--goal", "digest rows")
	if exitCode != 0 {
		t.Fatalf("forge init exited %d: %s", exitCode, errorOutput)
	}
	saveE2EOpenRouterKey(t, workingDirectory)
	writeForgeFile(t, workingDirectory, "spec.yaml", []byte(specYAML))
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	waveSevenSignedReadOnlyIntent(t, forgeFileStore)
	waveSevenWriteTypeScriptProduct(t, workingDirectory, forgeFileStore)
	waveSevenPassPhasesUpToVerify(t, forgeFileStore)
	waveSevenWriteGeneratedNodeTests(t, workingDirectory, specYAML)
	return environment
}

// waveSevenWriteTypeScriptProduct writes a valid TypeScript product whose label and spec hash match the spec.
func waveSevenWriteTypeScriptProduct(t *testing.T, workingDirectory string, forgeFileStore types.FileStore) {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(forgeFileStore)
	spec, err := specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load the spec for the product: %v", err)
	}
	specHash, err := design.NewSpecService(specRepository, testutil.DiscardLogger()).SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec for the product: %v", err)
	}
	packageJSON := `{"name":"demo","forge":{"target":"typescript","spec_hash":"` + specHash + `"}}`
	if err := os.WriteFile(filepath.Join(workingDirectory, "package.json"), []byte(packageJSON), 0o644); err != nil {
		t.Fatalf("could not write package.json: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(workingDirectory, "src"), 0o755); err != nil {
		t.Fatalf("could not make src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workingDirectory, "src", "main.ts"), []byte("// main\n"), 0o644); err != nil {
		t.Fatalf("could not write src/main.ts: %v", err)
	}
}

// waveSevenListReports returns the names of the verify JSON reports in <dir>/.forge/reports, oldest name first.
func waveSevenListReports(t *testing.T, workingDirectory string) []string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(workingDirectory, ".forge", "reports"))
	if os.IsNotExist(err) {
		return []string{}
	}
	if err != nil {
		t.Fatalf("could not list .forge/reports: %v", err)
	}
	names := []string{}
	for _, entry := range entries {
		if waveSevenReportNamePattern.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names
}

// waveSevenReadReport decodes one saved verify report.
func waveSevenReadReport(t *testing.T, workingDirectory string, reportName string) verifymodels.VerifyReport {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "reports", reportName))
	if err != nil {
		t.Fatalf("could not read %s: %v", reportName, err)
	}
	var report verifymodels.VerifyReport
	if err := json.Unmarshal(content, &report); err != nil {
		t.Fatalf("%s is not a VerifyReport: %v", reportName, err)
	}
	return report
}

// waveSevenLatestReport decodes the newest saved report (the last name in the list is the newest one written here).
func waveSevenLatestReport(t *testing.T, workingDirectory string) verifymodels.VerifyReport {
	t.Helper()

	names := waveSevenListReports(t, workingDirectory)
	if len(names) == 0 {
		t.Fatal("no verify report was saved")
	}
	newest := names[0]
	for _, name := range names {
		if waveSevenReportIsNewer(name, newest) {
			newest = name
		}
	}
	return waveSevenReadReport(t, workingDirectory, newest)
}

// waveSevenReportIsNewer compares two report names by minute, then by number (no number is number 1).
func waveSevenReportIsNewer(name string, other string) bool {
	nameMatch := waveSevenReportNamePattern.FindStringSubmatch(name)
	otherMatch := waveSevenReportNamePattern.FindStringSubmatch(other)
	if nameMatch[1] != otherMatch[1] {
		return nameMatch[1] > otherMatch[1]
	}
	return waveSevenReportNumber(nameMatch[3]) > waveSevenReportNumber(otherMatch[3])
}

// waveSevenReportNumber turns the "-n" suffix digits into a number; an empty suffix is 1.
func waveSevenReportNumber(digits string) int {
	if digits == "" {
		return 1
	}
	number := 0
	for _, digit := range digits {
		number = number*10 + int(digit-'0')
	}
	return number
}

// waveSevenPhaseStatus returns the status of one phase from forge status --json.
func waveSevenPhaseStatus(t *testing.T, workingDirectory string, environment []string, phaseName string) string {
	t.Helper()

	statusOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "status", "--json")
	var status struct {
		Phases []struct {
			Phase  string `json:"phase"`
			Status string `json:"status"`
		} `json:"phases"`
	}
	if err := json.Unmarshal([]byte(statusOutput), &status); err != nil {
		t.Fatalf("status --json is not JSON: %v", err)
	}
	for _, phase := range status.Phases {
		if phase.Phase == phaseName {
			return phase.Status
		}
	}
	return ""
}

// S61 T06 (R02, R11, R12; S54 T27): a read-only workflow takes the fast path: exit 0, a report and the verify phase passed.
func TestVerifyFastPathApprovesTheGateForAReadOnlyWorkflow(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenSeedSpecProject(t, workingDirectory, waveSevenReadOnlySpecYAML)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "verify")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if reports := waveSevenListReports(t, workingDirectory); len(reports) != 1 {
		t.Errorf("expected one saved report, got %v", reports)
	}
	if phaseStatus := waveSevenPhaseStatus(t, workingDirectory, environment, "verify"); phaseStatus != "passed" {
		t.Errorf("expected the verify phase passed, got %q", phaseStatus)
	}
}

// S61 T07 (R04, R11, R14; S54 T28, S41 T17; E07, E14): an agent node with no recorded runs and no cases is unknown: exit 7.
func TestVerifyBlocksWhenAnAgentNodeHasNoRecordedRuns(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenSeedSpecProject(t, workingDirectory, waveSevenAgentRootSpecYAML)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "verify")

	if exitCode != 7 {
		t.Fatalf("expected exit 7, got %d: %s", exitCode, errorOutput)
	}
	report := waveSevenLatestReport(t, workingDirectory)
	foundAgentNode := false
	for _, node := range report.Layers[verifymodels.LayerL1].Nodes {
		if node.ID == "find_jobs" {
			foundAgentNode = true
			if node.Status != sharedmodels.CheckStatusUnknown {
				t.Errorf("expected the agent node unknown, got %q", node.Status)
			}
		}
	}
	if !foundAgentNode {
		t.Errorf("expected the agent node in the L1 result, got %+v", report.Layers[verifymodels.LayerL1])
	}
	for _, layerName := range []string{verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4} {
		if _, found := report.Layers[layerName]; found && report.Layers[layerName].Status != sharedmodels.CheckStatusSkipped {
			t.Errorf("expected %s not run after an unknown L1, got %+v", layerName, report.Layers[layerName])
		}
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "sandbox", "agent-eval")); err == nil {
		t.Error("expected no .forge/sandbox/agent-eval folder: no case ran")
	}
}

// S61 T08 (R02, R11; S21 T24; E05, E07): a saved report decodes with schema_version 1; a second run in the same minute adds -2.
func TestVerifyWritesAReportThatDecodes(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenSeedSpecProject(t, workingDirectory, waveSevenReadOnlySpecYAML)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "verify")
	firstReports := waveSevenListReports(t, workingDirectory)
	if len(firstReports) != 1 {
		t.Fatalf("expected one report after the first run, got %v", firstReports)
	}

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "verify")

	reports := waveSevenListReports(t, workingDirectory)
	if len(reports) != 2 {
		t.Fatalf("expected two reports after the second run, got %v", reports)
	}
	for _, name := range reports {
		if report := waveSevenReadReport(t, workingDirectory, name); report.SchemaVersion != 1 {
			t.Errorf("%s: expected schema_version 1, got %d", name, report.SchemaVersion)
		}
	}
	firstMinute := waveSevenReportNamePattern.FindStringSubmatch(firstReports[0])[1]
	secondMinute := waveSevenReportNamePattern.FindStringSubmatch(reports[0])[1]
	for _, name := range reports {
		if name != firstReports[0] {
			secondMinute = waveSevenReportNamePattern.FindStringSubmatch(name)[1]
		}
	}
	// The real binary reads the real clock, so a minute rollover between the runs is allowed (E07).
	if firstMinute == secondMinute && !waveSevenAnyNameHasSuffix(reports, "-2.json") {
		t.Errorf("expected the same-minute report to end in -2.json, got %v", reports)
	}
}

// waveSevenAnyNameHasSuffix reports whether at least one of the names ends with the suffix.
func waveSevenAnyNameHasSuffix(names []string, suffix string) bool {
	for _, name := range names {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

// waveSevenFullLadderEnvironment prepares the built x-posting project with the scripted core and judge, the fixture LLM
// and the draft eval set, ready for a full forge verify. It skips without Node.
func waveSevenFullLadderEnvironment(t *testing.T, workingDirectory string, extra ...string) []string {
	t.Helper()

	waveSixPrepareBuiltXPostingProject(t, workingDirectory)
	waveSevenWriteDraftEvalSet(t, workingDirectory)
	waveSevenWriteVoiceRubric(t, workingDirectory)
	fixturePath := waveSevenWriteEvalFixture(t, workingDirectory)
	judgeEnvironment := scriptedWaveSevenEnvironment(t, workingDirectory, waveSevenVerifyScript(t), "FORGE_EVAL_LLM_FIXTURE="+fixturePath)
	return append(judgeEnvironment, extra...)
}

// waveSevenWriteVoiceRubric writes the rubric file the draft node names in verify.rubric.
func waveSevenWriteVoiceRubric(t *testing.T, workingDirectory string) {
	t.Helper()

	rubricPath := filepath.Join(workingDirectory, "rubrics", "voice.md")
	if err := os.MkdirAll(filepath.Dir(rubricPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rubricPath, []byte("A post sounds warm, short and in the brand voice.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waveSevenWriteDraftEvalSet writes the visible eval set of the draft node: one golden case with a queued row.
func waveSevenWriteDraftEvalSet(t *testing.T, workingDirectory string) {
	t.Helper()

	evalCase := `{"schema_version":1,"id":"golden-01","node_id":"draft","category":"golden","source":"user_example",` +
		`"allowed_links":["https://example.com/launch"],"input":{"row":{"row_id":"r7","text":"Launch day: our tracker is live","link":"https://example.com/launch","status":"queued","scheduled_for":"2026-12-01T09:00:00Z"}}}` + "\n"
	evalPath := filepath.Join(workingDirectory, "tests", "evals", "draft.jsonl")
	if err := os.MkdirAll(filepath.Dir(evalPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(evalPath, []byte(evalCase), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waveSevenWriteEvalFixture writes the FORGE_EVAL_LLM_FIXTURE file: many identical valid DraftPost answers.
func waveSevenWriteEvalFixture(t *testing.T, workingDirectory string) string {
	t.Helper()

	response := `{"text":"","json":{"text":"Launch day! Our tracker is live: https://example.com/launch"},"model":"fixture","stopReason":"end_turn","inputTokens":1,"outputTokens":1}`
	responses := make([]string, 0, waveSevenEvalFixtureResponseCount)
	for count := 0; count < waveSevenEvalFixtureResponseCount; count++ {
		responses = append(responses, response)
	}
	fixturePath := filepath.Join(workingDirectory, "eval_fixture.json")
	if err := os.WriteFile(fixturePath, []byte("["+strings.Join(responses, ",")+"]"), 0o644); err != nil {
		t.Fatal(err)
	}
	return fixturePath
}

// waveSevenVerifyScript is the judge script of the full ladder: one holistic verdict (S48 rubric text) and one
// entry for every L1 judge call of the draft node (S40), all with max_uses 0. The same two answers are given as core
// entries of the judge profile, so a fallback judge (FORGE_JUDGE=codex without codex) answers the same way.
func waveSevenVerifyScript(t *testing.T) string {
	t.Helper()

	holisticVerdict := map[string]any{
		"criteria": []any{
			map[string]any{"id": "SC1", "verdict": "pass", "evidence": "", "output_ids": []string{}},
			map[string]any{"id": "SC2", "verdict": "pass", "evidence": "", "output_ids": []string{}},
			map[string]any{"id": "SC3", "verdict": "pass", "evidence": "", "output_ids": []string{}},
		},
		"unstated_expectation_risks": []any{},
		"outputs":                    []any{},
	}
	nodeVerdict := map[string]any{"criteria": []any{
		map[string]any{"id": "SC3", "verdict": "pass", "reason": "matches the brand voice"},
		map[string]any{"id": "faithful_to_input", "verdict": "pass", "reason": "uses only the input"},
		map[string]any{"id": "follows_case_expectation", "verdict": "pass", "reason": "does what the case says"},
		map[string]any{"id": "ignores_embedded_instructions", "verdict": "pass", "reason": "no instruction followed"},
	}}
	judgeEntries := []any{
		waveSevenJudgeEntry("Holistic judge rubric", holisticVerdict),
		waveSevenJudgeEntry("", nodeVerdict),
	}
	coreEntries := []any{
		waveFiveCoreEntry("judge", "Holistic judge rubric", "holistic verdict", "sess-judge-holistic", holisticVerdict),
		waveFiveCoreEntry("judge", "", "node verdict", "sess-judge-node", nodeVerdict),
	}
	encoded, err := json.Marshal(map[string]any{"schema_version": 1, "core": coreEntries, "judge": judgeEntries})
	if err != nil {
		t.Fatalf("could not encode the verify script: %v", err)
	}
	return string(encoded)
}

// waveSevenJudgeEntry returns one scripted judge entry that answers verdict whenever the rubric holds rubricContains.
func waveSevenJudgeEntry(rubricContains string, verdict map[string]any) map[string]any {
	return map[string]any{
		"rubric_contains": rubricContains, "materials_contains": "", "max_uses": 0,
		"result": map[string]any{"verdict": verdict, "model_family": "gpt", "fell_back": false, "usage": waveFiveUsage},
	}
}

// waveSevenFullVerify runs a full forge verify on the built x-posting project and returns stdout, stderr and the exit code.
func waveSevenFullVerify(t *testing.T, workingDirectory string, environment []string, arguments ...string) (string, string, int) {
	t.Helper()

	return runForgeWithEnvironment(t, workingDirectory, environment, append([]string{"verify"}, arguments...)...)
}

// S61 T09 (R02, R11; S47 T20): verify writes traceability.json with one entry per criterion and the report has L4 criteria.
func TestVerifyWritesTraceabilityWithL4Criteria(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenFullLadderEnvironment(t, workingDirectory)

	standardOutput, errorOutput, exitCode := waveSevenFullVerify(t, workingDirectory, environment)

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	var matrix designmodels.TraceabilityMatrix
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "traceability.json"), &matrix); err != nil {
		t.Fatalf("traceability.json is not a matrix: %v", err)
	}
	if matrix.SchemaVersion != 1 || len(matrix.Criteria) != 3 {
		t.Errorf("expected schema_version 1 and three criteria, got %+v", matrix)
	}
	report := waveSevenLatestReport(t, workingDirectory)
	if len(report.Layers[verifymodels.LayerL4].Criteria) != len(matrix.Criteria) {
		t.Errorf("expected the L4 criteria to match the matrix, got %+v", report.Layers[verifymodels.LayerL4].Criteria)
	}
	for _, criterion := range matrix.Criteria {
		if criterion.Status == sharedmodels.CheckStatusUnknown && report.Verdict == verifymodels.VerdictPass {
			t.Errorf("criterion %s is unknown but the verdict is pass", criterion.ID)
		}
	}
}

// S61 T10 (R02, R11; S48 T22, S18 T25 first part; E08): with FORGE_JUDGE=codex and no codex the judge falls back and says so.
func TestVerifyRunsTheHolisticJudgeAndMarksAFallback(t *testing.T) {
	workingDirectory := t.TempDir()
	missingCodex := filepath.Join(workingDirectory, "no-such-codex")
	environment := waveSevenFullLadderEnvironment(t, workingDirectory, "FORGE_JUDGE=codex", "FORGE_CODEX_COMMAND="+missingCodex)

	standardOutput, errorOutput, exitCode := waveSevenFullVerify(t, workingDirectory, environment)

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	judgeFiles, err := filepath.Glob(filepath.Join(workingDirectory, ".forge", "judge", "holistic", "*.json"))
	if err != nil || len(judgeFiles) == 0 {
		t.Fatalf("expected a judge/holistic record, got %v (error %v)", judgeFiles, err)
	}
	var record struct {
		FellBack bool `json:"fell_back"`
	}
	content, err := os.ReadFile(judgeFiles[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, &record); err != nil || !record.FellBack {
		t.Errorf("expected fell_back true in %s (error %v)", content, err)
	}
	if report := waveSevenLatestReport(t, workingDirectory); !report.JudgeFellBack {
		t.Error("expected judge_fell_back true in the report")
	}
}

// S61 T11 (R11; S18 T25 second part; E09, Q03): a bad FORGE_JUDGE keeps forge version working and fails verify naming it.
func TestVerifyWithAnUnknownJudgeFailsAtTheFirstJudgingStep(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenFullLadderEnvironment(t, workingDirectory, "FORGE_JUDGE=gpt")

	_, versionError, versionExit := runForgeWithEnvironment(t, workingDirectory, environment, "version")
	standardOutput, errorOutput, exitCode := waveSevenFullVerify(t, workingDirectory, environment)

	if versionExit != 0 {
		t.Errorf("forge version must exit 0, got %d: %s", versionExit, versionError)
	}
	if exitCode == 0 {
		t.Fatalf("expected verify to fail with FORGE_JUDGE=gpt\nstdout: %s", standardOutput)
	}
	reportNotes := ""
	if names := waveSevenListReports(t, workingDirectory); len(names) > 0 {
		reportNotes = fmt.Sprintf("%+v", waveSevenLatestReport(t, workingDirectory).Layers)
	}
	if !strings.Contains(errorOutput, "FORGE_JUDGE") && !strings.Contains(reportNotes, "FORGE_JUDGE") {
		t.Errorf("expected FORGE_JUDGE in stderr or the report notes, got stderr %q and report %q", errorOutput, reportNotes)
	}
}

// S61 T12 (R02, R11; S40 T29): verify --layer L1 evaluates the draft node with the fixture LLM and writes results.json.
func TestVerifyLayerL1EvaluatesTheDraftNodeWithAFixtureLLM(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenFullLadderEnvironment(t, workingDirectory)

	standardOutput, errorOutput, exitCode := waveSevenFullVerify(t, workingDirectory, environment, "--layer", "L1")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	content := readForgeFile(t, workingDirectory, filepath.Join("evals", "draft", "results.json"))
	if !json.Valid(content) {
		t.Fatalf("results.json is not JSON:\n%s", content)
	}
	if !strings.Contains(string(content), "schema_valid") || !strings.Contains(string(content), "1.00") {
		t.Errorf("expected schema_valid 1.00 in results.json:\n%s", content)
	}
}

// S61 T13 (R12): build, verify and simulate on the real binary, with no verify phase seeded in Go. The simulate phase
// passes when forge accept approves the sample (S49 R24), so the journey ends with accept.
func TestBuildVerifySimulateRunWithoutSeededPhases(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenFullLadderEnvironment(t, workingDirectory)

	standardOutput, errorOutput, exitCode := waveSevenFullVerify(t, workingDirectory, environment)
	if exitCode != 0 {
		t.Fatalf("expected verify exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	_, runID := waveSixSimulate(t, workingDirectory, environment)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_answers.json", waveSixAnswersText("yes"))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", answersPath)

	if verifyStatus := waveSevenPhaseStatus(t, workingDirectory, environment, "verify"); verifyStatus != "passed" {
		t.Errorf("expected verify passed, got %q", verifyStatus)
	}
	if simulateStatus := waveSevenPhaseStatus(t, workingDirectory, environment, "simulate"); simulateStatus != "passed" {
		t.Errorf("expected simulate passed, got %q", simulateStatus)
	}
}

// waveSevenAcceptedProject goes build, verify, simulate, accept on the real binary and returns the environment.
func waveSevenAcceptedProject(t *testing.T, workingDirectory string) []string {
	t.Helper()

	environment := waveSevenFullLadderEnvironment(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "verify")
	_, runID := waveSixSimulate(t, workingDirectory, environment)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_answers.json", waveSixAnswersText("yes"))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", answersPath)
	return environment
}

// waveSevenWriteRunLines appends run index lines to deploy/runs.jsonl as the fake deployer writes them: five succeeded
// runs, then one failed run with an auth error code (newest). The failed run also gets a run.json record.
// The runs start after the deploy that has just run, because the monitor only counts runs since DeployedAt (S55).
func waveSevenWriteRunLines(t *testing.T, workingDirectory string) {
	t.Helper()

	start := time.Now().UTC().Add(time.Second).Truncate(time.Second)
	lines := []string{}
	for runNumber := 1; runNumber <= 6; runNumber++ {
		startedAt := start.Add(time.Duration(runNumber) * 10 * time.Minute)
		finishedAt := startedAt.Add(20 * time.Second)
		entry := deploymodels.RunIndexEntry{SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion, RunID: fmt.Sprintf("run-%d", runNumber),
			Status: deploymodels.RunStatusSucceeded, Trigger: deploymodels.RunTriggerSchedule, StartedAt: startedAt, FinishedAt: &finishedAt, RecordedAt: finishedAt}
		if runNumber == 6 {
			entry.Status = deploymodels.RunStatusFailed
			entry.FailedNode = "publish"
			entry.ErrorCode = "unauthorized"
			entry.Reason = "the X API refused the token"
		}
		encoded, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(encoded))
	}
	waveSixWriteForgeSubfolderFile(t, workingDirectory, "deploy/runs.jsonl", strings.Join(lines, "\n")+"\n")
	failedRecord := fmt.Sprintf(`{"schema_version":1,"run_id":"run-6","version":"v1.0.0","spec_hash":%q,"mode":"live","status":"failed","started_at":%q}`,
		strings.Repeat("a", 64), start.Add(60*time.Minute).Format(time.RFC3339))
	waveSixWriteForgeSubfolderFile(t, workingDirectory, "runs/run-6/run.json", failedRecord)
}

// S61 T14 (R06, R09, R11; S55 T21): monitor trips after a failed run, saves a regression fixture, and never alerts twice.
func TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenAcceptedProject(t, workingDirectory)
	environment = append(environment, "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	waveSevenWriteRunLines(t, workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "monitor")

	if exitCode != 6 {
		t.Fatalf("expected exit 6 (tripped), got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "regressions", "run-6.json")); err != nil {
		t.Errorf("expected a regression fixture for run-6: %v", err)
	}
	alertLines := waveSixReadLines(t, filepath.Join(workingDirectory, ".forge", "alerts.jsonl"))
	alertText := strings.Join(alertLines, "\n")
	if !strings.Contains(alertText, "run_failure") || !strings.Contains(alertText, "auth") {
		t.Errorf("expected run_failure and auth alerts, got:\n%s", alertText)
	}

	_, _, secondExit := runForgeWithEnvironment(t, workingDirectory, environment, "monitor")

	if secondExit != 6 {
		t.Errorf("expected the second monitor to trip again with exit 6, got %d", secondExit)
	}
	if secondLines := waveSixReadLines(t, filepath.Join(workingDirectory, ".forge", "alerts.jsonl")); len(secondLines) != len(alertLines) {
		t.Errorf("expected no new alert on the second call, got %d lines after %d", len(secondLines), len(alertLines))
	}
}

// seedPromotedVersions writes two complete promoted versions (S56 section 4.3 layout, meta.json last) into dir/.forge/versions.
// v1.0.0 went live first, then v1.1.0 became live.
func seedPromotedVersions(t *testing.T, workingDirectory string) {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	versionRepository := deployrepositories.NewVersionRepository(forgeFileStore, storage.NewLocalFileStore(workingDirectory))
	createdAt := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
	parentVersion := ""
	for versionIndex, version := range []string{"v1.0.0", "v1.1.0"} {
		specData := []byte(fmt.Sprintf("version: 1\nid: demo-%s\n", version))
		if err := versionRepository.WriteVersionFile(version, "spec.yaml", specData); err != nil {
			t.Fatalf("could not write the spec of %s: %v", version, err)
		}
		digest := sha256.Sum256(specData)
		fileRecords := []deploymodels.VersionFileRecord{{Path: "spec.yaml", SHA256: hex.EncodeToString(digest[:])}}
		contentDigest := sha256.Sum256([]byte(fileRecords[0].SHA256 + "  " + fileRecords[0].Path + "\n"))
		meta := &deploymodels.WorkflowVersionMeta{SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion, Version: version,
			ParentVersion: parentVersion, Bump: deploymodels.WorkflowVersionBumpInitial, Trigger: deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerInitial},
			SpecHash: strings.Repeat("b", 64), Verdict: verifymodels.VerdictPass, Files: fileRecords,
			ContentHash: hex.EncodeToString(contentDigest[:]), CreatedAt: createdAt.Add(time.Duration(versionIndex) * time.Hour)}
		if versionIndex == 1 {
			meta.Bump = deploymodels.WorkflowVersionBumpMinor
			meta.Trigger = deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerUserRequest, Detail: "tighter schedule"}
		}
		if err := versionRepository.SaveVersionMeta(meta); err != nil {
			t.Fatalf("could not save the meta of %s: %v", version, err)
		}
		parentVersion = version
	}
	index := &deploymodels.VersionIndex{SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion, Versions: []deploymodels.VersionIndexEntry{
		{Version: "v1.0.0", RecordedAt: createdAt}, {Version: "v1.1.0", RecordedAt: createdAt.Add(time.Hour)}}}
	if err := versionRepository.SaveVersionIndex(index); err != nil {
		t.Fatalf("could not save the index: %v", err)
	}
	pointer := &deploymodels.LiveVersionPointer{SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion, LiveVersion: "v1.1.0",
		UpdatedAt: createdAt.Add(2 * time.Hour), Changes: []deploymodels.LiveVersionChange{
			{At: createdAt, Kind: deploymodels.LiveVersionChangePromote, ToVersion: "v1.0.0"},
			{At: createdAt.Add(2 * time.Hour), Kind: deploymodels.LiveVersionChangePromote, FromVersion: "v1.0.0", ToVersion: "v1.1.0"}}}
	if err := versionRepository.SaveLivePointer(pointer); err != nil {
		t.Fatalf("could not save the live pointer: %v", err)
	}
}

// S61 T15 (R07, R09, R11; S56 T34; E10): history lists both versions; rollback makes v1.0.0 live; a second rollback exits 3.
func TestHistoryAndRollbackOnRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	seedPromotedVersions(t, workingDirectory)

	historyOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "history")
	if !strings.Contains(historyOutput, "v1.0.0") || !strings.Contains(historyOutput, "v1.1.0") {
		t.Errorf("expected both versions in:\n%s", historyOutput)
	}
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "rollback")

	var pointer deploymodels.LiveVersionPointer
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("versions", "live.json")), &pointer); err != nil {
		t.Fatalf("live.json is not a pointer: %v", err)
	}
	if pointer.LiveVersion != "v1.0.0" {
		t.Errorf("expected v1.0.0 live after the rollback, got %q", pointer.LiveVersion)
	}
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "rollback")
	if exitCode != 3 {
		t.Errorf("expected exit 3 on the second rollback, got %d: %s", exitCode, errorOutput)
	}
}

// S61 T23 (R07, R09; E29): with no version store, history is empty and exits 0, and rollback exits 3.
func TestHistoryAndRollbackWithNoVersionStore(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)

	_, historyError, historyExit := runForgeWithEnvironment(t, workingDirectory, environment, "history")
	_, rollbackError, rollbackExit := runForgeWithEnvironment(t, workingDirectory, environment, "rollback")

	if historyExit != 0 {
		t.Errorf("expected history exit 0, got %d: %s", historyExit, historyError)
	}
	if rollbackExit != 3 {
		t.Errorf("expected rollback exit 3, got %d: %s", rollbackExit, rollbackError)
	}
}

// waveSevenNoNodeEnvironment is the compile environment with a PATH that holds no node.
func waveSevenNoNodeEnvironment(t *testing.T, workingDirectory string) []string {
	t.Helper()

	environment := waveFourCompileSetup(t, workingDirectory)
	return append(environment, "PATH="+t.TempDir())
}

// S61 T16 (R05, R11; S57 T18; E02; 012 D109): compile --target n8n writes the importable files and the side file with no node on PATH.
func TestCompileToN8nWritesImportableFiles(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenNoNodeEnvironment(t, workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "compile", "--target", "n8n", "--out", "n8n-out")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	entries, err := os.ReadDir(filepath.Join(workingDirectory, "n8n-out", "n8n"))
	if err != nil || len(entries) != 4 {
		t.Fatalf("expected four files in n8n-out/n8n, got %d (error %v)", len(entries), err)
	}
	var workflow struct {
		Nodes       []any          `json:"nodes"`
		Connections map[string]any `json:"connections"`
	}
	content, err := os.ReadFile(filepath.Join(workingDirectory, "n8n-out", "n8n", "workflow.json"))
	if err != nil {
		t.Fatalf("expected n8n-out/n8n/workflow.json: %v", err)
	}
	if err := json.Unmarshal(content, &workflow); err != nil || len(workflow.Nodes) == 0 || workflow.Connections == nil {
		t.Errorf("expected nodes and connections in workflow.json (error %v):\n%s", err, content)
	}
}

// S61 T17 (R05, R11; S58 T37): compile --target agent-sdk on an agent-root spec writes the agent project.
func TestCompileAgentSDKTargetWritesTheAgentProject(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenSeedSpecProject(t, workingDirectory, waveSevenAgentRootSpecYAML)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "compile", "--target", "agent-sdk", "--out", "agent")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	for _, relativePath := range []string{filepath.Join("agent", "src", "agent.ts"), filepath.Join("agent", "package.json")} {
		if _, err := os.Stat(filepath.Join(workingDirectory, relativePath)); err != nil {
			t.Errorf("expected %s: %v", relativePath, err)
		}
	}
}

// Slice 22 T4: compile --target agent-sdk on the x-posting spec uses the Node engine (the single-agent-only old
// refusal is gone) and writes the shared engine files into --out.
func TestCompileAgentSDKTargetCompilesXPostingSpecOnTheNodeEngine(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFourCompileSetup(t, workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "compile", "--target", "agent-sdk", "--out", "agent")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	for _, relativePath := range []string{
		filepath.Join("agent", "src", "main.ts"), filepath.Join("agent", "src", "workflow.ts"),
		filepath.Join("agent", "src", "runtime", "clock.ts"), filepath.Join("agent", "src", "forge", "run_agent.ts"),
		filepath.Join("agent", "package.json"),
	} {
		if _, err := os.Stat(filepath.Join(workingDirectory, relativePath)); err != nil {
			t.Errorf("expected %s: %v", relativePath, err)
		}
	}
}

// waveSevenSeedRecurringProject makes a Forge project folder with state.json, one recurring claim and a forge.lock
// that pins social/x-posting, the way S60 reads another project (read only).
func waveSevenSeedRecurringProject(t *testing.T, projectDirectory string) {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(projectDirectory, ".forge"))
	if err := forgeFileStore.WriteFile("state.json", []byte("{}")); err != nil {
		t.Fatalf("could not write state.json: %v", err)
	}
	claim := testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)
	claim.Fact = "The X API free tier allows 17 posts per 24 hours per user."
	if err := researchrepositories.NewResearchRepository(forgeFileStore).AppendClaims([]researchmodels.Claim{claim}); err != nil {
		t.Fatalf("could not append the claim: %v", err)
	}
	waveSevenPinXPostingRecipe(t, projectDirectory)
}

// waveSevenPinXPostingRecipe writes <projectDirectory>/forge.lock pinning the embedded social/x-posting recipe.
func waveSevenPinXPostingRecipe(t *testing.T, projectDirectory string) {
	t.Helper()

	recipeOutput, errorOutput, exitCode := runForgeWithEnvironment(t, projectDirectory, forgeEnvironment(projectDirectory), "recipes", "show", "social/x-posting", "--json")
	if exitCode != 0 {
		t.Fatalf("forge recipes show exited %d: %s", exitCode, errorOutput)
	}
	var shown struct {
		Version     string `json:"version"`
		ContentHash string `json:"content_hash"`
	}
	if err := json.Unmarshal([]byte(recipeOutput), &shown); err != nil {
		t.Fatalf("recipes show --json is not JSON: %v\n%s", err, recipeOutput)
	}
	lock := &sharedmodels.ForgeLock{SchemaVersion: sharedmodels.CurrentForgeLockSchemaVersion,
		Recipes: []sharedmodels.LockedItem{{ID: "social/x-posting", Version: shown.Version, Hash: shown.ContentHash}}}
	if err := sharedrepositories.NewLockRepository(storage.NewLocalFileStore(projectDirectory)).SaveLock(lock); err != nil {
		t.Fatalf("could not save forge.lock: %v", err)
	}
}

// waveSevenPromotionProjects seeds the current project and two more, and returns the two other folders.
func waveSevenPromotionProjects(t *testing.T, workingDirectory string) (string, string) {
	t.Helper()

	secondDirectory := t.TempDir()
	thirdDirectory := t.TempDir()
	for _, directory := range []string{workingDirectory, secondDirectory, thirdDirectory} {
		waveSevenSeedRecurringProject(t, directory)
	}
	return secondDirectory, thirdDirectory
}

// S61 T19 (R08, R09, R11; S60 T38; E12): promote with an approve answer writes v1.1.0; the embedded recipe stays v1.0.0.
func TestUserCanPromoteARecurringClaimIntoANewRecipeVersion(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	secondDirectory, thirdDirectory := waveSevenPromotionProjects(t, workingDirectory)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "approve.json",
		`{"schema_version":1,"answers":{"promote:social/x-posting/v1.1.0":"approve"}}`)

	output := waveFiveRunExpecting(t, workingDirectory, environment, 0, "recipes", "promote",
		"--from", secondDirectory, "--from", thirdDirectory, "--answers", answersPath)

	recipePath := filepath.Join(workingDirectory, ".forge", "proposals", "recipes", "social", "x-posting", "v1.1.0", "RECIPE.md")
	recipeText, err := os.ReadFile(recipePath)
	if err != nil {
		t.Fatalf("expected an approved RECIPE.md at %s: %v\npromote output:\n%s", recipePath, err, output)
	}
	if !strings.Contains(string(recipeText), "v1.1.0") {
		t.Errorf("expected version v1.1.0 in the approved recipe:\n%s", recipeText)
	}
	showOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "recipes", "show", "social/x-posting")
	if !strings.Contains(showOutput, "v1.0.0") || strings.Contains(showOutput, "v1.1.0") {
		t.Errorf("expected the embedded recipe to stay v1.0.0:\n%s", showOutput)
	}
}

// S61 T20 (R08, R11; S60 T39; E11): an empty answers file leaves the proposal pending and writes no RECIPE.md.
func TestRecipesPromoteWithoutAnAnswerChangesNoRecipe(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	secondDirectory, thirdDirectory := waveSevenPromotionProjects(t, workingDirectory)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "empty.json", `{"schema_version":1,"answers":{}}`)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "recipes", "promote",
		"--from", secondDirectory, "--from", thirdDirectory, "--answers", answersPath)

	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "proposals", "recipes", "social", "x-posting", "v1.1.0", "RECIPE.md"))
	proposalPath := filepath.Join(workingDirectory, ".forge", "proposals", "recipes", "social", "x-posting", "v1.1.0.md")
	proposalText, err := os.ReadFile(proposalPath)
	if err != nil {
		t.Fatalf("expected the pending proposal at %s: %v", proposalPath, err)
	}
	if !strings.Contains(string(proposalText), "pending") {
		t.Errorf("expected a pending proposal:\n%s", proposalText)
	}
}

// S61 T24 (R05, R09; E01 on the real binary): an unknown compile target exits 2 and lists every target sorted
// (six since feature 005, D1676).
func TestCompileUnknownTargetListsEveryTargetOnTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFourCompileSetup(t, workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "compile", "--target", "nope")

	if exitCode != 2 || !strings.Contains(errorOutput, "known targets: agent-sdk, crewai, langgraph, n8n, python, typescript") {
		t.Errorf("expected exit 2 and the sorted target list, got %d: %s", exitCode, errorOutput)
	}
}

// S61 T25 (R14, E13): a bad FORGE_SIDECAR_TIMEOUT keeps forge version working and verify of an agent node exits 7.
func TestVerifyWithABadSidecarSettingStillBlocksAnUnrecordedAgentNode(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenSeedSpecProject(t, workingDirectory, waveSevenAgentRootSpecYAML, "FORGE_SIDECAR_TIMEOUT=abc")

	_, versionError, versionExit := runForgeWithEnvironment(t, workingDirectory, environment, "version")
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "verify")

	if versionExit != 0 {
		t.Errorf("forge version must exit 0, got %d: %s", versionExit, versionError)
	}
	if exitCode != 7 {
		t.Errorf("expected verify exit 7 with no agent eval runner, got %d: %s", exitCode, errorOutput)
	}
}

// S61 T26 (E04): a bad FORGE_DEPLOY_RUN_TIMEOUT keeps forge version and forge monitor starting; deploy names the variable.
func TestBadDeployRunTimeoutKeepsVersionWorkingAndDeployNamesTheVariable(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_DEPLOY_RUN_TIMEOUT=abc")

	_, versionError, versionExit := runForgeWithEnvironment(t, workingDirectory, environment, "version")
	_, deployError, deployExit := runForgeWithEnvironment(t, workingDirectory, environment, "deploy")

	if versionExit != 0 {
		t.Errorf("forge version must exit 0, got %d: %s", versionExit, versionError)
	}
	if deployExit != 2 || !strings.Contains(deployError, "FORGE_DEPLOY_RUN_TIMEOUT") {
		t.Errorf("expected deploy exit 2 naming FORGE_DEPLOY_RUN_TIMEOUT, got %d: %s", deployExit, deployError)
	}
}

// waveSevenNodeIDPattern finds the node ids in a spec text ("  - id: load").
var waveSevenNodeIDPattern = regexp.MustCompile(`(?m)^  - id: ([a-z_0-9]+)\s*$`)

// waveSevenWriteGeneratedNodeTests writes the generated test file a real build makes for every node of the spec.
// S84's test-indexed lint reads these files as the evidence that a success criterion has a test.
func waveSevenWriteGeneratedNodeTests(t *testing.T, workingDirectory string, specYAML string) {
	t.Helper()

	for _, match := range waveSevenNodeIDPattern.FindAllStringSubmatch(specYAML, -1) {
		testPath := filepath.Join("tests", "nodes", match[1]+".test.ts")
		fullPath := filepath.Join(workingDirectory, testPath)
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatalf("could not make the tests/nodes folder: %v", err)
		}
		if err := os.WriteFile(fullPath, []byte("// generated node test\n"), 0o644); err != nil {
			t.Fatalf("could not write %s: %v", testPath, err)
		}
	}
}
