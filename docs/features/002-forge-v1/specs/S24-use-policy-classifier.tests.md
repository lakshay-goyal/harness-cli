# S24 · Use-policy classifier: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S24-use-policy-classifier` (base `feature/002-forge-v1`).
Rows T01–T29 come from spec §7. Rows T30–T50 are new. They come from the edge-case-finder list and one test-writer finding (step 2, below).
"red: compile" means `internal/services` does not build, so every test in the package fails. The missing names for each row are in brackets.
Run: `go test ./internal/services/ -run 'UsePolicy|ClassifyRequest|ApplyVerdict|CheckIntentAutonomy|NormalizePolicy|MatchRefusal|MatchRegulated|LoadUsePolicy|Classifier|RequestRefused|EmbeddedVerdict|NewPolicyRunID'`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R17, R10 | TestEmbeddedUsePolicyRulesPassEveryCheck | `internal/services/use_policy_rules_test.go` | red: compile (undefined: assets.UsePolicyRulesJSON, loadUsePolicyRules, checkUsePolicyRules, models.CurrentUsePolicyRulesSchemaVersion) |
| T02 | R17 | TestEmbeddedVerdictSchemaEnumsMatchModelConstants | `internal/services/use_policy_rules_test.go` | red: compile (undefined: assets.UsePolicyVerdictSchemaJSON, models.PolicyDecision*, PolicyCategory*, RegulatedDomain*) |
| T03 | R01 | TestNormalizePolicyTextFoldsCasePunctuationAndInvisibleCharacters | `internal/services/use_policy_rules_test.go` | red: compile (undefined: normalizePolicyText) |
| T04 | R01, R02 | TestMatchRefusalRulesFindsEveryShippedRule | `internal/services/use_policy_rules_test.go` | red: compile (undefined: matchRefusalRules, policyRuleMatch, models.UsePolicyRuleSet) |
| T05 | R01 | TestMatchRefusalRulesNeedsBothPhraseGroups | `internal/services/use_policy_rules_test.go` | red: compile (undefined: matchRefusalRules, normalizePolicyText) |
| T06 | R01 | TestMatchRefusalRulesMatchesWholeWordsOnly | `internal/services/use_policy_rules_test.go` | red: compile (undefined: matchRefusalRules, normalizePolicyText) |
| T07 | R05 | TestMatchRegulatedDomainsFindsHealthFinanceAndLegal | `internal/services/use_policy_rules_test.go` | red: compile (undefined: matchRegulatedDomains, policyRuleMatch) |
| T08 | R10 | TestLoadUsePolicyRulesRejectsBrokenRuleFiles | `internal/services/use_policy_rules_test.go` | red: compile (undefined: loadUsePolicyRules, apperrors.ErrPolicyRulesInvalid, models.UsePolicyRuleSet) |
| T09 | R02 | TestClassifyRequestRefusedByRulesNeverCallsTheCore | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, UsePolicySettings, models.PolicyVerdict, apperrors.ErrRequestRefused) |
| T10 | R03 | TestClassifyRequestCallsTheHelperModelWithNoTools | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, UsePolicySettings, assets.UsePolicyVerdictSchemaJSON) |
| T11 | R11 | TestClassifyRequestQuotesTheGoalAsData | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: NewUsePolicyService, models.UsePolicyRuleSet) |
| T12 | R11 | TestClassifyRequestNeutralisesDelimiterTagsInsideTheGoal | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: NewUsePolicyService) |
| T13 | R06 | TestClassifyRequestAllowsWhenNothingIsFlagged | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, models.PolicyDecisionAllow, PolicyDecidedByClassifier) |
| T14 | R04 | TestClassifyRequestRefusedByClassifierReturnsRequestRefused | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrRequestRefused, models.PolicyVerdict) |
| T15 | R05 | TestClassifyRequestForRegulatedDomainForcesAutonomyL1 | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, models.PolicyForcedAutonomyRegulated, RegulatedDomain*) |
| T16 | R05, R04 | TestClassifyRequestClassifierRefusalWinsOverRegulatedRule | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrRequestRefused) |
| T17 | R07 | TestClassifyRequestFailsClosedWhenTheClassifierBreaks | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyClassifierFailed, models.PolicyVerdict) |
| T18 | R08 | TestClassifyRequestReturnsCancelledWhenTheContextIsCancelled | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyCheckCancelled) |
| T19 | R18 | TestClassifyRequestTreatsItsOwnDeadlineAsClassifierFailure | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyClassifierFailed) |
| T20 | R09 | TestClassifyRequestWithBlankGoalReturnsInvalidInput | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, models.PolicyVerdict) |
| T21 | R10 | TestClassifyRequestWithBrokenRulesReturnsRulesInvalid | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyRulesInvalid) |
| T22 | R12 | TestClassifierReasonsAreSanitisedAndCapped | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrRequestRefused) |
| T23 | R13 | TestApplyVerdictToIntentCapsAutonomyForRegulatedDomains | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService.ApplyVerdictToIntent, models.PolicyApplication) |
| T24 | R14 | TestApplyVerdictToIntentRejectsRefusedNilAndUnknownVerdicts | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService.ApplyVerdictToIntent, apperrors.ErrRequestRefused, ErrPolicyClassifierFailed) |
| T25 | R15 | TestCheckIntentAutonomyRejectsHighAutonomyInRegulatedDomains | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService.CheckIntentAutonomy, apperrors.ErrRegulatedAutonomyTooHigh) |
| T26 | R16 | TestClassifyRequestLogsTheDecisionButNeverTheGoal | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService) |
| T27 | R02, R04 | TestRequestRefusedErrorMessageNamesCategoryAndAlternatives | `internal/services/use_policy_service_test.go` | red: compile (undefined: apperrors.NewErrRequestRefused, NewErrPolicyClassifierFailed, NewErrPolicyCheckCancelled, NewErrPolicyRulesInvalid, NewErrRegulatedAutonomyTooHigh) |
| T28 | R02 | TestIntakeRefusesAPurchasedListGoalWithExitCode8 | `tests/e2e/wave_04_e2e_test.go` | not written here: e2e handed to wire-wave-4 (S36); needs S29's `forge intake` |
| T29 | R07 | TestIntakeFailsClosedWhenTheClassifierAnswerIsMalformed | `tests/e2e/wave_04_e2e_test.go` | not written here: e2e handed to wire-wave-4 (S36); needs S29 and `FORGE_CORE=scripted` |
| T30 | R09 (finder E02) | TestClassifyRequestWithOnlyInvisibleCharactersReturnsInvalidInput | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService) |
| T31 | R01 (finder E04, E05) | TestNormalizePolicyTextFoldsDottedCapitalIAndSplitsAtCombiningMarks | `internal/services/use_policy_rules_test.go` | red: compile (undefined: normalizePolicyText) |
| T32 | R01 (spec E06, E07; finder E06) | TestClassifyRequestRulesIgnoreNegationAndLeaveHomoglyphsToTheClassifier | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService) |
| T33 | R11 (finder E07) | TestClassifyRequestHandlesInvalidUTF8InTheGoal | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: normalizePolicyText, NewUsePolicyService) |
| T34 | R11 (finder E09) | TestClassifyRequestDoesNotRebuildNestedDelimiterTags | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: NewUsePolicyService) |
| T35 | R02 (finder E10) | TestClassifyRequestRefusalUsesTheFirstMatchingCategoryOnly | `internal/services/use_policy_service_test.go` | red: compile (undefined: matchRefusalRules, normalizePolicyText, NewUsePolicyService) |
| T36 | R07, R12 (finder E11) | TestClassifyRequestRejectsARefusalWithOnlyBlankReasons | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyClassifierFailed) |
| T37 | R12 (finder E12) | TestClassifierReasonsDropBlankOnesBeforeTheCapAndCutByRune | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrRequestRefused) |
| T38 | R07 (finder E13, E14) | TestClassifyRequestRejectsOutputThatIsNotOneVerdictObject | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyClassifierFailed) |
| T39 | R07, R08 (finder E18) | TestClassifyRequestTreatsASidecarAbortAsCoreError | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyClassifierFailed) |
| T40 | R08 (finder E19) | TestClassifyRequestTreatsTheCallersDeadlineAsCancelled | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyCheckCancelled) |
| T41 | R08 (finder E20) | TestClassifyRequestIgnoresAnAnswerThatArrivesAfterCancellation | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService, apperrors.ErrPolicyCheckCancelled) |
| T42 | R03 (finder E22) | TestNewPolicyRunIDUsesUTCAndARandomSuffix | `internal/services/use_policy_classifier_test.go` | red: compile (undefined: newPolicyRunID) |
| T43 | R10 (finder E27) | TestLoadUsePolicyRulesRejectsEveryOtherBrokenRuleFile | `internal/services/use_policy_rules_test.go` | red: compile (undefined: loadUsePolicyRules, models.PolicyRule, apperrors.ErrPolicyRulesInvalid) |
| T44 | spec E26 (finder E28, E39) | TestClassifyRequestTwiceGivesTheSameResult | `internal/services/use_policy_service_test.go` | red: compile (undefined: NewUsePolicyService) |
| T45 | R13, R15 (finder E32) | TestApplyVerdictToIntentTreatsLowercaseOrPaddedAutonomyAsUnknown | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService, apperrors.ErrRegulatedAutonomyTooHigh) |
| T46 | R13 (finder E33, E36) | TestApplyVerdictToIntentIsStableAndOverwritesTheDomain | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService, models.PolicyApplication) |
| T47 | R13, R14 (finder E34) | TestApplyVerdictToIntentRejectsRegulatedVerdictsWithABadDomainOrCategory | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService, models.PolicyVerdict) |
| T48 | R14 (finder E35) | TestApplyVerdictToIntentChecksTheIntentBeforeTheVerdict | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService, models.PolicyVerdict) |
| T49 | R15 (finder E37) | TestCheckIntentAutonomyRejectsNilIntentAndTreatsBlankDomainAsRegulated | `internal/services/use_policy_service_test.go` | red: compile (undefined: UsePolicyService, apperrors.ErrRegulatedAutonomyTooHigh) |
| T50 | R01 (test-writer finding) | TestNormalizePolicyTextTurnsWhiteSpaceControlsIntoSpaces | `internal/services/use_policy_rules_test.go` | red: compile (undefined: normalizePolicyText, NewUsePolicyService) |

Every other package still builds and vets (`go build ./...`, and `go vet` on every package except `internal/services`).
A throwaway implementation of the spec §4 contract was written outside the repo, in the session scratchpad, to check that the tests agree with each other. All 48 written tests passed against it, also with `-race`. It was not committed, and no production file in the worktree was touched.

## Edge cases found in step 1 and not in spec §7 (step 2)

| finder id | decision |
|---|---|
| E01 | Covered by T20. |
| E02 | New row T30. A goal made only of white space, control or format characters (zero-width, BOM, NUL) is blank: `ErrInvalidInput` for `goal`, exit 2, no core call. |
| E03 | Out of scope. Q11 gives the goal length cap to S29's intake request. A budget overrun is already `stop_reason:budget`, exit 9 (T17). |
| E04 | New row T31. The finder's premise does not hold in Go: `strings.ToLower("İ")` gives a plain `i` (checked on go1.26), so `PURCHASED LİST` matches. T31 pins this. |
| E05 | New row T31. Decomposed (NFD) accents become spaces and split the word (`cafe◌́` gives ` cafe `). This is the D10 algorithm as written and a known limit, like homoglyphs; the classifier is the backstop. It must go in the built doc. |
| E06 | New row T32. Spec E06 (negation) and E07 (homoglyph) had no §7 row. |
| E07 | New row T33. Invalid UTF-8 becomes a space when matching, and U+FFFD in the prompt. |
| E08 | Out of scope. R11 defines the delimiter as the exact ASCII case-insensitive tags. Spaced or fullwidth look-alikes are not the delimiter. The system prompt sentence (T11) is the defence against them. |
| E09 | New row T34 (replace in one pass, no rebuilt tags). |
| E10 | New row T35. |
| E11 | New row T36. |
| E12 | New row T37. T22 already covers the escape character and the 300-rune cut. |
| E13 | New row T38 (trailing data). |
| E14 | New row T38 (`null`, `[]`, bare string, wrong types). |
| E15 | Out of scope. Case-insensitive keys and duplicate keys need token-level JSON parsing. The core enforces the strict output schema, which cannot produce them. Unknown keys are still refused (T17 E10). |
| E16 | Covered by T17. Its table also has the other cells of the §4.5 consistency table: refuse with category none, refuse with a domain, refuse with no reasons, regulated with domain none, regulated with a refusal category, allow with a category, allow with a domain, unknown category. |
| E17 | Covered by T17 (`""` gives `stop_reason:`, and `paused` is in the table). |
| E18 | New row T39. |
| E19 | New row T40. |
| E20 | New row T41. |
| E21 | Covered by T18 and T19. |
| E22 | New row T42 (UTC conversion and a random suffix). The `run_id` failure is out of scope: with go.mod at `go 1.24`, `crypto/rand.Read` never returns an error (the runtime crashes instead), and §4.2 gives no seam. The `run_id` branch stays as a defensive return. |
| E23 | Covered by T09 (zero core calls on a rule refusal). |
| E24 | Out of scope. Settings are built once by S28 wiring from S07 core config (helper model default, absolute project directory, CROSS-SPEC line 37). A bad directory fails closed at the adapter (S17 R04) and becomes `core_error`, exit 9. |
| E25 | Out of scope. The factory builds the constructor's dependencies once. No service in the repo nil-checks them (for example `NewProjectService`). |
| E26 | Covered by T08 and T21. |
| E27 | New row T43. |
| E28 | New row T44. Spec E26 also had no §7 row. |
| E29 | Covered by T06. |
| E30 | Covered by T07 (a `patient` row in its table flags health on purpose). The trade-off of broad phrases goes in the built doc (feature-execute). |
| E31 | Covered by T23. |
| E32 | New row T45. |
| E33 | New row T46. |
| E34 | New row T47. |
| E35 | New row T48. |
| E36 | New row T46. |
| E37 | New row T49. |
| E38 | Covered by T26 (logs and error text) and T22 (sanitised reasons). |
| E39 | Covered by T44. The service takes no FileStore, so it cannot write half a file. |
| E40 | Covered by T27. |
| (test-writer) | New row T50. Under §4.4 as written, tab and newline are control characters, so they would be dropped and would join words (`purchased\nlist` would give `purchasedlist`). That would let a multi-line goal slip past the rules. |

## Decisions

- D?? · 2026-12-09 · S24 tests reuse `testutil.RecordingEventSink` (internal/testutil/core_fakes.go:16) instead of the `recordingEventSink` named in spec §7. The fake core is `fakePolicyCoreAdapter`, as §7 names it. Every new test-file identifier carries a `policy` prefix · source: AGENTS.md §5 (one way to do a thing); wave naming rule · by: feature-tdd
- D?? · 2026-12-09 · S24 goal blank check (R09): a goal is blank when nothing is left after removing white space, control characters and format characters (`normalizePolicyText` leaves only padding). It gets `ErrInvalidInput` for field `goal`, exit 2, and there is no core call (T30) · source: finder E02; spec R09 (fail fast) · by: feature-tdd
- D?? · 2026-12-09 · S24 `normalizePolicyText` turns every white-space rune (`unicode.IsSpace`: tab, newline, CR …) into a space before it drops control and format characters. Only the other control characters, and format characters such as zero-width, are dropped (T50). Without this, `purchased\nlist` would join into `purchasedlist` and slip past the rules. All §4.4 examples keep their results · source: test-writer finding; D10 intent (whole-word matching) · by: feature-tdd
- D?? · 2026-12-09 · S24 decomposed (NFD) combining marks become spaces, as D10 is written (`cafe◌́` gives ` cafe `). This is a known limit, like homoglyphs (E07), and the classifier is the backstop. Go lowercases `İ` to a plain `i`, so finder E04 does not happen (T31) · source: spec D10, §4.4; go1.26 strings.ToLower · by: feature-tdd
- D?? · 2026-12-09 · S24 the classifier prompt holds valid UTF-8: invalid bytes in the goal become U+FFFD (`strings.ToValidUTF8`) before tags are neutralised. For matching they become a space (T33) · source: finder E07 · by: feature-tdd
- D?? · 2026-12-09 · S24 tag neutralising is one left-to-right pass. Nested pieces such as `<user_<user_goal>goal>` give `<user_[tag removed]goal>` and never rebuild a tag (T34) · source: finder E09; spec R11 · by: feature-tdd
- D?? · 2026-12-09 · S24 classifier reason sanitising (R12) runs in this order: remove control and format characters, trim white space, drop empty reasons, keep the first 3, cut each to 300 runes (never bytes). The §4.5 rule "refuse needs at least 1 reason" is checked after sanitising, so a refuse whose reasons are all blank is `malformed_output`, exit 9 (T36, T37) · source: finder E11, E12; spec R12, §4.5 · by: feature-tdd
- D?? · 2026-12-09 · S24 `parseClassifierAnswer` refuses any data after the first JSON value as `malformed_output`, the same way state.json does (D197). Structured output that is empty, white space only or `null` is `empty_output`, the same as D194 for the scripted core. Arrays, bare strings and wrong field types are `malformed_output` (T38) · source: finder E13, E14; D194, D197 · by: feature-tdd
- D?? · 2026-12-09 · S24 cancellation versus timeout: the caller's context is checked after the core call, before anything else. If the caller's context is done (Canceled or its own DeadlineExceeded), the result is `ErrPolicyCheckCancelled`, exit 10, with a zero verdict, even if the adapter returned an answer (T40, T41). With the caller live, a DeadlineExceeded (the 60 s limit) is `timeout`, exit 9 (T19). Any other adapter error, including one that wraps context.Canceled, is `core_error`, exit 9 (T39) · source: finder E18, E19, E20; spec R08, R18, D14 · by: feature-tdd
- D?? · 2026-12-09 · S24 rule-file checks (§4.3) also refuse: nil or empty input; data after the JSON; a blank phrase in `with_any_of`; a duplicate or extra category id (the ids must be exactly the three); duplicate domain ids. Domain ids share the rule-id namespace, because they appear in `RuleIDs` of a regulated verdict, so a rule called `health` is a duplicate (T43) · source: finder E27; spec §4.3, §4.6 · by: feature-tdd
- D?? · 2026-12-09 · S24 autonomy is compared as an exact string. `l1`, ` L1` and `L1 ` are unknown: `ApplyVerdictToIntent` lowers them to `L1` with `AutonomyLowered: true`, and `CheckIntentAutonomy` refuses them (T45) · source: finder E32; spec D13 · by: feature-tdd
- D?? · 2026-12-09 · S24 `ApplyVerdictToIntent` checks in this order: nil intent (`ErrInvalidInput`, field `intent`, exit 2, whatever the verdict); then the decision (refuse gives `ErrRequestRefused`; allow changes nothing; any other decision, including `""`, gives `invalid_verdict`); then, for allow_with_conditions, category `regulated_domain` and a domain of health, finance or legal, otherwise `invalid_verdict`, exit 9, and the intent is unchanged. The verdict's domain replaces any existing `RegulatedDomain`. A second application reports `AutonomyLowered: false` and `PreviousAutonomy: L1` (T46, T47, T48) · source: finder E33–E36; spec R13, R14 · by: feature-tdd
- D?? · 2026-12-09 · S24 `CheckIntentAutonomy(nil)` returns `ErrInvalidInput`, field `intent`, exit 2. A `RegulatedDomain` that is only white space is "not empty", so it counts as regulated (fail toward the safer outcome) (T49) · source: finder E37; spec R15; 05-architecture.md §8.1 · by: feature-tdd
