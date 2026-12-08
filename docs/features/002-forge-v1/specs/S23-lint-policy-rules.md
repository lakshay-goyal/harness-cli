# S23 · Lint policy rules (L0-03 … L0-07, L0-09)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 3 · **Depends on:** S04, S06, S12, S13
- **Requirements covered:** REQ-F05, REQ-SAFE05, REQ-SAFE07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
S12 built the L0 lint engine with only the two graph rules, L0-01 and L0-02 (S12 §4). The PRD §10.1 table has six more
policy rules that must hold before any code exists: reliable external writes, human gates that follow the autonomy level,
no literal secrets, rate limits bound to verified research, success criteria that trace to nodes and tests, and declared
data egress (PRD §14 "LLM nodes declare which fields leave the machine"). S05 already ships one seeded-defect spec per rule
(`lint_l0_03…lint_l0_09`, S05 §4.6), but nothing checks them yet. The M0 exit test (PRD §17: "the hand-written x-posting
spec passes and fails lint correctly") cannot pass until these rules exist. `internal/services/` today holds only
`project_service*.go` (`.work/S23/findings.md`).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL provide six `lintrules.Rule` values, one per file: L0-03 `external-write-reliability`, L0-04 `autonomy-human-gate`, L0-05 `no-literal-secrets`, L0-06 `rate-limit-bound-to-verified-claim`, L0-07 `success-criteria-traceable` and L0-09 `data-egress-declared`, each doing no I/O, no logging, no panics and never changing its input. |
| R02 | WHEN a node has `effects: external_write` THE SYSTEM SHALL report one L0-03 error for each of these that is missing: a non-blank `idempotency_key`, a `replay` of `safe` or `unsafe`, and a `retry` block (PRD §10.1). |
| R03 | WHEN an external write's `idempotency_key` contains, ignoring case, `now(`, `uuid`, `random` or `attempt` THE SYSTEM SHALL report one L0-03 warning that the key changes between attempts. |
| R04 | IF the intent is nil, or its autonomy is not `L0`, `L1`, `L2` or `L3`, THEN L0-04 SHALL report exactly one error and nothing else. |
| R05 | WHEN the autonomy is `L0` THE SYSTEM SHALL report one L0-04 error per `external_write` node (L0 is draft-only, PRD §14). |
| R06 | WHEN the autonomy is `L1` or `L2` THE SYSTEM SHALL report one L0-04 error per `external_write` node that can be reached from a start node along edges without passing a `human` node, where the start nodes are the nodes with no incoming edge (every node, when no node lacks an incoming edge). |
| R07 | WHEN the autonomy is `L3` THE SYSTEM SHALL report one L0-04 error per intent irreversible action marked `financial` (PRD §14: L3 is not allowed for irreversible financial actions in v1). |
| R08 | IF the L0-05 rule has no secret finder THEN THE SYSTEM SHALL report exactly one L0-05 error and nothing else. |
| R09 | WHEN an entry of the spec's `secrets` list is not an environment variable name (`[A-Za-z_][A-Za-z0-9_]*`, the S13 rule) THE SYSTEM SHALL report one L0-05 error at `secrets[i]`. |
| R10 | WHEN the secret finder reports a literal secret in any spec text field of §4.4 THE SYSTEM SHALL report one L0-05 error at that field's path, naming the S13 rule id of the first match, and SHALL report at most one finding per path. |
| R11 | THE SYSTEM SHALL never put spec text that may hold a secret into an L0-05 message: messages contain only the path and the S13 rule id. |
| R12 | WHEN a node has a non-blank `rate_limit` THE SYSTEM SHALL report one L0-06 error, for the first of these that fails: the value has the form `research://claims/C<n>`; a claim with that id is in `input.Claims`; its status is `verified`; it is not marked `stale`; and, for a `platform` claim, its newest readable source date is not more than 12 months before `input.Now` (PRD §9.2). |
| R13 | WHEN a rate-limit claim passes R12 but its `applies_to` is not empty and does not contain the node id THE SYSTEM SHALL report one L0-06 warning. |
| R14 | IF the intent is nil, or it has no success criteria, THEN L0-07 SHALL report exactly one error and nothing else. |
| R15 | WHEN a node's `covers` entry names no success criterion of the intent THE SYSTEM SHALL report one L0-07 error at `nodes[i].covers[j]`. |
| R16 | WHEN a success criterion is covered by no node, or only by nodes whose `verify` block is empty, THE SYSTEM SHALL report one L0-07 error at `intent.success_criteria[k]`. |
| R17 | WHEN `input.TestIndex` is not empty and holds no test id for a success criterion THE SYSTEM SHALL report one L0-07 error for that criterion (PRD §10.1 "at least one node and one test"). |
| R18 | WHEN a node is an `llm` or `agent` node, an `action` node with a non-blank `uses`, or any node with `effects: external_write`, and its `data_egress` is empty, THE SYSTEM SHALL report one L0-09 error at `nodes[i].data_egress`. |
| R19 | WHEN a `data_egress` entry is not a host name (§4.7) THE SYSTEM SHALL report one L0-09 error at `nodes[i].data_egress[j]`. |
| R20 | WHEN all S12 and S23 rules check S05's `x_posting_valid.yaml` with `testutil.NewXPostingIntent()`, `testutil.NewXPostingClaims()` and `testutil.FixedTime` THE SYSTEM SHALL report no error finding; and WHEN they check each S05 `lint_l0_03…lint_l0_09` file THE SYSTEM SHALL report exactly the error findings of §4.9 (PRD §17 M0). |
| R21 | Every node id, value or name from the spec, the intent or the claims shown in a message SHALL pass through `lintrules.DisplayName` (S12 R19). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | One rule per file, one unexported struct and one `New…Rule()` constructor each; the wire spec puts them in the rule list. | S12 D01, D02; 05-architecture.md §2 (`lintrules`: one rule per file) |
| D02 | L0-03 checks exactly the three fields the PRD names. A missing `retry` block is an error; the block's values are S05's structural checks. | PRD §10.1; S05 D07 (structure in S05, policy in lint) |
| D03 | L0-03 warns when the key text uses a value that changes per attempt. A key only protects retries when every retry sends the same key. | https://docs.stripe.com/api/idempotent_requests (research.md #1); Q07 |
| D04 | L0-04 treats any `human` node on the path as the gate. `human.when` is not evaluated, because the model has no expression language. | PRD §10.1 "have a human gate if the autonomy level requires one"; S05 §4.1 (`HumanGate.When` is plain text); Q01 |
| D05 | Autonomy rules: L0 allows no external write; L1 and L2 need a human gate before every external write; L3 needs none but refuses financial irreversible actions (again, after S04's intent validation). | PRD §14 autonomy levels; S04 §4 (`AutonomyLevel`, `IrreversibleAction.Financial`); Q08 |
| D06 | The gate check walks edges from every node with no incoming edge and does not enter `human` nodes. With no such node (a cycle), every node is a start, so the check fails closed. | 05-architecture.md §8.1; S12 §4 `specGraph` (`successors`, `incomingCount`) |
| D07 | L0-05 takes a local `LiteralSecretFinder` interface. `lintrules` cannot import `services`, where S13's scanner lives, because `services` imports `lintrules`. | S13 §4 (`services.SecretScanner`, `NewSecretScanner`); S12 §4 |
| D08 | L0-05 messages hold only the path and the S13 rule id, never the found text; one finding per path. | 05-architecture.md §8.3; https://github.com/gitleaks/gitleaks `--redact` (research.md #2) |
| D09 | `secrets` entries must be environment names by the S13 rule (`[A-Za-z_][A-Za-z0-9_]*`). A bad entry is reported once and is not scanned again. | S05 §4.1 (`Secrets` "env names only"); S13 D03; PRD §14 "Secrets are stored as references only" |
| D10 | L0-06 accepts only `verified` claims. `single_source`, `unverified`, `rejected` and blank all fail, because a value that sets a rate limit is load-bearing. | PRD §9.2 ("anything that sets a rate limit … 2 independent sources, or 1 primary"; "unsupported claims … can't drive design"); S06 §4 status constants |
| D11 | A claim's date is its newest source date: `published` when set, else `retrieved`. `YYYY-MM` means the first day of that month. The 12-month limit applies to `platform` claims. A claim with no readable date fails. | PRD §9.2 recency rule; S06 §4 `ClaimSource` date formats; SPEC-NOTES S23 ("12 months for platform"); Q04, Q05 |
| D12 | At design time, "one test" means a covering node has a non-empty `verify` block (fixtures, assert, eval_set, rubric, contract_tests or mutants). After build, when `TestIndex` is not empty, the criterion must also have a test id. | PRD §7.2 ("The verify block is what makes per-node verification possible"); S12 §4 (`TestIndex` "empty before build"); Q06 |
| D13 | L0-09 covers `llm` and `agent` nodes, `action` nodes that call a connector (`uses`), and any `external_write`. Each needs at least one `data_egress` entry. | PRD §14 Data handling ("LLM nodes declare which fields leave the machine"; data stays local "and Forge says so at design time"); S05 §4.6 (`lint_l0_09` removes egress from the `publish` action); Q03 |
| D14 | A `data_egress` entry is a host name: lower-case ASCII letters, digits, `-` and `.`, at least one dot, no leading or trailing dot or hyphen in a label, at most 253 characters. | S05 test data (`sheets.googleapis.com`, `api.anthropic.com`, `api.x.com`); Q02 |
| D15 | `testutil/lint_policy_fakes.go` returns only models (the x-posting intent and claims), so `lintrules` tests cannot hit an import cycle. The spec loader used by tests lives in a `lintrules` test file. | S12 §4 (`lint_fakes.go` "models only"); 08-workflow.md S23 Owns |
| D16 | The M0 exit test is an external test package (`package lintrules_test`), so it can build the real S13 scanner from `services` without an import cycle. | S13 §4 (`services.NewSecretScanner`); Go external test packages; Q09 |
| D17 | Spec, intent and claim text in messages goes through `DisplayName`. | S12 R19, D14; 05-architecture.md §8.2 |

## 4. Contracts
All code is in package `lintrules` (`internal/services/lintrules/`). It uses S12's `Rule`, `LintInput`, `DisplayName`,
`buildSpecGraph` and `specGraph` (S12 §4) and the models of S04, S05, S06 and S13. Nothing in 06-contracts is renamed.

### 4.1 Constructors and ids
```go
// internal/services/lintrules/external_write_rule.go
const ExternalWriteRuleID = "L0-03"; const externalWriteRuleTitle = "external-write-reliability"
func NewExternalWriteRule() Rule
func volatileKeyToken(idempotencyKey string) (string, bool) // first of: "now(", "uuid", "random", "attempt" (lower-cased match)

// internal/services/lintrules/autonomy_gate_rule.go
const AutonomyGateRuleID = "L0-04"; const autonomyGateRuleTitle = "autonomy-human-gate"
func NewAutonomyGateRule() Rule
func ungatedNodes(spec *models.WorkflowSpec, graph specGraph) map[string]bool // ids reachable from a start node without entering a human node
func gateStartNodes(spec *models.WorkflowSpec, graph specGraph) []string     // incomingCount 0 (file order); all ids when none

// internal/services/lintrules/secrets_rule.go
const LiteralSecretsRuleID = "L0-05"; const literalSecretsRuleTitle = "no-literal-secrets"
// LiteralSecretFinder finds literal secrets in text. services.SecretScanner (S13) satisfies it.
type LiteralSecretFinder interface {
    FindLiteralSecrets(text string) []models.SecretMatch
}
// NewLiteralSecretsRule returns rule L0-05. A nil finder makes every check report one error.
func NewLiteralSecretsRule(finder LiteralSecretFinder) Rule
type specText struct { Path, NodeID, Text string }
func collectSpecTexts(spec *models.WorkflowSpec) []specText            // §4.4 order
func collectSchemaTexts(prefix string, schema models.JSONSchemaSubset) []specText // description, enum[j], properties (sorted names), items
func isEnvironmentName(name string) bool                                // [A-Za-z_][A-Za-z0-9_]*

// internal/services/lintrules/rate_limit_claim_rule.go
const RateLimitClaimRuleID = "L0-06"; const rateLimitClaimRuleTitle = "rate-limit-bound-to-verified-claim"
const claimReferencePrefix = "research://claims/"
const platformClaimMaxAgeMonths = 12
func NewRateLimitClaimRule() Rule
func parseClaimReference(value string) (string, bool)                   // "research://claims/C7" → "C7"; id must match C[1-9][0-9]*
func findClaim(claims []models.Claim, claimID string) (models.Claim, bool) // first with that id
func newestClaimDate(claim models.Claim) (time.Time, bool)              // published, else retrieved; 2006-01-02 or 2006-01 (UTC)

// internal/services/lintrules/traceability_rule.go
const TraceabilityRuleID = "L0-07"; const traceabilityRuleTitle = "success-criteria-traceable"
func NewTraceabilityRule() Rule
func hasVerifyBlock(verify models.NodeVerify) bool // any of Fixtures, Assert, Evals, Rubric, ContractTests, Mutants non-empty

// internal/services/lintrules/data_egress_rule.go
const DataEgressRuleID = "L0-09"; const dataEgressRuleTitle = "data-egress-declared"
const maxHostNameLength = 253
func NewDataEgressRule() Rule
func egressReason(node models.SpecNode) (string, bool) // "it is an llm node" | "it is an agent node" | "it makes an external write" | "it calls a connector" (first that applies)
func isHostName(entry string) bool
```

### 4.2 L0-03 messages (`X` = `DisplayName(node.ID)`; findings in node order, then in this row order)
| case | severity | path | message |
|---|---|---|---|
| key blank (after `strings.TrimSpace`) | error | `nodes[i].idempotency_key` | `external write X has no idempotency_key, so a retry could repeat the effect` |
| replay blank | error | `nodes[i].replay` | `external write X does not declare replay (safe or unsafe)` |
| replay other value `v` | error | `nodes[i].replay` | `external write X has replay V; use safe or unsafe` (`V` = `DisplayName(v)`) |
| retry nil | error | `nodes[i].retry` | `external write X has no retry policy` |
| key has token `t` | warning | `nodes[i].idempotency_key` | `idempotency_key of X uses t, which changes between attempts; derive the key from the node's input` |

### 4.3 L0-04 messages
| case | severity | node / path | message |
|---|---|---|---|
| intent nil | error | "" / `intent` | `cannot check human gates: intent.yaml is missing, so the autonomy level is unknown` |
| autonomy unknown `v` | error | "" / `intent.autonomy` | `cannot check human gates: autonomy V is not L0, L1, L2 or L3` |
| L0 + external write | error | X / `nodes[i]` | `autonomy L0 is draft-only, but X makes an external write` |
| L1/L2 ungated | error | X / `nodes[i]` | `X makes an external write that can run without passing a human node (autonomy L1 needs one)` (`L2` when L2) |
| L3 + financial action `a` at index k | error | "" / `intent.irreversible_actions[k]` | `autonomy L3 is not allowed with the irreversible financial action A` |

`nodes[i]` is the first index of that id. A `human` node never counts as ungated, even with `effects: external_write`.

### 4.4 L0-05 texts scanned (in this order) and messages
Top level: `id`, `intent`, `trigger.cron`, `trigger.every`, `trigger.tz`, `secrets[i]`, `on_error.notify`,
then `schemas.<name>` (names sorted) through `collectSchemaTexts`: `.description`, `.enum[j]`, `.properties.<name>` (sorted,
recursive), `.items`. Per node `nodes[i]`: `.id`, `.uses`, `.model`, `.prompt`, `.in.<input>` (inputs sorted), `.rules[j]`,
`.on_fail`, `.human.when`, `.human.channel`, `.human.timeout`, `.idempotency_key`, `.rate_limit`, `.timeout`, `.tools[j]`,
`.data_egress[j]`, `.covers[j]`, `.verify.fixtures[j]`, `.verify.assert[j]`, `.verify.eval_set`, `.verify.rubric`,
`.verify.contract_tests[j]`, `.verify.mutants[j]`. Empty texts are skipped. `NodeID` is set for paths under `nodes[i]`.

| case | severity | path | message |
|---|---|---|---|
| finder nil | error | `spec` | `cannot check for literal secrets: no secret scanner is configured` |
| `secrets[i]` not an env name | error | `secrets[i]` | `secrets[i] is not an environment variable name; keep the secret outside the spec and list only its name` |
| finder matches | error | the path | `<path> holds a literal secret (rule R); replace it with a secret reference such as $NAME` (`R` = first match's `Rule`) |

A `secrets[i]` entry that failed the name check is not passed to the finder. `<path>` and `R` are built by Forge, not
copied from the spec, so they are safe to print.

### 4.5 L0-06 messages (`C` = `DisplayName(claim id)`)
| case | severity | path | message |
|---|---|---|---|
| bad form | error | `nodes[i].rate_limit` | `rate_limit of X must look like research://claims/C7` |
| not found | error | same | `rate_limit of X binds claim C, which is not in research/claims.jsonl` |
| status not verified | error | same | `rate_limit of X binds claim C, which is S, not verified` (`S` = status, or `unverified` when blank) |
| stale flag | error | same | `rate_limit of X binds claim C, which is marked stale; re-check it` |
| `input.Now` zero, platform claim | error | same | `rate_limit of X binds claim C, but the lint time is not set, so its age is unknown` |
| no readable date, platform claim | error | same | `rate_limit of X binds claim C, which has no readable source date` |
| too old, platform claim | error | same | `rate_limit of X binds claim C, whose newest source is from 2025-06-01, more than 12 months ago; re-check it` |
| applies_to mismatch | warning | same | `rate_limit of X binds claim C, which applies to A, B, not X` (entries through `DisplayName`, joined with `, `) |

"Too old" means `date.Before(input.Now.AddDate(0, -platformClaimMaxAgeMonths, 0))`.

### 4.6 L0-07 messages (`S` = `DisplayName(criterion id)`)
| case | severity | node / path | message |
|---|---|---|---|
| intent nil | error | "" / `intent` | `cannot check traceability: intent.yaml is missing, so the success criteria are unknown` |
| no criteria | error | "" / `intent.success_criteria` | `the intent has no success criteria` |
| covers unknown id `v` | error | X / `nodes[i].covers[j]` | `X covers V, which is not a success criterion of the intent` |
| not covered | error | "" / `intent.success_criteria[k]` | `success criterion S is not covered by any node` |
| covered, no verify | error | "" / same | `success criterion S is covered by A, B, but none of them has a verify block` |
| index present, no test | error | "" / same | `success criterion S has no test in the test index` |

Order: unknown covers (node order), then per criterion (intent order) at most one finding, in the row order above.

### 4.7 L0-09 messages
| case | severity | path | message |
|---|---|---|---|
| egress empty | error | `nodes[i].data_egress` | `X sends data off the machine (it is an llm node) but declares no data_egress` (reason from `egressReason`, first that applies in the order llm, agent, external write, connector) |
| entry not a host | error | `nodes[i].data_egress[j]` | `data_egress entry E of X is not a host name such as api.x.com` |

`isHostName`: 1–253 bytes; labels split on `.`, at least two; each label 1–63 bytes of `[a-z0-9-]`, not starting or ending
with `-`. Upper case, ports, schemes, paths and `*` fail.

### 4.8 Test fixtures — `internal/testutil/lint_policy_fakes.go` (models only)
```go
// NewXPostingIntent returns the intent that S05's x-posting spec was written for:
// goal "Post my content calendar to X three times a weekday", owner_timezone Europe/London,
// trigger schedule cron "0 9,13,18 * * 1-5", autonomy L1, irreversible action
// {Action: "publish a post on X", Financial: false}, success criteria
// SC1 "every queued row that is due is posted" (deterministic), SC2 "no row is posted twice" (deterministic),
// SC3 "drafts match the brand voice" (judge, rubric rubrics/voice.md), budget 15 USD per month,
// failure policy {Notify: "email", On: ["auth_error"]}, schema version 1.
func NewXPostingIntent() *models.IntentContract

// NewXPostingClaims returns claim C7, the rate-limit claim publish binds: facet platform, level must,
// claim "The X API limits how many posts one user can create in each 15-minute window",
// one primary source {URL "https://example.com/x-api/rate-limits", Quote "Posts are limited per user per 15-minute window",
// Retrieved "2026-11-27", Published "2026-06"}, corroboration 1, confidence high, applies_to [publish],
// status verified, schema version 1. Fixture text only; it states no real limit.
func NewXPostingClaims() []models.Claim
```
```go
// internal/services/lintrules/external_write_rule_helpers_test.go (package lintrules; shared by the rule tests)
func loadPolicyTestSpec(t *testing.T, fileName string) *models.WorkflowSpec // NewMemoryStoreWithSpec + NewSpecRepository.FindSpec; fails the test on error
func policyTestInput(t *testing.T, fileName string) LintInput               // spec + NewXPostingIntent + NewXPostingClaims + FixedTime + empty TestIndex
type substringSecretFinder struct{ marker string }                          // reports one match "fake_rule" per occurrence of marker
```
These helpers are unexported, so the M0 test (`package lintrules_test`, D16) cannot use them. It builds its input from
exported names only: `testutil.NewMemoryStoreWithSpec`, `repositories.NewSpecRepository(…).FindSpec`, the §4.8 fixtures,
`testutil.FixedTime` and `lintrules.LintInput`.

### 4.9 M0 exit expectations (S05 test data, all eight rules L0-01…L0-07 and L0-09, errors only)
| file | error findings (rule · node · path) |
|---|---|
| `x_posting_valid.yaml` | none |
| `lint_l0_03_external_write_unprotected.yaml` | L0-03 · publish · `nodes[4].idempotency_key`; L0-03 · publish · `nodes[4].replay`; L0-03 · publish · `nodes[4].retry` |
| `lint_l0_04_missing_human_gate.yaml` | L0-04 · publish · `nodes[3]` |
| `lint_l0_05_literal_secret.yaml` | L0-05 · "" · `secrets[2]` |
| `lint_l0_06_rate_limit_unknown_claim.yaml` | L0-06 · publish · `nodes[4].rate_limit` |
| `lint_l0_07_criterion_uncovered.yaml` | L0-07 · "" · `intent.success_criteria[2]` |
| `lint_l0_09_egress_undeclared.yaml` | L0-09 · publish · `nodes[4].data_egress` |

### 4.10 What the wiring spec registers
In the `[]lintrules.Rule` given to `services.NewSpecLintService` (S12): `lintrules.NewExternalWriteRule()`,
`lintrules.NewAutonomyGateRule()`, `lintrules.NewLiteralSecretsRule(<a services.SecretScanner>)` (the App's shared scanner, S28 D02),
`lintrules.NewRateLimitClaimRule()`, `lintrules.NewTraceabilityRule()`, `lintrules.NewDataEgressRule()`.
No command, error type or exit code is added: error findings already make `forge lint` exit 6 (S12 D07).

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/testutil/lint_policy_fakes.go | new | test support | §4.8 fixtures | S12's `internal/testutil/lint_fakes.go` |
| 2 | internal/services/lintrules/external_write_rule_helpers_test.go | new | test support | §4.8 helpers | — |
| 3 | internal/services/lintrules/external_write_rule.go (+ `_test.go`) | new | lint rule | L0-03 | S12's `dag_rule.go` |
| 4 | internal/services/lintrules/autonomy_gate_rule.go (+ `_test.go`) | new | lint rule | L0-04 on `buildSpecGraph` | S12's `dag_rule.go`, `rule_graph.go` |
| 5 | internal/services/lintrules/secrets_rule.go (+ `_test.go`) | new | lint rule | L0-05, `LiteralSecretFinder` | S12's `bindings_rule.go` |
| 6 | internal/services/lintrules/rate_limit_claim_rule.go (+ `_test.go`) | new | lint rule | L0-06 | S12's `bindings_rule.go` |
| 7 | internal/services/lintrules/traceability_rule.go (+ `_test.go`) | new | lint rule | L0-07 | S12's `dag_rule.go` |
| 8 | internal/services/lintrules/data_egress_rule.go (+ `_test.go`) | new | lint rule | L0-09 | S12's `dag_rule.go` |
| 9 | internal/services/lintrules/traceability_rule_m0_test.go | new | test (package `lintrules_test`) | §4.9 M0 exit table with the real S13 scanner | S12's expected-results test |
| 10 | docs/features/002-forge-v1/built/S23-lint-policy-rules.md | new | docs | what was built, checks run | — |

Every function stays ≤ 40 lines and ≤ 2 levels of nesting; each rule's `Check` calls one helper per row group.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | external write with `idempotency_key: "  "` | L0-03 error "has no idempotency_key" |
| E02 | `replay: maybe` | L0-03 error "has replay maybe; use safe or unsafe" |
| E03 | key `sha256(row_id + now())` / `UUID()` | one L0-03 warning naming `now(` / `uuid`; no error |
| E04 | `effects: write` without key | no L0-03 finding (only external writes) |
| E05 | intent nil | L0-04 one error `intent`; L0-07 one error `intent`; L0-03/05/06/09 run normally |
| E06 | autonomy `L4` or `""` | L0-04 one error `intent.autonomy` (`""` shown quoted) |
| E07 | autonomy L0, spec has `publish` external write | L0-04 error at publish |
| E08 | autonomy L1, a second edge `[guard, publish]` beside the approve path | L0-04 error at publish (one path skips the gate) |
| E09 | autonomy L2, gate present | no L0-04 finding |
| E10 | every node has an incoming edge (cycle) | every node is a start; an external write is reported unless it is a human node |
| E11 | autonomy L3, one financial and one non-financial irreversible action | one L0-04 error at `intent.irreversible_actions[k]` of the financial one |
| E12 | autonomy L3, external write without a gate | no L0-04 finding |
| E13 | edge to an unknown node | ignored by the graph (S12 `buildSpecGraph`); L0-01 reports it |
| E14 | L0-05 finder nil | one error `spec`, no other L0-05 finding |
| E15 | `secrets: [sk-ant-FAKE-…]` | one error at `secrets[2]` (name check), finder not asked; message has no key text |
| E16 | literal key inside `prompt`, `in.token`, `human.channel` or `schemas.PostRow.properties.text.description` | one error per path, rule id of the first match |
| E17 | two keys in one prompt | one finding for that path |
| E18 | secret-like text in a node id | reported at `nodes[i].id`; message shows the path only |
| E19 | `rate_limit: research://claims/x-post-limits` / `https://…` | L0-06 "must look like research://claims/C7" |
| E20 | `rate_limit: research://claims/C99`, claims empty | L0-06 "not in research/claims.jsonl" |
| E21 | claim status `""`, `single_source`, `rejected` | L0-06 error naming `unverified`, `single_source`, `rejected` |
| E22 | claim `stale: true` (any facet) | L0-06 error "marked stale" |
| E23 | platform claim published `2025-10` at Now 2026-11-28 | error (2025-10-01 is before 2025-11-28) |
| E24 | platform claim published `2025-12` | passes (2025-12-01 is after 2025-11-28) |
| E25 | platform claim with no published, retrieved `2026-11-27` | passes |
| E26 | platform claim with unreadable dates only (`soon`) | L0-06 "no readable source date" |
| E27 | non-platform (legal) claim published 2019-01 | passes the age check |
| E28 | `input.Now` zero with a platform claim | L0-06 "lint time is not set" |
| E29 | claim applies_to `[draft]`, bound by publish | one L0-06 warning; applies_to `[]` → no warning |
| E30 | two claims with id C7 | the first is used |
| E31 | intent with zero success criteria | L0-07 one error `intent.success_criteria` |
| E32 | `covers: [SC9]` | L0-07 error at `nodes[i].covers[j]` |
| E33 | SC3 covered only by a node with an empty verify | L0-07 "none of them has a verify block" |
| E34 | `TestIndex` `{SC1: [t1], SC2: [t2]}` | L0-07 error for SC3 only; empty `TestIndex` → no test check |
| E35 | llm node / agent node / action with `uses` / check node with external_write, each without egress | one L0-09 error each with the right reason |
| E36 | human node and transform node without egress | no L0-09 finding |
| E37 | egress entries `API.X.COM`, `api.x.com:443`, `https://api.x.com`, `localhost`, `-a.com`, `*.x.com` | one L0-09 error each at `data_egress[j]` |
| E38 | node id `a\x1bb` in any message | shown quoted |
| E39 | any rule run twice on the same input | same findings; input unchanged (deep compare) |

## 7. Test plan (TDD order)
Unit tests are in package `lintrules` and use `testutil.FixedTime`, `loadPolicyTestSpec` and small inline specs. Three
or more cases are table-driven. No mocking library.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R20 | unit | TestXPostingPolicyFixturesMatchTheSpec | internal/services/lintrules/external_write_rule_test.go | fixtures load; intent has SC1–SC3 and autonomy L1; claim C7 verified, platform, published 2026-06 |
| T02 | R01, R02 | unit | TestExternalWriteRuleReportsEachMissingReliabilityField | internal/services/lintrules/external_write_rule_test.go | `ID()`/`Title()`; `lint_l0_03` → three errors with exact paths and messages; E01, E02, E04 |
| T03 | R03 | unit | TestExternalWriteRuleWarnsWhenTheKeyChangesBetweenAttempts | internal/services/lintrules/external_write_rule_test.go | E03 table |
| T04 | R04 | unit | TestAutonomyGateRuleFailsClosedWithoutAKnownAutonomyLevel | internal/services/lintrules/autonomy_gate_rule_test.go | E05, E06: one error each, nothing else |
| T05 | R05 | unit | TestAutonomyGateRuleRefusesExternalWritesAtDraftOnly | internal/services/lintrules/autonomy_gate_rule_test.go | E07 |
| T06 | R06 | unit | TestAutonomyGateRuleNeedsAHumanNodeOnEveryPathToAnExternalWrite | internal/services/lintrules/autonomy_gate_rule_test.go | `lint_l0_04` error at `nodes[3]`; E08, E09, E10, E13; valid spec passes at L1 and L2 |
| T07 | R07 | unit | TestAutonomyGateRuleRefusesL3WithAFinancialIrreversibleAction | internal/services/lintrules/autonomy_gate_rule_test.go | E11, E12 |
| T08 | R08 | unit | TestLiteralSecretsRuleFailsClosedWithoutAFinder | internal/services/lintrules/secrets_rule_test.go | E14 |
| T09 | R09, R11 | unit | TestLiteralSecretsRuleRejectsSecretsEntriesThatAreNotNames | internal/services/lintrules/secrets_rule_test.go | E15 with `substringSecretFinder{"sk-ant-"}`: one finding, message has no `sk-ant` |
| T10 | R10, R11 | unit | TestLiteralSecretsRuleScansEveryTextFieldOncePerPath | internal/services/lintrules/secrets_rule_test.go | E16, E17, E18: §4.4 paths, rule id in message, no secret text |
| T11 | R12 | unit | TestRateLimitClaimRuleRejectsBadOrMissingClaimReferences | internal/services/lintrules/rate_limit_claim_rule_test.go | `lint_l0_06`; E19, E20, E30 |
| T12 | R12 | unit | TestRateLimitClaimRuleNeedsAVerifiedFreshClaim | internal/services/lintrules/rate_limit_claim_rule_test.go | E21–E28 table |
| T13 | R13 | unit | TestRateLimitClaimRuleWarnsWhenTheClaimAppliesToOtherNodes | internal/services/lintrules/rate_limit_claim_rule_test.go | E29 |
| T14 | R14 | unit | TestTraceabilityRuleFailsClosedWithoutCriteria | internal/services/lintrules/traceability_rule_test.go | E05 (L0-07 part), E31 |
| T15 | R15, R16 | unit | TestTraceabilityRuleReportsUnknownAndUncoveredCriteria | internal/services/lintrules/traceability_rule_test.go | `lint_l0_07` error at `intent.success_criteria[2]`; E32, E33 |
| T16 | R17 | unit | TestTraceabilityRuleChecksTestsOnlyWhenTheIndexExists | internal/services/lintrules/traceability_rule_test.go | E34 |
| T17 | R18 | unit | TestDataEgressRuleRequiresEgressOnNodesThatLeaveTheMachine | internal/services/lintrules/data_egress_rule_test.go | `lint_l0_09`; E35, E36 |
| T18 | R19 | unit | TestDataEgressRuleRejectsEntriesThatAreNotHostNames | internal/services/lintrules/data_egress_rule_test.go | E37 table |
| T19 | R21, R01 | unit | TestPolicyRulesQuoteSpecTextAndNeverChangeTheirInput | internal/services/lintrules/data_egress_rule_test.go | E38, E39 over all six rules |
| T20 | R20 | unit | TestPolicyAndGraphRulesPassTheXPostingSpecAndCatchEachSeededDefect | internal/services/lintrules/traceability_rule_m0_test.go | §4.9 table with `services.NewSecretScanner()`, S12's `NewDAGRule`/`NewBindingsRule` and the six S23 rules |
| T21 | R20 | e2e (handed to wire-wave-3) | TestLintCatchesEachSeededPolicyDefect | tests/e2e/wave_03_e2e_test.go | real binary in `t.TempDir()`: x-posting spec + intent + claims → `forge lint` exit 0; each `lint_l0_0{3,4,5,6,7,9}` file → exit 6 and stdout has `error <rule id>`; the `lint_l0_05` run never prints `sk-ant` |

## 8. Out of scope
- L0-01, L0-02 (S12) and L0-08 (S22); filling `TestIndex` (S39/S47) and cost fields.
- Evaluating `human.when` expressions, or checking that an idempotency key is derived from a given input field.
- Verifying claims or setting `stale` (S31, S30); the intent-level L3 check stays in S04.
- Wiring (wire-wave-3): add the six constructors of §4.10 to the rule list in `app.go`, and the T21 e2e test.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Is any `human` node on the path a valid gate, whatever its `when` says? | Yes; `when` is not evaluated (D04). |
| Q02 | What may a `data_egress` entry hold: host names, fields, URLs? | Host names only, as in S05's test data (D14). |
| Q03 | Which nodes must declare egress? | llm, agent, actions with `uses`, and any external write (D13). |
| Q04 | Which date ages a claim? | Newest source date; `published`, else `retrieved`; `YYYY-MM` → first day (D11). |
| Q05 | Do non-platform claims expire? | No age limit; only the `stale` flag (D11). |
| Q06 | What is "one test" before build? | A covering node with a non-empty verify block; test ids once `TestIndex` is filled (D12). |
| Q07 | Which key texts change between attempts? | `now(`, `uuid`, `random`, `attempt`, as a warning only (D03). |
| Q08 | Should lint repeat S04's "no L3 with financial irreversible actions"? | Yes, as defence in depth (D05). |
| Q09 | The M0 test lives in a file named after one rule (`traceability_rule_m0_test.go`), because the Owns cell lists only rule file names. | Keep that name; a later docs pass may rename it. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/lintrules/... ./internal/testutil/...
gofmt -l internal/ | (! grep .)
make verify
```

## 11. Research notes
- Idempotency keys only help when every retry sends the same key, hence the L0-03 warning (D03) — `.work/S23/research.md` #1.
- Secret findings show only the path and the rule id, as secret scanners redact their reports (D08) — `.work/S23/research.md` #2.
