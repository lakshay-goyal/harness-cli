# S54 · Verify ladder

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 7 · **Depends on:** S03, S04, S05, S07, S12, S21, S22, S23, S39, S40, S41, S42, S43, S44, S46, S47, S48, S50, S52
- **Requirements covered:** REQ-C13, REQ-F07, REQ-F08
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Every check of the verification ladder exists as its own service after wave 6: lint (S12 with the S22 cost and S23 policy
rules), node tests (S42), LLM evals (S40), agent trajectory evals (S41), edge tests (S43), simulation (S44), the
traceability matrix (S47) and the holistic judge (S48). Nothing runs them in order, decides which layers are mandatory,
turns the results into one saved report, or records the `verify_thresholds` gate. Today the repo has no verify command at
all: the only commands are `init`, `status` and `version` (`internal/cli/init_command.go:16`, `internal/cli/status_command.go:13`).
The PRD says "Layers run bottom-up, and a layer starts only after the ones before it pass" (00-prd.md:401) and that the
verify gate is "All thresholds met; no unknowns on mandatory checks" (00-prd.md:407). It also asks for "an L0-only fast
path for read-only, low-blast workflows" (PRD §18, 00-prd.md:863) and for scoped re-verification after a change, where
"L0, L3 and L4 always run in full" (PRD §8.2, 00-prd.md:516).
S41 left agent nodes `unknown` until someone supplies a real `AgentTrajectorySource` (S41 §9 Q01). This spec adds one that
reads recorded agent eval runs from the event log, so an agent node can pass L1 once its runs are recorded. It also
defines the port that produces those runs, `AgentEvalRunner`: for each eval case of an agent node, L1 asks the runner
(S58's `NewAgentSDKEvalRunner`, wired by S61) to run the node once in a sandbox and record the run (03-answers.json Q04/Q05, decisions D25/D26).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `VerifyRequest.Validate()` runs THE SYSTEM SHALL accept `TopLayer` blank or exactly one of `L0`, `L1`, `L2`, `L3`, `L4`; `NodeID` blank or matching `^[a-z][a-z0-9_]{0,63}$`; `K` from 0 to 20; and every `ScopedNodeIDs` entry matching the node id pattern. IF a value breaks a rule THEN it SHALL return `ErrInvalidInput` (exit 2) with field `layer`, `node`, `k` or `scoped_node_ids`. |
| R02 | IF `NodeID` is set and `TopLayer` is `L0`, `L2`, `L3` or `L4`, or `NodeID` and `ScopedNodeIDs` are both set THEN `Validate` SHALL return `ErrInvalidInput` with field `node`. A blank `TopLayer` with a `NodeID` SHALL mean `L1`. |
| R03 | WHEN `RunVerification` starts THE SYSTEM SHALL load the spec (`SpecService.GetSpec("spec.yaml")`), its hash (`SpecService.SpecHash`) and the intent (`IntentRepository.FindIntent`) before anything else. IF one of them fails THEN it SHALL return that error unchanged (a missing intent file becomes `ErrVerifyInputMissing`, exit 3), save no report and not touch the phase. |
| R04 | IF `NodeID` or a `ScopedNodeIDs` entry names no node of the spec THEN THE SYSTEM SHALL return `ErrInvalidInput` with field `node` or `scoped_node_ids` (exit 2) before any layer runs. |
| R05 | WHEN the run is a full run (no `NodeID`, `TopLayer` blank or `L4`) THE SYSTEM SHALL call `PhaseService.StartPhase(verify)` before the first layer and return its error unchanged (for example exit 5 when build has not passed). A partial run SHALL not call any `PhaseService` method. |
| R06 | THE SYSTEM SHALL run the layers in the order L0, L1, L2, L3, L4 and stop at `TopLayer`. WHEN a mandatory layer's effective status (S21 `EffectiveLayerStatus`) is not `pass` or `warn` THE SYSTEM SHALL run no higher layer, leave the higher layers out of `Layers`, and add the note `not run: <layer> is <status>` to the stopping layer. |
| R07 | WHEN L0 runs THE SYSTEM SHALL call `SpecLintService.LintSpec("spec.yaml")` and set `Rules` to `RulesRun`; the status SHALL be `fail` when the call returns `ErrLintFailed` (one `CheckFailure` per error finding, assertion = rule id, `NodeID` from the finding, at most 20), `warn` when the report has warning findings only, and `pass` otherwise. |
| R08 | WHEN L0 passes or warns and the request has `Full` false THE SYSTEM SHALL decide the fast path with `DecideFastPath(spec, intent)`. WHEN it is eligible THE SYSTEM SHALL record L1, L2, L3 and L4 with status `skipped` and the note `fast path: <reasons>`, run none of them, and use only `L0` as the mandatory layer. |
| R09 | `DecideFastPath` SHALL return eligible only when all hold: (F1) no node has effects `write` or `external_write`; (F2) no node has kind `agent` or `llm`; (F3) the intent has no `irreversible_actions`; (F4) the intent has a blank `regulated_domain`. Otherwise it SHALL return not eligible with one reason per broken rule, in rule order. |
| R10 | WHEN L1 runs THE SYSTEM SHALL call `L1RunnerService.RunNodeTests(ctx, ids)` once with only the chosen nodes whose kind has S39 test files (S46 `NodeKindHasL1Tests(kind)` true), and not call it when there are none. It SHALL then call `LLMEvalService.EvaluateNode(ctx, id, K)` for each chosen `llm` node and `TrajectoryEvalService.EvaluateAgentNode(ctx, id)` for each chosen `agent` node, in spec order. A chosen `branch` node SHALL get a provisional result `skipped` with the note `branch node: L1 status comes from the L2 edge tests` (R25). The chosen nodes SHALL be every node, the one `NodeID`, or the scoped nodes to re-run (R15). Before `EvaluateAgentNode` for an agent node THE SYSTEM SHALL record that node's missing eval runs (R26–R28). |
| R11 | WHEN L1 results are merged THE SYSTEM SHALL keep one `NodeResult` per chosen node in spec order. The status SHALL be `CombineCheckStatuses` of the runner's result and the eval's result, metrics SHALL be merged (an eval metric wins over a runner metric with the same key), and failures SHALL be joined (runner first). A node whose kind has no L1 tests SHALL be judged on its eval result alone; a missing runner result is not an error for it. A chosen node with no result from any source it should have SHALL get status `unknown` and the failure assertion `no_result`. |
| R12 | WHEN a merged node result is checked THE SYSTEM SHALL apply `CheckNodeThresholds(node, result)`: for every key in the node's `verify.thresholds`, a metric missing, `n/a`, or not a number, fraction `a/b` or `true`/`false` SHALL make the node at least `unknown` (assertion `threshold_unmeasured`); a measured value below the threshold SHALL make the node `fail` (assertion `threshold`) even when the evaluator said `pass`. |
| R13 | WHEN the spec has at least one data edge (a node input bound by S43 `NodeInputBindings` to another node's output) THE SYSTEM SHALL run L2 with `EdgeTestService.RunEdgeTests(ctx)` and treat L2 as mandatory. WHEN it has none THE SYSTEM SHALL record L2 as `skipped` with the note `no data edges`, not call S43, and treat L2 as optional. |
| R14 | WHEN L3 runs THE SYSTEM SHALL call `SimulationService.Simulate(ctx, SimulateRequest{Window: "7d", Faults: true, Seed: 1})` and keep the returned run id for L4. WHEN L4 runs THE SYSTEM SHALL call `HolisticJudgeService.JudgeSimulation(ctx, runID)` first, then `TraceabilityService.ScoreMatrix(ctx, TraceabilityEvidence{NodeTests: L1, Simulation: L3, Judge: judge layer})`, use the outcome's `Layer` as L4, copy `JudgeHumanAgreement` from the judge layer, and set `VerifyReport.JudgeFellBack` from `HolisticJudgeOutcome.FellBack` or any L1 node metric `judge_fell_back` equal to `true`. |
| R15 | WHEN `ScopedNodeIDs` is set THE SYSTEM SHALL re-run L1 only for the scoped nodes plus every node whose earlier result cannot be carried over, and SHALL carry over a node's `NodeResult` from `ReportRepository.FindLatestReport()` only when that report has the node with the same id and kind and status `pass` or `warn`; a carried result SHALL get the note `carried: <node> from the report of <created_at>`. L0, L2, L3 and L4 SHALL run in full. IF the latest report cannot be found or read THEN every node SHALL be re-run. |
| R16 | IF a layer's service returns an error THEN THE SYSTEM SHALL turn it into the layer result with `LayerResultFromError(layer, err)`, reading the exit code with `errors.As` into `apperrors.ExitCoder`: `context.Canceled`, `context.DeadlineExceeded` or exit code 10 SHALL stop the run and return `ErrVerificationCancelled` (exit 10) with no report saved and the phase not blocked; exit code 9 SHALL give status `error_infra`; for layer `L3`, exit code 5 (an S44 precondition such as `ErrSimulationNotBuilt`) SHALL also give `error_infra`; any other error SHALL give status `unknown`. The layer SHALL get one failure with assertion `<layer>_not_run` and the error text as message. |
| R17 | WHEN the layers are done THE SYSTEM SHALL build the `VerifyReport` (schema version 1, workflow = spec id, spec hash, `CreatedAt` = clock in UTC, `MandatoryLayers` = `MandatoryVerifyLayers(…)`, cost) and set `Verdict = AggregateVerdict(Layers, MandatoryLayers)`. `MandatoryVerifyLayers` SHALL return the fast-path set `[L0]`, or L0 to `TopLayer` without L2 when L2 is optional. |
| R18 | WHEN the report is built THE SYSTEM SHALL set `Cost.BuildUSD` from `PhaseService.CurrentState().BuildCostUSD` (0 on a partial run) and `Cost.ProjectedRunUSDMonth` from `CostService.ProjectMonthlyCost(spec, intent).TotalUSDPerMonth`. IF the projection fails THEN the cost SHALL stay 0 and L0 SHALL get the note `cost projection unavailable: <error>`. |
| R19 | WHEN the report is built THE SYSTEM SHALL save it with `ReportRepository.SaveReport` and then, when an HTML writer is configured, write the HTML with `VerifyHTMLWriter.WriteHTMLReport(report)`. IF saving fails THEN it SHALL return the repository's error (exit 1). IF the HTML write fails THEN it SHALL return `ErrWritingVerifyHTML` (exit 1), keep the JSON report, and record no gate. |
| R20 | WHEN a full run's verdict is `pass` or `pass_with_warnings` and both files are written THE SYSTEM SHALL call `RecordGate(GateRecord{Gate: verify_thresholds, Decision: approved, DecidedBy: verifier, DecidedAt: clock, Note: <report path>})` and then `CompletePhase(verify)`. WHEN a full run's verdict is `fail`, `blocked` or `error` THE SYSTEM SHALL call `BlockPhase(verify, "<verdict>: see <report path>")`. A phase error SHALL be returned unchanged after the report is saved. |
| R21 | WHEN the verdict is `fail`, `blocked` or `error` THE SYSTEM SHALL return the outcome together with `ErrVerificationFailed` (exit 6), `ErrVerificationBlocked` (exit 7) or `ErrVerificationInfrastructure` (exit 9) naming the report path and the layers with that status; a pass verdict SHALL return no error. `Verify` SHALL return `outcome.Report` and the same error. |
| R22 | WHEN `CollectTrajectories(ctx, spec, node)` of the event-log source runs THE SYSTEM SHALL hash the spec, list all events once, and group, in first-seen order, only the events whose run id starts with `agent-eval-<first 12 hex of the spec hash>-<node id>-` and has a non-blank case id after it; each group SHALL become one trajectory through S41 `TrajectoryFromEvents(runID, caseID, events)`, keeping at most the last 50 groups. Events of every other run SHALL be ignored. |
| R23 | WHEN a group has `outcome_check` events THE SYSTEM SHALL decode each into `OutcomeCheckEventData` and set `Outcome{Checked: true, Checks}` in event order. IF `TrajectoryFromEvents` fails or an `outcome_check` event does not decode THEN the trajectory SHALL keep only `RunID`, `CaseID` and `InfraReason` = the error text. IF hashing or listing fails THEN `CollectTrajectories` SHALL return that error (S41 makes it `error_infra`). |
| R24 | WHEN `forge verify` runs THE SYSTEM SHALL build a `VerifyRequest` from `--layer`, `--node`, `--k` and `--full`, validate it, call `RunVerification` once, and print the DTO as text, or as indented JSON with `--json`, to `command.OutOrStdout()` before it returns the service's error. IF validation fails THEN it SHALL print nothing and return the error. |
| R25 | WHEN L2 has run (or was skipped) and the chosen nodes include `branch` nodes THE SYSTEM SHALL replace each provisional branch result with `CombineCheckStatuses` of the L2 `EdgeResult`s whose `From` or `To` is that node (failures copied with the edge as subject); IF there is no such edge result (no data edge, or L2 skipped) THEN the branch node SHALL be `unknown` with assertion `no_result`. It SHALL then recompute the L1 status, and IF `LadderMayContinue(L1)` is now false THEN it SHALL run no layer above L2 (R06 note on L1). On a `--node` run of a branch node (L0+L1 only) the node SHALL stay `unknown` with the note `branch node needs L2; run the full ladder`. |
| R26 | WHEN L1 reaches a chosen `agent` node and `AgentEvalRunner` is set THE SYSTEM SHALL load the node's visible eval cases with S40 `EvalRepository.FindEvalCases(<verify.eval_set, else evals/<node-id>/cases.jsonl>)` (a missing file means no cases), keep at most `maxAgentEvalRunsPerNode` (50) in file order, list the events once (`EventRepository.ListEvents`), and for each kept case whose run id `AgentEvalRunID(specHash, node.ID, case.ID)` has no event yet call `RunAgentEval(ctx, spec, node, runID, case.ID, case.Input)` once, one case after another, and then call `EvaluateAgentNode`. It SHALL pass only the case id and input, never `Expectation`, `CanaryToken`, a rubric or any other judge text. A case whose run id already has events SHALL not be run again. |
| R27 | IF `RunAgentEval` returns an error THEN THE SYSTEM SHALL run no further case of that node, not call `EvaluateAgentNode` for it, and give the node status `error_infra` (never `pass`) with one failure, assertion `agent_eval_infra` and the error text as message; `context.Canceled`, `context.DeadlineExceeded` or exit code 10 SHALL instead stop the run as R16 says (exit 10). IF listing the events or loading the cases fails THEN the node SHALL get the same `error_infra` result and the runner SHALL not be called, except that a `*repositories.EvalDecodeError` (a bad line in the user's case file) SHALL give status `unknown` with assertion `agent_eval_cases`. |
| R28 | WHEN `AgentEvalRunner` is nil THE SYSTEM SHALL run no eval case and score each agent node only from the runs already in the event log, so a node with no recorded run stays `unknown` (E13). `NewVerifyService` SHALL accept a nil `AgentEvalRunner`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The request type is `requests.VerifyRequest`, not `models.VerifyRequest`: S54 owns no model file and input structs live in `requests` (AGENTS.md §3). This is the same move as D15 for S29. The orchestrator updates the 06-contracts §5 row. | 08-workflow.md:79 (Owns); decisions.md D15; Q01 |
| D02 | `RunVerification` returns a `VerifyOutcome` (report, report path, HTML path, gate recorded). `Verify` keeps the contract signature and returns `outcome.Report`. The command needs the paths; S62 and S63 may use either. | 06-contracts.md §5 (`Verify`); 05-architecture.md §9 step 6 |
| D03 | `--layer Lx` runs the ladder up to and including Lx. A layer only runs after the lower ones pass, so "only Lx" has no meaning. `--node id` runs L0 and L1 for that one node. | PRD §10 (00-prd.md:595 "A layer runs only after the layers below it pass") |
| D04 | Only a full run (L0 to L4, every node, or a scoped re-verify) touches the phase and can record `verify_thresholds`. A partial run is a quick check: it saves its report (verdict over the layers it ran) but never approves the gate. | PRD §8 phase 4 gate (00-prd.md:407); PRD §8.2 scoped re-verify (00-prd.md:516); Q08 |
| D05 | Mandatory layers: L0, L1, L2, L3, L4 for a full ladder; L2 is optional and `skipped` when the spec has no data edge (S43 would return `unknown` for a control-only spec and left this choice to S54); the fast path has only L0. L5 is the production canary and is never part of verify. | S21 D07 (S54 chooses the set); S43 §8 (`.work` REFINEMENTS S43); PRD §10 (00-prd.md:594) |
| D06 | The ladder goes on past a layer whose effective status is `pass` or `warn`. `warn` is "pass with warnings" in S21's table, so it does not stop the ladder. | S21 §4.3 table rows 5–6; PRD 00-prd.md:401 |
| D07 | The fast path is defined by four checks F1–F4 (R09). "Read-only" = no `write` or `external_write` effect (S05 effects enum). "Low-blast" = no agent or llm node (their mandatory checks are evals and trajectory safety that L0 cannot see), no irreversible action and no regulated domain (S04 fields, S24 policy). `--full` turns it off. | PRD §18 (00-prd.md:863); PRD node kinds table (00-prd.md:213-221); S04 §4 `IrreversibleActions`, `RegulatedDomain`; Q03 |
| D08 | Per-node threshold maths stays in S40 (llm) and S41 (agent). S54 adds one cross-check for every node kind: a threshold in the spec with no measured metric is `unknown`, and a measured value below it is `fail`. A missing score fails clearly, never passes quietly. | S40 R24; S41 R16; .work/S54/research.md #2 (https://oneuptime.com/blog/post/2026-08-31-llm-evaluation-ci-regression-gate/markdown) |
| D09 | Scoped re-verify takes `ScopedNodeIDs` (filled by S63 from the S52 re-verify plan). A result is carried over only when it is provably reusable (same id and kind, `pass`/`warn`, readable latest report). Everything else re-runs. | PRD §8.2 (00-prd.md:516); .work/S54/research.md #1 (https://docs.datadoghq.com/tests/test_impact_analysis/troubleshooting/); Q02 |
| D10 | Layer services that return an error never abort the ladder (except cancellation): exit 9 means a tool is broken, so it gives `error_infra` (retry). On L3, an S44 precondition error (exit 5, e.g. `ErrSimulationNotBuilt`) is also `error_infra`: a full run has already passed `StartPhase(verify)`, which needs build passed, so a missing compiled project means a broken environment, not missing evidence. Any other error means evidence is missing, so it gives `unknown` (blocked, needs a human); this covers S48's `ErrSimulationNotCompleted` (5) on L4. Exit codes are read with `errors.As` into `apperrors.ExitCoder`, never from the message. | 05-architecture.md §8.1; PRD §10.5 (00-prd.md:646); S44 D02 and §4.6 errors; S48 §4 errors; internal/apperrors/error_interfaces.go:10; reviewer R8 (CROSS-SPEC) |
| D11 | Verdict exit codes: `fail` → 6, `blocked` → 7, `error` → 9. A failure holds the release, missing evidence pauses it for review, and an infra error is a broken dependency to retry. | 06-contracts.md §1 (verify: 6 fail, 7 blocked) and §3 (9 = a needed tool is broken); .work/S54/research.md #3 (https://arize.com/?p=32137) |
| D12 | L3 always runs the default simulation: window `7d` (`requests.DefaultSimulationWindow`), faults on, seed `services.DefaultSimulationSeed` (1). The run also updates `sim/latest.json` (S44 R28), so `forge simulate`'s acceptance (S49) can reuse it. | S44 §4.4, D04, R28 |
| D13 | L4 order: the holistic judge first (`JudgeSimulation`), then `ScoreMatrix` with the L1, L3 and judge layers as evidence. Missing or skipped evidence is `unknown` inside S47. | S47 §4 `TraceabilityEvidence`; S48 §4.3 (`forge verify` calls `JudgeSimulation`) |
| D14 | The production `AgentTrajectorySource` reads S07 events from `events.jsonl` through the existing `EventRepository`. Runs are found by the id `agent-eval-<12 hex spec hash>-<node>-<case>`, so stale runs of an older spec are never judged. Builder runs never match the prefix, so the judge never sees builder sessions. Outcome checks come from `outcome_check` events, never from the agent's own text. | S41 D01, D02, R04; S07 §4 `EventRepository.ListEvents`; 05-architecture.md §8.5; PRD §10.2 "Outcome" (00-prd.md:624); Q06 |
| D15 | The HTML page is written through a one-method port `VerifyHTMLWriter` that S50's service satisfies. A nil writer skips the page with the L0 note `html report not written: no renderer configured`. | 06-contracts.md §2 (`reports/verify-<…>.html`, S50); S50 §4; Q04 |
| D16 | The phase is moved only after the report is saved, so a blocked or failed phase always points at a report that exists. | 05-architecture.md §9 steps 4–6 |
| D17 | The ladder does not fan out. Every layer, every node eval (S40, S41) and every `PhaseService` call runs one after another on the calling goroutine, and S54 starts no goroutine and never calls `RunBounded`. So S03 D23 holds. A layer service that fans out inside itself (S40 cases, S44) must buffer events per worker under its own spec. A later change that evaluates nodes in parallel must buffer `NodeResult`s and events per worker, then merge and forward them on the calling goroutine after `RunBounded` returns. | S03 D23, Q06 (names "S54 running S40 evals across nodes"); 05-architecture.md §6 (ADR 0005) |
| D18 | The gate note and the outcome use the path `SaveReport` returned. That path is the file this run wrote: S21 R16 adds `-2`…`-99` within one process. Two `forge verify` processes on one project in the same minute can still pick the same name, because S21 checks and then writes. That case is not supported: `state.json` is also single-writer (S03 Q01). The fix loop (S62) runs verify one after another in one process, so it always gets distinct names. | S21 R15, R16, D11; CROSS-SPEC (S21 same-minute race); S03 Q01 |
| D19 | Only node kinds with S39 test files go to `RunNodeTests` (S46 `NodeKindHasL1Tests`); `llm` and `agent` nodes take their L1 status from S40/S41 evals, and `branch` nodes from the S43 edge tests around them. Sending the others to the runner would give `no_result` → `unknown`, and those nodes could never pass L1 or the L4 `L1:<node>` covers. | S46 §4 `NodeKindHasL1Tests`, R07, R18; S39 R02; S21 R06 (`CombineCheckStatuses` ignores `skipped`); reviewer R9 (CROSS-SPEC) |
| D20 | Agent eval runs are produced through a port S54 owns, `AgentEvalRunner`, whose one method takes plain parameters of earlier-wave types only (`*models.WorkflowSpec`, `models.SpecNode`, strings, `json.RawMessage`). S58 is in the same wave and the same `services` package, so its runner satisfies the port by its method set without naming any S54 type, and each spec compiles alone. There is no request struct: one in `services` would make S58's file depend on S54's, and `internal/models` holds data saved to disk. The runner gets the case id and input only, so judges stay isolated. A run is reused while the spec hash is the same (the run id pins it); a runner error is `error_infra`; a nil runner keeps agent nodes `unknown`. S61 (wire-wave-7) wires S58's runner into `VerifyDependencies`. | 03-answers.json Q04/Q05, decisions D25/D26; S40 §4.1 `EvalCase`, §4.2 `FindEvalCases`, D01; S41 R10, D05; 05-architecture.md §8.5 |

## 4. Contracts
### 4.1 Request (`internal/requests/verify_request.go`)
```go
package requests

// MaxVerifySamples is the largest --k (matches S40 MaxEvalSamples).
const MaxVerifySamples = 20

// VerifyRequest is the input of forge verify and of VerifyService.
type VerifyRequest struct {
    TopLayer      string   // --layer: "L0".."L4"; blank = L4 (L1 when NodeID is set)
    NodeID        string   // --node: verify one node (layers L0 and L1 only)
    K             int      // --k: samples per llm eval case; 0 = the node's verify.k or S40's default
    Full          bool     // --full: never take the fast path
    ScopedNodeIDs []string // set by S63 from the S52 re-verify plan; nil = not scoped
}

// Validate checks the shape of the request (R01, R02).
func (request VerifyRequest) Validate() error

// EffectiveTopLayer returns the top layer to run: TopLayer, else L1 with a NodeID, else L4.
func (request VerifyRequest) EffectiveTopLayer() string

// IsFullRun reports whether the run covers L0 to L4 for every node (scoped runs count as full).
func (request VerifyRequest) IsFullRun() bool
```
`Validate` uses `validators.RequireNotBlank` only where a value is required, and a private `isNodeIdentifier(text) bool`
(`^[a-z][a-z0-9_]{0,63}$`, written as a plain loop over bytes) for node ids (06-contracts §8). Messages:
`layer`: `must be one of L0, L1, L2, L3, L4`; `node`: `must be a node id like draft_post`,
`--node runs layers L0 and L1 only`, `cannot be combined with a scoped re-verify`; `k`: `must be between 0 and 20`;
`scoped_node_ids`: `must be node ids like draft_post`.

### 4.2 Service (`internal/services/verify_service.go`)
```go
package services

// VerifyService runs the verification ladder (06-contracts.md §5).
type VerifyService interface {
    Verify(ctx context.Context, request requests.VerifyRequest) (*models.VerifyReport, error)
    RunVerification(ctx context.Context, request requests.VerifyRequest) (VerifyOutcome, error)
}

// VerifyOutcome is one finished verify run.
type VerifyOutcome struct {
    Report         *models.VerifyReport
    ReportPath     string // FORGE_DIR-relative, e.g. reports/verify-2026-11-28T09-00.json
    HTMLReportPath string // "" when no HTML writer is configured
    GateRecorded   bool   // verify_thresholds approved by this run
}

// VerifyHTMLWriter writes the HTML page of a saved report next to it and returns its path (S50).
type VerifyHTMLWriter interface {
    WriteHTMLReport(report *models.VerifyReport) (string, error)
}

// VerifyDependencies are the services the ladder calls. Only HTMLWriter and AgentEvalRunner may be nil.
type VerifyDependencies struct {
    PhaseService          PhaseService                    // S03
    SpecService           SpecService                     // S05
    IntentRepository      repositories.IntentRepository   // S04
    LintService           SpecLintService                 // S12 (with the S22 and S23 rules)
    CostService           CostService                     // S22
    NodeTestService       L1RunnerService                 // S42
    LLMEvalService        LLMEvalService                  // S40
    TrajectoryEvalService TrajectoryEvalService           // S41
    EvalRepository        repositories.EvalRepository     // S40; agent eval cases (R26)
    EventRepository       repositories.EventRepository    // S07; which agent-eval runs exist (R26)
    AgentEvalRunner       AgentEvalRunner                 // S58, wired by S61; nil = score recorded runs only (R28)
    EdgeTestService       EdgeTestService                 // S43
    SimulationService     SimulationService               // S44
    HolisticJudgeService  HolisticJudgeService            // S48
    TraceabilityService   TraceabilityService             // S47
    ReportRepository      repositories.ReportRepository   // S21
    HTMLWriter            VerifyHTMLWriter                // S50; nil = no HTML page
    Clock                 func() time.Time
    Logger                *slog.Logger
}

// NewVerifyService builds the ladder. It returns ErrVerifyMisconfigured naming the first nil dependency.
func NewVerifyService(dependencies VerifyDependencies) (VerifyService, error)
```
Logging (services only): `Info` "verify started" (top layer, scoped count, full), `Info` per layer "verify layer done"
(layer, status), `Warn` for a layer turned into `unknown`/`error_infra` by R16, `Warn` "agent eval run failed" (node, case id;
R27), `Info` "verify finished" (verdict, report path),
`Error` when saving or a phase call fails. No report content, prompt or secret is logged.

### 4.3 Ladder and thresholds (`internal/services/verify_ladder.go`, `internal/services/verify_thresholds.go`)
```go
package services

// Notes S54 writes into layers (exact prefixes, so S50, S56 and S62 can read them).
const (
    VerifyNoteFastPath   = "fast path: "        // + reasons joined with "; " (L1..L4 and L0)
    VerifyNoteNotRun     = "not run: "          // + "<layer> is <status>"
    VerifyNoteNoDataEdge = "no data edges"      // L2 skipped
    VerifyNoteCarried    = "carried: "          // + "<node> from the report of <RFC 3339 time>"
    VerifyNotePartial    = "partial run: "      // + "up to <layer>" or "node <id>"; the gate is not recorded
    VerifyNoteScoped     = "scoped re-verify: " // + "<n> re-run, <m> carried"
)

// Failure assertions S54 adds.
const (
    VerifyAssertionNoResult      = "no_result"
    VerifyAssertionThreshold     = "threshold"
    VerifyAssertionUnmeasured    = "threshold_unmeasured"
    maxVerifyLayerFailures       = 20
    defaultVerifySpecPath        = models.DefaultSpecPath
)

// FastPathDecision says whether the L0-only fast path applies and, when not, why.
type FastPathDecision struct {
    Eligible bool
    Reasons  []string // eligible: the facts that made it eligible; not eligible: one per broken rule F1..F4
}

// DecideFastPath applies rules F1..F4 (R09). Pure.
func DecideFastPath(spec *models.WorkflowSpec, intent *models.IntentContract) FastPathDecision

// HasDataEdges reports whether any node input is bound to another node's output (S43 NodeInputBindings).
func HasDataEdges(spec *models.WorkflowSpec) bool

// MandatoryVerifyLayers returns the mandatory layers for a run, in ladder order.
func MandatoryVerifyLayers(topLayer string, fastPath bool, dataEdges bool) []string

// LadderMayContinue reports whether the ladder may start the next layer after this one.
func LadderMayContinue(layer models.LayerResult) bool // EffectiveLayerStatus is pass or warn

// ParseVerifyMetricValue reads "0.92", "1", "9/9" (as 1.0), "true" (1.0) and "false" (0.0). ok is false for anything else, "n/a",
// a fraction with a zero or negative denominator, or a value that is not finite.
func ParseVerifyMetricValue(text string) (value float64, ok bool)

// CheckNodeThresholds applies the cross-check of R12 and returns the updated result. Pure.
func CheckNodeThresholds(node models.SpecNode, result models.NodeResult) models.NodeResult

// MergeNodeResults joins the runner's and the eval's result for one node (R11). Pure.
func MergeNodeResults(node models.SpecNode, runnerResult *models.NodeResult, evalResult *models.NodeResult) models.NodeResult

// LayerResultFromError turns a layer service error into a layer result (R16). ok is false for cancellation.
func LayerResultFromError(layer string, err error) (result models.LayerResult, ok bool)

// VerdictError returns the typed error for a verdict (nil for pass and pass_with_warnings).
func VerdictError(report *models.VerifyReport, reportPath string) error
```
Threshold comparison is `value >= threshold` (so `0.90` meets `0.9`). The fast-path reasons are fixed texts:
F1 `node <id> has effects <effects>`, F2 `node <id> is an <kind> node`, F3 `the intent lists irreversible actions`,
F4 `the intent is in the regulated domain <domain>`; when eligible: `read-only, no llm or agent node, no irreversible action`.

Ladder order inside `RunVerification` (one private function per step, each ≤ 40 lines): validate the request against the spec
(R04) → `StartPhase` on a full run → `runLintLayer` → fast-path decision → `runNodeLayer` → `runEdgeLayer` → `fillBranchNodesFromEdges` (R25) → `runSimulationLayer`
→ `runIntentLayer` → `buildVerifyReport` → `saveVerifyReport` → `recordVerifyGate` → `VerdictError`. The run notes
(`VerifyNotePartial`, `VerifyNoteScoped`, fast path, cost and HTML notes) are added to L0's `Notes`.

### 4.4 Trajectory source (`internal/services/verify_ladder_trajectory_source.go`)
```go
package services

const (
    AgentEvalRunIDPrefix     = "agent-eval-"
    OutcomeCheckEventType    = adapters.EventTypeOutcomeCheck // "outcome_check"; added to S07's closed list (cross-spec S07)
    agentEvalSpecHashLength  = 12
    maxAgentEvalRunsPerNode  = 50
)

// OutcomeCheckEventData is the data of one outcome_check event: a state check on the final state of one agent eval run.
// It is S07's payload struct for that type (cross-spec S07 adds adapters.OutcomeCheckPayload with these json fields).
type OutcomeCheckEventData = adapters.OutcomeCheckPayload // {Assertion string `json:"assertion"`; Passed bool `json:"passed"`; Message string `json:"message"`}

// AgentEvalRunID returns the run id an agent eval run must use: agent-eval-<12 hex>-<node id>-<case id>.
func AgentEvalRunID(specHash string, nodeID string, caseID string) string

// NewEventLogTrajectorySource returns the production AgentTrajectorySource over events.jsonl (replaces NewNoTrajectorySource in wiring).
func NewEventLogTrajectorySource(eventRepository repositories.EventRepository, specService SpecService) AgentTrajectorySource

// AgentEvalRunner runs one agent node on one eval case in a sandbox with no live writes and appends the run's events
// through S07's EventRepository under runID, in the producer-contract order below (D20). S58's NewAgentSDKEvalRunner
// satisfies it by its method set; S54 never names S58's type, and S58 never names this one.
type AgentEvalRunner interface {
    RunAgentEval(ctx context.Context, spec *models.WorkflowSpec, node models.SpecNode, runID string, caseID string, caseInput json.RawMessage) error
}
```
Example `events.jsonl` lines for one run of agent node `triage`, case `c1`, spec hash `9f2c41aa07be…`:
```json
{"at":"2026-11-28T09:00:00Z","run_id":"agent-eval-9f2c41aa07be-triage-c1","type":"tool_call","data":{"tool_use_id":"t1","name":"Read","input":{"path":"inbox.json"}},"schema_version":1}
{"at":"2026-11-28T09:00:01Z","run_id":"agent-eval-9f2c41aa07be-triage-c1","type":"tool_result","data":{"tool_use_id":"t1","is_error":false,"text":"[3 items]"},"schema_version":1}
{"at":"2026-11-28T09:00:02Z","run_id":"agent-eval-9f2c41aa07be-triage-c1","type":"run_finished","data":{"stop_reason":"completed"},"schema_version":1}
{"at":"2026-11-28T09:00:02Z","run_id":"agent-eval-9f2c41aa07be-triage-c1","type":"outcome_check","data":{"assertion":"tracker has 3 rows","passed":true,"message":""},"schema_version":1}
```
The `data` shapes are S07's payload structs. S07 §4 says its event list is closed ("No other value is valid", and
`EventSink.Emit` rejects other types, S07 R16), so `outcome_check` must be in that list. It becomes S07's twelfth type
(`EventTypeOutcomeCheck`, payload `OutcomeCheckPayload{Assertion, Passed, Message}`), and S07 now lists it. S54 uses only
S07's names. The producer is S58's eval runner, called through `AgentEvalRunner` (R26–R28, D20).

**Producer contract** (what the `AgentEvalRunner` must write so that this source and S41 can score them). For each
eval case of an agent node, append through S07 `EventRepository.AppendEvent`, every event with
`run_id = AgentEvalRunID(SpecService.SpecHash(spec), node.ID, caseID)` and a non-blank case id (R22), in this order:
1. the agent's `tool_call`, `tool_result` and `assistant_text` events, in the order they happened. These become S41 steps
   numbered from 1, and the last `assistant_text` becomes `FinalText` (S41 R05);
2. exactly one `run_finished` with `stop_reason` (S41 `StopReason`);
3. an `error` event only for an infrastructure failure (sandbox or tool broken). Its `message` becomes `InfraReason`
   (S41 R05), and S41 counts the run as infra, not as an agent failure;
4. then one `outcome_check` event per state check on the final sandbox state. The producer computes them and never takes them
   from the agent's text (05-architecture.md §8.5). They fill `Outcome{Checked: true, Checks}` in order (R23).

The agent runs isolated with no live writes (05 §8). A run with no `outcome_check` keeps `Outcome.Checked` false. S41 then
scores the trajectory without an outcome, by its own rules. The port matches S41 §4 exactly:
`CollectTrajectories(ctx context.Context, spec *models.WorkflowSpec, node models.SpecNode) ([]AgentTrajectory, error)`.

S54 reads no simulation file itself. L3 uses the run id `Simulate` returns, and L4 passes it to `JudgeSimulation`. So S44's
`repositories.SimulationOutputReader` and `requests.ValidateSimulationRunID` are not needed here.

### 4.5 Errors (`internal/apperrors/verify_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrVerificationFailed` | `ReportPath string; Layers []string` | 6 | `verification_failed` | `verification failed in L1, L3 (report: reports/verify-2026-11-28T09-00.json)` |
| `ErrVerificationBlocked` | `ReportPath string; Layers []string` | 7 | `verification_blocked` | `verification is blocked: L2 has no passing evidence (report: …)` |
| `ErrVerificationInfrastructure` | `ReportPath string; Layers []string` | 9 | `verification_infra_error` | `verification could not finish: infrastructure error in L3 (report: …); retry` |
| `ErrVerificationCancelled` | `Err error` (Unwrap) | 10 | `verification_cancelled` | `verification cancelled: <err>` |
| `ErrVerifyInputMissing` | `Artifact string` | 3 | `verify_input_missing` | `no intent.yaml found (run forge intake first)` |
| `ErrVerifyMisconfigured` | `Dependency string` | 1 | `verify_misconfigured` | `verify is not wired: <dependency> is missing` |
| `ErrWritingVerifyHTML` | `ReportPath string; Err error` (Unwrap) | 1 | `verify_html_write_failed` | `could not write the HTML page for <path>: <err>` |
Each has `NewErrXxx(…) error` with the fields in table order and copies `internal/apperrors/project_errors.go:5-20`.
`Layers` lists the layers in ladder order whose effective status caused the verdict (fail / unknown, skipped or missing /
error_infra, mandatory layers only for the last two).

### 4.6 DTO and mapper (`internal/dtos/verify_dto.go`, `internal/mappers/verify_mapper.go`)
```go
package dtos
// VerifyReportDTO is what forge verify prints.
type VerifyReportDTO struct {
    Workflow             string             `json:"workflow"`
    SpecHash             string             `json:"spec_hash"`
    Verdict              string             `json:"verdict"`
    Layers               []VerifyLayerDTO   `json:"layers"`
    Problems             []VerifyProblemDTO `json:"problems"`
    Notes                []string           `json:"notes"`
    JudgeFellBack        bool               `json:"judge_fell_back"`
    BuildUSD             float64            `json:"build_usd"`
    ProjectedRunUSDMonth float64            `json:"projected_run_usd_month"`
    ReportPath           string             `json:"report_path"`
    HTMLReportPath       string             `json:"html_report_path,omitempty"`
    GateRecorded         bool               `json:"gate_recorded"`
}
type VerifyLayerDTO struct { Layer, Status string; Mandatory bool; Summary string } // json: layer, status, mandatory, summary
type VerifyProblemDTO struct { Layer, Subject, Assertion, Message string }         // json: layer, subject, assertion, message
```
```go
package mappers
// ToVerifyReportDTO maps a saved report and its paths to the printed DTO.
func ToVerifyReportDTO(report *models.VerifyReport, reportPath string, htmlReportPath string, gateRecorded bool) dtos.VerifyReportDTO
```
Layers appear in order L0..L4 (only those in the report). `Summary`: L0 `14 rules`; L1 `5/6 nodes pass`; L2 `5/5 edges pass` or
`skipped`; L3 `7d simulation run-20261128T090000-a1b2c3`; L4 `2/3 criteria pass`. `Problems` lists every failure in layer order
(subject = node id, `<from>-><to>`, or criterion id) and every node, edge or criterion whose status is not `pass`/`skipped`,
at most 50. `Notes` joins every layer's notes in layer order. Nil slices become `[]`.

### 4.7 Command (`internal/cli/verify_command.go`)
```go
// newVerifyCommand builds `forge verify`.
func newVerifyCommand(verifyService services.VerifyService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge verify` | none | `--layer L0..L4`, `--node <id>`, `--k <n>` (default 0), `--full`, `--json` | text below or the DTO as indented JSON | 0 pass / pass_with_warnings; 1 internal, save or HTML failure; 2 bad flag value; 3 no spec or intent; 5 build phase not passed; 6 fail; 7 blocked; 9 infra error; 10 cancelled |

Text output (the verdict line first, then one line per layer, problems, notes, paths):
```
verdict: pass_with_warnings (x-scheduled-posts, spec 9f2c41aa07be)
  L0  pass  mandatory  14 rules
  L1  pass  mandatory  6/6 nodes pass
  L2  pass  mandatory  5/5 edges pass
  L3  pass  mandatory  7d simulation run-20261128T090000-a1b2c3
  L4  warn  mandatory  2/3 criteria pass
problems:
  L4 SC3 judge: 2 of 12 drafts use slang
report: reports/verify-2026-11-28T09-00.json
html:   reports/verify-2026-11-28T09-00.html
gate verify_thresholds: approved
```
On a fail, blocked or error verdict the same text is printed and the command returns the typed error, which `cli.Execute`
prints once (`internal/cli/execute.go:48`). The gate line reads `not recorded` when `GateRecorded` is false; the notes above it say why (partial run or verdict).
The command passes `command.Context()` to the service. S62 (wave 8) later adds `--fix-budget` to this file.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/apperrors/verify_errors.go | new | errors | seven errors of §4.5 | internal/apperrors/project_errors.go |
| 2 | internal/requests/verify_request.go | new | request | `VerifyRequest`, `Validate`, `EffectiveTopLayer`, `IsFullRun` | internal/requests/init_project_request.go |
| 3 | internal/services/verify_thresholds.go | new | service (pure) | `DecideFastPath`, `HasDataEdges`, `MandatoryVerifyLayers`, `LadderMayContinue`, `ParseVerifyMetricValue`, `CheckNodeThresholds`, `MergeNodeResults`, `LayerResultFromError`, `VerdictError`, note and assertion consts | internal/services/project_service_guards.go (small private helpers) |
| 4 | internal/services/verify_ladder_trajectory_source.go | new | service | event-log `AgentTrajectorySource` and the `AgentEvalRunner` port (§4.4) | internal/services/project_service.go |
| 5 | internal/services/verify_ladder.go | new | service | one private method per layer (`runLintLayer` … `runIntentLayer`), scoped carry-over, agent eval runs before `EvaluateAgentNode` (R26–R28) | internal/services/project_service.go |
| 6 | internal/services/verify_service.go | new | service | interface, `VerifyOutcome`, `VerifyHTMLWriter`, `VerifyDependencies`, `NewVerifyService`, `RunVerification`, `Verify`, report build/save, gate | internal/services/project_service.go |
| 7 | internal/dtos/verify_dto.go | new | dto | §4.6 structs | internal/dtos/project_status_dto.go |
| 8 | internal/mappers/verify_mapper.go | new | mapper | `ToVerifyReportDTO` | internal/mappers/project_mapper.go:31 |
| 9 | internal/cli/verify_command.go | new | command | flags, request, one service call, text/JSON output | internal/cli/init_command.go (S02 constructor shape) |
| 10 | tests (§7) | new | tests | unit and command tests | internal/services/project_service_test.go, internal/cli/cli_test.go |
| 11 | docs/features/002-forge-v1/built/S54-verify-ladder.md | new | docs | what was built, checks run | docs/features/001-project-init/ |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--layer l1` (lower case) or `--layer L5` | exit 2, field `layer`; nothing printed, nothing saved |
| E02 | `--k 21` or `--k -1` | exit 2, field `k` |
| E03 | `--node draft --layer L3` | exit 2, field `node`, `--node runs layers L0 and L1 only` |
| E04 | `--node ghost` (valid shape, not in spec) | exit 2, field `node`; no layer runs; phase untouched |
| E05 | no `spec.yaml` | S05 `ErrSpecNotFound` (exit 3) unchanged; no report |
| E06 | no `intent.yaml` | `ErrVerifyInputMissing` (exit 3); no report |
| E07 | build phase not passed, full run | `StartPhase` error unchanged (exit 5); no layer runs; no report |
| E08 | lint has 3 error findings | L0 `fail`, 3 failures; L1..L4 absent; note `not run: L0 is fail`; verdict `fail`; exit 6; phase blocked |
| E09 | lint has warnings only | L0 `warn`; ladder continues |
| E10 | read-only spec with transform nodes only, intent without irreversible actions | fast path: L1..L4 `skipped` with the fast-path note; mandatory `[L0]`; verdict `pass`; gate approved on a full run |
| E11 | same spec with `--full` | whole ladder runs; mandatory L0, L1, L3, L4 (+L2 when data edges) |
| E12 | spec with one `llm` node and no writes | not eligible: reason `node draft is an llm node`; whole ladder |
| E13 | agent node with no recorded eval runs and a nil runner (or a runner and no eval case file) | S41 gives `unknown`; L1 `unknown`; L2..L4 absent; verdict `blocked`; exit 7 |
| E14 | node declares `thresholds: {error_paths: 1.0}` and the runner gives no metric | node `unknown`, assertion `threshold_unmeasured`; verdict `blocked` |
| E15 | metric `rubric_pass: "0.85"`, threshold 0.9, evaluator status `pass` | node `fail`, assertion `threshold`, message `rubric_pass 0.85 is below 0.9`; exit 6 |
| E16 | metric `mutants_killed: "9/9"`, threshold 1.0 | 1.0 ≥ 1.0 → unchanged |
| E17 | metric `"n/a"`, `"0/0"`, `"NaN"`, `"abc"` | not measured → `unknown` |
| E18 | spec without data edges | L2 `skipped`, note `no data edges`, optional; S43 not called |
| E19 | `Simulate` returns `ErrSimulationNotBuilt` (5) | L3 `error_infra`, failure `L3_not_run`; L4 absent; verdict `error`; exit 9; phase blocked |
| E20 | `Simulate` returns an exit-9 error (node missing) | L3 `error_infra`; verdict `error`; exit 9; phase blocked |
| E21 | context cancelled during L1 | `ErrVerificationCancelled` (exit 10); no report saved; `BlockPhase` not called |
| E22 | `JudgeSimulation` returns an error with exit 5 | judge layer `unknown`; `ScoreMatrix` still called with it; L4 is what S47 returns (unknown judge cover) |
| E23 | `ScoreMatrix` returns an error | L4 from `LayerResultFromError`; verdict `blocked` (or `error` for exit 9) |
| E24 | `SaveReport` fails (disk full) | `ErrSavingReport` (exit 1); no HTML; gate not recorded; phase not moved |
| E25 | HTML writer fails | `ErrWritingVerifyHTML` (exit 1); JSON kept; gate not recorded; phase not moved |
| E26 | `RecordGate` fails after a pass | its error unchanged; the report stays saved; `CompletePhase` not called |
| E27 | scoped `[draft]`, latest report has `publish` pass and `guard` fail | `draft` and `guard` re-run, `publish` carried with the `carried:` note; L0, L2, L3, L4 full |
| E28 | scoped run and no earlier report (`ErrReportNotFound`) | every node re-runs; note `scoped re-verify: 6 re-run, 0 carried` |
| E29 | scoped entry `draft` twice | runs once |
| E30 | earlier report has `draft` as kind `transform`, spec now `llm` | not carried; re-run |
| E31 | `ProjectMonthlyCost` fails | cost 0; L0 note `cost projection unavailable: …`; verdict unchanged |
| E32 | `--layer L1`, all pass | verdict over L0 and L1 → `pass`; note `partial run: up to L1`; phase untouched; gate line `not recorded`; exit 0 |
| E33 | events of a builder run and of an older spec hash in `events.jsonl` | ignored by the trajectory source |
| E34 | eval run with a malformed `outcome_check` event | that trajectory has only `InfraReason`; S41 counts it as infra |
| E35 | 60 eval runs for one node | the last 50 (by first event position) are returned |
| E36 | run id `agent-eval-9f2c41aa07be-triage-` (blank case id) | ignored |
| E37 | more than 20 lint errors | 20 failures kept; note `20 of 27 lint errors shown` |
| E38 | `NewVerifyService` with nil `SimulationService` | `ErrVerifyMisconfigured{Dependency: "SimulationService"}` (exit 1) |
| E39 | spec with `llm`, `agent`, `branch` and `transform` nodes | `RunNodeTests` gets only the transform id; llm/agent from evals; branch provisional `skipped`, then after L2 the combined status of its edges |
| E40 | `branch` node with no data edge (L2 skipped) | branch `unknown` `no_result` after L2; L1 re-checked → ladder stops before L3; verdict `blocked` |
| E41 | `--node route` where `route` is a branch node | runner not called; node `unknown` with the note; verdict `blocked`; gate not recorded (partial) |
| E42 | runner set, agent node `triage` with cases `c1`, `c2`, `c3`, none recorded | `RunAgentEval` called 3 times in file order with `agent-eval-<12 hex>-triage-<case>`, the case id and its input; no `Expectation` passed; then `EvaluateAgentNode` |
| E43 | runner set, `c1` already has events under its run id | `c1` not run again; `c2`, `c3` run |
| E44 | runner returns an error on `c2` | `c3` not run; `EvaluateAgentNode` not called for `triage`; node `error_infra`, assertion `agent_eval_infra`; L1 `error_infra`; verdict `error`; exit 9 |
| E45 | runner returns `context.Canceled` | exit 10, no report, phase not blocked (R16) |
| E46 | case file has a bad line (`EvalDecodeError`) | runner not called; node `unknown`, assertion `agent_eval_cases`; verdict `blocked`; exit 7 |
| E47 | 60 cases in the file | only the first 50 are run |
| E48 | `ListEvents` fails | runner not called; node `error_infra`, assertion `agent_eval_infra` |

## 7. Test plan (TDD order)
Fakes live in the test files: `fakeVerifyPhaseService` (records calls, optional errors), one fake per layer service returning
a fixed result or error, `fakeHTMLWriter`. Specs and intents come from S05 `testutil.SpecTestdata` and S04
`testutil.NewJobSearchIntent()`; reports from S21 `testutil.NewTestVerifyReport()`; clock `testutil.FixedClock()`; events and
reports through `storage.NewMemoryFileStore()` with the real S07 `EventRepository` and S21 `ReportRepository`. No mocking libraries.

| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | unit | TestVerifyRequestValidateRejectsBadShapes | internal/requests/verify_request_test.go | table: E01, E02, E03, bad node shape, node + scoped, bad scoped id; good requests pass; `EffectiveTopLayer` and `IsFullRun` table |
| T02 | R09 | unit | TestDecideFastPathAppliesEveryRule | internal/services/verify_thresholds_test.go | table: eligible spec; F1 write, F1 external_write, F2 llm, F2 agent, F3, F4; several broken rules give reasons in order |
| T03 | R13, R17 | unit | TestMandatoryVerifyLayersFollowsTopLayerFastPathAndDataEdges | internal/services/verify_thresholds_test.go | table: full with/without data edges, fast path, top L1, top L0; `HasDataEdges` true/false |
| T04 | R12 | unit | TestParseVerifyMetricValueReadsDecimalsFractionsAndBooleans | internal/services/verify_thresholds_test.go | table: "0.92", "1", "9/9", "3/4", "true", "false", "n/a", "0/0", "-1/2", "NaN", "abc" |
| T05 | R12 | unit | TestCheckNodeThresholdsFailsClosed | internal/services/verify_thresholds_test.go | E14, E15, E16, E17; `0.90` meets 0.9; no thresholds → unchanged; failures capped at 20 |
| T06 | R11 | unit | TestMergeNodeResultsCombinesStatusesMetricsAndFailures | internal/services/verify_thresholds_test.go | runner pass + eval fail → fail; eval metric wins; runner failures first; both nil → `unknown` + `no_result` |
| T07 | R16 | unit | TestLayerResultFromErrorMapsExitCodes | internal/services/verify_thresholds_test.go | exit 9 → error_infra; L3 + exit 5 (`ErrSimulationNotBuilt`, also wrapped with `%w`) → error_infra; L1/L4 + exit 5, exit 3, 1, plain error → unknown; `context.Canceled`, `DeadlineExceeded`, exit-10 error → ok false; assertion `L3_not_run` |
| T08 | R21 | unit | TestVerdictErrorReturnsTypedErrorPerVerdict | internal/services/verify_thresholds_test.go | pass and pass_with_warnings → nil; fail → exit 6 naming failed layers; blocked → 7; error → 9; report path in message |
| T09 | R22 | unit | TestEventLogTrajectorySourceGroupsOnlyThisNodesRunsForThisSpec | internal/services/verify_ladder_trajectory_source_test.go | §4.4 lines plus builder events, another node, an older hash, blank case id (E33, E36); order kept; `AgentEvalRunID` format |
| T10 | R23 | unit | TestEventLogTrajectorySourceReadsOutcomeChecksAndFailsClosed | internal/services/verify_ladder_trajectory_source_test.go | outcome checks in order; E34 → InfraReason; no outcome events → Checked false; corrupt events.jsonl → error returned; E35 cap 50 |
| T11 | R03, R04 | unit | TestRunVerificationReturnsInputErrorsBeforeAnyLayer | internal/services/verify_service_test.go | E04, E05, E06; no layer fake called; no file in reports/; phase fake untouched |
| T12 | R05 | unit | TestRunVerificationStartsThePhaseOnlyOnFullRuns | internal/services/verify_service_test.go | full → StartPhase(verify) first; E07 → error unchanged, no layer called; `--layer L1` and `--node` → no phase calls (E32) |
| T13 | R06, R07 | unit | TestRunVerificationStopsTheLadderAtTheFirstLayerThatDoesNotPass | internal/services/verify_service_test.go | table: L0 fail (E08, E37), L1 unknown (E13), L2 fail, L3 error_infra (E20); higher fakes never called; note `not run: …`; E09 continues |
| T14 | R08 | unit | TestRunVerificationTakesTheFastPathForReadOnlyLowBlastSpecs | internal/services/verify_service_test.go | E10: only lint called, L1..L4 skipped with note, mandatory [L0], verdict pass, gate approved; E11 `Full` runs all; E12 not eligible |
| T15 | R10, R11, R12 | unit | TestRunVerificationBuildsL1FromRunnerAndEvalsInSpecOrder | internal/services/verify_service_test.go | llm → EvaluateNode with request K; agent → EvaluateAgentNode; others runner only; `--node draft` → runner gets [draft] only; missing node → no_result; thresholds applied |
| T16 | R13 | unit | TestRunVerificationSkipsL2WithoutDataEdges | internal/services/verify_service_test.go | E18: edge fake not called, L2 skipped, optional; with data edges L2 runs and is mandatory |
| T17 | R14 | unit | TestRunVerificationRunsSimulationThenJudgeThenTraceability | internal/services/verify_service_test.go | Simulate gets 7d, faults, seed 1; JudgeSimulation gets the run id; ScoreMatrix evidence holds L1, L3 and judge layers; L4 = outcome Layer; agreement copied; FellBack → JudgeFellBack; node metric `judge_fell_back: "true"` → JudgeFellBack |
| T18 | R16 | unit | TestRunVerificationTurnsLayerErrorsIntoLayerStatuses | internal/services/verify_service_test.go | E19, E20, E22, E23; E21 cancel → exit 10, no report, BlockPhase not called |
| T19 | R15 | unit | TestRunVerificationScopedReVerifyCarriesOnlyReusableResults | internal/services/verify_service_test.go | E27, E28, E29, E30; runner gets only re-run ids; carried note; L2/L3/L4 called |
| T20 | R17, R18 | unit | TestRunVerificationBuildsTheReportWithVerdictAndCost | internal/services/verify_service_test.go | schema 1, workflow, spec hash, CreatedAt FixedTime UTC, MandatoryLayers, verdict from AggregateVerdict; BuildUSD from state; partial → 0; E31 note |
| T21 | R19 | unit | TestRunVerificationSavesReportThenHTML | internal/services/verify_service_test.go | report at `reports/verify-2026-11-28T09-00.json` decodes equal; HTML writer gets the saved report; nil writer → note; E24 with `testutil.FailingFileStore`; E25 |
| T22 | R20 | unit | TestRunVerificationRecordsTheGateOnlyForPassingFullRuns | internal/services/verify_service_test.go | pass → RecordGate(verify_thresholds, approved, verifier, FixedTime, report path) then CompletePhase; fail/blocked/error → BlockPhase with reason; partial → none; E26 |
| T23 | R21 | unit | TestVerifyReturnsTheReportAndTheVerdictError | internal/services/verify_service_test.go | `Verify` returns the same report and typed error as `RunVerification`; E38 `NewVerifyService` nil dependency |
| T23b | R10, R11, R25 | unit | TestRunVerificationSendsOnlyTestedKindsToTheRunnerAndFillsBranchesFromL2 | internal/services/verify_service_test.go | E39 runner ids; llm/agent judged on eval alone (no `no_result`); branch from edge results (pass, fail, none → unknown); E40 stops before L3; E41 |
| T24 | R24 | unit | TestToVerifyReportDTOSummarisesLayersProblemsAndNotes | internal/mappers/verify_mapper_test.go | canonical S21 report: layer order, summaries, problems (SC3), notes, nil → `[]`, problems capped at 50 |
| T25 | R24 | command | TestVerifyCommandPassesFlagsAndPrintsTheReport | internal/cli/verify_command_test.go | `runCommandForTest` with a fake VerifyService: flags → request fields; text output of §4.7; `--json` decodes to the DTO; context passed |
| T26 | R24, R21 | command | TestVerifyCommandPrintsTheReportAndReturnsTheVerdictError | internal/cli/verify_command_test.go | fake returns outcome + `ErrVerificationBlocked` → text printed, exit 7; `--layer L9` → exit 2, nothing printed |
| T27 | R05, R20, R24 | e2e (handed to wire-wave-7) | TestVerifyFastPathApprovesTheGateForAReadOnlyWorkflow | tests/e2e/wave_07_e2e_test.go | real binary on a built read-only spec with transform nodes: exit 0, report file exists, `forge status` shows verify passed |
| T28 | R06, R21 | e2e (handed to wire-wave-7) | TestVerifyBlocksWhenAnAgentNodeHasNoRecordedRuns | tests/e2e/wave_07_e2e_test.go | real binary, spec with an agent node, no eval case file and no `agent-eval-` events (the wired runner has nothing to run): exit 7, L1 unknown, no L2..L4 in the report |
| T29 | R26, R28 | unit | TestRunVerificationRecordsMissingAgentEvalRunsBeforeScoring | internal/services/verify_service_test.go | `fakeAgentEvalRunner` records calls: E42 (ids, order, no judge text, `EvaluateAgentNode` after the runs), E43, E47, missing case file → no call; nil runner → no case loaded, node scored from recorded runs, E13; `NewVerifyService` accepts a nil runner |
| T30 | R27 | unit | TestRunVerificationTurnsAgentEvalRunnerErrorsIntoErrorInfra | internal/services/verify_service_test.go | E44 (never `pass`), E45 → exit 10, E46, E48; failure assertion and message |

## 8. Out of scope
- The fix loop and `--fix-budget` (S62, wave 8, adds the flag to `verify_command.go`); the blocked report (S62).
- Running an agent eval case: S58 owns `NewAgentSDKEvalRunner` (sandbox, fixture connectors, the §4.4 event order).
  S54 owns only the `AgentEvalRunner` port and when it is called (R26–R28, D20).
- Turning an S52 `ReverifyPlan` into `ScopedNodeIDs` (S63). The acceptance sample (S49, simulate phase). L5 canary and monitors (S51, S55).
- HTML rendering (S50). Report storage and verdict table (S21).
- Wiring (wire-wave-7, S61): build `NewVerifyService(VerifyDependencies{…})` with every service above and the S50 render
  service as `HTMLWriter`; replace `NewNoTrajectorySource()` with `NewEventLogTrajectorySource(eventRepository, specService)` in
  `NewTrajectoryEvalService`; set `AgentEvalRunner` to S58's `NewAgentSDKEvalRunner(…)` and `EvalRepository` and
  `EventRepository` to the S40 and S07 repositories; register `newVerifyCommand(verifyService)` in `root_command.go`; add the e2e rows T27 and T28.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | 06-contracts §5 says `models.VerifyRequest`; S54 owns no model file. | `requests.VerifyRequest` (D01); the orchestrator updates the contracts row. |
| Q02 | S52's `ReverifyPlan` fields were not written when this spec was. | `ScopedNodeIDs []string`; S63 maps the plan; L0, L2, L3, L4 always full. |
| Q03 | May a read-only workflow with llm nodes take the fast path? | No (F2). It is easy to relax later; a false pass is worse than a slow verify. |
| Q04 | S50's exact method for writing the HTML page next to a report. | Port `VerifyHTMLWriter.WriteHTMLReport(report) (path, error)`; if S50's method differs, the wiring spec adds a one-method adapter; nil writer → note, no page. |
| Q05 | Should judge–human agreement below some value block the gate? | No threshold in v1 (PRD §10.5 asks only to report it); the value is copied into L4. |
| Q06 | Who records agent eval runs? | Answered (03-answers.json Q04/Q05, decisions D25/D26): S58's eval runner, through the `AgentEvalRunner` port (§4.4, D20); S61 wires it. With a nil runner agent nodes stay `unknown` (fail closed, R28). |
| Q09 | Two `forge verify` processes in the same minute can overwrite one report (S21 checks, then writes). | Not supported, like any concurrent write to `state.json` (D18). One process always gets distinct names (S21 R16). |
| Q07 | Exit code for verdict `error`. | 9 (D11). |
| Q08 | Should a partial run move the phase? | No (D04); partial runs save a report but never approve the gate. |

## 10. Verification
```bash
gofmt -l internal/ && go vet ./...
go build ./...
go test ./internal/requests/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -run 'Verify|FastPath|Threshold|Trajectory|LayerResult|VerifyMetricValue|MergeNode|AgentEval' ./internal/...
.claude/scripts/check_spec.sh docs/features/002-forge-v1/specs/S54-verify-ladder.md
make verify
```

## 11. Research notes
- Carry over a node result only when it is provably reusable; otherwise re-run (.work/S54/research.md #1).
- Missing or unparsable scores are `unknown`, never pass; a value below its threshold fails even when the evaluator said pass (#2).
- Three outcomes with three exit codes: fail (hold), blocked (missing evidence), error (retry) (#3).
