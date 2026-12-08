# S50 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | D11, §4.2, §5 row 3, §9 Q04 | REVIEW FLAG (D16): `ErrRenderingReport` and `ErrSavingReportPage` were defined in `internal/services/report_render_service_errors.go`. Typed errors live only in `internal/apperrors`. | Moved to `internal/apperrors/report_render_errors.go` (a D16 implicit file outside the Owns cell). D11, the §4.2 heading and error note, §5 row 3 and Q04 updated. |
| F02 | minor | R20 | S21 names two reports from the same minute `verify-<stamp>.json` and `verify-<stamp>-2.json`, but the default page is always `verify-<stamp>.html`, so the second page replaces the first. | Kept. This is a recorded decision ("same-minute page replaced"), and `FindLatestReport` returns no path. |
| F03 | minor | R18 | `ErrLoadingReport{Path}` for a `FindLatestReport` failure has no file path, because the repository does not return one. | Left. The implementer uses `reports`, matching `ErrReportNotFound{Directory: "reports"}`. |
| F04 | minor | header | Uses S13 `RedactText` and S02 `RootDirectory` but lists only S21. All are earlier waves. | Not changed. |

Checked: S21 `ReportRepository{FindLatestReport, FindReport}`, `ErrReportNotFound{Directory}`, `ErrLoadingReport{Path, Err}`, `ErrUnsupportedReportVersion`, `VerifyReport` fields (`MandatoryLayers`, `JudgeFellBack`, `BuildUSD`, `ProjectedRunUSDMonth`), `testutil.NewTestVerifyReport`; S13 `RedactText(text, scanner)`; S02 `RootDirectory()`; 06-contracts §2 `reports/verify-<…>.html` (owner S50) and §5 `RenderHTML`. Safety: html/template only, no trusted types, CSP with no scripts, redaction plus control/bidi stripping, fail-closed attention list. Wave 6, depends only on earlier waves. No CROSS-SPEC.md line aimed at S50.

VERDICT: pass
