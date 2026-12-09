# S52 built: Spec diff, impact analysis and re-verify plan

A pure service with no command. It compares two workflow specs, works out which nodes the change
touches, plans what to verify again, and applies semver bumps. Later specs call it: verify ladder (S54),
version store (S56), update flow (S63) and claim re-checks (S65).

## What was built
- `SpecDiffService` with four methods:
  - `Diff(oldSpec, newSpec)`
  - `Impact(diff, spec)`
  - `PlanReverify(diff, impact)`
  - `NextVersion(currentVersion, bump)`
- `NewSpecDiffService()`. It has no dependencies.
- Two exported helpers: `SpecDiffIsEmpty(diff)` and `ChangeClassOrder()`.
- No command, no wiring. S53 may build the service once in `app.go` (spec §8).

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/spec_diff.go` | `SpecDiff`, `ImpactAnalysis`, `ReverifyPlan` and their parts; the change-class, bump, re-accept, layer-scope and extra-check consts |
| service | `internal/services/spec_diff_service.go` | interface, constructor, the four feature functions (`Diff`, `Impact`, `PlanReverify`, `NextVersion`), each followed by its plumbing helpers |
| service | `internal/services/spec_diff_service_guards.go` | the §4.3 field paths and their classes, the §4.4 class table, strongest bump and re-accept, claim-id parsing, version format and bump checks |
| tests | `internal/services/{spec_diff_service,impact_analysis,reverify_planner}_test.go` | T01–T37 (written by feature-tdd) |

Spec §5 lists `spec_diff_service_fields.go`, `impact_analysis.go`, `reverify_planner.go` and
`reverify_planner_rules.go`. D39 says a feature's service code lives in one service file plus one guards
file, so these were merged into the two files above. Every §4 name and signature is unchanged.

## Rules
- **Diff.** A nil spec counts as an empty spec.
  - A node id found in only one spec is added or removed, so a rename shows as one removal plus one addition.
  - Node fields are compared in §4.3 order, as JSON text. A blank or zero value counts as absent (`""`).
    An empty `human`, `retry`, `on_error`, `in`, `out` or `verify` block counts as missing, and a blank
    `effects` reads as `none`.
  - Order does not matter for `tools`, `data_egress`, `covers`, `secrets` or a schema's `required` list
    (at any depth), or for edges (duplicates are dropped). Order does matter for `rules` and for the lists
    inside `retry` and `verify`.
- **Impact.** A node counts as *changed* when any of these is true:
  - one of its fields changed;
  - it was added;
  - it had an edge from a removed node;
  - it is the `to` end of an added or removed edge, and neither end of that edge was added or removed;
  - its `out.schema` names a changed schema;
  - its `rate_limit` is `research://claims/<id>` for a changed claim.

  *Downstream* means every node reachable from a changed node, along edges or `<node>.out…` input
  bindings. A visited set stops the walk on cycles.
- **PlanReverify.**
  - Each change gives one finding, ordered by class, then node in spec order, then §4.3 path.
  - The version bump and the re-accept rule are the strongest among the classes found.
  - L0, L3 and L4 always run in full. L1 runs on the impacted nodes, plus every llm and agent node when a
    model swap is found. L2 runs on the impacted edges. Either layer is skipped when it has nothing to run.
  - An autonomy change or a new external effect makes every layer run in full.
  - Every non-empty plan has `regression_tests`, `shadow_run` and `canary`. Class-specific checks are added
    once each.
  - `ClaimsToRecheck` takes the caller's claim ids and the ids cited by changed `rate_limit` values. The
    list is sorted and has no repeats.
- **NextVersion.** The input must be `vMAJOR.MINOR.PATCH`: no leading zeros, each part at most 999999,
  and no suffix. Bumps follow semver reset rules. A bad version, a bad bump, or a bump that pushes a part
  past 999999 returns `ErrInvalidInput` (exit 2) with field `version` or `bump`. The version is checked
  before the bump.

## Data on disk
None. The service reads and writes no files.

## How to try it
```bash
go test ./internal/services/... -run 'Diff|Impact|Plan|NextVersion|EveryFieldPath|SpecDiffIsEmpty' -v
```
The worked example in spec §4.5 is T01, T10 and T15. They compare `x_posting_valid.yaml` with
`x_posting_v2_linkedin.yaml`.

## Decisions taken while building
- A finding's detail is `old → new` with plain values: JSON strings lose their quotes, and an absent value
  shows as `(none)`.
- Added and removed node findings carry the detail `kind <kind>, effects <effects>`.
- Impact reasons:
  - a changed field: its path;
  - an added node: `added`;
  - an edge from a removed node: `input from removed node <id>`;
  - a rewired edge: `edge added from <id>` or `edge removed from <id>`;
  - a changed schema: `schema <Name>`;
  - a changed claim: `claim <id>`.
- Removed-node findings and spec-level findings come after the spec's nodes within their class, in the
  order they were made. Claim findings are sorted by id.
- `trigger_fake_clock_tests` is added only for `trigger.cron`, `trigger.every` and `trigger.tz`, as §4.3
  says. `trigger.type` is not included.
- A block that JSON cannot encode (a NaN or infinite verify threshold, possible only in a spec that skipped
  S05 validation) is compared as its `fmt` text, not as absent, so a change next to it is still reported (D01).
