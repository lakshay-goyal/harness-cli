package research

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/types"
)

// The shared research cache keeps answers that stay true for 30 days (S04 step 6).
const (
	SharedCacheReuseDays       = 30
	sharedCacheFallbackVersion = "v1"
	sharedCacheDateLayout      = "2006-01-02"
)

var (
	sharedCacheEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	sharedCacheURLPattern   = regexp.MustCompile(`https?://[^\s"'<>]+`)
)

// CacheVersionForTarget returns the version segment of cache/research/<target>-<version>.
func CacheVersionForTarget(framework string, target *sharedmodels.ProductTarget) string {
	if target != nil && strings.TrimSpace(target.Version) != "" {
		return strings.TrimSpace(target.Version)
	}
	if info, found := assets.FrameworkPageInfoOf(framework); found && info.Version > 0 {
		return "v" + strconv.Itoa(info.Version)
	}
	return sharedCacheFallbackVersion
}

// IsPublicPlatformQuestion reports whether a question is a public framework or block platform question, the only
// kind of question the shared research cache may hold (S04 step 6).
func IsPublicPlatformQuestion(question researchmodels.ResearchQuestion) bool {
	decides := strings.ToLower(strings.TrimSpace(question.Decides))
	return strings.HasPrefix(decides, "framework:") || strings.HasPrefix(decides, "block:")
}

// looksLikePublicPlatformQuestionText is the text-only platform gate of the direct question-string cache calls.
func looksLikePublicPlatformQuestionText(question string) bool {
	lowered := strings.ToLower(question)
	for _, marker := range []string{"typescript", "python", "n8n", "crewai", "langgraph", "agent sdk", "agent-sdk",
		"framework", "block", "node", "connector", "approval", "trigger", "schedule", "email.send", "feed.read",
		"http.read", "text.write", "list.", "flow."} {
		if strings.Contains(lowered, marker) {
			return true
		}
	}
	return false
}

// SanitizeQuestionForCache returns the normalized question key and whether the question is safe to cache.
// A question holding any email, URL or project value from the intent is never cached (S04 step 6).
func SanitizeQuestionForCache(question string, intent *intakemodels.IntentContract) (string, bool) {
	trimmed := strings.TrimSpace(question)
	if trimmed == "" {
		return "", false
	}
	if sharedCacheEmailPattern.MatchString(trimmed) || sharedCacheURLPattern.MatchString(trimmed) {
		return "", false
	}
	if sharedCacheTextHasProjectValue(trimmed, intent) {
		return "", false
	}
	normalized := strings.Join(strings.Fields(strings.ToLower(trimmed)), " ")
	if normalized == "" {
		return "", false
	}
	return normalized, true
}

// SharedCacheQuestionHash returns the sha256 key for a cacheable question, and false when it may not be cached.
func SharedCacheQuestionHash(question string, intent *intakemodels.IntentContract) (string, bool) {
	key, cacheable := SanitizeQuestionForCache(question, intent)
	if !cacheable {
		return "", false
	}
	return researchrepositories.QuestionHash(key), true
}

// projectCacheValues collects every project value of the intent, including source names and policy/rubric text.
func projectCacheValues(intent *intakemodels.IntentContract) []string {
	if intent == nil {
		return nil
	}
	values := []string{intent.Goal, intent.OwnerTimezone, intent.RegulatedDomain, intent.RecipeID}
	values = append(values, intent.Constraints...)
	for _, criterion := range intent.SuccessCriteria {
		values = append(values, criterion.ID, criterion.Text, criterion.Evidence, criterion.Rubric)
	}
	for _, source := range append(append([]intakemodels.NamedSource{}, intent.Inputs...), intent.Outputs...) {
		values = append(values, source.Name, source.Value)
		appendProjectSettings(&values, source.Settings)
	}
	for _, assumption := range intent.Assumptions {
		values = append(values, assumption.Slot, assumption.Value)
	}
	values = append(values, intent.FailurePolicy.Notify)
	values = append(values, intent.FailurePolicy.On...)
	for _, action := range intent.IrreversibleActions {
		values = append(values, action.Action)
	}
	if intent.Target != nil {
		values = append(values, intent.Target.Hosting)
	}
	return uniqueNonEmptyProjectValues(values)
}

// appendProjectSettings adds every string or nested value of a settings map, not its generic keys.
func appendProjectSettings(values *[]string, settings map[string]any) {
	if len(settings) == 0 {
		return
	}
	for _, value := range settings {
		appendProjectSettingValue(values, value)
	}
}

// appendProjectSettingValue adds strings, lists and nested maps from a settings value.
func appendProjectSettingValue(values *[]string, value any) {
	switch typed := value.(type) {
	case string:
		*values = append(*values, typed)
	case []any:
		for _, item := range typed {
			appendProjectSettingValue(values, item)
		}
	case map[string]any:
		appendProjectSettings(values, typed)
	}
}

// uniqueNonEmptyProjectValues deduplicates project values, longest first.
func uniqueNonEmptyProjectValues(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		key := strings.ToLower(trimmed)
		if trimmed == "" || seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, trimmed)
	}
	sort.SliceStable(result, func(left int, right int) bool { return len(result[left]) > len(result[right]) })
	return result
}

// sharedCacheTextHasProjectValue reports whether text contains any non-empty project value of the intent.
func sharedCacheTextHasProjectValue(text string, intent *intakemodels.IntentContract) bool {
	lowered := strings.ToLower(text)
	for _, value := range projectCacheValues(intent) {
		if strings.Contains(lowered, strings.ToLower(value)) {
			return true
		}
	}
	return false
}

// SharedCacheEntryFresh reports whether a cached answer is at most 30 days old for the given day.
func SharedCacheEntryFresh(entry *researchmodels.SharedResearchAnswer, now time.Time) bool {
	if entry == nil || strings.TrimSpace(entry.Date) == "" {
		return false
	}
	savedAt, err := parseCacheDate(entry.Date)
	if err != nil {
		return false
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if savedAt.After(today.AddDate(0, 0, 1)) {
		return false
	}
	return today.Sub(savedAt) <= SharedCacheReuseDays*24*time.Hour
}

// parseCacheDate reads YYYY-MM-DD, or an RFC3339 timestamp as a fallback.
func parseCacheDate(text string) (time.Time, error) {
	trimmed := strings.TrimSpace(text)
	if parsed, err := time.Parse(sharedCacheDateLayout, trimmed); err == nil {
		return parsed.UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}, err
	}
	utc := parsed.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC), nil
}

// LookupSharedCachedAnswerForQuestion reads one fresh answer for a public platform question (S04 step 6).
func LookupSharedCachedAnswerForQuestion(repository types.SharedResearchCacheRepository, framework string, version string,
	question researchmodels.ResearchQuestion, intent *intakemodels.IntentContract, now time.Time) (researchmodels.ResearchAnswer, bool) {
	if !IsPublicPlatformQuestion(question) {
		return researchmodels.ResearchAnswer{}, false
	}
	return lookupSharedCachedAnswer(repository, framework, version, question.Text, intent, now)
}

// LookupSharedCachedAnswer is the question-text entry point; it accepts only public platform question text.
func LookupSharedCachedAnswer(repository types.SharedResearchCacheRepository, framework string, version string,
	question string, intent *intakemodels.IntentContract, now time.Time) (researchmodels.ResearchAnswer, bool) {
	if !looksLikePublicPlatformQuestionText(question) {
		return researchmodels.ResearchAnswer{}, false
	}
	return lookupSharedCachedAnswer(repository, framework, version, question, intent, now)
}

// lookupSharedCachedAnswer reads and validates one cache entry.
func lookupSharedCachedAnswer(repository types.SharedResearchCacheRepository, framework string, version string,
	question string, intent *intakemodels.IntentContract, now time.Time) (researchmodels.ResearchAnswer, bool) {
	if repository == nil {
		return researchmodels.ResearchAnswer{}, false
	}
	questionHash, cacheable := SharedCacheQuestionHash(question, intent)
	if !cacheable {
		return researchmodels.ResearchAnswer{}, false
	}
	entry, err := repository.FindSharedAnswer(framework, version, questionHash)
	if err != nil || entry == nil || !SharedCacheEntryFresh(entry, now) {
		return researchmodels.ResearchAnswer{}, false
	}
	if entry.Framework != "" && !strings.EqualFold(entry.Framework, framework) {
		return researchmodels.ResearchAnswer{}, false
	}
	if entry.Version != "" && entry.Version != version {
		return researchmodels.ResearchAnswer{}, false
	}
	if strings.TrimSpace(entry.Answer) == "" {
		return researchmodels.ResearchAnswer{}, false
	}
	answer := researchmodels.ResearchAnswer{
		Question: question, Framework: framework, Status: researchmodels.ResearchAnswerAnswered,
		Answer: entry.Answer, Quote: entry.Quote, Place: researchmodels.LookupPlaceCache,
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(entry.Source)), "http") {
		answer.URL = entry.Source
	}
	return answer, true
}

// SaveSharedCachedAnswerForQuestion stores a public platform answer only (S04 step 6).
func SaveSharedCachedAnswerForQuestion(repository types.SharedResearchCacheRepository, framework string, version string,
	question researchmodels.ResearchQuestion, intent *intakemodels.IntentContract, answer researchmodels.ResearchAnswer, now time.Time) error {
	if !IsPublicPlatformQuestion(question) {
		return nil
	}
	return saveSharedCachedAnswer(repository, framework, version, question.Text, intent, answer, now)
}

// SaveSharedCachedAnswer is the question-text entry point; it stores only public platform answers.
func SaveSharedCachedAnswer(repository types.SharedResearchCacheRepository, framework string, version string,
	question string, intent *intakemodels.IntentContract, answer researchmodels.ResearchAnswer, now time.Time) error {
	if !looksLikePublicPlatformQuestionText(question) {
		return nil
	}
	return saveSharedCachedAnswer(repository, framework, version, question, intent, answer, now)
}

// saveSharedCachedAnswer writes one answer after the question and answer pass every privacy gate.
func saveSharedCachedAnswer(repository types.SharedResearchCacheRepository, framework string, version string,
	question string, intent *intakemodels.IntentContract, answer researchmodels.ResearchAnswer, now time.Time) error {
	if repository == nil || answer.Status != researchmodels.ResearchAnswerAnswered {
		return nil
	}
	if strings.TrimSpace(answer.Answer) == "" || strings.TrimSpace(answer.URL) == "" {
		return nil
	}
	questionHash, cacheable := SharedCacheQuestionHash(question, intent)
	if !cacheable || sharedCacheAnswerLeaksProjectData(answer, intent) {
		return nil
	}
	entry := &researchmodels.SharedResearchAnswer{
		SchemaVersion: researchmodels.CurrentSharedResearchAnswerSchemaVersion,
		Framework:     strings.ToLower(strings.TrimSpace(framework)), Version: version,
		Answer: answer.Answer, Source: answer.URL, Quote: answer.Quote,
		Date: now.UTC().Format(sharedCacheDateLayout),
	}
	return repository.SaveSharedAnswer(framework, version, questionHash, entry)
}

// sharedCacheAnswerLeaksProjectData rejects an answer, quote or source holding any email, URL in the text, or
// any project value of the intent (S04 step 6).
func sharedCacheAnswerLeaksProjectData(answer researchmodels.ResearchAnswer, intent *intakemodels.IntentContract) bool {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(answer.URL)), "http") {
		return true
	}
	if sharedCacheEmailPattern.MatchString(answer.Answer) || sharedCacheURLPattern.MatchString(answer.Answer) {
		return true
	}
	if sharedCacheEmailPattern.MatchString(answer.Quote) || sharedCacheURLPattern.MatchString(answer.Quote) {
		return true
	}
	if sharedCacheEmailPattern.MatchString(answer.URL) {
		return true
	}
	if sharedCacheTextHasProjectValue(answer.Answer, intent) || sharedCacheTextHasProjectValue(answer.Quote, intent) ||
		sharedCacheTextHasProjectValue(answer.URL, intent) {
		return true
	}
	return false
}
