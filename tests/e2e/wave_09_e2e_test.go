//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// waveNineGoal is the job-search goal every wave 9 row gives to forge new.
const waveNineGoal = "Every weekday morning, find new remote Go jobs and save a shortlist"

// waveNineFacets are the six research facets, in the order S30 runs them.
var waveNineFacets = []string{"best_practice", "platform", "legal", "failure_modes", "prior_art", "benchmarks"}

// waveNineClaimText is the one claim every scripted facet returns, with the facet name added to keep them apart.
const waveNineClaimText = "The job board allows at most 60 requests per minute for"

// waveNineSourceQuote is a quote that the cached page (waveNinePageText) really contains. It has a non-ASCII word (E20).
const waveNineSourceQuote = "Clients may send at most 60 requests per minute to the café API"

// waveNineMissingQuote is a quote that the cached page does not contain, so its claim must be rejected.
const waveNineMissingQuote = "Clients may send 6000 requests per second without any limit"

// waveNinePageText is the text of the cached page that backs the claims.
const waveNinePageText = "Rate limits. " + waveNineSourceQuote + ". Other text."

// waveNineFacetEntry is one scripted researcher answer for a facet; maxUses 0 means without limit.
func waveNineFacetEntry(facet string, quotes []string, maxUses int) map[string]any {
	claims := []any{}
	for quoteIndex, quote := range quotes {
		claims = append(claims, map[string]any{
			"claim": waveNineClaimText + " " + facet + " " + string(rune('a'+quoteIndex)), "level": "should", "applies_to": []string{"publish"},
			"sources": []any{map[string]any{"url": waveEightQuoteURL, "quote": quote,
				"published": time.Now().UTC().Format("2006-01"), "primary": true}},
		})
	}
	entry := waveFiveCoreEntry("researcher", "Research facet: "+facet+".", "facet done", "sess-facet-"+facet,
		map[string]any{"facet": facet, "claims": claims})
	entry["max_uses"] = maxUses
	return entry
}

// waveNineGapEntry is the scripted gap analysis; its claims cite C1, the first claim every run writes.
func waveNineGapEntry() map[string]any {
	return waveFiveCoreEntry("researcher", "Task: draft_reference_and_gaps.", "research drafted", "sess-gaps", map[string]any{
		"steps": []any{map[string]any{"text": "Check the job board at most 60 times per minute", "claim_ids": []string{"C1"}}},
		"gaps": []any{map[string]any{"severity": "should", "request_says": "check whenever convenient",
			"practice_says": "stay inside the rate limit", "claim_ids": []string{"C1"}}},
	})
}

// waveNineResearchScript is the script of the research-only rows: one entry per facet (the first facet holds the
// given quotes), the gap analysis and the quote judge.
func waveNineResearchScript(t *testing.T, platformQuotes []string, extraFirst ...map[string]any) string {
	t.Helper()

	coreEntries := []any{}
	for _, entry := range extraFirst {
		coreEntries = append(coreEntries, entry)
	}
	for _, facet := range waveNineFacets {
		quotes := []string{waveNineSourceQuote}
		if facet == "platform" {
			quotes = platformQuotes
		}
		coreEntries = append(coreEntries, waveNineFacetEntry(facet, quotes, 1))
	}
	coreEntries = append(coreEntries, waveNineGapEntry())
	encoded, err := json.Marshal(map[string]any{"schema_version": 1, "core": coreEntries,
		"judge": []any{waveEightQuoteJudgeEntry()}})
	if err != nil {
		t.Fatalf("could not encode the research script: %v", err)
	}
	return string(encoded)
}

// waveNinePipelineScript returns an S07 §4.5 core script with one entry per agent call of the job-search task
// (intake classifier, six research facets, gap analysis, design variants, builder per node, judge entries),
// each max_uses 0, so one script serves forge new, forge resume and forge research.
func waveNinePipelineScript() string {
	script := map[string]any{}
	if err := json.Unmarshal([]byte(waveFourCoreScript), &script); err != nil {
		panic("wave 4 script is not JSON: " + err.Error())
	}
	coreEntries := script["core"].([]any)
	for _, facet := range waveNineFacets {
		coreEntries = append(coreEntries, waveNineFacetEntry(facet, []string{waveNineSourceQuote}, 0))
	}
	coreEntries = append(coreEntries, waveNineGapEntry())
	script["core"] = coreEntries
	script["judge"] = []any{waveEightQuoteJudgeEntry()}
	encoded, err := json.Marshal(script)
	if err != nil {
		panic("could not encode the pipeline script: " + err.Error())
	}
	return string(encoded)
}

// waveNineMergedScript puts the design, builder and verify entries of waves 5 to 7 behind the pipeline entries.
func waveNineMergedScript(t *testing.T) string {
	t.Helper()

	pipelineScript := map[string]any{}
	if err := json.Unmarshal([]byte(waveNinePipelineScript()), &pipelineScript); err != nil {
		t.Fatal(err)
	}
	laterScript := map[string]any{}
	if err := json.Unmarshal([]byte(waveSixBuildScript(t)), &laterScript); err != nil {
		t.Fatal(err)
	}
	verifyScript := map[string]any{}
	if err := json.Unmarshal([]byte(waveSevenVerifyScript(t)), &verifyScript); err != nil {
		t.Fatal(err)
	}
	coreEntries := append(pipelineScript["core"].([]any), laterScript["core"].([]any)...)
	coreEntries = append(coreEntries, verifyScript["core"].([]any)...)
	judgeEntries := append(pipelineScript["judge"].([]any), verifyScript["judge"].([]any)...)
	judgeEntries = append(judgeEntries, laterScript["judge"].([]any)...)
	encoded, err := json.Marshal(map[string]any{"schema_version": 1, "core": coreEntries, "judge": judgeEntries})
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// writeAllGatesApprovedAnswers writes an --answers file that approves every gate and picks variant "a".
func writeAllGatesApprovedAnswers(t *testing.T, directory string) string {
	t.Helper()

	return waveNineWriteAnswers(t, directory, true)
}

// waveNineWriteAnswers writes the answers file; pickVariant false leaves the design question unanswered.
func waveNineWriteAnswers(t *testing.T, directory string, pickVariant bool) string {
	t.Helper()

	answers := map[string]string{
		"autonomy": "L1", "irreversible_actions": "none", "accounts": "none", "schedule": "daily 07:00",
		"outputs": "a shortlist file", "budget": "$5 per month", "failure_notify": "forge status",
		"constraints": "Use only public job boards", "pipeline.sign_intent": "yes",
		"adopt_all": "yes", "acceptance.decision": "yes",
	}
	if pickVariant {
		answers["design.pick_variant"] = "a"
	}
	for sampleNumber := 1; sampleNumber <= 9; sampleNumber++ {
		sampleID := "S0" + string(rune('0'+sampleNumber))
		answers["acceptance."+sampleID+".verdict"] = "pass"
		answers["acceptance."+sampleID+".reason"] = "looks right"
	}
	encoded, err := json.Marshal(map[string]any{"schema_version": 1, "answers": answers})
	if err != nil {
		t.Fatal(err)
	}
	return waveFiveWriteAnswers(t, directory, "pipeline_answers.json", string(encoded))
}

// buildForgeBinary runs `go build -o <dir>/forge ./cmd/forge` from the repo root and returns the path.
func buildForgeBinary(t *testing.T, directory string) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not find the folder of the e2e tests")
	}
	repositoryRoot := filepath.Join(filepath.Dir(thisFile), "..", "..")
	binaryPath := filepath.Join(directory, "forge")
	buildCommand := exec.Command("go", "build", "-o", binaryPath, "./cmd/forge")
	buildCommand.Dir = repositoryRoot
	if output, err := buildCommand.CombinedOutput(); err != nil {
		t.Fatalf("could not build the forge binary: %v\n%s", err, output)
	}
	return binaryPath
}

// waveNineStatusLine returns the first line of forge status output that starts with the phase name.
func waveNineStatusLine(statusOutput string, phase string) string {
	for _, line := range strings.Split(statusOutput, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), phase) {
			return line
		}
	}
	return ""
}

// waveNineEnvironment writes the script and returns the scripted environment for a project in workingDirectory.
func waveNineEnvironment(t *testing.T, workingDirectory string, scriptJSON string, extra ...string) []string {
	t.Helper()

	return scriptedWaveEightEnvironment(t, workingDirectory, scriptJSON, extra...)
}

// waveNineRunFullPipeline runs forge new with every gate approved and returns the environment of the project.
func waveNineRunFullPipeline(t *testing.T, workingDirectory string) ([]string, string) {
	t.Helper()

	waveSixRequireNode(t)
	waveEightSeedClaimPage(t, workingDirectory, waveNinePageText)
	environment := waveNineEnvironment(t, workingDirectory, waveNineMergedScript(t))
	answersPath := writeAllGatesApprovedAnswers(t, workingDirectory)
	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "new", waveNineGoal, "--answers", answersPath)
	if exitCode != 0 {
		t.Fatalf("forge new exited %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	return environment, standardOutput
}

// S69 T24 / S71 T04 (R02, R03, R05, R07, E04): forge new runs every phase with the scripted core; FORGE_PROJECT_DIR=".".
func TestNewRunsTheFullPipelineWithScriptedCore(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, standardOutput := waveNineRunFullPipeline(t, workingDirectory)
	relativeEnvironment := append(environment, "FORGE_PROJECT_DIR=.")

	statusOutput, _, statusExit := runForgeWithEnvironment(t, workingDirectory, relativeEnvironment, "status")

	if passedLines := strings.Count(standardOutput, "passed"); passedLines < 6 {
		t.Errorf("expected six passed lines, got %d:\n%s", passedLines, standardOutput)
	}
	if !strings.Contains(standardOutput, "Done:") {
		t.Errorf("expected a Done: line in:\n%s", standardOutput)
	}
	if statusExit != 0 || !strings.Contains(waveNineStatusLine(statusOutput, "simulate"), "passed") {
		t.Errorf("expected simulate passed (exit %d):\n%s", statusExit, statusOutput)
	}
	if !strings.Contains(waveNineStatusLine(statusOutput, "deploy"), "pending") {
		t.Errorf("expected deploy pending:\n%s", statusOutput)
	}
	expectedName := strings.ToLower(filepath.Base(workingDirectory))
	if !strings.Contains(statusOutput, "Project: "+expectedName) {
		t.Errorf("expected the project named after the folder %q:\n%s", expectedName, statusOutput)
	}
}

// waveNinePauseAtDesign runs forge new with answers that do not pick a variant; it returns the environment and answers path.
func waveNinePauseAtDesign(t *testing.T, workingDirectory string) ([]string, string) {
	t.Helper()

	waveSixRequireNode(t)
	waveEightSeedClaimPage(t, workingDirectory, waveNinePageText)
	environment := waveNineEnvironment(t, workingDirectory, waveNineMergedScript(t))
	answersPath := waveNineWriteAnswers(t, workingDirectory, false)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "new", waveNineGoal, "--answers", answersPath)
	if exitCode != 2 || !strings.Contains(errorOutput, "answer_missing") {
		t.Fatalf("expected exit 2 answer_missing, got %d: %s", exitCode, errorOutput)
	}
	return environment, answersPath
}

// S69 T25 / S71 T05 (R05, R07, E05): a pause at the design gate, then forge design pick a and forge resume exit 0.
func TestResumeAfterPauseContinuesFromDesign(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, answersPath := waveNinePauseAtDesign(t, workingDirectory)
	pausedStatus, _, _ := runForgeWithEnvironment(t, workingDirectory, environment, "status")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "pick", "a")

	_, errorOutput, resumeExit := runForgeWithEnvironment(t, workingDirectory, environment, "resume", "--answers", answersPath)

	if !strings.Contains(waveNineStatusLine(pausedStatus, "design"), "running") {
		t.Errorf("expected design running after the pause:\n%s", pausedStatus)
	}
	if resumeExit != 0 {
		t.Errorf("expected forge resume to exit 0, got %d: %s", resumeExit, errorOutput)
	}
}

// S71 T18 (E14; new row): a second forge new in the same folder exits 4 and leaves state.json unchanged.
func TestNewTwiceInTheSameFolderExitsAlreadyStarted(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, answersPath := waveNinePauseAtDesign(t, workingDirectory)
	stateBefore := readForgeFile(t, workingDirectory, "state.json")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "new", waveNineGoal, "--answers", answersPath)

	if exitCode != 4 {
		t.Errorf("expected exit 4, got %d: %s", exitCode, errorOutput)
	}
	if string(readForgeFile(t, workingDirectory, "state.json")) != string(stateBefore) {
		t.Error("expected the second forge new to leave state.json unchanged")
	}
}

// S69 T26 / S71 T06 (R05, R07, E16): after a full run, forge research marks design to simulate stale, never deploy.
func TestResearchMarksLaterPhasesStale(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, _ := waveNineRunFullPipeline(t, workingDirectory)
	answersPath := writeAllGatesApprovedAnswers(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "research", "--answers", answersPath)
	statusOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "status")

	for _, phase := range []string{"design", "build", "verify", "simulate"} {
		if !strings.Contains(waveNineStatusLine(statusOutput, phase), "stale") {
			t.Errorf("expected %s stale:\n%s", phase, statusOutput)
		}
	}
	if !strings.Contains(waveNineStatusLine(statusOutput, "deploy"), "pending") {
		t.Errorf("expected deploy still pending:\n%s", statusOutput)
	}
}

// waveNineResearchProject seeds a signed project and cached page, then returns the scripted environment.
func waveNineResearchProject(t *testing.T, workingDirectory string, scriptJSON string, extra ...string) []string {
	t.Helper()

	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	waveEightSeedClaimPage(t, workingDirectory, waveNinePageText)
	return waveNineEnvironment(t, workingDirectory, scriptJSON, extra...)
}

// waveNineGapAnswers writes an answers file that adopts every gap.
func waveNineGapAnswers(t *testing.T, workingDirectory string) string {
	t.Helper()

	return waveFiveWriteAnswers(t, workingDirectory, "gap_answers.json", `{"schema_version":1,"answers":{"adopt_all":"yes"}}`)
}

// S30 T25 / S71 T07 (R07): forge research writes claims.jsonl and lists all six facets in facets.json.
func TestResearchFacetsWithScriptedCoreWritesClaims(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveNineResearchProject(t, workingDirectory, waveNineResearchScript(t, []string{waveNineSourceQuote}))
	answersPath := waveNineGapAnswers(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "research", "--answers", answersPath)

	claimsText := string(readForgeFile(t, workingDirectory, "research/claims.jsonl"))
	facetsText := string(readForgeFile(t, workingDirectory, "research/facets.json"))
	if !strings.Contains(claimsText, waveNineClaimText) {
		t.Errorf("expected the scripted claims in claims.jsonl:\n%s", claimsText)
	}
	for _, facet := range waveNineFacets {
		if !strings.Contains(facetsText, facet) {
			t.Errorf("expected facet %s in facets.json:\n%s", facet, facetsText)
		}
	}
}

// S30 T26 / S71 T08 (R07, D07, E06): one facet fails once (exit 9); the rerun runs only that facet.
func TestResearchResumesAfterAFailedFacet(t *testing.T) {
	workingDirectory := t.TempDir()
	failure := map[string]any{"profile": "researcher", "prompt_contains": "Research facet: legal.", "max_uses": 1,
		"failure": map[string]any{"message": "upstream went away", "usage": waveFiveUsage}}
	environment := waveNineResearchProject(t, workingDirectory, waveNineResearchScript(t, []string{waveNineSourceQuote}, failure))
	answersPath := waveNineGapAnswers(t, workingDirectory)

	_, errorOutput, firstExit := runForgeWithEnvironment(t, workingDirectory, environment, "research", "--answers", answersPath)
	claimsAfterFailure := string(readForgeFile(t, workingDirectory, "research/claims.jsonl"))
	_, rerunError, secondExit := runForgeWithEnvironment(t, workingDirectory, environment, "resume", "--answers", answersPath)

	if firstExit != 9 {
		t.Fatalf("expected exit 9 from the failed facet, got %d: %s", firstExit, errorOutput)
	}
	if strings.Contains(claimsAfterFailure, "legal a") {
		t.Error("expected the failed facet to have written no claims")
	}
	if strings.Contains(rerunError, "no scripted") || strings.Contains(rerunError, "unmatched") {
		t.Errorf("expected the rerun to call only the failed facet (others have max_uses 1), got: %s", rerunError)
	}
	facetsText := string(readForgeFile(t, workingDirectory, "research/facets.json"))
	if strings.Contains(facetsText, `"failed"`) {
		t.Errorf("expected no facet left failed after the rerun (exit %d):\n%s", secondExit, facetsText)
	}
}

// S31 T35 / S71 T09 (R07, D06, E07, E19, E20): with no Python on PATH the Go extractor gives one verified and one rejected claim.
func TestResearchVerifiesQuotesWithoutPython(t *testing.T) {
	workingDirectory := t.TempDir()
	goDirectory := filepath.Dir(waveNineFindExecutable(t, "go"))
	emptyDirectory := t.TempDir()
	script := waveNineResearchScript(t, []string{waveNineSourceQuote, waveNineMissingQuote})
	environment := waveNineResearchProject(t, workingDirectory, script, "PATH="+emptyDirectory+string(os.PathListSeparator)+goDirectory)
	environment = waveNineWithoutPython(environment)
	answersPath := waveNineGapAnswers(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "research", "--answers", answersPath)

	claimsText := string(readForgeFile(t, workingDirectory, "research/claims.jsonl"))
	verifiedLine, rejectedLine := "", ""
	for _, line := range strings.Split(claimsText, "\n") {
		if strings.Contains(line, "platform a") {
			verifiedLine = line
		}
		if strings.Contains(line, "platform b") {
			rejectedLine = line
		}
	}
	if !strings.Contains(verifiedLine, `"status":"verified"`) {
		t.Errorf("expected the first claim verified: %s", verifiedLine)
	}
	if !strings.Contains(rejectedLine, `"status":"rejected"`) {
		t.Errorf("expected the second claim rejected: %s", rejectedLine)
	}
}

// waveNineFindExecutable returns the full path of a program on the test's PATH.
func waveNineFindExecutable(t *testing.T, name string) string {
	t.Helper()

	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s not found on PATH", name)
	}
	return path
}

// waveNineWithoutPython keeps only the last PATH entry set by the test (the environment is read by exec from the last value).
func waveNineWithoutPython(environment []string) []string {
	cleaned := []string{}
	lastPath := ""
	for _, entry := range environment {
		if strings.HasPrefix(entry, "PATH=") {
			lastPath = entry
			continue
		}
		cleaned = append(cleaned, entry)
	}
	return append(cleaned, lastPath)
}

// S70 T31 second half / S71 T10 (R04, R05, R07, D09, E02, E06, E24): a broken candidate exits 9 before any child runs
// and leaves no ab folder. The folders have spaces in their names.
func TestBenchABWithABrokenCandidateExits9(t *testing.T) {
	workingDirectory := filepath.Join(t.TempDir(), "work dir")
	if err := os.MkdirAll(workingDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	baselinePath := buildForgeBinary(t, t.TempDir())
	outDirectory := filepath.Join(workingDirectory, "out dir")
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_CORE=scripted", "FORGE_JUDGE=scripted")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "bench", "ab",
		"--baseline", baselinePath, "--candidate", filepath.Join(workingDirectory, "nonexistent"), "--filter", "email", "--out", outDirectory)

	if exitCode != 9 {
		t.Fatalf("expected exit 9, got %d: %s", exitCode, errorOutput)
	}
	waveFiveRequireNoFile(t, filepath.Join(outDirectory, "ab"))
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, "ab"))
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "ab"))
}

// S71 T19 (R03, E03; new row): a bad FORGE_FIX_MAX_TRIES stops the real pipeline at verify with exit 2.
func TestNewWithABadFixBudgetStopsAtVerifyWithExit2(t *testing.T) {
	workingDirectory := t.TempDir()
	waveSixRequireNode(t)
	waveEightSeedClaimPage(t, workingDirectory, waveNinePageText)
	environment := waveNineEnvironment(t, workingDirectory, waveNineMergedScript(t), "FORGE_FIX_MAX_TRIES=99")
	answersPath := writeAllGatesApprovedAnswers(t, workingDirectory)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "new", waveNineGoal, "--answers", answersPath)

	if exitCode != 2 || !strings.Contains(errorOutput, "FORGE_FIX_MAX_TRIES") {
		t.Errorf("expected exit 2 naming FORGE_FIX_MAX_TRIES, got %d: %s", exitCode, errorOutput)
	}
}

// S71 T20 (E12; new row): a missing --answers file exits 2 for new, resume and research, and creates no project.
func TestWaveNineCommandsWithAMissingAnswersFileExitTwo(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveNineEnvironment(t, workingDirectory, waveNineResearchScript(t, []string{waveNineSourceQuote}))
	missingPath := filepath.Join(workingDirectory, "no_such_answers.json")

	for _, arguments := range [][]string{{"new", waveNineGoal, "--answers", missingPath}, {"resume", "--answers", missingPath}, {"research", "--answers", missingPath}} {
		_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)
		if exitCode != 2 {
			t.Errorf("forge %s: expected exit 2, got %d: %s", arguments[0], exitCode, errorOutput)
		}
	}
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "state.json"))
}
