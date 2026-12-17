package research

import (
	"strings"
	"unicode"
)

// Quote matching limits (spec S31 §4.2, §4.6; feature 012 slice 13).
const (
	fuzzyMatchThreshold         = 0.90
	minimumFuzzySegmentTokens   = 4 // parts under 4 words must match exactly
	maximumFuzzyCandidates      = 50
	quoteEllipsis               = "..."
	quoteBracketedEllipsis      = "[...]"
	quoteMatchingTokenSeparator = " "
)

// NormalizeForMatching folds typography so a quote and a page compare fairly (§4.6): typographic quotes,
// dashes and the ellipsis become ASCII, every space becomes a plain space, invisible characters are removed,
// the text is lower-cased, and whitespace runs collapse to one space.
func NormalizeForMatching(text string) string {
	var folded strings.Builder
	for _, character := range text {
		folded.WriteString(foldQuoteTypography(character))
	}
	words := strings.Fields(strings.ToLower(folded.String()))
	return strings.Join(words, quoteMatchingTokenSeparator)
}

// foldQuoteTypography returns the plain-ASCII form of one character, or "" for an invisible one.
func foldQuoteTypography(character rune) string {
	switch character {
	case '\u2018', '\u2019', '\u201A', '\u201B', '\u2032':
		return "'"
	case '\u201C', '\u201D', '\u201E', '\u201F', '\u2033':
		return "\""
	case '\u2010', '\u2011', '\u2012', '\u2013', '\u2014', '\u2015', '\u2212':
		return "-"
	case '\u2026':
		return quoteEllipsis
	case '\u200B', '\u200C', '\u200D', '\u2060', '\uFEFF', '\u00AD':
		return ""
	case '\u00A0', '\u2007', '\u202F':
		return " "
	}
	if unicode.IsSpace(character) {
		return " "
	}
	return string(character)
}

// FindQuote looks for a normalised quote in a normalised page (§4.6, slice 13). The quote is split on "..."
// into parts that may appear in any order, but every part must be on this page. A part under 4 words must match
// exactly; a longer part may also match fuzzily with a similarity of at least 0.90. The quote's score is its
// lowest part score; start and end are the byte offsets from the earliest part's start to the latest part's end.
func FindQuote(normalizedPage string, normalizedQuote string) (found bool, score float64, start int, end int) {
	segments := quoteSegments(normalizedQuote)
	if len(segments) == 0 {
		return false, 0, 0, 0
	}
	lowestScore := 1.0
	matchStart := len(normalizedPage) + 1
	matchEnd := 0
	for _, segment := range segments {
		segmentFound, segmentScore, segmentStart, segmentEnd := findQuoteSegment(normalizedPage, 0, segment)
		if !segmentFound {
			return false, 0, 0, 0
		}
		lowestScore = min(lowestScore, segmentScore)
		matchStart = min(matchStart, segmentStart)
		matchEnd = max(matchEnd, segmentEnd)
	}
	return true, lowestScore, matchStart, matchEnd
}

// quoteSegments splits a normalised quote on "..." (and "[...]") into trimmed, non-empty segments.
func quoteSegments(normalizedQuote string) []string {
	withPlainEllipses := strings.ReplaceAll(normalizedQuote, quoteBracketedEllipsis, quoteEllipsis)
	segments := []string{}
	for _, segment := range strings.Split(withPlainEllipses, quoteEllipsis) {
		trimmedSegment := strings.TrimSpace(segment)
		if trimmedSegment != "" {
			segments = append(segments, trimmedSegment)
		}
	}
	return segments
}

// quoteTokenCount counts the tokens of a normalised quote; ellipsis markers are not tokens.
func quoteTokenCount(normalizedQuote string) int {
	count := 0
	for _, segment := range quoteSegments(normalizedQuote) {
		count += len(strings.Fields(segment))
	}
	return count
}

// findQuoteSegment finds one segment in the page from byte searchFrom on: exactly first, then fuzzily when the
// segment is long enough.
func findQuoteSegment(normalizedPage string, searchFrom int, segment string) (bool, float64, int, int) {
	exactIndex := strings.Index(normalizedPage[searchFrom:], segment)
	if exactIndex >= 0 {
		segmentStart := searchFrom + exactIndex
		return true, 1, segmentStart, segmentStart + len(segment)
	}
	segmentTokens := strings.Fields(segment)
	if len(segmentTokens) < minimumFuzzySegmentTokens {
		return false, 0, 0, 0
	}
	return findQuoteSegmentFuzzily(quotePageTokensFrom(normalizedPage, searchFrom), segmentTokens)
}

// quotePageToken is one word of the page and where it sits, in bytes.
type quotePageToken struct {
	text  string
	start int
	end   int
}

// quotePageTokensFrom splits the page into space-separated tokens from byte searchFrom on.
func quotePageTokensFrom(normalizedPage string, searchFrom int) []quotePageToken {
	tokens := []quotePageToken{}
	tokenStart := searchFrom
	for index := searchFrom; index <= len(normalizedPage); index++ {
		atTokenEnd := index == len(normalizedPage) || normalizedPage[index] == ' '
		if !atTokenEnd {
			continue
		}
		if index > tokenStart {
			tokens = append(tokens, quotePageToken{text: normalizedPage[tokenStart:index], start: tokenStart, end: index})
		}
		tokenStart = index + 1
	}
	return tokens
}

// findQuoteSegmentFuzzily slides a window of exactly len(segmentTokens) page tokens. Windows that share at least 90%
// of the segment's tokens (as a multiset) are candidates; the first 50 are scored by token edit distance and the
// first with a similarity of at least 0.90 matches.
func findQuoteSegmentFuzzily(pageTokens []quotePageToken, segmentTokens []string) (bool, float64, int, int) {
	windowSize := len(segmentTokens)
	candidateStarts := overlappingQuoteWindowStarts(pageTokens, segmentTokens)
	for _, windowStart := range candidateStarts {
		window := pageTokens[windowStart : windowStart+windowSize]
		distance := quoteTokenEditDistance(segmentTokens, quotePageTokenTexts(window))
		similarity := float64(windowSize-distance) / float64(windowSize)
		if similarity < fuzzyMatchThreshold {
			continue
		}
		return true, similarity, window[0].start, window[windowSize-1].end
	}
	return false, 0, 0, 0
}

// overlappingQuoteWindowStarts returns the first window positions (at most maximumFuzzyCandidates) whose token
// multiset overlap with the segment is at least fuzzyMatchThreshold of the segment's length. The overlap is
// kept up to date as the window slides, so a long page costs one pass.
func overlappingQuoteWindowStarts(pageTokens []quotePageToken, segmentTokens []string) []int {
	windowSize := len(segmentTokens)
	segmentCounts := map[string]int{}
	for _, token := range segmentTokens {
		segmentCounts[token]++
	}
	windowCounts := map[string]int{}
	overlap := 0
	starts := []int{}
	for index, token := range pageTokens {
		overlap += addQuoteWindowToken(windowCounts, segmentCounts, token.text)
		if index >= windowSize {
			overlap -= removeQuoteWindowToken(windowCounts, segmentCounts, pageTokens[index-windowSize].text)
		}
		windowIsFull := index >= windowSize-1
		if windowIsFull && float64(overlap)/float64(windowSize) >= fuzzyMatchThreshold {
			starts = append(starts, index-windowSize+1)
		}
		if len(starts) == maximumFuzzyCandidates {
			break
		}
	}
	return starts
}

// addQuoteWindowToken counts a token into the window and returns 1 when it raised the overlap.
func addQuoteWindowToken(windowCounts map[string]int, segmentCounts map[string]int, token string) int {
	raisedOverlap := windowCounts[token] < segmentCounts[token]
	windowCounts[token]++
	if raisedOverlap {
		return 1
	}
	return 0
}

// removeQuoteWindowToken counts a token out of the window and returns 1 when it lowered the overlap.
func removeQuoteWindowToken(windowCounts map[string]int, segmentCounts map[string]int, token string) int {
	windowCounts[token]--
	if windowCounts[token] < segmentCounts[token] {
		return 1
	}
	return 0
}

// quotePageTokenTexts returns the words of some page tokens.
func quotePageTokenTexts(tokens []quotePageToken) []string {
	texts := []string{}
	for _, token := range tokens {
		texts = append(texts, token.text)
	}
	return texts
}

// quoteTokenEditDistance is the Levenshtein distance between two token lists (one token = one edit unit).
func quoteTokenEditDistance(first []string, second []string) int {
	previousRow := make([]int, len(second)+1)
	for column := range previousRow {
		previousRow[column] = column
	}
	for row := 1; row <= len(first); row++ {
		currentRow := make([]int, len(second)+1)
		currentRow[0] = row
		for column := 1; column <= len(second); column++ {
			substitutionCost := 1
			if first[row-1] == second[column-1] {
				substitutionCost = 0
			}
			currentRow[column] = min(previousRow[column]+1, currentRow[column-1]+1, previousRow[column-1]+substitutionCost)
		}
		previousRow = currentRow
	}
	return previousRow[len(second)]
}
