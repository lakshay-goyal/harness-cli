package agent

import (
	"errors"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/types"
)

// These errors say why a chat file that can be read is still no conversation of Forge.
var (
	errChatWithoutMessages = errors.New("the chat has no messages")
	errChatWithOtherRole   = errors.New("the chat has a message that is not from the person, the agent or a tool")
)

// guardChatCanGoOn refuses a chat without messages, and one with a system message: Forge never saves one, and it would
// give the agent new rules.
func guardChatCanGoOn(chat agentmodels.Chat) error {
	if len(chat.Messages) == 0 {
		return errChatWithoutMessages
	}
	for _, message := range chat.Messages {
		switch message.Role {
		case openrouteradapters.ChatRoleUser, openrouteradapters.ChatRoleAssistant, openrouteradapters.ChatRoleTool:
		default:
			return errChatWithOtherRole
		}
	}
	return nil
}

// isMemoryChangeNote reports whether the message is Forge's note about a memory change. Such a note says that it is newer
// than the memory in the system prompt, and that is not true any more after a new system prompt.
func isMemoryChangeNote(message types.ChatMessage) bool {
	return message.Role == openrouteradapters.ChatRoleUser && strings.HasPrefix(message.Content, memoryChangeNoteStart)
}
