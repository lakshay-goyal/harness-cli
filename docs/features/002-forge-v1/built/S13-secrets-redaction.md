# S13 secrets-redaction: what was built

No command, file on disk, env var or exit code is added. S13 is a set of shared building blocks.

## Files by layer
- `internal/models/secret.go`: `SecretReference`, `SecretMatch`, `SecretRedactionMarker`, rule id constants.
- `internal/validators/secret_validators.go`: `ParseSecretReference` (`$NAME` or `!command`), `RequireSecretReference` (ErrInvalidInput, exit 2, never echoes the value), `CredentialKeySuffixes` and `IsCredentialKeyName` (env-style credential names, PRD §14).
- `internal/services/secret_scanner.go`: `SecretScanner`, `NewSecretScanner`, `RedactText`, `RedactionMarker`. The 12 pattern rules, the high-entropy rule, entropy maths and merging live in this one file (D39 merge of the three files in spec section 5).
- `internal/logger/redacting_handler.go`: `LiteralSecretFinder`, `RedactWithFinder`, `RedactUntilStable`, `NewRedactingHandler`, `NewRedacting`, `NewRedactingWithWriter`.

## Rules
- `logger` never imports `services` (import cycle, D02). It declares its own one-method finder interface, which `services.SecretScanner` satisfies.
- A nil scanner means the default scanner; a nil finder hides all text (fail closed).
- Sensitive attribute keys (`password`, `token`, `Api-Key` ...) are hidden by key, unless the value is a secret reference string.
- Env-style credential names are secret too (orchestrator decision 2026-12-09, D44; review F03). A key counts when its
  normalised form (lower case, `-` and `.` become `_`) equals, or ends with `_` plus, a name in
  `validators.CredentialKeySuffixes`: password, passwd, secret, secret_key, secret_access_key, api_key, apikey,
  access_token, refresh_token, auth_token, token, private_key, client_secret, credentials. The spec's own keys still
  match whole. This applies to attribute keys (R14) and to rule 12 in text (`DB_PASSWORD=...`). `tokens_used` and
  `secretary_name` are not secret.
- The concurrency test (T30b) uses goroutines under ADR 0005 "Amendment 2026-12-09 (tests)".
- `RedactWithFinder` sorts a copy of the ranges, skips invalid ones and merges overlaps.
- `logger.MergeSecretMatches` is the one merge routine: the scanner and `RedactWithFinder` both call it. It works on a copy and never changes the caller's slice.
- `logger.RedactUntilStable` repeats `RedactWithFinder` until the text stops changing, so a second call changes nothing even when keys are glued one after another. Text still changing after 16 passes is hidden whole (fail closed). `RedactText` and the log handler (message and every text value) both call it, so logs and `RedactText` give the same result.
- Rules 10–12 skip a value only when it equals `[REDACTED]`; `password=[REDACTED]<more>` still hides the rest.
- The scanner never runs a `!command` and never reads an env var.

## How to try it
`go test ./internal/validators/... ./internal/services/... ./internal/logger/...`

Wiring (`app.go`: `logger.NewRedacting(level, services.NewSecretScanner())`, the CLI error line, T31 e2e) is handed to S20.

S20 bridges S07's EventRedactor in app.go with a scannerEventRedactor whose RedactText calls services.RedactText(text, scanner).
