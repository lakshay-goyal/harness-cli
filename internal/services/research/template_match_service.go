package research

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

const (
	templateScoreTrigger    = 30
	templateScoreSource     = 15
	templateScoreOutput     = 20
	templateScoreProcessing = 10
	templateScoreKeyword    = 4
	templateScoreFramework  = 5
	templateScoreVersion    = 5
	templateSourceURLPrefix = "forge://template/"
)

type templateMatchService struct {
	recipeRepository  types.RecipeRepository
	earlierRepository types.EarlierWorkflowRepository
	logger            *slog.Logger
}

// NewTemplateMatchService builds the Go-only template matcher (S04 step 1).
func NewTemplateMatchService(recipeRepository types.RecipeRepository, earlierRepository types.EarlierWorkflowRepository,
	logger *slog.Logger) types.TemplateMatchService {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(discardWriter{}, nil))
	}
	return &templateMatchService{recipeRepository: recipeRepository, earlierRepository: earlierRepository, logger: logger}
}

// discardWriter drops log lines when a test passes no logger.
type discardWriter struct{}

func (discardWriter) Write(data []byte) (int, error) { return len(data), nil }

// MatchTemplates matches the target against templates, then recipes, then the project's earlier workflows.
func (service *templateMatchService) MatchTemplates(ctx context.Context, intent *intakemodels.IntentContract,
	target *sharedmodels.ProductTarget) ([]researchmodels.TemplateMatch, error) {
	if intent == nil {
		return nil, service.logMatchError(sharederrors.NewErrInvalidInput("intent", "is required"))
	}
	if target == nil {
		target = intent.Target
	}
	if target == nil {
		return nil, service.logMatchError(sharederrors.NewErrInvalidInput("target", "is required"))
	}
	framework := strings.ToLower(strings.TrimSpace(target.Framework))
	if !intakeKnowsFramework(framework) {
		return nil, service.logMatchError(sharederrors.NewErrUnknownFramework(framework, intakemodels.FrameworkOptions()))
	}
	profile := buildIntentTagProfile(intent, framework)
	matches := []researchmodels.TemplateMatch{}
	templateMatches, err := service.matchTemplates(framework, profile)
	if err != nil {
		return nil, service.logMatchError(err)
	}
	matches = append(matches, templateMatches...)
	recipeMatches, err := service.matchRecipes(framework, profile)
	if err != nil {
		return nil, service.logMatchError(err)
	}
	matches = append(matches, recipeMatches...)
	workflowMatches, err := service.matchEarlierWorkflows(framework, profile)
	if err != nil {
		return nil, service.logMatchError(err)
	}
	matches = append(matches, workflowMatches...)
	sort.SliceStable(matches, func(left int, right int) bool {
		if matches[left].Score != matches[right].Score {
			return matches[left].Score > matches[right].Score
		}
		return sourceRank(matches[left].Kind) < sourceRank(matches[right].Kind)
	})
	return matches, nil
}

// logMatchError records a returned template-matching failure and returns it unchanged.
func (service *templateMatchService) logMatchError(err error) error {
	service.logger.Error("template matching failed", "error", err)
	return err
}

// MatchTemplate returns the best strong match, or nil when no source reaches the strong threshold.
func (service *templateMatchService) MatchTemplate(ctx context.Context, intent *intakemodels.IntentContract,
	target *sharedmodels.ProductTarget) (*researchmodels.TemplateMatch, error) {
	matches, err := service.MatchTemplates(ctx, intent, target)
	if err != nil || len(matches) == 0 {
		return nil, err
	}
	best := matches[0]
	if best.Score < researchmodels.StrongMatchThreshold {
		return nil, nil
	}
	return &best, nil
}

// intakeKnowsFramework checks the framework name against the six known frameworks.
func intakeKnowsFramework(framework string) bool {
	for _, known := range intakemodels.FrameworkOptions() {
		if framework == known {
			return true
		}
	}
	return false
}

// sourceRank orders sources templates, recipes, earlier workflows as S04 step 1 names them.
func sourceRank(kind string) int {
	switch kind {
	case researchmodels.TemplateMatchKindTemplate:
		return 0
	case researchmodels.TemplateMatchKindRecipe:
		return 1
	default:
		return 2
	}
}

// intentTagProfile is the tag set Go reads from the signed intent without a model.
type intentTagProfile struct {
	framework string
	trigger   string
	text      string
	words     []string
	tags      map[string]map[string]bool // group: trigger/source/output/processing -> tags
}

// buildIntentTagProfile derives the request's trigger, source, output and processing tags.
func buildIntentTagProfile(intent *intakemodels.IntentContract, framework string) intentTagProfile {
	text := intentText(intent)
	words := splitTagWords(intake.WithoutRefusedThings(text))
	profile := intentTagProfile{framework: framework, trigger: strings.ToLower(strings.TrimSpace(intent.Trigger.Type)),
		text: text, words: words, tags: map[string]map[string]bool{
			tagGroupTrigger: {}, tagGroupSource: {}, tagGroupOutput: {}, tagProcessing: {},
		}}
	if profile.trigger != "" {
		profile.tags[tagGroupTrigger][profile.trigger] = true
	}
	inputText := intake.WithoutRefusedThings(namedSourcesText(intent.Inputs))
	outputText := intake.WithoutRefusedThings(namedSourcesText(intent.Outputs))
	// "no email" is no output to email. The processing tags keep the whole goal, because "no repeats" is a wish.
	wantedText := intake.WithoutRefusedThings(goalText(intent))
	addDictionaryTags(profile.tags[tagGroupSource], inputText+" "+wantedText, sourceTagPhrases())
	addDictionaryTags(profile.tags[tagGroupOutput], outputText+" "+wantedText, outputTagPhrases())
	addDictionaryTags(profile.tags[tagProcessing], goalText(intent)+" "+strings.Join(intent.Constraints, " "), processingTagPhrases())
	return profile
}

// separateTexts keeps two answers apart, so that the answer "no" does not refuse the first word of the next answer.
const separateTexts = ".\n"

// goalText returns the intent goal and success criteria in lower case.
func goalText(intent *intakemodels.IntentContract) string {
	parts := []string{intent.Goal}
	for _, criterion := range intent.SuccessCriteria {
		parts = append(parts, criterion.Text, criterion.Evidence)
	}
	return strings.ToLower(strings.Join(parts, separateTexts))
}

// intentText joins every searchable piece of the intent.
func intentText(intent *intakemodels.IntentContract) string {
	parts := []string{intent.Goal, intent.RegulatedDomain, strings.Join(intent.Constraints, separateTexts)}
	for _, criterion := range intent.SuccessCriteria {
		parts = append(parts, criterion.Text, criterion.Evidence)
	}
	parts = append(parts, namedSourcesText(intent.Inputs), namedSourcesText(intent.Outputs))
	for _, assumption := range intent.Assumptions {
		parts = append(parts, assumption.Value)
	}
	return strings.ToLower(strings.Join(parts, separateTexts))
}

// namedSourcesText joins the names, values and settings of inputs or outputs.
func namedSourcesText(sources []intakemodels.NamedSource) string {
	parts := []string{}
	for _, source := range sources {
		parts = append(parts, source.Name, source.Value)
		if len(source.Settings) > 0 {
			if data, err := json.Marshal(source.Settings); err == nil {
				parts = append(parts, string(data))
			}
		}
	}
	return strings.ToLower(strings.Join(parts, separateTexts))
}

// addDictionaryTags adds tags whose phrase appears in text.
func addDictionaryTags(tags map[string]bool, text string, dictionary map[string][]string) {
	lowered := strings.ToLower(text)
	for tag, phrases := range dictionary {
		for _, phrase := range phrases {
			if strings.Contains(lowered, strings.ToLower(phrase)) {
				tags[tag] = true
				break
			}
		}
	}
}

// sourceTagPhrases names the words that tell a source tag.
func sourceTagPhrases() map[string][]string {
	return map[string][]string{
		genericValueFeed:  {tagRSS, "atom", genericValueFeed, "newsletter"},
		tagRSS:            {tagRSS, "atom", "feed"},
		genericValueSheet: {"google sheet", "google sheets", "spreadsheet", genericValueSheet},
		tokenHTTP:         {"http://", "https://", "api", "endpoint", "website"},
		tagWebhook:        {tagWebhook, "incoming call"},
		genericValueEmail: {"inbox", "gmail", "email alert", "job alert", "mailbox"},
		"helpdesk":        {"helpdesk", "support ticket", "ticket"},
		"accounting":      {"invoice", "accounting"},
		"list":            {"prospect list", "contact list", "list of"},
	}
}

// outputTagPhrases names the words that tell an output tag.
func outputTagPhrases() map[string][]string {
	return map[string][]string{
		genericValueEmail: {"email", "e-mail", "gmail", "mail me", "mail it", "send a message"},
		genericValueSheet: {"spreadsheet", "google sheet", "google sheets", genericValueSheet},
		"social":          {"twitter", "x/twitter", "tweet", "post to x", "social media"},
		"x":               {"twitter", "tweet", "post to x"},
		"queue":           {"queue", "route to", "assign to"},
		"message":         {"message", "chat"},
	}
}

// processingTagPhrases names the words that tell a processing tag.
func processingTagPhrases() map[string][]string {
	return map[string][]string{
		"dedupe":      {"dedupe", "deduplicate", "new items", "new only", "no repeats", "without repeats", "seen before"},
		"summarise":   {"summary", "summarise", "summarize", "digest", "short report", "roundup"},
		tagApproval:   {"approve", tagApproval, "let me approve", "review first"},
		"fields":      {"field", "fields", "column", "columns"},
		"classify":    {"classify", "triage", "label", "categorise", "categorize"},
		"filter":      {"filter", "only keep", "matching"},
		"enrich":      {"enrich", "look up company", "lookup company", "complete lead"},
		"condition":   {"condition", "if ", "only when"},
		"reminder":    {"remind", "reminder", "follow up", "follow-up"},
		"personalise": {"personalise", "personalize", "tailored"},
		"schedule":    {"schedule", "every hour", "daily", "weekly", "monthly", "every morning"},
	}
}

// splitTagWords splits lower-case text into letter/digit runs.
func splitTagWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(character rune) bool {
		return (character < 'a' || character > 'z') && (character < '0' || character > '9')
	})
}

// matchTemplates scores every embedded template that supports the framework.
func (service *templateMatchService) matchTemplates(
	framework string, profile intentTagProfile) ([]researchmodels.TemplateMatch, error) {
	catalogue, err := definitions.DefaultTemplateCatalogue()
	if err != nil {
		return nil, err
	}
	matches := []researchmodels.TemplateMatch{}
	for _, name := range catalogue.Names() {
		template, found := catalogue.Template(name)
		if !found || !templateSupportsFramework(template, framework) {
			continue
		}
		baseTags := newTemplateTagSet(template.Tags.Trigger, template.Tags.Source, template.Tags.Output, template.Tags.Processing,
			template.Tags.Keywords, template.Tags.Framework, template.Tags.Version)
		match := scoreTemplateCandidate(templateCandidate{ID: name, Kind: researchmodels.TemplateMatchKindTemplate,
			Title: template.Tags.Title, Framework: framework, Version: template.Tags.Version,
			Description: template.Tags.Description, BaseDesign: template.Spec}, baseTags, profile)
		if match.Strong && match.BaseDesign != nil {
			match.Facts = templateFactsForSpec(template.Spec, match.TemplateID, template.Tags.Description)
			match.Facts = append(match.Facts, topicFacts(match.TemplateID, "best practice", template.Tags.BestPractice)...)
			match.Facts = append(match.Facts, topicFacts(match.TemplateID, "failure mode", template.Tags.FailureModes)...)
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// templateSupportsFramework reports whether this template's blocks are ready for the framework.
func templateSupportsFramework(template definitions.WorkflowTemplate, framework string) bool {
	for _, supported := range template.Supported {
		if supported == framework {
			return true
		}
	}
	return false
}

// templateCandidate is the shared shape a template, recipe or workflow makes before scoring.
type templateCandidate struct {
	ID          string
	Kind        string
	Title       string
	Framework   string
	Version     string
	Description string
	BaseDesign  *designmodels.WorkflowSpec
}

// templateTagSet is one source's matching tags.
type templateTagSet struct {
	Trigger    []string
	Source     []string
	Output     []string
	Processing []string
	Keywords   []string
	Framework  string
	Version    string
}

// templateTagSet builds a tag set from raw tag lists.
func newTemplateTagSet(trigger []string, source []string, output []string, processing []string,
	keywords []string, framework string, version string) templateTagSet {
	return templateTagSet{Trigger: trigger, Source: source, Output: output, Processing: processing,
		Keywords: keywords, Framework: framework, Version: version}
}

// scoreTemplateCandidate scores one source against the intent profile and lists what differs.
func scoreTemplateCandidate(candidate templateCandidate, tags templateTagSet,
	profile intentTagProfile) researchmodels.TemplateMatch {
	match := researchmodels.TemplateMatch{SchemaVersion: researchmodels.CurrentTemplateMatchSchemaVersion,
		TemplateID: candidate.ID, Kind: candidate.Kind, Title: candidate.Title, Framework: candidate.Framework,
		Version: candidate.Version, BaseDesign: cloneSpec(candidate.BaseDesign)}
	score := 0
	if containsTag(tags.Trigger, profile.trigger) || (profile.trigger == "" && len(tags.Trigger) == 0) {
		score += templateScoreTrigger
		match.Matched = append(match.Matched, "trigger:"+profile.trigger)
	} else {
		match.Diff = append(match.Diff, fmt.Sprintf("trigger: request has %q, source has %s", profile.trigger, strings.Join(tags.Trigger, ",")))
	}
	score += addGroupMatches(&match, tagGroupSource, tags.Source, profile.tags[tagGroupSource], templateScoreSource)
	score += addGroupMatches(&match, tagGroupOutput, tags.Output, profile.tags[tagGroupOutput], templateScoreOutput)
	score += addGroupMatches(&match, tagProcessing, tags.Processing, profile.tags[tagProcessing], templateScoreProcessing)
	score += addKeywordMatches(&match, tags.Keywords, profile.words)
	score += addFrameworkAndVersionMatches(&match, tags, profile.framework)
	match.Score = score
	triggerMatch := score > 0 && (containsTag(tags.Trigger, profile.trigger) || profile.trigger == "")
	match.Strong = triggerMatch && score >= researchmodels.StrongMatchThreshold && candidate.BaseDesign != nil
	if candidate.Kind == researchmodels.TemplateMatchKindRecipe {
		match.Strong = triggerMatch && score >= researchmodels.StrongMatchThreshold
	}
	return match
}

// addGroupMatches scores one tag group and records matched and missing tags.
func addGroupMatches(match *researchmodels.TemplateMatch, group string, templateTags []string,
	intentTags map[string]bool, weight int) int {
	score := 0
	for _, tag := range templateTags {
		if containsNormalizedTag(intentTags, tag) {
			score += weight
			match.Matched = append(match.Matched, group+":"+tag)
			continue
		}
		match.Diff = append(match.Diff, fmt.Sprintf("%s: %s not in request", group, tag))
	}
	return score
}

// containsNormalizedTag reports whether the intent tag set contains the tag after lower-casing.
func containsNormalizedTag(tags map[string]bool, tag string) bool {
	for candidate := range tags {
		if strings.EqualFold(candidate, tag) {
			return true
		}
	}
	return false
}

// addKeywordMatches scores template keywords found as whole words in the intent, and lists unmatched ones.
func addKeywordMatches(match *researchmodels.TemplateMatch, keywords []string, intentWords []string) int {
	score := 0
	unmatched := []string{}
	for _, keyword := range keywords {
		keywordWords := splitTagWords(keyword)
		if len(keywordWords) > 0 && containsWordRun(intentWords, keywordWords) {
			score += templateScoreKeyword
			match.Matched = append(match.Matched, "keywords:"+keyword)
		} else {
			unmatched = append(unmatched, keyword)
		}
	}
	if len(unmatched) > 0 {
		match.Diff = append(match.Diff, "keywords not matched: "+strings.Join(unmatched, ", "))
	}
	return score
}

// addFrameworkAndVersionMatches scores compatible framework and version tags.
func addFrameworkAndVersionMatches(match *researchmodels.TemplateMatch, tags templateTagSet, framework string) int {
	score := 0
	if tags.Framework == "" || strings.EqualFold(tags.Framework, "all") || strings.EqualFold(tags.Framework, framework) {
		score += templateScoreFramework
		match.Matched = append(match.Matched, "framework:"+framework)
	} else {
		match.Diff = append(match.Diff, fmt.Sprintf("framework: source is for %s", tags.Framework))
	}
	if strings.TrimSpace(tags.Version) != "" {
		score += templateScoreVersion
		match.Matched = append(match.Matched, "version:"+tags.Version)
	}
	return score
}

// matchRecipes scores every built-in recipe using its front-matter tags.
func (service *templateMatchService) matchRecipes(framework string,
	profile intentTagProfile) ([]researchmodels.TemplateMatch, error) {
	if service.recipeRepository == nil {
		return []researchmodels.TemplateMatch{}, nil
	}
	summaries, err := service.recipeRepository.ListRecipeSummaries()
	if err != nil {
		return nil, researcherrors.NewErrLoadingResearch("recipes", err)
	}
	matches := []researchmodels.TemplateMatch{}
	for _, summary := range summaries {
		if summary.Framework != "" && !strings.EqualFold(summary.Framework, "all") && !strings.EqualFold(summary.Framework, framework) {
			continue
		}
		tags := newTemplateTagSet(summary.Trigger, summary.Source, summary.Output, summary.Processing,
			summary.Keywords, summary.Framework, summary.Version)
		candidate := templateCandidate{ID: summary.ID, Kind: researchmodels.TemplateMatchKindRecipe,
			Title: summary.Title, Framework: framework, Version: summary.Version, Description: summary.Description}
		match := scoreTemplateCandidate(candidate, tags, profile)
		if match.Strong {
			match.Facts = recipeFacts(service.recipeRepository, summary.ID)
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// recipeFacts reads the recipe's checklist and limits as template facts.
func recipeFacts(repository types.RecipeRepository, recipeID string) []researchmodels.TemplateFact {
	recipe, err := repository.FindRecipe(recipeID)
	if err != nil || recipe == nil {
		return nil
	}
	facts := []researchmodels.TemplateFact{}
	for _, line := range append(append([]string{}, recipe.Checklist...), recipe.KnownLimits...) {
		if strings.TrimSpace(line) != "" {
			facts = append(facts, researchmodels.TemplateFact{Text: strings.TrimSpace(line)})
		}
	}
	return facts
}

// matchEarlierWorkflows scores the project's own earlier workflows.
func (service *templateMatchService) matchEarlierWorkflows(
	framework string, profile intentTagProfile) ([]researchmodels.TemplateMatch, error) {
	if service.earlierRepository == nil {
		return []researchmodels.TemplateMatch{}, nil
	}
	workflows, err := service.earlierRepository.FindEarlierWorkflows()
	if err != nil {
		return nil, researcherrors.NewErrLoadingResearch("earlier workflows", err)
	}
	matches := []researchmodels.TemplateMatch{}
	for _, workflow := range workflows {
		if workflow.Spec == nil {
			continue
		}
		if workflow.Spec.Target != nil && !strings.EqualFold(workflow.Spec.Target.Framework, framework) {
			continue
		}
		tags := tagsFromWorkflowSpec(workflow.Spec)
		candidate := templateCandidate{ID: workflow.ID, Kind: researchmodels.TemplateMatchKindWorkflow,
			Title: workflow.ID, Framework: framework, Version: "", BaseDesign: workflow.Spec}
		match := scoreTemplateCandidate(candidate, tags, profile)
		if match.Strong && match.BaseDesign != nil {
			match.Facts = templateFactsForSpec(workflow.Spec, workflow.ID, "")
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// workflowBlockTag is one tag a block adds to an earlier workflow's match tags.
type workflowBlockTag struct {
	group string
	tag   string
}

// workflowBlockTags maps a block name to the tags an earlier workflow using it gets.
var workflowBlockTags = map[string][]workflowBlockTag{
	"feed.read":       {{group: tagGroupSource, tag: genericValueFeed}, {group: tagGroupSource, tag: tagRSS}},
	"http.read":       {{group: tagGroupSource, tag: tokenHTTP}},
	"trigger.webhook": {{group: tagGroupSource, tag: tagWebhook}},
	"email.send":      {{group: tagGroupOutput, tag: genericValueEmail}},
	"list.new_only":   {{group: tagProcessing, tag: "dedupe"}},
	"text.write":      {{group: tagProcessing, tag: "summarise"}},
	"approval.ask":    {{group: tagProcessing, tag: tagApproval}},
	"fields.set":      {{group: tagProcessing, tag: "fields"}},
	"list.filter":     {{group: tagProcessing, tag: "filter"}},
}

// tagsFromWorkflowSpec derives match tags from the blocks of an earlier workflow spec.
func tagsFromWorkflowSpec(spec *designmodels.WorkflowSpec) templateTagSet {
	tags := templateTagSet{Trigger: []string{strings.ToLower(spec.Trigger.Type)}}
	seen := map[string]bool{}
	keywords := []string{spec.ID}
	for _, node := range spec.Nodes {
		for _, blockTag := range workflowBlockTags[node.Block] {
			addWorkflowBlockTag(&tags, seen, blockTag)
		}
		if node.Block != "" {
			keywords = append(keywords, strings.Split(node.Block, ".")...)
		}
	}
	tags.Keywords = keywords
	tags.Framework = ""
	if spec.Target != nil {
		tags.Framework = spec.Target.Framework
	}
	return tags
}

// addWorkflowBlockTag adds one block tag to the tag list of its group.
func addWorkflowBlockTag(tags *templateTagSet, seen map[string]bool, blockTag workflowBlockTag) {
	switch blockTag.group {
	case tagGroupSource:
		addUniqueTag(&tags.Source, seen, tagGroupSource, blockTag.tag)
	case tagGroupOutput:
		addUniqueTag(&tags.Output, seen, tagGroupOutput, blockTag.tag)
	case tagProcessing:
		addUniqueTag(&tags.Processing, seen, tagProcessing, blockTag.tag)
	}
}

// addUniqueTag adds one tag to a list once.
func addUniqueTag(list *[]string, seen map[string]bool, group string, tag string) {
	key := group + ":" + tag
	if seen[key] {
		return
	}
	seen[key] = true
	*list = append(*list, tag)
}

// templateFactsForSpec lists node settings and the template description as known facts.
func templateFactsForSpec(spec *designmodels.WorkflowSpec, templateID string, description string) []researchmodels.TemplateFact {
	facts := []researchmodels.TemplateFact{}
	for _, node := range spec.Nodes {
		settings := []byte{}
		if data, err := json.Marshal(node.Settings); err == nil {
			settings = data
		}
		facts = append(facts, researchmodels.TemplateFact{NodeID: node.ID, Block: node.Block,
			Text: fmt.Sprintf("Template %s node %s (%s) uses settings %s", templateID, node.ID, node.Block, string(settings))})
	}
	if strings.TrimSpace(description) != "" {
		facts = append(facts, researchmodels.TemplateFact{Text: fmt.Sprintf("Template %s limits and checks: %s", templateID, description)})
	}
	return facts
}

// topicFacts turns templates' reviewed best-practice or failure-mode lines into known facts (S04-058).
func topicFacts(templateID string, label string, lines []string) []researchmodels.TemplateFact {
	facts := []researchmodels.TemplateFact{}
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		facts = append(facts, researchmodels.TemplateFact{Text: fmt.Sprintf("Template %s %s: %s", templateID, label, strings.TrimSpace(line))})
	}
	return facts
}

// cloneSpec copies a workflow spec through JSON so callers never share maps or slices.
func cloneSpec(spec *designmodels.WorkflowSpec) *designmodels.WorkflowSpec {
	if spec == nil {
		return nil
	}
	data, err := json.Marshal(spec)
	if err != nil {
		return nil
	}
	var copied designmodels.WorkflowSpec
	if err := json.Unmarshal(data, &copied); err != nil {
		return nil
	}
	return &copied
}

// FactsFromTemplateMatch turns template known facts into claims already checked with source template (S04 step 1).
func FactsFromTemplateMatch(match *researchmodels.TemplateMatch, checkedAt time.Time) []researchmodels.Claim {
	if match == nil || !match.Strong || len(match.Facts) == 0 {
		return []researchmodels.Claim{}
	}
	claims := []researchmodels.Claim{}
	retrieved := checkedAt.UTC().Format(ResearchDateLayout)
	for _, fact := range match.Facts {
		text := strings.TrimSpace(fact.Text)
		if text == "" {
			continue
		}
		appliesTo := []string{}
		if strings.TrimSpace(fact.NodeID) != "" {
			appliesTo = append(appliesTo, fact.NodeID)
		}
		claim := researchmodels.Claim{
			Facet: researchmodels.ClaimFacetBestPractice, Fact: text,
			Meaning: "Known from template " + match.TemplateID, Level: researchmodels.ClaimLevelShould,
			Sources: []researchmodels.ClaimSource{{
				URL: templateSourceURLPrefix + match.TemplateID, Quote: text, Retrieved: retrieved,
				Primary: true, QuoteCopied: true, Source: "template",
			}},
			Corroboration: 0, Confidence: researchmodels.ClaimConfidenceHigh, AppliesTo: appliesTo,
			Status: researchmodels.ClaimStatusQuoteChecked, CheckedAt: &checkedAt,
			SchemaVersion: researchmodels.CurrentClaimSchemaVersion,
		}
		claims = append(claims, claim)
	}
	return claims
}

// containsTag reports whether a list holds a tag case-insensitively.
func containsTag(tags []string, wanted string) bool {
	for _, tag := range tags {
		if strings.EqualFold(strings.TrimSpace(tag), strings.TrimSpace(wanted)) {
			return true
		}
	}
	return false
}

// containsWordRun reports whether run appears in words as whole consecutive words.
func containsWordRun(words []string, run []string) bool {
	if len(run) == 0 || len(words) < len(run) {
		return false
	}
	for start := 0; start+len(run) <= len(words); start++ {
		matches := true
		for offset := range run {
			if words[start+offset] != run[offset] {
				matches = false
				break
			}
		}
		if matches {
			return true
		}
	}
	return false
}
