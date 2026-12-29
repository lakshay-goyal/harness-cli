package shared

import (
	"math"
	"regexp"
	"strings"

	"harness_cli/internal/logger"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
	"harness_cli/internal/validators"
)

// RedactionMarker replaces every literal secret in redacted text.
const RedactionMarker = sharedmodels.SecretRedactionMarker

const (
	minimumHighEntropyLength       = 32
	minimumEntropyBitsPerCharacter = 4.2
)

// googleDocumentLinkPattern finds a link to one Google document or Drive folder. Group 1 is its id: long and
// random-looking, but no secret. An id that stands anywhere else is still checked.
var googleDocumentLinkPattern = regexp.MustCompile(`\b(?:docs\.google\.com/[a-z]+/d/|drive\.google\.com/file/d/|drive\.google\.com/drive/folders/)([A-Za-z0-9_-]+)`)

// dottedNamePattern matches a name with a dot, such as inputs.fetch.token or process.env.NEWS_API_KEY, and the closing
// characters of the code around it.
var dottedNamePattern = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(?:\??\.[A-Za-z_$][A-Za-z0-9_$]*)+[)}\]!]*$`)

// wholeBindingPattern matches a value that is one binding and nothing else, such as {{read.out.token}}.
var wholeBindingPattern = regexp.MustCompile(`^\{\{[^{}]+\}\}$`)

// secretPatternRule is one regular-expression rule of the scanner.
type secretPatternRule struct {
	ruleID         string
	pattern        *regexp.Regexp
	valueGroup     int  // 0 means the whole match is the secret
	skipReferences bool // true: a value like "$NAME" or "!command" is not a secret
}

// literalSecretScanner is the default scanner. It holds its rules, compiled once.
type literalSecretScanner struct {
	patternRules []secretPatternRule
}

// NewSecretScanner builds the default scanner with every rule.
func NewSecretScanner() types.SecretScanner {
	return &literalSecretScanner{patternRules: newSecretPatternRules()}
}

// FindLiteralSecrets finds every literal secret in the text, sorted by start and merged.
// It never logs: the logger itself calls it.
func (scanner *literalSecretScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	var matches []sharedmodels.SecretMatch
	for _, rule := range scanner.patternRules {
		matches = append(matches, findPatternMatches(rule, text)...)
	}
	matches = append(matches, dropGoogleDocumentIDs(text, findHighEntropyTokens(text))...)
	return logger.MergeSecretMatches(matches)
}

// ReadsValueInCode reports whether a "token = value" found in source code only reads the value: a call or a binding, such
// as readToken(inputs), or a dotted name without quotes, such as inputs.fetch.token. The secret itself is then not written
// in the code, unless FindKnownKeyRule finds one in the value. A text in quotes is never a read: a password may hold a
// bracket too.
func ReadsValueInCode(code string, match sharedmodels.SecretMatch) bool {
	if IsQuotedLiteral(code, match) {
		return false
	}
	// Code inside a JSON file has the two characters \n for a line end, so the value ends at the backslash.
	value, _, _ := strings.Cut(code[match.Start:match.End], `\`)
	return HoldsBracket(value) || dottedNamePattern.MatchString(value)
}

// IsQuotedLiteral reports whether the value of a "token = value" is a text in quotes, so it is written in the file
// itself. A text that is only a binding, such as "{{read.out.token}}", and a `text ${with} code` are no literals. A pair inside a longer text, such as
// "user: me, password: x(y", is not seen: only the character before the value is read.
func IsQuotedLiteral(code string, match sharedmodels.SecretMatch) bool {
	value := code[match.Start:match.End]
	// The scanner takes the quote " or ' off the value, but not a backtick.
	if strings.HasPrefix(value, "`") {
		return !strings.Contains(value, "${")
	}
	if match.Start == 0 || !strings.ContainsRune(`"'`, rune(code[match.Start-1])) {
		return false
	}
	return !wholeBindingPattern.MatchString(value) && !followsClosedText(code, match)
}

// followsClosedText reports whether the quote before the value ends a text, as in "?token="+readToken(inputs), so the
// value is the code after that text. The quote then has an open quote before it on its line, and the code goes on with
// an operator, a dot or a closing bracket.
func followsClosedText(code string, match sharedmodels.SecretMatch) bool {
	if !strings.ContainsRune("+.)]", rune(code[match.Start])) {
		return false
	}
	quoteIndex := match.Start - 1
	// Code inside a JSON file has the two characters \n for a line end, so a line also starts after a backslash.
	lineStart := strings.LastIndexAny(code[:quoteIndex], "\n\\") + 1
	quotesBefore := strings.Count(code[lineStart:quoteIndex], code[quoteIndex:match.Start])
	return quotesBefore%2 == 1
}

// HoldsBracket reports whether a value has an opening bracket, as a call, an index or a binding such as
// {{read.out.token}} has.
func HoldsBracket(value string) bool {
	return strings.ContainsAny(value, "([{")
}

// FindKnownKeyRule returns the rule of the first secret in the value of a "token = value" that is one by its own look,
// such as a key that starts with sk-ant-, or "" when there is none.
func FindKnownKeyRule(value string, finder types.LiteralSecretFinder) string {
	for _, match := range finder.FindLiteralSecrets(value) {
		if match.Rule != sharedmodels.SecretRuleCredentialAssignment {
			return match.Rule
		}
	}
	return ""
}

// RedactText replaces every match with RedactionMarker. A nil scanner means NewSecretScanner().
// It calls logger.RedactUntilStable, the same routine the log handler uses, so a second call changes nothing.
func RedactText(text string, scanner types.SecretScanner) string {
	if scanner == nil {
		scanner = NewSecretScanner()
	}
	return logger.RedactUntilStable(text, scanner)
}

// newSecretPatternRules returns the 13 pattern rules in the order the scanner applies them.
func newSecretPatternRules() []secretPatternRule {
	return []secretPatternRule{
		{ruleID: sharedmodels.SecretRuleAnthropicAPIKey, pattern: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
		{ruleID: sharedmodels.SecretRuleOpenAIAPIKey, pattern: regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{20,}`)},
		{ruleID: sharedmodels.SecretRuleGitHubToken, pattern: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})`)},
		{ruleID: sharedmodels.SecretRuleAWSAccessKeyID, pattern: regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA)[A-Z2-7]{16}\b`)},
		{ruleID: sharedmodels.SecretRuleSlackToken, pattern: regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)},
		{ruleID: sharedmodels.SecretRuleSlackWebhook, pattern: regexp.MustCompile(`\bhooks\.slack\.com/(?:services|workflows|triggers)/([A-Za-z0-9/_-]{20,})`), valueGroup: 1},
		{ruleID: sharedmodels.SecretRuleGoogleAPIKey, pattern: regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}`)},
		{ruleID: sharedmodels.SecretRuleStripeSecretKey, pattern: regexp.MustCompile(`\b(?:sk|rk)_(?:test|live|prod)_[A-Za-z0-9]{10,}`)},
		{ruleID: sharedmodels.SecretRulePrivateKeyBlock, pattern: regexp.MustCompile(`-----BEGIN[ A-Z0-9_-]{0,100}PRIVATE KEY(?: BLOCK)?-----(?s:.*?)(?:-----END[ A-Z0-9_-]{0,100}PRIVATE KEY(?: BLOCK)?-----|\z)`)},
		{ruleID: sharedmodels.SecretRuleJSONWebToken, pattern: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
		{ruleID: sharedmodels.SecretRuleBearerToken, pattern: regexp.MustCompile(`(?i)\bbearer\s+([A-Za-z0-9._~+/-]{16,}=*)`), valueGroup: 1, skipReferences: true},
		{ruleID: sharedmodels.SecretRuleURLCredentials, pattern: regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s:/@]+:([^\s/@]+)@`), valueGroup: 1, skipReferences: true},
		{ruleID: sharedmodels.SecretRuleCredentialAssignment, pattern: credentialAssignmentPattern(), valueGroup: 1, skipReferences: true},
	}
}

// credentialAssignmentPattern is the last rule: the spec S13 key names, or an env-style name that ends with one of
// validators.CredentialKeySuffixes (PRD §14, "DB_PASSWORD=…"), then ":" or "=" and a value of 8+ characters.
func credentialAssignmentPattern() *regexp.Regexp {
	specKeyNames := `password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|private[_-]?key|client[_-]?secret`
	environmentStyleKeyNames := `(?:[a-z0-9]+[_.-])*(?:` + credentialKeySuffixAlternation() + `)`
	return regexp.MustCompile(`(?i)\b(?:` + specKeyNames + `|` + environmentStyleKeyNames + `)\b["']?\s*[:=]\s*["']?([^\s"',;]{8,})`)
}

// credentialKeySuffixAlternation turns validators.CredentialKeySuffixes into "password|…|secret[_.-]key|…".
// Each "_" may be written "_", "." or "-" in the text, the same normalising as validators.IsCredentialKeyName.
func credentialKeySuffixAlternation() string {
	var alternatives []string
	for _, suffix := range strings.Fields(validators.CredentialKeySuffixes) {
		alternatives = append(alternatives, strings.ReplaceAll(suffix, "_", "[_.-]"))
	}
	return strings.Join(alternatives, "|")
}

// findPatternMatches applies one rule to the text and returns the value ranges it finds.
func findPatternMatches(rule secretPatternRule, text string) []sharedmodels.SecretMatch {
	var matches []sharedmodels.SecretMatch
	for _, location := range rule.pattern.FindAllStringSubmatchIndex(text, -1) {
		start := location[rule.valueGroup*2]
		end := location[rule.valueGroup*2+1]
		if start < 0 || end <= start {
			continue
		}
		if rule.skipReferences && isReferenceOrMarker(text[start:end]) {
			continue
		}
		matches = append(matches, sharedmodels.SecretMatch{Rule: rule.ruleID, Start: start, End: end})
	}
	return matches
}

// isReferenceOrMarker says whether a value is "$NAME", "!command" or the redaction marker.
func isReferenceOrMarker(value string) bool {
	if strings.HasPrefix(value, "$") || strings.HasPrefix(value, "!") {
		return true
	}
	return value == RedactionMarker
}

// dropGoogleDocumentIDs removes the high-entropy matches that are the id in a Google document link, so a workflow that
// reads a sheet by its link holds no "secret".
func dropGoogleDocumentIDs(text string, highEntropyMatches []sharedmodels.SecretMatch) []sharedmodels.SecretMatch {
	if len(highEntropyMatches) == 0 {
		return nil
	}
	documentLinks := googleDocumentLinkPattern.FindAllStringSubmatchIndex(text, -1)
	var kept []sharedmodels.SecretMatch
	for _, match := range highEntropyMatches {
		if !isInsideDocumentID(match, documentLinks) {
			kept = append(kept, match)
		}
	}
	return kept
}

// isInsideDocumentID says whether the whole match lies inside the id of one link. The id is group 1 of the pattern.
func isInsideDocumentID(match sharedmodels.SecretMatch, documentLinks [][]int) bool {
	for _, link := range documentLinks {
		idStart, idEnd := link[2], link[3]
		if match.Start >= idStart && match.End <= idEnd {
			return true
		}
	}
	return false
}

// findHighEntropyTokens finds long, random-looking runs of letters, digits, "+" and "=".
func findHighEntropyTokens(text string) []sharedmodels.SecretMatch {
	var matches []sharedmodels.SecretMatch
	runStart := -1
	// index == len(text) closes the last run, so the bound is <=, not <.
	for index := 0; index <= len(text); index++ {
		if index < len(text) && isTokenCharacter(text[index]) {
			if runStart < 0 {
				runStart = index
			}
			continue
		}
		if runStart >= 0 {
			matches = append(matches, findHighEntropyInRun(text, runStart, index)...)
		}
		runStart = -1
	}
	return matches
}

// findHighEntropyInRun checks a whole run, or else its pieces split at "=" and "+".
// The split catches a random token joined to a plain word, so a second redaction pass finds nothing new.
func findHighEntropyInRun(text string, runStart int, runEnd int) []sharedmodels.SecretMatch {
	if isHighEntropyToken(text[runStart:runEnd]) {
		return []sharedmodels.SecretMatch{{Rule: sharedmodels.SecretRuleHighEntropyString, Start: runStart, End: runEnd}}
	}
	var matches []sharedmodels.SecretMatch
	pieceStart := runStart
	for index := runStart; index <= runEnd; index++ {
		if index < runEnd && text[index] != '=' && text[index] != '+' {
			continue
		}
		if isHighEntropyToken(text[pieceStart:index]) {
			matches = append(matches, sharedmodels.SecretMatch{Rule: sharedmodels.SecretRuleHighEntropyString, Start: pieceStart, End: index})
		}
		pieceStart = index + 1
	}
	return matches
}

// isTokenCharacter says whether a byte may be part of a high-entropy run.
func isTokenCharacter(character byte) bool {
	isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
	isDigit := character >= '0' && character <= '9'
	return isLetter || isDigit || character == '+' || character == '='
}

// isHighEntropyToken checks length, character mix and entropy.
func isHighEntropyToken(token string) bool {
	if len(token) < minimumHighEntropyLength {
		return false
	}
	if !hasUpperLowerAndDigit(token) {
		return false
	}
	return ShannonEntropy(token) >= minimumEntropyBitsPerCharacter
}

// hasUpperLowerAndDigit says whether the token has at least one upper-case letter, one lower-case letter and one digit.
func hasUpperLowerAndDigit(token string) bool {
	hasUpper, hasLower, hasDigit := false, false, false
	for index := 0; index < len(token); index++ {
		character := token[index]
		hasUpper = hasUpper || (character >= 'A' && character <= 'Z')
		hasLower = hasLower || (character >= 'a' && character <= 'z')
		hasDigit = hasDigit || (character >= '0' && character <= '9')
	}
	return hasUpper && hasLower && hasDigit
}

// ShannonEntropy returns the entropy in bits per byte: -sum(p * log2(p)).
func ShannonEntropy(token string) float64 {
	if token == "" {
		return 0
	}
	counts := map[byte]int{}
	for index := 0; index < len(token); index++ {
		counts[token[index]]++
	}
	entropy := 0.0
	for _, count := range counts {
		probability := float64(count) / float64(len(token))
		entropy -= probability * math.Log2(probability)
	}
	return entropy
}
