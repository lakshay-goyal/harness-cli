# S32 review (fresh-context, stage 6)

Checked against: 05 §3/§6/§8; 08-workflow S32 row (Owns, deps S05 S07 S08 S18, wave 4; S38 in wave 5 depends on it); decisions.md D16; 06-contracts §2 `variants/<x>/review.json` (writer S38) and §3 exit 9; §4 of S05 (`SpecService.GetSpec/SpecHash`, `WorkflowSpec`), S07 (`JudgeAdapter`, `JudgeRequest`, `JudgeResult`, `ErrCoreUpstream{Message}`), S08 (`GetProfile`, `spec_reviewer`); REFINEMENTS ## S32 (REVIEW: no errors file); CROSS-SPEC.md (no line for S32).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.2, R07, Q02 | The error `verdictProblem` was a typed error inside `internal/services`. That breaks decisions.md D16 ("typed errors never live in services, S32 … to be moved in review"), which the REFINEMENTS REVIEW note also flagged. | Added §4.5 `ErrSpecReviewVerdictInvalid{Reason}` (exit 9 `ExitCodeDependencyUnavailable`, code `spec_review_verdict_invalid`, same message) in the D16 implicit file `internal/apperrors/spec_review_errors.go`. `ParseSpecReviewVerdict` returns it, and R07 returns the second one. Updated §5 row 1a, D09, E13, T01, T08, R11 and Q02. A failed judge call still reuses `ErrCoreUpstream`. |
| F02 | major | T12, §8 | The e2e row was handed to wire-wave-4, but it needs S38's `forge design` to write `variants/<x>/review.json`. S38 is wave 5, so wire-wave-4 cannot run it. | Handed to wire-wave-5 (S45) with S38, and the §8 wiring line now says so. **cross-spec: S45 (wire-wave-5) must add T12 `TestDesignReviewsEachVariantWithTheScriptedJudge`.** |
| F03 | minor | §4.5 | A new error code `spec_review_verdict_invalid` is an error-table row that was not added in wave 0 (05 §3.9). The exit code (9) already exists. | Left; the docs-writing stage adds the row to the exit-code table. |
| F04 | minor | Q01 | The reviewer sees no intent, so coverage is checked only through `covers` ids. | Stays open with its safe default. |

Checks that hold: the reviewer goes through `JudgeAdapter` and has no session, event or core dependency, so it never sees the builder session (05 §8.5). The spec text appears only inside the materials, the rubric is the embedded asset, and code computes the verdict from the severities (05 §8.2). There is no concurrency and no logging of spec or finding text. The spec hash is bare hex (S05). §5 is inside the Owns cell plus the D16 errors file. No dependency is in wave 4. All S05/S07/S08 names match.

`check_spec.sh`: ok after fixes.

VERDICT: pass
