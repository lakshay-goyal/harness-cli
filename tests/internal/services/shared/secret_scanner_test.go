package shared_test

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	shared "harness_cli/internal/services/shared"

	"harness_cli/internal/logger"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// Fixtures are built at run time by concatenation so no secret-shaped literal sits in the repo (D13).

func secretFixtureAnthropicKey() string { return "sk-" + "ant-" + strings.Repeat("a1B2", 10) }
func secretFixtureOpenAIKey() string    { return "sk-" + strings.Repeat("Qw3r", 8) }
func secretFixtureGitHubToken() string  { return "gh" + "p_" + strings.Repeat("a1B2c3", 6) }
func secretFixtureAWSKeyID() string     { return "AK" + "IA" + "ABCDEFGH" + "23456723" }
func secretFixtureSlackToken() string   { return "xo" + "xb-" + "1234567890-" + "abcdef" }
func secretFixtureGoogleKey() string    { return "AI" + "za" + strings.Repeat("a1B2c3D", 5) }
func secretFixtureStripeKey() string    { return "sk" + "_live_" + "a1B2c3D4e5F6" }
func secretFixtureJSONWebToken() string {
	return "ey" + "J" + "hbGciOiJIUzI1" + "." + "ey" + "J" + "zdWIiOiIxMjM0" + "." + "abcDEF123456"
}

// secretFixtureHighEntropyToken returns 32 distinct-ish mixed characters (entropy about 4.9).
func secretFixtureHighEntropyToken() string {
	return "aB3dE6gH" + "9jK2mN5p" + "Q8sT1vW4" + "yZ7bC0dF"
}

func secretFixturePrivateKeyBegin() string { return "-----BEGIN" + " RSA PRIVATE KEY-----" }
func secretFixturePrivateKeyEnd() string   { return "-----END" + " RSA PRIVATE KEY-----" }

// secretFindOneMatch scans text and fails unless exactly one match comes back.
func secretFindOneMatch(t *testing.T, text string) sharedmodels.SecretMatch {
	t.Helper()
	matches := shared.NewSecretScanner().FindLiteralSecrets(text)
	if len(matches) != 1 {
		t.Fatalf("expected exactly one match in %q, got %+v", text, matches)
	}
	return matches[0]
}

// secretExpectNoMatches scans text and fails when anything is found.
func secretExpectNoMatches(t *testing.T, text string) {
	t.Helper()
	matches := shared.NewSecretScanner().FindLiteralSecrets(text)
	if len(matches) != 0 {
		t.Errorf("expected no match in %q, got %+v", text, matches)
	}
}

type secretPrefixRow struct {
	name  string
	rule  string
	value string
}

func secretPrefixRows() []secretPrefixRow {
	return []secretPrefixRow{
		{"anthropic", sharedmodels.SecretRuleAnthropicAPIKey, secretFixtureAnthropicKey()},
		{"openai", sharedmodels.SecretRuleOpenAIAPIKey, secretFixtureOpenAIKey()},
		{"github", sharedmodels.SecretRuleGitHubToken, secretFixtureGitHubToken()},
		{"aws", sharedmodels.SecretRuleAWSAccessKeyID, secretFixtureAWSKeyID()},
		{"slack", sharedmodels.SecretRuleSlackToken, secretFixtureSlackToken()},
		{"google", sharedmodels.SecretRuleGoogleAPIKey, secretFixtureGoogleKey()},
		{"stripe", sharedmodels.SecretRuleStripeSecretKey, secretFixtureStripeKey()},
		{"jwt", sharedmodels.SecretRuleJSONWebToken, secretFixtureJSONWebToken()},
	}
}

// T05 (R05)
func TestFindLiteralSecretsDetectsEveryPrefixRule(t *testing.T) {
	for _, row := range secretPrefixRows() {
		text := "found " + row.value + " in the log"
		match := secretFindOneMatch(t, text)
		if match.Rule != row.rule {
			t.Errorf("%s: expected rule %s, got %s", row.name, row.rule, match.Rule)
		}
		if text[match.Start:match.End] != row.value {
			t.Errorf("%s: expected range to cover the value, got %q", row.name, text[match.Start:match.End])
		}
	}
}

// T05 (E16): an AWS key id with an extra trailing character is not a key id (the \b fails).
func TestFindLiteralSecretsRejectsAWSKeyWithExtraTrailingCharacters(t *testing.T) {
	secretExpectNoMatches(t, "id "+secretFixtureAWSKeyID()+"X end")
}

// T06 (R06)
func TestFindLiteralSecretsMatchesWholePrivateKeyBlock(t *testing.T) {
	block := secretFixturePrivateKeyBegin() + "\nMIIBabc\n" + secretFixturePrivateKeyEnd()
	text := "before\n" + block + "\nafter"
	match := secretFindOneMatch(t, text)
	if match.Rule != sharedmodels.SecretRulePrivateKeyBlock {
		t.Errorf("unexpected rule %s", match.Rule)
	}
	if text[match.Start:match.End] != block {
		t.Errorf("expected both lines covered, got %q", text[match.Start:match.End])
	}
}

// T07 (R06, E07)
func TestFindLiteralSecretsMatchesPrivateKeyBlockWithoutEndToEndOfText(t *testing.T) {
	text := "before\n" + secretFixturePrivateKeyBegin() + "\nMIIBabc\nmore text"
	match := secretFindOneMatch(t, text)
	if match.End != len(text) {
		t.Errorf("expected the match to run to the end of the text, got end %d of %d", match.End, len(text))
	}
	if match.Start != len("before\n") {
		t.Errorf("expected the match to start at the BEGIN line, got %d", match.Start)
	}
}

// T07 (E17): a label-less BEGIN line, two blocks, and non-private PEM blocks.
func TestFindLiteralSecretsPrivateKeyBlockVariants(t *testing.T) {
	plainBegin := "-----BEGIN" + " PRIVATE KEY-----"
	plainEnd := "-----END" + " PRIVATE KEY-----"
	plainBlock := plainBegin + "\nabc\n" + plainEnd
	match := secretFindOneMatch(t, "x "+plainBlock+" y")
	if match.Rule != sharedmodels.SecretRulePrivateKeyBlock {
		t.Errorf("expected a label-less block to match, got %s", match.Rule)
	}

	twoBlocks := plainBlock + "\nmiddle text\n" + secretFixturePrivateKeyBegin() + "\nabc\n" + secretFixturePrivateKeyEnd()
	matches := shared.NewSecretScanner().FindLiteralSecrets(twoBlocks)
	if len(matches) != 2 {
		t.Errorf("expected two blocks to give two matches, got %+v", matches)
	}

	publicBlock := "-----BEGIN" + " PUBLIC KEY-----\nMIIBabc\n-----END" + " PUBLIC KEY-----"
	secretExpectNoMatches(t, publicBlock)
	certificateBlock := "-----BEGIN" + " CERTIFICATE-----\nMIIBabc\n-----END" + " CERTIFICATE-----"
	secretExpectNoMatches(t, certificateBlock)
}

// T07 (E17): a block inside a log line with an escaped newline is still found.
func TestFindLiteralSecretsMatchesPrivateKeyBlockWithEscapedNewlines(t *testing.T) {
	text := `msg="` + secretFixturePrivateKeyBegin() + `\nMIIBabc\n` + secretFixturePrivateKeyEnd() + `"`
	match := secretFindOneMatch(t, text)
	if match.Rule != sharedmodels.SecretRulePrivateKeyBlock {
		t.Errorf("unexpected rule %s", match.Rule)
	}
}

// T08 (R07)
func TestFindLiteralSecretsMatchesOnlyTheValueOfAssignmentsBearerAndURLs(t *testing.T) {
	bearerValue := "abcdEFGH" + "12345678"
	testCases := []struct {
		name  string
		rule  string
		text  string
		value string
	}{
		{"password assignment", sharedmodels.SecretRuleCredentialAssignment, "login password=" + "hunter22" + " done", "hunter22"},
		{"quoted json key", sharedmodels.SecretRuleCredentialAssignment, `{"api-key": "` + "Zq9xLm2pQr" + `"}`, "Zq9xLm2pQr"},
		{"bearer", sharedmodels.SecretRuleBearerToken, "Authorization: Bearer " + bearerValue + " end", bearerValue},
		{"url password", sharedmodels.SecretRuleURLCredentials, "https://u:" + "pa55w0rdpa55" + "@host/x", "pa55w0rdpa55"},
	}
	for _, testCase := range testCases {
		match := secretFindOneMatch(t, testCase.text)
		if match.Rule != testCase.rule {
			t.Errorf("%s: expected rule %s, got %s", testCase.name, testCase.rule, match.Rule)
		}
		if testCase.text[match.Start:match.End] != testCase.value {
			t.Errorf("%s: expected value only, got %q", testCase.name, testCase.text[match.Start:match.End])
		}
	}
}

// Review F03 (PRD §14, orchestrator decision 2026-12-09, D44): rule 12 also finds env-style credential names,
// and still matches only the value.
func TestFindLiteralSecretsMatchesEnvironmentStyleCredentialAssignments(t *testing.T) {
	value := "hunter22" + "x"
	keyNames := []string{"DB_PASSWORD", "AWS_SECRET_ACCESS_KEY", "OPENAI_API_KEY", "access_token", "github-token"}
	for _, keyName := range keyNames {
		t.Run(keyName, func(t *testing.T) {
			text := "export " + keyName + "=" + value + " done"

			match := secretFindOneMatch(t, text)

			if match.Rule != sharedmodels.SecretRuleCredentialAssignment {
				t.Errorf("expected rule %s, got %s", sharedmodels.SecretRuleCredentialAssignment, match.Rule)
			}
			if text[match.Start:match.End] != value {
				t.Errorf("expected the value only, got %q", text[match.Start:match.End])
			}
		})
	}
}

// Review F03 (PRD §14, orchestrator decision 2026-12-09, D44): a credential word inside a longer word is not a key.
func TestFindLiteralSecretsIgnoresLookAlikeCredentialNames(t *testing.T) {
	for _, text := range []string{"tokens_used=" + "12345678", "secretary_name=" + "abcdefghij"} {
		t.Run(text, func(t *testing.T) {
			secretExpectNoMatches(t, text)
		})
	}
}

// T08 (E10): length boundaries of the assignment, bearer and URL rules.
func TestFindLiteralSecretsLengthBoundaries(t *testing.T) {
	secretExpectNoMatches(t, "password="+"hunter2")
	match := secretFindOneMatch(t, "password="+"hunter22")
	if match.End-match.Start != 8 {
		t.Errorf("expected an 8 character value, got %d", match.End-match.Start)
	}
	secretExpectNoMatches(t, "Bearer "+strings.Repeat("a", 15))
	bearerMatch := secretFindOneMatch(t, "Bearer "+strings.Repeat("a", 16))
	if bearerMatch.Rule != sharedmodels.SecretRuleBearerToken {
		t.Errorf("unexpected rule %s", bearerMatch.Rule)
	}
	// The URL password rule has no minimum length (rule 11 has no {n,}), so a short password is still hidden.
	urlText := "https://u:" + "abc" + "@host/x"
	urlMatch := secretFindOneMatch(t, urlText)
	if urlText[urlMatch.Start:urlMatch.End] != "abc" {
		t.Errorf("expected the short URL password to match, got %q", urlText[urlMatch.Start:urlMatch.End])
	}
}

// T08 (E11): a long mixed value after apikey= is hidden whichever rule wins; the value never survives.
func TestRedactTextHidesLongValueAfterApiKeyAssignment(t *testing.T) {
	value := secretFixtureHighEntropyToken() + "hJ4kL8nP"
	redacted := shared.RedactText("apikey="+value+" tail", nil)
	if strings.Contains(redacted, value) {
		t.Errorf("the value leaked: %q", redacted)
	}
	if !strings.Contains(redacted, shared.RedactionMarker) || !strings.HasSuffix(redacted, " tail") {
		t.Errorf("unexpected output %q", redacted)
	}
}

// T08 (E20): URLs without a password are not credentials.
func TestFindLiteralSecretsIgnoresURLsWithoutPassword(t *testing.T) {
	secretExpectNoMatches(t, "https://user@host/path")
	secretExpectNoMatches(t, "ssh://git@github.com/org/repo.git")
	secretExpectNoMatches(t, "http://example.com:8080/path")
}

// T09 (R07, E08, E11)
func TestFindLiteralSecretsIgnoresSecretReferencesAndTheMarker(t *testing.T) {
	texts := []string{
		"token: $X_TOKEN",
		"password=!op-read-secret-xyz",
		"password=$LONG_ENV_NAME_VALUE",
		"Bearer $TOKEN",
		"key=[REDACTED]",
		"password=[REDACTED]",
		"https://bot:[REDACTED]@example.com/repo",
	}
	for _, text := range texts {
		secretExpectNoMatches(t, text)
	}
}

// T10 (R08)
func TestFindLiteralSecretsFlagsHighEntropyTokens(t *testing.T) {
	token32 := secretFixtureHighEntropyToken()
	token40 := token32 + "hJ4kL8nP"
	token31 := token32[:31]
	for _, token := range []string{token32, token40} {
		text := "value " + token + " end"
		match := secretFindOneMatch(t, text)
		if match.Rule != sharedmodels.SecretRuleHighEntropyString || text[match.Start:match.End] != token {
			t.Errorf("expected the whole %d character token, got %+v", len(token), match)
		}
	}
	secretExpectNoMatches(t, "value "+token31+" end")
}

// T10 (E12): the edges of the entropy rule.
func TestFindLiteralSecretsHighEntropyEdges(t *testing.T) {
	missingDigit := "aBcDeFgHiJkLmNoPqRsTuVwXyZaBcDeF"
	missingUpper := strings.ToLower(secretFixtureHighEntropyToken())
	missingLower := strings.ToUpper(secretFixtureHighEntropyToken())
	lowEntropy := strings.Repeat("Aa1", 11)
	for _, token := range []string{missingDigit, missingUpper, missingLower, lowEntropy} {
		secretExpectNoMatches(t, "value "+token+" end")
	}

	paddedToken := secretFixtureHighEntropyToken() + "=="
	text := "value " + paddedToken + " end"
	match := secretFindOneMatch(t, text)
	if text[match.Start:match.End] != paddedToken {
		t.Errorf("expected the padding to be part of the run, got %q", text[match.Start:match.End])
	}
}

// T11 (R08)
func TestShannonEntropyOfKnownStrings(t *testing.T) {
	testCases := []struct {
		token    string
		expected float64
	}{
		{"aaaa", 0},
		{"ab", 1},
		{"abcd", 2},
	}
	for _, testCase := range testCases {
		actual := shared.ShannonEntropy(testCase.token)
		if math.Abs(actual-testCase.expected) > 1e-9 {
			t.Errorf("entropy of %q: expected %v, got %v", testCase.token, testCase.expected, actual)
		}
	}
}

// T12 (R09, E09, E14, E19, E20)
func TestFindLiteralSecretsIgnoresCommonIdentifiers(t *testing.T) {
	texts := []string{
		"task-force-assignment-12345678901",
		strings.Repeat("0123456789abcdef", 4),
		strings.Repeat("0123456789ABCDEF", 4),
		"123e4567-e89b-12d3-a456-426614174000",
		"run-20261128T090000-ab12cd",
		"docs/features/002-forge-v1/specs/S13-secrets-redaction.md",
		"TestFindLiteralSecretsMatchesOnlyTheValueOfAssignmentsBearerAndURLs",
		"claude-opus-5-5",
		"sk-some-long-name-here",
		"max_tokens=10000000",
		"tokens=abcdefghij",
		"token_count=12345678",
		"secret_name=abcdefghij",
		"hash $X and !echo hello",
	}
	for _, text := range texts {
		secretExpectNoMatches(t, text)
	}
}

// T13 (R10, E06)
func TestFindLiteralSecretsMergesOverlapsAndSortsByStart(t *testing.T) {
	anthropicKey := secretFixtureAnthropicKey()
	merged := secretFindOneMatch(t, "x "+anthropicKey+" y")
	if merged.Rule != sharedmodels.SecretRuleAnthropicAPIKey {
		t.Errorf("expected the first rule to win, got %s", merged.Rule)
	}

	stripeKey := secretFixtureStripeKey()
	text := stripeKey + " and " + anthropicKey
	matches := shared.NewSecretScanner().FindLiteralSecrets(text)
	if len(matches) != 2 {
		t.Fatalf("expected two matches, got %+v", matches)
	}
	if matches[0].Start >= matches[1].Start {
		t.Errorf("matches are not sorted: %+v", matches)
	}
	if matches[0].Rule != sharedmodels.SecretRuleStripeSecretKey || matches[1].Rule != sharedmodels.SecretRuleAnthropicAPIKey {
		t.Errorf("unexpected rules %+v", matches)
	}
}

// T13 (R10): a value matched by the assignment rule and the entropy rule merges into one match.
func TestFindLiteralSecretsMergesTouchingMatches(t *testing.T) {
	text := "token=" + secretFixtureHighEntropyToken() + "hJ4kL8nP"
	matches := shared.NewSecretScanner().FindLiteralSecrets(text)
	for index := 1; index < len(matches); index++ {
		if matches[index-1].End >= matches[index].Start {
			t.Errorf("matches overlap or touch after merging: %+v", matches)
		}
	}
}

// T14 (R11)
func TestRedactTextReplacesEachSecretWithMarker(t *testing.T) {
	first := "calling api with key=" + secretFixtureAnthropicKey() + " for project demo, token: $X_TOKEN"
	expectedFirst := "calling api with key=[REDACTED] for project demo, token: $X_TOKEN"
	if actual := shared.RedactText(first, shared.NewSecretScanner()); actual != expectedFirst {
		t.Errorf("expected %q, got %q", expectedFirst, actual)
	}
	second := `level=INFO msg="pushed" url=https://bot:` + "hunter2" + "hunter2" + "@example.com/repo"
	expectedSecond := `level=INFO msg="pushed" url=https://bot:[REDACTED]@example.com/repo`
	if actual := shared.RedactText(second, shared.NewSecretScanner()); actual != expectedSecond {
		t.Errorf("expected %q, got %q", expectedSecond, actual)
	}
}

// T15 (R11, E10, E12, E22)
func TestRedactTextLeavesCleanTextAndUnicodeUnchanged(t *testing.T) {
	cleanTexts := []string{"", "just a normal line", "clé ✓ 名前 no secrets"}
	for _, text := range cleanTexts {
		if actual := shared.RedactText(text, shared.NewSecretScanner()); actual != text {
			t.Errorf("expected %q unchanged, got %q", text, actual)
		}
	}

	text := "clé=" + secretFixtureAnthropicKey() + " ✓ done"
	actual := shared.RedactText(text, shared.NewSecretScanner())
	if actual != "clé=[REDACTED] ✓ done" {
		t.Errorf("unexpected output %q", actual)
	}
	if !utf8.ValidString(actual) {
		t.Error("output is not valid UTF-8")
	}

	invalidBytes := "\xff\x00 keep " + secretFixtureAnthropicKey()
	if actual := shared.RedactText(invalidBytes, shared.NewSecretScanner()); actual != "\xff\x00 keep [REDACTED]" {
		t.Errorf("invalid bytes must pass through, got %q", actual)
	}
}

// T15 (E23): a large text is handled in reasonable time, with many matches and an open PEM block.
func TestRedactTextHandlesLargeTexts(t *testing.T) {
	startedAt := time.Now()
	anthropicKey := secretFixtureAnthropicKey()
	largeText := strings.Repeat("lorem ipsum dolor sit amet ", 40000) + anthropicKey
	if actual := shared.RedactText(largeText, nil); strings.Contains(actual, anthropicKey) {
		t.Error("the key in a large text leaked")
	}
	manyMatches := strings.Repeat(anthropicKey+" ", 2000)
	if actual := shared.RedactText(manyMatches, nil); strings.Contains(actual, anthropicKey) {
		t.Error("a key in a text with many matches leaked")
	}
	openBlock := secretFixturePrivateKeyBegin() + "\n" + strings.Repeat("MIIBabcd\n", 100000)
	if actual := shared.RedactText(openBlock, nil); strings.Contains(actual, "MIIBabcd") {
		t.Error("an open private key block leaked")
	}
	timeLimit := 30 * time.Second * secretScannerTimeLimitFactor
	if time.Since(startedAt) > timeLimit {
		t.Errorf("redaction took too long: %v", time.Since(startedAt))
	}
}

// T16 (R11, E24)
func TestRedactTextIsIdempotent(t *testing.T) {
	scanner := shared.NewSecretScanner()
	for _, row := range secretPrefixRows() {
		text := "found " + row.value + " in the log"
		once := shared.RedactText(text, scanner)
		twice := shared.RedactText(once, scanner)
		if once != twice {
			t.Errorf("%s: not idempotent: %q then %q", row.name, once, twice)
		}
	}
	randomToken := "aB3dE6gH9jK2" + "mN5pQ8sT1vW4" + "yZ7bC0dF"
	joinedText := "sk-ant-" + strings.Repeat("a1B2", 10) + "=" + randomToken
	joinedOnce := shared.RedactText(joinedText, scanner)
	if strings.Contains(joinedOnce, randomToken) {
		t.Errorf("the token joined by '=' leaked: %q", joinedOnce)
	}
	if joinedTwice := shared.RedactText(joinedOnce, scanner); joinedOnce != joinedTwice {
		t.Errorf("joined token: not idempotent: %q then %q", joinedOnce, joinedTwice)
	}
	urlText := "!token: https://u:abc.\"xY7@h/"
	urlOnce := shared.RedactText(urlText, scanner)
	if urlTwice := shared.RedactText(urlOnce, scanner); urlOnce != urlTwice {
		t.Errorf("url text: not idempotent: %q then %q", urlOnce, urlTwice)
	}
	alreadyRedacted := "key=[REDACTED][REDACTED]"
	if actual := shared.RedactText(alreadyRedacted, scanner); actual != alreadyRedacted {
		t.Errorf("expected %q unchanged, got %q", alreadyRedacted, actual)
	}
	gluedText := secretFixtureGoogleKey() + secretFixtureAnthropicKey()
	gluedOnce := shared.RedactText(gluedText, scanner)
	if strings.Contains(gluedOnce, secretFixtureAnthropicKey()) {
		t.Errorf("the key glued after a Google key leaked: %q", gluedOnce)
	}
	if gluedTwice := shared.RedactText(gluedOnce, scanner); gluedOnce != gluedTwice {
		t.Errorf("glued keys: not idempotent: %q then %q", gluedOnce, gluedTwice)
	}
	manyGluedText := "x " + strings.Repeat(secretFixtureGoogleKey(), 5) + " y"
	manyGluedOnce := shared.RedactText(manyGluedText, scanner)
	if strings.Contains(manyGluedOnce, "AI"+"za") {
		t.Errorf("a key in a chain of five glued Google keys leaked: %q", manyGluedOnce)
	}
	if manyGluedTwice := shared.RedactText(manyGluedOnce, scanner); manyGluedOnce != manyGluedTwice {
		t.Errorf("five glued keys: not idempotent: %q then %q", manyGluedOnce, manyGluedTwice)
	}
	endlessGluedOnce := shared.RedactText(strings.Repeat(secretFixtureGoogleKey(), 40), scanner)
	if endlessGluedOnce != shared.RedactionMarker {
		t.Errorf("a chain longer than the pass limit must be hidden whole, got %q", endlessGluedOnce)
	}
	plainPassword := "hunter2" + "hunter2"
	afterMarkerOnce := shared.RedactText("password=[REDACTED]"+plainPassword, scanner)
	if strings.Contains(afterMarkerOnce, plainPassword) {
		t.Errorf("the value after a literal marker leaked: %q", afterMarkerOnce)
	}
	if afterMarkerTwice := shared.RedactText(afterMarkerOnce, scanner); afterMarkerOnce != afterMarkerTwice {
		t.Errorf("value after marker: not idempotent: %q then %q", afterMarkerOnce, afterMarkerTwice)
	}
}

// R13 (review F01): the log handler hides a key glued after a Google key, like RedactText does.
func TestRedactingLoggerHidesKeyGluedAfterGoogleKey(t *testing.T) {
	var buffer bytes.Buffer
	gluedKeys := secretFixtureGoogleKey() + secretFixtureAnthropicKey()
	redactingLogger := logger.NewRedactingWithWriter(&buffer, "info", shared.NewSecretScanner())

	redactingLogger.Info("calling "+gluedKeys, "value", gluedKeys)

	logLine := buffer.String()
	if strings.Contains(logLine, secretFixtureAnthropicKey()) || strings.Contains(logLine, "sk-"+"ant-") {
		t.Errorf("the glued key leaked into the log: %q", logLine)
	}
	if !strings.Contains(logLine, `msg="calling [REDACTED][REDACTED]"`) || !strings.Contains(logLine, "value=[REDACTED][REDACTED]") {
		t.Errorf("expected the log to match RedactText, got %q", logLine)
	}
}

// T17 (R12, E13)
func TestRedactTextWithNilScannerUsesDefaultScanner(t *testing.T) {
	anthropicKey := secretFixtureAnthropicKey()
	actual := shared.RedactText("x "+anthropicKey, nil)
	if actual != "x [REDACTED]" {
		t.Errorf("expected the default scanner to be used, got %q", actual)
	}
}

// T17 (D13, E40): no test file of S13 holds a secret-shaped literal; the real scanner is the judge.
func TestSecretTestFilesContainNoSecretShapedLiterals(t *testing.T) {
	testFiles := []string{
		"secret_scanner_test.go",
		filepath.Join("..", "..", "validators", "secret_validators_test.go"),
		filepath.Join("..", "..", "logger", "redacting_handler_test.go"),
	}
	strongRules := map[string]bool{
		sharedmodels.SecretRuleAnthropicAPIKey: true, sharedmodels.SecretRuleOpenAIAPIKey: true,
		sharedmodels.SecretRuleGitHubToken: true, sharedmodels.SecretRuleAWSAccessKeyID: true,
		sharedmodels.SecretRuleSlackToken: true, sharedmodels.SecretRuleGoogleAPIKey: true,
		sharedmodels.SecretRuleStripeSecretKey: true, sharedmodels.SecretRulePrivateKeyBlock: true,
		sharedmodels.SecretRuleJSONWebToken: true, sharedmodels.SecretRuleHighEntropyString: true,
	}
	for _, testFile := range testFiles {
		content, err := os.ReadFile(testFile)
		if err != nil {
			t.Fatalf("cannot read %s: %v", testFile, err)
		}
		text := string(content)
		for _, match := range shared.NewSecretScanner().FindLiteralSecrets(text) {
			if strongRules[match.Rule] {
				t.Errorf("%s holds a secret-shaped literal (%s) at byte %d", testFile, match.Rule, match.Start)
			}
		}
	}
}

// ADR 0008: an OpenRouter key (sk-or-v1-…) is a literal secret: the scanner finds it and RedactText hides it whole.
func TestSecretScannerFindsAndRedactsAnOpenRouterKey(t *testing.T) {
	text := "ANTHROPIC_AUTH_TOKEN " + testutil.TestOpenRouterAPIKey + " was used"

	matches := shared.NewSecretScanner().FindLiteralSecrets(text)
	redacted := shared.RedactText(text, nil)

	if len(matches) == 0 {
		t.Fatalf("expected the OpenRouter key to be found in %q", text)
	}
	if strings.Contains(redacted, "sk-or-v1") || strings.Contains(redacted, "0123456789abcdef") {
		t.Errorf("expected the key hidden, got %q", redacted)
	}
}

// SI-3 (feature 013): the id in a Google Docs, Sheets or Drive link is no secret; the same id anywhere else still is.
func TestScannerDoesNotFlagAGoogleSheetsLink(t *testing.T) {
	documentID := "1" + secretFixtureHighEntropyToken() + "hJ4kL8nPq2Z"
	for _, link := range []string{
		"https://docs.google.com/spreadsheets/d/" + documentID + "/edit#gid=0",
		"https://docs.google.com/document/d/" + documentID,
		"https://drive.google.com/file/d/" + documentID + "/view",
		"https://drive.google.com/drive/folders/" + documentID,
		`{"url": "https://docs.google.com/spreadsheets/d/1Ab-` + documentID + `/export?format=csv"}`,
	} {
		secretExpectNoMatches(t, link)
	}

	flaggedTexts := map[string]string{
		"token=" + documentID:                 sharedmodels.SecretRuleHighEntropyString,
		"token: " + documentID:                sharedmodels.SecretRuleCredentialAssignment,
		"value " + documentID:                 sharedmodels.SecretRuleHighEntropyString,
		"https://example.com/d/" + documentID: sharedmodels.SecretRuleHighEntropyString,
		"https://docs.google.com/spreadsheets/d/" + documentID + "=" + "aB3": sharedmodels.SecretRuleHighEntropyString,
		"https://docs.google.com/spreadsheets/d/abc/edit?key=" + documentID:  sharedmodels.SecretRuleHighEntropyString,
	}
	for text, rule := range flaggedTexts {
		if match := secretFindOneMatch(t, text); match.Rule != rule {
			t.Errorf("%q: expected rule %s, got %s", text, rule, match.Rule)
		}
	}
}

// SI-3 (feature 013): a key with a known prefix is found inside a Google link too.
func TestScannerFindsAKnownKeyInsideAGoogleLink(t *testing.T) {
	match := secretFindOneMatch(t, "https://docs.google.com/spreadsheets/d/"+secretFixtureAnthropicKey())

	if match.Rule != sharedmodels.SecretRuleAnthropicAPIKey {
		t.Errorf("expected rule %s, got %s", sharedmodels.SecretRuleAnthropicAPIKey, match.Rule)
	}
}

// SI-4 (feature 013): the secret part of a Slack webhook address is found and hidden; an address without it is not.
func TestScannerFindsASlackWebhookAddress(t *testing.T) {
	secretPath := "T01234567/B01234567/" + strings.Repeat("aB3d", 6)
	text := "post to https://hooks.slack.com/services/" + secretPath + " now"

	match := secretFindOneMatch(t, text)

	if match.Rule != sharedmodels.SecretRuleSlackWebhook || text[match.Start:match.End] != secretPath {
		t.Errorf("expected rule %s on the secret part, got %+v", sharedmodels.SecretRuleSlackWebhook, match)
	}
	secretExpectNoMatches(t, "https://hooks.slack.com/services/$SLACK_WEBHOOK_PATH")
	secretExpectNoMatches(t, "https://hooks.slack.com/services/")
	secretExpectNoMatches(t, "see https://api.slack.com/messaging/webhooks")
}
