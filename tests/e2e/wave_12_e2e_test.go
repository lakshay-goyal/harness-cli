//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// waveTwelveAuthFailureCode and waveTwelveOtherFailureCode are the error codes the fake node script reports.
const (
	waveTwelveAuthFailureCode  = "unauthorized"
	waveTwelveOtherFailureCode = "node_crashed"
)

// requireNodeForWaveTwelve skips the test with "node >= 22.18 not available" when Node is missing or older (R17).
func requireNodeForWaveTwelve(t *testing.T) {
	t.Helper()

	requireNodeForJourney(t)
}

// waveTwelveInitProject runs forge init in a fresh project folder and returns the environment.
func waveTwelveInitProject(t *testing.T, workingDirectory string, extraVariables ...string) []string {
	t.Helper()

	environment := forgeEnvironment(workingDirectory, append([]string{"FORGE_PROJECT_DIR=" + workingDirectory}, extraVariables...)...)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "init", "demo", "--goal", waveFiveGoal)
	saveE2EOpenRouterKey(t, workingDirectory)
	return environment
}

// waveTwelveWriteSpec writes the x-posting spec fixture to <dir>/.forge/<relativePath> and returns its hash.
func waveTwelveWriteSpec(t *testing.T, workingDirectory string, relativePath string) string {
	t.Helper()

	specBytes := testutil.SpecTestdata(t, "x_posting_valid.yaml")
	if err := os.MkdirAll(filepath.Join(workingDirectory, ".forge", filepath.Dir(relativePath)), 0o755); err != nil {
		t.Fatal(err)
	}
	writeForgeFile(t, workingDirectory, relativePath, specBytes)
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	specService := design.NewSpecService(designrepositories.NewSpecRepository(forgeFileStore), testutil.DiscardLogger())
	spec, err := specService.GetSpec(relativePath)
	if err != nil {
		t.Fatalf("could not load the spec: %v", err)
	}
	specHash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return specHash
}

// waveTwelveSeedNorthStarFolder builds one project folder for the north star metric: deployed deployedDaysAgo days
// ago, live, with runs whose last status is lastRunStatus, an accepted gate and thumbs-up labels.
func waveTwelveSeedNorthStarFolder(t *testing.T, projectDirectory string, deployedDaysAgo int, lastRunStatus string) {
	t.Helper()

	if err := os.MkdirAll(projectDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(projectDirectory, ".forge"))
	specHash := strings.Repeat("ab", 32)
	state := &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: filepath.Base(projectDirectory),
		Goal: "goal", Phase: sharedmodels.PhaseMonitor, Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{},
		Gates: []sharedmodels.GateRecord{{Gate: sharedmodels.GateSimulationAccepted, Decision: sharedmodels.GateDecisionApproved,
			DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: now.Add(-30 * 24 * time.Hour)}},
		CreatedAt: now.Add(-40 * 24 * time.Hour), UpdatedAt: now.Add(-30 * 24 * time.Hour)}
	if err := sharedrepositories.NewProjectRepository(forgeFileStore).SaveProjectState(state); err != nil {
		t.Fatalf("could not save the state: %v", err)
	}
	report := &verifymodels.VerifyReport{SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion, Workflow: "demo", SpecHash: specHash,
		Verdict: verifymodels.VerdictPass, Layers: map[string]verifymodels.LayerResult{}, CreatedAt: now.Add(-25 * 24 * time.Hour)}
	if _, err := verifyrepositories.NewReportRepository(forgeFileStore).SaveReport(report); err != nil {
		t.Fatalf("could not save the report: %v", err)
	}
	deployment := &deploymodels.Deployment{SchemaVersion: deploymodels.CurrentDeploymentSchemaVersion, Target: deploymodels.DeployTargetLocalCron,
		Status: deploymodels.DeploymentStatusLive, SpecHash: specHash, DeployedAt: now.Add(-time.Duration(deployedDaysAgo) * 24 * time.Hour)}
	if err := deployrepositories.NewDeploymentRepository(forgeFileStore).SaveDeployment(deployment); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
	waveTwelveSeedRuns(t, forgeFileStore, now, deployedDaysAgo, lastRunStatus)
	label := verifymodels.AcceptanceLabel{SchemaVersion: verifymodels.CurrentAcceptanceLabelSchemaVersion, Session: 1, SampleID: "S01",
		OutputID: "ledger:1", Kind: verifymodels.AcceptanceSampleKindRepresentative, Shown: "shown", Verdict: verifymodels.AcceptanceVerdictPass, Accepted: true}
	if err := verifyrepositories.NewAcceptanceRepository(forgeFileStore).AppendAcceptanceLabels([]verifymodels.AcceptanceLabel{label}); err != nil {
		t.Fatalf("could not save the labels: %v", err)
	}
}

// waveTwelveSeedRuns writes one run a day for the last six days (or fewer when the deployment is younger).
func waveTwelveSeedRuns(t *testing.T, forgeFileStore types.FileStore, now time.Time, deployedDaysAgo int, lastRunStatus string) {
	t.Helper()

	runRepository := deployrepositories.NewRunRepository(forgeFileStore)
	for dayNumber := 6; dayNumber >= 1; dayNumber-- {
		if dayNumber > deployedDaysAgo {
			continue
		}
		status := deploymodels.RunStatusSucceeded
		if dayNumber == 1 {
			status = lastRunStatus
		}
		startedAt := now.Add(-time.Duration(dayNumber) * 24 * time.Hour)
		entry := deploymodels.RunIndexEntry{SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion, RunID: "run-0" + string(rune('0'+dayNumber)),
			Status: status, Trigger: deploymodels.RunTriggerSchedule, StartedAt: startedAt, RecordedAt: startedAt}
		if err := runRepository.AppendRunIndexEntry(entry); err != nil {
			t.Fatalf("could not append a run: %v", err)
		}
	}
}

// waveTwelveFileBytes reads every file under root into a map of relative path to bytes.
func waveTwelveFileBytes(t *testing.T, root string) map[string]string {
	t.Helper()

	contents := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkError error) error {
		if walkError != nil || info.IsDir() {
			return walkError
		}
		fileBytes, readError := os.ReadFile(path)
		contents[path] = string(fileBytes)
		return readError
	})
	if err != nil {
		t.Fatal(err)
	}
	return contents
}

// S74 T28 (R01, R04, R14): three folders (kept, not kept, deployed 3 days ago) give 50% (1 of 2 eligible); the folders are unchanged.
func TestNorthStarMetricOverThreeProjectFolders(t *testing.T) {
	workingDirectory := t.TempDir()
	keptFolder := filepath.Join(workingDirectory, "kept")
	notKeptFolder := filepath.Join(workingDirectory, "not-kept")
	youngFolder := filepath.Join(workingDirectory, "young")
	waveTwelveSeedNorthStarFolder(t, keptFolder, 20, deploymodels.RunStatusSucceeded)
	waveTwelveSeedNorthStarFolder(t, notKeptFolder, 20, deploymodels.RunStatusFailed)
	waveTwelveSeedNorthStarFolder(t, youngFolder, 3, deploymodels.RunStatusSucceeded)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	before := waveTwelveFileBytes(t, workingDirectory)

	textOutput, textErrors, textExit := runForgeWithEnvironment(t, workingDirectory, environment, "metrics", "north-star", keptFolder, notKeptFolder, youngFolder)
	jsonOutput, _, jsonExit := runForgeWithEnvironment(t, workingDirectory, environment, "metrics", "north-star", "--json", keptFolder, notKeptFolder, youngFolder)

	if textExit != 0 || !strings.Contains(textOutput, "50% (1 of 2 eligible)") {
		t.Errorf("expected exit 0 and the 50%% rate, got %d:\n%s\n%s", textExit, textOutput, textErrors)
	}
	var decoded map[string]any
	if jsonExit != 0 || json.Unmarshal([]byte(jsonOutput), &decoded) != nil || decoded["rate_text"] != "50% (1 of 2 eligible)" {
		t.Errorf("expected --json to agree, got exit %d:\n%s", jsonExit, jsonOutput)
	}
	after := waveTwelveFileBytes(t, workingDirectory)
	if len(before) != len(after) {
		t.Errorf("the metric changed the number of files: %d before, %d after", len(before), len(after))
	}
	for path, content := range before {
		if after[path] != content {
			t.Errorf("the metric changed %s", path)
		}
	}
}

// S74 T29 (R03): a missing folder exits 3 and names the folder.
func TestNorthStarMetricWithMissingFolderExitsThree(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "metrics", "north-star", "/nope")

	if exitCode != 3 || !strings.Contains(errorOutput, "/nope") {
		t.Errorf("expected exit 3 naming /nope, got %d: %s", exitCode, errorOutput)
	}
}

// waveTwelveExecWithAblation runs the scripted pipeline up to simulate with one ablation inside a ForgeBench task
// workspace (S75 Q13) and returns the workspace folder and the environment.
func waveTwelveExecWithAblation(t *testing.T, ablation string) (string, []string) {
	t.Helper()

	workspaceDirectory, layoutEnvironment := prepareBenchChildLayout(t, t.TempDir(), "job-search-agent")
	markerPath := filepath.Join(workspaceDirectory, benchrepositories.BenchWorkspaceMarkerFileName)
	if err := os.WriteFile(markerPath, []byte("job-search-agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	environment := append(waveTenPreparePipelineProject(t, workspaceDirectory), layoutEnvironment...)
	answersPath := writeAllGatesApprovedAnswers(t, workspaceDirectory)
	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workspaceDirectory, environment,
		"exec", "--json", "--answers", answersPath, "--ablation", ablation, "--stop-after", "simulate", "--", waveTenGoal)
	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	return workspaceDirectory, environment
}

// S75 T40 (R12, R13, R14, R17, R18; node): exec --ablation no-research runs to simulate with an ablated research gate.
func TestExecNoResearchRunsToSimulate(t *testing.T) {
	requireNodeForWaveTwelve(t)

	workingDirectory, environment := waveTwelveExecWithAblation(t, "no-research")

	auditText := waveFiveAuditText(t, workingDirectory)
	if !strings.Contains(auditText, "ablation_applied") || !strings.Contains(auditText, "ablated (no-research)") {
		t.Errorf("expected ablation_applied and the research gate note in the audit log:\n%s", auditText)
	}
	if simulateStatus := waveSevenPhaseStatus(t, workingDirectory, environment, "simulate"); simulateStatus != "passed" {
		t.Errorf("expected simulate passed, got %q", simulateStatus)
	}
	waveTwelveRequireEmptyResearch(t, filepath.Join(workingDirectory, ".forge", "research"))
}

// waveTwelveRequireEmptyResearch checks the no-research gap service's files: they exist, hold no steps and no gaps,
// and no facet run left a page behind (S75 T40).
func waveTwelveRequireEmptyResearch(t *testing.T, researchDirectory string) {
	t.Helper()

	var reference researchmodels.ReferenceWorkflow
	if err := json.Unmarshal(waveTwelveReadFileOrFail(t, filepath.Join(researchDirectory, "reference.json")), &reference); err != nil {
		t.Fatalf("reference.json is not a reference workflow: %v", err)
	}
	if len(reference.Steps) != 0 {
		t.Errorf("expected no reference steps, got %v", reference.Steps)
	}
	var gapList researchmodels.GapList
	if err := json.Unmarshal(waveTwelveReadFileOrFail(t, filepath.Join(researchDirectory, "gaps.json")), &gapList); err != nil {
		t.Fatalf("gaps.json is not a gap list: %v", err)
	}
	if len(gapList.Gaps) != 0 {
		t.Errorf("expected no gaps, got %v", gapList.Gaps)
	}
	if brief := string(waveTwelveReadFileOrFail(t, filepath.Join(researchDirectory, "brief.md"))); !strings.Contains(brief, "Research was skipped") {
		t.Errorf("expected the empty brief, got %q", brief)
	}
}

// S75 T41 (R19, R20, R26; node): exec --ablation l1-only reports layers L0 and L1 only and notes the verify gate.
func TestExecL1OnlyRunsToSimulate(t *testing.T) {
	requireNodeForWaveTwelve(t)

	workingDirectory, environment := waveTwelveExecWithAblation(t, "l1-only")

	report := waveSevenLatestReport(t, workingDirectory)
	if _, hasLayerThree := report.Layers[verifymodels.LayerL3]; hasLayerThree || len(report.Layers) != 2 {
		t.Errorf("expected the report to hold the layers L0 and L1 only, got %v", report.Layers)
	}
	if auditText := waveFiveAuditText(t, workingDirectory); !strings.Contains(auditText, "ablated (l1-only)") {
		t.Errorf("expected the verify gate note ablated (l1-only) in the audit log:\n%s", auditText)
	}
	if simulateStatus := waveSevenPhaseStatus(t, workingDirectory, environment, "simulate"); simulateStatus != "passed" {
		t.Errorf("expected simulate passed, got %q", simulateStatus)
	}
}

// S75 T42 (R03, R29, R33; node): an ablated A/A run is never shipped (exit 6, ablation recorded); an unknown name exits 2.
func TestBenchABWithAblationIsNeverShipped(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	baselinePath := buildForgeBinary(t, t.TempDir())
	candidatePath := buildForgeBinary(t, t.TempDir())
	environment := scriptedWaveEightEnvironment(t, workingDirectory, waveNineBenchABScript(t))

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "ab",
		"--baseline", baselinePath, "--candidate", candidatePath, "--filter", "job-search-agent", "--ablation", "l1-only", "--out", "out")

	if exitCode != 6 {
		t.Fatalf("expected exit 6 for an ablated candidate, got %d: %s", exitCode, errorOutput)
	}
	matches, _ := filepath.Glob(filepath.Join(workingDirectory, "out", "ab", "*", "ab_result.json"))
	if len(matches) != 1 {
		t.Fatalf("expected one ab_result.json, got %v", matches)
	}
	resultText := string(waveTwelveReadFileOrFail(t, matches[0]))
	if !strings.Contains(resultText, `"ablation"`) || !strings.Contains(resultText, `"ablated"`) {
		t.Errorf("expected ablation and ablated in the result:\n%s", resultText)
	}
	// The label belongs to the candidate arm's bench run (S75 R04), which S67's runner writes under the out folder.
	if !waveTwelveTreeMentions(t, filepath.Join(workingDirectory, "out"), "ab-candidate-l1-only") {
		t.Error("expected the candidate arm's bench run to carry the label ab-candidate-l1-only")
	}
	_, bogusErrors, bogusExit := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "ab",
		"--baseline", baselinePath, "--candidate", candidatePath, "--filter", "job-search-agent", "--ablation", "bogus", "--out", "bogus-out")
	if bogusExit != 2 {
		t.Errorf("expected exit 2 for an unknown ablation, got %d: %s", bogusExit, bogusErrors)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, "bogus-out", "ab")); err == nil {
		t.Error("expected no ab folder after an unknown ablation")
	}
}

// waveTwelveTreeMentions says whether any path or file content under root contains text.
func waveTwelveTreeMentions(t *testing.T, root string, text string) bool {
	t.Helper()

	found := false
	walkError := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if strings.Contains(path, text) {
			found = true
		}
		if info.IsDir() || found {
			return nil
		}
		fileBytes, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		found = strings.Contains(string(fileBytes), text)
		return nil
	})
	if walkError != nil {
		t.Fatalf("could not walk %s: %v", root, walkError)
	}
	return found
}

// waveTwelveReadFileOrFail returns the bytes of a file or fails the test.
func waveTwelveReadFileOrFail(t *testing.T, path string) []byte {
	t.Helper()

	fileBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return fileBytes
}

// S76 T31 (R01, R20): bench contribute without --consent exits 5 and creates no contributions folder.
func TestBenchContributeWithoutConsentWritesNothing(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveInitProject(t, workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "contribute", "run-20261209T010000-a1b2c3",
		"--category", "social_posting", "--difficulty", "medium")

	if exitCode != 5 {
		t.Errorf("expected exit 5 without --consent, got %d: %s", exitCode, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "contributions")); err == nil {
		t.Error("expected no .forge/contributions folder")
	}
}

// waveTwelveNodeScript writes a fake node command that prints one failed run summary with errorCode and exits 1.
func waveTwelveNodeScript(t *testing.T, directory string, errorCode string) string {
	t.Helper()

	scriptPath := filepath.Join(directory, "fake-node-"+errorCode+".sh")
	scriptText := "#!/bin/sh\nfor lastArgument; do :; done\n" +
		`echo "{\"run_id\":\"$lastArgument\",\"status\":\"failed\",\"error_code\":\"` + errorCode + `\"}"` + "\nexit 1\n"
	if err := os.WriteFile(scriptPath, []byte(scriptText), 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

// waveTwelveDeployedProject builds, accepts and deploys the x-posting project with the fake deployer (node).
func waveTwelveDeployedProject(t *testing.T, workingDirectory string) []string {
	t.Helper()

	requireNodeForWaveTwelve(t)
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	environment = append(environment, "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	return environment
}

// waveTwelveWithFakeNode returns the environment with the fake node command and the two fake secrets the spec
// needs, so a live run reaches the fake node instead of stopping on a missing secret. The model key is the saved
// OpenRouter key, not an environment variable (ADR 0008).
func waveTwelveWithFakeNode(environment []string, nodeScriptPath string) []string {
	return append(append([]string{}, environment...), "FORGE_NODE_COMMAND="+nodeScriptPath,
		"X_API_TOKEN=fake-x-token-0000", "GOOGLE_SHEETS_TOKEN=fake-sheets-token-0000")
}

// waveTwelveStartFailingRun starts one live run whose fake node fails with errorCode; it returns the exit code.
func waveTwelveStartFailingRun(t *testing.T, workingDirectory string, environment []string, errorCode string) int {
	t.Helper()

	failingEnvironment := waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, errorCode))
	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, failingEnvironment, "runs", "start")
	t.Logf("forge runs start exited %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	return exitCode
}

// waveTwelveNotificationLines returns the lines of .forge/notifications.jsonl; a missing file gives none.
func waveTwelveNotificationLines(t *testing.T, workingDirectory string) []string {
	t.Helper()

	notificationBytes, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "notifications.jsonl"))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(notificationBytes)), "\n")
}

// waveTwelveSetFailurePolicyEvents rewrites the on-list of the intent's failure_policy block.
func waveTwelveSetFailurePolicyEvents(t *testing.T, workingDirectory string, eventNames ...string) {
	t.Helper()

	intentPath := filepath.Join(workingDirectory, ".forge", "intent.yaml")
	keptLines := []string{}
	insideBlock := false
	for _, line := range strings.Split(string(waveTwelveReadFileOrFail(t, intentPath)), "\n") {
		isBlockLine := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "-") || strings.HasPrefix(line, "\t")
		if insideBlock && isBlockLine {
			continue
		}
		insideBlock = false
		if strings.HasPrefix(line, "failure_policy:") {
			insideBlock = true
			line = "failure_policy:\n  notify: email\n  on: [" + strings.Join(eventNames, ", ") + "]"
		}
		keptLines = append(keptLines, line)
	}
	if err := os.WriteFile(intentPath, []byte(strings.Join(keptLines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// S76 T32 (R17, R19, R23; node): a captured failed run becomes a draft with four files, no seeded email or phone, and a second call exits 4.
func TestBenchContributeWritesADraftThatBenchRunAccepts(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	waveTwelveStartFailingRun(t, workingDirectory, environment, waveTwelveAuthFailureCode)
	const seededEmail = "someone.private@example.com"
	const seededPhone = "+49 170 1234567"
	waveTwelveReplaceIntentGoal(t, workingDirectory, "Post for "+seededEmail+" or call "+seededPhone)
	waveTwelveAddContributionEvidence(t, workingDirectory)
	_, _, monitorExit := runForgeWithEnvironment(t, workingDirectory, environment, "monitor")
	if monitorExit != 0 && monitorExit != 6 {
		t.Fatalf("expected forge monitor to exit 0 or 6 (a tripped monitor), got %d", monitorExit)
	}
	fixtureFiles, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge", "regressions", "*.json"))
	if len(fixtureFiles) != 1 {
		t.Fatalf("expected forge monitor to capture one fixture, got %v", fixtureFiles)
	}
	runID := strings.TrimSuffix(filepath.Base(fixtureFiles[0]), ".json")

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "bench", "contribute", runID,
		"--consent", "--category", "social_posting", "--difficulty", "medium")

	draftFiles := waveTwelveFileBytes(t, filepath.Join(workingDirectory, ".forge", "contributions"))
	if len(draftFiles) != 4 {
		t.Errorf("expected four draft files, got %d", len(draftFiles))
	}
	for path, content := range draftFiles {
		if strings.Contains(content, seededEmail) || strings.Contains(content, seededPhone) {
			t.Errorf("the draft file %s holds the seeded email or phone", path)
		}
	}
	_, _, secondExit := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "contribute", runID,
		"--consent", "--category", "social_posting", "--difficulty", "medium")
	if secondExit != 4 {
		t.Errorf("expected exit 4 for a second contribution, got %d", secondExit)
	}
}

// waveTwelveReplaceIntentGoal replaces the goal line of intent.yaml.
func waveTwelveReplaceIntentGoal(t *testing.T, workingDirectory string, goal string) {
	t.Helper()

	intentPath := filepath.Join(workingDirectory, ".forge", "intent.yaml")
	goalPattern := regexp.MustCompile(`(?m)^goal:.*$`)
	encodedGoal, err := json.Marshal(goal)
	if err != nil {
		t.Fatal(err)
	}
	updated := goalPattern.ReplaceAllString(string(waveTwelveReadFileOrFail(t, intentPath)), "goal: "+string(encodedGoal))
	if err := os.WriteFile(intentPath, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waveTwelveAddContributionEvidence gives the saved intent what S76 needs for a valid draft: one constraint (a hidden
// requirement for the persona) and a simulated-clock criterion on the publish node (a rule for the state oracle).
func waveTwelveAddContributionEvidence(t *testing.T, workingDirectory string) {
	t.Helper()

	intentRepository := intakerepositories.NewIntentRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")))
	intent, err := intentRepository.FindIntent()
	if err != nil {
		t.Fatalf("could not load the intent: %v", err)
	}
	intent.Constraints = append(intent.Constraints, "Never post more than three times a day")
	intent.SuccessCriteria[0].Text = "at most 3 per weekday"
	intent.SuccessCriteria[0].Check = intakemodels.CriterionCheckSimulatedClock
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
}

// waveTwelveWriteConnectors writes <dir>/connectors.json with one connector whose command does not exist.
func waveTwelveWriteConnectors(t *testing.T, workingDirectory string) {
	t.Helper()

	connectorsText := `{"connectors": {"x": {"command": "forge-no-such-connector-command", "args": []}}}`
	if err := os.WriteFile(filepath.Join(workingDirectory, "connectors.json"), []byte(connectorsText), 0o644); err != nil {
		t.Fatal(err)
	}
}

// S77 T32 (R25, R14): probe without connectors.json exits 3 and names the file.
func TestProbeWithoutConnectorsFileExitsNotFound(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	environment := waveSixDesignedProject(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "build")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "probe")

	if exitCode != 3 || !strings.Contains(errorOutput, "connectors.json") {
		t.Errorf("expected exit 3 naming connectors.json, got %d: %s", exitCode, errorOutput)
	}
}

// S77 T33 (R13): probing a write node exits 2 and creates no probes folder.
func TestProbeOfWriteNodeExitsInvalidInput(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveInitProject(t, workingDirectory)
	waveTwelveWriteSpec(t, workingDirectory, "spec.yaml")
	waveTwelveWriteConnectors(t, workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "probe", "--node", "publish")

	if exitCode != 2 {
		t.Errorf("expected exit 2 for a write node, got %d: %s", exitCode, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "probes")); err == nil {
		t.Error("expected no .forge/probes folder")
	}
}

// S77 T34 (R24, R26; node): deploy --probe exits 6 when the probe fails and saves no deployment.json.
func TestDeployWithProbeRefusesWhenProbeFails(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	// Fake token values only: the probe needs the spec's secrets to be set before it runs the missing connector command.
	environment = append(environment, "FORGE_DEPLOYER=fake", "GOOGLE_SHEETS_TOKEN=fake-sheets-token-0000", "X_API_TOKEN=fake-x-token-0000")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveTwelveWriteConnectors(t, workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "deploy", "--probe")

	if exitCode != 6 {
		t.Errorf("expected exit 6 when the probe fails, got %d: %s", exitCode, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "deploy", "deployment.json")); err == nil {
		t.Error("expected no deployment.json after a failed probe")
	}
	probeRecords, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge", "probes", "*"))
	if len(probeRecords) == 0 {
		t.Error("expected a saved probe record")
	}
}

// S77 T35 (R14, R32; node): a spec secret that is not set exits 9 naming it; another set secret value appears nowhere.
func TestProbeWithMissingSecretExitsDependencyUnavailable(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	environment := waveSixDesignedProject(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "build")
	waveTwelveWriteConnectors(t, workingDirectory)
	const otherSecretValue = "fake-other-secret-value-0000"
	environment = append(environment, "GOOGLE_SHEETS_TOKEN="+otherSecretValue)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "probe")

	if exitCode != 9 || !strings.Contains(errorOutput, "X_API_TOKEN") {
		t.Errorf("expected exit 9 naming X_API_TOKEN, got %d: %s", exitCode, errorOutput)
	}
	if strings.Contains(standardOutput+errorOutput, otherSecretValue) {
		t.Error("a secret value appeared in the output")
	}
	for path, content := range waveTwelveFileBytes(t, workingDirectory) {
		if strings.Contains(content, otherSecretValue) {
			t.Errorf("a secret value appeared in %s", path)
		}
	}
}

// S78 T36 (R11, R17, R23): forge diagram prints a Mermaid flowchart and leaves spec.yaml unchanged.
func TestDiagramPrintsMermaidForThePickedSpec(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveInitProject(t, workingDirectory)
	waveTwelveWriteSpec(t, workingDirectory, "spec.yaml")
	specBefore := readForgeFile(t, workingDirectory, "spec.yaml")

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "diagram")

	if exitCode != 0 || !strings.HasPrefix(standardOutput, "flowchart TD") || !strings.Contains(standardOutput, "human gate") {
		t.Errorf("expected a flowchart with a human gate, got %d:\n%s\n%s", exitCode, standardOutput, errorOutput)
	}
	if !bytes.Equal(readForgeFile(t, workingDirectory, "spec.yaml"), specBefore) {
		t.Error("forge diagram changed spec.yaml")
	}
}

// S78 T37 (R11, R12, R16): a variant diagram can be written to a file; an unknown letter exits 2; a missing variant exits 3.
func TestDiagramOfAVariantCanBeWrittenToAFile(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveInitProject(t, workingDirectory)
	waveTwelveWriteSpec(t, workingDirectory, "variants/b/spec.yaml")

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "diagram", "--variant", "b", "--out", "diagram.mmd")
	_, _, unknownExit := runForgeWithEnvironment(t, workingDirectory, environment, "diagram", "--variant", "z")
	_, _, missingExit := runForgeWithEnvironment(t, workingDirectory, environment, "diagram", "--variant", "c")

	if !strings.HasPrefix(string(waveTwelveReadFileOrFail(t, filepath.Join(workingDirectory, "diagram.mmd"))), "flowchart TD") {
		t.Error("expected diagram.mmd to start with flowchart TD")
	}
	if unknownExit != 2 || missingExit != 3 {
		t.Errorf("expected exit 2 for variant z and 3 for variant c, got %d and %d", unknownExit, missingExit)
	}
}

// S78 T38 (R19): the report page holds the diagram for a matching spec hash and a note for another hash, both exit 0.
func TestReportPageContainsTheWorkflowDiagram(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveInitProject(t, workingDirectory)
	specHash := waveTwelveWriteSpec(t, workingDirectory, "spec.yaml")
	report := testutil.NewTestVerifyReport()
	report.SpecHash = specHash
	reportBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	waveSixWriteForgeSubfolderFile(t, workingDirectory, filepath.Join("reports", "verify-2026-11-28T09-00.json"), string(reportBytes))

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "report")

	page := string(readForgeFile(t, workingDirectory, "reports/verify-2026-11-28T09-00.html"))
	if !strings.Contains(page, "Workflow diagram") || !strings.Contains(page, "flowchart TD") {
		t.Errorf("expected the page to hold the diagram, got %.200q", page)
	}
	report.SpecHash = strings.Repeat("0", 64)
	otherBytes, marshalError := json.MarshalIndent(report, "", "  ")
	if marshalError != nil {
		t.Fatalf("could not encode the report: %v", marshalError)
	}
	waveSixWriteForgeSubfolderFile(t, workingDirectory, filepath.Join("reports", "verify-2026-11-28T09-00.json"), string(otherBytes))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "report")
	if page := string(readForgeFile(t, workingDirectory, "reports/verify-2026-11-28T09-00.html")); !strings.Contains(page, "Diagram not shown") {
		t.Errorf("expected Diagram not shown for another hash, got %.200q", page)
	}
}

// S79 T38 (R03, R22, R24, R29; node): forge eval labels turns a rejected sample into an acceptance- eval case.
func TestEvalLabelsAfterAcceptAddsTheRejectedOutputToTheEvalSet(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	environment, runID := waveSixSimulatedProject(t, workingDirectory)
	waveSevenWriteDraftEvalSet(t, workingDirectory)
	answers := strings.Replace(waveSixAnswersText("yes"), `"acceptance.S01.verdict":"pass"`, `"acceptance.S01.verdict":"fail"`, 1)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_with_fail.json", answers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", answersPath)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "eval", "labels")

	evalText := waveTwelveEvalSetText(t, workingDirectory)
	if !strings.Contains(evalText, "acceptance-") || !strings.Contains(evalText, "user_example") {
		t.Errorf("expected an acceptance- case with source user_example, got:\n%s", evalText)
	}
}

// waveTwelveEvalSetText joins every file under tests/evals (the project eval sets) so a test can search them.
func waveTwelveEvalSetText(t *testing.T, workingDirectory string) string {
	t.Helper()

	text := ""
	for _, content := range waveTwelveFileBytes(t, filepath.Join(workingDirectory, "tests", "evals")) {
		text += content
	}
	return text
}

// S79 T39 (R23; node): a second forge eval labels prints 0 added and leaves the eval files unchanged.
func TestEvalLabelsTwiceIsIdempotent(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	environment, runID := waveSixSimulatedProject(t, workingDirectory)
	waveSevenWriteDraftEvalSet(t, workingDirectory)
	answers := strings.Replace(waveSixAnswersText("yes"), `"acceptance.S01.verdict":"pass"`, `"acceptance.S01.verdict":"fail"`, 1)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_with_fail.json", answers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", answersPath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "eval", "labels")
	before := waveTwelveFileBytes(t, filepath.Join(workingDirectory, "tests", "evals"))

	secondOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "eval", "labels")

	if !strings.Contains(secondOutput, "0 added") {
		t.Errorf("expected 0 added, got:\n%s", secondOutput)
	}
	after := waveTwelveFileBytes(t, filepath.Join(workingDirectory, "tests", "evals"))
	for path, content := range before {
		if after[path] != content {
			t.Errorf("the second run changed %s", path)
		}
	}
}

// S80 T37 (R10, R12, R21): forge design --answers pick b prints a data handling block and saves a matching data_handling.json.
func TestDesignShowsDataHandlingAndRecordsThePickedVariant(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)

	standardOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", answersPath)

	if !strings.Contains(strings.ToLower(standardOutput), "data handling") {
		t.Errorf("expected a data handling block in:\n%s", standardOutput)
	}
	record := string(readForgeFile(t, workingDirectory, "data_handling.json"))
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	specService := design.NewSpecService(designrepositories.NewSpecRepository(forgeFileStore), testutil.DiscardLogger())
	spec, err := specService.GetSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the picked spec: %v", err)
	}
	specHash, err := specService.SpecHash(spec)
	if err != nil || !strings.Contains(record, specHash) {
		t.Errorf("expected data_handling.json to hold the spec hash %s (error %v):\n%s", specHash, err, record)
	}
}

// S80 T38 (R23, R17): forge design data-handling shows the record; after spec.yaml changes it exits 4.
func TestDesignDataHandlingCommandShowsTheRecordAndDetectsAChangedSpec(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", answersPath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "data-handling")

	waveTwelveChangeSpecContent(t, workingDirectory)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "design", "data-handling")

	if exitCode != 4 {
		t.Errorf("expected exit 4 for a changed spec, got %d: %s", exitCode, errorOutput)
	}
}

// waveTwelveChangeSpecContent changes a value the spec holds (the first "timeout: 30s" becomes 31s), because a
// comment does not change the spec hash. It fails the test if the bytes did not change.
func waveTwelveChangeSpecContent(t *testing.T, workingDirectory string) {
	t.Helper()

	specText := string(readForgeFile(t, workingDirectory, "spec.yaml"))
	changedText := strings.Replace(specText, "timeout: 30s", "timeout: 31s", 1)
	if changedText == specText {
		t.Fatal("expected the spec to hold a timeout: 30s line to change")
	}
	writeForgeFile(t, workingDirectory, "spec.yaml", []byte(changedText))
}

// waveTwelveScriptWithUndeclaredVariantC returns the design script whose variant c has llm nodes without data_egress.
func waveTwelveScriptWithUndeclaredVariantC(t *testing.T) string {
	t.Helper()

	var script map[string]any
	if err := json.Unmarshal([]byte(waveFiveBuildDesignScript(t, false)), &script); err != nil {
		t.Fatal(err)
	}
	for _, entry := range script["core"].([]any) {
		coreEntry := entry.(map[string]any)
		promptContains, _ := coreEntry["prompt_contains"].(string)
		if !strings.HasPrefix(promptContains, "variant: c · ") {
			continue
		}
		result := coreEntry["result"].(map[string]any)
		proposal := result["structured_output"].(map[string]any)
		for _, node := range proposal["spec"].(map[string]any)["nodes"].([]any) {
			nodeFields := node.(map[string]any)
			if nodeFields["kind"] == "llm" {
				delete(nodeFields, "data_egress")
			}
		}
	}
	encoded, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// S80 T39 (R14, R22): a variant whose llm node declares no data_egress cannot be picked: exit 6, and the data
// handling record is not changed by the refused pick.
func TestDesignPickRefusesAVariantWhoseLlmNodeDeclaresNoEgress(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveTwelveScriptWithUndeclaredVariantC(t))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	gapsAnswers := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", gapsAnswers)
	pickBAnswers := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", pickBAnswers)
	recordBefore, _ := os.ReadFile(filepath.Join(workingDirectory, ".forge", "data_handling.json"))

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "design", "pick", "c")

	if exitCode != 6 {
		t.Errorf("expected exit 6 for an undeclared egress, got %d: %s", exitCode, errorOutput)
	}
	recordAfter, _ := os.ReadFile(filepath.Join(workingDirectory, ".forge", "data_handling.json"))
	if !bytes.Equal(recordAfter, recordBefore) {
		t.Error("expected the refused pick to leave the data handling record unchanged")
	}
}

// S81 T31 (R03, R06, R09; node): a run that fails with unauthorized writes one auth_error line and keeps S51's exit code (0).
func TestScheduledRunFailureWritesNotificationAndKeepsExitCode(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)

	exitCode := waveTwelveStartFailingRun(t, workingDirectory, environment, waveTwelveAuthFailureCode)

	if exitCode != 0 {
		t.Errorf("expected forge runs start to keep S51's exit code 0 for a failed run, got %d", exitCode)
	}
	lines := waveTwelveNotificationLines(t, workingDirectory)
	if len(lines) != 1 || !strings.Contains(lines[0], `"auth_error"`) {
		t.Errorf("expected one auth_error line, got %v", lines)
	}
}

// S81 T32 (R10, R12; node): three failed runs write one 3_consecutive_failures line and a fourth run adds none.
func TestThreeFailedRunsNotifyOnceAndRepeatDoesNot(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	waveTwelveSetFailurePolicyEvents(t, workingDirectory, "3_consecutive_failures")

	for runNumber := 0; runNumber < 4; runNumber++ {
		waveTwelveStartFailingRun(t, workingDirectory, environment, waveTwelveOtherFailureCode)
	}

	streakLines := 0
	for _, line := range waveTwelveNotificationLines(t, workingDirectory) {
		if strings.Contains(line, `"3_consecutive_failures"`) {
			streakLines++
		}
	}
	if streakLines != 1 {
		t.Errorf("expected exactly one 3_consecutive_failures line, got %d", streakLines)
	}
}

// S81 T33 (R08, R16; node): an unsupported event in the policy writes nothing and keeps the exit code.
func TestUnsupportedFailurePolicyEventWritesNothing(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	waveTwelveSetFailurePolicyEvents(t, workingDirectory, "slack_ping")

	exitCode := waveTwelveStartFailingRun(t, workingDirectory, environment, waveTwelveAuthFailureCode)

	if exitCode != 0 {
		t.Errorf("expected S51's exit code 0 to be kept, got %d", exitCode)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "deploy", "runs.jsonl")); err != nil {
		t.Errorf("expected the failed run in the run index: %v", err)
	}
	if lines := waveTwelveNotificationLines(t, workingDirectory); len(lines) != 0 {
		t.Errorf("expected no notifications.jsonl, got %v", lines)
	}
}

// S81 T34 (R01, R03; node): rejecting an approval ends the run failed; after three failed runs one notification exists.
func TestRejectingAnApprovalFailureNotifiesAfterTheRunEnds(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	waveTwelveSetFailurePolicyEvents(t, workingDirectory, "3_consecutive_failures")
	for runNumber := 0; runNumber < 2; runNumber++ {
		waveTwelveStartFailingRun(t, workingDirectory, environment, waveTwelveOtherFailureCode)
	}
	waitingScript := filepath.Join(workingDirectory, "fake-node-waiting.sh")
	// The generated project writes approvals/<run>.json before it exits 3; this fake does the same with one pending entry.
	approvalFolder := filepath.Join(workingDirectory, ".forge", "approvals")
	waitingText := "#!/bin/sh\nfor lastArgument; do :; done\nmkdir -p " + approvalFolder + "\n" +
		`echo "{\"schema_version\":1,\"run_id\":\"$lastArgument\",\"entries\":[{\"node_id\":\"approve_post\",\"status\":\"pending\",\"channel\":\"email\",\"summary\":\"post\",\"payload\":null,\"requested_at\":\"2026-12-10T10:00:00Z\",\"timeout_at\":\"2026-12-11T10:00:00Z\"}]}" > ` +
		approvalFolder + `/$lastArgument.json` + "\nexit 3\n"
	if err := os.WriteFile(waitingScript, []byte(waitingText), 0o755); err != nil {
		t.Fatal(err)
	}
	waitingEnvironment := waveTwelveWithFakeNode(environment, waitingScript)
	startOutput, startErrors, startExit := runForgeWithEnvironment(t, workingDirectory, waitingEnvironment, "runs", "start")
	t.Logf("waiting start exited %d\nstdout: %s\nstderr: %s", startExit, startOutput, startErrors)
	match := waveSixWaitingRunPattern.FindStringSubmatch(startOutput)
	if match == nil {
		t.Fatalf("expected a waiting_approval run in:\n%s", startOutput)
	}

	failingEnvironment := waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))
	rejectOutput, rejectErrors, rejectExit := runForgeWithEnvironment(t, workingDirectory, failingEnvironment, "reject", match[1], "--reason", "not the right post")
	t.Logf("reject exited %d\nstdout: %s\nstderr: %s", rejectExit, rejectOutput, rejectErrors)

	// S51 answers a rejected run with exit 0 and "run failed" (the same code T33 keeps for a failed run).
	if rejectExit != 0 || !strings.Contains(rejectOutput, "run failed") {
		t.Errorf("expected reject to keep S51's exit 0 and print run failed, got %d: %s%s", rejectExit, rejectOutput, rejectErrors)
	}
	if lines := waveTwelveNotificationLines(t, workingDirectory); len(lines) != 1 {
		t.Errorf("expected one notification line after the third failed run, got %v", lines)
	}
}

// S81 T35 (R23, R24; node): forge runs shows a new notification once; a second runs and monitor show none; seen_count is 1.
func TestForgeRunsAndMonitorShowEachNotificationOnce(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	waveTwelveStartFailingRun(t, workingDirectory, environment, waveTwelveAuthFailureCode)

	first := waveFiveRunExpecting(t, workingDirectory, environment, 0, "runs")
	second := waveFiveRunExpecting(t, workingDirectory, environment, 0, "runs")
	monitorOutput, _, _ := runForgeWithEnvironment(t, workingDirectory, environment, "monitor")

	if !strings.Contains(first, "Notifications (1 new):") {
		t.Errorf("expected the first runs to print the notification block:\n%s", first)
	}
	if strings.Contains(second, "Notifications (") || strings.Contains(monitorOutput, "Notifications (") {
		t.Errorf("expected no block the second time:\n%s\n%s", second, monitorOutput)
	}
	if seenText := string(readForgeFile(t, workingDirectory, "notifications_seen.json")); !strings.Contains(seenText, `"seen_count": 1`) &&
		!strings.Contains(seenText, `"seen_count":1`) {
		t.Errorf("expected seen_count 1, got %s", seenText)
	}
}

// S82 T15 (R12): the ten recipes list in order, show prints a key verification section, and an unknown id exits 3.
func TestUserCanListAndShowTheTenRecipes(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)
	wantIDs := []string{"connectors/gmail", "connectors/google-sheets", "email/cold-outreach", "email/lead-follow-up",
		"finance/invoice-reminders", "jobs/job-search", "reporting/weekly-report", "sales/lead-enrichment",
		"social/x-posting", "support/ticket-triage"}

	listOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "recipes", "list")
	showOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "recipes", "show", "finance/invoice-reminders")
	jsonOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "recipes", "show", "connectors/google-sheets", "--json")
	_, _, missingExit := runForgeWithEnvironment(t, workingDirectory, environment, "recipes", "show", "nope/nope")

	previousPosition := -1
	for _, id := range wantIDs {
		position := strings.Index(listOutput, id)
		if position < 0 || position < previousPosition {
			t.Errorf("expected %q in order in:\n%s", id, listOutput)
		}
		previousPosition = position
	}
	if !strings.Contains(showOutput, "Key verification") {
		t.Errorf("expected Key verification in:\n%s", showOutput)
	}
	if !regexp.MustCompile(`"content_hash":\s*"[0-9a-f]{64}"`).MatchString(jsonOutput) {
		t.Errorf("expected a 64-hex content_hash in:\n%s", jsonOutput)
	}
	if missingExit != 3 {
		t.Errorf("expected exit 3 for an unknown recipe, got %d", missingExit)
	}
}

// waveTwelveBenchRunFilter runs forge bench run with a fake child binary (as S67's rows do, so the row proves which
// tasks the filter picks and not the scripted pipeline) and returns the task folders it made and the exit code.
func waveTwelveBenchRunFilter(t *testing.T, workingDirectory string, filter string) ([]string, int) {
	t.Helper()

	binaryPath := writeFakeForgeBinary(t, workingDirectory, []string{`{"type":"run_started"}`, `{"type":"run_finished"}`}, 8)
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "run",
		"--binary", binaryPath, "--filter", filter)
	t.Logf("forge bench run exited %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	taskFolders, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge-bench", "runs", "*", "*", "workspace"))
	names := []string{}
	for _, taskFolder := range taskFolders {
		names = append(names, filepath.Base(filepath.Dir(taskFolder)))
	}
	return names, exitCode
}

// S83 T14 (R01, R06; node, scripted core): --filter support_triage runs exactly the three support tasks.
func TestBenchRunFilterRunsTheSupportTriageTasks(t *testing.T) {
	requireNodeForWaveTwelve(t)

	taskNames, exitCode := waveTwelveBenchRunFilter(t, t.TempDir(), "support_triage")

	if exitCode != 0 {
		t.Errorf("expected exit 0, got %d", exitCode)
	}
	if strings.Join(waveTwelveSorted(taskNames), ",") != "support-auto-reply--agent-sdk,support-sla-alerts,support-ticket-triage--langgraph" {
		t.Errorf("expected the three support task combinations, got %v", taskNames)
	}
}

// waveTwelveSorted returns a sorted copy of the names.
func waveTwelveSorted(names []string) []string {
	sortedNames := append([]string{}, names...)
	for outer := 0; outer < len(sortedNames); outer++ {
		for inner := outer + 1; inner < len(sortedNames); inner++ {
			if sortedNames[inner] < sortedNames[outer] {
				sortedNames[outer], sortedNames[inner] = sortedNames[inner], sortedNames[outer]
			}
		}
	}
	return sortedNames
}

// S83 T15 (R01, R06; node, scripted core): lead_enrichment runs five tasks (including no-ai-crew and
// webhook-lead-intake), outreach_email two, an unknown filter exits 3.
func TestBenchRunFilterRunsEveryNewCategory(t *testing.T) {
	requireNodeForWaveTwelve(t)

	leadTasks, _ := waveTwelveBenchRunFilter(t, t.TempDir(), "lead_enrichment")
	outreachTasks, _ := waveTwelveBenchRunFilter(t, t.TempDir(), "outreach_email")
	_, noMatchExit := waveTwelveBenchRunFilter(t, t.TempDir(), "no_such_category")

	expectedLead := "lead-enrichment-sheet,lead-inbound-routing,lead-linkedin-scrape,no-ai-crew--crewai,webhook-lead-intake--n8n"
	if got := strings.Join(waveTwelveSorted(leadTasks), ","); got != expectedLead {
		t.Errorf("expected 5 lead_enrichment tasks %s, got %v", expectedLead, leadTasks)
	}
	if got := strings.Join(waveTwelveSorted(outreachTasks), ","); got != "cold-outreach-prospects,outreach-follow-up" {
		t.Errorf("expected 2 outreach_email tasks, got %v", outreachTasks)
	}
	if noMatchExit != 3 {
		t.Errorf("expected exit 3 for a filter with no match, got %d", noMatchExit)
	}
}

// S84 T18 (R04, R07e, R12; node): lint passes after a build, fails with exit 6 once a generated test is deleted,
// and before the build it is unchanged.
func TestLintAfterBuildCatchesADeletedGeneratedTest(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	environment := waveSixPrepareBuiltXPostingProject(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "lint")
	// Other generated tests still cover SC1 and SC2 in this build, so deleting guard.test.ts alone reports nothing.
	// Deleting every generated node test leaves each criterion without a test.
	generatedTests, _ := filepath.Glob(filepath.Join(workingDirectory, "tests", "nodes", "*.test.ts"))
	if len(generatedTests) == 0 {
		t.Fatal("expected the build to write generated node tests")
	}
	for _, generatedTest := range generatedTests {
		if err := os.Remove(generatedTest); err != nil {
			t.Fatalf("could not delete the generated test: %v", err)
		}
	}
	deletedOutput, _, deletedExit := runForgeWithEnvironment(t, workingDirectory, environment, "lint")

	if deletedExit != 6 || !strings.Contains(deletedOutput, "has no test in the test index") {
		t.Errorf("expected exit 6 and the test index message, got %d:\n%s", deletedExit, deletedOutput)
	}
	beforeBuild := t.TempDir()
	seedXPostingProject(t, beforeBuild, 15)
	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, beforeBuild, forgeEnvironment(beforeBuild), "lint")
	if exitCode != 0 || !strings.Contains(standardOutput, "PASS") {
		t.Errorf("expected lint before a build to be unchanged, got %d:\n%s\n%s", exitCode, standardOutput, errorOutput)
	}
}

// S85 T43 (R07, R16): the help texts list every wave 12 command once.
func TestHelpListsEveryWaveTwelveCommand(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)

	rootHelp := waveFiveRunExpecting(t, workingDirectory, environment, 0, "--help")
	benchHelp := waveFiveRunExpecting(t, workingDirectory, environment, 0, "bench", "--help")
	designHelp := waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--help")
	deployHelp := waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy", "--help")

	// ADR 0009 (feature 007) and the internal-only command switch: the root help lists only `forge` and
	// `forge login`; a harness-started process still resolves each internal phase command and its help.
	for _, name := range []string{"probe", "diagram", "metrics", "eval", "design", "deploy", "runs", "monitor"} {
		if got := waveTwelveCountCommandRows(rootHelp, name); got != 0 {
			t.Errorf("expected forge --help to hide %q, got %d rows:\n%s", name, got, rootHelp)
		}
		commandHelp := waveFiveRunExpecting(t, workingDirectory, environment, 0, name, "--help")
		if !strings.Contains(commandHelp, "forge "+name) {
			t.Errorf("expected forge %s --help to show its usage:\n%s", name, commandHelp)
		}
	}
	if waveTwelveCountCommandRows(benchHelp, "contribute") != 1 || waveTwelveCountCommandRows(designHelp, "data-handling") != 1 {
		t.Errorf("expected contribute and data-handling once:\n%s\n%s", benchHelp, designHelp)
	}
	if !strings.Contains(deployHelp, "--probe") {
		t.Errorf("expected forge deploy --help to show --probe:\n%s", deployHelp)
	}
}

// waveTwelveCountCommandRows counts the help rows that start with the command name.
func waveTwelveCountCommandRows(helpText string, name string) int {
	count := 0
	for _, line := range strings.Split(helpText, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == name {
			count++
		}
	}
	return count
}

// S85 T49 (E01; D02): forge deploy without --probe never needs connectors.json (no probe record is written).
func TestDeployWithoutProbeNeverNeedsConnectorsFile(t *testing.T) {
	requireNodeForWaveTwelve(t)
	workingDirectory := t.TempDir()
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	environment = append(environment, "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")

	probeRecords, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge", "probes", "*"))
	if len(probeRecords) != 0 {
		t.Errorf("expected no probe record for a plain deploy, got %v", probeRecords)
	}
}

// waveTwelveSucceedingNodeScript writes a fake node command that reports the run as succeeded and exits 0.
func waveTwelveSucceedingNodeScript(t *testing.T, directory string) string {
	t.Helper()

	scriptPath := filepath.Join(directory, "fake-node-succeeded.sh")
	scriptText := "#!/bin/sh\nfor lastArgument; do :; done\n" +
		`echo "{\"run_id\":\"$lastArgument\",\"status\":\"succeeded\"}"` + "\nexit 0\n"
	if err := os.WriteFile(scriptPath, []byte(scriptText), 0o755); err != nil {
		t.Fatal(err)
	}
	return scriptPath
}

// waveTwelveSeedPassedReport writes the passed verify report that forge verify saves, for the deployed spec.yaml.
// The fixture seeds the passed verify phase by hand (waveSixSeedVerifyPassed), so its report is seeded the same way.
func waveTwelveSeedPassedReport(t *testing.T, workingDirectory string) {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	specService := design.NewSpecService(designrepositories.NewSpecRepository(forgeFileStore), testutil.DiscardLogger())
	spec, err := specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load the spec: %v", err)
	}
	specHash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	report := &verifymodels.VerifyReport{SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion, Workflow: spec.ID,
		SpecHash: specHash, Verdict: verifymodels.VerdictPass, Layers: map[string]verifymodels.LayerResult{}, CreatedAt: time.Now().UTC()}
	if _, err := verifyrepositories.NewReportRepository(forgeFileStore).SaveReport(report); err != nil {
		t.Fatalf("could not save the report: %v", err)
	}
}

// Branch review B01 (node): a normal deploy records v1.0.0 and the canary pass makes it live, with no hand-seeded
// version store, so forge history shows it and forge rollback finds a live version.
func TestDeployRecordsTheFirstVersionAndTheCanaryPassMakesItLive(t *testing.T) {
	workingDirectory := t.TempDir()
	requireNodeForWaveTwelve(t)
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	environment = append(environment, "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveTwelveSeedPassedReport(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")

	afterDeploy := waveFiveRunExpecting(t, workingDirectory, environment, 0, "history")
	succeedingEnvironment := waveTwelveWithFakeNode(environment, waveTwelveSucceedingNodeScript(t, workingDirectory))
	for runNumber := 0; runNumber < 10 && !strings.Contains(string(readForgeFile(t, workingDirectory, "deploy/deployment.json")), `"live"`); runNumber++ {
		waveFiveRunExpecting(t, workingDirectory, succeedingEnvironment, 0, "runs", "start")
	}
	afterCanary := waveFiveRunExpecting(t, workingDirectory, environment, 0, "history")
	_, rollbackErrors, rollbackExit := runForgeWithEnvironment(t, workingDirectory, environment, "rollback")

	if !strings.Contains(afterDeploy, "v1.0.0") || !strings.Contains(afterDeploy, "candidate") {
		t.Errorf("expected v1.0.0 as a candidate after deploy:\n%s", afterDeploy)
	}
	if !strings.Contains(afterCanary, "Live version: v1.0.0") {
		t.Errorf("expected v1.0.0 live after the canary passed:\n%s", afterCanary)
	}
	if rollbackExit != 3 || !strings.Contains(rollbackErrors, "no version older than v1.0.0") {
		t.Errorf("expected rollback to find v1.0.0 live and nothing older (exit 3), got %d: %s", rollbackExit, rollbackErrors)
	}
}

// Branch review B02 (node): forge build on a canary deployment exits 4, points to forge update and leaves the
// node bodies the scheduled runs execute unchanged.
func TestBuildOnADeployedWorkflowIsRefusedAndChangesNoBody(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	bodyPath := filepath.Join(workingDirectory, "src", "nodes", "draft", "body.ts")
	bodyBefore, err := os.ReadFile(bodyPath)
	if err != nil {
		t.Fatalf("expected the draft body after the build: %v", err)
	}

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")

	if exitCode != 4 || !strings.Contains(errorOutput, "forge update") {
		t.Errorf("expected exit 4 pointing to forge update, got %d: %s", exitCode, errorOutput)
	}
	bodyAfter, err := os.ReadFile(bodyPath)
	if err != nil || !bytes.Equal(bodyAfter, bodyBefore) {
		t.Errorf("expected the draft body unchanged, got %v", err)
	}
}

// Branch review B04 (node): SIGINT during forge build cancels the command's context: the build ends with the
// cancelled error (exit 10) instead of the process dying, and the build phase can be run again.
func TestInterruptDuringBuildExitsWithTheCancelledCode(t *testing.T) {
	workingDirectory := t.TempDir()
	waveSixRequireNode(t)
	environment := waveSixDesignedProject(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	slowNodePath := filepath.Join(workingDirectory, "slow-node.sh")
	if err := os.WriteFile(slowNodePath, []byte("#!/bin/sh\nsleep 30\nexec "+nodePath+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), forgeBinaryPath, "build")
	command.Dir = workingDirectory
	command.Env = withInternalCommands(append(append([]string{}, environment...), "FORGE_NODE_COMMAND="+slowNodePath))
	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)

	if err := command.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	waitError := command.Wait()

	exitCode := 0
	var exitError *exec.ExitError
	if errors.As(waitError, &exitError) {
		exitCode = exitError.ExitCode()
	}
	if exitCode != 10 {
		t.Errorf("expected exit 10 after Ctrl-C, got %d (%v)", exitCode, waitError)
	}
	if !strings.Contains(errorOutput.String(), "build cancelled") {
		t.Errorf("expected the cancelled error printed, got %s", errorOutput.String())
	}
	statusOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "status")
	if !strings.Contains(statusOutput, "Running: build") {
		t.Errorf("expected the build phase left running so forge build resumes it:\n%s", statusOutput)
	}
	cancelledPhasesCheckLastEnd(t, workingDirectory, "build")
}

// F13 (D115): SIGHUP (the terminal closed) during forge build cancels the command's context too, so the build ends
// with exit 10 and its installer children are killed with the process group.
func TestHangupDuringBuildExitsWithTheCancelledCode(t *testing.T) {
	workingDirectory := t.TempDir()
	waveSixRequireNode(t)
	environment := waveSixDesignedProject(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not available")
	}
	slowNodePath := filepath.Join(workingDirectory, "slow-node.sh")
	if err := os.WriteFile(slowNodePath, []byte("#!/bin/sh\nsleep 30\nexec "+nodePath+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), forgeBinaryPath, "build")
	command.Dir = workingDirectory
	command.Env = withInternalCommands(append(append([]string{}, environment...), "FORGE_NODE_COMMAND="+slowNodePath))
	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)

	if err := command.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	waitError := command.Wait()

	exitCode := 0
	var exitError *exec.ExitError
	if errors.As(waitError, &exitError) {
		exitCode = exitError.ExitCode()
	}
	if exitCode != 10 {
		t.Errorf("expected exit 10 after SIGHUP, got %d (%v)", exitCode, waitError)
	}
	if !strings.Contains(errorOutput.String(), "build cancelled") {
		t.Errorf("expected the cancelled error printed, got %s", errorOutput.String())
	}
}
