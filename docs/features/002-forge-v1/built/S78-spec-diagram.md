# S78 · Spec diagram: what was built

## Command
`forge diagram [--variant a|b|c] [--out file.mmd]` draws the picked spec (or one design variant) as a Mermaid
flowchart. Without `--out` it prints only the source. With `--out` it writes the file in the project store and prints
`Diagram written to <path> (spec hash <12 hex>).` The command is not registered yet: S85 (wire wave 13) does that.

The "Workflow diagram" section of the S50 HTML report is added by `NewReportRenderServiceWithDiagram`. It shows the
source in a `pre` element plus a steps table and a connections table. When the spec cannot be read or drawn, or its hash
differs from the report's `spec_hash`, the section holds one note line instead. The old constructor and `RenderHTML`
give the same bytes as before.

## Files by layer
- errors: `internal/apperrors/spec_diagram_errors.go` (`ErrDiagramSpecInvalid` exit 2, `ErrSavingDiagram` exit 1)
- service: `internal/services/spec_diagram_service.go` (feature function `RenderDiagram`, `DrawSpec`) and
  `spec_diagram_service_guards.go` (variant and `--out` checks; the path rule is S50's `guardGivenReportPath`)
- pure drawing: `internal/services/mermaid_renderer.go`
- report: `internal/services/report_render_service_diagram.go` (section view and builder), small edits in
  `report_render_service.go` (second constructor, `renderPage`, `Diagram` view field) and
  `internal/assets/report/report.html.tmpl` (section behind `{{- if .Diagram}}`)
- cli: `internal/cli/diagram_command.go`
- golden data: `internal/services/mermaid_renderer_golden.mmd`, `report_render_service_diagram_golden.html`

## Rules
Mermaid ids are `n1...`, never spec text. Labels are redacted, cleaned, cut to 60 characters and every character outside
letters, digits, space and `_-.,:/@+*=` becomes `#<code>;`. No click, init, comment, html, subgraph or style line. The
command never writes a spec, variant, state, gate or audit file.

## Data on disk
Only the optional `--out` file (atomic write).

## Try it
`go test ./internal/services/ -run 'Diagram|DrawSpec|Report'` and `go test ./internal/cli/ -run Diagram`.
Golden files are rewritten only with `FORGE_UPDATE_GOLDEN=1`.

## Deviations
- Spec row 6 names `report_render_service_view.go`, which does not exist (the S50 view lives in the service file). The
  diagram view lives in the new `report_render_service_diagram.go`.
- `checkSpecIsDrawable` takes the scanner too, so ids in problem texts are redacted.
- The report builder reuses `firstCharacters` from `llm_eval_service.go`.
- Dispute: `TestDrawSpecEscapesHostileLabels` (T08) forbids a raw `;` in a label while R07 and the same test require the
  entity `#34;`. The code follows R07; the four sub-tests that hold an entity stay red.
