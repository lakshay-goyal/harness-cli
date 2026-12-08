# S30 review (fresh-context, stage 6)

Checked against: 05 §3/§6/§8; 08-workflow S30 row (Owns, deps S03 S04 S06 S07 S08, wave 4); 06-contracts §2 rows `research/claims.jsonl`, `facets.json`, `facet_outputs/<facet>.json`, `brief.md` and §5 `ResearchFacetService`; §4 of S02 (`RunBounded`, `ListFiles`, `DeleteFile`), S03 (`Gates`), S06 (`ResearchRepository`, `Claim`, `ClaimSource`, facet/status/confidence consts), S07 (D20 scripted-core mutex, Q08 buffering pattern), S17 (concurrent runs guarded); REFINEMENTS ## S30 (no REVIEW FLAG); CROSS-SPEC.md (no line for S30).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R12, T15, T16, §6 | A staged output counted as done if it only "matches the facet". `FacetOutput` carries no intent hash, so when `facets.json` is missing (deleted by hand, or new progress) stale staged files from another run or intent would be appended as this intent's claims. | R12 now also requires a non-empty staged `RunID` equal to the record's `RunID` (new progress has none, so stale files are ignored); T15/T16 and new E11a updated. |
| F02 | minor | R11, T13 | The state of siblings stopped by `cancelAll` was not specified (neither parent-cancelled nor timed out, so it fell into `adapter_error`). | R11: they go back to `pending` like R10; T13 checks it. |
| F03 | minor | §8 | Said the brief and gap analysis belong to S33; 06-contracts §2 says S37 writes `brief.md`, `reference.json` and `gaps.json`. | Fixed to S37. |
| F04 | minor | R13/R14 | A crash in the middle of `AppendClaims` could leave a half JSON line, which S06's `FindClaims` reports as corrupt, so R14 cannot finish. This is S06's append format, not S30's. | Left; noted for S06/S65 (one `AppendFile` call per batch makes a torn line unlikely on local disk). |

Checks that hold: the only concurrency is `RunBounded` (05 §6); workers write only their own `facetRun` slot, buffer events and forward them after the fan-out from the calling goroutine (S03 D23 / S07 Q08); the scripted core is safe under concurrent `Run` (S07 D20) and so is the sidecar core (S17 R23); typed errors only in `internal/apperrors/research_run_errors.go`; S30 does not call `AddBuildCost` (D04); the hashes compared are bare hex; intent text goes into a JSON `<intent_data>` block and model output cannot set status, id or tools (05 §8.2); write tools are removed from the request; §5 stays inside the Owns cell; no dependency in wave 4; all S06/S02 names match.

`check_spec.sh`: ok after fixes.

VERDICT: pass
