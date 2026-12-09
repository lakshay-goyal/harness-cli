# S23 · Lint policy rules (L0-03 … L0-07, L0-09): what was built

Spec: `specs/S23-lint-policy-rules.md` · tests: `specs/S23-lint-policy-rules.tests.md` · built by `feature-execute` on 2026-12-09.

S23 adds the six L0 policy rules that S12's lint engine was missing. Each is one file in `internal/services/lintrules/`
with one unexported struct and one `New…Rule()` constructor. The rules do no I/O, no logging, never panic and never
change their input. They are **not registered yet**: wire-wave-3 adds `NewExternalWriteRule()`, `NewAutonomyGateRule()`,
`NewLiteralSecretsRule(<the App's services.SecretScanner>)`, `NewRateLimitClaimRule()`, `NewTraceabilityRule()` and
`NewDataEgressRule()` to the rule list given to `services.NewSpecLintService` in `internal/app/app.go`, and writes the
e2e row T21 (spec §4.10, §8).

## Command
No new command, error type or exit code. Once wired, `forge lint` runs the six rules too; an error finding makes it
exit 6 (S12 D07).

## Files by layer
| layer | file | what |
|---|---|---|
| rules | `internal/services/lintrules/external_write_rule.go` | L0-03 `external-write-reliability`: `checkExternalWrite`, `describeReplayProblem`, `volatileKeyToken` |
| rules | `internal/services/lintrules/autonomy_gate_rule.go` | L0-04 `autonomy-human-gate`: `checkDraftOnlyWrites`, `checkGatedWrites`, `checkFinancialActions`, `externalWriteReportIndexes`, `ungatedNodes`, `gateStartNodes` |
| rules | `internal/services/lintrules/secrets_rule.go` | L0-05 `no-literal-secrets`: `LiteralSecretFinder`, `specText`, `checkSecretNames`, `collectSpecTexts`, `collectSchemaTexts`, `collectNodeTexts`, `collectVerifyTexts`, `isEnvironmentName` |
| rules | `internal/services/lintrules/rate_limit_claim_rule.go` | L0-06 `rate-limit-bound-to-verified-claim`: `checkRateLimitClaim`, `describeClaimTrustProblem`, `parseClaimReference`, `findClaim`, `newestClaimDate`, `parseClaimDate`, `joinDisplayNames` |
| rules | `internal/services/lintrules/traceability_rule.go` | L0-07 `success-criteria-traceable`: `checkUnknownCovers`, `describeCriterionProblem`, `findCoveringNodes`, `hasVerifyBlock` |
| rules | `internal/services/lintrules/data_egress_rule.go` | L0-09 `data-egress-declared`: `egressReason`, `isHostName`, `isHostLabel` |
| test support | `internal/testutil/lint_policy_fakes.go` | `NewXPostingIntent`, `NewXPostingClaims` (written by the test stage) |

## Rules
- **L0-03**: an `external_write` node needs a non-blank `idempotency_key`, a `replay` of exactly `safe` or `unsafe`,
  and a `retry` block (one error each). A key containing, ignoring case, `now(`, `uuid`, `random` or `attempt` (tried
  in that order) gives one warning.
- **L0-04**: no intent, or an autonomy other than `L0`–`L3`, is one error and nothing else. L0: every external write is
  an error. L1/L2: every external write reachable from a start node (no incoming edge; every node when none) without
  entering a `human` node is an error; human start nodes are not walked from. L3: every financial irreversible action
  is an error. Human nodes are never reported; an id is reported once, at its first index; a blank id at its own index.
- **L0-05**: no finder is one error at `spec`. A `secrets` entry that is not `[A-Za-z_][A-Za-z0-9_]*` is an error and is
  never scanned. Every other §4.4 text field is scanned; one finding per path, naming only the path and the first
  match's rule id. The finding for `nodes[i].id` has a blank node id, so the secret is not printed through it.
- **L0-06**: a non-blank `rate_limit` gets at most one finding: wrong form (`research://claims/C<n>`, no trimming) →
  claim not found (first copy of an id wins) → status not `verified` → `stale` → for `platform` claims: lint time not
  set → no readable date → newest source date before `Now.AddDate(0, -12, 0)`. A passing claim whose non-empty
  `applies_to` lacks the node gives a warning. Dates are `YYYY-MM-DD` or `YYYY-MM` (first day), UTC; each source uses
  `published` when set, else `retrieved`.
- **L0-07**: no intent or no criteria is one error and nothing else. Then every blank or unknown `covers` entry (node
  order), then per criterion at most one of: not covered → covered only by nodes without a verify block (nodes named
  once) → no test id, checked only when the test index is not empty.
- **L0-09**: `llm`/`agent` nodes, external writes and `action` nodes with a non-blank `uses` need a `data_egress` entry;
  every entry must be a lower-case host name (≤ 253 bytes, ≥ 2 labels of 1–63 bytes `[a-z0-9-]`, no edge hyphens).
- Every node id, value or name from the spec, intent or claims in a message goes through `DisplayName`.

## Data on disk
None. The rules only read their `LintInput`.

## How to try it
```bash
go test ./internal/services/lintrules/...
go test -run TestPolicyAndGraphRulesPassTheXPostingSpecAndCatchEachSeededDefect -v ./internal/services/lintrules/
```
After wire-wave-3: copy `internal/testutil/testdata/specs/lint_l0_04_missing_human_gate.yaml` to `.forge/spec.yaml`
with an L1 `intent.yaml` and run `forge lint` (exit 6, `error L0-04 nodes[3]: …`).

## Check results
Manifest rows: 34 of 35 owned rows green (T01–T20, T22, T24–T36). T23 is red on one sub-case, a disputed test: the case
"now( inside a longer word" uses the key `unknown(row_id)`, which does not contain `now(` (it is `…nown(`), so spec R03
gives no warning. The code follows the spec. T21 is an e2e row handed to wire-wave-3.
`make verify`: exit 2, stopped at `test` by the T23 sub-case. Run one by one: fmt-check, vet, build passed; test,
test-race and cover failed only on the T23 sub-case (lintrules coverage 99.7%; race clean on every other test);
test-e2e passed; test-sidecars passed (TypeScript passed, Python 227 passed / 1 skipped); test-runtime NOT RUN (no
tests); lint NOT RUN (golangci-lint is not installed).
