# S21 cases

## EARS (become spec §2 R01–R22)
- Models: six statuses; report, layer, node, edge, simulation, criterion, failure, cost structs; schema_version 1 (source 06-contracts §5 S21, 05-arch §7).
- Round-trip: canonical §10.6 report decodes and re-encodes byte-identical; every PRD value readable (task note; F19).
- Verbatim PRD §10.6 text decodes; missing layer status reads as "" and aggregates as unknown (F19, 05-arch §8.1).
- Matrix: schema_version 1, criteria with covers and status (06-contracts §5 S21, §2 traceability.json).
- CombineCheckStatuses precedence fail > error_infra > unknown > warn > pass; skipped ignored; nothing left → unknown (research #1, #2; PRD §10.4, §10.5).
- AggregateCriterionStatus: no test/judge cover → unknown (PRD §10.4 "maps to the tests and judges covering it").
- AggregateVerdict: empty mandatory list → blocked; any fail → fail; mandatory error_infra → error; mandatory unknown/missing/skipped/unrecognised → blocked;
  mandatory warn or optional warn/unknown/error_infra → pass_with_warnings; else pass (PRD §8 phase 4 gate "no unknowns on mandatory checks"; 06-contracts §5 S21 verdict enum).
- Repository save name `reports/verify-<UTC yyyy-mm-ddThh-mm>.json` (06-contracts §2, PRD §7); collision suffix `-2…-99`; exhausted → fs.ErrExist; nil → fs.ErrInvalid; storage error returned raw (F05).
- Find latest: max (stamp, sequence) over `verify-*.json` only; none → fs.ErrNotExist; corrupt latest → decode error, no fallback; schema outside 1..current → typed error exit 1 (F17).
- FindReport(path) for S50's `--file`.
- Errors: not found 3, saving 1, loading 1, unsupported version 1.

## Edge cases (edge-case-finder checklist)
| id | edge case | source |
|---|---|---|
| E01 | layer status "" or "PASS" or "ok" | F19, research #2 |
| E02 | mandatory layer absent from map | F19 (no L2 in PRD example) |
| E03 | mandatory list empty / has duplicates / names "L9" | 06-contracts §5 S21 |
| E04 | fail and error_infra together | PRD §10.5 |
| E05 | every layer skipped | PRD §10 "a layer runs only after the layers below pass" |
| E06 | two reports in the same minute; 99 in one minute | 06-contracts §2 minute precision |
| E07 | CreatedAt not in UTC; zero CreatedAt | PRD §7 UTC name |
| E08 | reports/ holds .html, blocked-*.json, .tmp, `verify-x.json` with a bad stamp | 06-contracts §2 |
| E09 | ListFiles returns base names or `reports/…` paths | F15 |
| E10 | newest file corrupt while older ones are fine | 05-arch §8.1 |
| E11 | schema_version 0 (hand-written) or 2 (newer Forge) | F17 |
| E12 | disk full on write | F11 |
| E13 | float 3.10 re-encodes as 3.1 | encoding/json behaviour |
| E14 | nil report | Go nil pointer |

## Test plan (TDD order) → spec §7 T01–T19.

## Open questions → spec §9
- On-disk metrics nested vs flattened as in the PRD text → default nested `metrics` map of strings (contract `Metrics map[string]string`; models carry no logic).
- Optional-layer unknown/error_infra → default pass_with_warnings (never a clean pass).
- Zero CreatedAt → default: saved under the zero stamp; callers (S54) always set it.
