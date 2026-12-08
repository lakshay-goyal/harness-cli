# S01 test manifest · Foundation docs and ADRs

Docs-only spec: every row is a shell doc check (spec §10). No Go test files exist for S01. Each check was run on today's docs (before any doc change).

| row | requirement | test name | file | status now |
|---|---|---|---|---|
| T01 | R09 | CheckExitCodeTableMatchesContracts (`dc01`) | `docs/architecture/errors-and-validation.md` | red: 11 `MISSING exit code row` lines (no row of codes 0-10 matches the 06-contracts §3 shape) |
| T02 | R01, R02 | CheckEachAdrExistsWithTemplateHeadingsAndIsIndexed (`dc02`) | `docs/decisions/0003…0007-*.md`, `docs/decisions/README.md` | red: 12 MISSING (ADR files 0003-0007 absent; ADR 0005 terms absent) |
| T03 | R03 | CheckRepoMapListsEveryNewPackageHome (`dc03`) | `AGENTS.md` | red: 8 MISSING repo-map rows |
| T04 | R04, R05 | CheckAgentsNamesYamlAdrGoroutineAdrAndWireWaveRule (`dc04`) | `AGENTS.md` | red: 9 MISSING strings |
| T05 | R05, R06 | CheckGoLayersHasNewPackageRowsAndWireWaveRule (`dc05`) | `.claude/rules/go-layers.md` | red: 7 MISSING |
| T06 | R07 | CheckTestingRuleCoversCommandTestsToolchainsAndHandOff (`dc06`) | `.claude/rules/testing.md` | red: 7 MISSING |
| T07 | R08 | CheckGlossaryDefinesEachTermExactlyOnce (`dc07`) | `docs/glossary.md` | red: 24 MISSING (only Phase and Gate exist; 24 terms with 0 rows) |
| T08 | R10 | CheckPolyglotPageNamesEveryMethodAndErrorCode (`dc08`) | `docs/architecture/polyglot-sidecars.md` | red: 15 MISSING (file does not exist) |
| T09 | R11 | CheckTestingStrategyDescribesSidecarAndRuntimeSuites (`dc09`) | `docs/testing/testing-strategy.md` | red: 8 MISSING |
| T10 | R12, R13 | CheckOverviewAndNamingCoverSeamsEnvAndFileShapes (`dc10`) | `docs/architecture/overview.md`, `docs/architecture/naming.md` | red: 30 MISSING |
| T11 | R14 | CheckOwnedDocsHaveNoTodoMarkers (`dc11`) | all owned docs | green-before: guards the absence of unfinished-work markers, which holds in today's docs; it must stay green |
| T12 | R14 | CheckEveryRelativeLinkResolves (`dc12`) | all owned docs | red: 2 MISSING (ADR glob and `polyglot-sidecars.md` do not exist; see decision below) |
| T13 | R15 | VerifyStillPassesAfterDocsChange (`make verify`) | none | green-before: `make verify` passes on today's repo (lint prints NOT RUN, not passed); it guards that the docs change breaks nothing |

## How to run

Run from the repo root (`/Users/lakshay/Desktop/harness_cli/.worktrees/002-S01` or the merged repo). The block below holds the spec §10 checks as functions `dc01`…`dc12`, plus a driver that runs each one and prints `RED (<n> MISSING)` or `GREEN`. Run all, or name some: `bash dc.sh dc01 dc07`. Save the block as `dc.sh` outside the repo (spec D15: not committed as a script). T13 is `make verify`.

```bash
set -u; problems=0; miss() { echo "MISSING $*"; problems=$((problems+1)); }
contracts=docs/features/002-forge-v1/06-contracts.md
owned="AGENTS.md .claude/rules/go-layers.md .claude/rules/testing.md docs/glossary.md docs/decisions/README.md docs/decisions/000[3-7]-*.md docs/architecture/overview.md docs/architecture/errors-and-validation.md docs/architecture/naming.md docs/architecture/polyglot-sidecars.md docs/testing/testing-strategy.md"
dc01() { awk '/^## 3\. Exit codes/,/^## 4\./' "$contracts" | grep -E '^\| [0-9]+ \|' | while IFS='|' read -r _ code constant meaning example _; do
  row="|$code|$constant|$meaning|$example|"; grep -qF "$row" docs/architecture/errors-and-validation.md || echo "MISSING exit code row: $row"; done; }
dc02() { for n in 0003 0004 0005 0006 0007; do f=$(ls docs/decisions/$n-*.md 2>/dev/null | head -1); [ -n "$f" ] || { miss "ADR $n"; continue; }
  for h in '- **Status:** accepted' '- **Date:** 2026-11-28' '- **Sources:**' '## Context' '## Decision' '## Options considered' '## Consequences'; do grep -qF -- "$h" "$f" || miss "$f: $h"; done
  grep -qF "($(basename "$f"))" docs/decisions/README.md || miss "README link $f"; done
  for s in RunBounded startMutex stateMutex 'scripted' 'pending-call' 'MemoryFileStore' 'asyncio'; do grep -qF "$s" docs/decisions/0005-*.md 2>/dev/null || miss "ADR 0005: $s"; done; }
dc03() { for p in internal/adapters/ internal/sidecar/ internal/assets/ internal/cron/ internal/services/lintrules/ sidecars/protocol/ sidecars/typescript/ sidecars/python/; do grep -qF "| \`$p\` |" AGENTS.md || miss "AGENTS.md row $p"; done; }
dc04() { for s in 'ADR 0003' 'gopkg.in/yaml.v3' 'ADR 0005' 'ADR 0006' 'wire-wave' 'runCommandForTest' 'make test-sidecars' 'make test-runtime' 'polyglot-sidecars.md'; do grep -qF "$s" AGENTS.md || miss "AGENTS.md: $s"; done; }
dc05() { for s in '| `adapters` |' '| `sidecar` |' '| `assets` |' '| `cron` |' '| `lintrules` |' 'wire-wave' 'ADR 0006'; do grep -qF "$s" .claude/rules/go-layers.md || miss "go-layers.md: $s"; done; }
dc06() { for s in 'runCommandForTest' '_fakes.go' 'node --test' 'pytest' 'NOT RUN' 'handed to wire-wave' '**/*.test.ts'; do grep -qF "$s" .claude/rules/testing.md || miss "testing.md: $s"; done; }
dc07() { for t in 'Phase' 'Gate' 'Stale' 'Success criterion' 'Claim' 'Reference workflow' 'Gap' 'Variant' 'Autonomy level' 'Ladder layer' 'Lint rule' 'Traceability matrix' 'Canary' 'Simulation' 'Ledger' 'Effect gate' 'Tool-call gate' 'Fail closed' 'Agent profile' 'Recipe' 'Sidecar' 'Capability' 'Adapter' 'Judge' 'Wire-wave spec' 'Wave'; do
  c=$(grep -cF "| **$t** |" docs/glossary.md); [ "$c" = 1 ] || miss "term $t: $c rows"; done; }
dc08() { for s in sidecar.hello agent.run agent.fork agent.abort text.extract sidecar.shutdown agent.event gate.decide_tool_call -32001 -32002 -32003 -32004 -32700 'id: null' 'NOT RUN'; do grep -qF -- "$s" docs/architecture/polyglot-sidecars.md 2>/dev/null || miss "polyglot-sidecars.md: $s"; done; }
dc09() { for s in 'make test-sidecars' 'make test-runtime' 'NOT RUN (' 'node --test' 'pytest' '22.18' '3.11' '_command_test.go'; do grep -qF "$s" docs/testing/testing-strategy.md || miss "testing-strategy.md: $s"; done; }
dc10() { for v in $(awk '/^## 4\. Environment/,/^## 5\./' "$contracts" | grep -oE '`FORGE_[A-Z_]+`' | tr -d '`' | sort -u) ProjectFileStore AppendFile polyglot-sidecars.md; do grep -qF "$v" docs/architecture/overview.md || miss "overview.md: $v"; done
  for s in '_command_test.go' '_config.go' '_fakes.go' '_assets.go' 'wave_<NN>_e2e_test.go' 'newIntentShowCommand'; do grep -qF "$s" docs/architecture/naming.md || miss "naming.md: $s"; done; }
dc11() { grep -nE 'TO''DO|T''BD|PLACE''HOLDER' $owned && miss "marker found"; }
dc12() { for f in $owned; do [ -e "$f" ] || { miss "$f: file does not exist"; continue; }; for l in $(grep -oE '\]\([^)#]+' "$f" | sed 's/^](//' | grep -vE '^(https?:|mailto:)'); do [ -e "$(dirname "$f")/$l" ] || miss "$f: link $l"; done; done; }
for c in ${@:-dc01 dc02 dc03 dc04 dc05 dc06 dc07 dc08 dc09 dc10 dc11 dc12}; do out=$($c 2>&1); n=$(echo "$out" | grep -c '^MISSING'); if [ "$n" -gt 0 ]; then echo "$c RED ($n MISSING)"; echo "$out" | head -4; else echo "$c GREEN"; fi; done
```

```bash
make verify   # T13 (DC13): must exit 0
```

## Edge-case decisions (step 2)

The edge-case finder returned none; spec §6 is the edge-case list. All ten are already covered by §7 rows, so no new rows were added.

- E01 exit-code drift: covered by T01.
- E02 ADR name vs README link: covered by T02 and T12.
- E03 duplicate glossary term: covered by T07 (`grep -c` must equal 1).
- E04 `L0` ambiguity: covered by T07 (Autonomy level and Ladder layer rows exist, once each).
- E05 S02 seam signature drift: out of scope for a script; it is a reviewer check (spec D13).
- E06 links resolved from each file's own folder: covered by T12.
- E07 unowned docs not edited: out of scope for a doc check; the tests-only and owns guards cover it.
- E08 `go.yaml.in/yaml/v3` named as used: covered by T04 (names `gopkg.in/yaml.v3`).
- E09 `simple-code.md` goroutine wording: out of scope (file not owned; ADR 0005 is checked by T02).
- E10 copied protocol schema: out of scope for a script; reviewer check (T08 only checks names).

## Decisions

- T12 differs from spec §10 DC12 in one way: `dc12` first checks that each owned file exists and prints `MISSING <file>: file does not exist` if not. As written, DC12 is silent on a missing file (nothing to scan), so it would be green before any doc is written. The extra check makes it red now and still checks every link afterward.
- `dc11` is green-before by design. `dc02` through `dc10` are exact copies of §10.
- Each §10 check was wrapped in a function only so the driver can report per check. The check bodies are unchanged except the `dc12` existence line.
