# S13 · Secrets redaction

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 2 · **Depends on:** S02
- **Requirements covered:** REQ-SAFE05
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge has no idea what a secret looks like. The only logger is a plain `slog.NewTextHandler` on stderr
(`internal/logger/logger.go:19-21`), built once in `internal/app/app.go:29`, and services log raw values and
raw error values (`internal/services/project_service.go:60`). The PRD requires that "secrets are stored as
references only; logs and reports are redacted" (PRD §14 Harness safety) and that config "holds references
($ENV, !command), not literals; redaction in diagnostics" (PRD §5.2 secret-handling). Later specs need three
shared pieces from this spec: a parser that tells a secret reference from a literal (intent and spec
validation, S23's lint rule L0-05), a scanner that finds literal secrets in any text (L0-05, event log S07,
reports S21), and a log handler that redacts every log line before it is written (05-architecture.md §8.3).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `ParseSecretReference` gets a value of the form `$NAME`, where NAME matches `[A-Za-z_][A-Za-z0-9_]*`, THE SYSTEM SHALL return a `SecretReference` with kind `environment`, `Name` = NAME, `Raw` = the value, and `true`. |
| R02 | WHEN `ParseSecretReference` gets a value that starts with `!` followed by a command that is not blank and has no line break or NUL byte, THE SYSTEM SHALL return a `SecretReference` with kind `command`, `Command` = the text after `!` with surrounding spaces trimmed, `Raw` = the value, and `true`. |
| R03 | IF the value is anything else (empty, a bare `$` or `!`, `$1ABC`, `${NAME}`, a leading or trailing space, a blank or multi-line command, or any literal) THEN `ParseSecretReference` SHALL return an empty `SecretReference` and `false`. |
| R04 | IF `RequireSecretReference(field, value)` gets a value that is not a secret reference THEN THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) for that field with reason `must be a secret reference ($NAME or !command), not a literal value`, and the error text SHALL NOT contain the value. |
| R05 | WHEN `FindLiteralSecrets` scans text that contains a value matching one of the prefix rules in §4 (Anthropic, OpenAI, GitHub, AWS access key id, Slack, Google API key, Stripe secret key, JWT) THE SYSTEM SHALL return one `SecretMatch` per value with the rule id and the byte range of the value. |
| R06 | WHEN the text contains a PEM block that starts with `-----BEGIN … PRIVATE KEY-----` THE SYSTEM SHALL match from the BEGIN line through the matching END line, or through the end of the text when no END line exists. |
| R07 | WHEN the text contains a `Bearer <token>`, a URL with `user:password@`, or a credential assignment (`password`, `passwd`, `pwd`, `secret`, `token`, `api_key`, `apikey`, `access_key`, `private_key`, `client_secret` followed by `:` or `=`) with a value of 8 or more characters THE SYSTEM SHALL match only the value part, except when that value is a secret reference (starts with `$` or `!`) or is the redaction marker. |
| R08 | WHEN the text contains a run of `[A-Za-z0-9+=]` characters that is at least 32 characters long, contains an uppercase letter, a lowercase letter and a digit, and has a Shannon entropy of at least 4.2 bits per character THE SYSTEM SHALL match it with rule `high_entropy_string`. |
| R09 | THE SYSTEM SHALL NOT match lowercase hex digests (sha256), UUIDs, run ids, file paths, Go identifiers, model names, or secret references (`$NAME`, `!command`). |
| R10 | WHEN matches overlap or touch THE SYSTEM SHALL merge them into one match that keeps the rule id of the match that starts first (ties: the longer one, then the earlier rule in §4 order), and SHALL return matches sorted by start offset. |
| R11 | WHEN `RedactText` is called THE SYSTEM SHALL replace every matched range with `[REDACTED]`, leave all other bytes unchanged, return clean text unchanged, and give the same result when run twice. |
| R12 | IF `RedactText` gets a nil scanner THEN THE SYSTEM SHALL use the default scanner from `NewSecretScanner()`. IF `NewRedactingHandler` (or `RedactWithFinder`) gets a nil finder THEN THE SYSTEM SHALL replace the whole message and every non-empty string, `error`, `fmt.Stringer` and other `any` value with `[REDACTED]` (it cannot scan, so it hides; fail closed). |
| R13 | WHEN the redacting handler handles a record THE SYSTEM SHALL pass to the next handler a new record with the same time, level and PC, the message redacted, and every attribute redacted: string values through `RedactText`; `error`, `fmt.Stringer` and other `any` values through `RedactText` of their string form (replaced by a string only when redaction changed it); `LogValuer` values resolved first; groups redacted recursively; numbers, booleans, times and durations unchanged. |
| R14 | WHEN an attribute key is a sensitive key name (`password`, `passwd`, `pwd`, `secret`, `token`, `api_key`, `apikey`, `access_key`, `private_key`, `client_secret`, `authorization`, `cookie`, compared case-insensitively with `-` treated as `_`) THE SYSTEM SHALL replace its whole value with `[REDACTED]`, unless the value is a string that is a secret reference. |
| R15 | WHEN `WithAttrs` is called on the redacting handler THE SYSTEM SHALL redact the attributes (R13, R14) before passing them to the next handler's `WithAttrs`, and return a redacting handler around the result; WHEN `WithGroup` is called with a non-empty name THE SYSTEM SHALL return a redacting handler around `next.WithGroup(name)`, and with an empty name the same handler. |
| R16 | THE SYSTEM SHALL answer `Enabled` exactly as the next handler does, and SHALL return the next handler's error from `Handle`. |
| R17 | WHEN `NewRedactingWithWriter(writer, level, scanner)` is called THE SYSTEM SHALL return a `*slog.Logger` whose text handler writes to `writer` at the level parsed like `logger.NewWithWriter`, wrapped in the redacting handler; `NewRedacting(level, scanner)` SHALL do the same on stderr. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | `ParseSecretReference` and `RequireSecretReference` live in `internal/validators` (the syntax check is a reusable one-rule check, no domain knowledge). | 06-contracts.md §5 S13 ("owner decides"); `internal/validators/string_validators.go:16-40` style |
| D02 | `SecretScanner`, `NewSecretScanner`, `RedactText` and `RedactionMarker` live in `internal/services` (`secret_scanner.go`). `internal/logger` **never imports `services`**: it declares its own one-method `LiteralSecretFinder` interface (the same shape S23 uses in `lintrules`), which `services.SecretScanner` satisfies. `logger` imports only `models`, `validators` and the standard library, so it stays a leaf, and services and their `package services` tests may import it (S24, S42 and S43 tests call `logger.NewWithWriter`). The one routine that replaces matched ranges is `logger.RedactWithFinder`; `services.RedactText` calls it. The marker constant lives in `models` so both packages use one value. | 06-contracts.md §5 S13; import graph in `.work/S13/findings.md`; S23 D07 (same pattern); review of S13 (import cycle `services` test → `logger` → `services`) |
| D03 | Environment names follow the portable shell rule `[A-Za-z_][A-Za-z0-9_]*`; no trimming of the value; `${NAME}` is not accepted. | PRD §5.2 (`$ENV`); 05-architecture.md §8.3 (`$ENV_NAME`); Q01 |
| D04 | S13 only parses references. It never runs a `!command` and never reads an environment variable. | PRD §14 ("stored as references only"); 08-workflow.md row S13 (no resolver owned) |
| D05 | `SecretMatch` holds the rule id and byte offsets only, never the secret text, so a match can be logged, put in a lint finding or a report safely. | 05-architecture.md §8.3 |
| D06 | Prefix rules follow gitleaks' rule set, with looser minimum lengths so truncated keys are still caught (fail closed); no entropy check on prefix rules. | https://raw.githubusercontent.com/gitleaks/gitleaks/master/config/gitleaks.toml (research #3); 05-architecture.md §8.1 |
| D07 | Values that are secret references (`$…`, `!…`) and the marker itself are never reported by the assignment, bearer and URL rules. | https://github.com/Yelp/detect-secrets (`is_prefixed_with_dollar_sign`, research #1); gitleaks global allowlist `$VAR` (research #3) |
| D08 | High-entropy rule: token = run of `[A-Za-z0-9+=]`, length ≥ 32, has upper + lower + digit, entropy ≥ 4.2 bits/char. No hex-entropy rule, because Forge logs sha256 spec hashes (`SpecHash`, 06-contracts.md §5 S21) and they must stay readable. | research #1 + local calibration in `.work/S13/research.md` (98.9% of random 32-char keys caught, 0 of the sample identifiers) |
| D09 | The redaction marker is the constant `[REDACTED]` (no rule id in the output, so the output does not tell an attacker which kind of key leaked). | 05-architecture.md §8.3; Q04 |
| D10 | The handler builds a fresh record with `slog.NewRecord` and walks `record.Attrs`; it never mutates the incoming record; it resolves `LogValuer` with `Value.Resolve`; `WithGroup("")` returns the receiver. | https://pkg.go.dev/log/slog (research #2) |
| D11 | A nil scanner means the default scanner, never "no redaction". | 05-architecture.md §8.1 (fail closed) |
| D12 | Key-based redaction (R14) on top of value scanning, because a short password under `password=` has no pattern to find. | PRD §14 ("logs and reports are redacted"); gitleaks keyword rule (research #3) |
| D13 | Test fixtures are synthetic and built by string concatenation at run time (`"sk-" + "ant-" + strings.Repeat("a1B2", 10)`), so no secret-shaped literal sits in the repo. | `.claude/rules/simple-code.md` ("No secrets in … test fixtures") |
| D14 | Rule list is built inside `NewSecretScanner` (compiled once per scanner), not kept in a package-level slice. | `.claude/rules/simple-code.md` (no global mutable state) |

## 4. Contracts
Refines 06-contracts.md §5 S13. Names there are kept; this section adds kinds, rule ids, `RequireSecretReference`,
`RedactionMarker`, `NewSecretScanner`, `NewRedacting`, `NewRedactingWithWriter`, `RedactWithFinder`. The handler's
parameter type is `logger.LiteralSecretFinder` instead of `SecretScanner` (same method set, so callers that pass a
`services.SecretScanner` compile unchanged; D02).

```go
// internal/models/secret.go
package models

// SecretReferenceKind says how a secret reference is resolved at run time.
type SecretReferenceKind string

const (
    SecretReferenceKindEnvironment SecretReferenceKind = "environment" // "$NAME"
    SecretReferenceKindCommand     SecretReferenceKind = "command"     // "!command"
)

// SecretReference is a pointer to a secret, never the secret itself.
type SecretReference struct {
    Kind    SecretReferenceKind `json:"kind" yaml:"kind"`
    Name    string              `json:"name,omitempty" yaml:"name,omitempty"`       // set when Kind is environment
    Command string              `json:"command,omitempty" yaml:"command,omitempty"` // set when Kind is command
    Raw     string              `json:"raw" yaml:"raw"`                             // the reference as written
}

// SecretRedactionMarker replaces every literal secret in redacted text.
const SecretRedactionMarker = "[REDACTED]"

// SecretMatch is one literal secret found in a text. It never holds the secret text.
type SecretMatch struct {
    Rule  string `json:"rule" yaml:"rule"`   // one of the SecretRule… ids
    Start int    `json:"start" yaml:"start"` // byte offset, inclusive
    End   int    `json:"end" yaml:"end"`     // byte offset, exclusive
}

// Rule ids, in the order the scanner applies them (this order breaks ties, R10).
const (
    SecretRuleAnthropicAPIKey      = "anthropic_api_key"
    SecretRuleOpenAIAPIKey         = "openai_api_key"
    SecretRuleGitHubToken          = "github_token"
    SecretRuleAWSAccessKeyID       = "aws_access_key_id"
    SecretRuleSlackToken           = "slack_token"
    SecretRuleGoogleAPIKey         = "google_api_key"
    SecretRuleStripeSecretKey      = "stripe_secret_key"
    SecretRulePrivateKeyBlock      = "private_key_block"
    SecretRuleJSONWebToken         = "json_web_token"
    SecretRuleBearerToken          = "bearer_token"
    SecretRuleURLCredentials       = "url_credentials"
    SecretRuleCredentialAssignment = "credential_assignment"
    SecretRuleHighEntropyString    = "high_entropy_string"
)
```

```go
// internal/validators/secret_validators.go
// ParseSecretReference reads "$NAME" or "!command". It returns false for anything else.
func ParseSecretReference(value string) (models.SecretReference, bool)
// RequireSecretReference fails with ErrInvalidInput when the value is not a secret reference.
// The error never contains the value.
func RequireSecretReference(field string, value string) error
```

```go
// internal/services/secret_scanner.go
// RedactionMarker replaces every literal secret in redacted text.
const RedactionMarker = models.SecretRedactionMarker

// SecretScanner finds literal secrets in text.
type SecretScanner interface {
    FindLiteralSecrets(text string) []models.SecretMatch // sorted by Start, merged; nil or empty both mean none
}
// NewSecretScanner builds the default scanner with every rule below.
func NewSecretScanner() SecretScanner
// RedactText replaces every match with RedactionMarker. A nil scanner means NewSecretScanner().
// It calls logger.RedactWithFinder, so there is one replacement routine.
func RedactText(text string, scanner SecretScanner) string
```

```go
// internal/logger/redacting_handler.go  (imports models, validators and stdlib only; never services)
// LiteralSecretFinder finds literal secrets in text. services.SecretScanner (S13) satisfies it.
type LiteralSecretFinder interface {
    FindLiteralSecrets(text string) []models.SecretMatch
}
// RedactWithFinder replaces every range the finder returns with models.SecretRedactionMarker.
// It sorts a copy of the matches and skips overlaps, so a fake finder cannot break it.
// A nil finder hides the whole text (non-empty text → the marker).
func RedactWithFinder(text string, finder LiteralSecretFinder) string
// NewRedactingHandler wraps next so that every message and attribute is redacted first.
// A nil finder hides every message and text value (R12). Wiring passes services.NewSecretScanner().
func NewRedactingHandler(next slog.Handler, finder LiteralSecretFinder) slog.Handler
// NewRedacting is logger.New with redaction (stderr, text format).
func NewRedacting(level string, finder LiteralSecretFinder) *slog.Logger
// NewRedactingWithWriter is logger.NewWithWriter with redaction.
func NewRedactingWithWriter(writer io.Writer, level string, finder LiteralSecretFinder) *slog.Logger

type redactingHandler struct { next slog.Handler; finder LiteralSecretFinder }
// Enabled, Handle, WithAttrs, WithGroup implement slog.Handler (R13–R16).
```

**Scanner rules** (Go RE2 syntax; the value part is the whole match unless a group is named):

| # | rule id | pattern | matched range |
|---|---|---|---|
| 1 | `anthropic_api_key` | `\bsk-ant-[A-Za-z0-9_-]{20,}` | whole |
| 2 | `openai_api_key` | `\bsk-(?:proj-\|svcacct-\|admin-)?[A-Za-z0-9_-]{20,}` | whole |
| 3 | `github_token` | `\b(?:gh[pousr]_[A-Za-z0-9]{30,}\|github_pat_[A-Za-z0-9_]{30,})` | whole |
| 4 | `aws_access_key_id` | `\b(?:AKIA\|ASIA\|ABIA\|ACCA)[A-Z2-7]{16}\b` | whole |
| 5 | `slack_token` | `\bxox[abposr]-[A-Za-z0-9-]{10,}` | whole |
| 6 | `google_api_key` | `\bAIza[A-Za-z0-9_-]{35}` | whole |
| 7 | `stripe_secret_key` | `\b(?:sk\|rk)_(?:test\|live\|prod)_[A-Za-z0-9]{10,}` | whole |
| 8 | `private_key_block` | `-----BEGIN[ A-Z0-9_-]{0,100}PRIVATE KEY(?: BLOCK)?-----(?s:.*?)(?:-----END[ A-Z0-9_-]{0,100}PRIVATE KEY(?: BLOCK)?-----\|\z)` | whole |
| 9 | `json_web_token` | `\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}` | whole |
| 10 | `bearer_token` | `(?i)\bbearer\s+([A-Za-z0-9._~+/-]{16,}=*)` | group 1 |
| 11 | `url_credentials` | `[A-Za-z][A-Za-z0-9+.-]*://[^\s:/@]+:([^\s/@]+)@` | group 1 |
| 12 | `credential_assignment` | `(?i)\b(?:password\|passwd\|pwd\|secret\|token\|api[_-]?key\|access[_-]?key\|private[_-]?key\|client[_-]?secret)\b["']?\s*[:=]\s*["']?([^\s"',;]{8,})` | group 1 |
| 13 | `high_entropy_string` | runs of `[A-Za-z0-9+=]+`, then the R08 checks in code | whole run |

In this table `\|` stands for the regex `|` (escaped for Markdown). The leading `\b` keeps words such as
`task-force-…` from matching rule 2. Rules 10–12 skip a value that starts with `$` or `!` or equals `[REDACTED]` (D07). Shannon entropy is
`-Σ p·log2(p)` over the byte counts of the token (`secret_scanner_entropy.go`).

**Example** (input → `RedactText` output; key shortened here, real fixtures are built by concatenation):
```
in:  calling api with key=sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2 for project demo, token: $X_TOKEN
out: calling api with key=[REDACTED] for project demo, token: $X_TOKEN
in:  level=INFO msg="pushed" url=https://bot:hunter2hunter2@example.com/repo
out: level=INFO msg="pushed" url=https://bot:[REDACTED]@example.com/repo
```

Errors: none new. `RequireSecretReference` returns the existing `apperrors.ErrInvalidInput` (exit 2,
`internal/apperrors/validation_errors.go:6`). No command, no file, no env var, no exit code is added.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/secret.go | new | model | `SecretReferenceKind`, `SecretReference`, `SecretMatch`, `SecretRedactionMarker`, rule id constants | internal/models/project_state.go |
| 2 | internal/validators/secret_validators.go | new | validator | `ParseSecretReference`, `RequireSecretReference`, package-level compiled `environmentNamePattern` | internal/validators/string_validators.go |
| 3 | internal/validators/secret_validators_test.go | new | test | T01–T04 | internal/validators/string_validators_test.go |
| 4 | internal/services/secret_scanner_rules.go | new | service | `secretPatternRule{ruleID, pattern *regexp.Regexp, valueGroup int, skipReferences bool}`; `newSecretPatternRules()` returns the 12 pattern rules in §4 order | internal/validators/string_validators.go (regexp style) |
| 5 | internal/services/secret_scanner_entropy.go | new | service | `shannonEntropy(token string) float64`, `isHighEntropyToken(token string) bool`, `findHighEntropyTokens(text string) []models.SecretMatch`; constants `minimumHighEntropyLength = 32`, `minimumEntropyBitsPerCharacter = 4.2` | — |
| 6 | internal/services/secret_scanner.go | new | service | `SecretScanner`, `literalSecretScanner`, `NewSecretScanner`, `FindLiteralSecrets` (apply rules → collect → `sortAndMergeMatches`), `RedactText` (nil → default scanner, then `logger.RedactWithFinder`), `RedactionMarker`. No logging (pure, called from inside the logger) | internal/services/project_service.go (interface + unexported impl + constructor) |
| 7 | internal/services/secret_scanner_test.go | new | test | T05–T17 | internal/services/project_service_test.go |
| 8 | internal/logger/redacting_handler.go | new | logger | `LiteralSecretFinder`, `RedactWithFinder`, `redactingHandler`, `NewRedactingHandler`, `NewRedacting`, `NewRedactingWithWriter`, `redactAttribute`, `redactAttributes`, `isSensitiveKeyName`. Imports `models` and `validators` only (D02) | internal/logger/logger.go |
| 9 | internal/logger/redacting_handler_test.go | new | test | T18–T30; a `recordingHandler` fake and a `fixedSecretScanner` fake in the test file | — |
| 10 | docs/features/002-forge-v1/built/S13-secrets-redaction.md | new | docs | what was built: names, rules, the import rule (D02) | — |

Function-size notes for the builder: `Handle` uses one function literal for `record.Attrs` (the slog API needs a
callback); everything else is plain loops. `redactAttribute` switches on `value.Kind()` with early returns.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `ParseSecretReference("")`, `"$"`, `"!"`, `"!   "` | `false`, empty reference |
| E02 | `"$1ABC"`, `"${X}"`, `"$X-Y"`, `" $X"`, `"$X "` | `false` (D03) |
| E03 | `"!op read\nop://x"` or a NUL byte in the command | `false` |
| E04 | `"!  op read op://vault/item  "` | kind `command`, `Command` = `op read op://vault/item`, `Raw` unchanged |
| E05 | `RequireSecretReference("api_key", <synthetic key>)` | `ErrInvalidInput`, exit 2, message `invalid api_key: must be a secret reference ($NAME or !command), not a literal value`, the key text absent |
| E06 | Anthropic key also matches the OpenAI rule | one merged match, rule `anthropic_api_key` (R10) |
| E07 | PEM BEGIN line with no END line | match runs to the end of the text (R06) |
| E08 | `token: $X_TOKEN`, `password=!op read x`, `Bearer $TOKEN` | no match (D07) |
| E09 | `task-force-assignment-12345678901`, sha256 hex, UUID, `run-20261128T090000-ab12cd`, `docs/features/002-forge-v1/specs/S13-secrets-redaction.md`, a 58-character Go test name, `claude-opus-5-5` | no match (R09) |
| E10 | text with multi-byte characters around a key (`"clé=… ✓"`) | byte offsets correct; non-secret bytes unchanged; output is valid UTF-8 |
| E11 | text already redacted (`key=[REDACTED]`) | `RedactText` returns it unchanged; `FindLiteralSecrets` returns none |
| E12 | empty text | no matches; `RedactText("")` = `""` |
| E13 | nil scanner given to `RedactText`; nil finder given to `NewRedactingHandler` | `RedactText`: default scanner used, a synthetic key is still redacted. Handler: message and every text value become `[REDACTED]`; numbers stay |
| E14 | attr `"error", errors.New("auth failed for " + key)` | value becomes string `auth failed for [REDACTED]` |
| E15 | attr whose value is a `LogValuer` returning a key | resolved, then redacted |
| E16 | key in a group two levels deep, or bound with `logger.With(...)` | redacted |
| E17 | attr `"password", "hunter2"` (7 chars, no pattern) | `[REDACTED]` by key (R14); `"Api-Key"` key also counts |
| E18 | attr `"token", "$GITHUB_TOKEN"` | kept as is (reference) |
| E19 | attr `"count", 3`, `"elapsed", time.Second`, `"ok", true` | unchanged types and values |
| E20 | next handler returns an error | `Handle` returns that error |

## 7. Test plan (TDD order)
Logger tests (`package logger`) never import `services` (that would be a cycle, D02). They use the `fixedSecretScanner`
fake, which flags a fixed word and synthetic keys built in the test, as the `LiteralSecretFinder`. The real scanner is
covered by the `secret_scanner_test.go` rows and end to end by T31.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | unit | TestParseSecretReferenceAcceptsEnvironmentAndCommandForms | internal/validators/secret_validators_test.go | table: `$X`, `$_A1`, `$lower_name`, `!op read op://v/i`, E04 trimming; kind, name, command, raw |
| T02 | R03 | unit | TestParseSecretReferenceRejectsLiteralsAndMalformedReferences | internal/validators/secret_validators_test.go | table: E01, E02, E03, a plain literal, a synthetic key |
| T03 | R04 | unit | TestRequireSecretReferenceRejectsLiteralWithoutEchoingIt | internal/validators/secret_validators_test.go | E05: `errors.As` ErrInvalidInput, field, reason, exit 2, value not in `err.Error()` |
| T04 | R04 | unit | TestRequireSecretReferenceAcceptsReferences | internal/validators/secret_validators_test.go | `$X` and `!cmd` → nil |
| T05 | R05 | unit | TestFindLiteralSecretsDetectsEveryPrefixRule | internal/services/secret_scanner_test.go | table, one row per rule 1–7 and 9: synthetic value inside a sentence → one match, right rule, `text[Start:End]` = the value |
| T06 | R06 | unit | TestFindLiteralSecretsMatchesWholePrivateKeyBlock | internal/services/secret_scanner_test.go | BEGIN…END block in the middle of text → one match covering both lines |
| T07 | R06 | unit | TestFindLiteralSecretsMatchesPrivateKeyBlockWithoutEndToEndOfText | internal/services/secret_scanner_test.go | E07 |
| T08 | R07 | unit | TestFindLiteralSecretsMatchesOnlyTheValueOfAssignmentsBearerAndURLs | internal/services/secret_scanner_test.go | table: `password=…`, `"api-key": "…"`, `Bearer …`, `https://u:p…@host`; range covers the value only |
| T09 | R07 | unit | TestFindLiteralSecretsIgnoresSecretReferencesAndTheMarker | internal/services/secret_scanner_test.go | E08, E11 |
| T10 | R08 | unit | TestFindLiteralSecretsFlagsHighEntropyTokens | internal/services/secret_scanner_test.go | two fixed 32- and 40-char mixed tokens (entropy ≥ 4.2) are matched; a 31-char one is not |
| T11 | R08 | unit | TestShannonEntropyOfKnownStrings | internal/services/secret_scanner_test.go | `"aaaa"` → 0, `"ab"` → 1, `"abcd"` → 2 (within 1e-9) |
| T12 | R09 | unit | TestFindLiteralSecretsIgnoresCommonIdentifiers | internal/services/secret_scanner_test.go | table E09 → zero matches each |
| T13 | R10 | unit | TestFindLiteralSecretsMergesOverlapsAndSortsByStart | internal/services/secret_scanner_test.go | E06 + two keys in reverse rule order → sorted, merged, rule of first |
| T14 | R11 | unit | TestRedactTextReplacesEachSecretWithMarker | internal/services/secret_scanner_test.go | the §4 examples (with full synthetic keys) give the exact outputs |
| T15 | R11 | unit | TestRedactTextLeavesCleanTextAndUnicodeUnchanged | internal/services/secret_scanner_test.go | E10, E12; `utf8.ValidString` on output |
| T16 | R11 | unit | TestRedactTextIsIdempotent | internal/services/secret_scanner_test.go | `RedactText(RedactText(x))` = `RedactText(x)` for every T05 row |
| T17 | R12 | unit | TestRedactTextWithNilScannerUsesDefaultScanner | internal/services/secret_scanner_test.go | E13 |
| T18 | R13 | unit | TestRedactingHandlerRedactsMessageAndStringAttributes | internal/logger/redacting_handler_test.go | real `slog.NewJSONHandler` on a buffer; parsed line has marker in `msg` and attr, no key text |
| T19 | R13 | unit | TestRedactingHandlerRedactsErrorAndStringerValues | internal/logger/redacting_handler_test.go | E14 and a `fmt.Stringer` |
| T20 | R13 | unit | TestRedactingHandlerResolvesLogValuersBeforeRedacting | internal/logger/redacting_handler_test.go | E15 |
| T21 | R13, R15 | unit | TestRedactingHandlerRedactsNestedGroupsAndBoundAttributes | internal/logger/redacting_handler_test.go | E16: `slog.Group` two deep, `logger.With(...)`, `logger.WithGroup("g")` |
| T22 | R13 | unit | TestRedactingHandlerKeepsNonStringValuesUnchanged | internal/logger/redacting_handler_test.go | E19 via `recordingHandler`: same `slog.Kind` and value |
| T23 | R13 | unit | TestRedactingHandlerKeepsTimeLevelAndPC | internal/logger/redacting_handler_test.go | `recordingHandler` sees the same time, level and PC as the input record; input record attrs unchanged |
| T24 | R14 | unit | TestRedactingHandlerRedactsSensitiveKeysWithoutAPattern | internal/logger/redacting_handler_test.go | table: E17 for `password`, `Api-Key`, `authorization`, `cookie`, `client_secret` |
| T25 | R14 | unit | TestRedactingHandlerKeepsReferencesUnderSensitiveKeys | internal/logger/redacting_handler_test.go | E18 |
| T26 | R15 | unit | TestRedactingHandlerWithEmptyGroupReturnsSameHandler | internal/logger/redacting_handler_test.go | `WithGroup("")` == receiver |
| T27 | R16 | unit | TestRedactingHandlerDelegatesEnabledAndHandleErrors | internal/logger/redacting_handler_test.go | `recordingHandler` at warn: `Enabled(info)` false; its error from Handle is returned (E20) |
| T28 | R12 | unit | TestRedactingHandlerWithNilFinderHidesAllText | internal/logger/redacting_handler_test.go | E13 for the handler and `RedactWithFinder(text, nil)`; also a fake finder returning unsorted, overlapping ranges gives valid output |
| T32 | R12 | unit | TestLoggerPackageDoesNotImportServices | internal/logger/redacting_handler_test.go | parse the package's non-test and test files with `go/parser` (`parser.ImportsOnly`) and assert no import path ends in `internal/services` (D02) |
| T29 | R13 | unit | TestRedactingHandlerUsesTheGivenScanner | internal/logger/redacting_handler_test.go | `fixedSecretScanner` that flags the word `banana` → `[REDACTED]` in output (the seam is swappable) |
| T30 | R17 | unit | TestNewRedactingWithWriterWritesRedactedTextAtLevel | internal/logger/redacting_handler_test.go | text output has marker; a debug line is dropped at level `warn` |
| T31 | R11, R13 | e2e (handed to wire-wave-2) | TestLogsNeverContainLiteralSecrets | tests/e2e/wave_02_e2e_test.go (S20) | real binary with `FORGE_LOG_LEVEL=debug`: a command whose log line carries a user-given value (e.g. a missing `--file` path that contains a synthetic `sk-ant-` key) → stderr contains `[REDACTED]` and not the key |

## 8. Out of scope
- Resolving references (reading env vars, running `!command`): the generated runtime and deploy specs own it.
- Wiring (S20 wire-wave-2): in `internal/app/app.go:29` replace `logger.New(level)` with
  `logger.NewRedacting(appConfig.LogLevel, services.NewSecretScanner())`; pass the same scanner to S07's
  `EventLogService` and to report writers. S13 adds no method shaped like S07's `EventRedactor` (`RedactText(text) string`),
  because `SecretScanner` keeps the one-method contract of 06-contracts §5 S13. S20 bridges the two in `app.go` with a small
  `scannerEventRedactor` struct whose `RedactText` calls `services.RedactText(text, scanner)`. Also wrap the CLI error line (`internal/cli/execute.go:48`) with
  `services.RedactText` (Q03).
- Lint rule L0-05 no-literal-secrets (S23), which uses `ParseSecretReference` on `WorkflowSpec.Secrets` and
  `FindLiteralSecrets` on spec text.
- Scanning files on disk, git history, or sidecar stdout; a user allowlist or `pragma` comments.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should `${NAME}` (brace form) be a valid reference? | No; only `$NAME` (PRD and architecture write `$ENV`) |
| Q02 | Any extra limits on `!command` (length, allowed programs)? | Not blank, single line, no NUL; nothing else (S13 never runs it) |
| Q03 | Should the one CLI error line (`execute.go:48`) be redacted? | Yes, recommended to S20 in §8; S13 does not own `execute.go` |
| Q04 | Should the marker name the rule (`[REDACTED:github_token]`)? | No, plain `[REDACTED]` (D09) |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/validators/... ./internal/services/... ./internal/logger/...
go test -run 'Secret|Redact' -count=1 ./internal/...
make verify
```

## 11. Research notes
- Skip `$VAR`-style values and template placeholders; no hex-entropy rule → D07, D08. See `.work/S13/research.md` #1.
- Wrapping handler: fresh record, resolve `LogValuer`, redact `WithAttrs`, `WithGroup("")` returns receiver → D10. See #2.
- Prefix rules from gitleaks, looser lengths, keyword assignment rule → D06, D12. See #3.
- Entropy threshold 4.2 / length 32 calibrated locally against real Forge identifiers → D08. See research.md "Local calibration".
