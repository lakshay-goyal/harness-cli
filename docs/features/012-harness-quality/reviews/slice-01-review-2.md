# Second review of slice 1 (427162a0..7050f073, read at a323a1c7): 0 blockers, 2 majors, 6 minors

F01, F02, F04, M1, M5, M7, M8, M9 and M10 are closed. The lock file is identical to e9f1652. 17 of 19 mutations are caught; the two others change nothing.

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| R01 | major | `monitor_service.go:555-561` | A healthy product gets cost "unknown" for the rest of the month when one run skipped its AI step, is still running, or failed before it | Unknown only when a finished run has no trace, or an AI step that ran has no cost source. No AI step ran: a real 0 |
| R02 | major | `monitor_service.go:473,532` | An AI step without a model name counts as "no AI", so its cost shows as $0.00. A spec that cannot be read does the same | Decide by the kind of the step (`llm`, `agent`); an unreadable spec is unknown |
| M2 | minor | `run_cost_service.go` | The session is unknown now, but the run of an older Forge is still counted too high | The run is unknown too when `recordMissesEarlierRuns` is true |
| M3 | minor | `model_price_service.go:107` | One oversized price list blocks every later update | D81 |
| M4 | minor | `llm_client.ts:265`, `llm_client.py:234` | A failed call followed by a good call to the same model hides the unknown cost | D82 |
| M6 | minor | `logFacetResults` | The research summary line logs dollars without the marks | Add the marks |
| M11 | minor | monitor, 80 percent warning | It looks at known dollars only, so 98 percent together still says "within the budget" | Use both shares (D74) |
| M12 | minor | `pipeline_service.go:621` | The second half of the condition is never needed | Remove it |
