# S50 · HTML report: what was built

`forge report [--file <report.json>] [--out <file.html>]` turns a verification report into one self-contained HTML page (no scripts, strict CSP meta tag, escaped and redacted text). Not registered in `root_command.go` yet: wire-wave-6 (S53) does that.

## Files by layer
- assets: `internal/assets/report_assets.go`, `internal/assets/report/report.html.tmpl`
- errors: `internal/apperrors/report_render_errors.go` (`ErrRenderingReport`, `ErrSavingReportPage`, exit 1)
- service: `internal/services/report_render_service.go` (feature function `RenderReportFile`, `RenderHTML`, and the view builder below them), `report_render_service_guards.go` (path checks)
- cli: `internal/cli/report_command.go`
- test data: `internal/services/report_render_service_golden.html` (rewrite with `FORGE_UPDATE_GOLDEN=1`)

## Rules
- No flags: latest report of the Forge store -> `reports/verify-<created_at UTC>.html` in the Forge store.
- `--file`: report read from the project store, page written next to it (`.json` -> `.html`). `--out` wins.
- Problems are listed first ("Needs attention"); a non-passing verdict gets a banner; unknown, error_infra and missing mandatory layers are never shown as a pass.
- Report text is redacted, then control and bidi characters become a space.

## Try it
`go test ./internal/services/ ./internal/cli/ -run 'Report|RenderHTML'`

## Deviations
- The view code lives in `report_render_service.go`, not a separate `_view.go` (D39 one-file rule).
- A fail or error_infra item with no failure and no note shows "no message recorded" (R09 names only the unknown fallback). Tested; recorded as a decision.
- A mandatory layer with no result is shown as "Not run" and is never a pass.

## Tests
T01-T26 and T29-T38 are in `internal/services/report_render_service_test.go` (T36 covers the sibling page path, `./x.json` gives `./x.html`). T27-T28 are handed to wire-wave-6. Extra tests: page name in UTC (E21), the no-message text, and the code, message and exit code of both report page errors.
