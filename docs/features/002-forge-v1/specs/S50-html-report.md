# S50 · HTML report

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 6 · **Depends on:** S21
- **Requirements covered:** REQ-F10
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.6 (00-prd.md:651-665) defines the verification report as JSON, and PRD §12 (00-prd.md:782) shows the user
being pointed at `.forge/reports/verify-2026-11-27T10-04.html`. REQ-F10 asks for a readable, self-contained HTML page
made from that JSON. S21 defines `models.VerifyReport` and `ReportRepository` (S21 spec §4.1, §4.4), but nothing turns
a report into a page a person can read. The code today has no `internal/assets/` folder and no HTML anywhere
(`.work/S50/findings.md`; 06-context), so this spec adds the page template, a render service and `forge report`
(06-contracts §1 :21, §2 `reports/verify-<…>.html`). The page must fail closed: an `unknown`, `error_infra` or
missing mandatory layer must stand out, never look like a pass (05-architecture §8.1), and report text must be
escaped and redacted (05-architecture §8.2–8.3).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `RenderHTML(report)` is called with a non-nil report THE SYSTEM SHALL execute the embedded template `assets.ReportPageTemplate` with `html/template` over a view built from the report (§4.3) and return the page bytes. |
| R02 | IF the report is nil THEN `RenderHTML` SHALL return `apperrors.ErrInvalidInput{Field: "report"}` (exit 2); IF the template cannot be parsed or executed THEN it SHALL return `ErrRenderingReport` (exit 1) keeping the cause. |
| R03 | THE SYSTEM SHALL write report data into the page only as escaped text through `html/template`: no report value is ever converted to `template.HTML`, `template.URL`, `template.JS`, `template.CSS` or `template.HTMLAttr`, and no report value is placed inside a script, style or URL attribute. |
| R04 | THE SYSTEM SHALL produce a page with no script element and no external resource, carrying `lang="en"`, a UTF-8 charset meta tag, a viewport meta tag and the Content-Security-Policy meta tag `default-src 'none'; style-src 'unsafe-inline'; img-src 'none'; base-uri 'none'; form-action 'none'`. |
| R05 | WHEN the view is built THE SYSTEM SHALL pass every text taken from the report (workflow, spec hash, ids, kinds, metric names and values, failure assertions and messages, notes, run id, window) through `services.RedactText(text, secretScanner)` and then replace every control character except newline and tab, and every bidirectional control character (U+202A–U+202E, U+2066–U+2069), with one space. |
| R06 | THE SYSTEM SHALL show the header: workflow, spec hash, `created_at` in UTC as `2006-01-02 15:04 UTC`, the mandatory layers (or `none recorded`), and the verdict as symbol plus word from §4.4. |
| R07 | WHEN the verdict is not `pass` or `pass_with_warnings` THE SYSTEM SHALL show a banner right under the header with the verdict word and its meaning from §4.4; an unrecognised verdict SHALL be shown as `unknown` with the meaning `the verdict is not recognised; treat it as not passed`. |
| R08 | WHEN `JudgeFellBack` is true THE SYSTEM SHALL show the judge fallback warning of §4.4 before the ladder; WHEN it is false the warning SHALL be absent. |
| R09 | THE SYSTEM SHALL show a "Needs attention" section before the ladder that lists, in layer order L0–L5, every layer, node, edge and criterion whose status (after `NormalizeCheckStatus`) is `fail`, `error_infra` or `unknown`, every simulation failure, and every mandatory layer missing from `Layers`, each with its subject, status and first failure message or note (or `no evidence; unknown is never a pass`); WHEN the list is empty and the verdict is `pass` or `pass_with_warnings` the section SHALL say `Nothing needs attention.`, and for any other verdict it SHALL hold the one item `Verdict <word>: <meaning>`. |
| R10 | THE SYSTEM SHALL show the ladder table with exactly six rows L0–L5 in that order, each with the layer name of §4.4, its status, `yes`/`no` for mandatory, and the summary of §4.4; a layer missing from `Layers` SHALL show status `not run`. |
| R11 | WHEN a layer has nodes, edges, simulation, criteria, notes or a judge–human agreement THE SYSTEM SHALL show a section for that layer with a node table (id, kind, status, metrics sorted by name as `name: value`, failures), an edge table (from → to, status, failures), the simulation facts (run id, window, ledger metrics sorted by name, failures), a criteria table (id, status, note), the notes in order, and the agreement with two decimals (or `not measured` when nil). |
| R12 | THE SYSTEM SHALL show every status as a symbol (marked `aria-hidden="true"`) followed by its word, so status never depends on colour alone; an unrecognised status SHALL be shown as `unknown`. |
| R13 | THE SYSTEM SHALL give every table a caption and `th` header cells with `scope="col"` (and `scope="row"` for the first cell of each body row), use one `h1` and `h2`/`h3` in order, and use the fixed palette of §4.4 (text contrast at least 4.5:1). |
| R14 | THE SYSTEM SHALL show the costs as `$<build_usd, 2 decimals>` for the build and `$<projected_run_usd_month, 2 decimals> / month` for the projected run cost. |
| R15 | WHEN the same report is rendered twice THE SYSTEM SHALL return byte-identical pages; the page SHALL hold no time other than the report's `created_at`. |
| R16 | WHEN `RenderReportFile` is called with no report file THE SYSTEM SHALL load the latest report with the Forge-store `ReportRepository.FindLatestReport()`; IF there is none (`fs.ErrNotExist`) THEN it SHALL return `apperrors.ErrReportNotFound{Directory: "reports"}` (exit 3). |
| R17 | WHEN a report file is given THE SYSTEM SHALL load it with the project-store `ReportRepository.FindReport(path)`; IF it does not exist THEN it SHALL return `apperrors.ErrReportNotFound{Directory: <path>}` (exit 3). |
| R18 | IF loading returns `*apperrors.ErrUnsupportedReportVersion` THEN THE SYSTEM SHALL return it unchanged (exit 1); IF loading fails otherwise THEN it SHALL return `apperrors.ErrLoadingReport{Path, Err}` (exit 1). |
| R19 | IF a given report or output path (`ReportFileGiven` / `OutputFileGiven` true) is blank, absolute, contains a `..` element, or (report) does not end in `.json` or (output) does not end in `.html`, THEN THE SYSTEM SHALL return `apperrors.ErrInvalidInput{Field: "file"}` or `{Field: "out"}` (exit 2) before anything is read. |
| R20 | WHEN the page is rendered THE SYSTEM SHALL write it with one atomic `WriteFile`: to the `--out` path in the project store when given; else, for a given report file, to the same path with `.json` replaced by `.html` in the project store; else to `reports/verify-<created_at UTC 2006-01-02T15-04>.html` in the Forge store. An existing page at that path SHALL be replaced. |
| R21 | IF writing the page fails THEN THE SYSTEM SHALL log the error and return `ErrSavingReportPage{Path, Err}` (exit 1); WHEN it succeeds THE SYSTEM SHALL log one info line with the path and verdict, and return `RenderedReportFile` with the path, the display path (`filepath.Join(store.RootDirectory(), path)`) and the verdict. |
| R22 | WHEN the user runs `forge report [--file <report.json>] [--out <file.html>]` THE SYSTEM SHALL call `RenderReportFile` once with the flag values and print `Report written to <display path> (verdict: <verdict>).` to `command.OutOrStdout()`; errors SHALL be returned for `cli.Execute` to print once with their exit code. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Rendering uses only `html/template` with contextual escaping; report data never becomes a trusted content type. | research.md #1 (pkg.go.dev/html/template); 05-architecture §8.2 (untrusted text is data) |
| D02 | The page has no JavaScript and carries a restrictive CSP meta tag, so even an escaping bug cannot load or run anything. | research.md #3; REQ-F10 ("self-contained") |
| D03 | Tables use captions and scoped header cells; status is a word plus a symbol, never colour alone; `lang="en"`, ordered headings, contrast ≥ 4.5:1. Dark mode is not built. | research.md #2 (W3C WAI tables), #4 (WCAG contrast) |
| D04 | The template has no `FuncMap` and no logic beyond `if`/`range`; every word, symbol, number format and sort is done in Go in a view struct, so the template stays simple and tests read the view. | `.claude/rules/simple-code.md` (obvious over clever); 05-architecture §2 (logic out of assets) |
| D05 | Problems are listed first ("Needs attention") and a non-passing verdict gets a banner, so `unknown`, `error_infra` and missing mandatory layers are prominent. | 05-architecture §8.1 (fail closed); PRD §10.4 ("Unknown is never counted as a pass"); SPEC-NOTES S50 ("blocked/unknown prominent") |
| D06 | The judge fallback flag is shown as a warning above the ladder. | 03-answers.json Q03 / decisions.md D03 (`fell_back: true` recorded in every result and report); 05-architecture §5 |
| D07 | Every report string is redacted with S13's `RedactText` (an earlier-wave contract) and stripped of control and bidi characters before rendering. | 05-architecture §8.3; 06-contracts §5 S13; S19 R15 (same character rule) |
| D08 | Without flags the page goes next to the reports in the Forge store, named from `created_at` (06-contracts §2 `reports/verify-<…>.html`); `--file` and `--out` are paths in the project store (the folder the user works in). | 06-contracts §1 :21, §2; 06-contracts §5 S02 (`ProjectFileStore`, root `FORGE_PROJECT_DIR`) |
| D09 | A second `ReportRepository` built on the project store reads `--file`, because S21's `FindReport(relativePath)` works on any store. | S21 spec R20 (`FindReport`), §4.4 `NewReportRepository(fileStore)` |
| D10 | The page is written through `FileStore.WriteFile` by the service, because no repository file is in the Owns cell; the write is atomic. | 08-workflow.md:73 Owns; precedent 06-contracts §5 S34 (`CompileTarget` writes through a `FileStore`); `internal/storage/local_file_store.go:39` |
| D11 | Errors S21 does not have (`ErrRenderingReport`, `ErrSavingReportPage`) live in `internal/apperrors/report_render_errors.go`, a new file allowed outside the Owns cell because typed errors live only in `apperrors`. | decisions.md D16; 06-contracts.md §3 (one `<domain>_errors.go` per domain); REFINEMENTS S50 (move to apperrors); `internal/apperrors/error_interfaces.go:10-16` |
| D12 | The golden page lives at `internal/services/report_render_service_golden.html` and is rewritten only when `FORGE_UPDATE_GOLDEN=1` is set for the test run. | 08-workflow.md:73 Owns (`report_render_service*`); `.claude/rules/testing.md` (golden tests) |
| D13 | No request struct: the two optional paths are checked by a service guard. | 08-workflow.md:73 Owns (no requests file); S37 D16 (same precedent) |

## 4. Contracts
Refines 06-contracts §5 `ReportRenderService · RenderHTML(report) ([]byte, error)` (adds `RenderReportFile`) and §1
`forge report`. Uses S21's `models.VerifyReport`, `models.CheckStatus` constants, `Verdict…` and `Layer…` constants,
`services.NormalizeCheckStatus`, `repositories.ReportRepository` and `apperrors.ErrReportNotFound`,
`ErrLoadingReport`, `ErrUnsupportedReportVersion` (S21 spec §4.1–§4.5) without changing them.

### 4.1 Assets — `internal/assets/report_assets.go`, `internal/assets/report/report.html.tmpl`
```go
package assets

// ReportPageTemplate is the html/template source of the verification report page.
//go:embed report/report.html.tmpl
var ReportPageTemplate string
```
The template file holds the whole page: doctype, `html lang="en"`, head (charset, viewport, CSP meta of R04, the
title element `Forge verification report · {{.Workflow}}`, one inline style block written by hand), and a `main`
with the sections of §4.4 in order. It uses only `{{.Field}}`, `{{if}}`, `{{range}}`, `{{else}}` and `{{end}}`.

### 4.2 Service — `internal/services/report_render_service.go`, `report_render_service_guards.go`, `report_render_service_view.go`; errors in `internal/apperrors/report_render_errors.go`
```go
// ReportRenderService turns a verification report into a self-contained HTML page.
type ReportRenderService interface {
    RenderHTML(report *models.VerifyReport) ([]byte, error)
    RenderReportFile(options ReportRenderOptions) (RenderedReportFile, error)
}

// ReportRenderOptions are the optional paths of `forge report`.
type ReportRenderOptions struct {
    ReportFile      string // project-store path of a report JSON
    ReportFileGiven bool   // --file was on the command line (even empty)
    OutputFile      string // project-store path of the page
    OutputFileGiven bool   // --out was on the command line (even empty)
}

// RenderedReportFile says where the page was written.
type RenderedReportFile struct {
    OutputPath  string // store-relative
    DisplayPath string // filepath.Join(store.RootDirectory(), OutputPath)
    Verdict     string // the report verdict as stored (redacted)
}

func NewReportRenderService(
    forgeReportRepository repositories.ReportRepository,   // on the Forge store
    projectReportRepository repositories.ReportRepository, // on the project store
    forgeFileStore storage.FileStore,
    projectFileStore storage.FileStore,
    secretScanner SecretScanner, // nil → NewSecretScanner() inside RedactText
    logger *slog.Logger,
) ReportRenderService

const (
    reportPageDirectory       = "reports"
    reportPageTimestampLayout = "2006-01-02T15-04"
    reportHeaderTimeLayout    = "2006-01-02 15:04 UTC"
    reportPageExtension       = ".html"
    reportFileExtension       = ".json"
    updateGoldenEnvironment   = "FORGE_UPDATE_GOLDEN" // read by the test only
)
```
Errors (`internal/apperrors/report_render_errors.go`, D16, shape of `internal/apperrors/project_errors.go`, each with `NewErrXxx`,
`Error`, `Unwrap`, `ExitCode`, `ErrorCode`):

| error | fields | exit | code | message |
|---|---|---|---|---|
| `ErrRenderingReport` | `Err error` | 1 | `report_render_failed` | `could not render the verification report page: %v` |
| `ErrSavingReportPage` | `Path string; Err error` | 1 | `report_page_save_failed` | `could not save the report page %s: %v` |

### 4.3 View (`report_render_service_view.go`, unexported, built by `buildReportPageView(report) reportPageView`)
```go
type statusView struct { Symbol, Word, ClassName string } // ClassName from a fixed list only
type reportPageView struct {
    Workflow, SpecHash, CreatedAt, MandatoryLayers string
    Verdict          statusView
    VerdictMeaning   string // "" for pass and pass_with_warnings
    ShowBanner       bool
    JudgeFellBack    bool
    Attention        []attentionItemView
    Ladder           []ladderRowView  // always 6
    LayerSections    []layerSectionView // only layers with details
    BuildCost, MonthlyCost string
}
type attentionItemView struct { Subject string; Status statusView; Message string }
type ladderRowView struct { LayerID, Name string; Status statusView; Mandatory, Summary string }
type layerSectionView struct {
    LayerID, Name string
    Nodes      []nodeRowView      // ID, Kind, Status, Metrics []string, Failures []string
    Edges      []edgeRowView      // From, To, Status, Failures []string
    Simulation *simulationView    // RunID, Window, Ledger []string, Failures []string
    Criteria   []criterionRowView // ID, Status, Note
    Notes      []string
    Agreement  string             // "0.88" | "not measured" | "" when the layer is not L4
}
```
A failure is shown as `<assertion>: <message>` (`<message>` alone when the assertion is blank); a node id on a
failure adds ` (node <id>)`.

### 4.4 Words, symbols and page sections
| status | symbol | word | class |
|---|---|---|---|
| `pass` | ✔ | pass | `status-pass` |
| `warn` | ⚠ | warn | `status-warn` |
| `fail` | ✖ | fail | `status-fail` |
| `error_infra` | ⛔ | infra error | `status-error` |
| `unknown` (and any unrecognised value) | ? | unknown | `status-unknown` |
| `skipped` | – | skipped | `status-skipped` |
| layer missing | – | not run | `status-unknown` when mandatory, else `status-skipped` |

| verdict | symbol + word | banner meaning |
|---|---|---|
| `pass` | ✔ pass | — |
| `pass_with_warnings` | ⚠ pass with warnings | — |
| `fail` | ✖ fail | `a check failed; see Needs attention` |
| `blocked` | ⛔ blocked | `a mandatory layer is unknown, missing or skipped; a human must look` |
| `error` | ⛔ error | `an infrastructure error stopped a mandatory layer; retry` |
| anything else | ? unknown | `the verdict is not recognised; treat it as not passed` |

| layer | name | ladder summary |
|---|---|---|
| L0 | Spec lint | `<rules> rules` |
| L1 | Node tests and evals | `<passing>/<total> nodes pass` |
| L2 | Edges | `<passing>/<total> edges pass` |
| L3 | Simulation | `window <sim_window>` plus ` · run <run_id>` when set |
| L4 | Intent conformance | `<passing>/<total> criteria pass` plus ` · judge–human agreement <0.00>` when set |
| L5 | Production canary | `<n> notes` (`""` when none) |

Judge fallback warning text: `The codex judge was not available, so the core model judged this report (fell_back:
true). Judge scores may be less independent; check them by hand.`

Page sections, in order: header (h1 `Verification report: <workflow>`, facts list) · banner (R07) · judge fallback
warning (R08) · h2 `Needs attention` · h2 `Verification ladder` (table) · one h2 per layer section `<id> · <name>`
with h3 tables · h2 `Cost` · footer `Made by forge report from the report JSON. This page runs no scripts.`

Palette (inline CSS, light only): text `#1a1a1a` on `#ffffff`; pass `#0b6b2f` on `#e7f5ec`; warn `#7a4a00` on
`#fff4d6`; fail `#9b1c1c` on `#fde8e8`; error and unknown `#5b1f7a` on `#f3e8fb`; skipped `#3d3d3d` on `#efefef`
(every pair ≥ 4.5:1). `overflow-wrap: anywhere` on table cells; `@media print` keeps colours.

### 4.5 Command — `internal/cli/report_command.go`
```go
// newReportCommand builds `forge report`. The wiring spec registers it.
func newReportCommand(reportRenderService services.ReportRenderService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge report` | none (`cobra.NoArgs`) | `--file <report.json>` (project store), `--out <file.html>` (project store) | `Report written to <display path> (verdict: <verdict>).` | 0 · 1 (load, unsupported version, render, save) · 2 (bad path) · 3 (no report, file missing) |

A flag that is given empty (`--file ""`) counts as given and fails R19: the command sets `ReportFileGiven` / `OutputFileGiven` from `Flags().Changed`, and the service guard checks every given path.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/assets/report/report.html.tmpl | new | asset | the page template (§4.1, §4.4) | — |
| 2 | internal/assets/report_assets.go | new | asset | `//go:embed` `ReportPageTemplate` | S02's `internal/assets/assets.go`; S14 `recipe_assets.go` |
| 3 | internal/apperrors/report_render_errors.go | new | errors | `ErrRenderingReport`, `ErrSavingReportPage` | internal/apperrors/project_errors.go |
| 4 | internal/services/report_render_service_view.go | new | service | `buildReportPageView` and helpers (status words, summaries, attention list, cleaning text), each ≤ 40 lines | internal/services/project_service.go (style) |
| 5 | internal/services/report_render_service_guards.go | new | service | path checks (R19) | internal/services/project_service_guards.go |
| 6 | internal/services/report_render_service.go | new | service | `RenderHTML`, `RenderReportFile`, logging | internal/services/project_service.go |
| 7 | internal/services/report_render_service_fakes_test.go | new | test | fake `ReportRepository` (latest/find results and errors), fake `SecretScanner` | — |
| 8 | internal/services/report_render_service_test.go | new | test | T01–T22 | internal/services/project_service_test.go |
| 9 | internal/services/report_render_service_golden.html | new | test data | golden page of `testutil.NewTestVerifyReport()` | — |
| 10 | internal/cli/report_command.go | new | cli | §4.5 | internal/cli/init_command.go |
| 11 | internal/cli/report_command_test.go | new | test | T23–T26 via `runCommandForTest` | internal/cli/cli_test.go |
| 12 | docs/features/002-forge-v1/built/S50-html-report.md | new | docs | what was built, tests, deviations | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | report with no layers, verdict `blocked`, no mandatory layers | header says `none recorded`; banner `blocked`; ladder six `not run` rows; attention holds the one item `Verdict blocked: <meaning>`; page renders |
| E02 | `L3` mandatory but missing | attention item `L3 Simulation did not run (mandatory)` with `? unknown`; ladder row `not run` with `status-unknown` |
| E03 | `L1` node `draft` status `unknown`, no failures | attention item `L1 node draft` · `? unknown` · `no evidence; unknown is never a pass` |
| E04 | node status `"weird"` | shown `? unknown` and listed in attention |
| E05 | verdict `"shipped"` | `? unknown` and the unknown banner |
| E06 | `Simulation` nil, `JudgeHumanAgreement` nil, no criteria | no simulation block; L4 agreement `not measured` only when the L4 section exists |
| E07 | workflow `<script>alert(1)</script>`, node id `"><img src=x onerror=alert(1)>`, metric value `javascript:alert(1)`, note `</style><script>` | all escaped (`&lt;script&gt;` …); page has no `<script` and no `onerror=` attribute; CSP present |
| E08 | note holds a secret the scanner finds | `[REDACTED]` in the page; secret absent |
| E09 | message with `\x1b[31m` and U+202E | each replaced by one space |
| E10 | unicode workflow name `café-posts` | kept as UTF-8 |
| E11 | 10 000-character failure message | shown whole; cell wraps |
| E12 | same report rendered twice | identical bytes |
| E13 | metrics `{"z":"1","a":"2"}` | shown `a: 2` then `z: 1` |
| E14 | `--file /etc/x.json`, `--file ../x.json`, `--file r.txt`, `--out a/../../b.html`, `--out page.htm`, `--file ""` | `ErrInvalidInput` field `file` / `out`, exit 2; nothing read |
| E15 | no reports at all | `ErrReportNotFound` (`reports`), exit 3 |
| E16 | `--file missing.json` | `ErrReportNotFound` naming the path, exit 3 |
| E17 | report `schema_version` 2 | `ErrUnsupportedReportVersion` unchanged, exit 1 |
| E18 | report file is `{bad` | `ErrLoadingReport` with path, exit 1 |
| E19 | disk full on write | `ErrSavingReportPage` exit 1, cause kept, error logged, no partial file (atomic write) |
| E20 | two reports in the same minute (`verify-…-2.json` latest) | page name from `created_at` minute; the older page of that minute is replaced (latest wins) |
| E21 | report created at 23:30 in UTC−5 machine zone | header and file name use UTC |
| E22 | `--file .forge/reports/verify-2026-11-28T09-00.json` | page written to `.forge/reports/verify-2026-11-28T09-00.html` in the project store |
| E23 | build cost 0, projected 3.1 | `$0.00`, `$3.10 / month` |

Rule behind E01: `Nothing needs attention.` is shown only when the list is empty and the verdict is `pass` or
`pass_with_warnings`; for any other verdict an empty list gets the item `Verdict <word>: <meaning>`, so the section is
never empty for a non-passing report.

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestReportPageTemplateParses | internal/services/report_render_service_test.go | `assets.ReportPageTemplate` parses with `html/template`; no `FuncMap` needed |
| T02 | R01, R15 | unit | TestRenderHTMLMatchesTheGoldenPage | internal/services/report_render_service_test.go | `testutil.NewTestVerifyReport()` page equals `report_render_service_golden.html`; rewritten only with `FORGE_UPDATE_GOLDEN=1` |
| T03 | R15 | unit | TestRenderHTMLIsByteIdenticalForTheSameReport | internal/services/report_render_service_test.go | E12; E21 (machine zone set to `America/New_York` with `t.Setenv("TZ", …)`; header still UTC) |
| T04 | R02 | unit | TestRenderHTMLWithNilReportReturnsInvalidInput | internal/services/report_render_service_test.go | field `report`, exit 2 |
| T05 | R03, R04 | unit | TestRenderHTMLEscapesInjectedReportText | internal/services/report_render_service_test.go | table E07: escaped forms present; no `<script`, no `onerror=`, no `javascript:` inside an attribute |
| T06 | R04 | unit | TestRenderHTMLIsSelfContainedWithAStrictPolicy | internal/services/report_render_service_test.go | CSP meta exact text; `lang="en"`; charset; no `src=`, `href=http`, `<link`, `<script` |
| T07 | R05 | unit | TestRenderHTMLRedactsSecretsAndStripsControlCharacters | internal/services/report_render_service_test.go | E08 fake scanner; E09; E10 UTF-8 kept |
| T08 | R06, R14 | unit | TestBuildReportPageViewFormatsHeaderAndCosts | internal/services/report_render_service_test.go | created time, mandatory list / `none recorded`, E23 costs |
| T09 | R07 | unit | TestBuildReportPageViewShowsABannerForNonPassingVerdicts | internal/services/report_render_service_test.go | table: pass/pass_with_warnings no banner; fail, blocked, error, E05 meanings |
| T10 | R08 | unit | TestRenderHTMLShowsJudgeFallbackWarningOnlyWhenFellBack | internal/services/report_render_service_test.go | true → warning text; false → absent |
| T11 | R09 | unit | TestBuildReportPageViewListsEverythingThatNeedsAttention | internal/services/report_render_service_test.go | E02, E03, E04, simulation failures, criteria; order L0–L5; warn not listed; E01 verdict item; pass → `Nothing needs attention.` |
| T12 | R10 | unit | TestBuildReportPageViewAlwaysHasSixLadderRows | internal/services/report_render_service_test.go | E01 six `not run`; mandatory missing → `status-unknown`; summaries of §4.4 |
| T13 | R11 | unit | TestBuildReportPageViewBuildsLayerSections | internal/services/report_render_service_test.go | node/edge/simulation/criteria/notes; E13 sorted metrics; E06 nil handling; failure text form |
| T14 | R12 | unit | TestStatusViewGivesASymbolAndWordForEveryStatus | internal/services/report_render_service_test.go | table of §4.4 rows incl. unrecognised; symbol span has `aria-hidden="true"` in the page |
| T15 | R13 | unit | TestRenderHTMLTablesHaveCaptionsAndScopedHeaders | internal/services/report_render_service_test.go | every `<table` has a `<caption`; `scope="col"` count equals header count; one `<h1` |
| T16 | R16, R20, R21 | unit | TestRenderReportFileWritesTheLatestReportNextToTheReports | internal/services/report_render_service_test.go | memory Forge store gets `reports/verify-2026-11-28T09-00.html`; result paths and verdict; info log line |
| T17 | R17, R20 | unit | TestRenderReportFileWritesAGivenReportAsASiblingPage | internal/services/report_render_service_test.go | E22 in the project store |
| T18 | R20 | unit | TestRenderReportFileWritesToTheOutPath | internal/services/report_render_service_test.go | `--out` with and without `--file`; existing page replaced |
| T19 | R19 | unit | TestRenderReportFileRejectsBadPaths | internal/services/report_render_service_test.go | table E14; fake repositories record no call |
| T20 | R16, R17 | unit | TestRenderReportFileWithoutAReportReturnsNotFound | internal/services/report_render_service_test.go | E15, E16 exit 3 |
| T21 | R18 | unit | TestRenderReportFileMapsLoadErrors | internal/services/report_render_service_test.go | E17 unchanged; E18 `ErrLoadingReport` with path, exit 1 |
| T22 | R21 | unit | TestRenderReportFileReturnsSavingErrorWhenWriteFails | internal/services/report_render_service_test.go | E19 with `testutil.FailingFileStore`; `errors.Is(err, testutil.ErrDiskFull)`; error logged |
| T23 | R22 | command | TestReportCommandPrintsWhereThePageWasWritten | internal/cli/report_command_test.go | fake service; exact line; exit 0; flags passed through |
| T24 | R22, R19 | command | TestReportCommandWithEmptyFileFlagExitsWithInvalidInput | internal/cli/report_command_test.go | `--file ""` reaches the service with `ReportFileGiven` true; fake returns `ErrInvalidInput` → exit 2, message once |
| T25 | R22, R16 | command | TestReportCommandWithoutReportsExitsNotFound | internal/cli/report_command_test.go | exit 3 |
| T26 | R22 | command | TestReportCommandRejectsArguments | internal/cli/report_command_test.go | `forge report x` → Cobra error, service not called |
| T27 | R16, R20, R22 | e2e (handed to wire-wave-6) | TestReportWritesAnHTMLPageForTheLatestReport | tests/e2e/wave_06_e2e_test.go (owned by wire-wave-6) | real binary, fixture `.forge/reports/verify-2026-11-28T09-00.json`: `forge report` exits 0 and `.forge/reports/verify-2026-11-28T09-00.html` starts with `<!DOCTYPE html>` |
| T28 | R16 | e2e (handed to wire-wave-6) | TestReportWithoutAnyReportExitsNotFound | tests/e2e/wave_06_e2e_test.go (owned by wire-wave-6) | empty project: exit 3, message names `reports` |

## 8. Out of scope
- Making or saving the JSON report, the verdict and the ladder run (S54); the report model and its repository (S21).
- Opening a browser, serving the page, dark mode, charts, JavaScript, or linking evidence files.
- Showing the traceability matrix and acceptance labels in the page (their files are S47/S49's; the report's L4
  criteria are shown).
- Wiring (wire-wave-6, S53): build `repositories.NewReportRepository(projectFileStore)` as the project-store
  report repository next to the Forge-store one, then `NewReportRenderService(forgeReportRepository,
  projectReportRepository, forgeFileStore, projectFileStore, services.NewSecretScanner(), logger)`; register
  `newReportCommand(reportRenderService)`; add e2e rows T27–T28. S54 may call `RenderHTML` after it saves a report.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Are `--file` / `--out` relative to the project folder or to `.forge`? | Project store (D08); `.forge/...` paths work through it. |
| Q02 | Same-minute reports share one page name. Should the page take the `-2` suffix? | No; the page is named from `created_at`, so the latest report of the minute replaces the page (E20). |
| Q03 | Should `forge verify` write the page itself? | Not here; S54 may call `RenderHTML` (§8). |
| Q04 | Should the S50-only errors move to `apperrors`? | Yes, resolved in review: `internal/apperrors/report_render_errors.go` (D11, decisions.md D16). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/... ./internal/cli/... -run 'Report'
FORGE_UPDATE_GOLDEN=1 go test ./internal/services/ -run TestRenderHTMLMatchesTheGoldenPage   # only when the page changes on purpose
make test
make verify
```

## 11. Research notes
- Contextual escaping only, no trusted content types (see `.work/S50/research.md` #1).
- Captions, scoped headers, words plus symbols (see `.work/S50/research.md` #2, #4).
- No scripts plus a strict CSP meta tag (see `.work/S50/research.md` #3).
