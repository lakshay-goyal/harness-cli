package research

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/types"
)

// notFoundAnswer is the honest answer when no place yields a fact (S10 step 1).
const notFoundAnswer = "not found"

// LookupPlan is an alias so callers of the research service find the spec name.
type LookupPlan = researchmodels.LookupPlan

// ResearchQuestion is an alias so callers of the research service find the spec name.
type ResearchQuestion = researchmodels.ResearchQuestion

// ResearchAnswer is an alias so callers of the research service find the spec name.
type ResearchAnswer = researchmodels.ResearchAnswer

// LookupSources holds the places 1 to 3 Go can answer from: tested blocks, framework pages and cached answers.
type LookupSources struct {
	Blocks         []researchmodels.LookupBlock
	FrameworkPages map[string]string
	Cache          map[string]researchmodels.ResearchAnswer
	// Optional shared cache lookup used by question classification (S04 step 6).
	SharedCache          types.SharedResearchCacheRepository
	SharedCacheFramework string
	SharedCacheVersion   string
	SharedCacheIntent    *intakemodels.IntentContract
	SharedCacheNow       time.Time
}

// SharedCacheAnswer reports whether the shared research cache has a fresh answer for this question.
func (sources LookupSources) SharedCacheAnswer(question researchmodels.ResearchQuestion, framework string) bool {
	if sources.SharedCache == nil || !IsPublicPlatformQuestion(question) {
		return false
	}
	cacheFramework := sources.SharedCacheFramework
	if cacheFramework == "" {
		cacheFramework = framework
	}
	version := sources.SharedCacheVersion
	if version == "" {
		version = CacheVersionForTarget(cacheFramework, nil)
	}
	now := sources.SharedCacheNow
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, found := LookupSharedCachedAnswerForQuestion(sources.SharedCache, cacheFramework, version, question,
		sources.SharedCacheIntent, now)
	return found
}

// BuildLookupPlans fills a search plan per question in Go, drops questions without a decision, and keeps at most 5.
func BuildLookupPlans(questions []researchmodels.ResearchQuestion, framework string) []researchmodels.LookupPlan {
	plans := []researchmodels.LookupPlan{}
	for _, question := range questions {
		if strings.TrimSpace(question.Text) == "" || strings.TrimSpace(question.Decides) == "" {
			continue
		}
		if len(plans) >= researchmodels.MaxResearchQuestions {
			break
		}
		questionFramework := question.Framework
		if strings.TrimSpace(questionFramework) == "" {
			questionFramework = framework
		}
		plans = append(plans, BuildLookupPlan(question, questionFramework))
	}
	return plans
}

// BuildLookupPlan fills one search plan: five places in nearest-first order, the official URLs the question may
// start from (officialURLsForQuestion) and MaxWebCalls 3.
func BuildLookupPlan(question researchmodels.ResearchQuestion, framework string) researchmodels.LookupPlan {
	return researchmodels.LookupPlan{
		QuestionID: question.ID,
		Question:   question.Text,
		Decides:    question.Decides,
		Places: []string{
			researchmodels.LookupPlaceBlocks,
			researchmodels.LookupPlaceFrameworkPage,
			researchmodels.LookupPlaceCache,
			researchmodels.LookupPlaceOfficialPage,
			researchmodels.LookupPlaceWebSearch,
		},
		OfficialURLs: officialURLsForQuestion(question, framework),
		MaxWebCalls:  researchmodels.DefaultLookupMaxWebCalls,
	}
}

// officialURLsForQuestion gives a question the framework's official links to start from, except a web question
// about something outside the framework: a question answered by web (or the person) that does not name the
// framework (QuestionNamesFramework), such as "Which Hacker News API endpoint returns the top stories?". That
// question starts with a search, because the framework docs cannot answer it. A question with no answered_by keeps
// the links, because only the open-question step sets answered_by and older callers expect the framework links.
func officialURLsForQuestion(question researchmodels.ResearchQuestion, framework string) []string {
	answeredBy := strings.TrimSpace(question.AnsweredBy)
	outsideQuestion := answeredBy == researchmodels.AnsweredByWeb || answeredBy == researchmodels.AnsweredByPerson
	if outsideQuestion && !QuestionNamesFramework(question, framework) {
		return []string{}
	}
	return assets.FrameworkOfficialURLs(framework)
}

// The decision prefixes of questions about the framework itself: a framework concern or one of Forge's blocks.
const (
	frameworkDecisionPrefix = "framework:"
	blockDecisionPrefix     = "block:"
)

// QuestionNamesFramework reports whether a question is about the framework: its decision starts with framework:
// or block:, or its text or decision names the framework as whole words, such as "n8n" or "agent sdk" for
// agent-sdk ("n8nx" does not count).
func QuestionNamesFramework(question researchmodels.ResearchQuestion, framework string) bool {
	nameWords := lookupTextWords(framework)
	if len(nameWords) == 0 {
		return false
	}
	decides := strings.ToLower(strings.TrimSpace(question.Decides))
	if strings.HasPrefix(decides, frameworkDecisionPrefix) || strings.HasPrefix(decides, blockDecisionPrefix) {
		return true
	}
	return containsWordRun(lookupTextWords(question.Text+" "+question.Decides), nameWords)
}

// lookupTextWords splits text into lower-case words of letters and digits, in order.
func lookupTextWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	})
}

// OfficialURLsForFramework returns the official links of one framework page.
func OfficialURLsForFramework(framework string) []string {
	return assets.FrameworkOfficialURLs(framework)
}

// AnswerFromGo tries places 1 to 3 without a model or a web call and stops at the first answer.
// When no place answers, the answer is unknown "not found"; Forge never guesses.
func (sources LookupSources) AnswerFromGo(plan researchmodels.LookupPlan, question researchmodels.ResearchQuestion) (researchmodels.ResearchAnswer, bool) {
	notFound := researchmodels.ResearchAnswer{
		QuestionID: plan.QuestionID, Status: researchmodels.ResearchAnswerUnknown,
		Answer: notFoundAnswer, Decides: question.Decides,
	}
	if answer, found := sources.answerFromBlocks(plan, question); found {
		return answer, true
	}
	if answer, found := sources.answerFromFrameworkPage(plan, question); found {
		return answer, true
	}
	if answer, found := sources.answerFromCache(plan, question); found {
		return answer, true
	}
	return notFound, false
}

// answerFromBlocks answers from a tested block when the decision names that block. A .settings. decision is
// answered only by a real default value, never by the block's generic Says text (S04 step 2).
func (sources LookupSources) answerFromBlocks(plan researchmodels.LookupPlan, question researchmodels.ResearchQuestion) (researchmodels.ResearchAnswer, bool) {
	blockName, settingName, isSetting := settingFromDecision(question.Decides)
	if blockName == "" {
		blockName = blockNameFromDecision(question.Decides)
	}
	if blockName == "" {
		return researchmodels.ResearchAnswer{}, false
	}
	for _, block := range sources.Blocks {
		if block.Name != blockName && !strings.Contains(question.Decides, block.Name) {
			continue
		}
		if isSetting {
			return blockSettingAnswer(plan, question, block, settingName)
		}
		if answer, found := blockSaysAnswer(plan, question, block); found {
			return answer, true
		}
	}
	return researchmodels.ResearchAnswer{}, false
}

// blockSettingAnswer answers a block.settings decision from a real schema default.
func blockSettingAnswer(plan researchmodels.LookupPlan, question researchmodels.ResearchQuestion,
	block researchmodels.LookupBlock, settingName string) (researchmodels.ResearchAnswer, bool) {
	defaultValue := blockDefaultValue(block.Defaults, settingName)
	if defaultValue == "" {
		return researchmodels.ResearchAnswer{}, false
	}
	answerText := fmt.Sprintf("%s setting %s defaults to %s.", block.Name, settingName, defaultValue)
	return blockAnswer(plan, question, answerText), true
}

// blockSaysAnswer answers a block question from the block's Says line and listed settings.
func blockSaysAnswer(plan researchmodels.LookupPlan, question researchmodels.ResearchQuestion,
	block researchmodels.LookupBlock) (researchmodels.ResearchAnswer, bool) {
	answerText := strings.TrimSpace(block.Says)
	if answerText == "" {
		return researchmodels.ResearchAnswer{}, false
	}
	if len(block.Settings) > 0 && questionMentionsWords(question.Text, block.Settings) {
		answerText = block.Name + " uses settings: " + strings.Join(block.Settings, ", ") + ". " + answerText
	}
	return blockAnswer(plan, question, answerText), true
}

// blockAnswer builds a block-place answer with the shared truncation.
func blockAnswer(plan researchmodels.LookupPlan, question researchmodels.ResearchQuestion, answerText string) researchmodels.ResearchAnswer {
	return researchmodels.ResearchAnswer{
		QuestionID: plan.QuestionID, Question: question.Text, Framework: question.Framework,
		Status:  researchmodels.ResearchAnswerAnswered,
		Answer:  TruncateAnswerWords(answerText, researchmodels.MaxResearchAnswerWords),
		Decides: question.Decides, Place: researchmodels.LookupPlaceBlocks,
	}
}

// settingFromDecision reads block and setting names from block:<name>.settings.<setting>.
func settingFromDecision(decides string) (string, string, bool) {
	trimmed, found := strings.CutPrefix(strings.TrimSpace(decides), "block:")
	if !found {
		return "", "", false
	}
	blockName, settingName, found := strings.Cut(trimmed, ".settings.")
	if !found || strings.TrimSpace(blockName) == "" || strings.TrimSpace(settingName) == "" {
		return "", "", false
	}
	return strings.TrimSpace(blockName), strings.TrimSpace(settingName), true
}

// blockDefaultValue reads one non-blank real schema default from the block defaults JSON.
func blockDefaultValue(defaultsJSON string, settingName string) string {
	if strings.TrimSpace(defaultsJSON) == "" {
		return ""
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(defaultsJSON), &values); err != nil {
		return ""
	}
	value, found := values[settingName]
	if !found || value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" || text == "" || text == "[]" || text == "map[]" {
		return ""
	}
	return text
}

// blockNameFromDecision reads the block name from a decision like block:email.send.settings.subject.
func blockNameFromDecision(decides string) string {
	trimmed, found := strings.CutPrefix(strings.TrimSpace(decides), "block:")
	if !found {
		return ""
	}
	parts := strings.Split(trimmed, ".")
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "." + parts[1]
}

// questionMentionsWords reports whether the question text contains any of the words.
func questionMentionsWords(question string, words []string) bool {
	lowered := strings.ToLower(question)
	for _, word := range words {
		if strings.Contains(lowered, strings.ToLower(word)) {
			return true
		}
	}
	return false
}

// answerFromFrameworkPage finds the best matching line of the framework page that shares enough question words.
func (sources LookupSources) answerFromFrameworkPage(plan researchmodels.LookupPlan, question researchmodels.ResearchQuestion) (researchmodels.ResearchAnswer, bool) {
	framework := question.Framework
	if framework == "" {
		return researchmodels.ResearchAnswer{}, false
	}
	page := sources.frameworkPage(framework)
	questionWords := meaningfulLookupWords(question.Text)
	if strings.TrimSpace(page) == "" || len(questionWords) == 0 {
		return researchmodels.ResearchAnswer{}, false
	}
	bestLine, bestScore := bestFrameworkLine(page, questionWords)
	if bestScore < 3 || bestScore*2 < len(questionWords) {
		return researchmodels.ResearchAnswer{}, false
	}
	return researchmodels.ResearchAnswer{
		QuestionID: plan.QuestionID, Question: question.Text, Framework: question.Framework,
		Status:  researchmodels.ResearchAnswerAnswered,
		Answer:  TruncateAnswerWords(bestLine, researchmodels.MaxResearchAnswerWords),
		Decides: question.Decides, Place: researchmodels.LookupPlaceFrameworkPage,
	}, true
}

// frameworkPage returns the framework's saved page or the embedded framework page.
func (sources LookupSources) frameworkPage(framework string) string {
	if page, found := sources.FrameworkPages[framework]; found {
		return page
	}
	return assets.FrameworkPage(framework)
}

// bestFrameworkLine returns the page line with the most words shared with the question.
func bestFrameworkLine(page string, questionWords []string) (string, int) {
	bestLine, bestScore := "", 0
	for _, line := range strings.Split(page, "\n") {
		candidate := cleanFrameworkLine(line)
		if candidate == "" || strings.HasPrefix(candidate, "Version:") || strings.HasPrefix(candidate, tokenHTTP) {
			continue
		}
		score := sharedWordCount(candidate, questionWords)
		if score > bestScore {
			bestLine, bestScore = candidate, score
		}
	}
	return bestLine, bestScore
}

// cleanFrameworkLine removes markdown bullets and heading markers from one framework page line.
func cleanFrameworkLine(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") || strings.Contains(trimmed, "```") {
		return ""
	}
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
	return trimmed
}

// meaningfulLookupWords lists the unique lower-case question words with three or more letters, minus stop words.
func meaningfulLookupWords(text string) []string {
	stopWords := map[string]bool{"the": true, "and": true, "for": true, "how": true, "does": true, "what": true,
		"are": true, "with": true, "you": true, "this": true, "that": true, "from": true, "which": true, "who": true, "when": true, "each": true}
	seen := map[string]bool{}
	words := []string{}
	for _, field := range strings.FieldsFunc(strings.ToLower(text), func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	}) {
		if len(field) < 3 || stopWords[field] || seen[field] {
			continue
		}
		seen[field] = true
		words = append(words, field)
	}
	return words
}

// sharedWordCount counts how many of the words appear in the candidate text.
func sharedWordCount(candidate string, words []string) int {
	candidateWords := map[string]bool{}
	for _, field := range strings.FieldsFunc(strings.ToLower(candidate), func(character rune) bool {
		return !unicode.IsLetter(character) && !unicode.IsDigit(character)
	}) {
		candidateWords[field] = true
	}
	count := 0
	for _, word := range words {
		if candidateWords[word] {
			count++
		}
	}
	return count
}

// lookupCacheKey names one cached answer by framework, question id and normalized question text.
func lookupCacheKey(framework string, questionID string, question string) string {
	return strings.ToLower(strings.TrimSpace(framework)) + "\x00" + strings.TrimSpace(questionID) + "\x00" + normalizeLookupQuestion(question)
}

// answerFromCache returns an answer saved earlier only when framework, question id and normalized text all match.
// It accepts the run's composite key and a normalized-question-text key, validating the stored fields either way.
func (sources LookupSources) answerFromCache(plan researchmodels.LookupPlan, question researchmodels.ResearchQuestion) (researchmodels.ResearchAnswer, bool) {
	if sources.Cache == nil {
		return researchmodels.ResearchAnswer{}, false
	}
	normalizedQuestion := normalizeLookupQuestion(question.Text)
	for _, key := range []string{lookupCacheKey(question.Framework, plan.QuestionID, question.Text), normalizedQuestion} {
		cached, found := sources.Cache[key]
		if !found || cached.Status != researchmodels.ResearchAnswerAnswered ||
			!cachedAnswerMatches(cached, plan, question, normalizedQuestion) {
			continue
		}
		cached.Question, cached.QuestionID, cached.Framework = question.Text, plan.QuestionID, question.Framework
		cached.Decides = question.Decides
		cached.Place = researchmodels.LookupPlaceCache
		return cached, true
	}
	return researchmodels.ResearchAnswer{}, false
}

// cachedAnswerMatches checks the stored question, id and framework fields against the current question.
func cachedAnswerMatches(cached researchmodels.ResearchAnswer, plan researchmodels.LookupPlan,
	question researchmodels.ResearchQuestion, normalizedQuestion string) bool {
	if strings.TrimSpace(cached.Question) != "" && normalizeLookupQuestion(cached.Question) != normalizedQuestion {
		return false
	}
	if strings.TrimSpace(cached.QuestionID) != "" && strings.TrimSpace(cached.QuestionID) != strings.TrimSpace(plan.QuestionID) {
		return false
	}
	if strings.TrimSpace(cached.Framework) != "" && strings.TrimSpace(question.Framework) != "" &&
		!strings.EqualFold(strings.TrimSpace(cached.Framework), strings.TrimSpace(question.Framework)) {
		return false
	}
	return true
}

// normalizeLookupQuestion lower-cases question text and collapses spaces.
func normalizeLookupQuestion(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(text)), " ")
}

// TruncateAnswerWords cuts text to at most maxWords words.
func TruncateAnswerWords(text string, maxWords int) string {
	words := strings.Fields(text)
	if len(words) <= maxWords {
		return strings.TrimSpace(text)
	}
	return strings.Join(words[:maxWords], " ")
}

// AnswerWordCount counts the words of an answer.
func AnswerWordCount(text string) int {
	return len(strings.Fields(text))
}
