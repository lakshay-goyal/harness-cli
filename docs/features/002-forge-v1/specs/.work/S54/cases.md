# S54 cases (the spec §2/§6/§7/§9 are written from this list)

## Requirement sketch
- request shape: layer ∈ L0..L4 (blank = L4), node id pattern, k 0 or 1..20, full flag, scoped ids pattern; --node with --layer L0 invalid.
- preconditions: spec + intent load errors returned unchanged, nothing saved; full run → StartPhase(verify) (exit 5 passes through).
- ladder order L0 → L4, stop at first mandatory layer not pass|warn; later layers absent + note.
- L0 = LintSpec; ErrLintFailed → fail with report findings count; other lint error → layer error mapping.
- fast path: decision after L0 passes; rules F1–F4; --full disables; skipped layers L1–L4 with note.
- L1 = RunNodeTests + EvaluateNode (llm) + EvaluateAgentNode (agent), merged per node; missing node → unknown; thresholds cross-check.
- L2: data edges exist → RunEdgeTests, mandatory; none → skipped, optional.
- L3: Simulate(DefaultSimulationWindow, faults true, seed 1); error mapping; run id kept for L4.
- L4: JudgeWorkflow(runID) then ScoreMatrix(evidence) → layer + JudgeHumanAgreement.
- layer-error mapping: ctx cancelled → return (exit 10, no report); exit 9 → error_infra; others → unknown, failure assertion `<layer>_not_run`, message = error text.
- scoped: ScopedNodeIDs → L1 for those + carry-over from latest report (pass/warn, same kind, same id) else re-run; L0/L2/L3/L4 full.
- verdict: AggregateVerdict(layers, mandatory ≤ top layer); report saved (SaveReport) then HTML written; JudgeFellBack; cost.
- gate: full + unfiltered + verdict pass|pass_with_warnings → RecordGate(approved, verifier) + CompletePhase; else full run → BlockPhase(reason).
- errors: fail → ErrVerificationFailed(6); blocked → ErrVerificationBlocked(7); error → ErrVerificationInfrastructure(9); report returned too.
- trajectory source: event log, run id pattern, spec hash prefix, outcome_check events, other runs ignored, malformed run → InfraReason.
- command: flags, DTO text + --json, prints report before returning the error.

## Edge cases (edge-case-finder checklist)
empty spec nodes (S05 refuses); spec with only trigger (no llm/agent; fast path eligible); --node unknown id → exit 2 from S42
(ErrInvalidInput field node) — S54 checks against spec first → exit 2; --k 0 = default; --k 21 → exit 2; --layer l1 lowercase → exit 2;
duplicate scoped ids → once; scoped id not in spec → exit 2; ctx cancel mid-L1 → exit 10, nothing saved, phase untouched by
BlockPhase; disk full on SaveReport → ErrSavingReport exit 1, gate not recorded; HTML writer error → exit 1, JSON kept, gate not
recorded; second run same minute → -2 suffix (S21); lint warnings only → L0 warn → continues; agent node with no recorded runs → unknown
→ blocked; metric "9/9" parse; "n/a" → unknown; threshold 0.9 vs metric "0.90" → pass (≥); NaN thresholds refused by S05.

## Open questions → safe defaults
Q01 VerifyRequest lives in requests (S54 owns no models) → requests.VerifyRequest; 06-contracts §5 row to be updated by orchestrator.
Q02 ReverifyPlan fields unknown → ScopedNodeIDs []string; S63 maps the plan.
Q03 llm nodes in fast path? → not eligible.
Q04 HTML writer method on S50 unknown → port VerifyHTMLWriter; nil → skipped with note.
Q05 judge fallback from S48 → L4 note `judge_fell_back=true` convention + node metrics.
Q06 who records agent eval runs → event-log source with run-id convention; until a producer exists agent nodes stay unknown.
Q07 exit code for verdict error → 9.
Q08 partial runs and the phase → untouched.
