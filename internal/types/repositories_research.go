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
}

// PageCacheRepository loads and saves extracted page text and the URL each page was finally fetched from.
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
}

// ResearchAnswerRepository saves and loads the focused researcher's answer JSON lines and unanswered list.
type ResearchAnswerRepository interface {
	// FindAnswers reads research/answers.jsonl; a missing file returns an empty list.
	FindAnswers() ([]researchmodels.ResearchAnswer, error)
	// AppendAnswer appends one answer immediately, so a stop never loses finished answers.
	AppendAnswer(answer researchmodels.ResearchAnswer) error
	// FindUnanswered reads research/unanswered.json; a missing file returns an empty list.
	FindUnanswered() ([]researchmodels.ResearchAnswer, error)
	// SaveUnanswered replaces research/unanswered.json with the unknown items for design.
	SaveUnanswered(answers []researchmodels.ResearchAnswer) error
}
