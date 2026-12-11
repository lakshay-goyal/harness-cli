package sharedrepositories

import (
	"path/filepath"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// ForgeIndexFileName is the project index file at the project root.
const ForgeIndexFileName = "FORGE.md"

// The fixed lines of the Forge block (D13).
const (
	ForgeIndexStartMarker = "<!-- forge:index:start -->"
	ForgeIndexEndMarker   = "<!-- forge:index:end -->"
	ForgeIndexHeading     = "## Index (kept by Forge)"
)

// The pieces of one point line, "- `<path>`: <description>" (R12.7).
const (
	indexPointLineStart = "- `"
	indexPointPathEnd   = "`:"
)

// markerLineSpaces are trimmed from both ends of a line before it is compared with a marker (R12.5).
const markerLineSpaces = " \t\r\n"

// ForgeIndexRepository loads and saves FORGE.md on the project file store.
type ForgeIndexRepository interface {
	// ForgeIndexExists reports whether FORGE.md exists; a symbolic link counts as existing and is not followed (R04.9).
	ForgeIndexExists() (bool, error)
	// FindForgeIndexText returns FORGE.md's raw text; a missing file is an fs.ErrNotExist error,
	// a symbolic link is storage.ErrSymbolicLink and is never read (R04.8).
	FindForgeIndexText() (string, error)
	// FindForgeIndex returns FORGE.md split into user text and the Forge block (R12.1–R12.7, R04.8).
	FindForgeIndex() (*sharedmodels.ForgeIndex, error)
	// SaveForgeIndex renders the index and writes FORGE.md atomically (R04.1, R06.2, R12.4, R12.6).
	SaveForgeIndex(index sharedmodels.ForgeIndex) error
	// StorageLocation returns FORGE.md's path, for messages.
	StorageLocation() string
}

type forgeIndexRepository struct {
	fileStore storage.LinkCheckingFileStore
}

// NewForgeIndexRepository builds the repository on the project file store (not the forge store).
// It wraps the store once with storage.AsLinkCheckingFileStore (R04.12).
func NewForgeIndexRepository(projectFileStore storage.FileStore) ForgeIndexRepository {
	return &forgeIndexRepository{fileStore: storage.AsLinkCheckingFileStore(projectFileStore)}
}

// ForgeIndexExists reports whether FORGE.md is there. A symbolic link, even one whose target is missing,
// counts as there and is not followed, so forge init keeps it untouched (D42).
func (repository *forgeIndexRepository) ForgeIndexExists() (bool, error) {
	isLink, err := repository.fileStore.IsSymbolicLink(ForgeIndexFileName)
	if err != nil {
		return false, err
	}
	if isLink {
		return true, nil
	}

	exists, err := repository.fileStore.FileExists(ForgeIndexFileName)
	if err != nil {
		return false, err
	}
	return exists, nil
}

// FindForgeIndexText returns FORGE.md's bytes unchanged. A symbolic link is refused before any read (D28).
func (repository *forgeIndexRepository) FindForgeIndexText() (string, error) {
	isLink, err := repository.fileStore.IsSymbolicLink(ForgeIndexFileName)
	if err != nil {
		return "", err
	}
	if isLink {
		return "", storage.ErrSymbolicLink
	}

	data, err := repository.fileStore.ReadFile(ForgeIndexFileName)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// FindForgeIndex reads FORGE.md and splits it into the user's text and Forge's block.
func (repository *forgeIndexRepository) FindForgeIndex() (*sharedmodels.ForgeIndex, error) {
	text, err := repository.FindForgeIndexText()
	if err != nil {
		return nil, err
	}

	index := splitForgeIndexText(text)
	return &index, nil
}

// SaveForgeIndex renders the index and writes FORGE.md with one atomic WriteFile.
// A symbolic link at FORGE.md is replaced by a regular file; its target is not touched (R04.10).
func (repository *forgeIndexRepository) SaveForgeIndex(index sharedmodels.ForgeIndex) error {
	return repository.fileStore.WriteFile(ForgeIndexFileName, []byte(renderForgeIndexText(index)))
}

// StorageLocation returns the full path of FORGE.md.
func (repository *forgeIndexRepository) StorageLocation() string {
	return filepath.Join(repository.fileStore.RootDirectory(), ForgeIndexFileName)
}

// splitForgeIndexText splits the text into the user's text and Forge's block. Text without a block is all
// user text. SplitAfter keeps every line break, so joining the lines gives back the exact bytes.
func splitForgeIndexText(text string) sharedmodels.ForgeIndex {
	lines := strings.SplitAfter(text, "\n")

	startLine, endLine, found := findForgeBlockLines(lines)
	if !found {
		return sharedmodels.ForgeIndex{TextBeforeBlock: text, Points: []sharedmodels.ForgeIndexPoint{}}
	}

	return sharedmodels.ForgeIndex{
		TextBeforeBlock: strings.Join(lines[:startLine], ""),
		HasForgeBlock:   true,
		Points:          collectIndexPoints(lines[startLine+1 : endLine]),
		TextAfterBlock:  strings.Join(lines[endLine+1:], ""),
	}
}

// findForgeBlockLines finds the last start-marker line that has an end-marker line below it, and the first
// end-marker line below that start (R12.5). It walks up from the bottom, remembering the nearest end marker.
func findForgeBlockLines(lines []string) (startLine int, endLine int, found bool) {
	nearestEndLine := -1
	for lineIndex := len(lines) - 1; lineIndex >= 0; lineIndex-- {
		if isForgeMarkerLine(lines[lineIndex], ForgeIndexEndMarker) {
			nearestEndLine = lineIndex
		} else if nearestEndLine >= 0 && isForgeMarkerLine(lines[lineIndex], ForgeIndexStartMarker) {
			return lineIndex, nearestEndLine, true
		}
	}
	return 0, 0, false
}

// isForgeMarkerLine reports whether the line, without surrounding spaces, tabs and line breaks, is the marker.
func isForgeMarkerLine(line string, marker string) bool {
	return strings.Trim(line, markerLineSpaces) == marker
}

// collectIndexPoints keeps the point lines of the block in order. Any other line is dropped, and a path
// already seen is dropped too, so the first line for a path wins (R12.2).
func collectIndexPoints(blockLines []string) []sharedmodels.ForgeIndexPoint {
	points := []sharedmodels.ForgeIndexPoint{}
	seenPaths := map[string]bool{}
	for _, line := range blockLines {
		point, isPoint := parseIndexPointLine(line)
		if !isPoint || seenPaths[point.Path] {
			continue
		}
		seenPaths[point.Path] = true
		points = append(points, point)
	}
	return points
}

// parseIndexPointLine reads one "- `<path>`: <description>" line (R12.7). The path is the text between the
// first backtick and the first "`:" and must not be empty; the description is the rest, trimmed.
func parseIndexPointLine(line string) (sharedmodels.ForgeIndexPoint, bool) {
	trimmedLine := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmedLine, indexPointLineStart) {
		return sharedmodels.ForgeIndexPoint{}, false
	}

	pathAndDescription := strings.TrimPrefix(trimmedLine, indexPointLineStart)
	pathLength := strings.Index(pathAndDescription, indexPointPathEnd)
	if pathLength <= 0 {
		return sharedmodels.ForgeIndexPoint{}, false
	}

	return sharedmodels.ForgeIndexPoint{
		Path:        pathAndDescription[:pathLength],
		Description: strings.TrimSpace(pathAndDescription[pathLength+len(indexPointPathEnd):]),
	}, true
}

// renderForgeIndexText gives the whole file: the user's text, the separator R12.4 asks for, the block, and the
// text after the block unchanged.
func renderForgeIndexText(index sharedmodels.ForgeIndex) string {
	var text strings.Builder
	text.WriteString(textBeforeTheBlock(index))
	text.WriteString(renderForgeBlock(index.Points))
	text.WriteString(index.TextAfterBlock)
	return text.String()
}

// textBeforeTheBlock returns the user's text above the block, with a missing final line break added and, for a
// file that had no block yet, one blank line unless the text already ends in one (R12.4).
func textBeforeTheBlock(index sharedmodels.ForgeIndex) string {
	text := index.TextBeforeBlock
	if text == "" {
		return ""
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if index.HasForgeBlock || endsInABlankLine(text) {
		return text
	}
	return text + "\n"
}

// endsInABlankLine reports whether text, which ends in "\n", already ends in an empty line.
func endsInABlankLine(text string) bool {
	return text == "\n" || strings.HasSuffix(text, "\n\n") || strings.HasSuffix(text, "\n\r\n")
}

// renderForgeBlock writes the markers, the heading and one line per point, each ending in "\n" (R06.2).
func renderForgeBlock(points []sharedmodels.ForgeIndexPoint) string {
	var block strings.Builder
	block.WriteString(ForgeIndexStartMarker + "\n")
	block.WriteString(ForgeIndexHeading + "\n")
	for _, point := range points {
		pointLine := indexPointLineStart + withoutLineBreaks(point.Path) + indexPointPathEnd + " " + withoutLineBreaks(point.Description)
		block.WriteString(pointLine + "\n")
	}
	block.WriteString(ForgeIndexEndMarker + "\n")
	return block.String()
}

// withoutLineBreaks writes every "\r" and "\n" as one space, so a point always stays on one line (R12.6).
func withoutLineBreaks(text string) string {
	withoutReturns := strings.ReplaceAll(text, "\r", " ")
	return strings.ReplaceAll(withoutReturns, "\n", " ")
}
