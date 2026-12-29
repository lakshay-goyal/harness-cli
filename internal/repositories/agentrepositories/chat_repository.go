package agentrepositories

import (
	"encoding/json"
	"errors"
	"path"
	"strings"

	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Where the chats live, relative to the forge folder (.forge).
const (
	// chatsFolderName holds one JSON file and one empty lock file per chat.
	chatsFolderName = "chats"
	// chatsGitignoreLine keeps the chats out of git: they hold what the person typed.
	chatsGitignoreLine = "chats/"
	chatFileExtension  = ".json"
	// chatLockExtension ends the lock file of a chat. The chat file itself is replaced at every save, so it cannot be locked.
	chatLockExtension = ".lock"
)

// These errors say why the content of a chat file cannot be used.
var (
	errUnsupportedChatVersion = errors.New("the chat has a schema_version this Forge does not know")
	errWrongChatID            = errors.New("the id in the chat file is not the id in its name")
)

type chatRepository struct {
	fileStore types.SecretFileStore
}

// NewChatRepository builds a ChatRepository on the forge folder's store.
func NewChatRepository(fileStore types.SecretFileStore) types.ChatRepository {
	return &chatRepository{fileStore: fileStore}
}

// SaveChat writes the .gitignore line first, so a chat is never on disk without it.
func (repository *chatRepository) SaveChat(chat agentmodels.Chat) error {
	if err := repository.ignoreChatsInGit(); err != nil {
		return err
	}
	data, err := json.Marshal(chat)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteSecretFile(chatPath(chat.ID, chatFileExtension), append(data, '\n'))
}

// FindChat reads and decodes one chat.
func (repository *chatRepository) FindChat(chatID string) (agentmodels.Chat, error) {
	data, err := repository.fileStore.ReadFile(chatPath(chatID, chatFileExtension))
	if err != nil {
		return agentmodels.Chat{}, err
	}
	var chat agentmodels.Chat
	if err := json.Unmarshal(data, &chat); err != nil {
		return agentmodels.Chat{}, err
	}
	if chat.SchemaVersion != agentmodels.ChatSchemaVersion {
		return agentmodels.Chat{}, errUnsupportedChatVersion
	}
	if chat.ID != chatID {
		return agentmodels.Chat{}, errWrongChatID
	}
	return chat, nil
}

// ListChatIDs lists the names of the chat files without reading them.
func (repository *chatRepository) ListChatIDs() ([]string, error) {
	files, err := repository.fileStore.ListFiles(chatsFolderName)
	if err != nil {
		return nil, err
	}
	chatIDs := []string{}
	for _, file := range files {
		if chatID, isChat := strings.CutSuffix(path.Base(file), chatFileExtension); isChat {
			chatIDs = append(chatIDs, chatID)
		}
	}
	return chatIDs, nil
}

// DeleteChat removes the chat file and then its lock file.
func (repository *chatRepository) DeleteChat(chatID string) error {
	if err := repository.fileStore.DeleteFile(chatPath(chatID, chatFileExtension)); err != nil {
		return err
	}
	return repository.fileStore.DeleteFile(chatPath(chatID, chatLockExtension))
}

// LockChat creates the lock file when it is missing and locks it. A store without locks gives a lock that does nothing.
func (repository *chatRepository) LockChat(chatID string) (func() error, error) {
	fileLocker, hasFileLocks := repository.fileStore.(types.FileLockingStore)
	if !hasFileLocks {
		return func() error { return nil }, nil
	}
	lockPath := chatPath(chatID, chatLockExtension)
	hasLockFile, err := repository.fileStore.FileExists(lockPath)
	if err != nil {
		return nil, err
	}
	if !hasLockFile {
		// TryLockFile gives no lock when the folder is missing, and writing a file creates the folder.
		if err := errors.Join(repository.ignoreChatsInGit(), repository.fileStore.WriteFile(lockPath, nil)); err != nil {
			return nil, err
		}
	}
	return fileLocker.TryLockFile(lockPath)
}

// ignoreChatsInGit adds "chats/" to the .gitignore of the forge folder.
func (repository *chatRepository) ignoreChatsInGit() error {
	return sharedrepositories.AddForgeGitignoreLine(repository.fileStore, chatsGitignoreLine)
}

// chatPath is chats/<id> with the extension.
func chatPath(chatID string, extension string) string {
	return path.Join(chatsFolderName, chatID+extension)
}
