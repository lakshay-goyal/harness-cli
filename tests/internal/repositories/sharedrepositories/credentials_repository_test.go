package sharedrepositories_test

import (
	"errors"
	"io/fs"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

func TestCredentialsRepositorySavesAndFindsTheSameKey(t *testing.T) {
	repository := sharedrepositories.NewCredentialsRepository(storage.NewMemoryFileStore())

	if err := repository.SaveCredentials(testutil.LoggedInCredentials()); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	found, err := repository.FindCredentials()

	if err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if found != testutil.LoggedInCredentials() {
		t.Errorf("expected %+v, got %+v", testutil.LoggedInCredentials(), found)
	}
}

func TestCredentialsRepositoryFindWithoutAFileReturnsNotExist(t *testing.T) {
	repository := sharedrepositories.NewCredentialsRepository(storage.NewMemoryFileStore())

	_, err := repository.FindCredentials()

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist, got %v", err)
	}
}

func TestCredentialsRepositoryFindRejectsBadFiles(t *testing.T) {
	testCases := []struct {
		name    string
		content string
	}{
		{name: "not JSON", content: "sk-or-v1-plain-text"},
		{name: "unknown version", content: `{"schema_version": 2, "openrouter_api_key": "sk-or-v1-x"}`},
		{name: "missing version", content: `{"openrouter_api_key": "sk-or-v1-x"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(sharedrepositories.CredentialsFileName, []byte(testCase.content)); err != nil {
				t.Fatalf("arrange: %v", err)
			}
			repository := sharedrepositories.NewCredentialsRepository(fileStore)

			_, err := repository.FindCredentials()

			if err == nil || errors.Is(err, fs.ErrNotExist) {
				t.Errorf("expected a decode error, got %v", err)
			}
		})
	}
}

func TestCredentialsRepositoryKeepsTheFileOutOfGit(t *testing.T) {
	testCases := []struct {
		name              string
		existingGitignore string
		expectedGitignore string
	}{
		{name: "no gitignore yet", existingGitignore: "", expectedGitignore: "credentials.json\n"},
		{name: "other lines are kept", existingGitignore: "sandbox/\n", expectedGitignore: "sandbox/\ncredentials.json\n"},
		{name: "a missing last line ending is added", existingGitignore: "sandbox/", expectedGitignore: "sandbox/\ncredentials.json\n"},
		{name: "already ignored is left alone", existingGitignore: "  credentials.json  \nlogs/\n", expectedGitignore: "  credentials.json  \nlogs/\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if testCase.existingGitignore != "" {
				if err := fileStore.WriteFile(".gitignore", []byte(testCase.existingGitignore)); err != nil {
					t.Fatalf("arrange: %v", err)
				}
			}
			repository := sharedrepositories.NewCredentialsRepository(fileStore)

			err := repository.SaveCredentials(testutil.LoggedInCredentials())

			if err != nil {
				t.Fatalf("save failed: %v", err)
			}
			gitignore, err := fileStore.ReadFile(".gitignore")
			if err != nil || string(gitignore) != testCase.expectedGitignore {
				t.Errorf("expected .gitignore %q, got %q (%v)", testCase.expectedGitignore, gitignore, err)
			}
		})
	}
}

func TestCredentialsRepositoryWritesTheGitignoreBeforeTheKey(t *testing.T) {
	fileStore := testutil.NewSecretWriteFailingStore()
	repository := sharedrepositories.NewCredentialsRepository(fileStore)

	err := repository.SaveCredentials(testutil.LoggedInCredentials())

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected the secret write error, got %v", err)
	}
	if exists, _ := fileStore.FileExists(".gitignore"); !exists {
		t.Error("expected .gitignore to be written before the key")
	}
	if exists, _ := fileStore.FileExists(sharedrepositories.CredentialsFileName); exists {
		t.Error("expected no credentials file after a failed secret write")
	}
}

func TestCredentialsRepositorySaveOnAFailingStoreReturnsTheError(t *testing.T) {
	repository := sharedrepositories.NewCredentialsRepository(testutil.FailingSecretFileStore{})

	err := repository.SaveCredentials(testutil.LoggedInCredentials())

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected ErrDiskFull, got %v", err)
	}
}
