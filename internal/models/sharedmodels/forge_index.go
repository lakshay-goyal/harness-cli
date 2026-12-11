package sharedmodels

// ForgeIndexWritten and ForgeIndexKept are the values of ForgeIndexWriteResult.Status.
const (
	ForgeIndexWritten = "written"
	ForgeIndexKept    = "kept"
)

// ForgeIndexPoint is one index line of FORGE.md: a path seen from the project root and what it holds.
type ForgeIndexPoint struct {
	Path        string
	Description string
}

// ForgeIndex is FORGE.md split into the user's text and Forge's block.
type ForgeIndex struct {
	TextBeforeBlock string // every byte above the start-marker line, kept as is
	HasForgeBlock   bool   // true when the file held a Forge block
	Points          []ForgeIndexPoint
	TextAfterBlock  string // every byte below the end-marker line, kept as is
}

// ForgeIndexWriteResult says what CreateForgeIndex did with FORGE.md (filled by S03).
type ForgeIndexWriteResult struct {
	Status    string // ForgeIndexWritten | ForgeIndexKept
	Path      string
	LineCount int
}
