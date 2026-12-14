package agent

import (
	"fmt"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/types"
)

// OffloadOldToolResults moves every big tool result except the newest recentToolResultsKept into a
// .forge/context/ file and leaves a pointer with a short preview, so nothing is lost. A result that looks like it
// holds a secret is never written to disk; it stays for clearOldToolResults. Without a ContextRepository or a
// SecretScanner nothing is moved. It returns how many results it moved.
func (service *AgentServiceImpl) OffloadOldToolResults(session *types.Session) int {
	if service.dependencies.ContextRepository == nil || service.dependencies.SecretScanner == nil {
		return 0
	}
	toolNames := toolNamesByCallID(session.Messages)
	toolResultsSeen := 0
	moved := 0
	for index := len(session.Messages) - 1; index >= 0; index-- {
		message := &session.Messages[index]
		if message.Role != openrouteradapters.ChatRoleTool {
			continue
		}
		toolResultsSeen++
		toolName := toolNames[message.ToolCallID]
		if toolResultsSeen <= RecentToolResultsKept || !isClearableToolResult(toolName, message.Content) {
			continue
		}
		if service.offloadToolResult(session.ID, toolName, message) {
			moved++
		}
	}
	if moved > 0 {
		service.trimOffloadedResults(session.ID)
	}
	return moved
}

// offloadToolResult saves one result and replaces it with the pointer. It reports false, and leaves the result
// as it was, when the result looks like it holds a secret, the pointer would not be shorter, or the file cannot
// be written.
func (service *AgentServiceImpl) offloadToolResult(sessionID string, toolName string, message *types.ChatMessage) bool {
	if len(service.dependencies.SecretScanner.FindLiteralSecrets(message.Content)) > 0 {
		return false
	}
	fileName := OffloadFileName(service.dependencies.CurrentTime().UTC().Format(offloadTimeFormat), sessionID, message.ToolCallID)
	pointer := fmt.Sprintf(offloadedToolResultFormat, toolName, len(message.Content),
		offloadedResultsDisplayFolder+service.dependencies.ContextRepository.ToolResultPath(fileName), resultPreview(message.Content))
	if len(pointer) >= len(message.Content) {
		return false
	}
	if _, err := service.dependencies.ContextRepository.SaveToolResult(fileName, message.Content); err != nil {
		service.dependencies.Logger.Warn("could not move a tool result to a file; clearing it instead", "tool", toolName, "error", err)
		return false
	}
	message.Content = pointer
	return true
}

// OffloadFileName is "<save time>-<session id>-<call id>", with only letters, digits, dots, dashes and
// underscores. The save time comes first, so the names sort oldest first across every session.
func OffloadFileName(saveTime string, sessionID string, callID string) string {
	if sessionID == "" {
		sessionID = unknownSessionFilePart
	}
	return safeFileNamePart(saveTime) + "-" + safeFileNamePart(sessionID) + "-" + safeFileNamePart(callID)
}

// safeFileNamePart keeps only letters, digits, dots, dashes and underscores.
func safeFileNamePart(text string) string {
	var name strings.Builder
	for _, character := range text {
		isSafe := character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' ||
			strings.ContainsRune("._-", character)
		if isSafe {
			name.WriteRune(character)
		}
	}
	return name.String()
}

// resultPreview is the first offloadPreviewLines lines of a result, each cut to offloadPreviewLineLength.
func resultPreview(content string) string {
	lines := strings.SplitN(content, "\n", OffloadPreviewLines+1)
	if len(lines) > OffloadPreviewLines {
		lines = append(lines[:OffloadPreviewLines], "…")
	}
	for index, line := range lines {
		lines[index] = cutText(line, OffloadPreviewLineLength, "…")
	}
	return strings.Join(lines, "\n")
}

// trimOffloadedResults deletes the oldest moved results beyond maxOffloadedResults. Files of the current session
// are never deleted, because its pointers still name them. A failure is only logged: old files take disk space
// but never break a session.
func (service *AgentServiceImpl) trimOffloadedResults(sessionID string) {
	saved, err := service.dependencies.ContextRepository.ListToolResults()
	if err != nil {
		service.dependencies.Logger.Warn("could not list moved tool results", "error", err)
		return
	}
	currentSessionPart := "-" + safeFileNamePart(sessionID) + "-"
	toDelete := len(saved) - MaxOffloadedResults
	for index := 0; index < len(saved) && toDelete > 0; index++ {
		if sessionID != "" && strings.Contains(saved[index], currentSessionPart) {
			continue
		}
		toDelete--
		if err := service.dependencies.ContextRepository.DeleteToolResult(saved[index]); err != nil {
			service.dependencies.Logger.Warn("could not delete an old moved tool result", "path", saved[index], "error", err)
		}
	}
}
