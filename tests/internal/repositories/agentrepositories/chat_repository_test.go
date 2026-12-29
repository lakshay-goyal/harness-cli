package agentrepositories_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/models/agentmodels"
	agentrepositories "harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testChat is a small chat with the id.
func testChat(chatID string) agentmodels.Chat {
	return agentmodels.Chat{SchemaVersion: agentmodels.ChatSchemaVersion, ID: chatID, Title: "a digest",
		Messages: []agentmodels.ChatMessage{{Role: "user", Content: "a digest"}}}
}

func TestSaveChatWritesAPrivateFileThatGitIgnores(t *testing.T) {
	forgeDirectory := t.TempDir()
	repository := agentrepositories.NewChatRepository(storage.NewLocalFileStore(forgeDirectory))

	err := repository.SaveChat(testChat("chat-1"))

	information, statError := os.Stat(filepath.Join(forgeDirectory, "chats", "chat-1.json"))
	if err != nil || statError != nil || information.Mode().Perm() != 0o600 {
		t.Fatalf("SaveChat() = %v, file = %v (%v); want a file with mode 0600", err, information, statError)
	}
	gitignore, _ := os.ReadFile(filepath.Join(forgeDirectory, ".gitignore"))
	if !strings.Contains(string(gitignore), "chats/") {
		t.Errorf(".gitignore = %q, want chats/ in it", gitignore)
	}
	loaded, err := repository.FindChat("chat-1")
	if err != nil || loaded.Title != "a digest" || len(loaded.Messages) != 1 {
		t.Errorf("FindChat() = %+v, %v", loaded, err)
	}
}

func TestFindChatRefusesWhatItCannotGoOnWith(t *testing.T) {
	testCases := []struct {
		name    string
		content string
	}{
		{name: "damaged", content: `{"schema_version":1,"id":"chat-1"`},
		{name: "newer version", content: `{"schema_version":2,"id":"chat-1"}`},
		{name: "id of another chat", content: `{"schema_version":1,"id":"chat-2"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile("chats/chat-1.json", []byte(testCase.content)); err != nil {
				t.Fatal(err)
			}

			_, err := agentrepositories.NewChatRepository(fileStore).FindChat("chat-1")

			if err == nil || errors.Is(err, fs.ErrNotExist) {
				t.Errorf("FindChat() error = %v, want an error that is not \"missing\"", err)
			}
		})
	}
	if _, err := agentrepositories.NewChatRepository(storage.NewMemoryFileStore()).FindChat("chat-1"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("FindChat() of a missing chat = %v, want fs.ErrNotExist", err)
	}
}

// Two repositories on one folder are two Forge windows. The first lock of a project must work too: then the chats folder
// does not exist yet.
func TestLockChatKeepsASecondWindowOut(t *testing.T) {
	forgeDirectory := t.TempDir()
	firstWindow := agentrepositories.NewChatRepository(storage.NewLocalFileStore(forgeDirectory))
	secondWindow := agentrepositories.NewChatRepository(storage.NewLocalFileStore(forgeDirectory))

	release, err := firstWindow.LockChat("chat-1")
	if err != nil {
		t.Fatalf("LockChat() = %v", err)
	}
	if _, err := secondWindow.LockChat("chat-1"); !errors.Is(err, storage.ErrLockHeld) {
		t.Errorf("second LockChat() = %v, want ErrLockHeld", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	releaseSecond, err := secondWindow.LockChat("chat-1")
	if err != nil {
		t.Fatalf("LockChat() after the release = %v", err)
	}
	if err := releaseSecond(); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteChatRemovesTheChatAndItsLockFile(t *testing.T) {
	forgeDirectory := t.TempDir()
	repository := agentrepositories.NewChatRepository(storage.NewLocalFileStore(forgeDirectory))
	release, lockError := repository.LockChat("chat-1")
	if err := errors.Join(lockError, repository.SaveChat(testChat("chat-1")), repository.SaveChat(testChat("chat-2"))); err != nil {
		t.Fatal(err)
	}

	err := errors.Join(repository.DeleteChat("chat-1"), release())

	entries, _ := os.ReadDir(filepath.Join(forgeDirectory, "chats"))
	chatIDs, listError := repository.ListChatIDs()
	if err != nil || listError != nil || len(entries) != 1 || strings.Join(chatIDs, ",") != "chat-2" {
		t.Errorf("DeleteChat() = %v, files = %v, chats = %v (%v)", err, entries, chatIDs, listError)
	}
}

func TestSaveChatReportsAFailedWrite(t *testing.T) {
	err := agentrepositories.NewChatRepository(testutil.FailingSecretFileStore{}).SaveChat(testChat("chat-1"))

	if err == nil {
		t.Error("SaveChat() = nil, want the write failure")
	}
}
