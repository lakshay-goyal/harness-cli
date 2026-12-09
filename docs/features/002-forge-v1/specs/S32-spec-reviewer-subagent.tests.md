# S32 test manifest

All rows are red: the package `internal/services` does not compile (`undefined: SpecReviewService`, `NewSpecReviewService`,
`ParseSpecReviewVerdict`, `maximumSpecReviewFindings`, `maximumFindingTextLength`, `assets.SpecReviewRubric`,
`assets.SpecReviewSchemaJSON`, `apperrors.ErrSpecReviewVerdictInvalid`, `models.SpecReview*`).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R06 | TestParseSpecReviewVerdictAcceptsOnlyTheStrictShape (+ ...RejectionMessageNamesTheFirstProblem) | internal/services/spec_review_service_verdict_test.go | red: compile (undefined: ParseSpecReviewVerdict) |
| T02 | R09, R10 | TestSpecReviewOrdersFindingsAndComputesTheVerdict | internal/services/spec_review_service_verdict_test.go | red: compile (undefined: SpecReviewService) |
| T03 | R01 | TestReviewSpecWithBlankPathReturnsInvalidInput | internal/services/spec_review_service_test.go | red: compile (undefined: NewSpecReviewService) |
| T04 | R02, R03 | TestReviewSpecReturnsSpecAndProfileErrorsUnchanged | internal/services/spec_review_service_test.go | red: compile |
| T05 | R04, R05 | TestReviewSpecSendsOnlyTheSpecWithTheFixedRubric | internal/services/spec_review_service_test.go | red: compile (undefined: assets.SpecReviewRubric) |
| T06 | R04 | TestSpecReviewMaterialsHoldExactlyTheSpecFields | internal/services/spec_review_service_test.go | red: compile |
| T07 | R10 | TestReviewSpecReturnsTheTaggedRecord | internal/services/spec_review_service_test.go | red: compile |
| T08 | R07 | TestReviewSpecRetriesOnceThenFailsOnInvalidVerdicts | internal/services/spec_review_service_test.go | red: compile (undefined: apperrors.ErrSpecReviewVerdictInvalid) |
| T09 | R08 | TestReviewSpecMapsJudgeErrors | internal/services/spec_review_service_test.go | red: compile |
| T10 | R11 | TestSpecReviewLogsCountsButNeverSpecText | internal/services/spec_review_service_test.go | red: compile |
| T11 | R06 | TestSpecReviewAssetsAreEmbeddedAndStrict | internal/services/spec_review_service_test.go | red: compile (undefined: assets.SpecReviewSchemaJSON, maximumSpecReviewFindings) |
| T12 | R05, R10 | TestDesignReviewsEachVariantWithTheScriptedJudge (e2e) | tests/e2e/ | not written here: handed to wire-wave-5 with S38 (spec §7) |
| T13 | R02 (E06) | TestReviewSpecWithNilSpecReturnsAnErrorWithoutCallingTheJudge | internal/services/spec_review_service_test.go | red: compile |
| T14 | R05, R07 (E22) | TestReviewSpecRetrySendsTheSameRequest | internal/services/spec_review_service_test.go | red: compile |
| T15 | R07, R08 (E23) | TestReviewSpecMapsAJudgeErrorOnTheSecondAttempt | internal/services/spec_review_service_test.go | red: compile |
| T16 | R08, R11 (E26, E38) | TestReviewSpecReturnsContextErrorsRawAndLogsNoError | internal/services/spec_review_service_test.go | red: compile |
| T17 | R08 (E27) | TestReviewSpecIgnoresTheResultWhenTheJudgeReturnsAnError | internal/services/spec_review_service_test.go | red: compile |
| T18 | R04 (E19, E31, E32) | TestSpecReviewMaterialsKeepKeyOrderAndDoNotEscapeText | internal/services/spec_review_service_test.go | red: compile |
| T19 | R10 (E35) | TestReviewSpecUsesUTCFromANonUTCClock | internal/services/spec_review_service_test.go | red: compile |
| T20 | R06 (E12, E13) | TestParseSpecReviewVerdictKeepsTextAndModelOrder | internal/services/spec_review_service_verdict_test.go | red: compile (undefined: ParseSpecReviewVerdict) |

## Edge-case decisions (step 2)

| edge case | decision |
|---|---|
| E01 | covered by T03 (also tab and newline). Untrimmed path to GetSpec: T07. |
| E02, E03, E04 | covered by T04 (hash failure after a good GetSpec, and profile-after-spec call counts, are cases there). |
| E05 | out of scope: a blank profile Model is passed through; S08 validates profiles. |
| E06 | new row T13 (any error, no panic, judge not called). |
| E07 | covered by T01 and T07 (JSON `[]`). |
| E08 | covered by T02. |
| E09 | covered by T02 (same-severity case). |
| E10 | covered by T01 (missing/null findings, empty text, non-object finding added). |
| E11, E12 | covered by T01 (whitespace-only problem, exactly 1000 runes, 1000 multi-byte runes). |
| E13 | covered by T01 (trailing whitespace accepted; second object and trailing text rejected). |
| E14 | out of scope: duplicate keys follow encoding/json (last wins); the spec does not ask to reject them. Recorded as a decision. |
| E15 | covered by T01 (BOM, invalid UTF-8, markdown fence rejected). |
| E16 | covered by T01 (case and padding of severity). |
| E17, E18 | covered by T01 (`sned`, empty node). |
| E19 | covered by T01 (nil and empty node ids) and T18 (`node_ids` `[]`). |
| E20 | out of scope: membership check only; node id length is S05's rule. |
| E21 | covered by T08. |
| E22 | new row T14 (same request and run id on retry; R05 "new run id" means once per review). |
| E23 | new row T15. |
| E24 | covered by T09; asserts `Message`, not `Error()`. |
| E25 | covered by T09 (wrapped typed error returned unchanged). |
| E26 | new row T16 (cancel between attempts, already-cancelled context); T09 covers wrapped context error. |
| E27 | new row T17. |
| E28 | covered by T05 (clean fixture with no "session" text). |
| E29 | covered by T01 (extra `verdict` field rejected). |
| E30 | covered by T07 (`FellBack`, `ModelFamily`); empty family copy is out of scope (trivial copy). |
| E31, E32 | new row T18. |
| E33 | out of scope: no size cap in the spec; the judge adapter decides. |
| E34 | covered by T07 (path with a space is passed to GetSpec and copied to the record unchanged). |
| E35 | new row T19. |
| E36 | out of scope: `crypto/rand` failure cannot be injected without a production seam the spec does not define. |
| E37 | out of scope: S32 writes nothing (D08). |
| E38 | covered by T10 (no text in logs) and T16 (no error line for context errors). |
| E39 | covered by T11 (schema limits equal the Go constants). |
| E40 | covered by T07 (rubric hash over the exact embedded bytes). |
