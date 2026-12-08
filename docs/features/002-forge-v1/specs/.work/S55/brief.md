# S55 brief · monitors-regressions
Row (08-workflow.md:80): REQ-F12 · deps S21, S22, S48, S51 · wave 7 · deep. Owns: int/services/{monitor_service,monitor_checks,regression_capture}*,
int/models/{monitor,alert}.go, int/repositories/alert_repository*, int/cli/monitor_command*, int/apperrors/monitor_errors.go (+D16 monitor_assets.go).
NOTE: no dtos/mappers in Owns → spec adds internal/dtos/monitor_dto.go + internal/mappers/monitor_mapper.go as an ownership extension (flag).
SPEC-NOTES: success rate, latency, LLM cost vs budget, judge drift on sampled outputs (S48), auth expiry; thresholds; alerts.jsonl;
each production failure captured as a regression fixture before any fix; `forge monitor` exit 6 on trip.
REQ-F12 (§8 phases 6–7): monitors (success rate, cost, auth expiry, judge drift); "monitor threshold tests".
PRD: :464 monitors list + "Every production failure becomes a regression test before it's fixed"; :461 failure → regression test →
update flow; :486 sampled outputs re-scored by L4 judge = drift; :539 promotion needs all regression tests (S56); :452 "401 token expired"; :460 auth token expiry 41 days.
Contracts: §1 `forge monitor [--json]` exit 6 on trip; §2 alerts.jsonl JSONL Alert (S55 → S63); runs/<id>/trace.jsonl+run.json (S27; S51 reads); deploy/deployment.json (S51).
§5 MonitorService.CheckMonitors(ctx) (models.MonitorReport, error).
Deps: S51 Deployment{Status, SpecHash, DeployedAt, …}, RunIndexEntry{RunID, Status, Canary, FailedNode, ErrorCode, Reason, StartedAt, FinishedAt},
TraceSpan{NodeID, LatencyMS, Output, CostUSD, Status, ErrorCode}; RunRepository{ListRunIndexEntries, FindRuntimeRunRecord, FindTraceSpans, FindRunOutput};
DeploymentRepository.FindDeployment (fs.ErrNotExist); RunStatusSucceeded/Failed. S21 ReportRepository.FindLatestReport (L4 Criteria baseline).
S22 month = 720 h, >100% error >80% warning (L0-08). S04 IntentBudget.LLMUSDPerMonth, SuccessCriteria. S07 JudgeAdapter.Judge(ctx, JudgeRequest{RunID, RubricText,
MaterialsJSON, OutputSchemaJSON, Model}) → JudgeResult{VerdictJSON, ModelFamily, FellBack, Usage}. S48 §8: production re-scoring left to S55.
S13 SecretScanner + RedactText(text, scanner). S27 span error_code = error code/name (ConnectorCallError → connector_call_failed; no HTTP status).
