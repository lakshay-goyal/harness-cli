# S47 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major (cross-spec) | §4.2, D04 | `L1:<node>` covers for `llm`/`agent`/`branch` nodes depend on S54's merged L1 result. S39 writes no test file for those kinds and S42 reports a missing file as `unknown` (S42 R12); S54 R11 combines runner + eval with `CombineCheckStatuses`, so `unknown` beats the eval's `pass` and every criterion covered only by an llm node (§4.2 SC2 `L1:draft`) can never pass. | Not an S47 defect: S47 reads the merged NodeResult correctly. cross-spec: S54 must not pass kinds without an S39 test file (S46 `NodeKindHasL1Tests` false: llm, agent, branch) to `RunNodeTests`, and must take their L1 status from the eval (S40/S41) or, for branch, from L2 (S43) instead of `no_result`. |
| F02 | minor | §6 E01, R14 | S04 R15 rejects an intent with no success criteria, so E01 only happens with a hand-edited file. | Kept as a defensive fail-closed path. |
| F03 | minor | §4.3 `hasVerifyBlock` | D04 counts six verify fields; a block with only `thresholds` or `k` is "empty". Not stated explicitly. | Left; D04's list is exact enough for the test writer. |
| F04 | minor | §9 Q01 | `internal/apperrors/traceability_errors.go` is outside the Owns cell. | Allowed as a D16 implicit file; no change. |

Checked: S21 `AggregateCriterionStatus`, `EffectiveLayerStatus`, `NormalizeCheckStatus`, `CombineCheckStatuses`, `CriterionResult{ID, Status, Note}`, `CoverKind*`; S06 `FindGaps`, `ResearchGapsFile`, gap decisions, `ClaimIDs`; S05 `Covers`, `RateLimit`, `Rules`, `NodeVerify`; S04 check values; S48 R16 emits one `CriterionResult` per criterion with the note (matches §4.4 rule 1). Deps are all earlier waves. No CROSS-SPEC.md or REVIEW FLAG line aimed at S47.

VERDICT: pass
