package bench

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// minKnownTermRunes is the shortest known term the anonymizer replaces; shorter ones would hit common words.
const minKnownTermRunes = 3

// Package-level patterns of the anonymizer (S76 §4.3). They are compiled once and never changed.
var (
	// anonymizerMarkerPattern finds every marker the anonymizer (or S13) writes, so rule 2 can skip them.
	anonymizerMarkerPattern = regexp.MustCompile(`\[(?:REDACTED|PERSONAL|URL|EMAIL|PHONE)\]`)
	// anonymizerURLPattern is rule 3: a scheme, "://" and everything up to a space or a quote.
	anonymizerURLPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+`)
	// anonymizerEmailPattern is rule 4.
	anonymizerEmailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	// anonymizerPhonePattern is rule 5: 7 to 15 digits with at most two separators between digits (E.164, D05).
	anonymizerPhonePattern = regexp.MustCompile(`\+?\(?[0-9](?:[ ().-]{0,2}[0-9]){6,14}`)
	// anonymizerDatePrefixPattern spots a digit run that starts with an ISO date, which is never a phone number.
	anonymizerDatePrefixPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}`)
)

// Anonymizer removes secrets and personal data from texts copied into a contribution. Not safe for concurrent use.
type Anonymizer struct {
	secretScanner    types.SecretScanner
	knownTermPattern *regexp.Regexp // nil when there are no known terms
	counts           map[string]int
}

// NewAnonymizer builds an anonymizer. knownTerms must come from CollectKnownTerms. A nil scanner means NewSecretScanner().
// The error is returned only when the known-terms pattern cannot be compiled (for example, too large).
func NewAnonymizer(secretScanner types.SecretScanner, knownTerms []string) (*Anonymizer, error) {
	if secretScanner == nil {
		secretScanner = shared.NewSecretScanner()
	}
	anonymizer := &Anonymizer{secretScanner: secretScanner, counts: map[string]int{}}
	if len(knownTerms) == 0 {
		return anonymizer, nil
	}
	quotedTerms := []string{}
	for _, knownTerm := range knownTerms {
		quotedTerms = append(quotedTerms, regexp.QuoteMeta(knownTerm))
	}
	knownTermPattern, err := regexp.Compile(`(?i)(?:` + strings.Join(quotedTerms, "|") + `)`)
	if err != nil {
		return nil, err
	}
	anonymizer.knownTermPattern = knownTermPattern
	return anonymizer, nil
}

// AnonymizeText applies the five rules in order and counts what each replaced.
func (anonymizer *Anonymizer) AnonymizeText(text string) string {
	text = anonymizer.replaceSecrets(text)
	text = anonymizer.replaceKnownTerms(text)
	text = anonymizer.replaceURLs(text)
	text = anonymizer.replaceEmails(text)
	return anonymizer.replacePhoneNumbers(text)
}

// Counts returns every rule in rule order with its count.
func (anonymizer *Anonymizer) Counts() []benchmodels.AnonymizationCount {
	counts := []benchmodels.AnonymizationCount{}
	for _, rule := range anonymizerRulesInOrder() {
		counts = append(counts, benchmodels.AnonymizationCount{Rule: rule, Count: anonymizer.counts[rule]})
	}
	return counts
}

// anonymizerRulesInOrder lists the five rule ids in the order they run (R09).
func anonymizerRulesInOrder() []string {
	return []string{
		benchmodels.AnonymizerRuleSecret, benchmodels.AnonymizerRuleKnownTerm, benchmodels.AnonymizerRuleURL,
		benchmodels.AnonymizerRuleEmail, benchmodels.AnonymizerRulePhone,
	}
}

// replaceSecrets is rule 1: the S13 scanner and RedactText. Secrets go first because they need their raw
// context (for example "token:" in front of the value). Like rule 2, it only rewrites the pieces of text between
// markers, so a marker after a credential key ("token: [PERSONAL]") is never redacted on a second pass (R11).
func (anonymizer *Anonymizer) replaceSecrets(text string) string {
	var result strings.Builder
	pieceStart := 0
	for _, markerLocation := range anonymizerMarkerPattern.FindAllStringIndex(text, -1) {
		result.WriteString(anonymizer.replaceSecretsInPiece(text[pieceStart:markerLocation[0]]))
		result.WriteString(text[markerLocation[0]:markerLocation[1]])
		pieceStart = markerLocation[1]
	}
	result.WriteString(anonymizer.replaceSecretsInPiece(text[pieceStart:]))
	return result.String()
}

// replaceSecretsInPiece redacts every secret in one piece of text that holds no marker.
func (anonymizer *Anonymizer) replaceSecretsInPiece(piece string) string {
	secretMatches := anonymizer.secretScanner.FindLiteralSecrets(piece)
	if len(secretMatches) == 0 {
		return piece
	}
	anonymizer.counts[benchmodels.AnonymizerRuleSecret] += len(secretMatches)
	return shared.RedactText(piece, anonymizer.secretScanner)
}

// replaceKnownTerms is rule 2. It only rewrites the pieces of text between markers, so a term that is part of a
// marker word ("Sonal" in "PERSONAL", "red" in "REDACTED") never breaks a marker.
func (anonymizer *Anonymizer) replaceKnownTerms(text string) string {
	if anonymizer.knownTermPattern == nil {
		return text
	}
	var result strings.Builder
	pieceStart := 0
	for _, markerLocation := range anonymizerMarkerPattern.FindAllStringIndex(text, -1) {
		result.WriteString(anonymizer.replaceKnownTermsInPiece(text[pieceStart:markerLocation[0]]))
		result.WriteString(text[markerLocation[0]:markerLocation[1]])
		pieceStart = markerLocation[1]
	}
	result.WriteString(anonymizer.replaceKnownTermsInPiece(text[pieceStart:]))
	return result.String()
}

// replaceKnownTermsInPiece replaces every known term in one piece of text that holds no marker.
func (anonymizer *Anonymizer) replaceKnownTermsInPiece(piece string) string {
	matchCount := len(anonymizer.knownTermPattern.FindAllStringIndex(piece, -1))
	if matchCount == 0 {
		return piece
	}
	anonymizer.counts[benchmodels.AnonymizerRuleKnownTerm] += matchCount
	return anonymizer.knownTermPattern.ReplaceAllLiteralString(piece, benchmodels.AnonymizerMarkerKnownTerm)
}

// replaceURLs is rule 3: each URL keeps its scheme and host, and everything after the host becomes "/[URL]".
func (anonymizer *Anonymizer) replaceURLs(text string) string {
	return anonymizerURLPattern.ReplaceAllStringFunc(text, func(url string) string {
		shortenedURL := shortenAnonymizedURL(url)
		if shortenedURL != url {
			anonymizer.counts[benchmodels.AnonymizerRuleURL]++
		}
		return shortenedURL
	})
}

// shortenAnonymizedURL returns "<scheme>://<host>", plus "/" when only one "/" follows the host, or "/[URL]" when
// anything else follows. The authority ends at the first "/", "?" or "#" (RFC 3986); the host is the authority
// after its last "@", so user info is dropped.
func shortenAnonymizedURL(url string) string {
	schemeEnd := strings.Index(url, "://") + len("://")
	scheme := url[:schemeEnd]
	afterScheme := url[schemeEnd:]
	authorityEnd := strings.IndexAny(afterScheme, "/?#")
	if authorityEnd < 0 {
		authorityEnd = len(afterScheme)
	}
	authority := afterScheme[:authorityEnd]
	rest := afterScheme[authorityEnd:]
	host := authority[strings.LastIndex(authority, "@")+1:]
	if rest == "" || rest == "/" {
		return scheme + host + rest
	}
	return scheme + host + "/" + benchmodels.AnonymizerMarkerURLRest
}

// replaceEmails is rule 4.
func (anonymizer *Anonymizer) replaceEmails(text string) string {
	matchCount := len(anonymizerEmailPattern.FindAllStringIndex(text, -1))
	if matchCount == 0 {
		return text
	}
	anonymizer.counts[benchmodels.AnonymizerRuleEmail] += matchCount
	return anonymizerEmailPattern.ReplaceAllLiteralString(text, benchmodels.AnonymizerMarkerEmail)
}

// replacePhoneNumbers is rule 5. A digit run glued to a letter or digit, or one that starts with an ISO date, is
// left alone, so run ids, timestamps and dates survive.
func (anonymizer *Anonymizer) replacePhoneNumbers(text string) string {
	var result strings.Builder
	pieceStart := 0
	for _, phoneLocation := range anonymizerPhonePattern.FindAllStringIndex(text, -1) {
		if !isAnonymizerPhoneMatch(text, phoneLocation[0], phoneLocation[1]) {
			continue
		}
		result.WriteString(text[pieceStart:phoneLocation[0]])
		result.WriteString(benchmodels.AnonymizerMarkerPhone)
		pieceStart = phoneLocation[1]
		anonymizer.counts[benchmodels.AnonymizerRulePhone]++
	}
	result.WriteString(text[pieceStart:])
	return result.String()
}

// isAnonymizerPhoneMatch reports whether the match text[start:end] stands alone and does not start with a date.
func isAnonymizerPhoneMatch(text string, start int, end int) bool {
	runeBefore, _ := utf8.DecodeLastRuneInString(text[:start])
	runeAfter, _ := utf8.DecodeRuneInString(text[end:])
	if isAnonymizerLetterOrDigit(runeBefore) || isAnonymizerLetterOrDigit(runeAfter) {
		return false
	}
	digitsOnlyStart := strings.TrimLeft(text[start:end], "+(")
	return !anonymizerDatePrefixPattern.MatchString(digitsOnlyStart)
}

// isAnonymizerLetterOrDigit reports whether a rune is a letter or a digit. utf8.RuneError (no rune) is neither.
func isAnonymizerLetterOrDigit(character rune) bool {
	if character == utf8.RuneError {
		return false
	}
	return unicode.IsLetter(character) || unicode.IsDigit(character)
}

// CollectKnownTerms returns the user's identifying strings (R10): the intent signer, the value of every intent
// input and output, the home directory and the --redact terms. Each is trimmed, kept only with 3+ runes and no
// "[" or "]", de-duplicated by lower-cased text (first spelling kept) and sorted longest first, then byte order.
// A nil intent gives only the home directory and the redact terms.
func CollectKnownTerms(intent *intakemodels.IntentContract, homeDirectory string, redactTerms []string) []string {
	candidates := collectKnownTermCandidates(intent)
	candidates = append(candidates, homeDirectory)
	candidates = append(candidates, redactTerms...)

	knownTerms := []string{}
	seenLowerCaseTerms := map[string]bool{}
	for _, candidate := range candidates {
		trimmedCandidate := strings.TrimSpace(candidate)
		if !isUsableKnownTerm(trimmedCandidate) || seenLowerCaseTerms[strings.ToLower(trimmedCandidate)] {
			continue
		}
		seenLowerCaseTerms[strings.ToLower(trimmedCandidate)] = true
		knownTerms = append(knownTerms, trimmedCandidate)
	}
	sort.Slice(knownTerms, func(left int, right int) bool {
		if len(knownTerms[left]) != len(knownTerms[right]) {
			return len(knownTerms[left]) > len(knownTerms[right])
		}
		return knownTerms[left] < knownTerms[right]
	})
	return knownTerms
}

// collectKnownTermCandidates lists the intent's signer and input and output values, in that order.
func collectKnownTermCandidates(intent *intakemodels.IntentContract) []string {
	candidates := []string{}
	if intent == nil {
		return candidates
	}
	if intent.Signature != nil {
		candidates = append(candidates, intent.Signature.SignedBy)
	}
	for _, input := range intent.Inputs {
		candidates = append(candidates, input.Value)
	}
	for _, output := range intent.Outputs {
		candidates = append(candidates, output.Value)
	}
	return candidates
}

// isUsableKnownTerm reports whether a trimmed term is long enough and holds no marker bracket.
func isUsableKnownTerm(trimmedTerm string) bool {
	if utf8.RuneCountInString(trimmedTerm) < minKnownTermRunes {
		return false
	}
	return !strings.ContainsAny(trimmedTerm, "[]")
}
