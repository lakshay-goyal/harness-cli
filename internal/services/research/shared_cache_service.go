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
	"harness_cli/internal/services/shared"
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

// Shared tokens used by the research cache and template matcher.
const (
	genericValueEmail = "email"
	genericValueFeed  = "feed"
	genericValueSheet = "sheet"
	tokenHTTP         = "http"
	tagGroupTrigger   = "trigger"
	tagGroupSource    = "source"
	tagGroupOutput    = "output"
	tagProcessing     = "processing"
	tagWebhook        = "webhook"
	tagApproval       = "approval"
	tagRSS            = "rss"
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

// genericProjectValues are generic labels and configuration words that are not identifying project data.
var genericProjectValues = map[string]bool{
	genericValueEmail: true, "slack": true, "telegram": true, "sms": true, "push": true, tagWebhook: true, "none": true,
	shared.DefaultFailureNotify: true, shared.OldDefaultFailureNotify: true, "stdout": true, "stderr": true, "this_computer": true, "n8n_self_hosted": true,
	"n8n_cloud": true, "typescript": true, "python": true, "n8n": true, "crewai": true, "langgraph": true,
	"agent-sdk": true, "agent sdk": true, tagGroupSource: true, "destination": true, "digest": true, genericValueFeed: true,
	"recipient": true, "recipients": true, "inputs": true, "outputs": true, "input": true, tagGroupOutput: true,
	"report": true, "tracker": true, "resume": true, "preferences": true, "schedule": true, "framework": true,
	tagGroupTrigger: true, tagApproval: true, "node": true, "block": true, "connector": true, "manual": true,
	"poll": true, "daily": true, "weekly": true, "monthly": true, "hourly": true, "auth_error": true,
	"3_consecutive_failures": true, "run_failed": true, "me": true, "owner": true, "myself": true,
	"on": true, "off": true, "always": true, "never": true, "true": true, "false": true, "summary": true,
	"message": true, "results": true, "result": true, "data": true, "content": true, "drafts": true,
}

// projectCacheValues collects identifying project values of the intent, omitting generic slot metadata,
// fixed source/destination labels, generic config words and single-character or two-character values.
func projectCacheValues(intent *intakemodels.IntentContract) []string {
	if intent == nil {
		return nil
	}
	values := []string{}
	appendIdentifyingValue(&values, intent.Goal)
	appendIdentifyingValue(&values, intent.OwnerTimezone)
	appendIdentifyingValue(&values, intent.RegulatedDomain)
	appendIdentifyingValue(&values, intent.RecipeID)
	for _, constraint := range intent.Constraints {
		appendIdentifyingValue(&values, constraint)
	}
	for _, criterion := range intent.SuccessCriteria {
		appendIdentifyingValue(&values, criterion.ID)
		appendIdentifyingValue(&values, criterion.Text)
		appendIdentifyingValue(&values, criterion.Evidence)
		appendIdentifyingValue(&values, criterion.Rubric)
	}
	for _, source := range append(append([]intakemodels.NamedSource{}, intent.Inputs...), intent.Outputs...) {
		appendIdentifyingValue(&values, source.Name)
		appendIdentifyingValue(&values, source.Value)
		appendProjectSettings(&values, source.Settings)
	}
	// Assumption slots are generic checklist labels; only their identifying values are project data.
	for _, assumption := range intent.Assumptions {
		appendIdentifyingValue(&values, assumption.Value)
	}
	appendIdentifyingValue(&values, intent.FailurePolicy.Notify)
	for _, event := range intent.FailurePolicy.On {
		appendIdentifyingValue(&values, event)
	}
	for _, action := range intent.IrreversibleActions {
		appendIdentifyingValue(&values, action.Action)
	}
	if intent.Target != nil {
		appendIdentifyingValue(&values, intent.Target.Hosting)
	}
	return uniqueNonEmptyProjectValues(values)
}

// appendIdentifyingValue adds a trimmed value only when it is long enough and not a generic config word.
func appendIdentifyingValue(values *[]string, value string) {
	trimmed := strings.TrimSpace(value)
	if len([]rune(trimmed)) < 3 {
		return
	}
	if genericProjectValues[strings.ToLower(trimmed)] {
		return
	}
	*values = append(*values, trimmed)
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
		appendIdentifyingValue(values, typed)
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
	return entry != nil && cachedDateIsFresh(entry.Date, now)
}

// cachedDateIsFresh reports whether an answer of the given day may still be reused. A missing or unreadable day may not.
func cachedDateIsFresh(dateText string, now time.Time) bool {
	savedAt, err := parseCacheDate(dateText)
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

// LookupSharedCachedAnswer fails closed for string-only callers; use LookupSharedCachedAnswerForQuestion with
// a public framework:/block: decision so non-platform questions can never reach the shared cache.
func LookupSharedCachedAnswer(types.SharedResearchCacheRepository, string, string, string,
	*intakemodels.IntentContract, time.Time) (researchmodels.ResearchAnswer, bool) {
	return researchmodels.ResearchAnswer{}, false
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
	if err != nil || !validSharedCacheEntry(entry, framework, version, now) {
		return researchmodels.ResearchAnswer{}, false
	}
	// The date was checked with the entry. The claim keeps it, so an old answer never looks like one of today.
	entryDate, err := parseCacheDate(entry.Date)
	if err != nil {
		return researchmodels.ResearchAnswer{}, false
	}
	answer := researchmodels.ResearchAnswer{
		Question: question, Framework: framework, Status: researchmodels.ResearchAnswerAnswered,
		Answer: entry.Answer, Quote: entry.Quote, Place: researchmodels.LookupPlaceCache,
		Retrieved: entryDate.Format(sharedCacheDateLayout),
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(entry.Source)), tokenHTTP) {
		answer.URL = entry.Source
	}
	return answer, true
}

// validSharedCacheEntry checks that a found entry is fresh, matches the key and holds an answer.
func validSharedCacheEntry(entry *researchmodels.SharedResearchAnswer, framework string, version string,
	now time.Time) bool {
	if entry == nil || !SharedCacheEntryFresh(entry, now) {
		return false
	}
	if entry.Framework != "" && !strings.EqualFold(entry.Framework, framework) {
		return false
	}
	if entry.Version != "" && entry.Version != version {
		return false
	}
	return strings.TrimSpace(entry.Answer) != ""
}

// SaveSharedCachedAnswerForQuestion stores a public platform answer only (S04 step 6).
func SaveSharedCachedAnswerForQuestion(repository types.SharedResearchCacheRepository, framework string, version string,
	question researchmodels.ResearchQuestion, intent *intakemodels.IntentContract, answer researchmodels.ResearchAnswer, now time.Time) error {
	if !IsPublicPlatformQuestion(question) {
		return nil
	}
	return saveSharedCachedAnswer(repository, framework, version, question.Text, intent, answer, now)
}

// SaveSharedCachedAnswer fails closed for string-only callers; use SaveSharedCachedAnswerForQuestion with
// a public framework:/block: decision.
func SaveSharedCachedAnswer(types.SharedResearchCacheRepository, string, string, string,
	*intakemodels.IntentContract, researchmodels.ResearchAnswer, time.Time) error {
	return nil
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
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(answer.URL)), tokenHTTP) {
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
