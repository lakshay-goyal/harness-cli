# S62 · Fix loop

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 8 · **Depends on:** S07, S08, S46, S54
- **Requirements covered:** REQ-F09
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
`forge verify` (S54) runs the ladder L0–L4 once and stops with exit 6 when a layer fails. The build (S46) writes each
node body once and does not retry a node that fails its L1 tests (S46 D08, §9 Q03: "repair is the fix loop's job").
So today a single failing assertion ends the run, and nobody tries to repair it. PRD §8 phase 4 (00-prd.md:403–404)
asks for a budgeted fix loop: failures go back to the builder within a budget of tries and tokens, and when the budget
runs out Forge stops with a blocked report that names the failing node, the failing assertion and what was tried.
PRD 00-prd.md:244–246 adds that the loop must end in an explicit "blocked" handoff, never loop forever.

This spec adds `FixLoopService`, the blocked report file `reports/blocked-<UTC>.json`, the fix budget settings
`FORGE_FIX_MAX_TRIES` and `FORGE_FIX_TOKEN_BUDGET`, and the `--fix-budget` flag on `forge verify`.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `RunFixLoop` starts THE SYSTEM SHALL check the request with `requests.VerifyRequest.Validate` (S54) and the tries value, then call `VerifyService.RunVerification` once with the request unchanged. |
| R02 | WHEN that run passes (no error) THE SYSTEM SHALL return its `VerifyOutcome` with `TriesUsed` 0 and run no builder. |
| R03 | WHEN a verify run returns `ErrVerificationBlocked` (exit 7) or any error other than `ErrVerificationFailed` and `ErrVerificationInfrastructure` THEN THE SYSTEM SHALL stop and return that outcome and error unchanged, without a blocked report. |
| R04 | WHEN a verify run returns `ErrVerificationInfrastructure` THE SYSTEM SHALL run the same verify request again without using a try, at most `FixInfraRetryLimit` (2) times in the whole loop; IF the limit is spent THEN it SHALL return the last outcome and that error unchanged (exit 9). |
| R05 | WHEN a verify run returns `ErrVerificationFailed` and the tries value is 0 THEN THE SYSTEM SHALL return the outcome and that error unchanged (plain S54 behaviour). |
| R06 | WHEN a verify run fails and tries are left THE SYSTEM SHALL pick the fix target with `PickFixTarget` (§4.4): the lowest failing layer in ladder order, and in it the first node to repair. |
| R07 | IF the failing layer is L0, or no node with a builder-written body (`NodeKindHasBody`, S46) can be named for the failure THEN THE SYSTEM SHALL stop with stop reason `not_fixable` and the reason text of §4.4. |
| R08 | WHEN a try starts THE SYSTEM SHALL give the builder only the evidence of `FixEvidenceFor` (§4.5): at most 10 failures of the target from the latest report, each with assertion (≤ 200 characters) and message (≤ 500 characters); for an L4 target only the criterion id and its intent text, never the judge's note. |
| R09 | WHEN a try runs the builder THE SYSTEM SHALL send one `AgentRunRequest` as S46 §4.4 does (profile `builder`, tools in `{Read, Glob, Grep}`, `WriteAllowlist` = `NodeBodyWriter.PathsFor(node)`, `OutputSchemaJSON` = `assets.NodeBodySchemaJSON`, fresh session, the project folder as working directory), with the prompt `BuildNodePrompt(NodePromptInput{Node, Spec, Intent, CurrentBody, CurrentPrompt, EarlierFailures, AnswerProblem})` (S46 §4.5) holding the evidence as `EarlierFailures`, and `TokenBudget` = the smaller of the profile's budget and the loop's remaining tokens. |
| R10 | WHEN the builder run ends THE SYSTEM SHALL add the run's `InputTokens + OutputTokens` to the loop's used tokens, whatever the stop reason. |
| R11 | WHEN the builder answer breaks a `ParseNodeBodyOutput` rule (S46 R11) THEN THE SYSTEM SHALL count the try with outcome `invalid_answer`, write nothing, and pass the problem text as `answer_problem` to the next try's prompt. |
| R12 | WHEN the builder stops with `max_turns` or `budget` THE SYSTEM SHALL count the try with outcome `builder_turn_limit` or `builder_budget` and write nothing. |
| R13 | IF the builder run returns an error, or stops with `error`, THEN THE SYSTEM SHALL not count a try and SHALL retry the same try, sharing the `FixInfraRetryLimit` of R04; IF the limit is spent THEN it SHALL return `ErrFixBuilderUnavailable` (exit 9) naming the node and keeping the cause, without a blocked report. |
| R14 | WHEN the answer's body and prompt hash (`FixBodyHash`, §4.5) equals the hash of the body the node had when the loop started or of any body already tried for that node THEN THE SYSTEM SHALL write nothing, record the try with outcome `repeated_fix`, and stop with stop reason `repeated_fix`. |
| R15 | WHEN the answer is new THE SYSTEM SHALL write it with `NodeBodyWriter.WriteNodeBody` (S46), then re-run verify with `TopLayer` = the target's layer (skipped when that layer is already the request's effective top layer), and when that run passes, run the original request. |
| R16 | WHEN a re-run fails THE SYSTEM SHALL record the try with outcome `still_failing` when the target node still fails in the same layer, or `moved_on` otherwise, with a diff summary (files written, lines added, lines removed) and the verify report path, and go on with the newest report. |
| R17 | WHEN the original request passes after a fix THE SYSTEM SHALL return its `VerifyOutcome`, the tries used and the tokens used, with no blocked report and no error. |
| R18 | WHEN tries used reach the tries value, or the remaining tokens are below `MinFixTokensPerTry` (1000) before a try, THE SYSTEM SHALL stop with stop reason `tries_exhausted` or `token_budget_exhausted`. |
| R19 | WHEN the loop stops for a reason of R07, R14 or R18 THE SYSTEM SHALL save a `BlockedReport` (§4.2) to `reports/blocked-<UTC yyyy-mm-ddThh-mm>.json` (suffix `-2` to `-99` when the name is taken) naming the open node, layer, assertion and message, every attempt, the budget and the last verify report path, and return `ErrFixBudgetExhausted` (exit 7) with the outcome. |
| R20 | WHEN a blocked report is saved for a full run (`VerifyRequest.IsFullRun`) THE SYSTEM SHALL append one audit entry `{Kind: fix_loop_blocked, Subject: verify, Detail: "fix budget spent: see <path>", By: forge}` and SHALL NOT call `BlockPhase`: the last failing full verify run already blocked the phase (S54 R20), and S03 allows `BlockPhase` only from `running`. For a partial run it SHALL append nothing. |
| R21 | IF saving the blocked report fails THEN THE SYSTEM SHALL return `ErrSavingBlockedReport` (exit 1) keeping the cause; IF `AppendAudit` fails THEN it SHALL return that error unchanged after the report is saved. |
| R22 | IF the context is cancelled, or the builder stops with `aborted`, THEN THE SYSTEM SHALL stop before the next step and return `ErrVerificationCancelled` (exit 10, S54) wrapping the context error, without a blocked report. |
| R23 | IF writing the node body fails (`ErrBuildWriteNotAllowed` exit 2, `ErrSavingNodeBody` exit 1) or loading the spec, intent, profile or current body fails THEN THE SYSTEM SHALL return that error unchanged. |
| R24 | WHEN `config.LoadFixConfig` runs THE SYSTEM SHALL read `FORGE_FIX_MAX_TRIES` (default 3, allowed 0–10) and `FORGE_FIX_TOKEN_BUDGET` (default 200000, allowed 1000–10000000); IF a value is not a whole number or out of range THEN it SHALL return `ErrInvalidInput` whose field is the variable name (exit 2). |
| R25 | WHEN the user runs `forge verify --fix-budget <n>` THE SYSTEM SHALL use `n` (0–10) as the tries value instead of `FORGE_FIX_MAX_TRIES`; IF `n` is out of range THEN it SHALL exit 2 for field `fix-budget` before any verify work. |
| R26 | WHEN `forge verify` finishes through the fix loop THE SYSTEM SHALL print S54's report output for the last verify run, then `fix loop: <used> of <max> tries used, <tokens> of <budget> tokens` when at least one try ran, then `blocked report: <path>` when one was saved, and return the loop's error so `cli.Execute` prints it once. |
| R27 | WHEN `newVerifyCommand(verifyService)` (S54) is used without a fix loop THE SYSTEM SHALL behave exactly as S54 specifies; IF `--fix-budget` is set above 0 on that command THEN it SHALL exit 2 with `the fix loop is not available in this build`. |
| R28 | THE SYSTEM SHALL log, in the service only, one info line per try (node, layer, try number, outcome, tokens) and one warn line when the loop is blocked (stop reason, report path), and SHALL never log prompts, bodies or failure messages. |
| R29 | WHEN `VerifyUntilGreen(ctx, request)` is called THE SYSTEM SHALL run `RunFixLoop` with the configured tries and return the last report, the blocked report (nil when none) and the error. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only a `fail` verdict starts the loop. `blocked` (missing evidence) and `error` (infrastructure) are not code faults, so the builder is never asked to fix them. | 06-contracts.md §3 (6 check failed, 7 blocked, 9 dependency); S21 `AggregateVerdict`; S54 §4.5 |
| D02 | Infrastructure errors do not use a try; a separate small limit (2) stops endless retries. | SPEC-NOTES S62 ("infra errors don't consume tries"); §9 Q07 |
| D03 | "Re-run the failed layer and all below" = `VerifyRequest.TopLayer` = the failed layer (L0 up to it), then the original request once that passes. | coordinator note 2026-11-28; S54 §4.1 (`TopLayer`), §4.3 `VerifyNotePartial` (partial runs record no gate) |
| D04 | The fix reuses S46's builder request, writer, answer schema and prompt (same package), so a fix obeys the same write allowlist and read-only tools. | S46 §4.3–4.5, S46 §8 ("S62 reuses … the writer"); S08 builder write allowlist |
| D05 | Evidence for the builder is an allowlist of report fields (assertion, message, node id; criterion id + intent text for L4). The judge's notes, rubrics and verdict files never reach the builder. | 05-architecture.md §8 (judges isolated from builders); S08 read denylist `.forge/judge/**`; PRD §10.5 |
| D06 | An identical answer (same body and prompt bytes as the starting body or an earlier try) stops the loop at once. | research #1 (`.work/S62/research.md`: repeated identical actions mark failed repair runs; keep a patch history) |
| D07 | Each try sees the failures of the newest report only, plus the earlier tries' outcomes. | research #2 (state-bound evidence) |
| D08 | Exhaustion saves `reports/blocked-<UTC>.json` and exits 7 with `ErrFixBudgetExhausted`. On full runs the verify phase is already `blocked` by S54 (R20 of S54, verdict `fail`), so S62 adds only the `fix_loop_blocked` audit entry pointing at the blocked report. | 06-contracts.md §2 (`reports/blocked-<…>.json`), §3 row 7 (`ErrFixBudgetExhausted`); PRD 00-prd.md:404 |
| D09 | Budget defaults: 3 tries, 200 000 tokens, from `FORGE_FIX_MAX_TRIES` / `FORGE_FIX_TOKEN_BUDGET`; `--fix-budget` overrides tries only. | 06-contracts.md §4; PRD 00-prd.md:781 ("fix loop (1/3)"); §9 Q08 |
| D10 | S54's constructor `newVerifyCommand(verifyService)` keeps its signature (S61 registers it in the same wave); S62 adds `newVerifyCommandWithFixLoop(verifyService, fixLoopService)` for S68 to register. | 05-architecture.md §3 (parallel safety); 08-workflow.md rows S61, S68 |
| D11 | Tokens counted are `InputTokens + OutputTokens` of each builder run. Cost in dollars is already added by the S07 event sink. | S07 §4 `Usage`; S46 ("No AddBuildCost"); §9 Q03 |
| D12 | Every unexported helper of this spec starts with `fix` so it cannot clash with S46's or S54's unexported names in package `services`. | 05-architecture.md §3 (parallel waves merge into one package) |
| D13 | Re-running `RunVerification` inside the loop is safe for the phase: after a failing full run S54 has blocked the verify phase, and the next full run's `StartPhase(verify)` starts it again from `blocked` (S03 R07); a phase left `running` by a crash is resumed (S03 R10). Partial runs touch no phase (S54 R05). | S03 R07, R10, §4.4 transition table; S54 R05, R20 |
| D14 | The loop agrees with S46's resume rule: only an L1 `fail` is repaired; `error_infra` (verdict `error`, exit 9) is re-run without a try and `unknown` (verdict `blocked`, exit 7) stops at once (R03, R04). Bodies are written with S46's `WriteNodeBody` and the current spec hash, so a later `forge build` resume treats a fixed body like its own (L1 pass → reused, fail → rebuilt). | S46 R08, R20, D06; S54 R16 |

## 4. Contracts
Refines 06-contracts.md §5 `FixLoopService` (keeps `VerifyUntilGreen`, adds `RunFixLoop` and `FixLoopOutcome`),
§2 `reports/blocked-<…>.json` (format below), §4 env vars (ranges), §1 `forge verify` (adds `--fix-budget`).

### 4.1 Config (`internal/config/fix_config.go`)
```go
const (
    FixMaxTriesEnvName       = "FORGE_FIX_MAX_TRIES"
    FixTokenBudgetEnvName    = "FORGE_FIX_TOKEN_BUDGET"
    DefaultFixMaxTries       = 3
    DefaultFixTokenBudget    = 200000
    MaxFixTriesLimit         = 10
    MinFixTokenBudget        = 1000
    MaxFixTokenBudget        = 10000000
)
// FixConfig is the fix loop budget read from the environment.
type FixConfig struct {
    MaxTries    int
    TokenBudget int
}
// LoadFixConfig reads the fix budget with S02's readIntEnvOrDefault and checks the ranges (R24).
func LoadFixConfig() (FixConfig, error)
```
Range messages: `must be between 0 and 10`, `must be between 1000 and 10000000`.

### 4.2 Model (`internal/models/blocked_report.go`)
```go
const CurrentBlockedReportSchemaVersion = 1

// Why the fix loop stopped without a pass.
const (
    BlockedStopTriesExhausted       = "tries_exhausted"
    BlockedStopTokenBudgetExhausted = "token_budget_exhausted"
    BlockedStopRepeatedFix          = "repeated_fix"
    BlockedStopNotFixable           = "not_fixable"
)

// What one try ended with.
const (
    FixOutcomeStillFailing    = "still_failing"
    FixOutcomeMovedOn         = "moved_on"
    FixOutcomePassed          = "passed"
    FixOutcomeInvalidAnswer   = "invalid_answer"
    FixOutcomeBuilderTurnLimit = "builder_turn_limit"
    FixOutcomeBuilderBudget   = "builder_budget"
    FixOutcomeRepeatedFix     = "repeated_fix"
)

// BlockedReport is reports/blocked-<UTC>.json: the hand-over to a human when the fix loop gives up.
type BlockedReport struct {
    SchemaVersion        int          `json:"schema_version"`
    Workflow             string       `json:"workflow"`
    SpecHash             string       `json:"spec_hash"`
    CreatedAt            time.Time    `json:"created_at"`
    StopReason           string       `json:"stop_reason"`
    Reason               string       `json:"reason"` // one plain sentence, §4.4 / §4.6
    NodeID               string       `json:"node_id,omitempty"`
    Layer                string       `json:"layer"`
    Assertion            string       `json:"assertion,omitempty"`
    Message              string       `json:"message,omitempty"`
    Attempts             []FixAttempt `json:"attempts"`
    TriesUsed            int          `json:"tries_used"`
    MaxTries             int          `json:"max_tries"`
    TokensUsed           int          `json:"tokens_used"`
    TokenBudget          int          `json:"token_budget"`
    LastVerifyReportPath string       `json:"last_verify_report_path"`
}

// FixAttempt is one try of the fix loop.
type FixAttempt struct {
    Number           int            `json:"number"` // 1-based
    NodeID           string         `json:"node_id"`
    Layer            string         `json:"layer"`
    Assertion        string         `json:"assertion"`
    RunID            string         `json:"run_id"`
    Outcome          string         `json:"outcome"`
    Tokens           int            `json:"tokens"`
    BodyHashBefore   string         `json:"body_hash_before"`
    BodyHashAfter    string         `json:"body_hash_after,omitempty"` // "" when nothing was written
    Diff             FixDiffSummary `json:"diff"`
    Problem          string         `json:"problem,omitempty"` // the answer problem for invalid_answer
    VerifyReportPath string         `json:"verify_report_path,omitempty"`
}

// FixDiffSummary says what a try changed.
type FixDiffSummary struct {
    Files        []string `json:"files"` // project-relative paths written
    LinesAdded   int      `json:"lines_added"`
    LinesRemoved int      `json:"lines_removed"`
}
```
Example `reports/blocked-2026-11-28T09-00.json` (tries spent on `draft`):
```json
{
  "schema_version": 1,
  "workflow": "x-scheduled-posts",
  "spec_hash": "9f2c41aa07be5d0c1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d",
  "created_at": "2026-11-28T09:00:00Z",
  "stop_reason": "tries_exhausted",
  "reason": "3 of 3 tries used; node draft still fails L1",
  "node_id": "draft",
  "layer": "L1",
  "assertion": "out.text.length <= 280",
  "message": "got 312 characters",
  "attempts": [
    {"number": 1, "node_id": "draft", "layer": "L1", "assertion": "out.text.length <= 280", "run_id": "run-20261128T090000-a1b2c3",
     "outcome": "still_failing", "tokens": 5321, "body_hash_before": "3b1f…64 hex", "body_hash_after": "7c2e…64 hex",
     "diff": {"files": ["src/nodes/draft/body.ts"], "lines_added": 4, "lines_removed": 1},
     "verify_report_path": "reports/verify-2026-11-28T09-00-2.json"}
  ],
  "tries_used": 3,
  "max_tries": 3,
  "tokens_used": 16540,
  "token_budget": 200000,
  "last_verify_report_path": "reports/verify-2026-11-28T09-00-4.json"
}
```
(One attempt shown; hashes shortened in this example only, real ones are 64 lowercase hex. JSON is indented by 2 spaces
and ends with `\n`.)

### 4.3 Repository (`internal/repositories/blocked_report_repository.go`, Owns extension §9 Q05)
```go
// BlockedReportRepository saves fix-loop blocked reports.
type BlockedReportRepository interface {
    // SaveBlockedReport writes reports/blocked-<CreatedAt UTC yyyy-mm-ddThh-mm>.json atomically and returns the
    // FORGE_DIR-relative path. A taken name gets -2 … -99; past -99 it returns an error.
    SaveBlockedReport(report *models.BlockedReport) (string, error)
}
func NewBlockedReportRepository(forgeFileStore storage.FileStore) BlockedReportRepository
```
Errors are returned raw; the service wraps them in `ErrSavingBlockedReport`. The name rule copies S21's report repository.

### 4.4 Targets (`internal/services/fix_loop_service_target.go`, pure)
```go
// FixTarget is the node the next try repairs and the failures that point at it.
type FixTarget struct {
    Layer     string
    NodeID    string
    NodeKind  string
    Failures  []models.CheckFailure // raw, before FixEvidenceFor
    Criterion *models.SuccessCriterion // L4 only
}
// PickFixTarget walks the report's layers L0..L4 and returns the first fixable target, or ok=false with the reason.
func PickFixTarget(report *models.VerifyReport, spec *models.WorkflowSpec, intent *models.IntentContract) (target FixTarget, ok bool, reason string)
```
The first layer whose `EffectiveLayerStatus` (S21) is `fail` decides:

| layer | target node | failures | not fixable reason (exact) |
|---|---|---|---|
| L0 | none | — | `L0 lint failed; fix spec.yaml (forge design), the builder cannot` |
| L1 | first `NodeResult` with status `fail`, report order | that node's `Failures` | — |
| L2 | first failing `EdgeResult`: the `NodeID` of its first failure that has one, else the edge's `From` | the edge's failures | — |
| L3 | the `NodeID` of the first simulation failure that has one | the failures with that `NodeID` | `L3 failed without naming a node` |
| L4 | first failing `CriterionResult`: the first node in spec order whose `covers` lists the criterion and whose kind has a body | one failure `{Assertion: "criterion <id>", Message: <intent text>, NodeID: <node>}` | `criterion <id> failed and no node with a body covers it` |

In every row, a node that is not in the spec or whose kind has no body gives the reason
`node <id> (kind <kind>) has no builder-written body`.

### 4.5 Evidence, hashes and diffs (`internal/services/fix_loop_service_evidence.go`, pure)
```go
const (
    maxFixEvidenceFailures  = 10
    maxFixAssertionLength   = 200
    maxFixMessageLength     = 500
    FixInfraRetryLimit      = 2
    MinFixTokensPerTry      = 1000
)
// FixEvidenceFor returns the allowlisted failures given to the builder (R08), cut to the limits with a trailing "…".
func FixEvidenceFor(target FixTarget) []models.CheckFailure
// FixAttemptNotes turns earlier attempts into extra failures: {Assertion: "earlier try <n>", Message: "<outcome>"}.
func FixAttemptNotes(attempts []models.FixAttempt) []models.CheckFailure
// FixBodyHash is the lowercase hex sha256 of body + "\x00" + prompt.
func FixBodyHash(body string, prompt string) string
// SummarizeBodyChange counts lines only in after (added) and only in before (removed), as multisets of lines.
func SummarizeBodyChange(before string, after string) (linesAdded int, linesRemoved int)
```
The builder prompt is S46's exported `BuildNodePrompt(services.NodePromptInput{Node: <target node>, Spec, Intent,
CurrentBody, CurrentPrompt (llm only), EarlierFailures: FixEvidenceFor(target) followed by FixAttemptNotes(attempts),
AnswerProblem: <the last invalid_answer problem, or "">})`; S62 never builds prompt text itself. Strings are cut by runes, never inside a UTF-8 sequence.

### 4.6 Budget (`internal/services/fix_budget.go`, pure)
```go
// FixBudget is the budget of one loop.
type FixBudget struct {
    MaxTries    int
    TokenBudget int
}
// FixBudgetUsage is what the loop has spent.
type FixBudgetUsage struct {
    TriesUsed   int
    TokensUsed  int
    InfraReruns int
}
// FixTryAllowed says whether another try may start; when not, it returns the stop reason (R18).
func FixTryAllowed(budget FixBudget, usage FixBudgetUsage) (allowed bool, stopReason string)
// FixTokensForTry is the builder token budget for the next try: min(profileBudget, remaining).
func FixTokensForTry(budget FixBudget, usage FixBudgetUsage, profileBudget int) int
// FixBlockedReason is the report's sentence for a stop reason, e.g. "3 of 3 tries used; node draft still fails L1".
func FixBlockedReason(stopReason string, budget FixBudget, usage FixBudgetUsage, target FixTarget, notFixableReason string) string
```
Sentences: tries `<used> of <max> tries used; node <id> still fails <layer>` · tokens `<used> of <budget> tokens used;
node <id> still fails <layer>` · repeated `the builder repeated an earlier body for node <id>` · not fixable = the §4.4 reason.

### 4.7 Service (`internal/services/fix_loop_service.go`, `fix_loop_service_try.go`)
```go
// FixLoopService runs verify and, on a failure, lets the builder repair the failing node within a budget.
type FixLoopService interface {
    VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*models.VerifyReport, *models.BlockedReport, error)
    RunFixLoop(ctx context.Context, request FixLoopRequest) (FixLoopOutcome, error)
}
// UseConfiguredFixTries means "take the tries from FixLoopSettings.Budget".
const UseConfiguredFixTries = -1
type FixLoopRequest struct {
    Verify   requests.VerifyRequest
    MaxTries int // 0..10, or UseConfiguredFixTries
}
type FixLoopOutcome struct {
    Verify            VerifyOutcome          // the last verify run (S54)
    Blocked           *models.BlockedReport  // nil unless blocked
    BlockedReportPath string                 // FORGE_DIR-relative; "" unless blocked
    TriesUsed         int
    MaxTries          int
    TokensUsed        int
    TokenBudget       int
}
type FixLoopDependencies struct {
    VerifyService           VerifyService                      // S54
    PhaseService            PhaseService                       // S03
    SpecService             SpecService                        // S05
    IntentService           IntentService                      // S04
    ProfileService          ProfileService                     // S08
    CoreAdapter             adapters.CoreAdapter               // S07 / S17
    EventSink               adapters.EventSink                 // S07 EventLogService
    ProjectFileStore        storage.FileStore                  // for NewNodeBodyWriter (S46)
    BlockedReportRepository repositories.BlockedReportRepository
    Clock                   func() time.Time
    RandomSource            io.Reader                          // run id suffix; crypto/rand.Reader in wiring
    Logger                  *slog.Logger
}
type FixLoopSettings struct {
    Budget           FixBudget // from config.LoadFixConfig
    ProjectDirectory string    // absolute FORGE_PROJECT_DIR (builder working directory)
}
// NewFixLoopService returns ErrFixMisconfigured naming the first nil dependency or a bad setting.
func NewFixLoopService(dependencies FixLoopDependencies, settings FixLoopSettings) (FixLoopService, error)
```
Steps of `RunFixLoop` (each a private `fix…` function, ≤ 40 lines, ≤ 2 nesting levels): `fixCheckRequest` (R01, R25
range) → `fixRunVerify` (R02–R05, infra re-runs) → loop: `fixTryAllowed` → `fixLoadInputs` (spec, intent, builder
profile, system prompt, writer from `NewNodeBodyWriter(ProjectFileStore, profile.WriteAllowlist)`) → `PickFixTarget` →
`fixRunBuilder` (R09–R13, run id `run-<UTC yyyymmddThhmmss>-<6 hex>` per 06-contracts §8) → `fixCheckRepeat` (R14) →
`WriteNodeBody` → `fixReverify` (R15, R16) → `fixRecordAttempt`; on stop → `fixSaveBlocked` (R19–R21). Spec, intent and
profile are loaded once per loop; the current body and prompt (`CurrentBody`, `CurrentPrompt`) once per try.

### 4.8 Errors (`internal/apperrors/fix_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrFixBudgetExhausted` | `ReportPath, StopReason, NodeID, Layer, Assertion string; Attempts int` | 7 | `fix_budget_exhausted` | `verification is blocked after <n> fix tries: node "<id>" still fails <layer> <assertion> (report: reports/blocked-2026-11-28T09-00.json)`; with `not_fixable`: `verification is blocked: <layer> failed and the builder cannot fix it (report: …)`; with `repeated_fix`: `verification is blocked: the builder repeated an earlier fix for node "<id>" (report: …)` |
| `ErrFixBuilderUnavailable` | `NodeID string; Err error` (Unwrap) | 9 | `fix_builder_unavailable` | `the builder could not run for node "<id>": <err>` |
| `ErrSavingBlockedReport` | `Err error` (Unwrap) | 1 | `blocked_report_save_failed` | `could not save the blocked report: <err>` |
| `ErrFixMisconfigured` | `Dependency string` | 1 | `fix_misconfigured` | `the fix loop is not wired: <dependency> is missing` |
Shape errors reuse `ErrInvalidInput` (exit 2): fields `fix-budget` (`must be between 0 and 10`,
`the fix loop is not available in this build`), `FORGE_FIX_MAX_TRIES`, `FORGE_FIX_TOKEN_BUDGET`. Cancellation reuses
S54's `ErrVerificationCancelled`. S46, S54, S03, S04, S05, S08 errors pass through unchanged.

### 4.9 Command (`internal/cli/verify_command.go`, changed)
```go
// newVerifyCommand stays as S54 wrote it and now calls newVerifyCommandWithFixLoop(verifyService, nil).
func newVerifyCommand(verifyService services.VerifyService) *cobra.Command
// newVerifyCommandWithFixLoop builds `forge verify` with the fix loop (registered by S68).
func newVerifyCommandWithFixLoop(verifyService services.VerifyService, fixLoopService services.FixLoopService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge verify` | none | S54's flags + `--fix-budget <n>` (0–10; not set = `FORGE_FIX_MAX_TRIES`) | S54's text or JSON for the last run, then the fix lines of R26 (text mode only) | S54's codes, plus 7 for `ErrFixBudgetExhausted` |

With a fix loop the command calls `RunFixLoop(command.Context(), FixLoopRequest{Verify: <S54 request>, MaxTries:
<flag value, or UseConfiguredFixTries when the flag was not changed>})` instead of `RunVerification`, and prints the
S54 report with `mappers.ToVerifyReportDTO(outcome.Verify.Report, outcome.Verify.ReportPath,
outcome.Verify.HTMLReportPath, outcome.Verify.GateRecorded)`. When `outcome.Verify.Report` is nil (an error before any
report) nothing but the error is printed. Text example after a repaired run:
```
verdict: pass (x-scheduled-posts, spec 9f2c41aa07be)
  L0  pass  mandatory  14 rules
  L1  pass  mandatory  6/6 nodes pass
report: reports/verify-2026-11-28T09-00-3.json
gate verify_thresholds: approved
fix loop: 1 of 3 tries used, 5321 of 200000 tokens
```

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/config/fix_config.go (+ `fix_config_test.go`) | new | config | §4.1 | internal/config/config.go |
| 2 | internal/models/blocked_report.go | new | model | §4.2 | internal/models/project_state.go |
| 3 | internal/apperrors/fix_errors.go (+ `fix_errors_test.go`) | new | errors | §4.8 | internal/apperrors/project_errors.go |
| 4 | internal/repositories/blocked_report_repository.go (+ `_test.go`) | new | repository | §4.3 (Owns extension, Q05) | internal/repositories/project_repository.go; S21 report repository name rule |
| 5 | internal/services/fix_budget.go (+ `fix_budget_test.go`) | new | service | §4.6 pure | internal/services/project_service_guards.go |
| 6 | internal/services/fix_loop_service_target.go, fix_loop_service_evidence.go (+ tests) | new | service | §4.4, §4.5 pure | internal/services/project_service_guards.go |
| 7 | internal/services/fix_loop_service.go, fix_loop_service_try.go | new | service | §4.7 | internal/services/project_service.go |
| 8 | internal/services/fix_loop_service_test.go | new | test | loop rows of §7 with fakes `fakeVerifyService` (returns scripted outcomes/errors in order), `fakePhaseService`; a scripted core adapter via S07's `NewScriptedCoreAdapter` with a temp script, or a `fakeCoreAdapter` in the test file | internal/services/project_service_test.go |
| 9 | internal/cli/verify_command.go (+ `verify_command_fix_test.go`) | changed | cli | `--fix-budget`, `newVerifyCommandWithFixLoop`, fix lines | internal/cli/init_command.go |
| 10 | docs/features/002-forge-v1/built/S62-fix-loop.md | new | docs | what was built | — |

`verify_command.go` is S54's file; S62 is the only wave-8 spec that changes it (08-workflow.md row S62). Command
tests go in a new file `internal/cli/verify_command_fix_test.go` so S54's test file is not edited.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | first verify passes | outcome returned; no builder call; no fix line printed |
| E02 | first verify `blocked` (exit 7 from S54) | returned unchanged; no blocked report of S62 |
| E03 | `--fix-budget 0`, verify fails | S54's `ErrVerificationFailed`, exit 6; no builder call |
| E04 | `--fix-budget 11` or `-1` | exit 2 `fix-budget: must be between 0 and 10`; verify not run |
| E05 | `FORGE_FIX_TOKEN_BUDGET=abc` | exit 2 field `FORGE_FIX_TOKEN_BUDGET` `must be a whole number` |
| E06 | L1 `draft` fails, first fix passes | 1 try used; final outcome = original request's run; gate recorded by S54; exit 0 |
| E07 | L1 fails three times | blocked report with 3 attempts `still_failing`, stop `tries_exhausted`; exit 7; phase verify stays `blocked` (set by S54), audit `fix_loop_blocked`; `BlockPhase` not called by S62 |
| E08 | builder returns the starting body unchanged | attempt `repeated_fix`, stop `repeated_fix`; nothing written; verify not re-run |
| E09 | second try returns try 1's body | same as E08 on try 2 |
| E10 | builder `ErrCoreUpstream` twice then success | no try used for the two failures; third call counts as try 1 |
| E11 | builder `ErrCoreUpstream` three times | exit 9 `ErrFixBuilderUnavailable`; no blocked report; body unchanged |
| E12 | verify re-run returns `ErrVerificationInfrastructure` once | re-run once more; no try used |
| E13 | builder stops `max_turns` | try counted `builder_turn_limit`; tokens counted; next try or blocked |
| E14 | builder answer `node_id` wrong | try counted `invalid_answer`; next prompt has `answer_problem` |
| E15 | 199 500 tokens used, 500 left | stop `token_budget_exhausted` before the next try |
| E16 | L0 lint fails | blocked `not_fixable` with the L0 reason; 0 attempts; exit 7 |
| E17 | L4 criterion `SC3` fails, covered by `draft` (llm) | target `draft`, evidence `criterion SC3: <intent text>`; judge note not in prompt |
| E18 | L4 criterion covered only by an `action` node | blocked `not_fixable` `criterion SC3 failed and no node with a body covers it` |
| E19 | L2 edge failure without a node id | target = edge `From` |
| E20 | fixing `draft` makes L1 pass and L2 fail | attempt `moved_on`; next try targets the L2 node |
| E21 | failure message of 5 000 characters with emoji | cut to 500 runes + `…`; valid UTF-8 |
| E22 | two blocked reports in one minute | second is `blocked-2026-11-28T09-00-2.json` |
| E23 | saving the blocked report fails | exit 1 `ErrSavingBlockedReport`; no audit entry |
| E24 | `--layer L1` (partial run) exhausts the budget | blocked report saved; no audit entry |
| E25 | context cancelled during the builder run | exit 10 `ErrVerificationCancelled`; no blocked report |
| E26 | writer refuses the path (`ErrBuildWriteNotAllowed`) | exit 2 unchanged |
| E27 | S54 constructor without fix loop and `--fix-budget 2` | exit 2 `the fix loop is not available in this build` |
| E28 | `--json` with a repaired run | stdout = S54 JSON only; no fix lines |
| E29 | L1 has `draft` `fail` and `score` `unknown` (verdict `blocked`) | `ErrVerificationBlocked` returned unchanged; no builder run (S46 rule: `unknown` stops) |

## 7. Test plan (TDD order)
Service tests use `storage.NewMemoryFileStore()` (project and Forge stores), `testutil.FixedClock()`,
`testutil.DiscardLogger()` (or a JSON handler over a buffer for R28), `bytes.NewReader` of fixed bytes as the random
source, the S05 x-posting spec from `testutil.NewMemoryStoreWithSpec`, `testutil.NewJobSearchIntent()`-style intent
with criteria, and fakes in the test file: `fakeVerifyService` (a queue of `(VerifyOutcome, error)` pairs plus the
requests it saw), `fakeCoreAdapter` (a queue of `(AgentRunResult, error)` and the requests it saw), `fakePhaseService`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R24 | unit | TestLoadFixConfigReadsDefaultsAndRejectsBadValues | internal/config/fix_config_test.go | table: unset → 3/200000; `abc`, `11`, `-1`, `999`, `10000001` → exit 2 with the env name (E05) |
| T02 | R19, R21 | unit | TestFixErrorsKeepExitCodesMessagesAndCauses | internal/apperrors/fix_errors_test.go | table over §4.8 incl. the three `ErrFixBudgetExhausted` messages; `errors.Is` via Unwrap |
| T03 | R19 | unit | TestSaveBlockedReportWritesTheExampleAndAddsSuffixes | internal/repositories/blocked_report_repository_test.go | bytes equal §4.2 shape; `-2` on second save (E22); past `-99` → error |
| T04 | R21 | unit | TestSaveBlockedReportReturnsStorageErrorRaw | internal/repositories/blocked_report_repository_test.go | `testutil.FailingFileStore` → `errors.Is(err, testutil.ErrDiskFull)` |
| T05 | R18 | unit | TestFixTryAllowedStopsOnTriesAndTokens | internal/services/fix_budget_test.go | table: tries left/none, tokens ≥/< 1000 (E15); `FixTokensForTry` min rule |
| T06 | R19 | unit | TestFixBlockedReasonWritesOneSentencePerStopReason | internal/services/fix_budget_test.go | exact §4.6 sentences |
| T07 | R06, R07 | unit | TestPickFixTargetChoosesTheLowestFailingLayerAndNode | internal/services/fix_loop_service_target_test.go | table: L0 (E16), L1 first failing node, L2 NodeID / From (E19), L3 with/without NodeID, L4 covering body node (E17) / none (E18), node kind without body |
| T08 | R08 | unit | TestFixEvidenceForKeepsOnlyAllowlistedFieldsWithinLimits | internal/services/fix_loop_service_evidence_test.go | ≤ 10 failures; 200/500 rune cuts with `…` (E21); L4 has intent text, not the criterion note |
| T09 | R14, R16 | unit | TestFixBodyHashAndSummarizeBodyChange | internal/services/fix_loop_service_evidence_test.go | NUL separator matters; multiset line counts |
| T10 | R01 | unit | TestNewFixLoopServiceRejectsMissingDependencies | internal/services/fix_loop_service_test.go | each nil dependency → `ErrFixMisconfigured` naming it |
| T11 | R01, R02 | unit | TestRunFixLoopReturnsAPassingRunWithoutCallingTheBuilder | internal/services/fix_loop_service_test.go | E01; core fake not called |
| T12 | R03 | unit | TestRunFixLoopReturnsBlockedAndOtherErrorsUnchanged | internal/services/fix_loop_service_test.go | table: `ErrVerificationBlocked`, `ErrVerifyInputMissing` → same error, no report (E02, E29) |
| T13 | R05 | unit | TestRunFixLoopWithZeroTriesBehavesLikeVerify | internal/services/fix_loop_service_test.go | E03 exit 6 |
| T14 | R09, R15, R17 | unit | TestRunFixLoopRepairsAFailingNodeAndRerunsTheFailedLayerThenTheFullRequest | internal/services/fix_loop_service_test.go | E06: builder request fields (profile, tools, allowlist, schema, budget, working dir, prompt holds evidence); verify requests `TopLayer L1` then the original; prompt equals `BuildNodePrompt` of the expected `NodePromptInput`; body written with marker for the current spec hash |
| T15 | R10, R16, R18, R19 | unit | TestRunFixLoopWritesABlockedReportWhenTriesRunOut | internal/services/fix_loop_service_test.go | E07: 3 attempts `still_failing`, tokens summed, report fields, exit 7 |
| T16 | R18 | unit | TestRunFixLoopStopsWhenTheTokenBudgetIsSpent | internal/services/fix_loop_service_test.go | stop `token_budget_exhausted` (E15) |
| T17 | R14 | unit | TestRunFixLoopStopsOnARepeatedFix | internal/services/fix_loop_service_test.go | E08, E09: nothing written, verify not re-run |
| T18 | R11 | unit | TestRunFixLoopCountsAnInvalidAnswerAndPassesTheProblemOn | internal/services/fix_loop_service_test.go | E14 |
| T19 | R12 | unit | TestRunFixLoopCountsBuilderTurnAndBudgetStops | internal/services/fix_loop_service_test.go | table: `max_turns`, `budget` (E13) |
| T20 | R04, R13 | unit | TestRunFixLoopRetriesInfrastructureErrorsWithoutUsingTries | internal/services/fix_loop_service_test.go | E10, E12: tries unchanged; limit 2 shared |
| T21 | R04, R13 | unit | TestRunFixLoopReturnsInfrastructureErrorsWhenTheRetryLimitIsSpent | internal/services/fix_loop_service_test.go | E11 exit 9 `ErrFixBuilderUnavailable`; verify infra → `ErrVerificationInfrastructure`; no blocked report |
| T22 | R16 | unit | TestRunFixLoopMovesOnToTheNextFailingLayer | internal/services/fix_loop_service_test.go | E20 `moved_on`, next target in L2 |
| T23 | R07, R19 | unit | TestRunFixLoopBlocksAtOnceWhenNothingIsFixable | internal/services/fix_loop_service_test.go | E16, E18: 0 attempts, `not_fixable` |
| T24 | R20 | unit | TestRunFixLoopAuditsTheBlockOnlyForFullRuns | internal/services/fix_loop_service_test.go | full → audit `fix_loop_blocked` (subject verify, detail names the blocked report), `fakePhaseService` records no `BlockPhase` call (E07); `--layer L1` → no audit (E24) |
| T25 | R21 | unit | TestRunFixLoopReturnsSaveAndPhaseErrors | internal/services/fix_loop_service_test.go | E23: `ErrSavingBlockedReport`, no audit; `AppendAudit` error after save returned unchanged |
| T26 | R22 | unit | TestRunFixLoopStopsWhenCancelled | internal/services/fix_loop_service_test.go | E25 cancelled ctx and `aborted` stop → `ErrVerificationCancelled`, `errors.Is(err, context.Canceled)` |
| T27 | R23 | unit | TestRunFixLoopReturnsWriterAndLoadErrorsUnchanged | internal/services/fix_loop_service_test.go | E26 `ErrBuildWriteNotAllowed` (2); spec load error |
| T28 | R28 | unit | TestRunFixLoopLogsTriesWithoutPromptsOrBodies | internal/services/fix_loop_service_test.go | one info per try, one warn on block; no body, prompt or message text in the buffer |
| T29 | R29 | unit | TestVerifyUntilGreenUsesTheConfiguredTries | internal/services/fix_loop_service_test.go | MaxTries from settings; returns report, blocked report, error |
| T30 | R25, R26 | command | TestVerifyCommandWithFixBudgetPrintsTheFixLine | internal/cli/verify_command_fix_test.go | fake `FixLoopService` sees `MaxTries 2`; text ends with the fix line; not set → `UseConfiguredFixTries` |
| T31 | R25 | command | TestVerifyCommandRejectsAnOutOfRangeFixBudget | internal/cli/verify_command_fix_test.go | E04 exit 2; fake not called |
| T32 | R19, R26 | command | TestVerifyCommandPrintsTheBlockedReportPathAndExitsSeven | internal/cli/verify_command_fix_test.go | `blocked report:` line; exit 7; message once on stderr |
| T33 | R27 | command | TestVerifyCommandWithoutFixLoopKeepsS54BehaviourAndRejectsFixBudget | internal/cli/verify_command_fix_test.go | E27 exit 2; no flag → fake VerifyService called as in S54 |
| T34 | R26 | command | TestVerifyCommandWithFixLoopPrintsOnlyJSONOnStdout | internal/cli/verify_command_fix_test.go | E28 |
| T35 | R15, R17 | e2e (handed to wire-wave-8) | TestVerifyRepairsAFailingNodeWithTheScriptedBuilder | tests/e2e/wave_08_e2e_test.go | compiled project with a failing `draft` body; scripted core returns a fixed body; `forge verify --layer L1` exits 0; `fix loop: 1 of 3 tries used` |
| T36 | R19, R20 | e2e (handed to wire-wave-8) | TestVerifyWritesABlockedReportWhenTheFixBudgetRunsOut | tests/e2e/wave_08_e2e_test.go | scripted builder always returns a still-failing new body; `--fix-budget 2`; exit 7; `reports/blocked-*.json` names node, assertion, 2 attempts |

## 8. Out of scope
- Fixing `pass_with_warnings` (L4 `warn`) results; fixing spec.yaml (L0) or connector code; keeping or restoring a
  "best" earlier body (the last body stays; every attempt's hashes are in the report).
- Fix-loop fields in `--json` output (the blocked report file holds them); a `forge fix` command.
- Wiring (S68): build `config.LoadFixConfig()`, `repositories.NewBlockedReportRepository(app.FileStore)` and
  `services.NewFixLoopService(FixLoopDependencies{VerifyService, PhaseService, SpecService, IntentService,
  ProfileService, CoreAdapter, EventSink, ProjectFileStore, BlockedReportRepository, Clock: time.Now, RandomSource:
  crypto/rand.Reader, Logger}, FixLoopSettings{Budget: FixBudget{MaxTries, TokenBudget}, ProjectDirectory: absolute
  Config.ProjectDirectory})`; register `newVerifyCommandWithFixLoop(verifyService, fixLoopService)` in place of
  `newVerifyCommand(verifyService)`; add e2e rows T35–T36 (scripted-core builder entries for the fixed body).
- S69 (pipeline) calls `VerifyUntilGreen`; S63 passes `ScopedNodeIDs` through `FixLoopRequest.Verify` unchanged.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should an L4 `warn` (PRD 00-prd.md:781 example) start the fix loop? | No; only a `fail` verdict does (a warn already passes the gate) |
| Q02 | An L2 failure without a node id: repair the producer or the consumer? | The edge's `From` (producer) |
| Q03 | Which tokens count against `FORGE_FIX_TOKEN_BUDGET`? | `InputTokens + OutputTokens`; cache tokens are not counted |
| Q04 | On a block, keep the last body or restore the starting one? | Keep the last body; the report lists every body hash |
| Q05 | The Owns cell has no repository file, but saving a model belongs in a repository (AGENTS.md §3). | New file `internal/repositories/blocked_report_repository.go(+_test)`; no other spec touches it; orchestrator to confirm |
| Q06 | Should `--json` include the fix loop result? | No; S54's DTO is printed unchanged (no DTO file is owned); the error and the blocked report file carry the rest |
| Q07 | How many infrastructure retries? | 2 in the whole loop, shared by verify and builder |
| Q08 | Should `--fix-budget` also set the token budget? | No; tries only; tokens via `FORGE_FIX_TOKEN_BUDGET` |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/config/... ./internal/apperrors/... ./internal/repositories/... ./internal/services/... ./internal/cli/...
go test -race -run 'Fix|Blocked|VerifyCommand' ./internal/...
make verify
```

## 11. Research notes
- Patch history with a hash per body; an identical answer stops the loop (`.work/S62/research.md` #1).
- State-bound evidence: each try sees the newest report's failures and the earlier outcomes (#2).
