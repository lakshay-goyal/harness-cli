# S13 review (fresh context)

Checked against 05 §2/§3/§6/§8, 06-contracts §5 S13, 08-workflow S13 row (wave 2, dep S02 wave 0), REFINEMENTS S13
(one REVIEW FLAG), CROSS-SPEC.md (no line for S13), and consumers' use of the names (S07, S20, S23, S24, S42, S43,
S49, S50). §5 stays inside Owns (+ built note). No goroutines, no new dependency, no command or exit code.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | block | D02, §4 logger, R12 | REVIEW FLAG (import cycle). `internal/logger` imported `services`. S24, S42 and S43 plan `package services` tests that call `logger.NewWithWriter`, so `services` (test) → `logger` → `services` = "import cycle not allowed in test", and any package `services` imports could never use `logger`. | `logger` now never imports `services`. It declares `LiteralSecretFinder` (same shape as S23's `lintrules.LiteralSecretFinder`), and `services.SecretScanner` satisfies it, so S20's `logger.NewRedacting(level, services.NewSecretScanner())` compiles unchanged. The single replace routine is `logger.RedactWithFinder`, and `services.RedactText` calls it. The marker moved to `models.SecretRedactionMarker`, and `services.RedactionMarker` still exists. New T32 asserts the import rule. §7 says logger tests use the fake finder only. |
| F02 | major | R12, E13, T28 | With F01, the handler can no longer build the default scanner. A nil finder needed a defined fail-closed meaning. | R12: a nil finder hides the message and every text value. `RedactText(nil)` still uses the default scanner. E13 and T28 are updated, and T28 also covers unsorted or overlapping fake matches. |
| F03 | minor | §4 vs 06-contracts §5 S13 | The handler parameter type is now `logger.LiteralSecretFinder`, not `SecretScanner`. The method set is the same. | Recorded in the §4 intro as a refinement. 06-contracts is a 0x file, so it is not edited. |
| F04 | minor | T31 (handed to S20) | Example input: "a missing `--file` path with a key". S12 does not log a not-found path, so only the CLI error line (Q03, redaction in `execute.go`) would carry it. | cross-spec: S20 must pick a command that really logs the value, or assert through its `execute.go` redaction. |
| F05 | minor | R08 | The entropy charset `[A-Za-z0-9+=]` excludes `/`, `_` and `-`, so base64 or url-safe keys split into shorter runs. Prefix rules cover the known providers. | Left; a deliberate trade-off (D08 calibration). |
| F06 | minor | §5 #2 | `environmentNamePattern` is a package-level compiled regexp, while D14 avoids package-level rule lists. It matches the existing `simpleNamePattern` (`string_validators.go:16`), so it is acceptable. | Left. |
| F07 | minor | §8 wiring | CROSS-SPEC (wiring writer, F-S13-2): S13 has no `EventRedactor`-shaped method, so S20 must bridge it. | Added a note to §8: S20's `scannerEventRedactor` in `app.go` calls `services.RedactText`. `SecretScanner` stays one method. |

VERDICT: pass
