package definitions

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Read-only tool words of agent.task: an agent never gets a send or write tool. The Python runtime blocks.py
// keeps the same word lists and rule.
var readOnlyToolWords = map[string]bool{
	"call": true, "check": true, "count": true, "describe": true, "download": true, "fetch": true,
	"find": true, "get": true, "inspect": true, "list": true, "load": true, "lookup": true,
	"query": true, "read": true, "retrieve": true, "scan": true, "search": true, "show": true, "view": true,
}

var writeToolWords = map[string]bool{
	"add": true, "append": true, "apply": true, "approve": true, "archive": true, "cancel": true,
	"change": true, "clear": true, "comment": true, "copy": true, "create": true, "delete": true,
	"disable": true, "drop": true, "edit": true, "enable": true, "execute": true, "forward": true,
	"insert": true, "invite": true, "mark": true, "modify": true, "move": true, "mutate": true,
	"patch": true, "post": true, "publish": true, "put": true, "reject": true, "remove": true,
	"rename": true, "replace": true, "reply": true, "reset": true, "run": true, "save": true,
	"schedule": true, "send": true, "set": true, "share": true, "store": true, "submit": true,
	"transfer": true, "trash": true, "trigger": true, "truncate": true, "update": true, "upload": true,
	"write": true,
}

var (
	toolWordPattern = regexp.MustCompile(`[A-Za-z0-9]+`)
)

// ReadOnlyOperationProblem returns "" when an agent.task tool operation may only read data, else the refusal.
func ReadOnlyOperationProblem(operation string) string {
	words := toolWords(operation)
	for _, word := range words {
		if writeToolWords[word] {
			return fmt.Sprintf("operation %q changes data; agent.task tools may only read", operation)
		}
	}
	hasReadWord := false
	for _, word := range words {
		if readOnlyToolWords[word] {
			hasReadWord = true
			break
		}
	}
	if !hasReadWord {
		return fmt.Sprintf("operation %q is not a read operation; agent.task tools may only read", operation)
	}
	return ""
}

// AgentTaskToolProblem returns "" when one listed agent.task tool is read-only, else the refusal.
func AgentTaskToolProblem(toolName string) string {
	if connector, operation, hasDot := strings.Cut(toolName, "."); hasDot {
		_ = connector
		if problem := ReadOnlyOperationProblem(operation); problem != "" {
			return fmt.Sprintf("agent.task tool %q is refused: %s", toolName, problem)
		}
		return ""
	}
	for _, word := range toolWords(toolName) {
		if writeToolWords[word] {
			return fmt.Sprintf("agent.task tool %q is not read-only; agent.task tools may only read", toolName)
		}
	}
	return ""
}

// agentTaskToolProblems checks every listed agent.task tool, in list order.
func agentTaskToolProblems(settings map[string]any) []BlockSettingProblem {
	tools, found := settings["tools"]
	if !found {
		return nil
	}
	problems := []BlockSettingProblem{}
	addProblem := func(index int, toolName string) {
		if reason := AgentTaskToolProblem(toolName); reason != "" {
			problems = append(problems, BlockSettingProblem{Setting: fmt.Sprintf("tools[%d]", index), Reason: reason})
		}
	}
	switch typed := tools.(type) {
	case []any:
		for index, item := range typed {
			if toolName, isText := item.(string); isText {
				addProblem(index, toolName)
			}
		}
	case []string:
		for index, toolName := range typed {
			addProblem(index, toolName)
		}
	}
	return problems
}

// toolWords splits a tool or operation name into lower-case words, on separators and camel case.
func toolWords(text string) []string {
	words := []string{}
	for _, part := range toolWordPattern.FindAllString(text, -1) {
		words = append(words, toolPartWords(part)...)
	}
	return words
}

func toolPartWords(part string) []string {
	runes := []rune(part)
	words := []string{}
	current := []rune{}
	for index, character := range runes {
		if len(current) > 0 && toolWordBreaks(current[len(current)-1], character, runes, index) {
			words = append(words, strings.ToLower(string(current)))
			current = current[:0]
		}
		current = append(current, character)
	}
	if len(current) > 0 {
		words = append(words, strings.ToLower(string(current)))
	}
	return words
}

func toolWordBreaks(last rune, character rune, runes []rune, index int) bool {
	if unicode.IsDigit(last) != unicode.IsDigit(character) {
		return true
	}
	if !unicode.IsUpper(character) {
		return false
	}
	nextIsLower := index+1 < len(runes) && unicode.IsLower(runes[index+1])
	return unicode.IsLower(last) || (unicode.IsUpper(last) && nextIsLower)
}
