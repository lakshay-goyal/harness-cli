# S21 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.2 | (CROSS-SPEC: S21 example spec_hash bare hex) The canonical report had `"spec_hash": "sha256:9f2c"`; the settled format is bare lowercase hex (S05 R16 `SpecHash` = 64-char lowercase hex). A shared fixture with a prefix would teach S50/S54/S56 the wrong format. | Now `"spec_hash": "9f2c"` plus a sentence: bare lowercase hex, never `sha256:`, S54 stores S05's `SpecHash`. Byte count of the canonical block unchanged in lines (82). |
| F02 | minor | R16 | Free-name search then `WriteFile` is check-then-write; two Forge processes saving in the same minute could pick the same name. | Left: one `forge verify` per project at a time; noted for S54. |
| F03 | minor | R17 | A nil-report guard in a repository is a small validation; acceptable as a defensive guard returning a raw `fs.ErrInvalid`. | Left. |
| F04 | minor | §4.1, §4.4 | Adds `MandatoryLayers`, `TraceabilityMatrix.SchemaVersion`, `CoverRef` fields and `FindReport` beyond 06-contracts.md §5 S21. Sourced (D01, D10) and additive. | Left; closeout updates the 06-contracts row. |
| C01 | check | §4.3 | Fail-closed verdict table matches PRD §10.4/§10.5/§8 phase 4 and 05 §8.1: unknown/missing/skipped mandatory → blocked, mandatory infra → error, any fail → fail, optional unknown/infra → pass_with_warnings. | OK. |
| C02 | check | §4.5, D16 | Four typed errors in `internal/apperrors/report_errors.go` (Owns); repository returns only `ErrUnsupportedReportVersion` typed, raw store errors otherwise; no logging in the repository. | OK. |
| C03 | check | §5 | Files only in the Owns cell; depends only on S02; path `reports/verify-<UTC yyyy-mm-ddThh-mm>.json` matches 06-contracts.md §2. | OK. |

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| exclusive-create report save (optional cross-spec) | R15, R16, D11 | Not applied. S02's `FileStore` has no exclusive-create write, and `WriteFile` is atomic temp-file-and-rename, which replaces an existing file. Closing the two-process same-minute race needs a new `FileStore` method in S02 (another spec), so this is more than a small edit. The spec is unchanged; the race stays a known limit (CROSS-SPEC R1 line for S54). |

VERDICT: pass
