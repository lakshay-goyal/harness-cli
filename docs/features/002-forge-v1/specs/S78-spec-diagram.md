# S78 · Spec diagram

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 12 · **Depends on:** S05, S38, S50
- **Requirements covered:** REQ-C19
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The PRD says the design phase ends with "spec.yaml + variants + diagram + cost projection" (00-prd.md:353) and that
"the spec is text; a diagram is rendered for review only" (00-prd.md:85). The coverage audit (decisions.md D27) found
nothing that draws the diagram: S38 left it out on purpose (`specs/S38-design-variants.md:661`) and S50's page shows
only verification results (S50 §4.4), not the workflow. A reviewer who has to pick variant a, b or c, or who reads a
verification report, must read YAML to see the shape of the workflow: which node comes first, where a human gate sits,
which node writes to the outside world.

This spec adds a deterministic Mermaid flowchart of a spec or of one design variant, `forge diagram`, and a "Workflow
diagram" section in S50's HTML report. The diagram is a read-only view. It never changes a spec, a variant, a gate or a
phase. All text in it comes from spec data, so every label is escaped (05-architecture §8.2) and redacted (§8.3).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `DrawSpec(spec)` is called with a valid spec THE SYSTEM SHALL return Mermaid flowchart source whose first line is `flowchart TD`, followed by the trigger node, one line per spec node in spec order, one line per edge, then the class lines of §4.2, each line indented four spaces except the first, and the source ending in one newline. |
| R02 | THE SYSTEM SHALL draw the trigger as the first node `trigger` with the label of §4.2 and one edge `trigger --> nK` to every spec node that has no incoming edge, in spec order. |
| R03 | THE SYSTEM SHALL name every spec node `n1`, `n2`, … in spec order and SHALL never use spec text as a Mermaid identifier. |
| R04 | THE SYSTEM SHALL draw each node with the shape of its kind from the table in §4.2 and the label `<id>: <kind>, <effects>`, where `<effects>` is `none` when the spec leaves it empty. |
| R05 | WHEN a node is a human gate (kind `human`, or it has a `human` block) THE SYSTEM SHALL end its label with `, human gate` and put it in class `gate`; WHEN a node is not a gate and its effects are `external_write` THE SYSTEM SHALL put it in class `externalwrite`. The words stay in the label so meaning never depends on colour. |
| R06 | THE SYSTEM SHALL draw one edge `nA --> nB` for every spec edge, in spec order. |
| R07 | THE SYSTEM SHALL pass every label through redaction (`RedactText`), replace control and format characters (including bidi controls) with a space, collapse runs of spaces, cut it to 60 characters plus `...`, and write every character that is not a letter, a digit, a space or one of `_ - . , : / @ + * =` as the Mermaid entity `#<decimal code>;`, so a label can never close its quotes or start HTML, a comment, a click action or another statement. |
| R08 | THE SYSTEM SHALL never emit a `click`, `init`, `%%` comment, HTML tag, `subgraph` or `style` line. |
| R09 | IF the spec is nil, has no nodes, has two nodes with the same id, or has an edge whose end is not a node id THEN `DrawSpec` SHALL return `apperrors.ErrDiagramSpecInvalid` (exit 2) naming the first problem, and draw nothing. |
| R10 | WHEN the same spec is drawn twice THE SYSTEM SHALL return byte-identical source; the source holds no time, no random value and no map order. |
| R11 | WHEN `RenderDiagram` is called without a variant THE SYSTEM SHALL load the picked spec (`spec.yaml`) with `SpecService.GetSpec("")`; WHEN a variant letter `a`, `b` or `c` is given it SHALL load `VariantRepository.VariantSpecPath(letter)` with `GetSpec`. |
| R12 | IF a variant is given and is not `a`, `b` or `c` (including an empty or upper-case value) THEN THE SYSTEM SHALL return `apperrors.NewErrInvalidInput("variant", …)` (exit 2) before reading anything. |
| R13 | IF `GetSpec` fails THEN THE SYSTEM SHALL return its error unchanged (missing spec or variant exit 3, malformed exit 2, load failure exit 1). |
| R14 | WHEN a spec is loaded THE SYSTEM SHALL also return its id, its path, its content hash (`SpecService.SpecHash`), and the lists of nodes and connections that the diagram shows (§4.1); every text in those lists (node id, kind, effects, connection ends) SHALL pass the same redact-and-clean steps as a label (R07, without the Mermaid entities), so a secret never reaches the lists or the page. IF hashing fails THE SYSTEM SHALL return that error unchanged (exit 2). |
| R15 | IF `--out` is given and is blank, absolute, contains a `..` element or does not end in `.mmd` THEN THE SYSTEM SHALL return `ErrInvalidInput` with field `out` (exit 2) before reading any spec. |
| R16 | WHEN `--out` is given and valid THE SYSTEM SHALL write the source with one atomic `WriteFile` on the project store and return the store-relative and the display path; IF the write fails THEN it SHALL log the error and return `ErrSavingDiagram` (exit 1) keeping the cause. |
| R17 | WHEN `forge diagram` runs without `--out` THE SYSTEM SHALL print only the Mermaid source to standard output; WHEN it runs with `--out` THE SYSTEM SHALL print `Diagram written to <display path> (spec hash <first 12 characters>).` and no source. |
| R18 | THE SYSTEM SHALL never write the spec, a variant file, `state.json`, a gate or the audit log: the only file `forge diagram` may write is the `--out` file. |
| R19 | WHEN `RenderReportFile` runs on a report service built with `NewReportRenderServiceWithDiagram` and the current spec's hash equals the report's `spec_hash` THE SYSTEM SHALL add the section "Workflow diagram" (§4.4) to the page: the intro line, the Mermaid source in a `pre` element, a steps table and a connections table. |
| R20 | IF the spec cannot be read, cannot be drawn, or its hash differs from the report's (including a blank `spec_hash`) THEN THE SYSTEM SHALL still render the page, put one note line in the section instead of the diagram (§4.4), and log a warning; a diagram problem SHALL never fail or change the rest of the report. |
| R21 | WHEN a report is rendered by `RenderHTML`, or by a service built with `NewReportRenderService`, THE SYSTEM SHALL produce exactly the bytes S50 produces today (no diagram section), so S50's golden page and tests are unchanged. |
| R22 | THE SYSTEM SHALL write every diagram text in the page only as escaped `html/template` text (S50 R03), keep the S50 CSP and the rule that the page has no script, and show the source as text, not as a picture. |
| R23 | WHEN the user runs `forge diagram [--variant <a\|b\|c>] [--out <file.mmd>]` THE SYSTEM SHALL call `RenderDiagram` once with the flag values (a flag given with an empty value counts as given) and map errors to exit codes through `cli.Execute`; the command takes no arguments. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The diagram is generated Mermaid text, drawn by one pure function; the spec remains the only source of truth and nothing reads a diagram back. | 00-prd.md:85; GAP-BRIEF S78 ("never feeds back into the spec") |
| D02 | Mermaid identifiers are generated (`n1…`), never taken from spec ids. This avoids the `end` keyword, the `o`/`x` link-letter trap, and injection through ids. The real spec id is in the label. | research.md #1 (mermaid.js.org/syntax/flowchart.html) |
| D03 | Labels are double-quoted, and every character outside a small allowlist becomes a numeric entity `#NN;`. The source holds no HTML, no `click`, no `init` and no comment line, so Mermaid's default `strict` security level has nothing to encode and nothing can run. | research.md #1, #2 (mermaid.js.org/config/usage.html); 05-architecture §8.2 |
| D04 | Labels are redacted with S13's `RedactText` before escaping, the same rule as the S50 page. | 05-architecture §8.3; S50 D07; S13 R12 |
| D05 | Shape by kind: trigger stadium, human hexagon, branch rhombus, llm and agent subroutine box, store cylinder, all others rectangle; an unknown kind is a rectangle with the kind text. | research.md #1 (shape syntax); S05 §4.1 kind list |
| D06 | A human gate is a kind `human` node or any node with a `human` block, shown by shape, class and the words `human gate`. `external_write` is marked by a class and by the effects word in the label. | PRD §7.2 / S05 §4.1 (`HumanGate`, effects); S50 D03 (never colour alone) |
| D07 | The trigger comes from `spec.trigger`, drawn as a synthetic first node linked to every node without an incoming edge. The spec has no explicit start edge. | S05 §4.1 (`Trigger` is a separate field, `Edges` are node pairs only) |
| D08 | The HTML report shows the Mermaid source plus two plain tables, not a picture. The page has no script and a CSP of `default-src 'none'`, so Mermaid.js cannot run in it. | S50 R04 / D02; research.md #3 |
| D09 | The report shows the diagram only when the current spec hash equals the report's `spec_hash`; otherwise a note explains why. A diagram of a different spec than the one verified would mislead. | 05-architecture §8.1 (fail closed); S21 :300 (`spec_hash`); sourced as a safe default, see Q02 |
| D10 | The report service gets a second constructor, `NewReportRenderServiceWithDiagram`, and keeps the S50 constructor and interface. Fakes of `ReportRenderService` in other specs keep compiling; S85 swaps the constructor call. | S50 §4.2; 06-contracts §5 S50; GAP-BRIEF rule "extend, never rename" |
| D11 | A diagram problem never fails the report: the report is a safety artifact, the diagram is an extra. | 05-architecture §8.1; S50 R15 (page is a pure view) |
| D12 | `--out` is a project-store path that ends in `.mmd`, checked like S50's paths. The command prints the raw source when there is no `--out`, so it can be piped into a viewer. | S50 D08, R19 (path guard); S02 R17 (`ProjectFileStore`) |
| D13 | The command prints text from a service result and has no DTO, because the DTO and mapper files are not in this spec's Owns cell. S50's `forge report` does the same. | 08-workflow.md:105 Owns; S50 §4.5 |
| D14 | Variants are read through the same `SpecService` and Forge store as the picked spec; the variant letter set comes from S38. | S38 §4.1 (letters), §4.3 (`variants/<x>/spec.yaml`), §4.4 (`VariantSpecPath`) |
| D15 | Typed errors live in `internal/apperrors/spec_diagram_errors.go`. | decisions.md D16; WRITER-BRIEF §7 |
| D16 | Golden files are rewritten only with `FORGE_UPDATE_GOLDEN=1`, the S50 rule. | S50 D12 |

## 4. Contracts
Refines 06-contracts.md §5 S38/S50 without changing them. It uses S05's `models.WorkflowSpec`, `models.SpecNode`,
`models.HumanGate`, `services.SpecService` (`GetSpec`, `SpecHash`), S38's `repositories.VariantRepository.VariantSpecPath`
and `models.VariantLetterA|B|C`, S13's `services.SecretScanner` and `services.RedactText`, S50's `ReportRenderService`,
and S02's `storage.FileStore`. It changes none of them.

### 4.1 Service: `internal/services/spec_diagram_service.go` (and `spec_diagram_service_guards.go`)
```go
// SpecDiagramService draws a workflow spec as a Mermaid flowchart for review.
type SpecDiagramService interface {
    // RenderDiagram loads the picked spec or one variant, draws it and, when asked, writes the file.
    RenderDiagram(options SpecDiagramOptions) (SpecDiagramResult, error)
    // DrawSpec draws a spec that is already loaded. It reads and writes no file.
    DrawSpec(spec *models.WorkflowSpec) (SpecDiagramResult, error)
}

// SpecDiagramOptions are the optional flags of `forge diagram`.
type SpecDiagramOptions struct {
    Variant         string // "" or a, b, c
    VariantGiven    bool   // --variant was on the command line (even empty)
    OutputFile      string // project-store path, must end in .mmd
    OutputFileGiven bool   // --out was on the command line (even empty)
}

// SpecDiagramResult is the diagram and the facts a person needs to review it.
type SpecDiagramResult struct {
    SpecID       string
    SpecPath     string // store path that was read; "" for DrawSpec
    SpecHash     string // "" for DrawSpec
    Source       string // the Mermaid text
    Nodes        []SpecDiagramNode
    Connections  []SpecDiagramConnection
    OutputPath   string // store-relative; "" when nothing was written
    DisplayPath  string // filepath.Join(projectFileStore.RootDirectory(), OutputPath)
}

// SpecDiagramNode is one drawn spec node, in spec order.
type SpecDiagramNode struct {
    SpecID    string // the real node id, redacted and cleaned (R07 steps without the Mermaid entities)
    Kind      string // redacted and cleaned the same way
    Effects   string // "none" when empty; redacted and cleaned the same way
    HumanGate bool
}

// SpecDiagramConnection is one drawn edge. From is "(trigger)" for the synthetic first edges.
// From and To are the node ids redacted and cleaned exactly like SpecDiagramNode.SpecID.
type SpecDiagramConnection struct{ From, To string }

func NewSpecDiagramService(
    specService SpecService,
    variantRepository repositories.VariantRepository,
    projectFileStore storage.FileStore,
    secretScanner SecretScanner, // nil → NewSecretScanner() inside RedactText
    logger *slog.Logger,
) SpecDiagramService

const (
    diagramFileExtension       = ".mmd"
    diagramHashDisplayLength   = 12
    triggerConnectionName      = "(trigger)"
)
```
Logging (services only): one info line on a successful `RenderDiagram` (`spec_path`, `spec_hash`, `variant`, `output`),
one error line when the write fails. `DrawSpec` logs nothing.

### 4.2 Renderer: `internal/services/mermaid_renderer.go`
Unexported helpers, each ≤ 40 lines: `drawFlowchart(spec, scanner) (SpecDiagramResult, error)`, `checkSpecIsDrawable(spec) error`,
`triggerLabel(trigger) string`, `nodeLine(index, node, scanner) string`, `nodeLabel(node, scanner) string`,
`cleanLabelText(text, scanner) string`, `escapeLabel(text) string`, `classLines(nodeClasses) []string`.

Shapes (`<L>` is the escaped label, always inside double quotes):

| kind | line |
|---|---|
| trigger | `nK(["<L>"])` |
| human | `nK{{"<L>"}}` |
| branch | `nK{"<L>"}` |
| llm, agent | `nK[["<L>"]]` |
| store | `nK[("<L>")]` |
| action, transform, check, map, wait, anything else | `nK["<L>"]` |

Labels: the trigger label is `Trigger: <type>`, plus ` <cron>` when set, plus ` every <every>` when set, plus `, tz <tz>`
when set. A node label is `<id>: <kind>, <effects>` plus `, human gate` for a gate. Clean order: redact, replace control
and format characters with a space, collapse spaces, trim, cut to 60 characters (runes, never inside a UTF-8 sequence) and add `...`, then escape.

Escape rule: keep letters, digits, the space and `_ - . , : / @ + * =`; every other character becomes `#<decimal>;`
(`"` → `#34;`, `<` → `#60;`, `[` → `#91;`, `%` → `#37;`).

Class lines at the end, only for classes that have members, in this order:
```
    classDef gate stroke:#9b1c1c,stroke-width:4px
    classDef externalwrite stroke:#7a4a00,stroke-width:3px,stroke-dasharray:5 3
    class n4 gate
    class n5 externalwrite
```
`class` lines list node names separated by commas in spec order.

Golden output for `x_posting_valid.yaml` (S05 §4.6; the file `internal/services/mermaid_renderer_golden.mmd`):
```
flowchart TD
    trigger(["Trigger: schedule 0 9,13,18 * * 1-5, tz Europe/London"])
    n1["next_post: action, read"]
    n2[["draft: llm, none"]]
    n3["guard: check, none"]
    n4{{"approve: human, none, human gate"}}
    n5["publish: action, external_write"]
    n6["record: action, write"]
    trigger --> n1
    n1 --> n2
    n2 --> n3
    n3 --> n4
    n4 --> n5
    n5 --> n6
    classDef gate stroke:#9b1c1c,stroke-width:4px
    classDef externalwrite stroke:#7a4a00,stroke-width:3px,stroke-dasharray:5 3
    class n4 gate
    class n5 externalwrite
```
The trigger edge comes first because `next_post` has no incoming edge. Spec edges follow in spec order.

### 4.3 Errors: `internal/apperrors/spec_diagram_errors.go` (shape of `internal/apperrors/project_errors.go`, each with `NewErrXxx`, `Error`, `Unwrap` where there is a cause, `ExitCode`, `ErrorCode`)
| error | fields | exit | code | message |
|---|---|---|---|---|
| `ErrDiagramSpecInvalid` | `Problem string` | 2 | `diagram_spec_invalid` | `the spec cannot be drawn: <problem>` |
| `ErrSavingDiagram` | `Path string; Err error` | 1 | `diagram_save_failed` | `could not save the diagram %s: %v` |

Problem texts: `the spec is missing`, `the spec has no nodes`, `node id "<id>" is used twice`,
`edge <i> goes to or from "<id>", which is not a node`. A bad `--variant` or `--out` uses the existing
`apperrors.NewErrInvalidInput("variant"|"out", <reason>)`.

### 4.4 Report: `internal/services/report_render_service*.go`, `internal/assets/report/report.html.tmpl`
```go
// NewReportRenderServiceWithDiagram builds the report service of S50 and adds the "Workflow diagram" section.
// The first six parameters are those of NewReportRenderService.
func NewReportRenderServiceWithDiagram(
    forgeReportRepository repositories.ReportRepository,
    projectReportRepository repositories.ReportRepository,
    forgeFileStore storage.FileStore,
    projectFileStore storage.FileStore,
    secretScanner SecretScanner,
    logger *slog.Logger,
    specService SpecService,
    specDiagramService SpecDiagramService,
) ReportRenderService
```
`NewReportRenderService` keeps its signature and sets the two new unexported fields to nil. `RenderHTML(report)` never
adds the section (it has no spec). `RenderReportFile` builds the section after loading the report: it calls
`specService.GetSpec("")`, `SpecHash`, compares with `report.SpecHash`, then `DrawSpec`, and passes the result to the
page builder. The view gains one pointer field; nil means "no section", so the page bytes stay as S50 wrote them.
```go
// report_render_service_view.go (unexported)
type diagramSectionView struct {
    Note        string // "" when the diagram is shown
    Intro       string
    Source      string
    Nodes       []diagramNodeRowView       // ID, Kind, Effects, Gate ("yes"/"no")
    Connections []diagramConnectionRowView // From, To
}
// reportPageView gains: Diagram *diagramSectionView
```
The `{{if .Diagram}}` block uses trim markers (`{{- if .Diagram}}` … `{{- end}}`) so a nil `Diagram` adds no byte, not even a newline (R21, T28).
Section markup (placed after the `Cost` section and before the footer; same markup style as its neighbours, only
`{{.Field}}`, `if`, `range`, `else`, `end`):
`h2 Workflow diagram`; when `Note` is set, one `p` with it; else one `p` with `Intro`, then
`<pre tabindex="0" aria-label="Mermaid source of the workflow">{{.Diagram.Source}}</pre>`, a table with caption
`Steps in the diagram` (columns Step, Kind, Effects, Human gate) and a table with caption `Connections in the diagram`
(columns From, To), every `th` with `scope="col"`, first body cell `scope="row"`.

Fixed texts:
- Intro: `Diagram of the workflow spec (hash <first 12>). It is Mermaid source for review only; paste it into a Mermaid viewer. This page runs no scripts.`
- Spec unreadable: `Diagram not shown: the spec could not be read (<reason>).`
- Hash differs: `Diagram not shown: the spec changed since this report (report hash <first 12 or none>, spec hash <first 12>).`
- Not drawable: `Diagram not shown: the spec cannot be drawn (<reason>).`

`<reason>` is the error text, redacted and cleaned like every other report string (S50 R05).

### 4.5 Command: `internal/cli/diagram_command.go`
```go
// newDiagramCommand builds `forge diagram`. The wiring spec registers it.
func newDiagramCommand(specDiagramService services.SpecDiagramService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge diagram` | none (`cobra.NoArgs`) | `--variant a\|b\|c` (default: the picked spec), `--out <file.mmd>` (project store) | Mermaid source; or `Diagram written to <display path> (spec hash <12 hex>).` with `--out` | 0 · 1 (load, hash, save) · 2 (bad variant or path, spec malformed or not drawable) · 3 (no spec or variant) |

The command sets `VariantGiven` and `OutputFileGiven` from `Flags().Changed`, so `--variant ""` and `--out ""` reach the
service and fail with exit 2. Output goes to `command.OutOrStdout()`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/apperrors/spec_diagram_errors.go | new | errors | `ErrDiagramSpecInvalid`, `ErrSavingDiagram` (§4.3) | internal/apperrors/project_errors.go |
| 2 | internal/services/mermaid_renderer.go | new | service | the pure drawing and escaping helpers (§4.2) | S50 `report_render_service_view.go` style |
| 3 | internal/services/spec_diagram_service_guards.go | new | service | variant and `--out` guards | internal/services/project_service_guards.go; S50 guards |
| 4 | internal/services/spec_diagram_service.go | new | service | `RenderDiagram`, `DrawSpec`, constructor, logging | internal/services/project_service.go |
| 5 | internal/assets/report/report.html.tmpl | changed | asset | the "Workflow diagram" section behind `{{if .Diagram}}` | S50's own template |
| 6 | internal/services/report_render_service_view.go | changed | service | `diagramSectionView` and its builder, `Diagram` field | S50 view code |
| 7 | internal/services/report_render_service.go | changed | service | `NewReportRenderServiceWithDiagram`, section built in `RenderReportFile` | S50 `NewReportRenderService` |
| 8 | internal/cli/diagram_command.go | new | cli | §4.5 | internal/cli/init_command.go; S50 `report_command.go` |
| 9 | internal/services/mermaid_renderer_test.go | new | test | T01–T13 | internal/services/project_service_test.go |
| 10 | internal/services/mermaid_renderer_golden.mmd | new | test data | the golden of §4.2 | S50 golden page |
| 11 | internal/services/spec_diagram_service_test.go | new | test | T14–T23 (real `SpecService`, real `VariantRepository`, memory stores) | internal/services/project_service_test.go |
| 12 | internal/services/report_render_service_diagram_test.go | new | test | T24–T30 | S50 `report_render_service_test.go` |
| 13 | internal/services/report_render_service_diagram_golden.html | new | test data | page of the test report plus the diagram section | S50 golden page |
| 14 | internal/cli/diagram_command_test.go | new | test | T31–T35 via `runCommandForTest` | internal/cli/report_command_test.go |
| 15 | docs/features/002-forge-v1/built/S78-spec-diagram.md | new | docs | what was built, tests, deviations | — |

The only edits to S50 files are rows 5–7. They add code and do not change any S50 line's behaviour.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | node id `"];alert(1)//` | label holds `#34;#93;#59;alert#40;1#41;//`; node line has exactly two `"`; no `]` before the closing `]` |
| E02 | node id `end`, `o1`, `x1` | drawn as `n3` etc.; labels read `end: …`; Mermaid never sees the words as ids |
| E03 | node id `<script>alert(1)</script>` | `#60;script#62;alert#40;1#41;#60;/script#62;`; in the report page also escaped again as text |
| E04 | node id with `%%` | each `%` becomes `#37;`; no comment line |
| E05 | id with U+202E and a newline | each replaced by one space, then collapsed |
| E06 | id of 100 characters | first 60 characters plus `...` |
| E07 | id `café` | kept as letters |
| E08 | id holding a secret the scanner finds (also used as an edge end) | label shows `#91;REDACTED#93;`; secret absent from source, nodes list, connections list and page |
| E09 | unknown kind `guardrail` | rectangle, label `x: guardrail, none` |
| E10 | node with `human` block, kind `action`, effects `external_write` | kind decides the shape (rectangle); label ends `, human gate`; class `gate` only |
| E11 | spec with a cycle or self edge | drawn exactly as listed; no error (S12 lints cycles, not this view) |
| E12 | node without incoming edge, two of them | two `trigger -->` edges, in spec order |
| E13 | every node has an incoming edge | no `trigger -->` edge; the diagram is still drawn |
| E14 | no node is a gate or `external_write` | no `classDef` and no `class` lines |
| E15 | trigger type `manual`, no cron | label `Trigger: manual` |
| E16 | cron holds `"` and `<` | escaped as numeric entities |
| E17 | nil spec, zero nodes, duplicate id, edge to `ghost` | `ErrDiagramSpecInvalid` with the problem text; exit 2; nothing drawn |
| E18 | `--variant b` and `variants/b/spec.yaml` missing | `ErrSpecNotFound` unchanged, exit 3 |
| E19 | `--variant x`, `--variant A`, `--variant ""` | `ErrInvalidInput` field `variant`, exit 2, no read |
| E20 | `--out /etc/x.mmd`, `../x.mmd`, `a.txt`, `""` | `ErrInvalidInput` field `out`, exit 2, spec not read, no file |
| E21 | disk full on `--out` | `ErrSavingDiagram` exit 1, cause kept, error logged, no partial file (atomic write) |
| E22 | `--out` file exists | replaced; same bytes when run twice |
| E23 | malformed `spec.yaml` | `ErrSpecMalformed` unchanged, exit 2 |
| E24 | report whose `spec_hash` is blank | note `Diagram not shown: the spec changed since this report (report hash none, …)`; page still renders |
| E25 | report hash differs from the spec | note with both first-12 hashes; no source in the page |
| E26 | no `spec.yaml` when the report is rendered | note `Diagram not shown: the spec could not be read (…)`; warning logged; page and exit 0 |
| E27 | report service built by `NewReportRenderService` | page has no `Workflow diagram`; bytes equal S50's golden |
| E28 | diagram source in the report | inside `pre`; `<`, `&` and quotes escaped as text; no `<script`, CSP unchanged |
| E29 | same spec and report rendered twice | identical page bytes |
| E30 | `forge diagram` run in a project with no `.forge` | the spec load error (`ErrSpecNotFound`, exit 3) |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02, R04, R06, R10 | unit | TestDrawSpecMatchesTheGoldenDiagram | internal/services/mermaid_renderer_test.go | `x_posting_valid.yaml` equals `mermaid_renderer_golden.mmd`; rewritten only with `FORGE_UPDATE_GOLDEN=1` |
| T02 | R10 | unit | TestDrawSpecIsByteIdenticalForTheSameSpec | internal/services/mermaid_renderer_test.go | draw twice, and once from the reordered spec of S05 (`x_posting_valid_reordered.yaml`) |
| T03 | R03 | unit | TestDrawSpecNeverUsesSpecTextAsAnIdentifier | internal/services/mermaid_renderer_test.go | E02: ids `end`, `o1`, `x1` give `n1…`; every statement starts with `n<digits>` or `trigger` or `class`/`classDef` |
| T04 | R04 | unit | TestDrawSpecUsesTheShapeOfEachKind | internal/services/mermaid_renderer_test.go | table of 11 kinds plus unknown (E09) against §4.2 |
| T05 | R05 | unit | TestDrawSpecMarksHumanGatesAndExternalWrites | internal/services/mermaid_renderer_test.go | kind human; human block on an action (E10); external_write class; gate wins; E14 no class lines |
| T06 | R02 | unit | TestDrawSpecLinksTheTriggerToNodesWithoutIncomingEdges | internal/services/mermaid_renderer_test.go | E12, E13; spec order |
| T07 | R02 | unit | TestDrawSpecDescribesTheTrigger | internal/services/mermaid_renderer_test.go | schedule with tz, `every`, manual (E15), E16 |
| T08 | R07 | unit | TestDrawSpecEscapesHostileLabels | internal/services/mermaid_renderer_test.go | table E01, E03, E04; each node line has two `"`; no raw `<`, `>`, `%`, `[` inside labels |
| T09 | R07 | unit | TestDrawSpecCleansControlCharactersAndCutsLongLabels | internal/services/mermaid_renderer_test.go | E05, E06, E07 |
| T10 | R07, R14 | unit | TestDrawSpecRedactsSecretsInLabels | internal/services/mermaid_renderer_test.go | E08 with a fake scanner, the secret in a node id that is also an edge end and in a kind: absent from `Source`, `Nodes` and `Connections`; nil scanner uses the default |
| T11 | R08 | unit | TestDrawSpecEmitsNoClickInitCommentHtmlOrStyleLines | internal/services/mermaid_renderer_test.go | scan every output line of T01, T08 inputs for the forbidden starts |
| T12 | R09 | unit | TestDrawSpecRejectsSpecsThatCannotBeDrawn | internal/services/mermaid_renderer_test.go | E17 table; `errors.As` to `ErrDiagramSpecInvalid`; problem text; exit 2 |
| T13 | R14 | unit | TestDrawSpecListsNodesAndConnectionsForReview | internal/services/mermaid_renderer_test.go | `Nodes` (effects `none` default, gate flag), `Connections` with `(trigger)` |
| T14 | R12 | unit | TestRenderDiagramRejectsABadVariantBeforeReading | internal/services/spec_diagram_service_test.go | E19 table; store records no read |
| T15 | R15 | unit | TestRenderDiagramRejectsBadOutputPaths | internal/services/spec_diagram_service_test.go | E20 table; spec not read; nothing written |
| T16 | R11, R14 | unit | TestRenderDiagramReadsThePickedSpec | internal/services/spec_diagram_service_test.go | memory store with `spec.yaml`; result path, id, 64-hex hash, source equals golden |
| T17 | R11 | unit | TestRenderDiagramReadsTheNamedVariant | internal/services/spec_diagram_service_test.go | `variants/b/spec.yaml` read through `VariantSpecPath`; spec path in result |
| T18 | R13 | unit | TestRenderDiagramReturnsLoadErrorsUnchanged | internal/services/spec_diagram_service_test.go | E18 exit 3, E23 exit 2, E30, `testutil.UnreadableSpecFileStore` exit 1 |
| T19 | R14 | unit | TestRenderDiagramReturnsHashErrors | internal/services/spec_diagram_service_test.go | a spec that cannot be hashed → `ErrSpecUnhashable` unchanged, exit 2 |
| T20 | R16 | unit | TestRenderDiagramWritesTheOutputFileAtomically | internal/services/spec_diagram_service_test.go | file in the project store; paths; E22 twice gives same bytes; info log line |
| T21 | R16 | unit | TestRenderDiagramReturnsSavingErrorWhenWriteFails | internal/services/spec_diagram_service_test.go | E21 with `testutil.FailingFileStore`; `errors.Is(err, testutil.ErrDiskFull)`; error logged |
| T22 | R18 | unit | TestRenderDiagramWritesNothingElse | internal/services/spec_diagram_service_test.go | without `--out` the stores' file lists are unchanged; with `--out` only the `.mmd` is new |
| T23 | R09 | unit | TestRenderDiagramReturnsInvalidSpecError | internal/services/spec_diagram_service_test.go | a spec with an edge to `ghost` loaded from the store → exit 2 |
| T24 | R19, R22 | unit | TestReportWithDiagramMatchesTheGoldenPage | internal/services/report_render_service_diagram_test.go | `NewTestVerifyReport()` with `SpecHash` set to the spec's hash; equals `report_render_service_diagram_golden.html` |
| T25 | R19 | unit | TestReportDiagramSectionHasSourceAndTwoCaptionedTables | internal/services/report_render_service_diagram_test.go | `pre` with `tabindex`; two captions; `scope="col"` counts; one `h1`; section sits after Cost, before the footer |
| T26 | R20 | unit | TestReportShowsANoteWhenTheSpecHashDiffers | internal/services/report_render_service_diagram_test.go | E24, E25: note text exact; no source; rest of the page equals the page without the section |
| T27 | R20 | unit | TestReportShowsANoteWhenTheSpecCannotBeReadOrDrawn | internal/services/report_render_service_diagram_test.go | E26 and an undrawable spec; warning logged; no error returned |
| T28 | R21 | unit | TestReportWithoutDiagramDependenciesIsUnchanged | internal/services/report_render_service_diagram_test.go | E27: `NewReportRenderService` page and `RenderHTML` page have no `Workflow diagram` and equal S50's golden |
| T29 | R22 | unit | TestReportDiagramTextIsEscapedAndPageStaysSelfContained | internal/services/report_render_service_diagram_test.go | E28 with hostile ids; no `<script`, no `onerror=`; CSP meta equals S50's |
| T30 | R10, R22 | unit | TestReportWithDiagramIsByteIdenticalForTheSameInputs | internal/services/report_render_service_diagram_test.go | E29 |
| T31 | R23, R17 | command | TestDiagramCommandPrintsOnlyTheMermaidSource | internal/cli/diagram_command_test.go | fake service; stdout equals the source exactly; exit 0 |
| T32 | R23, R17 | command | TestDiagramCommandWithOutPrintsWhereItWrote | internal/cli/diagram_command_test.go | exact line with first 12 hash characters; no source; flags passed through |
| T33 | R23, R12, R15 | command | TestDiagramCommandWithEmptyFlagsReachesTheServiceAsGiven | internal/cli/diagram_command_test.go | `--variant ""` and `--out ""` set the `…Given` fields; fake returns `ErrInvalidInput` → exit 2, message once |
| T34 | R23, R13 | command | TestDiagramCommandWithoutASpecExitsNotFound | internal/cli/diagram_command_test.go | exit 3 |
| T35 | R23 | command | TestDiagramCommandRejectsArguments | internal/cli/diagram_command_test.go | `forge diagram x` → Cobra error, service not called |
| T36 | R11, R17, R23 | e2e (handed to wire-wave-12) | TestDiagramPrintsMermaidForThePickedSpec | tests/e2e/wave_12_e2e_test.go (owned by wire-wave-12) | real binary, fixture `.forge/spec.yaml` from `x_posting_valid.yaml`: `forge diagram` exits 0, first line `flowchart TD`, output contains `human gate`, and `.forge/spec.yaml` is byte-identical afterwards |
| T37 | R11, R12, R16 | e2e (handed to wire-wave-12) | TestDiagramOfAVariantCanBeWrittenToAFile | tests/e2e/wave_12_e2e_test.go (owned by wire-wave-12) | fixture `.forge/variants/b/spec.yaml`: `forge diagram --variant b --out diagram.mmd` exits 0 and the file starts with `flowchart TD`; `--variant z` exits 2; a missing variant `c` exits 3 |
| T38 | R19 | e2e (handed to wire-wave-12) | TestReportPageContainsTheWorkflowDiagram | tests/e2e/wave_12_e2e_test.go (owned by wire-wave-12) | fixtures: `.forge/spec.yaml` and a report whose `spec_hash` is that spec's hash: `forge report` exits 0 and the page holds `Workflow diagram` and `flowchart TD`; with another hash the page holds `Diagram not shown` and the command still exits 0 |

## 8. Out of scope
- Drawing a picture (SVG or PNG) or running Mermaid.js: the page has no script (D08). A person pastes the source into a viewer.
- A diagram of the verification ladder, of a run, of a variant diff, or of the n8n or Agent SDK target.
- Edge labels, branch condition text, subgraphs, and the cost projection. The spec has no edge labels (S05 §4.1).
- Any change to S05, S38 or S21 files; the DTO and mapper layers (D13); changing the S50 constructor, interface, golden page or tests.
- Wiring (S85, wave 13). S85 must:
  - build `services.NewSpecDiagramService(specService, repositories.NewVariantRepository(forgeFileStore), projectFileStore, services.NewSecretScanner(), logger)` once and keep it on `App` as `SpecDiagramService`;
  - replace the `services.NewReportRenderService(...)` call that S53 wrote (`specs/S53-wire-wave-6.md:127`) with `services.NewReportRenderServiceWithDiagram(<the same six arguments>, specService, specDiagramService)`, so the verify ladder's page (S61 R03) also gets the section;
  - register `newDiagramCommand(application.SpecDiagramService)` on the root;
  - add the e2e rows T36–T38 to `tests/e2e/wave_12_e2e_test.go`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should the HTML report show a drawn picture of the diagram? | No. The page has no script and a strict CSP, so it shows the Mermaid source and two plain tables (D08). |
| Q02 | Which spec does the report diagram show when the report is older than the current spec? | None: a note is shown instead of a diagram that was not verified (D09). A later spec could keep a copy of the verified spec next to the report. |
| Q03 | Which file extensions may `--out` use? | Only `.mmd` (D12). |
| Q04 | Should the command print a fenced markdown block instead of raw source? | Raw source, so the output can be piped (D12). |
| Q05 | Does a node with a `human` block but a non-human kind get the hexagon shape? | No: kind decides the shape; the gate shows in the label and class (E10). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/... -run 'Diagram|DrawSpec|Mermaid|Report'
go test ./internal/cli/... -run Diagram
go test ./internal/services/... -run 'TestDrawSpecMatchesTheGoldenDiagram|TestReportWithDiagramMatchesTheGoldenPage'
make verify
```

## 11. Research notes
- Generated ids `n1…` instead of spec text: avoids the `end` and `o`/`x` Mermaid traps (`.work/S78/research.md` #1).
- Numeric entity codes for everything outside an allowlist, no `click`, no HTML: keeps Mermaid's default `strict` level safe (`.work/S78/research.md` #2).
- Source plus tables, not a picture, in a script-free page (`.work/S78/research.md` #3).
