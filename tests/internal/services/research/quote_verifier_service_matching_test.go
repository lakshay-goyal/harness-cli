package research_test

import (
	"math"
	"strings"
	"testing"

	research "harness_cli/internal/services/research"
)

// T15
func TestNormalizeForMatchingFoldsTypography(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{"curly double quotes and em dash", "“Bulk senders” — must", "\"bulk senders\" - must"},
		{"curly single quotes", "It’s ‘quoted’ ‚low‛ ′", "it's 'quoted' 'low' '"},
		{"other double quotes", "„low“ ‟high” ″", "\"low\" \"high\" \""},
		{"every dash", "a‐b‑c‒d–e—f―g−h", "a-b-c-d-e-f-g-h"},
		{"ellipsis", "wait…", "wait..."},
		{"unicode spaces", "non\u00a0breaking\u2007figure\u202fnarrow\u2003em", "non breaking figure narrow em"},
		{"zero-width characters removed", "zero\u200bwidth\u200c\u200d\u2060\ufeff joined", "zerowidth joined"},
		{"soft hyphen removed", "soft\u00adhyphen", "softhyphen"},
		{"case and whitespace runs", "  MiXeD   Case\t\nRuns  ", "mixed case runs"},
		{"non-Latin text is kept", "数据 \U0001F680 Data", "数据 \U0001F680 data"},
		{"empty", "", ""},
		{"only invisible characters", "\u200b\u00a0\u00ad ", ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalized := research.NormalizeForMatching(testCase.text)

			if normalized != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, normalized)
			}
		})
	}
}

// quoteMatchingPage is a page with 14 tokens used by the fuzzy cases of T16.
const quoteMatchingPage = "the quick brown fox jumps over the lazy dog near the river bank today"

// T16
func TestFindQuoteMatchesExactlyThenFuzzily(t *testing.T) {
	testCases := []struct {
		name            string
		page            string
		quote           string
		expectedFound   bool
		expectedScore   float64
		expectedMatched string // normalizedPage[start:end] when found
	}{
		{
			"typography folded on both sides",
			"Google says: “Bulk senders” — must support one-click unsubscribe.",
			"\"bulk\u00a0senders\" - must\u200b support",
			true, 1, "\"bulk senders\" - must support",
		},
		{"plain exact", "alpha beta gamma delta", "beta gamma", true, 1, "beta gamma"},
		{"ellipsis segments in order", "alpha beta gamma delta epsilon zeta eta theta", "alpha beta ... epsilon zeta", true, 1, "alpha beta gamma delta epsilon zeta"},
		{"bracketed ellipsis", "alpha beta gamma delta epsilon zeta eta theta", "alpha beta [...] epsilon zeta", true, 1, "alpha beta gamma delta epsilon zeta"},
		{"unicode ellipsis", "alpha beta gamma delta epsilon zeta eta theta", "alpha beta … epsilon zeta", true, 1, "alpha beta gamma delta epsilon zeta"},
		{"segments out of order", "alpha beta gamma delta epsilon zeta eta theta", "epsilon zeta ... alpha beta", true, 1, "alpha beta gamma delta epsilon zeta"},
		{"second segment only before the first", "one two three four five six", "four five ... one two", true, 1, "one two three four five"},
		{
			"twelve tokens with one word changed",
			quoteMatchingPage,
			"the quick brown fox leaps over the lazy dog near the river",
			true, 11.0 / 12.0, "the quick brown fox jumps over the lazy dog near the river",
		},
		{
			"ten tokens with one word changed is exactly 0.90",
			quoteMatchingPage,
			"quick brown fox jumps over the lazy cat near the",
			true, 0.9, "quick brown fox jumps over the lazy dog near the",
		},
		{"twelve tokens with two words changed", quoteMatchingPage, "the quick red fox leaps over the lazy dog near the river", false, 0, ""},
		{"six tokens with one word changed are exact only", "senders must support one click unsubscribe", "senders must support one tap unsubscribe", false, 0, ""},
		{"seven tokens with one word changed are exact only", quoteMatchingPage, "quick brown fox leaps over the lazy", false, 0, ""},
		{
			"offsets after multibyte text",
			"数据 \U0001F680 İstanbul straße then bulk senders must comply",
			"bulk senders must comply",
			true, 1, "bulk senders must comply",
		},
		{"only an ellipsis is never found", "alpha beta ... gamma", "...", false, 0, ""},
		{"empty quote is never found", "alpha beta", "", false, 0, ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			normalizedPage := research.NormalizeForMatching(testCase.page)
			normalizedQuote := research.NormalizeForMatching(testCase.quote)

			found, score, start, end := research.FindQuote(normalizedPage, normalizedQuote)

			if found != testCase.expectedFound {
				t.Fatalf("expected found=%v, got %v (score %v)", testCase.expectedFound, found, score)
			}
			if math.Abs(score-testCase.expectedScore) > 1e-9 {
				t.Errorf("expected score %v, got %v", testCase.expectedScore, score)
			}
			if !found {
				return
			}
			if start < 0 || end > len(normalizedPage) || start > end {
				t.Fatalf("offsets %d..%d are outside the page of %d bytes", start, end, len(normalizedPage))
			}
			if matched := normalizedPage[start:end]; matched != testCase.expectedMatched {
				t.Errorf("expected the match %q, got %q", testCase.expectedMatched, matched)
			}
		})
	}
}

// TestFindQuoteHandlesALongPageWithoutAMatch backs T16: a fuzzy miss on a large page still returns not found.
func TestFindQuoteHandlesALongPageWithoutAMatch(t *testing.T) {
	normalizedPage := strings.Repeat("filler words repeat across the page body ", 20000)
	normalizedQuote := research.NormalizeForMatching("the quick brown fox jumps over the lazy dog near the river")

	found, score, _, _ := research.FindQuote(normalizedPage, normalizedQuote)

	if found || score != 0 {
		t.Errorf("expected no match with score 0, got found=%v score=%v", found, score)
	}
}
