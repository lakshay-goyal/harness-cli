package benchdtos

// BenchContributionDTO is what `forge bench contribute` shows: where the draft is, its files, the anonymizer
// counts and the review notes.
type BenchContributionDTO struct {
	TaskID        string                      `json:"task_id"`
	Folder        string                      `json:"folder"`
	Files         []string                    `json:"files"` // the draft files, contribution.json last
	Anonymization []BenchContributionCountDTO `json:"anonymization"`
	ReviewNotes   []string                    `json:"review_notes"`
}

// BenchContributionCountDTO is how many replacements one anonymizer rule made.
type BenchContributionCountDTO struct {
	Rule  string `json:"rule"`
	Count int    `json:"count"`
}
