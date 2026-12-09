# S23 · Lint policy rules: test manifest

Written by `feature-tdd` on 2026-12-09 against spec `S23-lint-policy-rules.md` (§7 rows T01–T21, plus the new rows
T22–T36 from the edge-case review below). Don't hand-edit this file; re-run `feature-tdd` if the spec changes.

Every unit test is in package `lintrules` (spec §7), except T20, which is in package `lintrules_test` (D16).
In Go, one undefined name makes the whole test package fail to compile, so every row in
`internal/services/lintrules/` is red with the same compile error until the six rules exist. The production names that are still missing:
`ExternalWriteRuleID`, `NewExternalWriteRule`, `AutonomyGateRuleID`, `NewAutonomyGateRule`, `LiteralSecretsRuleID`,
`LiteralSecretFinder`, `NewLiteralSecretsRule`, `RateLimitClaimRuleID`, `NewRateLimitClaimRule`, `TraceabilityRuleID`,
`NewTraceabilityRule`, `DataEgressRuleID` and `NewDataEgressRule`.

The fixtures (`internal/testutil/lint_policy_fakes.go`, §4.8) and the helpers
(`external_write_rule_helpers_test.go`, §4.8) are test support, so they are written in this stage.

Proof of red, beyond the compile error. All test files were type-checked against a throwaway stub (constants and constructors only,
every `Check` returning nil), which was then deleted. `go vet` was clean, and every row below failed on an assertion,
except T01 (the fixtures already exist) and T26 (a no-op rule cannot panic). Both are still red today
through the package compile error. Once the package compiles they guard the fixture content and the no-panic contract.
A throwaway check also confirmed that S12's L0-01/L0-02 give no *error* findings on the seven M0 files, only the
`nodes[*].in.link` warning, and that `services.NewSecretScanner()` matches no text of those files. So the T20 table
depends only on the S23 rules.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R20 | TestXPostingPolicyFixturesMatchTheSpec | internal/services/lintrules/external_write_rule_test.go | red: compile (undefined: LiteralSecretFinder, NewExternalWriteRule …); passes against a no-op stub because it guards the §4.8 fixtures written in this stage |
| T02 | R01, R02 | TestExternalWriteRuleReportsEachMissingReliabilityField | internal/services/lintrules/external_write_rule_test.go | red: compile (undefined: ExternalWriteRuleID, NewExternalWriteRule); assertion against stub |
| T03 | R03 | TestExternalWriteRuleWarnsWhenTheKeyChangesBetweenAttempts | internal/services/lintrules/external_write_rule_test.go | red: compile (undefined: NewExternalWriteRule); assertion against stub |
| T04 | R04 | TestAutonomyGateRuleFailsClosedWithoutAKnownAutonomyLevel | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: AutonomyGateRuleID, NewAutonomyGateRule); assertion against stub |
| T05 | R05 | TestAutonomyGateRuleRefusesExternalWritesAtDraftOnly | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: NewAutonomyGateRule); assertion against stub |
| T06 | R06 | TestAutonomyGateRuleNeedsAHumanNodeOnEveryPathToAnExternalWrite | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: NewAutonomyGateRule); assertion against stub |
| T07 | R07 | TestAutonomyGateRuleRefusesL3WithAFinancialIrreversibleAction | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: NewAutonomyGateRule); assertion against stub |
| T08 | R08 | TestLiteralSecretsRuleFailsClosedWithoutAFinder | internal/services/lintrules/secrets_rule_test.go | red: compile (undefined: NewLiteralSecretsRule, LiteralSecretsRuleID); assertion against stub |
| T09 | R09, R11 | TestLiteralSecretsRuleRejectsSecretsEntriesThatAreNotNames | internal/services/lintrules/secrets_rule_test.go | red: compile (undefined: NewLiteralSecretsRule); assertion against stub |
| T10 | R10, R11 | TestLiteralSecretsRuleScansEveryTextFieldOncePerPath | internal/services/lintrules/secrets_rule_test.go | red: compile (undefined: NewLiteralSecretsRule); assertion against stub |
| T11 | R12 | TestRateLimitClaimRuleRejectsBadOrMissingClaimReferences | internal/services/lintrules/rate_limit_claim_rule_test.go | red: compile (undefined: RateLimitClaimRuleID, NewRateLimitClaimRule); assertion against stub |
| T12 | R12 | TestRateLimitClaimRuleNeedsAVerifiedFreshClaim | internal/services/lintrules/rate_limit_claim_rule_test.go | red: compile (undefined: NewRateLimitClaimRule); assertion against stub |
| T13 | R13 | TestRateLimitClaimRuleWarnsWhenTheClaimAppliesToOtherNodes | internal/services/lintrules/rate_limit_claim_rule_test.go | red: compile (undefined: NewRateLimitClaimRule); assertion against stub |
| T14 | R14 | TestTraceabilityRuleFailsClosedWithoutCriteria | internal/services/lintrules/traceability_rule_test.go | red: compile (undefined: TraceabilityRuleID, NewTraceabilityRule); assertion against stub |
| T15 | R15, R16 | TestTraceabilityRuleReportsUnknownAndUncoveredCriteria | internal/services/lintrules/traceability_rule_test.go | red: compile (undefined: NewTraceabilityRule); assertion against stub |
| T16 | R17 | TestTraceabilityRuleChecksTestsOnlyWhenTheIndexExists | internal/services/lintrules/traceability_rule_test.go | red: compile (undefined: NewTraceabilityRule); assertion against stub |
| T17 | R18 | TestDataEgressRuleRequiresEgressOnNodesThatLeaveTheMachine | internal/services/lintrules/data_egress_rule_test.go | red: compile (undefined: DataEgressRuleID, NewDataEgressRule); assertion against stub |
| T18 | R19 | TestDataEgressRuleRejectsEntriesThatAreNotHostNames | internal/services/lintrules/data_egress_rule_test.go | red: compile (undefined: NewDataEgressRule); assertion against stub |
| T19 | R21, R01 | TestPolicyRulesQuoteSpecTextAndNeverChangeTheirInput | internal/services/lintrules/data_egress_rule_test.go | red: compile (undefined: all six constructors); assertion against stub ("expected findings") |
| T20 | R20 | TestPolicyAndGraphRulesPassTheXPostingSpecAndCatchEachSeededDefect | internal/services/lintrules/traceability_rule_m0_test.go | red: compile (package lintrules test build fails; undefined: lintrules.NewExternalWriteRule …); assertion against stub (seeded files give no errors) |
| T21 | R20 | TestLintCatchesEachSeededPolicyDefect | tests/e2e/wave_03_e2e_test.go | not written here: e2e, handed to wire-wave-3 (spec §7, §8) |
| T22 | R02 | TestExternalWriteRuleAcceptsOnlyLowerCaseReplayValues | internal/services/lintrules/external_write_rule_test.go | red: compile (undefined: NewExternalWriteRule); assertion against stub |
| T23 | R03 | TestExternalWriteRuleNamesOnlyTheFirstVolatileTokenAndMatchesInsideWords | internal/services/lintrules/external_write_rule_test.go | red: compile (undefined: NewExternalWriteRule); assertion against stub |
| T24 | R06 | TestAutonomyGateRuleReportsADuplicatedIDOnceAtItsFirstIndex | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: NewAutonomyGateRule); assertion against stub |
| T25 | R05, R06 | TestAutonomyGateRuleReportsAnExternalWriteWithABlankID | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: NewAutonomyGateRule); assertion against stub |
| T26 | R01 | TestPolicyRulesNeverPanicOnNilOrEmptySpecs | internal/services/lintrules/data_egress_rule_test.go | red: compile (undefined: all six constructors); passes against a no-op stub because it guards the no-panic contract once the rules exist |
| T27 | R06 | TestAutonomyGateRuleStopsAtAHumanStartNode | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: NewAutonomyGateRule); against a no-op stub its "no finding" cases agree, so the compile error is the red reason |
| T28 | R06 | TestAutonomyGateRuleWalksCyclesAndReportsEachWriteOnce | internal/services/lintrules/autonomy_gate_rule_test.go | red: compile (undefined: NewAutonomyGateRule); assertion against stub |
| T29 | R09, R10 | TestLiteralSecretsRuleScansValidSecretNamesButNeverBadOnes | internal/services/lintrules/secrets_rule_test.go | red: compile (undefined: NewLiteralSecretsRule); assertion against stub |
| T30 | R10 | TestLiteralSecretsRuleReportsEveryPathInTheDocumentedOrder | internal/services/lintrules/secrets_rule_test.go | red: compile (undefined: NewLiteralSecretsRule); assertion against stub |
| T31 | R10, R21 | TestPolicyRulesHandleLongAndUnicodeText | internal/services/lintrules/secrets_rule_test.go | red: compile (undefined: NewLiteralSecretsRule, NewExternalWriteRule); assertion against stub |
| T32 | R12 | TestRateLimitClaimRuleAppliesTheTwelveMonthLimitExactly | internal/services/lintrules/rate_limit_claim_rule_test.go | red: compile (undefined: NewRateLimitClaimRule); assertion against stub |
| T33 | R12 | TestRateLimitClaimRuleReadsOnlyDayAndMonthDates | internal/services/lintrules/rate_limit_claim_rule_test.go | red: compile (undefined: NewRateLimitClaimRule); assertion against stub |
| T34 | R12 | TestRateLimitClaimRuleUsesTheNewestReadableSourceDate | internal/services/lintrules/rate_limit_claim_rule_test.go | red: compile (undefined: NewRateLimitClaimRule); assertion against stub |
| T35 | R15, R16 | TestTraceabilityRuleHandlesDuplicateAndBlankCriterionIDs | internal/services/lintrules/traceability_rule_test.go | red: compile (undefined: NewTraceabilityRule); assertion against stub |
| T36 | R16 | TestTraceabilityRuleAcceptsACriterionWhenAnyCoveringNodeHasVerify | internal/services/lintrules/traceability_rule_test.go | red: compile (undefined: NewTraceabilityRule); assertion against stub |

Command run: `go test -count=1 ./internal/services/lintrules/` exits 1 with
`internal/services/lintrules/external_write_rule_helpers_test.go:98:28: undefined: LiteralSecretFinder` (and the other
names above). `go build ./...`, `go vet` on every other package and `go test ./internal/services/` pass.
`gofmt -l internal/` is clean. `.claude/scripts/check_changed_paths.sh tests-only feature/002-forge-v1` prints `ok`.
`make verify` was not run in this stage, because the red package makes it fail by design.

## Edge cases verified into the plan (step 2)

The edge-case-finder ids (EC01…EC44 here) are not spec §6 ids. "Case added" means the case is a table entry inside
that row's test.

| finder id | decision |
|---|---|
| EC01 blank / empty key | covered by T02 (spec E01; `""` case added) |
| EC02 blank replay, `Safe`, `SAFE` | new row **T22** (source: §4.2 rows "replay blank" / "replay other value") |
| EC03 first-of order of tokens | covered by T03 (E03) plus new row **T23** (source: §4.1 `volatileKeyToken` "first of") |
| EC04 token inside a longer word | new row **T23** (source: R03 "contains, ignoring case") |
| EC05 key both blank and volatile | covered by T02 ("key of only spaces … gives no warning" case): a blank key cannot hold a token |
| EC06 other effects; human node with external_write | covered by T02 (E04; "node without effects" and "human node … is checked too" cases added) and T06 (E10 case: human node never reported by L0-04) |
| EC07 duplicate node ids | new row **T24** (source: §4.3 "nodes[i] is the first index of that id") |
| EC08 blank id on an external write | new row **T25** (source: R05/R06 "per external_write node"; fail-closed default, see decisions) |
| EC09 nil spec / empty nodes | new row **T26** (source: R01 "no panics") |
| EC10 intent nil, nothing else | covered by T04 and T14 (E05) |
| EC11 lower-case `l1` | covered by T04 (case added) |
| EC12 human start node, every path gated | new row **T27** (source: D06 "does not enter human nodes") |
| EC13 cycle with no start | covered by T06 (E10) |
| EC14 reachable cycle holding the write | new row **T28** (source: D06, R06) |
| EC15 write reported once with two starts | new row **T28** |
| EC16 duplicate edges | new row **T28**; unknown-node edge stays in T06 (E13) |
| EC17 several financial actions, blank name | covered by T07 (case added) |
| EC18 L0 with no external write | covered by T05 (case added) |
| EC19 typed-nil finder | out of scope: detecting a typed nil inside an interface needs reflection, which `simple-code.md` bans; the wiring spec passes the real S13 scanner (§4.10) |
| EC20 other bad `secrets` shapes | covered by T09 (cases added: empty, hyphen, leading digit, non-ASCII, space; the finder must not be given the entry and no message may contain it) |
| EC21 valid name that looks like a key | new row **T29** (source: D09, R10) |
| EC22 same secret in many fields, two keys in one text | covered by T10 (E16, E17) |
| EC23 sorted map paths, nested schemas | new row **T30** (source: §4.4 order, `collectSchemaTexts`) |
| EC24 secret-like map key (`in.<input>`, schema/property names) | out of scope for S23: §4.4 scans values only, and map names appear in paths exactly as S05's validator prints them (S05 limits them to ASCII identifiers). Recorded as a decision for the spec owner; E18 (node id) stays in T10 |
| EC25 very long / unicode text | new row **T31** (source: R10, R21) |
| EC26 blank `rate_limit` | covered by T11 (case added) |
| EC27 `C0`, `C01`, `c7`, `C7/`, `C7 ` | covered by T11 (cases added) |
| EC28 claims empty / duplicate ids | covered by T11 (E20, E30) |
| EC29 `Verified` casing | covered by T12 (case added) |
| EC30 exact 12-month boundary, Feb 29 | new row **T32** (source: §4.5 "Too old" formula) |
| EC31 date formats, non-UTC Now | new rows **T33** (formats) and **T32** (non-UTC Now) |
| EC32 unreadable published, readable retrieved | new row **T33** (fail, no fallback; see decisions) |
| EC33 several sources | new row **T34** (source: R12 "newest readable source date") |
| EC34 non-platform claim with zero Now | covered by T12 (case added) |
| EC35 `applies_to` with a control character, or empty | covered by T13 (case added; empty and nil cases) |
| EC36 duplicate / blank criterion ids, blank covers entry | new row **T35** (source: R15, R16) |
| EC37 same criterion twice in one node, mixed verify | new row **T36** (source: R16, D12) |
| EC38 TestIndex unknown key, `[]` value | covered by T16 (case added) |
| EC39 host-name boundaries | covered by T18 (cases added: 63/64-byte label, 253/254-byte host, empty, spaces, `a..b`, leading/trailing dot, unicode, path) |
| EC40 several egress reasons, blank `uses` | covered by T17 (cases added) |
| EC41 idempotency and purity | covered by T19 (E39; busy input with unsorted claims and a filled test index) |
| EC42 control character in ids/entries | covered by T19 (E38) and T13/T31 |
| EC43 paths, `FORGE_DIR`, missing fixture | out of scope: the rules do no I/O; `loadPolicyTestSpec` fails the test on a missing fixture (§4.8) |
| EC44 exit codes, half-written files | out of scope: S23 adds no command, error type or write (§4.10) |

## Decisions taken while writing the tests (spec left them open)

- Volatile key tokens are tried in list order (`now(`, `uuid`, `random`, `attempt`), not by position in the key, and
  the token is printed raw in the warning (Forge text, not spec text).
- `replay` is compared exactly: no trimming and no case folding. `Safe`, `SAFE` and ` safe` are "other values". Blank
  means `strings.TrimSpace` is empty.
- L0-04 reports each id at most once, at the first index of that id. A later copy that is the external write is still
  checked through its id.
- L0-04 reports an external write with a blank id at its own index, at L0, L1 and L2. It has no edges, so nothing
  gates it (fail-closed).
- L0-04 never walks from a `human` start node, so a human start node gates everything after it.
- L0-06 does not trim `rate_limit` before parsing, so `research://claims/C7 ` has the wrong form. Status is
  case-sensitive.
- L0-06 dates: each source uses `published` when it is set, else `retrieved`. A set but unreadable `published` does
  not fall back to `retrieved`. The claim's date is the newest readable date over all sources. Dates are UTC
  midnight and are compared as instants with `Now.AddDate(0, -12, 0)` in `Now`'s own zone.
- L0-07: a blank `covers` entry is an unknown id, and a criterion with a blank id is never covered. Duplicate
  criterion ids are each checked by id. Covering nodes are named once, in node order. `thresholds` and `k` alone are
  not a verify block. In `TestIndex`, an empty list counts as no test and unknown keys are ignored.
- L0-05: the order between `secrets[i]` name errors and finder findings is not pinned (T29 compares after sorting by
  path). The `NodeID` of the `nodes[i].id` finding is not pinned (§4.4 sets it to the node id).
- Unit tests are in package `lintrules`, as spec §7 says. New test-only names carry a per-rule prefix (`policy…`,
  `externalWrite…`, `autonomyGate…`, `secrets…`, `rateLimit…`, `traceability…`, `dataEgress…`, `policyM0…`). The
  §4.8 names are kept as the spec writes them.
