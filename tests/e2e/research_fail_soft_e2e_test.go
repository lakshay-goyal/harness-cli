//go:build e2e

package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// failSoftJudgeWarnMessage is the one warn line the quote check logs when the judge could not check claims (009 S01 §4).
const failSoftJudgeWarnMessage = `msg="claims left unverified because the judge failed"`

// failSoftJudgeFailureEntry is a scripted judge entry that fails every quote check whose materials hold the text.
func failSoftJudgeFailureEntry(materialsContains string) map[string]any {
	return map[string]any{"rubric_contains": "Quote support rubric", "materials_contains": materialsContains, "max_uses": 0,
		"failure": map[string]any{"message": "the judge model is not supported", "usage": waveFiveUsage}}
}

// failSoftResearchScript is the research script of wave 9 with the given judge entries in place of its judge.
func failSoftResearchScript(t *testing.T, judgeEntries ...map[string]any) string {
	t.Helper()

	script := map[string]any{}
	if err := json.Unmarshal([]byte(waveNineResearchScript(t, []string{waveNineSourceQuote})), &script); err != nil {
		t.Fatalf("could not decode the research script: %v", err)
	}
	judge := []any{}
	for _, entry := range judgeEntries {
		judge = append(judge, entry)
	}
	script["judge"] = judge
	encoded, err := json.Marshal(script)
	if err != nil {
		t.Fatalf("could not encode the research script: %v", err)
	}
	return string(encoded)
}

// failSoftClaimLines returns the lines of claims.jsonl.
func failSoftClaimLines(t *testing.T, workingDirectory string) []string {
	t.Helper()

	return strings.Split(strings.TrimSpace(string(readForgeFile(t, workingDirectory, "research/claims.jsonl"))), "\n")
}

// S01 T18 (009 R09, R12): the judge fails for one claim (not C1, which the gap entry cites); research still reaches
// the gap decisions and exits 0, that claim is saved unverified with judge_error, and stderr has the warn line.
func TestResearchGoesOnToTheGapsWhenTheJudgeFailsForOneClaim(t *testing.T) {
	workingDirectory := t.TempDir()
	failingClaimText := waveNineClaimText + " legal a"
	script := failSoftResearchScript(t, failSoftJudgeFailureEntry(failingClaimText), waveEightQuoteJudgeEntry())
	environment := waveNineResearchProject(t, workingDirectory, script)
	answersPath := waveNineGapAnswers(t, workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "research", "--answers", answersPath)

	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	readForgeFile(t, workingDirectory, "research/gaps.json")
	failingLines := 0
	for _, line := range failSoftClaimLines(t, workingDirectory) {
		if !strings.Contains(line, failingClaimText) {
			continue
		}
		failingLines++
		if !strings.Contains(line, `"status":"unverified"`) || !strings.Contains(line, `"unchecked_reason":"judge_error"`) {
			t.Errorf("expected the claim the judge failed on to be unverified with judge_error: %s", line)
		}
	}
	if failingLines != 1 {
		t.Errorf("expected one claim line for %q, got %d", failingClaimText, failingLines)
	}
	if !strings.Contains(errorOutput, failSoftJudgeWarnMessage) || !strings.Contains(errorOutput, "claims=1") {
		t.Errorf("expected the warn line with claims=1 on stderr, got: %s", errorOutput)
	}
}

// S01 T19 (009 R10): a judge that always fails blocks research with exit 7 and a message that names the judge,
// and every claim is saved with judge_error (none is lost).
func TestResearchWithAJudgeThatAlwaysFailsBlocksNamingTheJudge(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveNineResearchProject(t, workingDirectory, failSoftResearchScript(t, failSoftJudgeFailureEntry("")))
	answersPath := waveNineGapAnswers(t, workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "research", "--answers", answersPath)

	if exitCode != 7 {
		t.Fatalf("expected exit 7, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if !strings.Contains(errorOutput, "the judge could not check 6 claims") {
		t.Errorf("expected stderr to name the judge and the count, got: %s", errorOutput)
	}
	claimLines := failSoftClaimLines(t, workingDirectory)
	if len(claimLines) != len(waveNineFacets) {
		t.Fatalf("expected %d saved claims, got %d", len(waveNineFacets), len(claimLines))
	}
	for _, line := range claimLines {
		if !strings.Contains(line, `"status":"unverified"`) || !strings.Contains(line, `"unchecked_reason":"judge_error"`) {
			t.Errorf("expected every claim unverified with judge_error: %s", line)
		}
	}
}
