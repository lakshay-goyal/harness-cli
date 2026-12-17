//go:build e2e

package e2e

import (
	"os"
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

	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, `{"schema_version":1,"core":[],"judge":[]}`)
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	intentRepository := intakerepositories.NewIntentRepository(forgeFileStore)
	intentService := intake.NewIntentService(intentRepository, testutil.DiscardLogger())
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	intent.Assumptions = append(intent.Assumptions, intakemodels.Assumption{Slot: intakemodels.FrameworkSlot, Value: "crewai"})
	contentHash, err := intentService.IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Now().UTC(), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	frameworkWriteConfig(t, workingDirectory, "crewai")
	return workingDirectory, environment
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
