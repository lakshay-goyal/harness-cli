package build_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// secretEnvTestSpec needs two secrets; one is listed twice and one has spaces, as a hand-edited spec might.
func secretEnvTestSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{Secrets: []string{"SMTP_PASSWORD", " GMAIL_USER ", "SMTP_PASSWORD", " "}}
}

// newSecretEnvTestService builds the real service on a memory store with a fixed spec and shell environment.
func newSecretEnvTestService(fileStore types.SecretFileStore, spec *designmodels.WorkflowSpec, environment []string) types.SecretEnvFileService {
	specService := &buildServiceFakeSpecService{callLog: &buildServiceCallLog{}, spec: spec}
	return build.NewSecretEnvFileService(specService, buildrepositories.NewSecretEnvFileRepository(fileStore),
		types.SecretEnvFileSettings{BaseEnvironment: environment}, testutil.DiscardLogger())
}

func TestWriteSecretEnvFilesWritesExampleEnvAndGitignore(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newSecretEnvTestService(fileStore, secretEnvTestSpec(), nil)

	result, err := service.WriteSecretEnvFiles(secretEnvTestSpec())

	if err != nil {
		t.Fatalf("WriteSecretEnvFiles: %v", err)
	}
	wantNames := []string{"GMAIL_USER", "SMTP_PASSWORD"}
	if !reflect.DeepEqual(result.SecretNames, wantNames) || !reflect.DeepEqual(result.AddedNames, wantNames) || !reflect.DeepEqual(result.MissingNames, wantNames) {
		t.Fatalf("result = %+v, want every name secret, added and missing", result)
	}
	example, _ := fileStore.ReadFile(buildmodels.SecretEnvExampleFileName)
	envFile, _ := fileStore.ReadFile(buildmodels.SecretEnvFileName)
	gitignore, _ := fileStore.ReadFile(".gitignore")
	for _, text := range []string{string(example), string(envFile)} {
		if !strings.Contains(text, "GMAIL_USER=\nSMTP_PASSWORD=\n") {
			t.Errorf("expected both names with empty values, got %q", text)
		}
	}
	if string(gitignore) != ".env\n" {
		t.Errorf(".gitignore = %q, want .env", gitignore)
	}
	if !strings.HasSuffix(result.EnvFile, ".env") || !strings.HasSuffix(result.ExampleFile, ".env.example") {
		t.Errorf("unexpected paths %q %q", result.EnvFile, result.ExampleFile)
	}
}

func TestWriteSecretEnvFilesKeepsValuesTheUserFilledIn(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(buildmodels.SecretEnvFileName, []byte("GMAIL_USER=me@example.com\n")); err != nil {
		t.Fatal(err)
	}
	service := newSecretEnvTestService(fileStore, secretEnvTestSpec(), nil)

	result, err := service.WriteSecretEnvFiles(secretEnvTestSpec())

	if err != nil {
		t.Fatalf("WriteSecretEnvFiles: %v", err)
	}
	if !reflect.DeepEqual(result.AddedNames, []string{"SMTP_PASSWORD"}) || !reflect.DeepEqual(result.MissingNames, []string{"SMTP_PASSWORD"}) {
		t.Fatalf("result = %+v, want only SMTP_PASSWORD added and missing", result)
	}
	envFile, _ := fileStore.ReadFile(buildmodels.SecretEnvFileName)
	if string(envFile) != "GMAIL_USER=me@example.com\nSMTP_PASSWORD=\n" {
		t.Fatalf(".env = %q", envFile)
	}
}

func TestWriteSecretEnvFilesDoesNotRewriteACompleteEnvFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	complete := "# mine\nGMAIL_USER=me@example.com\nSMTP_PASSWORD=filled"
	if err := fileStore.WriteFile(buildmodels.SecretEnvFileName, []byte(complete)); err != nil {
		t.Fatal(err)
	}
	service := newSecretEnvTestService(fileStore, secretEnvTestSpec(), nil)

	result, err := service.WriteSecretEnvFiles(secretEnvTestSpec())

	if err != nil || len(result.AddedNames) != 0 || len(result.MissingNames) != 0 {
		t.Fatalf("result = %+v, %v; want nothing added or missing", result, err)
	}
	envFile, _ := fileStore.ReadFile(buildmodels.SecretEnvFileName)
	if string(envFile) != complete {
		t.Fatalf(".env changed to %q", envFile)
	}
}

func TestWriteSecretEnvFilesCountsShellValuesAsFilled(t *testing.T) {
	service := newSecretEnvTestService(storage.NewMemoryFileStore(), secretEnvTestSpec(), []string{"SMTP_PASSWORD=from-shell", "GMAIL_USER= "})

	result, err := service.WriteSecretEnvFiles(secretEnvTestSpec())

	if err != nil || !reflect.DeepEqual(result.MissingNames, []string{"GMAIL_USER"}) {
		t.Fatalf("result = %+v, %v; want only GMAIL_USER missing (a blank shell value does not count)", result, err)
	}
}

func TestWriteSecretEnvFilesWithoutSecretsWritesNothing(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newSecretEnvTestService(fileStore, &designmodels.WorkflowSpec{}, nil)

	result, err := service.WriteSecretEnvFiles(&designmodels.WorkflowSpec{})

	if err != nil || len(result.SecretNames) != 0 || result.EnvFile != "" {
		t.Fatalf("result = %+v, %v; want no secrets and no files", result, err)
	}
	files, _ := fileStore.ListFiles("")
	if len(files) != 0 {
		t.Fatalf("expected no file written, got %v", files)
	}
}

func TestWriteSecretEnvFilesWrapsStoreErrors(t *testing.T) {
	testCases := []struct {
		name      string
		fileStore types.SecretFileStore
		want      any
	}{
		{name: "gitignore read fails", fileStore: testutil.FailingSecretFileStore{}, want: &builderrors.ErrWritingSecretEnvFiles{}},
		{name: ".env write fails", fileStore: testutil.NewSecretWriteFailingStore(), want: &builderrors.ErrWritingSecretEnvFiles{}},
		{name: ".env read fails", fileStore: &secretEnvReadFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}, want: &builderrors.ErrReadingSecretEnvFile{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newSecretEnvTestService(testCase.fileStore, secretEnvTestSpec(), nil)

			_, err := service.WriteSecretEnvFiles(secretEnvTestSpec())

			if !errors.Is(err, testutil.ErrDiskFull) || reflect.TypeOf(err) != reflect.TypeOf(testCase.want) {
				t.Fatalf("err = %T %v, want %T wrapping ErrDiskFull", err, err, testCase.want)
			}
		})
	}
}

func TestPrepareSecretEnvFilesWritesFilesForTheProjectSpec(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(buildmodels.SecretEnvFileName, []byte("GMAIL_USER=me@example.com\n")); err != nil {
		t.Fatal(err)
	}

	missing, err := newSecretEnvTestService(fileStore, secretEnvTestSpec(), nil).PrepareSecretEnvFiles()
	filledByShell, shellErr := newSecretEnvTestService(fileStore, secretEnvTestSpec(), []string{"SMTP_PASSWORD=x"}).PrepareSecretEnvFiles()

	if err != nil || !reflect.DeepEqual(missing.MissingNames, []string{"SMTP_PASSWORD"}) {
		t.Fatalf("missing = %+v, %v; want SMTP_PASSWORD", missing, err)
	}
	if exists, _ := fileStore.FileExists(buildmodels.SecretEnvExampleFileName); !exists {
		t.Error("expected .env.example to be written for a project built before it existed")
	}
	envFile, _ := fileStore.ReadFile(buildmodels.SecretEnvFileName)
	if string(envFile) != "GMAIL_USER=me@example.com\nSMTP_PASSWORD=\n" {
		t.Errorf("expected the missing name appended once, got %q", envFile)
	}
	if shellErr != nil || len(filledByShell.MissingNames) != 0 {
		t.Fatalf("with the shell value: missing = %+v, %v; want none", filledByShell, shellErr)
	}
}

func TestPrepareSecretEnvFilesReturnsSpecAndReadErrors(t *testing.T) {
	specError := errors.New("no spec")
	specService := &buildServiceFakeSpecService{callLog: &buildServiceCallLog{}, getError: specError}
	withoutSpec := build.NewSecretEnvFileService(specService, buildrepositories.NewSecretEnvFileRepository(storage.NewMemoryFileStore()),
		types.SecretEnvFileSettings{}, testutil.DiscardLogger())
	unreadable := newSecretEnvTestService(&secretEnvReadFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}, secretEnvTestSpec(), nil)

	_, specErr := withoutSpec.PrepareSecretEnvFiles()
	_, readErr := unreadable.PrepareSecretEnvFiles()

	if !errors.Is(specErr, specError) {
		t.Errorf("spec error = %v, want it passed through", specErr)
	}
	var readError *builderrors.ErrReadingSecretEnvFile
	if !errors.As(readErr, &readError) {
		t.Errorf("read error = %T %v, want ErrReadingSecretEnvFile", readErr, readErr)
	}
}

func TestWriteSecretEnvFilesRefusesAnEntryThatIsNotAName(t *testing.T) {
	testCases := []struct {
		name     string
		secrets  []string
		position int
	}{
		{name: "a pasted key value", secrets: []string{"GMAIL_USER", "sk-live-1234567890"}, position: 2},
		{name: "name with equals", secrets: []string{"A=B"}, position: 1},
		{name: "name starting with hash", secrets: []string{"#X"}, position: 1},
		{name: "name starting with a digit", secrets: []string{" ", "1KEY"}, position: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			spec := &designmodels.WorkflowSpec{Secrets: testCase.secrets}

			_, err := newSecretEnvTestService(fileStore, spec, nil).WriteSecretEnvFiles(spec)

			var nameError *builderrors.ErrInvalidSecretName
			if !errors.As(err, &nameError) || nameError.Position != testCase.position {
				t.Fatalf("err = %T %v, want ErrInvalidSecretName at %d", err, err, testCase.position)
			}
			for _, secret := range testCase.secrets {
				if strings.TrimSpace(secret) != "" && strings.Contains(err.Error(), secret) {
					t.Errorf("the message must not repeat the entry %q: %q", secret, err.Error())
				}
			}
			if files, _ := fileStore.ListFiles(""); len(files) != 0 {
				t.Errorf("expected no file written, got %v", files)
			}
		})
	}
}

func TestSecretEnvironmentAddsFilledValuesAndLetsTheShellWin(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(buildmodels.SecretEnvFileName, []byte("GMAIL_USER=me@example.com\nSMTP_PASSWORD=from-file\nEMPTY=\nBLANK_IN_SHELL=from-file-2\nONLY_IN_SHELL=\n")); err != nil {
		t.Fatal(err)
	}
	service := newSecretEnvTestService(fileStore, secretEnvTestSpec(), []string{"PATH=/bin", "SMTP_PASSWORD=from-shell", "BLANK_IN_SHELL=", "ONLY_IN_SHELL=shell-only"})

	secretEnvironment, err := service.SecretEnvironment()

	// Every name listed in .env is hidden with the value the run gets, also when that value comes from the shell.
	wantVariables := []string{"PATH=/bin", "SMTP_PASSWORD=from-shell", "BLANK_IN_SHELL=", "ONLY_IN_SHELL=shell-only", "GMAIL_USER=me@example.com", "BLANK_IN_SHELL=from-file-2"}
	wantValues := []string{"me@example.com", "from-shell", "from-file-2", "shell-only"}
	if err != nil || !reflect.DeepEqual(secretEnvironment.Variables, wantVariables) || !reflect.DeepEqual(secretEnvironment.SecretValues, wantValues) {
		t.Fatalf("environment = %+v, %v; want %v and values %v", secretEnvironment, err, wantVariables, wantValues)
	}
}

func TestSecretEnvironmentReturnsReadError(t *testing.T) {
	_, err := newSecretEnvTestService(testutil.FailingSecretFileStore{}, secretEnvTestSpec(), nil).SecretEnvironment()

	var readError *builderrors.ErrReadingSecretEnvFile
	if !errors.As(err, &readError) {
		t.Fatalf("err = %T %v, want ErrReadingSecretEnvFile", err, err)
	}
}

func TestBuildWritesSecretEnvFilesBeforeTheGate(t *testing.T) {
	spec := buildServiceXPostingSpec()
	spec.Secrets = []string{"X_API_TOKEN"}
	fixture := newBuildServiceFixture(t, spec)
	secretStore := storage.NewMemoryFileStore()
	fixture.secretEnvFileService = newSecretEnvTestService(secretStore, spec, nil)

	result, err := fixture.run()

	if err != nil || !result.GateApproved {
		t.Fatalf("expected a passing build, got %v (gate %v)", err, result.GateApproved)
	}
	if !reflect.DeepEqual(result.Secrets.MissingNames, []string{"X_API_TOKEN"}) {
		t.Fatalf("result.Secrets = %+v, want X_API_TOKEN missing", result.Secrets)
	}
	if exists, _ := secretStore.FileExists(buildmodels.SecretEnvExampleFileName); !exists {
		t.Fatal("expected .env.example to be written")
	}
}

func TestBuildStopsBeforeTheGateWhenSecretFilesCannotBeWritten(t *testing.T) {
	spec := buildServiceXPostingSpec()
	spec.Secrets = []string{"X_API_TOKEN"}
	fixture := newBuildServiceFixture(t, spec)
	fixture.secretEnvFileService = newSecretEnvTestService(testutil.FailingSecretFileStore{}, spec, nil)

	result, err := fixture.run()

	var writeError *builderrors.ErrWritingSecretEnvFiles
	if !errors.As(err, &writeError) || result.GateApproved {
		t.Fatalf("err = %T %v, gate %v; want ErrWritingSecretEnvFiles and no gate", err, err, result.GateApproved)
	}
}

// secretEnvReadFailingStore fails only reads of .env, so the earlier .gitignore and example writes succeed.
type secretEnvReadFailingStore struct {
	*storage.MemoryFileStore
}

// ReadFile fails for .env and reads every other file from memory.
func (store *secretEnvReadFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == buildmodels.SecretEnvFileName {
		return nil, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}
