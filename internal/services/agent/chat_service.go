package agent

import (
	"errors"
	"slices"
	"time"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/mappers/agentmappers"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

const (
	// MaxSavedChats is how many chats a project keeps; older ones are deleted when a new one begins.
	MaxSavedChats = 20
	// MaxListedChats is how many chats /resume shows.
	MaxListedChats = 10
	// maxChatTitleLength bounds the saved title and newest prompt, which are only shown to the person.
	maxChatTitleLength = 240
	// ForgeStoppedToolResult is the result of a tool call that Forge did not survive. The chat API needs one for every call.
	ForgeStoppedToolResult = "unknown: Forge stopped before this tool ended, so its result is lost. Call project_status to see the " +
		"state of the project before you run it again"
)

// chatService keeps at most one chat open: the one this process works on.
type chatService struct {
	dependencies types.ChatDependencies
	openChatID   string
	// giveBackLock gives the lock of the open chat back. The lock is lost when nothing refers to this function any more.
	giveBackLock func() error
	// openChatIsSaved is true when the open chat has a file, so the person can go on with it later.
	openChatIsSaved bool
	// lastSaveFailed is true while saving fails, so a failure is in the log once and not after every step.
	lastSaveFailed bool
}

// NewChatService builds the service that saves chats and goes on with them.
func NewChatService(dependencies types.ChatDependencies) types.ChatService {
	if dependencies.CurrentTime == nil {
		dependencies.CurrentTime = time.Now
	}
	return &chatService{dependencies: dependencies}
}

// SaveChat saves the conversation as it is now. A failure is logged once and never stops the turn. A chat begins with its
// first prompt, so before that nothing is saved.
func (service *chatService) SaveChat(session *types.Session) {
	if session.Title == "" {
		return
	}
	err := service.saveWithoutSecrets(session)
	if err != nil && !service.lastSaveFailed {
		service.dependencies.Logger.Warn("the chat could not be saved, so it cannot be continued later", "error", err)
	}
	service.lastSaveFailed = err != nil
}

// saveWithoutSecrets is SaveChat with its error.
func (service *chatService) saveWithoutSecrets(session *types.Session) error {
	// 1. The first save of a chat opens it, so no other window can go on with it.
	isNewChat := service.openChatID != session.ID
	if isNewChat {
		giveBackLock, err := service.lockChat(session.ID)
		if err != nil {
			return err
		}
		service.keepOpen(session.ID, giveBackLock)
	}
	// 2. Hide the secrets in a copy. The running conversation stays as it is.
	hider, err := service.newSecretHider()
	if err != nil {
		return err
	}
	chat := hider.withoutSecrets(agentmappers.ToChat(session, service.dependencies.CurrentTime().UTC()))
	// 3. Save the copy.
	if err := service.dependencies.ChatRepository.SaveChat(chat); err != nil {
		return err
	}
	service.openChatIsSaved = true
	// 4. A new chat can be one too many.
	if isNewChat {
		service.deleteOldChats()
	}
	return nil
}

// ListChats returns the newest chats without the open one, which the person already sees.
func (service *chatService) ListChats() ([]types.ChatSummary, error) {
	chats, err := service.findReadableChats()
	if err != nil {
		return nil, err
	}
	summaries := []types.ChatSummary{}
	for _, chat := range chats {
		if chat.ID != service.openChatID && len(summaries) < MaxListedChats {
			summaries = append(summaries, agentmappers.ToChatSummary(chat))
		}
	}
	return summaries, nil
}

// ContinueChat opens a saved chat, so the person goes on where it stopped. When that fails, the chat that was open
// before stays open.
func (service *chatService) ContinueChat(chatID string, freshSession *types.Session, keepFreshModel bool) (*types.Session, error) {
	// 1. A blank id means the newest chat.
	if chatID == "" {
		newestChats, err := service.ListChats()
		if err != nil {
			return nil, err
		}
		if len(newestChats) == 0 {
			return nil, agenterrors.NewErrNoSavedChat()
		}
		chatID = newestChats[0].ID
	}
	// 2. Lock the chat first and read it then, so the text is the newest one.
	chat, err := service.openSavedChat(chatID)
	if err != nil {
		return nil, err
	}
	// 3. Go on with the saved conversation behind the new system prompt.
	session := agentmappers.ToSession(chat)
	if keepFreshModel {
		session.Model = freshSession.Model
	}
	session.Messages = append([]types.ChatMessage{freshSession.Messages[0]}, messagesToGoOnWith(session.Messages)...)
	return session, nil
}

// CloseChat gives the lock of the open chat back and reports whether that chat is saved.
func (service *chatService) CloseChat() bool {
	if service.openChatID == "" {
		return false
	}
	service.releaseChatLock(service.openChatID, service.giveBackLock)
	wasSaved := service.openChatIsSaved
	service.openChatID, service.giveBackLock, service.openChatIsSaved = "", nil, false
	return wasSaved
}

// SavedChatIDs lists every chat file. A failure is only logged: the caller then knows of no chat.
func (service *chatService) SavedChatIDs() []string {
	chatIDs, err := service.dependencies.ChatRepository.ListChatIDs()
	if err != nil {
		service.dependencies.Logger.Warn("could not list the saved chats", "error", err)
	}
	return chatIDs
}

// openSavedChat locks a chat, loads it and makes it the open one.
func (service *chatService) openSavedChat(chatID string) (agentmodels.Chat, error) {
	giveBackLock, err := service.lockChat(chatID)
	if err != nil {
		service.dependencies.Logger.Warn("could not lock a saved chat", "chat", chatID, "error", err)
		return agentmodels.Chat{}, err
	}
	chat, err := service.findUsableChat(chatID)
	if err != nil {
		service.releaseChatLock(chatID, giveBackLock)
		service.dependencies.Logger.Error("could not open a saved chat", "chat", chatID, "error", err)
		return agentmodels.Chat{}, agenterrors.NewErrLoadingChat(err)
	}
	service.keepOpen(chatID, giveBackLock)
	service.openChatIsSaved = true
	return chat, nil
}

// lockChat takes the lock of a chat. The error is ErrChatInUse when another Forge process has it.
func (service *chatService) lockChat(chatID string) (func() error, error) {
	giveBackLock, err := service.dependencies.ChatRepository.LockChat(chatID)
	if errors.Is(err, storage.ErrLockHeld) {
		return nil, agenterrors.NewErrChatInUse()
	}
	if err != nil {
		return nil, agenterrors.NewErrLoadingChat(err)
	}
	return giveBackLock, nil
}

// keepOpen makes a locked chat the open one and closes the one before it.
func (service *chatService) keepOpen(chatID string, giveBackLock func() error) {
	service.CloseChat()
	service.openChatID, service.giveBackLock = chatID, giveBackLock
}

// releaseChatLock gives a lock back. A failure is only logged: the system frees the lock when this process ends.
func (service *chatService) releaseChatLock(chatID string, giveBackLock func() error) {
	if err := giveBackLock(); err != nil {
		service.dependencies.Logger.Warn("could not give the lock of a chat back", "chat", chatID, "error", err)
	}
}

// findUsableChat loads one chat and checks that a conversation can go on with it.
func (service *chatService) findUsableChat(chatID string) (agentmodels.Chat, error) {
	chat, err := service.dependencies.ChatRepository.FindChat(chatID)
	if err != nil {
		return agentmodels.Chat{}, err
	}
	return chat, guardChatCanGoOn(chat)
}

// findReadableChats returns every chat that can be gone on with, the newest first. A file that is damaged or from a newer
// Forge is left out with a line in the log, and stays on disk.
func (service *chatService) findReadableChats() ([]agentmodels.Chat, error) {
	chatIDs, err := service.dependencies.ChatRepository.ListChatIDs()
	if err != nil {
		service.dependencies.Logger.Error("could not list the saved chats", "error", err)
		return nil, agenterrors.NewErrLoadingChat(err)
	}
	chats := []agentmodels.Chat{}
	for _, chatID := range chatIDs {
		chat, err := service.findUsableChat(chatID)
		if err != nil {
			service.dependencies.Logger.Warn("skipped a saved chat that cannot be read", "chat", chatID, "error", err)
			continue
		}
		chats = append(chats, chat)
	}
	slices.SortStableFunc(chats, func(first agentmodels.Chat, second agentmodels.Chat) int {
		return second.ChangedAt.Compare(first.ChangedAt)
	})
	return chats, nil
}

// deleteOldChats keeps the newest MaxSavedChats chats. The open chat and a chat of another window stay. A failure is only
// logged, because an old chat takes disk space but breaks nothing.
func (service *chatService) deleteOldChats() {
	chats, err := service.findReadableChats()
	if err != nil || len(chats) <= MaxSavedChats {
		return
	}
	for _, chat := range chats[MaxSavedChats:] {
		if chat.ID == service.openChatID {
			continue
		}
		giveBackLock, err := service.lockChat(chat.ID)
		if err != nil {
			service.dependencies.Logger.Info("kept an old chat that could not be locked", "chat", chat.ID, "error", err)
			continue
		}
		if err := service.dependencies.ChatRepository.DeleteChat(chat.ID); err != nil {
			service.dependencies.Logger.Warn("could not delete an old chat", "chat", chat.ID, "error", err)
		}
		service.releaseChatLock(chat.ID, giveBackLock)
	}
}

// messagesToGoOnWith returns the saved messages as the model gets them again: every tool call has a result, and the notes
// about memory changes are gone, because the new system prompt has the memory of today.
func messagesToGoOnWith(savedMessages []types.ChatMessage) []types.ChatMessage {
	messages := []types.ChatMessage{}
	openCallIDs := []string{} // the calls of the last answer that have no result yet
	for _, message := range savedMessages {
		if message.Role == openrouteradapters.ChatRoleTool {
			openCallIDs = slices.DeleteFunc(openCallIDs, func(callID string) bool { return callID == message.ToolCallID })
			messages = append(messages, message)
			continue
		}
		messages = append(messages, resultsOfStoppedCalls(openCallIDs)...)
		openCallIDs = nil
		if isMemoryChangeNote(message) {
			continue
		}
		for _, toolCall := range message.ToolCalls {
			openCallIDs = append(openCallIDs, toolCall.ID)
		}
		messages = append(messages, message)
	}
	return append(messages, resultsOfStoppedCalls(openCallIDs)...)
}

// resultsOfStoppedCalls gives each call the result that says that Forge stopped.
func resultsOfStoppedCalls(callIDs []string) []types.ChatMessage {
	results := []types.ChatMessage{}
	for _, callID := range callIDs {
		results = append(results, types.ChatMessage{Role: openrouteradapters.ChatRoleTool, ToolCallID: callID, Content: ForgeStoppedToolResult})
	}
	return results
}

// LastAnswer returns the text the agent gave to the newest prompt, or "" when Forge stopped before it gave one.
func LastAnswer(session *types.Session) string {
	latestPrompt := latestUserMessageIndex(session.Messages)
	return LastAssistantText(&types.Session{Messages: session.Messages[latestPrompt:]})
}
