package pythonenv_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

const lockTestOtherProcess = 4242

// newLockedFixture is a project whose install lock is held with this content.
func newLockedFixture(t *testing.T, content string) (*environmentFixture, string) {
	t.Helper()

	lockPath := filepath.Join(t.TempDir(), "python-install.lock")
	if err := os.WriteFile(lockPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := newEnvironmentFixture()
	fixture.installLock = deployadapters.NewFileRunLock(lockPath)
	return fixture, lockPath
}

// N5: a second install in the same project stops at once and changes nothing. The first one keeps its lock.
func TestASecondInstallStopsAtOnce(t *testing.T) {
	held := `{"process_id":4242,"started_at":"` + testutil.FixedClock()().Add(-time.Minute).UTC().Format(time.RFC3339) + `"}`
	fixture, lockPath := newLockedFixture(t, held)
	fixture.isProcessRunning = func(processID int) bool { return processID == lockTestOtherProcess }

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())

	var runningError *builderrors.ErrPythonInstallRunning
	if !errors.As(err, &runningError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict || !strings.Contains(err.Error(), "process 4242") {
		t.Errorf("err = %v, want ErrPythonInstallRunning with exit 4", err)
	}
	fixture.requireNothingChanged(t)
	if content, _ := os.ReadFile(lockPath); string(content) != held {
		t.Errorf("lock = %q, want it untouched", content)
	}
}

// N5: a killed install leaves its lock behind. The next one takes it over, and gives it back at the end.
func TestTheLockOfAKilledInstallIsTakenOver(t *testing.T) {
	now := testutil.FixedClock()()
	for _, testCase := range []struct {
		name      string
		content   string
		isRunning bool
	}{
		{name: "process gone", content: `{"process_id":4242,"started_at":"` + now.UTC().Format(time.RFC3339) + `"}`},
		{name: "another program has the id now", content: `{"process_id":4242,"started_at":"` + now.Add(-2*time.Hour).UTC().Format(time.RFC3339) + `"}`, isRunning: true},
		{name: "unreadable", content: "", isRunning: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, lockPath := newLockedFixture(t, testCase.content)
			fixture.isProcessRunning = func(int) bool { return testCase.isRunning }

			environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())

			if err != nil || environment.Status != types.ProductEnvironmentReady {
				t.Errorf("environment = %+v, err = %v; want ready", environment, err)
			}
			if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
				t.Errorf("the lock is still there: %v", err)
			}
		})
	}
}

// N5: a failed install gives the lock back too, and the lock names this process while it installs.
func TestAFailedInstallGivesTheLockBack(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "python-install.lock")
	fixture := newEnvironmentFixture()
	fixture.installLock = deployadapters.NewFileRunLock(lockPath)
	fixture.failInstall = true
	contentDuringInstall := ""
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if installsPackages(request.Command) {
			content, _ := os.ReadFile(lockPath)
			contentDuringInstall = string(content)
		}
		return fixture.answer(request)
	}

	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err == nil {
		t.Error("want the error of the install")
	}

	if !strings.Contains(contentDuringInstall, `"process_id":`) {
		t.Errorf("lock during the install = %q, want this process in it", contentDuringInstall)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Errorf("the lock is still there: %v", err)
	}
}

// N5: when another Forge finished the same install while the person was asked, nothing is installed twice.
func TestAnInstallThatFinishedDuringTheQuestionIsKept(t *testing.T) {
	fixture := newEnvironmentFixture()
	prompter := &changingPrompter{FakeQuestionPrompter: yesPrompter(), changeProject: func() error {
		if err := fixture.projectStore.WriteFile(environmentTestPythonRelativePath, []byte("#!python\n")); err != nil {
			return err
		}
		if err := fixture.projectStore.WriteFile("exports/crewai/.venv/pyvenv.cfg", []byte("version = 3.12.4\n")); err != nil {
			return err
		}
		writeInstalledPackageFiles(fixture.projectStore, "exports/crewai/.venv/packages", []string{"crewai==1.15.52", "mcp==1.30.0"})
		return fixture.projectStore.WriteFile(environmentTestReadyMarkPath, []byte("crewai==1.15.52\nmcp==1.30.0\n"))
	}}

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err != nil || environment.Status != types.ProductEnvironmentReady || !environment.Reused {
		t.Errorf("environment = %+v, err = %v; want the one the other Forge made", environment, err)
	}
	fixture.requireNothingChanged(t)
}

// F07, V3: a Forge that was killed during the takeover leaves a second file behind, which stops every install. The text
// names the process and the file that may be deleted then, and deleting it helps.
func TestALeftTakeoverFileIsNamed(t *testing.T) {
	fixture, lockPath := newLockedFixture(t, `{"process_id":4242,"started_at":"`+testutil.FixedClock()().UTC().Format(time.RFC3339)+`"}`)
	fixture.isProcessRunning = func(int) bool { return false }
	fixture.installLockFile = ".forge/python-install.lock"
	if err := os.WriteFile(lockPath+".takeover", nil, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())

	var leftError *builderrors.ErrPythonInstallLockLeft
	if !errors.As(err, &leftError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict {
		t.Fatalf("err = %v, want ErrPythonInstallLockLeft with exit 4", err)
	}
	for _, want := range []string{"process 4242", "delete .forge/python-install.lock.takeover", "gone"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("text = %q, want %q in it", err, want)
		}
	}
	fixture.requireNothingChanged(t)
	if err := os.Remove(lockPath + ".takeover"); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Errorf("err = %v, want the install to work without the file", err)
	}
}
