# S13 brief
- Row (08-workflow.md:36): S13 · secrets-redaction · REQ-SAFE05 · depends S02 · wave 2 · standard ·
  Owns `internal/models/secret.go`, `internal/validators/secret_validators*`, `internal/services/secret_scanner*`, `internal/logger/redacting_handler*` (+ built/S13-secrets-redaction.md).
- REQ-SAFE05 (02-requirements.md:49): PRD §14, §5.2 secret-handling. Secrets are references only; logs and reports redacted. Build: secret-ref parser, literal-secret detector, redacting log handler. Keep: redaction tests; lint L0-05 (S23).
- SPEC-NOTES S13: refs ($NAME, !command); literal scanner (key prefixes, PEM, high-entropy with low FP); redacting slog handler; RedactText.
- 06-contracts §5 S13: ParseSecretReference(value) (models.SecretReference, bool) (services or validators, owner decides); SecretScanner{FindLiteralSecrets(text) []models.SecretMatch}; NewRedactingHandler(next slog.Handler, scanner SecretScanner) slog.Handler (package logger, new file); RedactText(text, scanner) string.
- Consumers: S23 L0-05 no-literal-secrets (wave 3); S07 EventLogService "redaction-ready (S13 hooks in via wiring)" (06-contracts:226); S03 audit details (S03 §8 line 482); S21 reports; wire-wave-2 wires handler in app.go.
- Safety 05-architecture §8.3: secrets are references ($ENV_NAME, !command), redacted from logs, events, reports. §8.1 fail closed.
- No apperrors file owned → reuse ErrInvalidInput (exit 2) for validator; no new exit codes.
- Answers/decisions: none specific (Q01 yaml only; D04 parallel; D06 no goroutines).
