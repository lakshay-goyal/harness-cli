package pythonenv_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

const ownershipTestUserFile = "exports/crewai/.venv/lib/my-package.py"

// newOwnFolderFixture is a project on a real disk whose exports/crewai/.venv was made by the person, with a yes that was
// recorded before.
func newOwnFolderFixture(t *testing.T, recordedAnswer string) *environmentFixture {
	t.Helper()

	fixture := newEnvironmentFixture()
	fixture.projectStore = storage.NewLocalFileStore(t.TempDir())
	if err := fixture.projectStore.WriteFile(ownershipTestUserFile, []byte("mine\n")); err != nil {
		t.Fatal(err)
	}
	fixture.record(t, recordedAnswer)
	return fixture
}

// record saves an answer to the install question; "" saves nothing.
func (fixture *environmentFixture) record(t *testing.T, answer string) {
	t.Helper()

	if answer == "" {
		return
	}
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore), testutil.DiscardLogger(), testutil.FixedClock())
	decision := sharedmodels.ConfigDecision{ID: "python_environment.crewai", Question: "Install?", Values: []string{answer}}
	if err := configService.RecordDecision(decision); err != nil {
		t.Fatal(err)
	}
}

// installCalls are the three ways to an install.
var installCalls = map[string]func(types.ProductEnvironmentService, types.Prompter) error{
	"build": func(service types.ProductEnvironmentService, prompter types.Prompter) error {
		_, err := service.PrepareProductEnvironment(context.Background(), "crewai", prompter)
		return err
	},
	"repair": func(service types.ProductEnvironmentService, prompter types.Prompter) error {
		_, err := service.RepairProductEnvironment(context.Background(), "crewai", prompter)
		return err
	},
	"update": func(service types.ProductEnvironmentService, prompter types.Prompter) error {
		return service.AllowInstall(context.Background(), "crewai", prompter)
	},
}

// F03: a yes that was recorded before is no yes to empty a folder that Forge did not make. Without a person, or after a
// no, nothing happens, and the text says why and what to do.
func TestAFolderThatForgeDidNotMakeIsNeverEmptiedWithoutAPerson(t *testing.T) {
	prompters := map[string]types.Prompter{
		"nobody":       nil,
		"closed input": closedPrompter{},
		"a no":         &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerNo}},
	}
	for callName, call := range installCalls {
		for prompterName, prompter := range prompters {
			t.Run(callName+"/"+prompterName, func(t *testing.T) {
				fixture := newOwnFolderFixture(t, "yes")

				err := call(fixture.service(), prompter)

				var notForgesError *builderrors.ErrPythonEnvironmentNotForges
				if !errors.As(err, &notForgesError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
					t.Fatalf("err = %v, want ErrPythonEnvironmentNotForges with exit 7", err)
				}
				if text := err.Error(); !strings.Contains(text, "empties it first") || !strings.Contains(text, "Move the folder away") {
					t.Errorf("text = %q, want what an install does and what to do", text)
				}
				fixture.requireNothingChanged(t)
				if isThere, _ := fixture.projectStore.FileExists(ownershipTestUserFile); !isThere {
					t.Error("the person's file is gone")
				}
			})
		}
	}
}

// F03: with a person there Forge asks, also after an earlier yes, and the question says that the folder will be emptied.
func TestForgeAsksBeforeItEmptiesAFolderItDidNotMake(t *testing.T) {
	for callName, call := range installCalls {
		t.Run(callName, func(t *testing.T) {
			fixture := newOwnFolderFixture(t, "yes")
			prompter := yesPrompter()

			if err := call(fixture.service(), prompter); err != nil {
				t.Fatalf("err = %v, want the install to go on after the yes", err)
			}

			if len(prompter.Questions) != 1 || !strings.Contains(prompter.Questions[0].Text, "exports/crewai/.venv is emptied first") {
				t.Fatalf("questions = %+v, want one that says the folder is emptied", prompter.Questions)
			}
			// The yes of an update is for the install that comes later, when nobody is asked any more.
			if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil); err != nil {
				t.Errorf("err = %v, want the later install to need no second yes", err)
			}
			if fixture.createdCounter != 1 {
				t.Errorf("made %d environments, want one", fixture.createdCounter)
			}
		})
	}
}

// F03: an install that was stopped half way left a folder that Forge made, so the next one needs no new yes.
func TestAFolderOfAStoppedInstallIsForges(t *testing.T) {
	for name, fail := range map[string]func(*environmentFixture){
		"installing": func(fixture *environmentFixture) { fixture.failInstall = true },
		"creating": func(fixture *environmentFixture) {
			answer := fixture.runner.Handler
			fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
				made := answer(request)
				if createsEnvironment(request.Command) && fixture.createdCounter == 1 {
					return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("no space left")}}
				}
				return made
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newEnvironmentFixture()
			fixture.projectStore = storage.NewLocalFileStore(t.TempDir())
			fixture.record(t, "yes")
			fail(fixture)
			if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil); err == nil {
				t.Fatal("want the error of the first install")
			}
			fixture.failInstall = false

			environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil)

			if err != nil || environment.Status != types.ProductEnvironmentReady {
				t.Errorf("environment = %+v, err = %v; want ready without a question", environment, err)
			}
		})
	}
}

// F03: a folder that appears while the person thinks about the question is not emptied either.
func TestAFolderMadeDuringTheQuestionIsNotEmptied(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.projectStore = storage.NewLocalFileStore(t.TempDir())
	prompter := &changingPrompter{FakeQuestionPrompter: yesPrompter(), changeProject: func() error {
		return os.MkdirAll(filepath.Join(fixture.projectStore.RootDirectory(), "exports", "crewai", ".venv", "lib"), 0o755)
	}}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	var notForgesError *builderrors.ErrPythonEnvironmentNotForges
	if !errors.As(err, &notForgesError) {
		t.Errorf("err = %v, want ErrPythonEnvironmentNotForges", err)
	}
	fixture.requireNothingChanged(t)
}

// F02: the question itself names the size, so the person knows it before the yes.
func TestTheQuestionNamesTheSize(t *testing.T) {
	for name, testCase := range map[string]struct {
		framework string
		wantSize  string
	}{
		"crewai": {framework: "crewai", wantSize: "about 570 MB"},
		"python": {framework: "python", wantSize: "about 40 MB"},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newEnvironmentFixture()
			prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerNo}}

			if _, err := fixture.service().PrepareProductEnvironment(context.Background(), testCase.framework, prompter); err != nil {
				t.Fatal(err)
			}

			if len(prompter.Questions) != 1 || !strings.Contains(prompter.Questions[0].Why, testCase.wantSize) {
				t.Errorf("questions = %+v, want %q in Why", prompter.Questions, testCase.wantSize)
			}
		})
	}
}

// Major (D101, ADR 0010): while the question waits, an unmarked environment folder is replaced by a link to outside.
// The yes must not write the owner mark through the link.
func TestALinkMadeDuringTheQuestionGetsNoOwnerMarkOutside(t *testing.T) {
	fixture := newOwnFolderFixture(t, "")
	ownFolder := filepath.Join(fixture.projectStore.RootDirectory(), "exports", "crewai", ".venv")
	outside := t.TempDir()
	prompter := &changingPrompter{FakeQuestionPrompter: yesPrompter(), changeProject: func() error {
		if err := os.RemoveAll(ownFolder); err != nil {
			return err
		}
		return os.Symlink(outside, ownFolder)
	}}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	var linkError *builderrors.ErrPythonEnvironmentIsLink
	if !errors.As(err, &linkError) {
		t.Fatalf("err = %v, want ErrPythonEnvironmentIsLink", err)
	}
	if _, statError := os.Stat(filepath.Join(outside, "forge-made.txt")); !errors.Is(statError, fs.ErrNotExist) {
		t.Errorf("owner mark was written outside the project: %v", statError)
	}
}

// Major (D101, ADR 0010): the folder becomes a link while the create step runs. No owner mark is written through it.
func TestALinkMadeDuringTheCreateStepGetsNoOwnerMarkOutside(t *testing.T) {
	fixture := newEnvironmentFixture()
	projectRoot := t.TempDir()
	fixture.projectStore = storage.NewLocalFileStore(projectRoot)
	outside := t.TempDir()
	answer := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if createsEnvironment(request.Command) && fixture.createdCounter == 0 {
			venv := filepath.Join(projectRoot, "exports", "crewai", ".venv")
			if err := os.MkdirAll(filepath.Dir(venv), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, venv); err != nil {
				t.Fatal(err)
			}
			return &testutil.FakeAnswer{}
		}
		return answer(request)
	}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())

	var linkError *builderrors.ErrPythonEnvironmentIsLink
	if !errors.As(err, &linkError) {
		t.Fatalf("err = %v, want ErrPythonEnvironmentIsLink", err)
	}
	for _, name := range []string{"forge-made.txt", "forge-ready.txt"} {
		if _, statError := os.Stat(filepath.Join(outside, name)); !errors.Is(statError, fs.ErrNotExist) {
			t.Errorf("%s was written outside the project: %v", name, statError)
		}
	}
}

// R3: a no to emptying a user-made folder is recorded under the folder question's own id, so it never overwrites a
// previously recorded yes to installing the packages.
func TestANoToEmptyingAUserFolderKeepsTheRecordedInstallYes(t *testing.T) {
	fixture := newOwnFolderFixture(t, "yes")
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerNo}}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	var notForgesError *builderrors.ErrPythonEnvironmentNotForges
	if !errors.As(err, &notForgesError) {
		t.Fatalf("err = %v, want ErrPythonEnvironmentNotForges", err)
	}
	if len(prompter.Questions) != 1 {
		t.Fatalf("questions = %+v, want one", prompter.Questions)
	}
	folderQuestionID := prompter.Questions[0].ID
	if folderQuestionID == "python_environment.crewai" {
		t.Fatalf("folder question id = %q, want its own id", folderQuestionID)
	}
	config, err := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore),
		testutil.DiscardLogger(), testutil.FixedClock()).LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	packageYes, folderNo := false, false
	for _, decision := range config.Decisions {
		if len(decision.Values) != 1 {
			continue
		}
		if decision.ID == "python_environment.crewai" && decision.Values[0] == sharedmodels.ConfirmAnswerYes {
			packageYes = true
		}
		if decision.ID == folderQuestionID && decision.Values[0] == sharedmodels.ConfirmAnswerNo {
			folderNo = true
		}
	}
	if !packageYes || !folderNo {
		t.Errorf("packageYes = %v, folderNo = %v in %+v; want the install yes kept and the folder no under its own id",
			packageYes, folderNo, config.Decisions)
	}
}

// R3: a yes to emptying a user-made folder also lets the pending headless install go on, as one install question.
func TestAYesToEmptyingAUserFolderAllowsTheLaterHeadlessInstall(t *testing.T) {
	fixture := newOwnFolderFixture(t, "")

	if err := fixture.service().AllowInstall(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Fatalf("err = %v, want the update to start after the yes", err)
	}
	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil)

	if err != nil || environment.Status != types.ProductEnvironmentReady || fixture.createdCounter != 1 {
		t.Errorf("environment = %+v, err = %v, created %d; want one headless install after the folder yes", environment, err, fixture.createdCounter)
	}
}
