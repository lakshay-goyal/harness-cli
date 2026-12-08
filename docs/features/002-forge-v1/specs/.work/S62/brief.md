# S62 brief · fix-loop
Row (08-workflow.md:87): S62 | fix-loop | REQ-F09 | S07, S08, S46, S54 | wave 8 | deep | Owns int/services/{fix_loop_service,fix_budget,blocked_report}*,
int/models/blocked_report.go, int/config/fix_config*, int/apperrors/fix_errors.go, int/cli/verify_command.go (adds --fix-budget; only W8 spec to touch it).
REQ-F09 (02-requirements.md:23, PRD §8 phase 4 lines 403-404, §15 F9 Must): budgeted fix loop over the ladder, tries + token cap, blocked report naming
node/assertion/attempts. PRD 00-prd.md:244-246 "fix loop (budgeted)… ends in an explicit blocked handoff"; :781 example "L4 … warn → fix loop (1/3) … pass".
SPEC-NOTES S62: builder fixes failing node from assertion + evidence (allowlist); re-run failed layer + all below; tries + token budget (FORGE_FIX_*);
infra errors don't consume tries; repeated identical fix detection; on exhaustion reports/blocked-<ts>.json (node, assertion, attempts, diff summaries),
block verify, exit 7; --fix-budget in verify_command.go.
Coordinator (2026-11-28): "re-run failed layer and all below" = VerifyRequest.TopLayer = Lx (L0..Lx).
Contracts: §1 forge verify (S54); §2 reports/blocked-<…>.json BlockedReport S62; §3 exit 7 ErrFixBudgetExhausted; §4 FORGE_FIX_MAX_TRIES 3,
FORGE_FIX_TOKEN_BUDGET 200000 (S62); §5 FixLoopService.VerifyUntilGreen(ctx, request) (*models.VerifyReport, *models.BlockedReport, error).
S54 §4: requests.VerifyRequest{TopLayer, NodeID, K, Full, ScopedNodeIDs} + Validate/EffectiveTopLayer/IsFullRun; VerifyService{Verify, RunVerification → VerifyOutcome{Report, ReportPath, HTMLReportPath, GateRecorded}};
errors ErrVerificationFailed(6, ReportPath, Layers) / Blocked(7) / Infrastructure(9) / Cancelled(10); mappers.ToVerifyReportDTO(report, path, html, gate); newVerifyCommand(verifyService).
S46 §4: NodeBodyWriter{PathsFor, WriteNodeBody, CurrentBody, CurrentPrompt}, NewNodeBodyWriter(projectFileStore, writeAllowlist), ParseNodeBodyOutput, NodeKindHasBody,
buildNodePrompt(node, spec, intent, currentBody, currentPrompt, failures, problem) (unexported, package services), assets.NodeBodySchemaJSON, builder request table (Read/Glob/Grep only), errors §4.7.
S07: CoreAdapter.Run(ctx, AgentRunRequest, EventSink) (AgentRunResult{SessionID, FinalText, StructuredOutputJSON, Usage, StopReason}, error); StopReason completed|max_turns|budget|aborted|error; ErrCoreUpstream(9).
S08: ProfileService{GetProfile, GetSystemPrompt}; builder write allowlist src/nodes/*/body.ts, prompts/**; read denylist .forge/judge/** (judge isolation).
S03: PhaseService.BlockPhase(phase, reason), AppendAudit(entry). S21: models.VerifyReport/LayerResult/NodeResult/EdgeResult/SimulationResult/CriterionResult/CheckFailure.
