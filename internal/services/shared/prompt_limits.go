package shared

import (
	"encoding/json"
	"log/slog"
	"strings"
)

// Prompt jobs and their token limits (S07 step 7). A token is estimated as four characters.
const (
	PromptJobIntake   = "intake"
	PromptJobBuilder  = "builder"
	PromptJobDesign   = "design"
	PromptJobResearch = "research"

	PromptTokenLimitIntake   = 4000
	PromptTokenLimitBuilder  = 6000
	PromptTokenLimitDesign   = 15000
	PromptTokenLimitResearch = 15000

	promptCharactersPerToken = 4
	// PromptAnswerLimitTokens is the answer size above which a model answer is split (S07 step 7).
	PromptAnswerLimitTokens = 1500
)

// PromptBlock is one whole block of a prompt. A required block is never dropped; an optional block may be
// dropped whole when the prompt is over its limit, so JSON is never cut in the middle.
type PromptBlock struct {
	Name       string
	Text       string
	Required   bool
	Importance int
}

// PromptFitResult is the fitted prompt, its estimated size and the names of the blocks dropped.
type PromptFitResult struct {
	Text      string
	Tokens    int
	Dropped   []string
	OverLimit bool
}

// EstimatePromptTokens estimates the token count from characters.
func EstimatePromptTokens(text string) int {
	if text == "" {
		return 0
	}
	return (len(text) + promptCharactersPerToken - 1) / promptCharactersPerToken
}

// PromptTokenLimitFor returns the token limit of one prompt job.
func PromptTokenLimitFor(job string) int {
	switch job {
	case PromptJobIntake:
		return PromptTokenLimitIntake
	case PromptJobBuilder:
		return PromptTokenLimitBuilder
	case PromptJobDesign:
		return PromptTokenLimitDesign
	case PromptJobResearch:
		return PromptTokenLimitResearch
	}
	return PromptTokenLimitDesign
}

// AnswerNeedsSplit reports whether an answer is over about 1500 tokens and should be split.
func AnswerNeedsSplit(text string) bool {
	return EstimatePromptTokens(text) > PromptAnswerLimitTokens
}

// AnswerLimitPromptLine is prepended when a structured answer is too large and the one smaller retry is made.
const AnswerLimitPromptLine = "LONG ANSWER: return only the shortest complete answer that passes the schema, under about 1500 tokens."

// SplitAnswer splits a too-long plain-text answer at line or word boundaries into parts. It never cuts a line
// that holds JSON (a structured answer is retried or rejected, never split), keeps every character, and returns
// the text as one part when it already fits.
func SplitAnswer(text string) []string {
	if !AnswerNeedsSplit(text) {
		return []string{text}
	}
	if isJSONAnswer(strings.TrimSpace(text)) {
		return []string{text}
	}
	parts := splitAnswerLines(text, PromptAnswerLimitTokens*promptCharactersPerToken)
	if len(parts) == 0 {
		return []string{text}
	}
	return parts
}

// isJSONAnswer reports whether a trimmed answer looks like JSON and must not be split.
func isJSONAnswer(trimmed string) bool {
	return strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") || json.Valid([]byte(trimmed))
}

// splitAnswerLines splits plain text into chunks no larger than limitChars, at line or word boundaries.
func splitAnswerLines(text string, limitChars int) []string {
	parts := []string{}
	var current strings.Builder
	flush := func() {
		if current.Len() == 0 {
			return
		}
		parts = append(parts, current.String())
		current.Reset()
	}
	for _, line := range strings.SplitAfter(text, "\n") {
		if len(line) > limitChars {
			flush()
			parts = append(parts, splitLongPlainLine(line, limitChars)...)
			continue
		}
		if current.Len() > 0 && current.Len()+len(line) > limitChars {
			flush()
		}
		current.WriteString(line)
	}
	flush()
	return parts
}

// splitLongPlainLine splits one plain-text line at whitespace; if it has no whitespace within the limit it keeps
// the line whole rather than cutting a token or a JSON value in the middle.
func splitLongPlainLine(line string, limitChars int) []string {
	parts := []string{}
	for len(line) > limitChars {
		cut := limitChars
		for cut > 0 && line[cut] != ' ' && line[cut] != '\t' && line[cut] != ',' && line[cut] != ';' {
			cut--
		}
		if cut <= 0 {
			break
		}
		parts = append(parts, line[:cut+1])
		line = line[cut+1:]
	}
	if line != "" {
		parts = append(parts, line)
	}
	return parts
}

// WrongShapeProblem is the short message sent back when an answer has the wrong shape: the wrong field and
// why, never the whole wrong answer.
func WrongShapeProblem(field string, reason string) string {
	return strings.TrimSpace(field) + " " + strings.TrimSpace(reason)
}

// FitPromptToLimit drops the least important optional blocks whole until the prompt fits its limit. Every drop
// is logged. Required blocks are kept unchanged, so a JSON block is never cut in the middle.
func FitPromptToLimit(limit int, blocks []PromptBlock, logger *slog.Logger) PromptFitResult {
	kept := append([]PromptBlock{}, blocks...)
	result := renderPromptBlocks(kept)
	for result.Tokens > limit {
		dropIndex := leastImportantOptionalBlockIndex(kept)
		if dropIndex < 0 {
			break
		}
		dropped := kept[dropIndex]
		kept = append(kept[:dropIndex], kept[dropIndex+1:]...)
		result = renderPromptBlocks(kept)
		result.Dropped = append(result.Dropped, dropped.Name)
		if logger != nil {
			logger.Warn("prompt over the limit; dropped block", "limit", limit, "tokens", result.Tokens, "block", dropped.Name)
		}
	}
	result.Text = renderPromptBlocksText(kept)
	result.Tokens = EstimatePromptTokens(result.Text)
	if result.Tokens > limit {
		result.OverLimit = true
		if logger != nil {
			logger.Error("prompt over the limit; nothing left to drop", "limit", limit, "tokens", result.Tokens)
		}
	}
	return result
}

// renderPromptBlocks joins blocks and counts their tokens.
func renderPromptBlocks(blocks []PromptBlock) PromptFitResult {
	text := renderPromptBlocksText(blocks)
	return PromptFitResult{Text: text, Tokens: EstimatePromptTokens(text)}
}

// renderPromptBlocksText writes each block's text as it is.
func renderPromptBlocksText(blocks []PromptBlock) string {
	var builder strings.Builder
	for _, block := range blocks {
		builder.WriteString(block.Text)
	}
	return builder.String()
}

// leastImportantOptionalBlockIndex picks the optional block with the lowest importance; on a tie the later block
// is dropped first, so stable text at the start stays.
func leastImportantOptionalBlockIndex(blocks []PromptBlock) int {
	chosen := -1
	for index, block := range blocks {
		if block.Required {
			continue
		}
		if chosen < 0 || block.Importance <= blocks[chosen].Importance {
			chosen = index
		}
	}
	return chosen
}

// DropNamedPromptBlocks removes whole named data blocks in dropOrder until the prompt fits its limit. It handles
// both <data name="x"> and <forge-data name="x"> blocks. A block is removed whole, never cut in the middle.
func DropNamedPromptBlocks(limit int, prompt string, dropOrder []string, logger *slog.Logger) PromptFitResult {
	result := PromptFitResult{Text: prompt, Tokens: EstimatePromptTokens(prompt)}
	for _, blockName := range dropOrder {
		if result.Tokens <= limit {
			break
		}
		shortened, removed := removeNamedPromptBlock(result.Text, blockName)
		if !removed {
			continue
		}
		result.Text = shortened
		result.Tokens = EstimatePromptTokens(shortened)
		result.Dropped = append(result.Dropped, blockName)
		if logger != nil {
			logger.Warn("prompt over the limit; dropped block", "limit", limit, "tokens", result.Tokens, "block", blockName)
		}
	}
	if result.Tokens > limit {
		result.OverLimit = true
		if logger != nil {
			logger.Error("prompt over the limit; nothing left to drop", "limit", limit, "tokens", result.Tokens)
		}
	}
	return result
}

// removeNamedPromptBlock removes one named data block, with its surrounding blank line, and reports whether found.
func removeNamedPromptBlock(prompt string, blockName string) (string, bool) {
	type tagPair struct{ opening, closing string }
	pairs := []tagPair{
		{`<data name="` + blockName + `">`, "</data>"},
		{`<forge-data name="` + blockName + `">`, "</forge-data>"},
		{`<forge_data name="` + blockName + `">`, "</forge_data>"},
		{`<rules name="` + blockName + `">`, "</rules>"},
	}
	if blockName == "task_card_requirements" {
		return removeTaskCardRequirements(prompt)
	}
	switch blockName {
	case "intake_data":
		pairs = append(pairs, tagPair{"<forge_data>{", "</forge_data>"})
	case "intent_data":
		pairs = append(pairs, tagPair{"<intent_data>{", "</intent_data>"})
	}
	for _, pair := range pairs {
		start := strings.Index(prompt, pair.opening)
		if start < 0 {
			continue
		}
		endRelative := strings.Index(prompt[start:], pair.closing)
		if endRelative < 0 {
			continue
		}
		end := start + endRelative + len(pair.closing)
		for end < len(prompt) && prompt[end] == '\n' {
			end++
		}
		start = trimPrecedingBlankLine(prompt, start)
		return prompt[:start] + prompt[end:], true
	}
	return prompt, false
}

// removeTaskCardRequirements drops the escaped requirement lines of a task card, keeping TASK/FRAMEWORK and the
// final task line. It returns the prompt unchanged when the card has no requirement lines.
func removeTaskCardRequirements(prompt string) (string, bool) {
	start := strings.Index(prompt, "THE USER ASKED FOR:\n")
	if start < 0 {
		return prompt, false
	}
	contentStart := start + len("THE USER ASKED FOR:\n")
	end := strings.Index(prompt[contentStart:], "\nNOT PART OF THIS TASK:")
	if end < 0 {
		return prompt, false
	}
	return prompt[:contentStart] + prompt[contentStart+end+1:], true
}

// trimPrecedingBlankLine moves start back over one blank line before a block.
func trimPrecedingBlankLine(prompt string, start int) int {
	if start >= 2 && prompt[start-2:start] == "\n\n" {
		return start - 1
	}
	return start
}
