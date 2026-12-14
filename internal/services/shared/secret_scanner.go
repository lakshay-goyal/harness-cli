package shared

import (
	"math"
	"regexp"
	"strings"

	"harness_cli/internal/logger"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/validators"
)

// RedactionMarker replaces every literal secret in redacted text.
const RedactionMarker = sharedmodels.SecretRedactionMarker

const (
	minimumHighEntropyLength       = 32
	minimumEntropyBitsPerCharacter = 4.2
)

// SecretScanner finds literal secrets in text.
type SecretScanner interface {
	FindLiteralSecrets(text string) []sharedmodels.SecretMatch // sorted by Start, merged; nil or empty both mean none
}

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
func NewSecretScanner() SecretScanner {
	return &literalSecretScanner{patternRules: newSecretPatternRules()}
}

// FindLiteralSecrets finds every literal secret in the text, sorted by start and merged.
// It never logs: the logger itself calls it.
func (scanner *literalSecretScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	var matches []sharedmodels.SecretMatch
	for _, rule := range scanner.patternRules {
		matches = append(matches, findPatternMatches(rule, text)...)
	}
	matches = append(matches, findHighEntropyTokens(text)...)
	return logger.MergeSecretMatches(matches)
}

// RedactText replaces every match with RedactionMarker. A nil scanner means NewSecretScanner().
// It calls logger.RedactUntilStable, the same routine the log handler uses, so a second call changes nothing.
func RedactText(text string, scanner SecretScanner) string {
	if scanner == nil {
		scanner = NewSecretScanner()
	}
	return logger.RedactUntilStable(text, scanner)
}

// newSecretPatternRules returns the 12 pattern rules in the order the scanner applies them.
func newSecretPatternRules() []secretPatternRule {
	return []secretPatternRule{
		{ruleID: sharedmodels.SecretRuleAnthropicAPIKey, pattern: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
		{ruleID: sharedmodels.SecretRuleOpenAIAPIKey, pattern: regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{20,}`)},
		{ruleID: sharedmodels.SecretRuleGitHubToken, pattern: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,})`)},
		{ruleID: sharedmodels.SecretRuleAWSAccessKeyID, pattern: regexp.MustCompile(`\b(?:AKIA|ASIA|ABIA|ACCA)[A-Z2-7]{16}\b`)},
		{ruleID: sharedmodels.SecretRuleSlackToken, pattern: regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)},
		{ruleID: sharedmodels.SecretRuleGoogleAPIKey, pattern: regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}`)},
		{ruleID: sharedmodels.SecretRuleStripeSecretKey, pattern: regexp.MustCompile(`\b(?:sk|rk)_(?:test|live|prod)_[A-Za-z0-9]{10,}`)},
		{ruleID: sharedmodels.SecretRulePrivateKeyBlock, pattern: regexp.MustCompile(`-----BEGIN[ A-Z0-9_-]{0,100}PRIVATE KEY(?: BLOCK)?-----(?s:.*?)(?:-----END[ A-Z0-9_-]{0,100}PRIVATE KEY(?: BLOCK)?-----|\z)`)},
		{ruleID: sharedmodels.SecretRuleJSONWebToken, pattern: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
		{ruleID: sharedmodels.SecretRuleBearerToken, pattern: regexp.MustCompile(`(?i)\bbearer\s+([A-Za-z0-9._~+/-]{16,}=*)`), valueGroup: 1, skipReferences: true},
		{ruleID: sharedmodels.SecretRuleURLCredentials, pattern: regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s:/@]+:([^\s/@]+)@`), valueGroup: 1, skipReferences: true},
		{ruleID: sharedmodels.SecretRuleCredentialAssignment, pattern: credentialAssignmentPattern(), valueGroup: 1, skipReferences: true},
	}
}

// credentialAssignmentPattern is rule 12: the spec S13 key names, or an env-style name that ends with one of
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
