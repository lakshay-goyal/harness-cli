package agentrepositories_test

import (
	"strings"
	"testing"

	agentrepositories "harness_cli/internal/repositories/agentrepositories"

	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

func TestSaveToolResultWritesTheFileAndIgnoresTheFolderInGit(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := agentrepositories.NewContextRepository(fileStore)

	savedPath, err := repository.SaveToolResult("20261213T090000.000Z-call_1", "the whole result")

	if err != nil || savedPath != "context/20261213T090000.000Z-call_1.txt" {
		t.Fatalf("SaveToolResult() = %q, %v", savedPath, err)
	}
	content, _ := fileStore.ReadFile(savedPath)
	gitignore, _ := fileStore.ReadFile(".gitignore")
	if string(content) != "the whole result" || !strings.Contains(string(gitignore), "context/") {
		t.Fatalf("content = %q, .gitignore = %q", content, gitignore)
	}
}

func TestListAndDeleteToolResultsKeepNameOrderAndSkipOtherFiles(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := agentrepositories.NewContextRepository(fileStore)
	for _, name := range []string{"b-call", "a-call"} {
		if _, err := repository.SaveToolResult(name, "x"); err != nil {
			t.Fatal(err)
		}
	}
	if err := fileStore.WriteFile("context/notes.md", []byte("not a result")); err != nil {
		t.Fatal(err)
	}

	listed, listErr := repository.ListToolResults()
	deleteErr := repository.DeleteToolResult("context/a-call.txt")
	afterDelete, _ := repository.ListToolResults()

	if listErr != nil || deleteErr != nil || strings.Join(listed, ",") != "context/a-call.txt,context/b-call.txt" {
		t.Fatalf("listed = %v, errors = %v, %v", listed, listErr, deleteErr)
	}
	if strings.Join(afterDelete, ",") != "context/b-call.txt" {
		t.Fatalf("after delete = %v", afterDelete)
	}
}

func TestSaveToolResultReportsAFailedWrite(t *testing.T) {
	repository := agentrepositories.NewContextRepository(testutil.FailingFileStore{})

	_, err := repository.SaveToolResult("name", "content")

	if err == nil {
		t.Fatal("SaveToolResult() = nil error, want the write failure")
	}
}
