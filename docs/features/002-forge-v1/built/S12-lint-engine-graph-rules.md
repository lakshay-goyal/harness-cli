# S12 · Lint engine and graph rules: what was built

Spec: `specs/S12-lint-engine-graph-rules.md` · tests: `specs/S12-lint-engine-graph-rules.tests.md` · built by `feature-execute` on 2026-12-09.

S12 adds the L0 lint engine (a service that runs a list of rules and returns one sorted report), the two graph
rules L0-01 (`dag-acyclic-and-reachable`) and L0-02 (`inputs-bound-and-types-match`), and the `forge lint` command.
The command is **not registered yet**: wire-wave-2 (S20) builds `services.NewSpecLintService(specRepository,
intentRepository, researchRepository, []lintrules.Rule{lintrules.NewDAGRule(), lintrules.NewBindingsRule()}, time.Now, logger)`
on the `.forge` store in `internal/app/app.go`, registers `newLintCommand(application.SpecLintService)` in
`internal/cli/root_command.go`, and adds the e2e rows T30–T32 (spec §8).

## Command
| command | output | exit codes |
|---|---|---|
| `forge lint [--file <path>] [--json]` | `Lint <path>: PASS\|FAIL · N errors · N warnings · N rules`, then one `<severity> <rule_id> <path>: <message>` line per finding; or `dtos.LintReportDTO` as indented JSON with `--json` | 0 passed · 6 error findings (report printed first) · 2 bad `--file`, malformed spec or intent, or a positional argument · 3 no spec · 1 load failure or misconfigured rules |

`--file` defaults to `spec.yaml` and is relative to the forge folder (`FORGE_DIR`). When no rule ran (exit 1, 2, 3)
stdout is empty and only the `Error: …` line is printed on stderr.

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/lint.go` | `LintFinding{RuleID, Severity, NodeID, Path, Message}`, `LintReport{SpecPath, Findings, RulesRun, Passed}`, `LintSeverityError`/`LintSeverityWarning` |
| errors | `internal/apperrors/lint_errors.go` | `ErrLintFailed` (6), `ErrLintSpecNotFound` (3), `ErrLintInputMalformed` (2), `ErrLoadingLintInput` (1), `ErrLintRulesMisconfigured` (1) |
| rules | `internal/services/lintrules/rule.go` | `LintInput`, `Rule`, `DisplayName`, small shared helpers |
| rules | `internal/services/lintrules/rule_graph.go` | `specGraph`, `buildSpecGraph` (valid edges only, deduplicated, sorted), `reachableFrom` (breadth-first) |
| rules | `internal/services/lintrules/dag_rule.go` | L0-01: structure → triggers → entry nodes and reachability → cycles |
| rules | `internal/services/lintrules/bindings_rule.go` | L0-02: `checkBinding`, `checkBoundSchema`, `walkSchemaFields` |
| service | `internal/services/spec_lint_service.go` | `SpecLintService`, `NewSpecLintService`, the `LintSpec` feature function, then `loadLintInput`, `loadSpecForLint`, `loadIntentForLint`, `loadClaimsForLint`, `classifyLintLoadError`, `runLintRules`, `normaliseLintFinding`, `sortLintFindings`, `countLintErrors` |
| service | `internal/services/spec_lint_service_guards.go` | `guardLintRulesConfigured`, `guardLintSpecPath`, `guardLintSpecExists` |
| dto | `internal/dtos/lint_dto.go` | `LintReportDTO`, `LintFindingDTO` |
| mapper | `internal/mappers/lint_mapper.go` | `ToLintReportDTO` (counts errors and warnings; findings never nil) |
| cli | `internal/cli/lint_command.go` | `newLintCommand`, `requireNoLintArguments`, `printLintReportText`, `printLintReportJSON` |

Spec §5 lists `spec_lint_service_inputs.go` and `spec_lint_service_report.go`. Following the beginner-first rule (D39),
that code sits below `LintSpec` in `spec_lint_service.go`, in the order `LintSpec` calls it. Every name, signature and
behaviour is the same as the spec.

## Rules
- `LintSpec` steps: rules guard → path guard → spec exists → load spec, intent, claims → run rules in id order → sort →
  report → log → `ErrLintFailed` when any finding is an error. The report is returned with `ErrLintFailed`.
- Zero rules, a nil rule, or a rule id given twice is `ErrLintRulesMisconfigured` (exit 1) and an empty report.
- `--file` is refused (exit 2, nothing read) when blank, absolute, holding a `..` segment, or holding a control character
  (NUL included). A valid path is cleaned (`./variants/a/spec.yaml` → `variants/a/spec.yaml`) and must then end in
  `.yaml` or `.yml`, so `.` or a folder such as `variants/a` is a bad `--file` (exit 2), not a failed read (review F03).
- Load errors: an error with its own exit code passes through unchanged (for example `ErrResearchFileCorrupt`);
  `*SpecDecodeError` / `*IntentDecodeError` become `ErrLintInputMalformed` (exit 2); anything else, and a nil spec,
  becomes `ErrLoadingLintInput` (exit 1). A missing intent gives `Intent` nil; missing claims give an empty list.
- Findings are normalised (an unknown severity becomes `error`; a blank rule id gets the rule's id) and sorted by rule id,
  node id, path and message. Warnings never fail.
- L0-01: no nodes; blank or duplicate ids; edges with a blank or unknown end (then ignored); no top-level trigger;
  more than one `trigger` node; a fed `trigger` node; no entry node; isolated nodes (in specs of 2+ nodes); unreachable
  nodes; one error naming the nodes on cycles that skip every `map` node (map nodes removed, Kahn's removal, then a
  peel pass so nodes only downstream of a cycle are not blamed).
- L0-02, per input in name order, one finding at most: not bound; wrong shape; unknown producer (`trigger.out…` too);
  its own output; producer not upstream; no output schema; schema not in `schemas`; a step into an array or a
  non-object; an unknown field; no declared type (errors); an optional field on the path (warning).
- L0-02's binding pattern is `lintrules.InputBindingPatternText`; a test in package `services` checks that it equals
  S05's W21 `bindingPattern`, so `forge lint` and `forge spec validate` cannot drift apart (review F06).
- Spec text in messages, and the input name in a finding's path, goes through `DisplayName`: plain when it uses only
  `[A-Za-z0-9_.-]`, otherwise Go-quoted.

## Data on disk
Lint only reads, all relative to the `.forge` store: the spec (`spec.yaml` or `--file`), `intent.yaml`,
`research/claims.jsonl`. It writes nothing.

## How to try it
Until S20 wires the command, run the tests:
```bash
go test ./internal/services/lintrules/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -count=50 -run 'TestGraphRulesReturnTheSameFindingsEveryRun' ./internal/services/lintrules/...
```
After S20: copy `internal/testutil/testdata/specs/lint_l0_01_unreachable.yaml` to `.forge/spec.yaml` and run
`forge lint` (exit 6, the §4 text example) or `forge lint --json`.

## Check results
Manifest rows: 35 of 35 owned rows green (T01–T29, T33–T38); T30–T32 are e2e rows handed to wire-wave-2 (S20).
`make verify`: exit 0. fmt-check, vet, build, test, test-race, e2e and cover (89.0%) passed. The TypeScript and Python
suites print NOT RUN (no tests yet). `lint` is NOT RUN (golangci-lint is not installed).
