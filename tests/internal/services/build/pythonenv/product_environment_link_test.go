package pythonenv_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

const linkTestUserFile = "my-notes.txt"

// newLinkedFixture is a project on a real disk whose folder linkPath is a link to a folder outside the project. The
// environment in it has a python and the user's own file, and no ready mark.
func newLinkedFixture(t *testing.T, linkPath string) (*environmentFixture, string) {
	t.Helper()

	projectDirectory, outsideDirectory := t.TempDir(), t.TempDir()
	linkFullPath := filepath.Join(projectDirectory, filepath.FromSlash(linkPath))
	if err := os.MkdirAll(filepath.Dir(linkFullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDirectory, linkFullPath); err != nil {
		t.Skipf("this computer makes no links: %v", err)
	}
	fixture := newEnvironmentFixture()
	fixture.projectStore = storage.NewLocalFileStore(projectDirectory)
	for _, path := range []string{environmentTestPythonRelativePath, "exports/crewai/.venv/" + linkTestUserFile} {
		if err := fixture.projectStore.WriteFile(path, []byte("mine\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.projectStore.WriteFile("exports/crewai/.venv/pyvenv.cfg", []byte("version = 3.12.4\n")); err != nil {
		t.Fatal(err)
	}
	writeLocalInstalledPackages(t, fixture.projectStore, "exports/crewai/.venv/packages")
	return fixture, filepath.Join(projectDirectory, "exports", "crewai", ".venv", linkTestUserFile)
}

// N1: an install empties its folder first. Through a link it would empty a folder of the user, so it is refused before
// any question, for the environment itself and for every folder above it, by the build, the repair and an update.
func TestNoInstallGoesThroughALink(t *testing.T) {
	calls := map[string]func(types.ProductEnvironmentService) error{
		"build": func(service types.ProductEnvironmentService) error {
			_, err := service.PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())
			return err
		},
		"repair": func(service types.ProductEnvironmentService) error {
			_, err := service.RepairProductEnvironment(context.Background(), "crewai", yesPrompter())
			return err
		},
		"update": func(service types.ProductEnvironmentService) error {
			return service.AllowInstall(context.Background(), "crewai", yesPrompter())
		},
	}
	for _, linkPath := range []string{"exports/crewai/.venv", "exports/crewai", "exports"} {
		for name, call := range calls {
			t.Run(linkPath+"/"+name, func(t *testing.T) {
				fixture, userFile := newLinkedFixture(t, linkPath)

				err := call(fixture.service())

				var linkError *builderrors.ErrPythonEnvironmentIsLink
				if !errors.As(err, &linkError) || linkError.LinkPath != linkPath || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
					t.Fatalf("err = %v, want ErrPythonEnvironmentIsLink about %s", err, linkPath)
				}
				text := err.Error()
				if linkPath == "exports/crewai/.venv" {
					if !strings.Contains(text, "Remove the link") || strings.Contains(text, "Move the link away") {
						t.Errorf("text = %q, want the advice to remove the environment link", text)
					}
				} else if !strings.Contains(text, "Move the link away and put the real folder in its place") || strings.Contains(text, "Remove the link") {
					t.Errorf("text = %q, want the advice to put the real folder in the link's place", text)
				}
				if !strings.Contains(text, "never finished") {
					t.Errorf("text = %q, want why an install is needed", text)
				}
				fixture.requireNothingChanged(t)
				if _, err := os.Stat(userFile); err != nil {
					t.Errorf("the user's file is gone: %v", err)
				}
			})
		}
	}
}

// N1: a folder can become a link while the person thinks about the question.
func TestALinkMadeDuringTheQuestionStopsTheInstall(t *testing.T) {
	fixture := newEnvironmentFixture()
	projectDirectory, outsideDirectory := t.TempDir(), t.TempDir()
	fixture.projectStore = storage.NewLocalFileStore(projectDirectory)
	prompter := &changingPrompter{FakeQuestionPrompter: yesPrompter(), changeProject: func() error {
		return os.Symlink(outsideDirectory, filepath.Join(projectDirectory, "exports"))
	}}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	var linkError *builderrors.ErrPythonEnvironmentIsLink
	if !errors.As(err, &linkError) {
		t.Errorf("err = %v, want ErrPythonEnvironmentIsLink", err)
	}
	fixture.requireNothingChanged(t)
}

// D101: a linked environment that is ready is used as it is, and an update may start.
func TestALinkedEnvironmentThatIsReadyIsUsed(t *testing.T) {
	fixture, userFile := newLinkedFixture(t, "exports/crewai/.venv")
	if err := fixture.projectStore.WriteFile(environmentTestReadyMarkPath, []byte("crewai==1.15.52\nmcp==1.30.0\n")); err != nil {
		t.Fatal(err)
	}

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil)
	if err != nil || environment.Status != types.ProductEnvironmentReady || !environment.Reused {
		t.Errorf("environment = %+v, err = %v; want the linked one", environment, err)
	}
	if err := fixture.service().AllowInstall(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Errorf("err = %v, want the update to start", err)
	}
	fixture.requireNothingChanged(t)
	if _, err := os.Stat(userFile); err != nil {
		t.Errorf("the user's file is gone: %v", err)
	}
}

// writeLocalInstalledPackages writes the package files into a real disk store for the linked environment test.
func writeLocalInstalledPackages(t *testing.T, store types.FileStore, prefix string) {
	t.Helper()
	writeInstalledPackageFiles(store, prefix, []string{"crewai==1.15.52", "mcp==1.30.0"})
}

// changingPrompter changes the project while it answers.
type changingPrompter struct {
	*testutil.FakeQuestionPrompter
	changeProject func() error
}

// Ask changes the project and answers.
func (prompter *changingPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	if err := prompter.changeProject(); err != nil {
		return sharedmodels.Answer{}, err
	}
	return prompter.FakeQuestionPrompter.Ask(question)
}
