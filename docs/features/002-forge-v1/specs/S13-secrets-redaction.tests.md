# S13 secrets-redaction: test manifest

All rows are red now by compile error: each package fails to build because production code does not exist yet.
- `internal/validators`: red: compile (undefined: models.SecretReferenceKind, ParseSecretReference, RequireSecretReference)
- `internal/services`: red: compile (undefined: NewSecretScanner, RedactText, RedactionMarker, shannonEntropy, models.SecretMatch and the models.SecretRule... ids)
- `internal/logger`: red: compile (undefined: NewRedactingHandler, NewRedactingWithWriter, RedactWithFinder, LiteralSecretFinder, models.SecretMatch)

V = internal/validators/secret_validators_test.go, S = internal/services/secret_scanner_test.go, L = internal/logger/redacting_handler_test.go.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | TestParseSecretReferenceAcceptsEnvironmentAndCommandForms | V | red: compile (undefined: models.SecretReferenceKind) |
| T02 | R03 | TestParseSecretReferenceRejectsLiteralsAndMalformedReferences | V | red: compile |
| T02a | R03 (E06) | TestParseSecretReferenceHandlesVeryLongValues | V | red: compile |
| T03 | R04 | TestRequireSecretReferenceRejectsLiteralWithoutEchoingIt | V | red: compile (undefined: RequireSecretReference) |
| T03a | R04 (E07) | TestRequireSecretReferenceRejectsEmptyValueAsLiteral | V | red: compile |
| T04 | R04 | TestRequireSecretReferenceAcceptsReferences | V | red: compile |
| T05 | R05 | TestFindLiteralSecretsDetectsEveryPrefixRule | S | red: compile (undefined: NewSecretScanner) |
| T05a | R05 (E16) | TestFindLiteralSecretsRejectsAWSKeyWithExtraTrailingCharacters | S | red: compile |
| T06 | R06 | TestFindLiteralSecretsMatchesWholePrivateKeyBlock | S | red: compile |
| T07 | R06 | TestFindLiteralSecretsMatchesPrivateKeyBlockWithoutEndToEndOfText | S | red: compile |
| T07a | R06 (E17) | TestFindLiteralSecretsPrivateKeyBlockVariants | S | red: compile |
| T07b | R06 (E17) | TestFindLiteralSecretsMatchesPrivateKeyBlockWithEscapedNewlines | S | red: compile |
| T08 | R07 | TestFindLiteralSecretsMatchesOnlyTheValueOfAssignmentsBearerAndURLs | S | red: compile |
| T08a | R07 (E10) | TestFindLiteralSecretsLengthBoundaries | S | red: compile |
| T08b | R07, R08 (E11) | TestRedactTextHidesLongValueAfterApiKeyAssignment | S | red: compile |
| T08c | R09 (E20) | TestFindLiteralSecretsIgnoresURLsWithoutPassword | S | red: compile |
| T09 | R07 | TestFindLiteralSecretsIgnoresSecretReferencesAndTheMarker | S | red: compile |
| T10 | R08 | TestFindLiteralSecretsFlagsHighEntropyTokens | S | red: compile |
| T10a | R08 (E12) | TestFindLiteralSecretsHighEntropyEdges | S | red: compile |
| T11 | R08 | TestShannonEntropyOfKnownStrings | S | red: compile (undefined: shannonEntropy) |
| T12 | R09 | TestFindLiteralSecretsIgnoresCommonIdentifiers | S | red: compile |
| T13 | R10 | TestFindLiteralSecretsMergesOverlapsAndSortsByStart | S | red: compile |
| T13a | R10 (E21) | TestFindLiteralSecretsMergesTouchingMatches | S | red: compile |
| T14 | R11 | TestRedactTextReplacesEachSecretWithMarker | S | red: compile (undefined: RedactText) |
| T15 | R11 | TestRedactTextLeavesCleanTextAndUnicodeUnchanged | S | red: compile |
| T15a | R11 (E23) | TestRedactTextHandlesLargeTexts | S | red: compile |
| T16 | R11 | TestRedactTextIsIdempotent | S | red: compile |
| T17 | R12 | TestRedactTextWithNilScannerUsesDefaultScanner | S | red: compile |
| T17a | D13 (E40) | TestSecretTestFilesContainNoSecretShapedLiterals | S | red: compile |
| T18 | R13 | TestRedactingHandlerRedactsMessageAndStringAttributes | L | red: compile (undefined: NewRedactingHandler, models.SecretMatch) |
| T19 | R13 | TestRedactingHandlerRedactsErrorAndStringerValues | L | red: compile |
| T20 | R13 | TestRedactingHandlerResolvesLogValuersBeforeRedacting | L | red: compile |
| T20a | R13 (E29) | TestRedactingHandlerSurvivesSelfReturningValuerAndNilValue | L | red: compile |
| T21 | R13, R15 | TestRedactingHandlerRedactsNestedGroupsAndBoundAttributes | L | red: compile |
| T21a | R15 (E32) | TestRedactingHandlerWithEmptyAttrsStillWorks | L | red: compile |
| T22 | R13 | TestRedactingHandlerKeepsNonStringValuesUnchanged | L | red: compile |
| T22a | R13 (E28) | TestRedactingHandlerRedactsAnyValuesThroughTheirStringForm | L | red: compile |
| T22b | R13 (E27) | TestRedactingHandlerSurvivesBrokenStringers | L | red: compile |
| T23 | R13 | TestRedactingHandlerKeepsTimeLevelAndPC | L | red: compile |
| T23a | R13 (E33) | TestRedactingHandlerKeepsZeroTimeAndNoAttrs | L | red: compile |
| T24 | R14 | TestRedactingHandlerRedactsSensitiveKeysWithoutAPattern | L | red: compile |
| T25 | R14 | TestRedactingHandlerKeepsReferencesUnderSensitiveKeys | L | red: compile |
| T26 | R15 | TestRedactingHandlerWithEmptyGroupReturnsSameHandler | L | red: compile |
| T26a | R15 | TestRedactingHandlerWithAttrsRedactsBeforeTheNextHandler | L | red: compile |
| T27 | R16 | TestRedactingHandlerDelegatesEnabledAndHandleErrors | L | red: compile |
| T27a | R16 (E34) | TestRedactingHandlerReturnsWriterErrors | L | red: compile |
| T28 | R12 | TestRedactingHandlerWithNilFinderHidesAllText | L | red: compile (undefined: RedactWithFinder) |
| T28a | R12 | TestRedactWithFinderSurvivesUnsortedAndOverlappingRanges | L | red: compile |
| T28b | R12 (E25) | TestRedactWithFinderIgnoresInvalidRanges | L | red: compile |
| T29 | R13 | TestRedactingHandlerUsesTheGivenScanner | L | red: compile |
| T30 | R17 | TestNewRedactingWithWriterWritesRedactedTextAtLevel | L | red: compile (undefined: NewRedactingWithWriter) |
| T30a | R17 (E35) | TestNewRedactingWithWriterFallsBackToWarnForBadLevels | L | red: compile |
| T30b | R13 (E36) | TestRedactingLoggerIsSafeForConcurrentUse | L | red: compile |
| T32 | R12 (D02) | TestLoggerPackageDoesNotImportServices | L | red: compile |
| T32a | D02 (E37) | TestValidatorsAndApperrorsDoNotImportLoggerOrServices | V | red: compile |
| T31 | R11, R13 | TestLogsNeverContainLiteralSecrets | tests/e2e/wave_02_e2e_test.go (S20) | deferred: handed to wire-wave-2 (S20), not written here |

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01, E02, E03 | covered by T02 (E03 also with a lone `\r`, `\n` and NUL). |
| E04 | new rows in T01/T02: `$X\n`, `$$X`, `!!cmd` (command `!cmd`). Tabs around a command are not tested: the spec says "spaces" only, undefined, recorded as open. |
| E05 | new rows in T01/T02 (`$é`, `$名前`, unicode command accepted). |
| E06 | new T02a (1 MB name and command parse fast; Q02 no cap). |
| E07 | new T03a (empty value gets the literal message). |
| E08 | covered by T03 (now also checks `%v`, `%+v`, `%#v` and the Unwrap chain). |
| E09 | covered by T09. |
| E10 | new T08a: 7 vs 8 characters for assignments, 15 vs 16 for bearer, short URL password still matched (rule 11 has no minimum; recorded as intended behaviour). |
| E11 | new T08b: pin only that the value never survives and the tail stays; which rule id or whether the key name is also hidden is left open. |
| E12 | new T10a: missing digit, upper, lower, low entropy, `==` padding inside the run. Exact entropy 4.2 edge is not tested (needs production internals). |
| E13 | out of scope, accepted trade-off: URL-safe keys with `-` or `_` split into short runs. Recorded as a decision; no test pins a leak. |
| E14 | extended T12 (uppercase sha256, `sk-some-long-name-here`). Base64 digests and ULIDs not tested: spec R09 does not list them. |
| E15 | out of scope: secrets glued to a word character (`my_sk-ant-...`) are a limit of `\b`; no test pins a leak. |
| E16 | new T05a. |
| E17 | new T07a (no label, two blocks, PUBLIC KEY and CERTIFICATE do not match) and T07b (escaped newlines). |
| E18 | out of scope: quoted values with spaces stop at whitespace (spec rule 12); no test pins a leak. |
| E19 | added to T12 (`max_tokens=`, `tokens=`, `token_count=`, `secret_name=`). |
| E20 | new T08c. A password containing `@` is not tested (the regex excludes it by design). |
| E21 | covered by T13; new T13a for the touching/adjacent merge (asserts the output never has touching matches). |
| E22 | added to T15 (invalid UTF-8 and NUL pass through). |
| E23 | new T15a (1 MB text, 2000 matches, open PEM block, loose 30 s bound). |
| E24 | covered by T16 (also `key=[REDACTED][REDACTED]`). |
| E25 | new T28b (out-of-range, `Start>End`, duplicates exact; a negative start only asserts the valid range is still hidden). Mid-rune ranges not tested. |
| E26 | out of scope: a typed-nil finder cannot be detected by a nil check; recorded as a known limit. |
| E27 | new T22b (typed-nil Stringer must not panic the log call). |
| E28 | new T22a (struct through its `fmt` string form; unchanged value keeps kind Any). `[]byte` not tested: its string form is numbers, so it needs a spec decision. |
| E29 | new T20a (self-returning valuer, nil value) and a group-returning valuer in T20. |
| E30 | T24 extended (`API_KEY`, `Password`, a number under `token` becomes the marker). Empty value under a sensitive key and a group named `password` not pinned (spec silent). |
| E31 | added to T25 (Stringer returning `$X` is still hidden). |
| E32 | T21 extended (`With` twice, `WithGroup` then `With`), new T21a (empty `WithAttrs`) and T26a (redaction before the next handler's `WithAttrs`). |
| E33 | new T23a (zero time, no attributes). |
| E34 | new T27a (failing writer error returned unchanged through the handler). |
| E35 | new T30a (`""`, `DEBUG`, `nonsense` fall back to warn). A nil writer is out of scope (slog's own behaviour). |
| E36 | new T30b (8 goroutines, also meant to run under `make test-race`). |
| E37 | new T32a (validators and apperrors never import logger or services). |
| E38 | applied: every new package-level test name carries the `secret` or `redaction` prefix. |
| E39 | covered by §8 and T31 (deferred to S20); S13 does not wire `app.go`. This is a hand-off, not done. |
| E40 | new T17a: scans all three test files with the real scanner and fails on any prefix, PEM, JWT or entropy match (D13). |
