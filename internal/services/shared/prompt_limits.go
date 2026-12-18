package shared

import (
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
	Text    string
	Tokens  int
	Dropped []string
}

// EstimatePromptTokens estimates the token count from characters.
func EstimatePromptTokens(text string) int {
	if len(text) == 0 {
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
	return result
}

// removeNamedPromptBlock removes one named data block, with its surrounding blank line, and reports whether found.
func removeNamedPromptBlock(prompt string, blockName string) (string, bool) {
	for _, opening := range []string{`<data name="` + blockName + `">`, `<forge-data name="` + blockName + `">`} {
		start := strings.Index(prompt, opening)
		if start < 0 {
			continue
		}
		closing := "</data>"
		if strings.HasPrefix(opening, "<forge-data") {
			closing = "</forge-data>"
		}
		endRelative := strings.Index(prompt[start:], closing)
		if endRelative < 0 {
			continue
		}
		end := start + endRelative + len(closing)
		for end < len(prompt) && prompt[end] == '\n' {
			end++
		}
		start = trimPrecedingBlankLine(prompt, start)
		return prompt[:start] + prompt[end:], true
	}
	return prompt, false
}

// trimPrecedingBlankLine moves start back over one blank line before a block.
func trimPrecedingBlankLine(prompt string, start int) int {
	if start >= 2 && prompt[start-2:start] == "\n\n" {
		return start - 1
	}
	return start
}
