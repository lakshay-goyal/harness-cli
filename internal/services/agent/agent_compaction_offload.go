package agent

import (
	"fmt"
	"regexp"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/types"
)

const (
	// savedResultsHeading starts the list of moved tool results that Forge, not the model, adds to a summary.
	savedResultsHeading = "\n\n## Saved tool results\n"
	// savedResultsHint tells the agent what the list is for.
	savedResultsHint = "Earlier tool results, saved in files. Read one with read_project_file (offset and limit) or search it with grep_project and its path; a search without that path leaves these files out.\n"
	// savedResultLineStart starts one line of the list.
	savedResultLineStart = "- "
	// searchNeedsPathNote follows the path in a pointer, because grep_project leaves .forge/context out by itself.
	searchNeedsPathNote = ". grep_project searches this file only when you pass this path"
	// maxListedSavedResults is how many moved results the list names; the newest ones are kept.
	maxListedSavedResults = 20
)

// savedResultPath finds the path in the pointer that offloadedToolResultFormat left in place of a result.
var savedResultPath = regexp.MustCompile(`saved in (\.forge/context/[A-Za-z0-9._-]+\.txt)\.`)

// savedResultLine matches one line of the list: the tool name and the path of a moved result.
var savedResultLine = regexp.MustCompile(`^- .*: \.forge/context/[A-Za-z0-9._-]+\.txt$`)

// OffloadOldToolResults moves every big tool result except the newest RecentToolResultsKept into a
// .forge/context/ file. It returns how many results it moved.
func (service *AgentServiceImpl) OffloadOldToolResults(session *types.Session) int {
	return service.offloadToolResults(session.ID, session.Messages, RecentToolResultsKept)
}

// offloadToolResults moves every big tool result in messages, except the newest newestKept, into a .forge/context/
// file and leaves a pointer with a short preview, so nothing is lost. A result that looks like it holds a secret is
// never written to disk and stays as it is. Without a ContextRepository or a SecretScanner nothing is moved. It
// returns how many results it moved.
func (service *AgentServiceImpl) offloadToolResults(sessionID string, messages []types.ChatMessage, newestKept int) int {
	if service.dependencies.ContextRepository == nil || service.dependencies.SecretScanner == nil {
		return 0
	}
	toolNames := toolNamesByCallID(messages)
	toolResultsSeen := 0
	moved := 0
	for index := len(messages) - 1; index >= 0; index-- {
		message := &messages[index]
		if message.Role != openrouteradapters.ChatRoleTool {
			continue
		}
		toolResultsSeen++
		toolName := toolNames[message.ToolCallID]
		if toolResultsSeen <= newestKept || !isClearableToolResult(toolName, message.Content) {
			continue
		}
		if service.offloadToolResult(sessionID, toolName, message) {
			moved++
		}
	}
	if moved > 0 {
		service.trimOffloadedResults(sessionID)
	}
	return moved
}

// savedResultLines lists the moved tool results of messages, oldest first: the lines of an earlier summary's list,
// then one line with the tool name and the path for every pointer.
func savedResultLines(messages []types.ChatMessage) []string {
	toolNames := toolNamesByCallID(messages)
	lines := []string{}
	for _, message := range messages {
		if isSummaryMessage(message) {
			_, earlierLines := splitSavedResults(message.Content)
			lines = append(lines, earlierLines...)
			continue
		}
		path := savedResultPath.FindStringSubmatch(message.Content)
		isPointer := message.Role == openrouteradapters.ChatRoleTool && strings.HasPrefix(message.Content, OffloadedToolResultStart)
		if isPointer && path != nil {
			lines = append(lines, savedResultLineStart+toolNames[message.ToolCallID]+": "+path[1])
		}
	}
	return lines
}

// isSummaryMessage reports whether Forge wrote the message to replace summarized messages.
func isSummaryMessage(message types.ChatMessage) bool {
	return message.Role == openrouteradapters.ChatRoleUser && strings.HasPrefix(message.Content, SummaryMessageStart)
}

// renderSavedResults writes the newest maxListedSavedResults lines under a heading, or nothing without lines.
func renderSavedResults(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	if len(lines) > maxListedSavedResults {
		lines = lines[len(lines)-maxListedSavedResults:]
	}
	return savedResultsHeading + savedResultsHint + strings.Join(lines, "\n")
}

// splitSavedResults splits a summary message into the model's text and the lines of the list Forge added to it. The
// model can write the same heading, but only Forge writes the hint below it, so both must be there.
func splitSavedResults(summaryMessage string) (string, []string) {
	listStart := strings.LastIndex(summaryMessage, savedResultsHeading+savedResultsHint)
	if listStart < 0 {
		return summaryMessage, nil
	}
	lines := []string{}
	for _, line := range strings.Split(summaryMessage[listStart:], "\n") {
		if savedResultLine.MatchString(line) {
			lines = append(lines, line)
		}
	}
	return summaryMessage[:listStart], lines
}

// withoutSavedResultsList returns messages with the list cut from an earlier summary. Forge carries that list over
// itself, so the model must not copy it into the new summary.
func withoutSavedResultsList(messages []types.ChatMessage) []types.ChatMessage {
	copied := append([]types.ChatMessage{}, messages...)
	for index := range copied {
		if isSummaryMessage(copied[index]) {
			copied[index].Content, _ = splitSavedResults(copied[index].Content)
		}
	}
	return copied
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
		offloadedResultsDisplayFolder+service.dependencies.ContextRepository.ToolResultPath(fileName)+searchNeedsPathNote, resultPreview(message.Content))
	if len(pointer) >= len(message.Content) {
		return false
	}
	if _, err := service.dependencies.ContextRepository.SaveToolResult(fileName, message.Content); err != nil {
		service.dependencies.Logger.Warn("could not move a tool result to a file", "tool", toolName, "error", err)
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

// resultPreview is the first OffloadPreviewLines lines of a result, each cut to OffloadPreviewLineLength.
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

// trimOffloadedResults deletes the oldest moved results beyond MaxOffloadedResults. Files of the current session and of the
// saved chats are never deleted, because their pointers still name them. A failure is only logged: old files take disk space
// but never break a session.
func (service *AgentServiceImpl) trimOffloadedResults(sessionID string) {
	saved, err := service.dependencies.ContextRepository.ListToolResults()
	if err != nil {
		service.dependencies.Logger.Warn("could not list moved tool results", "error", err)
		return
	}
	sessionIDsInUse := []string{sessionID}
	if service.dependencies.Chats != nil {
		sessionIDsInUse = append(sessionIDsInUse, service.dependencies.Chats.SavedChatIDs()...)
	}
	toDelete := len(saved) - MaxOffloadedResults
	for index := 0; index < len(saved) && toDelete > 0; index++ {
		if belongsToSession(saved[index], sessionIDsInUse) {
			continue
		}
		toDelete--
		if err := service.dependencies.ContextRepository.DeleteToolResult(saved[index]); err != nil {
			service.dependencies.Logger.Warn("could not delete an old moved tool result", "path", saved[index], "error", err)
		}
	}
}

// belongsToSession reports whether one of the sessions moved this result; OffloadFileName puts the session id in the name.
func belongsToSession(savedResult string, sessionIDs []string) bool {
	for _, sessionID := range sessionIDs {
		if sessionID != "" && strings.Contains(savedResult, "-"+safeFileNamePart(sessionID)+"-") {
			return true
		}
	}
	return false
}
