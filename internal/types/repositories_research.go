package types

import (
	"harness_cli/internal/models/researchmodels"
)

// FacetProgressRepository saves and loads research/facets.json and the staged facet outputs.
type FacetProgressRepository interface {
	FindFacetProgress() (*researchmodels.FacetProgress, error)         // fs.ErrNotExist when missing
	SaveFacetProgress(progress *researchmodels.FacetProgress) error    // json.MarshalIndent + atomic WriteFile
	FindFacetOutput(facet string) (*researchmodels.FacetOutput, error) // fs.ErrNotExist when missing
	SaveFacetOutput(output *researchmodels.FacetOutput) error          // <FacetOutputDirectory>/<facet>.json
	DeleteFacetProgress() error                                        // facets.json + every file ListFiles finds in FacetOutputDirectory
}

// ResearchRepository saves and loads the research artifacts in .forge/research/.
type ResearchRepository interface {
	AppendClaims(claims []researchmodels.Claim) error
	FindClaims() ([]researchmodels.Claim, error)
	ReplaceClaims(claims []researchmodels.Claim) error
	SaveReference(reference *researchmodels.ReferenceWorkflow) error
	FindReference() (*researchmodels.ReferenceWorkflow, error)
	SaveGaps(gapList *researchmodels.GapList) error
	FindGaps() (*researchmodels.GapList, error)
	SaveBrief(markdown []byte) error
	SaveTemplateMatch(match *researchmodels.TemplateMatch) error
	FindTemplateMatch() (*researchmodels.TemplateMatch, error)
}

// EarlierWorkflowRepository loads the project's own earlier workflows for template matching (S04 step 1).
type EarlierWorkflowRepository interface {
	FindEarlierWorkflows() ([]researchmodels.EarlierWorkflow, error)
}

// SharedResearchCacheRepository saves and loads answers in ~/.forge/cache/research/<target>-<version>/<hash>.json.
// It stores only public platform facts: source, quote and date, never project data (S04 step 6).
type SharedResearchCacheRepository interface {
	FindSharedAnswer(framework string, version string, questionHash string) (*researchmodels.SharedResearchAnswer, error)
	SaveSharedAnswer(framework string, version string, questionHash string, answer *researchmodels.SharedResearchAnswer) error
}

// PageCacheMetadata is the optional title, extractor and heading links saved beside a cached page.
type PageCacheMetadata struct {
	Title        string        `json:"title,omitempty"`
	Extractor    string        `json:"extractor,omitempty"`
	HeadingLinks []HeadingLink `json:"heading_links,omitempty"`
}

// PageCacheRepository loads and saves extracted page text, metadata and the URL each page was finally fetched from.
// Nothing else.
type PageCacheRepository interface {
	// FindPageText returns the cached text. The error matches fs.ErrNotExist when the page is not cached.
	FindPageText(pageURL string) (string, error)
	// SavePageText caches the text of one page, replacing any older copy.
	SavePageText(pageURL string, text string) error
	// FindPageFinalURL returns the URL the cached page was finally fetched from. The error matches
	// fs.ErrNotExist when none was saved.
	FindPageFinalURL(pageURL string) (string, error)
	// SavePageFinalURL records the URL the page was finally fetched from, after redirects, beside its text.
	SavePageFinalURL(pageURL string, finalURL string) error
	// FindPageMetadata returns the saved title, extractor and heading links; found is false when none was saved.
	FindPageMetadata(pageURL string) (PageCacheMetadata, bool, error)
	// SavePageMetadata writes the bounded, redacted metadata beside the cached page text.
	SavePageMetadata(pageURL string, metadata PageCacheMetadata) error
}

// ResearchAnswerRepository saves and loads the focused researcher's answer JSON lines and unanswered list.
type ResearchAnswerRepository interface {
	// FindAnswers reads research/answers.jsonl of this run or the newest earlier one; a missing file returns an empty list.
	FindAnswers() ([]researchmodels.ResearchAnswer, error)
	// AppendAnswer appends one answer immediately, so a stop never loses finished answers.
	AppendAnswer(answer researchmodels.ResearchAnswer) error
	// FindUnanswered reads research/unanswered.json of this run or the newest earlier one; a missing file returns an empty list.
	FindUnanswered() ([]researchmodels.ResearchAnswer, error)
	// SaveUnanswered replaces research/unanswered.json with the unknown items for design.
	SaveUnanswered(answers []researchmodels.ResearchAnswer) error
	// ClearAnswers deletes answers.jsonl and unanswered.json of every run so the next run starts from scratch.
	ClearAnswers() error
}
