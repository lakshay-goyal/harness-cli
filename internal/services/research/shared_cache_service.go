package research

import (
	"regexp"
	"sort"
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
	sharedCachePlaceholder     = "project"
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
		return "v" + itoaSimple(info.Version)
	}
	return sharedCacheFallbackVersion
}

// itoaSimple writes a small positive integer without importing strconv in this file.
func itoaSimple(number int) string {
	if number <= 0 {
		return "0"
	}
	digits := []byte{}
	for number > 0 {
		digits = append([]byte{byte('0' + number%10)}, digits...)
		number /= 10
	}
	return string(digits)
}

// SanitizeQuestionForCache removes project values from question and reports whether it may be cached at all.
// A question that contains an email address or URL from the intent is never cached (S04 step 6).
func SanitizeQuestionForCache(question string, intent *intakemodels.IntentContract) (string, bool) {
	trimmed := strings.TrimSpace(question)
	if trimmed == "" {
		return "", false
	}
	projectValues, intentEmails, intentURLs := projectCacheData(intent)
	loweredQuestion := strings.ToLower(trimmed)
	for _, email := range intentEmails {
		if strings.Contains(loweredQuestion, strings.ToLower(email)) {
			return "", false
		}
	}
	for _, url := range intentURLs {
		if strings.Contains(loweredQuestion, strings.ToLower(url)) {
			return "", false
		}
	}
	sanitized := trimmed
	for _, value := range projectValues {
		sanitized = replaceFold(sanitized, value, sharedCachePlaceholder)
	}
	sanitized = sharedCacheEmailPattern.ReplaceAllString(sanitized, "email")
	sanitized = sharedCacheURLPattern.ReplaceAllString(sanitized, "url")
	if sharedCacheEmailPattern.MatchString(sanitized) || sharedCacheURLPattern.MatchString(sanitized) {
		return "", false
	}
	sanitized = strings.Join(strings.Fields(strings.ToLower(sanitized)), " ")
	if sanitized == "" {
		return "", false
	}
	return sanitized, true
}

// SharedCacheQuestionHash returns the sha256 key for a cacheable question, and false when it may not be cached.
func SharedCacheQuestionHash(question string, intent *intakemodels.IntentContract) (string, bool) {
	key, cacheable := SanitizeQuestionForCache(question, intent)
	if !cacheable {
		return "", false
	}
	return researchrepositories.QuestionHash(key), true
}

// projectCacheData collects the project values, emails and URLs of the intent that must never reach the cache.
func projectCacheData(intent *intakemodels.IntentContract) ([]string, []string, []string) {
	if intent == nil {
		return nil, nil, nil
	}
	values := []string{intent.Goal}
	appendProjectValue(&values, intent.OwnerTimezone)
	appendProjectValue(&values, intent.RegulatedDomain)
	values = append(values, intent.Constraints...)
	for _, criterion := range intent.SuccessCriteria {
		appendProjectValue(&values, criterion.Text)
		appendProjectValue(&values, criterion.Evidence)
	}
	for _, source := range append(append([]intakemodels.NamedSource{}, intent.Inputs...), intent.Outputs...) {
		appendProjectValue(&values, source.Value)
		appendProjectSettings(&values, source.Settings)
	}
	for _, assumption := range intent.Assumptions {
		appendProjectValue(&values, assumption.Value)
	}
	values = uniqueNonEmptyProjectValues(values)
	allText := intentText(intent)
	emails := uniqueMatchesLower(sharedCacheEmailPattern.FindAllString(allText, -1))
	urls := uniqueMatchesLower(sharedCacheURLPattern.FindAllString(allText, -1))
	return values, emails, urls
}

// appendProjectValue adds a trimmed value when it is long enough to identify project data.
func appendProjectValue(values *[]string, value string) {
	trimmed := strings.TrimSpace(value)
	if len([]rune(trimmed)) >= 3 {
		*values = append(*values, trimmed)
	}
}

// appendProjectSettings walks a settings map and adds its string values.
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
		appendProjectValue(values, typed)
	case []any:
		for _, item := range typed {
			appendProjectSettingValue(values, item)
		}
	case map[string]any:
		appendProjectSettings(values, typed)
	}
}

// uniqueNonEmptyProjectValues sorts and deduplicates values, longest first so a full goal is replaced before a word.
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

// uniqueMatchesLower returns unique lower-case strings in input order.
func uniqueMatchesLower(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		lowered := strings.ToLower(strings.TrimSpace(value))
		if lowered == "" || seen[lowered] {
			continue
		}
		seen[lowered] = true
		result = append(result, lowered)
	}
	return result
}

// replaceFold replaces every case-insensitive occurrence of oldText with newText.
func replaceFold(text string, oldText string, newText string) string {
	if oldText == "" {
		return text
	}
	loweredText := strings.ToLower(text)
	loweredOld := strings.ToLower(oldText)
	result := strings.Builder{}
	for {
		index := strings.Index(loweredText, loweredOld)
		if index < 0 {
			result.WriteString(text)
			return result.String()
		}
		result.WriteString(text[:index])
		result.WriteString(newText)
		text = text[index+len(oldText):]
		loweredText = loweredText[index+len(loweredOld):]
	}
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

// LookupSharedCachedAnswer reads one fresh answer for the same framework and version before any web call.
func LookupSharedCachedAnswer(repository types.SharedResearchCacheRepository, framework string, version string,
	question string, intent *intakemodels.IntentContract, now time.Time) (researchmodels.ResearchAnswer, bool) {
	if repository == nil {
		return researchmodels.ResearchAnswer{}, false
	}
	questionHash, cacheable := SharedCacheQuestionHash(question, intent)
	if !cacheable {
		return researchmodels.ResearchAnswer{}, false
	}
	entry, err := repository.FindSharedAnswer(framework, version, questionHash)
	if err != nil || entry == nil {
		return researchmodels.ResearchAnswer{}, false
	}
	if !SharedCacheEntryFresh(entry, now) {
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

// SaveSharedCachedAnswer stores only a public platform fact, never project data or an address from the intent.
func SaveSharedCachedAnswer(repository types.SharedResearchCacheRepository, framework string, version string,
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

// sharedCacheAnswerLeaksProjectData reports whether an answer or quote holds an email, URL or value from the intent.
func sharedCacheAnswerLeaksProjectData(answer researchmodels.ResearchAnswer, intent *intakemodels.IntentContract) bool {
	projectValues, intentEmails, intentURLs := projectCacheData(intent)
	combined := strings.ToLower(strings.Join([]string{answer.Answer, answer.Quote, answer.URL}, " "))
	for _, email := range intentEmails {
		if strings.Contains(combined, email) {
			return true
		}
	}
	for _, url := range intentURLs {
		if strings.Contains(combined, url) {
			return true
		}
	}
	for _, value := range projectValues {
		if len([]rune(value)) >= 4 && strings.Contains(combined, strings.ToLower(value)) {
			return true
		}
	}
	return false
}
