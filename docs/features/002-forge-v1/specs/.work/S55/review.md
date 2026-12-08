# S55 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R10, §4.3, Q01 | REVIEW FLAG: the auth monitor matched `unauthorized`, `auth_expired`, `http_401`, `http_403`, but no runtime spec emits any of them. S26 `ConnectorError.code` is always `connector_error`, and S34 R29 maps every HTTP status to it. S27 `ConnectorCallError` is `connector_call_failed`. S33 has no error codes. So the PRD's auth monitor could never trip (fail open), and three of the codes were invented. | R10 and `IsAuthFailureErrorCode` now match only `unauthorized` (runtime, HTTP 401/403, pending the cross-spec item) and `secret_missing` (S51 R39, added in this review round: a required secret is missing from the scheduler environment). Every other code returns false. R10 now ends with "`ok` otherwise" (it had no rule for "no auth failure and no success"). T09 table updated; Q01 updated. **cross-spec: S26 must** give `ConnectorError` code `unauthorized` when `status` is 401 or 403 (else `connector_error`), and **S34 must** carry that code into the span `error_code` and `RunSummary.error_code` (R29 mapping, plus a TS test row for a 401). |
| F02 | minor | D11, Q04, §5 | The text said S55's Owns cell lacks the dto and mapper files. 08-workflow.md:82 already lists them. | D11 and Q04 now say "resolved"; the §5 "Owns extension" tags are removed. `internal/assets/monitor_assets.go` is the D16 implicit embed file. |
| F03 | minor | deps | Names checked against S51 §4: `DeploymentRepository.FindDeployment`, `RunRepository.ListRunIndexEntries`/`FindRuntimeRunRecord`/`FindTraceSpans`, `Deployment.{Status, SpecHash, DeployedAt}`, `RunIndexEntry`, `TraceSpan.CostUSD`, `DeploySettings.RunTimeout`. Against S07: `JudgeRequest{RunID, RubricText, MaterialsJSON, OutputSchemaJSON, Model}`, `Judge(ctx, request)`. Against S13: `RedactText`. | All match. |

Safety: the judge sees only criteria and redacted outputs (05 §8.2, §8.5), and the rubric treats samples as data. Fixtures are written before alerts. No live writes. Hashes are bare hex. No goroutines. No CROSS-SPEC.md line targets S55. `check_spec.sh` → ok.

VERDICT: pass
