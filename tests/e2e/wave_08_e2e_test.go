//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// waveEightQuoteURL is the page the x-posting claim C7 cites (testutil.NewXPostingClaims).
const waveEightQuoteURL = "https://example.com/x-api/rate-limits"

// waveEightOldQuote is the sentence the seeded claim quotes; waveEightNewQuote is the page text after the limit changed.
const (
	waveEightOldQuote = "Posts are limited per user per 15-minute window"
	waveEightNewQuote = "Posts are limited to 50 per user per 15-minute window"
)

// waveEightGuardPassesEverythingTS is a guard body that passes every input, so the guard's three mutants survive and L1 fails.
// The comment line lets a test make two bodies that differ.
func waveEightGuardPassesEverythingTS(comment string) string {
	return "// " + comment + "\n" +
		"export async function body(inputs: Record<string, unknown>, context: unknown): Promise<unknown> {\n" +
		"  return { passed: true, failures: [] };\n}\n"
}

// scriptedWaveEightEnvironment writes scriptJSON to <dir>/core_script.json and returns forgeEnvironment(dir,
// "FORGE_PROJECT_DIR="+dir, "FORGE_CORE=scripted", "FORGE_CORE_SCRIPT="+<file>, "FORGE_JUDGE=scripted",
// "FORGE_DEPLOYER=fake") plus extra.
func scriptedWaveEightEnvironment(t *testing.T, workingDirectory string, scriptJSON string, extra ...string) []string {
	t.Helper()

	scriptPath := filepath.Join(workingDirectory, "core_script.json")
	if err := os.WriteFile(scriptPath, []byte(scriptJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_CORE=scripted",
		"FORGE_CORE_SCRIPT="+scriptPath, "FORGE_JUDGE=scripted", "FORGE_DEPLOYER=fake")
	return append(environment, extra...)
}

// writeFakeForgeBinary writes an executable shell script to <dir>/fake-forge.sh that prints lines to stdout,
// prints "FORGE_DIR=$FORGE_DIR" as its last line and exits with exitCode; it returns the path.
// The FORGE_DIR line goes to standard error: S67 R18 counts a task completed only when every stdout line is JSON.
func writeFakeForgeBinary(t *testing.T, directory string, lines []string, exitCode int) string {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("shell scripts are not run on Windows")
	}
	script := "#!/bin/sh\n"
	for _, line := range lines {
		script += "echo '" + line + "'\n"
	}
	script += "echo \"FORGE_DIR=$FORGE_DIR\" >&2\n"
	script += fmt.Sprintf("exit %d\n", exitCode)
	scriptPath := filepath.Join(directory, "fake-forge.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

// waveEightEditScript reads <dir>/core_script.json, lets edit change it, and writes it back.
func waveEightEditScript(t *testing.T, workingDirectory string, edit func(script map[string]any)) {
	t.Helper()

	scriptPath := filepath.Join(workingDirectory, "core_script.json")
	content, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("could not read the script: %v", err)
	}
	var script map[string]any
	if err := json.Unmarshal(content, &script); err != nil {
		t.Fatalf("the script is not JSON: %v", err)
	}
	edit(script)
	encoded, err := json.Marshal(script)
	if err != nil {
		t.Fatalf("could not encode the script: %v", err)
	}
	if err := os.WriteFile(scriptPath, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

// waveEightAppendCoreEntries adds entries to the end of the script's "core" list.
func waveEightAppendCoreEntries(t *testing.T, workingDirectory string, entries ...map[string]any) {
	t.Helper()

	waveEightEditScript(t, workingDirectory, func(script map[string]any) {
		coreEntries, _ := script["core"].([]any)
		for _, entry := range entries {
			coreEntries = append(coreEntries, entry)
		}
		script["core"] = coreEntries
	})
}

// waveEightPrependCoreEntries puts entries at the start of the script's "core" list, so they win over catch-all entries.
func waveEightPrependCoreEntries(t *testing.T, workingDirectory string, entries ...map[string]any) {
	t.Helper()

	waveEightEditScript(t, workingDirectory, func(script map[string]any) {
		coreEntries, _ := script["core"].([]any)
		prepended := []any{}
		for _, entry := range entries {
			prepended = append(prepended, entry)
		}
		script["core"] = append(prepended, coreEntries...)
	})
}

// waveEightPrependJudgeEntry puts an entry at the start of the script's "judge" list, so it wins over catch-all entries.
func waveEightPrependJudgeEntry(t *testing.T, workingDirectory string, entry map[string]any) {
	t.Helper()

	waveEightEditScript(t, workingDirectory, func(script map[string]any) {
		judgeEntries, _ := script["judge"].([]any)
		script["judge"] = append([]any{entry}, judgeEntries...)
	})
}

// waveEightBuilderEntry is a scripted builder answer for one node body, usable maxUses times (0 = without limit).
func waveEightBuilderEntry(nodeID string, kind string, bodyTS string, sessionID string, maxUses int) map[string]any {
	promptText := ""
	if kind == "llm" {
		promptText = "Write one post of at most 280 characters in the brand voice.\n" // llm nodes need a prompt
	}
	entry := waveFiveCoreEntry("builder", fmt.Sprintf("TASK: small_function: write one function with a sample input and output for node %s", nodeID),
		"body written", sessionID, map[string]any{"node_id": nodeID, "body_ts": bodyTS, "prompt_md": promptText, "notes": "e2e fixture",
			"plan": map[string]any{
				"plan":      []any{map[string]any{"step": "implement", "serves": []string{"R1", "R2", "R3"}, "because": "writes the one function"}},
				"conflicts": []any{}, "missing": []any{},
			}})
	entry["max_uses"] = maxUses
	return entry
}

// waveEightBreakGuardBody keeps the marker line of the built guard body and replaces the rest with bodyTS.
func waveEightBreakGuardBody(t *testing.T, workingDirectory string, bodyTS string) {
	t.Helper()

	bodyPath := filepath.Join(workingDirectory, "src", "nodes", "guard", "body.ts")
	content, err := os.ReadFile(bodyPath)
	if err != nil {
		t.Fatalf("could not read the guard body: %v", err)
	}
	markerLine := strings.SplitN(string(content), "\n", 2)[0]
	if err := os.WriteFile(bodyPath, []byte(markerLine+"\n"+bodyTS), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waveEightListBlockedReports returns the paths of every .forge/reports/blocked-*.json file.
func waveEightListBlockedReports(t *testing.T, workingDirectory string) []string {
	t.Helper()

	paths, err := filepath.Glob(filepath.Join(workingDirectory, ".forge", "reports", "blocked-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

// S62 T35 (R13, R14; spec T06): verify --layer L1 repairs a failing node through the scripted builder.
// The failing node is the guard, not the draft: a guard that passes everything fails its three mutants on every run
// without needing the fixture LLM (S68 test-stage decision, see the manifest).
func TestVerifyRepairsAFailingNodeWithTheScriptedBuilder(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenFullLadderEnvironment(t, workingDirectory)
	waveEightBreakGuardBody(t, workingDirectory, waveEightGuardPassesEverythingTS("broken guard"))
	waveEightAppendCoreEntries(t, workingDirectory, waveEightBuilderEntry("guard", "check", waveSixGuardBodyTS, "sess-fix-guard", 1))

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "verify", "--layer", "L1")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if !strings.Contains(standardOutput, "fix loop: 1 of 3 tries used") {
		t.Errorf("expected the fix loop line in:\n%s", standardOutput)
	}
	body, err := os.ReadFile(filepath.Join(workingDirectory, "src", "nodes", "guard", "body.ts"))
	if err != nil || !strings.Contains(string(body), "no_duplicate_last_30d") {
		t.Errorf("expected the repaired guard body on disk, got %v: %s", err, body)
	}
}

// S62 T36 (R19, R20; spec T07): when every builder answer still fails, verify exits 7 and saves a blocked report.
// The two answers differ by a comment, because an identical answer stops the loop as repeated_fix (S62 R14).
func TestVerifyWritesABlockedReportWhenTheFixBudgetRunsOut(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenFullLadderEnvironment(t, workingDirectory)
	waveEightBreakGuardBody(t, workingDirectory, waveEightGuardPassesEverythingTS("broken guard"))
	waveEightAppendCoreEntries(t, workingDirectory,
		waveEightBuilderEntry("guard", "check", waveEightGuardPassesEverythingTS("attempt one"), "sess-fix-1", 1),
		waveEightBuilderEntry("guard", "check", waveEightGuardPassesEverythingTS("attempt two"), "sess-fix-2", 1))

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "verify", "--layer", "L1", "--fix-budget", "2")

	if exitCode != 7 {
		t.Fatalf("expected exit 7, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	reportPaths := waveEightListBlockedReports(t, workingDirectory)
	if len(reportPaths) != 1 {
		t.Fatalf("expected one reports/blocked-*.json, got %v", reportPaths)
	}
	content, err := os.ReadFile(reportPaths[0])
	if err != nil {
		t.Fatal(err)
	}
	var blockedReport verifymodels.BlockedReport
	if err := json.Unmarshal(content, &blockedReport); err != nil {
		t.Fatalf("the blocked report is not JSON: %v", err)
	}
	if blockedReport.NodeID != "guard" || blockedReport.Assertion == "" || len(blockedReport.Attempts) != 2 || blockedReport.TriesUsed != 2 {
		t.Errorf("expected node guard, an assertion and 2 attempts, got %+v", blockedReport)
	}
}

// waveEightFileHash returns the SHA-256 of a file, as hex text.
func waveEightFileHash(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("could not read %s: %v", path, err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(content))
}

// waveEightDeployedProjectWithProposal deploys an accepted project, marks it live and scripts the architect and the
// builder of one `forge update`. It returns the environment of the project.
func waveEightDeployedProjectWithProposal(t *testing.T, workingDirectory string) []string {
	t.Helper()

	environment := append(waveSevenAcceptedProject(t, workingDirectory), "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	waveEightMarkDeploymentLive(t, workingDirectory)
	newSpec := waveSixBuildableSpec(t)
	for nodeIndex := range newSpec.Nodes {
		if newSpec.Nodes[nodeIndex].ID == "draft" {
			newSpec.Nodes[nodeIndex].Retry.Max = 2
		}
	}
	proposal := map[string]any{"schema_version": 1, "summary": "Also post to LinkedIn with a smaller retry budget.", "spec": newSpec}
	entries := []map[string]any{waveFiveCoreEntry("architect", "You are updating a deployed Forge workflow", "proposal ready", "sess-update", proposal)}
	for _, node := range waveSixBodyNodes {
		entries = append(entries, waveEightBuilderEntry(node.id, node.kind, node.bodyTS, "sess-update-"+node.id, 0))
	}
	waveEightAppendCoreEntries(t, workingDirectory, entries...)
	return environment
}

// S63 T33 (R01, R33, R35; spec T08): a deployed project goes through update, check and abort on the real binary.
func TestUpdateFlowOnRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveEightDeployedProjectWithProposal(t, workingDirectory)
	originalSpecHash := waveEightFileHash(t, filepath.Join(workingDirectory, ".forge", "spec.yaml"))

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "update", "also post to LinkedIn")

	if exitCode != 0 {
		t.Fatalf("expected update exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	var record struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("updates", "current", "update.json")), &record); err != nil {
		t.Fatalf("update.json is not JSON: %v", err)
	}
	if record.Status != "canary" {
		t.Errorf("expected update status canary, got %q", record.Status)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "updates", "current", "candidate")); err != nil {
		t.Errorf("expected the candidate files under updates/current/candidate: %v", err)
	}
	checkOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--check")
	if !strings.Contains(strings.ToLower(checkOutput), "canary") {
		t.Errorf("expected the canary progress in:\n%s", checkOutput)
	}
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--abort")
	if finalSpecHash := waveEightFileHash(t, filepath.Join(workingDirectory, ".forge", "spec.yaml")); finalSpecHash != originalSpecHash {
		t.Errorf("expected the live spec to be back to %s after abort, got %s", originalSpecHash, finalSpecHash)
	}
}

// waveEightAdoptFixture returns the path of a fixture of tests/internal/services/adopt/testdata/adopt.
func waveEightAdoptFixture(t *testing.T, fileName string) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not find this test file's folder")
	}
	return filepath.Join(filepath.Dir(thisFile), "..", "internal", "services", "adopt", "testdata", "adopt", fileName)
}

// waveEightCopyAdoptFixture copies an adopt fixture into the working folder and returns the file name used there.
func waveEightCopyAdoptFixture(t *testing.T, workingDirectory string, fileName string) string {
	t.Helper()

	content, err := os.ReadFile(waveEightAdoptFixture(t, fileName))
	if err != nil {
		t.Fatalf("could not read the fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workingDirectory, fileName), content, 0o644); err != nil {
		t.Fatal(err)
	}
	return fileName
}

// waveEightInitProject runs forge init in the working folder with the plain wave 8 environment.
func waveEightInitProject(t *testing.T, workingDirectory string) []string {
	t.Helper()

	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_DEPLOYER=fake")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "init", "demo", "--goal", "reply to leads")
	saveE2EOpenRouterKey(t, workingDirectory)
	return environment
}

// S64 T25 (R05, R13, R14; spec T09): forge adopt imports an n8n workflow, and a second adopt exits 4.
func TestAdoptN8nWorkflowOnRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveEightInitProject(t, workingDirectory)
	fileName := waveEightCopyAdoptFixture(t, workingDirectory, "lead_reply.n8n.json")

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "adopt", fileName)

	if exitCode != 0 && exitCode != 6 {
		t.Fatalf("expected exit 0 or 6, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if !strings.Contains(standardOutput, "L0:") {
		t.Errorf("expected an L0 line in:\n%s", standardOutput)
	}
	if intentText := string(readForgeFile(t, workingDirectory, "intent.yaml")); !strings.Contains(intentText, "assumed: true") {
		t.Errorf("expected assumed: true in intent.yaml:\n%s", intentText)
	}
	readForgeFile(t, workingDirectory, "spec.yaml")
	reportFiles, err := os.ReadDir(filepath.Join(workingDirectory, ".forge", "reports"))
	if err != nil || len(reportFiles) == 0 {
		t.Errorf("expected a report file under .forge/reports, got %v (error %v)", reportFiles, err)
	}
	_, _, secondExit := runForgeWithEnvironment(t, workingDirectory, environment, "adopt", fileName)
	if secondExit != 4 {
		t.Errorf("expected the second adopt to exit 4, got %d", secondExit)
	}
}

// waveEightSeedClaimPage saves the page text and its final URL in the page cache, so no network is used.
func waveEightSeedClaimPage(t *testing.T, workingDirectory string, pageText string) {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	pageCacheRepository := researchrepositories.NewPageCacheRepository(forgeFileStore)
	if err := pageCacheRepository.SavePageFinalURL(waveEightQuoteURL, waveEightQuoteURL); err != nil {
		t.Fatalf("could not save the page URL: %v", err)
	}
	if err := pageCacheRepository.SavePageText(waveEightQuoteURL, pageText); err != nil {
		t.Fatalf("could not save the page text: %v", err)
	}
}

// waveEightResearcherEntry is the scripted researcher answer for one claim of facet platform that cites the seeded page.
func waveEightResearcherEntry(claimText string, quote string) map[string]any {
	answer := map[string]any{"facet": "platform", "claims": []any{map[string]any{
		"fact": claimText, "meaning": "Use this rule in the workflow", "level": "must", "applies_to": []string{"publish"},
		"sources": []any{map[string]any{"url": waveEightQuoteURL, "quote": quote,
			"published": time.Now().UTC().Format("2006-01"), "primary": true}},
	}}}
	return waveFiveCoreEntry("researcher", "", "claim rechecked", "sess-recheck", answer)
}

// waveEightQuoteJudgeEntry is the scripted judge answer that says every quote supports its claim.
func waveEightQuoteJudgeEntry() map[string]any {
	return map[string]any{"rubric_contains": "Quote support rubric", "materials_contains": "", "max_uses": 0,
		"result": map[string]any{"verdict": map[string]any{"verdict": "supports", "reason": "the page says it"},
			"model_family": "gpt", "fell_back": false, "usage": waveFiveUsage}}
}

// S65 T22 (R24, R10; spec T10): a stale claim is confirmed with the scripted researcher, scripted judge and cached page.
func TestClaimsRecheckConfirmsAStaleClaimWithScriptedCore(t *testing.T) {
	workingDirectory := t.TempDir()
	waveEightInitProject(t, workingDirectory)
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	claims := testutil.NewXPostingClaims()
	claims[0].Stale = true
	if err := researchrepositories.NewResearchRepository(forgeFileStore).AppendClaims(claims); err != nil {
		t.Fatalf("could not seed the claims: %v", err)
	}
	waveEightSeedClaimPage(t, workingDirectory, "Rate limits. "+waveEightOldQuote+". Other text.")
	script := map[string]any{"schema_version": 1,
		"core":  []any{waveEightResearcherEntry(claims[0].Fact, waveEightOldQuote)},
		"judge": []any{waveEightQuoteJudgeEntry()}}
	encoded, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	environment := scriptedWaveEightEnvironment(t, workingDirectory, string(encoded))

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "claims", "recheck")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if !strings.Contains(strings.Join(strings.Fields(standardOutput), " "), "C7 confirmed") {
		t.Errorf("expected 'C7  confirmed' in:\n%s", standardOutput)
	}
	claimsText := readForgeFile(t, workingDirectory, "research/claims.jsonl")
	var storedClaims []researchmodels.Claim
	for _, line := range strings.Split(strings.TrimSpace(string(claimsText)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var claim researchmodels.Claim
		if err := json.Unmarshal([]byte(line), &claim); err != nil {
			t.Fatalf("could not read the saved claim: %v\n%s", err, line)
		}
		storedClaims = append(storedClaims, claim)
	}
	if len(storedClaims) != 1 {
		t.Fatalf("could not read the claims back: %d claims", len(storedClaims))
	}
	if storedClaims[0].Stale || storedClaims[0].CheckedAt == nil {
		t.Errorf("expected C7 not stale and checked, got %+v", storedClaims[0])
	}
}

// S65 T23 (R22, R23; spec T11): after the researcher finds a new limit for the claim bound by publish, deploy exits 7.
func TestDeployStopsWhenABoundClaimChanged(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := append(waveSevenAcceptedProject(t, workingDirectory), "FORGE_DEPLOYER=fake")
	waveEightSeedClaimPage(t, workingDirectory, "Rate limits. "+waveEightNewQuote+". Other text.")
	waveEightAppendCoreEntries(t, workingDirectory,
		waveEightResearcherEntry("The X API allows 50 posts per user in each 15-minute window", waveEightNewQuote))
	waveEightPrependJudgeEntry(t, workingDirectory, waveEightQuoteJudgeEntry())
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "claims", "recheck")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "deploy", "--target", "local-cron")

	if exitCode != 7 || !strings.Contains(errorOutput, "C7") {
		t.Errorf("expected exit 7 naming C7, got %d: %s", exitCode, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "deploy", "deployment.json")); err == nil {
		t.Error("expected the blocked deploy to leave no deployment record")
	}
	if _, _, runsExit := runForgeWithEnvironment(t, workingDirectory, environment, "runs"); runsExit != 0 {
		t.Errorf("expected forge runs to pass straight through with exit 0, got %d", runsExit)
	}
}

// waveEightSeedBenchTask makes <runDirectory>/<taskID>/workspace, with a Forge folder holding a project state and one
// event when withForgeFolder is true.
func waveEightSeedBenchTask(t *testing.T, runDirectory string, taskID string, withForgeFolder bool) {
	t.Helper()

	workspaceDirectory := filepath.Join(runDirectory, taskID, "workspace")
	if err := os.MkdirAll(workspaceDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	if !withForgeFolder {
		return
	}
	environment := forgeEnvironment(workspaceDirectory, "FORGE_PROJECT_DIR="+workspaceDirectory)
	waveFiveRunExpecting(t, workspaceDirectory, environment, 0, "init", "demo", "--goal", "bench task")
	eventRepository := sharedrepositories.NewEventRepository(storage.NewLocalFileStore(filepath.Join(workspaceDirectory, ".forge")))
	event := types.Event{At: time.Now().UTC(), RunID: "run-1", Type: eventadapters.EventTypeRunStarted, Data: json.RawMessage(`{"task":"bench"}`), SchemaVersion: 1}
	if err := eventRepository.AppendEvent(event); err != nil {
		t.Fatalf("could not append the event: %v", err)
	}
}

// S66 T21 (R19, R15; spec T12): the scorecard over a seeded run folder withholds its headline for a task without a Forge folder.
func TestBenchScoreReadsASeededRunDirectory(t *testing.T) {
	workingDirectory := t.TempDir()
	runDirectory := filepath.Join(workingDirectory, "run-20261128T090000-ab12cd")
	waveEightSeedBenchTask(t, runDirectory, "job-search-agent", true)
	waveEightSeedBenchTask(t, runDirectory, "x-scheduled-posts", false)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)

	blockedOutput, blockedErrors, blockedExit := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "score", runDirectory,
		"--task", "job-search-agent", "--task", "x-scheduled-posts", "--skip-citation-check")

	if blockedExit != 7 {
		t.Fatalf("expected exit 7, got %d\nstdout: %s\nstderr: %s", blockedExit, blockedOutput, blockedErrors)
	}
	if !strings.Contains(blockedOutput, "x-scheduled-posts: BLOCKED (no_project_state)") || !strings.Contains(blockedOutput, "Headline withheld") {
		t.Errorf("expected the blocked row and the withheld line in:\n%s", blockedOutput)
	}
	scoredOutput, scoredErrors, scoredExit := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "score", runDirectory,
		"--task", "job-search-agent", "--skip-citation-check")
	if scoredExit != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", scoredExit, scoredOutput, scoredErrors)
	}
	if !strings.Contains(scoredOutput, "Hidden-requirement recall:") || !strings.Contains(scoredOutput, "Citation support: not run") {
		t.Errorf("expected the headline lines in:\n%s", scoredOutput)
	}
}

// waveEightOnlyRunDirectory returns the one <dir>/.forge-bench/runs/<run-id> folder.
func waveEightOnlyRunDirectory(t *testing.T, workingDirectory string) string {
	t.Helper()

	runFolders, err := filepath.Glob(filepath.Join(workingDirectory, ".forge-bench", "runs", "*"))
	if err != nil || len(runFolders) != 1 {
		t.Fatalf("expected one run folder, got %v (error %v)", runFolders, err)
	}
	return runFolders[0]
}

// waveEightReadRunStatus returns the "status" field of <runDirectory>/run.json.
func waveEightReadRunStatus(t *testing.T, runDirectory string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(runDirectory, "run.json"))
	if err != nil {
		t.Fatalf("could not read run.json: %v", err)
	}
	var run struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(content, &run); err != nil {
		t.Fatalf("run.json is not JSON: %v", err)
	}
	return run.Status
}

// S67 T31 (R06, R14, R19, R23; spec T13): forge bench run with a fake forge binary writes the run folder.
// The working folder has a space in its name (finder E16).
func TestBenchRunWithFakeForgeBinaryWritesRunFolder(t *testing.T) {
	workingDirectory := filepath.Join(t.TempDir(), "bench project")
	if err := os.MkdirAll(workingDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeBinary := writeFakeForgeBinary(t, workingDirectory, []string{`{"type":"run_started"}`, `{"type":"run_finished"}`}, 8)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment,
		"bench", "run", "--binary", fakeBinary, "--filter", "job-search-agent")

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	runDirectory := waveEightOnlyRunDirectory(t, workingDirectory)
	if status := waveEightReadRunStatus(t, runDirectory); status != "completed" {
		t.Errorf("expected run status completed, got %q", status)
	}
	savedLines := waveSixReadLines(t, filepath.Join(runDirectory, "job-search-agent--crewai", "stdout.jsonl"))
	if len(savedLines) != 2 {
		t.Errorf("expected two saved stdout lines, got %v", savedLines)
	}
	savedErrors, err := os.ReadFile(filepath.Join(runDirectory, "job-search-agent--crewai", "stderr.log"))
	if err != nil {
		t.Fatalf("could not read stderr.log: %v", err)
	}
	expectedSuffix := filepath.Join("runs", filepath.Base(runDirectory), "job-search-agent--crewai", "workspace", ".forge")
	if !strings.Contains(string(savedErrors), "FORGE_DIR=") || !strings.Contains(string(savedErrors), expectedSuffix) {
		t.Errorf("expected the child's FORGE_DIR to end with %s, got:\n%s", expectedSuffix, savedErrors)
	}
}

// S67 T32 (R17, R24; spec T14): a child that exits 9 makes the task error_infra and the run incomplete, exit 9.
func TestBenchRunWithDependencyFailureExitsNine(t *testing.T) {
	workingDirectory := t.TempDir()
	fakeBinary := writeFakeForgeBinary(t, workingDirectory, []string{`{"type":"error"}`}, 9)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment,
		"bench", "run", "--binary", fakeBinary, "--filter", "job-search-agent")

	if exitCode != 9 {
		t.Fatalf("expected exit 9, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if !strings.Contains(standardOutput, "error_infra") || !strings.Contains(standardOutput, "dependency_unavailable") {
		t.Errorf("expected error_infra and dependency_unavailable in the summary:\n%s", standardOutput)
	}
	runDirectory := waveEightOnlyRunDirectory(t, workingDirectory)
	if status := waveEightReadRunStatus(t, runDirectory); status != "incomplete" {
		t.Errorf("expected run status incomplete, got %q", status)
	}
}

// S59 T23 (R14; spec T15): a task folder whose version 2 task misses required v2 fields stops forge bench run and the error names the file.
func TestBenchRunRefusesABrokenTaskFolder(t *testing.T) {
	workingDirectory := t.TempDir()
	tasksDirectory := filepath.Join(workingDirectory, "my-tasks")
	taskDirectory := filepath.Join(tasksDirectory, "broken-task")
	if err := os.MkdirAll(taskDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	taskYAML := "schema_version: 2\nid: broken-task\nrequest: \"Do something.\"\n"
	if err := os.WriteFile(filepath.Join(taskDirectory, "task.yaml"), []byte(taskYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeBinary := writeFakeForgeBinary(t, workingDirectory, []string{`{"type":"run_started"}`}, 0)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment,
		"bench", "run", "--binary", fakeBinary, "--tasks", tasksDirectory)

	if exitCode == 0 {
		t.Fatalf("expected a non-zero exit, got 0 with stderr %q", errorOutput)
	}
	if !strings.Contains(errorOutput, "task.yaml") {
		t.Errorf("expected the file name task.yaml in stderr, got %q", errorOutput)
	}
}

// S68 T16 (R03; E01): a bad FORGE_FIX_MAX_TRIES never stops forge version.
func TestForgeVersionWorksWithABadFixBudget(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_FIX_MAX_TRIES=abc")

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "version")

	if exitCode != 0 || errorOutput != "" {
		t.Errorf("expected exit 0 and empty stderr, got %d and %q", exitCode, errorOutput)
	}
	if standardOutput == "" {
		t.Error("expected forge version to print the version")
	}
}

// S68 T27 (E30): a --tasks folder that does not exist stops forge bench run with a non-zero exit and writes no run folder.
func TestBenchRunWithAMissingTasksFolderExitsNonZero(t *testing.T) {
	workingDirectory := t.TempDir()
	fakeBinary := writeFakeForgeBinary(t, workingDirectory, []string{`{"type":"run_started"}`}, 0)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment,
		"bench", "run", "--binary", fakeBinary, "--tasks", filepath.Join(workingDirectory, "no-such-folder"))

	if exitCode == 0 || errorOutput == "" || strings.Contains(errorOutput, "unknown command") {
		t.Errorf("expected a non-zero exit and an error about the tasks folder, got %d and %q", exitCode, errorOutput)
	}
	runFolders, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge-bench", "runs", "*", "*", "workspace"))
	if len(runFolders) != 0 {
		t.Errorf("expected no task workspace to be made, got %v", runFolders)
	}
}

// S68 T28 (E39, R38, R05): update --check and --abort without an update, and update without a deployment, exit 3.
func TestUpdateWithoutAnUpdateOrADeploymentExitsNotFound(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveEightInitProject(t, workingDirectory)

	for _, arguments := range [][]string{{"update", "--check"}, {"update", "--abort"}, {"update", "also post to LinkedIn"}} {
		_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)

		if exitCode != 3 {
			t.Errorf("forge %s: expected exit 3, got %d: %s", strings.Join(arguments, " "), exitCode, errorOutput)
		}
	}
}

// S68 T29 (E40): forge adopt refuses a file that is not an n8n workflow and an unknown --kind, both with exit 2.
func TestAdoptRefusesACorruptFileAndAnUnknownKind(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveEightInitProject(t, workingDirectory)
	if err := os.WriteFile(filepath.Join(workingDirectory, "broken.n8n.json"), []byte("{this is not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	goodFile := waveEightCopyAdoptFixture(t, workingDirectory, "lead_reply.n8n.json")

	_, corruptErrors, corruptExit := runForgeWithEnvironment(t, workingDirectory, environment, "adopt", "broken.n8n.json", "--kind", "n8n")
	_, kindErrors, kindExit := runForgeWithEnvironment(t, workingDirectory, environment, "adopt", goodFile, "--kind", "bogus")

	if corruptExit != 2 {
		t.Errorf("expected exit 2 for a corrupt file, got %d: %s", corruptExit, corruptErrors)
	}
	if kindExit != 2 {
		t.Errorf("expected exit 2 for an unknown kind, got %d: %s", kindExit, kindErrors)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "spec.yaml")); err == nil {
		t.Error("expected a refused adopt to write no spec.yaml")
	}
}

// waveEightScriptUnchangedRecheck scripts the claim re-check that `forge deploy` now runs first (S65 R23):
// the researcher answers with the seeded claim unchanged, the judge accepts its quote, and the page is cached.
func waveEightScriptUnchangedRecheck(t *testing.T, workingDirectory string) {
	t.Helper()

	waveEightSeedClaimPage(t, workingDirectory, "Rate limits. "+waveEightOldQuote+". Other text.")
	waveEightAppendCoreEntries(t, workingDirectory,
		waveEightResearcherEntry(testutil.NewXPostingClaims()[0].Fact, waveEightOldQuote))
	waveEightPrependJudgeEntry(t, workingDirectory, waveEightQuoteJudgeEntry())
}

// waveEightMarkDeploymentLive seeds a passed canary: forge update only starts on a live deployment (S63 R05).
func waveEightMarkDeploymentLive(t *testing.T, workingDirectory string) {
	t.Helper()

	deploymentPath := filepath.Join(workingDirectory, ".forge", "deploy", "deployment.json")
	content, err := os.ReadFile(deploymentPath)
	if err != nil {
		t.Fatalf("could not read the deployment record: %v", err)
	}
	var record map[string]any
	if err := json.Unmarshal(content, &record); err != nil {
		t.Fatalf("the deployment record is not JSON: %v", err)
	}
	record["status"] = "live"
	specHash, _ := record["spec_hash"].(string)
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deploymentPath, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	waveEightPointLiveVersionAtHash(t, workingDirectory, specHash)
}

// waveEightPointLiveVersionAtHash makes the seeded live version v1.1.0 record the deployed spec hash.
func waveEightPointLiveVersionAtHash(t *testing.T, workingDirectory string, specHash string) {
	t.Helper()

	seedPromotedVersions(t, workingDirectory)
	metaPath := filepath.Join(workingDirectory, ".forge", "versions", "v1.1.0", "meta.json")
	content, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatalf("could not read the version meta: %v", err)
	}
	var meta map[string]any
	if err := json.Unmarshal(content, &meta); err != nil {
		t.Fatalf("the version meta is not JSON: %v", err)
	}
	meta["spec_hash"] = specHash
	encoded, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(metaPath, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}
