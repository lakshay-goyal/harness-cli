//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// seedXPostingProject writes the S05 x-posting spec as .forge/spec.yaml, the S23 x-posting intent (with its
// budget set to budgetUSDPerMonth) through the intent repository, and the S23 claims through the research
// repository, all on storage.NewLocalFileStore(<workingDirectory>/.forge).
func seedXPostingProject(t *testing.T, workingDirectory string, budgetUSDPerMonth float64) {
	t.Helper()

	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge")); err == nil {
		t.Fatalf("%s already has a .forge folder; seed a fresh folder", workingDirectory)
	}
	writeForgeFile(t, workingDirectory, "spec.yaml", testutil.SpecTestdata(t, "x_posting_valid.yaml"))
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	intent := testutil.NewXPostingIntent()
	intent.Budget.LLMUSDPerMonth = budgetUSDPerMonth
	if err := intakerepositories.NewIntentRepository(forgeFileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	if err := researchrepositories.NewResearchRepository(forgeFileStore).AppendClaims(testutil.NewXPostingClaims()); err != nil {
		t.Fatalf("could not append the claims: %v", err)
	}
}

// S28 T04 (R03, R07, E07, E29): S25 T29, forge starts in an empty folder with no output on stderr.
func TestForgeStartsWithTheEmbeddedSlotCatalog(t *testing.T) {
	workingDirectory := t.TempDir()

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, forgeEnvironment(workingDirectory), "version")

	if exitCode != 0 || errorOutput != "" {
		t.Errorf("expected exit 0 and empty stderr, got %d, stderr %q, stdout %q", exitCode, errorOutput, standardOutput)
	}
}

// S28 T12 (R05, D05, E01): forge version still works with a bad FORGE_CORE.
func TestForgeVersionStartsWithABadCoreSetting(t *testing.T) {
	workingDirectory := t.TempDir()

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, forgeEnvironment(workingDirectory, "FORGE_CORE=nope"), "version")

	if exitCode != 0 || errorOutput != "" {
		t.Errorf("expected exit 0 and empty stderr, got %d, stderr %q", exitCode, errorOutput)
	}
}

// S28 T05 (R02, R07, E03, E05, E06, E24, E25): S23 T21, each seeded policy defect raises its own rule and the secret never prints.
func TestLintCatchesEachSeededPolicyDefect(t *testing.T) {
	cleanDirectory := t.TempDir()
	seedXPostingProject(t, cleanDirectory, 15)
	cleanOutput, cleanErrors, cleanExit := runForgeWithEnvironment(t, cleanDirectory, forgeEnvironment(cleanDirectory), "lint")
	if cleanExit != 0 || !strings.Contains(cleanOutput, "PASS") || !strings.Contains(cleanOutput, "18 rules") {
		t.Fatalf("clean project: exit %d, stderr %q, stdout:\n%s", cleanExit, cleanErrors, cleanOutput)
	}

	defects := []struct {
		fileName string
		ruleID   string
	}{
		{"lint_l0_03_external_write_unprotected.yaml", "L0-03"},
		{"lint_l0_04_missing_human_gate.yaml", "L0-04"},
		{"lint_l0_05_literal_secret.yaml", "L0-05"},
		{"lint_l0_06_rate_limit_unknown_claim.yaml", "L0-06"},
		{"lint_l0_07_criterion_uncovered.yaml", "L0-07"},
		{"lint_l0_09_egress_undeclared.yaml", "L0-09"},
	}
	for _, defect := range defects {
		t.Run(defect.ruleID, func(t *testing.T) {
			workingDirectory := t.TempDir()
			seedXPostingProject(t, workingDirectory, 15)
			writeForgeFile(t, workingDirectory, defect.fileName, testutil.SpecTestdata(t, defect.fileName))

			standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, forgeEnvironment(workingDirectory),
				"lint", "--file", defect.fileName)

			if exitCode != 6 || !strings.Contains(standardOutput, "error "+defect.ruleID) {
				t.Errorf("expected exit 6 and error %s, got %d, stderr %q, stdout:\n%s", defect.ruleID, exitCode, errorOutput, standardOutput)
			}
			if strings.Contains(standardOutput, "sk-ant") || strings.Contains(errorOutput, "sk-ant") {
				t.Errorf("the output printed a literal key:\n%s\n%s", standardOutput, errorOutput)
			}
		})
	}
}

// S28 T06 (R01, R02, R07, E04, E20, E21): S22 T19, a budget far under the projected cost exits 6 with L0-08.
func TestLintReportsProjectedCostOverBudget(t *testing.T) {
	withinDirectory := t.TempDir()
	seedXPostingProject(t, withinDirectory, 15)
	_, withinErrors, withinExit := runForgeWithEnvironment(t, withinDirectory, forgeEnvironment(withinDirectory), "lint")
	if withinExit != 0 {
		t.Fatalf("budget 15: expected exit 0, got %d, stderr %q", withinExit, withinErrors)
	}

	otherDirectory := t.TempDir()
	seedXPostingProject(t, otherDirectory, 0.01)
	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, otherDirectory, forgeEnvironment(otherDirectory), "lint")

	if exitCode != 6 || !strings.Contains(standardOutput, "error L0-08") {
		t.Errorf("budget 0.01: expected exit 6 and error L0-08, got %d, stdout:\n%s", exitCode, standardOutput)
	}
	if strings.Count(errorOutput, "Error:") != 1 {
		t.Errorf("expected one Error: line, got %q", errorOutput)
	}
}

// S28 T07 (R06, D07, E31): the Makefile runs every TypeScript asset test, not only runtime/.
func TestMakefileRunsEveryTypeScriptAssetTest(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("could not find this test file's folder")
	}
	makefile, err := os.ReadFile(filepath.Join(filepath.Dir(thisFile), "..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}

	expectedLine := `internal/assets/typescript node 22.18 node --test "**/*.test.ts"`
	if !strings.Contains(string(makefile), expectedLine) {
		t.Errorf("Makefile test-runtime is missing %q", expectedLine)
	}
}
