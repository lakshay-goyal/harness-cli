package bench_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	bench "harness_cli/internal/services/bench"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// anonymizerTestAnthropicKey is an Anthropic-shaped test key, built by concatenation so no scanner flags this file.
var anonymizerTestAnthropicKey = "sk-ant-" + "a1B2a1B2a1B2a1B2a1B2a1B2"

// anonymizerTestExampleInput is the S76 §4.3 example input.
var anonymizerTestExampleInput = "Jane Doe wants posts from google_sheets://Jane Doe/Content Q1; ping jane.doe@example.com or +44 20 7946 0958, key=" +
	anonymizerTestAnthropicKey + ", see https://bot:pw12345678@hooks.example.com/services/T0/B0?token=x. Run run-20261128T130000-a1b2c3 on 2026-11-28 13:00."

// anonymizerTestExampleOutput is the S76 §4.3 example output.
const anonymizerTestExampleOutput = "[PERSONAL] wants posts from [PERSONAL]; ping [EMAIL] or [PHONE], key=[REDACTED], see https://hooks.example.com/[URL] Run run-20261128T130000-a1b2c3 on 2026-11-28 13:00."

// anonymizerTestExampleTerms are the known terms of the §4.3 example.
var anonymizerTestExampleTerms = []string{"Jane Doe", "google_sheets://Jane Doe/Content Q1"}

// anonymizerTestNew builds an anonymizer with the default scanner over the given redact terms.
func anonymizerTestNew(t *testing.T, terms ...string) *bench.Anonymizer {
	t.Helper()
	anonymizer, err := bench.NewAnonymizer(nil, bench.CollectKnownTerms(nil, "", terms))
	if err != nil {
		t.Fatalf("NewAnonymizer failed: %v", err)
	}
	return anonymizer
}

// anonymizerTestCounts lists the five rules in rule order with the given counts (missing rules count 0).
func anonymizerTestCounts(countsByRule map[string]int) []benchmodels.AnonymizationCount {
	counts := []benchmodels.AnonymizationCount{}
	for _, rule := range []string{benchmodels.AnonymizerRuleSecret, benchmodels.AnonymizerRuleKnownTerm, benchmodels.AnonymizerRuleURL, benchmodels.AnonymizerRuleEmail, benchmodels.AnonymizerRulePhone} {
		counts = append(counts, benchmodels.AnonymizationCount{Rule: rule, Count: countsByRule[rule]})
	}
	return counts
}

// anonymizerTestCase is one text, the known terms it is anonymized with, and what must come out.
type anonymizerTestCase struct {
	name           string
	terms          []string
	input          string
	expectedOutput string
	expectedCounts map[string]int
}

// anonymizerTestRun anonymizes each case once with a new anonymizer and checks the text and every count.
func anonymizerTestRun(t *testing.T, testCases []anonymizerTestCase) {
	t.Helper()
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			anonymizer := anonymizerTestNew(t, testCase.terms...)

			output := anonymizer.AnonymizeText(testCase.input)

			if output != testCase.expectedOutput {
				t.Errorf("expected\n%q\ngot\n%q", testCase.expectedOutput, output)
			}
			if !reflect.DeepEqual(anonymizer.Counts(), anonymizerTestCounts(testCase.expectedCounts)) {
				t.Errorf("expected counts %v, got %v", anonymizerTestCounts(testCase.expectedCounts), anonymizer.Counts())
			}
		})
	}
}

// T06 (R09, E33, E34, E36): each rule replaces what it matches, in the order secret, known term, URL, email, phone.
func TestAnonymizeTextAppliesEachRule(t *testing.T) {
	anonymizerTestRun(t, []anonymizerTestCase{
		{"secret", nil, "key=" + anonymizerTestAnthropicKey, "key=[REDACTED]", map[string]int{"secret": 1}},
		{"known term in any letter case", []string{"Jane Doe"}, "Jane Doe and JANE DOE wrote", "[PERSONAL] and [PERSONAL] wrote", map[string]int{"known_term": 2}},
		{"url keeps scheme and host", nil, "see https://example.com/a/b?x=1 now", "see https://example.com/[URL] now", map[string]int{"url": 1}},
		{"email", nil, "mail jane@example.com today", "mail [EMAIL] today", map[string]int{"email": 1}},
		{"international phone", nil, "call +44 20 7946 0958", "call [PHONE]", map[string]int{"phone": 1}},
		{"phone with brackets", nil, "call (020) 7946 0958", "call [PHONE]", map[string]int{"phone": 1}},
		{"phone with dashes", nil, "call +1-202-555-0143", "call [PHONE]", map[string]int{"phone": 1}},
		{"phone with dots", nil, "call 020.7946.0958", "call [PHONE]", map[string]int{"phone": 1}},
		{"the §4.3 example", anonymizerTestExampleTerms, anonymizerTestExampleInput, anonymizerTestExampleOutput,
			map[string]int{"secret": 2, "known_term": 2, "url": 1, "email": 1, "phone": 1}},
		{"email inside a url goes with the url tail", nil, "open https://x.com/u?mail=a@b.co", "open https://x.com/[URL]", map[string]int{"url": 1}},
		{"unicode text stays", nil, "Publier mon calendrier à 9h", "Publier mon calendrier à 9h", nil},
		{"unicode known term in any case", []string{"Zoë"}, "ZOË und zoë", "[PERSONAL] und [PERSONAL]", map[string]int{"known_term": 2}},
		{"home directory with a space is one term", []string{"/Users/Jane Doe"}, "logs in /Users/Jane Doe/forge", "logs in [PERSONAL]/forge", map[string]int{"known_term": 1}},
	})
}

// T07 (R11, E30, E31): anonymizing twice changes nothing and counts nothing more; markers are never rewritten,
// even by known terms that are part of a marker word (Sonal in PERSONAL, red in REDACTED).
func TestAnonymizeTextIsIdempotentAndKeepsMarkers(t *testing.T) {
	markerText := "[REDACTED] [EMAIL] [PHONE] [PERSONAL] https://h/[URL]"
	testCases := []struct {
		name           string
		terms          []string
		input          string
		expectedOutput string
	}{
		{"markers alone", []string{"Sonal", "red"}, markerText, markerText},
		{"terms inside marker words", []string{"Sonal", "red"}, "Sonal is red", "[PERSONAL] is [PERSONAL]"},
		{"terms next to markers", []string{"Sonal", "red"}, "red[REDACTED]Sonal[PERSONAL]", "[PERSONAL][REDACTED][PERSONAL][PERSONAL]"},
		{"the §4.3 example", anonymizerTestExampleTerms, anonymizerTestExampleInput, anonymizerTestExampleOutput},
		{"known term after a credential key", []string{"Fluffy"}, "token: Fluffy", "token: [PERSONAL]"},
		{"known term with a space after a credential key", []string{"Jane Doe"}, "password=Jane Doe", "password=[PERSONAL]"},
		{"known term glued to text after a credential key", []string{"acme"}, "api_key: acmeX", "api_key: [PERSONAL]X"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			anonymizer := anonymizerTestNew(t, testCase.terms...)

			firstPass := anonymizer.AnonymizeText(testCase.input)
			countsAfterFirstPass := anonymizer.Counts()
			secondPass := anonymizer.AnonymizeText(firstPass)

			if firstPass != testCase.expectedOutput {
				t.Errorf("expected first pass %q, got %q", testCase.expectedOutput, firstPass)
			}
			if secondPass != firstPass {
				t.Errorf("expected the second pass to change nothing, got %q", secondPass)
			}
			if !reflect.DeepEqual(anonymizer.Counts(), countsAfterFirstPass) {
				t.Errorf("expected the second pass to count 0, counts went from %v to %v", countsAfterFirstPass, anonymizer.Counts())
			}
		})
	}

	t.Run("markers alone count nothing", func(t *testing.T) {
		anonymizer := anonymizerTestNew(t, "Sonal", "red")

		anonymizer.AnonymizeText(markerText)

		if !reflect.DeepEqual(anonymizer.Counts(), anonymizerTestCounts(nil)) {
			t.Errorf("expected all counts 0, got %v", anonymizer.Counts())
		}
	})
}

// T08 (R09, D05, E32): run ids, dates, timestamps, long ids, decimals and short numbers are not phone numbers.
func TestAnonymizeTextLeavesRunIDsDatesAndLongNumbers(t *testing.T) {
	anonymizerTestRun(t, []anonymizerTestCase{
		{"run id", nil, "run-20261128T130000-a1b2c3", "run-20261128T130000-a1b2c3", nil},
		{"date and time", nil, "on 2026-11-28 13:00 local", "on 2026-11-28 13:00 local", nil},
		{"compact timestamp", nil, "at 20261128T130000Z", "at 20261128T130000Z", nil},
		{"a 20-digit id", nil, "id 12345678901234567890", "id 12345678901234567890", nil},
		{"a decimal", nil, "score 0.95", "score 0.95", nil},
		{"a year", nil, "by 2100", "by 2100", nil},
	})
}

// T38 (R09, D05, finder E13): an extension stays after the number, a digit run glued to a letter is skipped, and
// two numbers split by a comma are two replacements.
func TestAnonymizeTextHandlesPhoneNeighbours(t *testing.T) {
	anonymizerTestRun(t, []anonymizerTestCase{
		{"extension after the number", nil, "call +44 20 7946 0958 x123", "call [PHONE] x123", map[string]int{"phone": 1}},
		{"digits after a letter", nil, "build v1234567 shipped", "build v1234567 shipped", nil},
		{"digits before a letter", nil, "order 1234567B shipped", "order 1234567B shipped", nil},
		{"country code and brackets", nil, "+1 (202) 555-0143", "[PHONE]", map[string]int{"phone": 1}},
		{"two numbers split by a comma", nil, "ids 1234567,7654321", "ids [PHONE],[PHONE]", map[string]int{"phone": 2}},
	})
}

// T37 (R09, finder E10, E11): URL variants keep only scheme and host. The authority ends at the first /, ? or #;
// user info is dropped; a lone trailing / is kept; a scheme-less mailto address is caught by the email rule.
func TestAnonymizeTextRewritesURLVariants(t *testing.T) {
	anonymizerTestRun(t, []anonymizerTestCase{
		{"file url with an empty host", nil, "read file:///etc/passwd", "read file:///[URL]", map[string]int{"url": 1}},
		{"host and one slash", nil, "https://example.com/", "https://example.com/", nil},
		{"host only", nil, "https://example.com", "https://example.com", nil},
		{"query right after the host", nil, "https://example.com?user=jane", "https://example.com/[URL]", map[string]int{"url": 1}},
		{"fragment right after the host", nil, "https://example.com#jane", "https://example.com/[URL]", map[string]int{"url": 1}},
		{"upper-case scheme", nil, "HTTPS://Example.com/Jane", "HTTPS://Example.com/[URL]", map[string]int{"url": 1}},
		{"ipv6 host with a port", nil, "http://[::1]:8080/x", "http://[::1]:8080/[URL]", map[string]int{"url": 1}},
		{"user info dropped", nil, "https://bob@example.com/", "https://example.com/", map[string]int{"url": 1}},
		{"scheme alone", nil, "https:// alone", "https:// alone", nil},
		{"trailing punctuation goes with the tail", nil, "(see https://example.com/a).", "(see https://example.com/[URL]", map[string]int{"url": 1}},
		{"mailto address", nil, "mailto:jane@example.com", "mailto:[EMAIL]", map[string]int{"email": 1}},
	})
}

// T09 (R11): Counts lists the five rules in rule order, starts at 0, adds up over calls, and its JSON holds none of
// the replaced text.
func TestAnonymizerCountsEveryRuleInOrderWithoutText(t *testing.T) {
	anonymizer := anonymizerTestNew(t, anonymizerTestExampleTerms...)
	countsBefore := anonymizer.Counts()

	anonymizer.AnonymizeText(anonymizerTestExampleInput)
	anonymizer.AnonymizeText("mail bob@example.org")
	countsJSON, err := json.Marshal(anonymizer.Counts())

	if !reflect.DeepEqual(countsBefore, anonymizerTestCounts(nil)) {
		t.Errorf("expected five zero counts in rule order, got %v", countsBefore)
	}
	expectedCounts := anonymizerTestCounts(map[string]int{"secret": 2, "known_term": 2, "url": 1, "email": 2, "phone": 1})
	if !reflect.DeepEqual(anonymizer.Counts(), expectedCounts) {
		t.Errorf("expected %v, got %v", expectedCounts, anonymizer.Counts())
	}
	if err != nil {
		t.Fatalf("could not encode the counts: %v", err)
	}
	for _, seededText := range []string{"Jane", "jane", "7946", "sk-ant", "hooks", "bob", "pw1234"} {
		if strings.Contains(string(countsJSON), seededText) {
			t.Errorf("the counts must hold no original text, found %q in %s", seededText, countsJSON)
		}
	}
}

// T10 (R10, E35): known terms come from the signer, input and output values, the home directory and the redact
// terms; each is trimmed, at least 3 runes, without [ or ], de-duplicated by letter case (first spelling kept) and
// sorted longest first, then in byte order.
func TestCollectKnownTermsTakesSignerInputsOutputsHomeAndRedactTerms(t *testing.T) {
	signedIntent := testutil.NewJobSearchIntent()
	signedIntent.Signature = &intakemodels.IntentSignature{SignedBy: "Jane Doe", SignedAt: testutil.FixedTime, ContentHash: "abc"}
	testCases := []struct {
		name          string
		intent        *intakemodels.IntentContract
		homeDirectory string
		redactTerms   []string
		expectedTerms []string
	}{
		{"every source", signedIntent, "/Users/Jane Doe", []string{"  Acme Corp  ", "JANE DOE", "[x]", "ab"},
			[]string{"per-job tailored resume + cover letter (markdown)", "google_sheets://Job Search/Applications", "file://resume.pdf", "/Users/Jane Doe", "Acme Corp", "Jane Doe"}},
		{"no signature and no home", testutil.NewJobSearchIntent(), "", nil,
			[]string{"per-job tailored resume + cover letter (markdown)", "google_sheets://Job Search/Applications", "file://resume.pdf"}},
		{"root home is ignored", nil, "/", nil, []string{}},
		{"nil intent, runes not bytes, byte order on ties", nil, "/home/zoe", []string{"Zoë", "Bob Ray", "Al Kerr", "ab", "bob ray"},
			[]string{"/home/zoe", "Al Kerr", "Bob Ray", "Zoë"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			terms := bench.CollectKnownTerms(testCase.intent, testCase.homeDirectory, testCase.redactTerms)

			if len(terms) != len(testCase.expectedTerms) || (len(terms) > 0 && !reflect.DeepEqual(terms, testCase.expectedTerms)) {
				t.Errorf("expected %q, got %q", testCase.expectedTerms, terms)
			}
		})
	}
}

// T33 (§4.3, §4.9, finder E01, E02): a known-terms pattern too large to compile is an error, not a panic; an
// anonymizer without known terms still applies the other four rules.
func TestNewAnonymizerReportsAPatternTooLargeToCompile(t *testing.T) {
	hugeTerm := strings.Repeat("ab", 8<<20)

	tooLargeAnonymizer, tooLargeError := bench.NewAnonymizer(nil, []string{hugeTerm})
	emptyAnonymizer, emptyError := bench.NewAnonymizer(shared.NewSecretScanner(), nil)

	if tooLargeError == nil || tooLargeAnonymizer != nil {
		t.Errorf("expected an error and no anonymizer for a 16 MiB term, got %v and %v", tooLargeAnonymizer, tooLargeError)
	}
	if emptyError != nil || emptyAnonymizer == nil {
		t.Fatalf("expected an anonymizer without known terms, got %v", emptyError)
	}
	if output := emptyAnonymizer.AnonymizeText("Jane at jane@example.com"); output != "Jane at [EMAIL]" {
		t.Errorf("expected only the email replaced, got %q", output)
	}
}
