package buildrepositories_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	buildrepositories "harness_cli/internal/repositories/buildrepositories"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

func TestParseEnvTextReadsNamesAndValues(t *testing.T) {
	text := "# a comment\n\nGMAIL_USER=me@example.com\nexport SLACK_TOKEN=\"quoted value\"\nSINGLE='x'\nEMPTY=\n" +
		"no assignment here\n=no name\n  SPACED  =  padded  \nWITH_EQUALS=a=b\n"

	entries := buildrepositories.ParseEnvText(text)

	want := []buildmodels.SecretEnvEntry{
		{Name: "GMAIL_USER", Value: "me@example.com"},
		{Name: "SLACK_TOKEN", Value: "quoted value"},
		{Name: "SINGLE", Value: "x"},
		{Name: "EMPTY", Value: ""},
		{Name: "SPACED", Value: "padded"},
		{Name: "WITH_EQUALS", Value: "a=b"},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("entries = %#v, want %#v", entries, want)
	}
}

func TestParseEnvTextKeepsMismatchedQuotes(t *testing.T) {
	entries := buildrepositories.ParseEnvText("NAME=\"open\nOTHER='x\"\nONE=\"\n")

	want := []buildmodels.SecretEnvEntry{{Name: "NAME", Value: "\"open"}, {Name: "OTHER", Value: "'x\""}, {Name: "ONE", Value: "\""}}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("entries = %#v, want %#v", entries, want)
	}
}

func TestParseEnvTextHandlesCommentsQuotesAndCRLF(t *testing.T) {
	testCases := []struct {
		name string
		line string
		want string
	}{
		{name: "CRLF line end", line: "KEY=value\r\n", want: "value"},
		{name: "inline comment after unquoted value", line: "KEY=value # my note", want: "value"},
		{name: "hash inside a word is kept", line: "KEY=ab#cd", want: "ab#cd"},
		{name: "comment after double quoted value", line: `KEY="x y" # note`, want: "x y"},
		{name: "quoted value keeps its hash", line: `KEY="a # b"`, want: "a # b"},
		{name: "comment after single quoted value", line: "KEY='x' # note", want: "x"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			entries := buildrepositories.ParseEnvText(testCase.line)

			if len(entries) != 1 || entries[0].Name != "KEY" || entries[0].Value != testCase.want {
				t.Fatalf("entries = %#v, want KEY=%q", entries, testCase.want)
			}
		})
	}
}

func TestParseEnvTextKeepsEveryLineOfADuplicateName(t *testing.T) {
	entries := buildrepositories.ParseEnvText("A=\nA=filled\n")

	want := []buildmodels.SecretEnvEntry{{Name: "A", Value: ""}, {Name: "A", Value: "filled"}}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("entries = %#v, want %#v", entries, want)
	}
}

func TestFindEnvEntriesWithoutFileReturnsNoEntries(t *testing.T) {
	repository := buildrepositories.NewSecretEnvFileRepository(storage.NewMemoryFileStore())

	entries, err := repository.FindEnvEntries()

	if err != nil || entries == nil || len(entries) != 0 {
		t.Fatalf("FindEnvEntries() = %#v, %v; want an empty list and no error", entries, err)
	}
}

func TestFindEnvEntriesReturnsReadError(t *testing.T) {
	repository := buildrepositories.NewSecretEnvFileRepository(testutil.FailingSecretFileStore{})

	_, err := repository.FindEnvEntries()

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("err = %v, want ErrDiskFull", err)
	}
}

func TestAppendEnvNamesCreatesFileWithHeader(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := buildrepositories.NewSecretEnvFileRepository(fileStore)

	if err := repository.AppendEnvNames([]string{"A_KEY", "B_PASSWORD"}); err != nil {
		t.Fatalf("AppendEnvNames: %v", err)
	}

	data, err := fileStore.ReadFile(buildmodels.SecretEnvFileName)
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if string(data) != buildrepositories.EnvFileHeader+"A_KEY=\nB_PASSWORD=\n" {
		t.Fatalf(".env = %q", data)
	}
}

func TestAppendEnvNamesKeepsExistingLinesByteForByte(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	existing := "# mine\nA_KEY=filled-in"
	if err := fileStore.WriteFile(buildmodels.SecretEnvFileName, []byte(existing)); err != nil {
		t.Fatal(err)
	}
	repository := buildrepositories.NewSecretEnvFileRepository(fileStore)

	if err := repository.AppendEnvNames([]string{"B_PASSWORD"}); err != nil {
		t.Fatalf("AppendEnvNames: %v", err)
	}

	data, _ := fileStore.ReadFile(buildmodels.SecretEnvFileName)
	if string(data) != existing+"\nB_PASSWORD=\n" {
		t.Fatalf(".env = %q", data)
	}
}

func TestAppendEnvNamesWritesOwnerOnlyFile(t *testing.T) {
	directory := t.TempDir()
	repository := buildrepositories.NewSecretEnvFileRepository(storage.AsSecretFileStore(storage.NewLocalFileStore(directory)))

	if err := repository.AppendEnvNames([]string{"A_KEY"}); err != nil {
		t.Fatalf("AppendEnvNames: %v", err)
	}

	info, err := os.Stat(filepath.Join(directory, buildmodels.SecretEnvFileName))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf(".env mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestAppendEnvNamesReturnsReadAndWriteErrors(t *testing.T) {
	if err := buildrepositories.NewSecretEnvFileRepository(testutil.FailingSecretFileStore{}).AppendEnvNames([]string{"A"}); !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("read failure: err = %v, want ErrDiskFull", err)
	}
	if err := buildrepositories.NewSecretEnvFileRepository(testutil.NewSecretWriteFailingStore()).AppendEnvNames([]string{"A"}); !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("write failure: err = %v, want ErrDiskFull", err)
	}
}

func TestSaveEnvExampleWritesNamesOnly(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := buildrepositories.NewSecretEnvFileRepository(fileStore)

	if err := repository.SaveEnvExample([]string{"A_KEY", "B_PASSWORD"}); err != nil {
		t.Fatalf("SaveEnvExample: %v", err)
	}

	data, _ := fileStore.ReadFile(buildmodels.SecretEnvExampleFileName)
	if string(data) != buildrepositories.EnvExampleHeader+"A_KEY=\nB_PASSWORD=\n" {
		t.Fatalf(".env.example = %q", data)
	}
}

func TestIgnoreEnvFileInGitAddsTheLineOnce(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(buildrepositories.ProjectGitignoreFileName, []byte("node_modules/")); err != nil {
		t.Fatal(err)
	}
	repository := buildrepositories.NewSecretEnvFileRepository(fileStore)

	for attempt := 0; attempt < 2; attempt++ {
		if err := repository.IgnoreEnvFileInGit(); err != nil {
			t.Fatalf("IgnoreEnvFileInGit: %v", err)
		}
	}

	data, _ := fileStore.ReadFile(buildrepositories.ProjectGitignoreFileName)
	if string(data) != "node_modules/\n.env\n" {
		t.Fatalf(".gitignore = %q", data)
	}
}

func TestIgnoreEnvFileInGitCreatesTheFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	if err := buildrepositories.NewSecretEnvFileRepository(fileStore).IgnoreEnvFileInGit(); err != nil {
		t.Fatalf("IgnoreEnvFileInGit: %v", err)
	}

	data, _ := fileStore.ReadFile(buildrepositories.ProjectGitignoreFileName)
	if string(data) != ".env\n" {
		t.Fatalf(".gitignore = %q", data)
	}
}

func TestIgnoreEnvFileInGitReturnsReadError(t *testing.T) {
	if err := buildrepositories.NewSecretEnvFileRepository(testutil.FailingSecretFileStore{}).IgnoreEnvFileInGit(); !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("err = %v, want ErrDiskFull", err)
	}
}

func TestEnvPathsAreInsideTheProjectFolder(t *testing.T) {
	directory := t.TempDir()
	repository := buildrepositories.NewSecretEnvFileRepository(storage.AsSecretFileStore(storage.NewLocalFileStore(directory)))

	if repository.EnvFilePath() != filepath.Join(directory, ".env") {
		t.Fatalf("EnvFilePath = %q", repository.EnvFilePath())
	}
	if repository.EnvExamplePath() != filepath.Join(directory, ".env.example") {
		t.Fatalf("EnvExamplePath = %q", repository.EnvExamplePath())
	}
}
