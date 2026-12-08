# S01 findings (read 2026-11-28 at d8d6c6d)

## ADRs
- docs/decisions/README.md:1-11 index table `| # | Decision | Status |`, rows 0001, 0002 only (:10-11). Rule: ADR only when hard to reverse + surprising + trade-off (:3-4).
- docs/decisions/_template.md:1-17 headings: `# NNNN · Title`, `- **Status:**`, `- **Date:**`, `## Context`, `## Decision`, `## Options considered` (table Option|Good|Bad), `## Consequences`.
- docs/decisions/0002-cobra-and-standard-library-only.md (15 lines): new dependency needs an ADR.

## AGENTS.md
- AGENTS.md:25 "Use only the standard library plus Cobra, unless an ADR in docs/decisions/ says otherwise."
- AGENTS.md:26 "Don't use generics, reflection, goroutines, channels or init() unless a spec says why."
- AGENTS.md:31-49 repo map table `| Path | What lives there | Must NOT contain |`; no adapters/sidecar/assets/cron/lintrules/sidecars rows.
- AGENTS.md:34 `internal/cli/` row "Cobra commands, one file per command".
- AGENTS.md:44 `internal/app/` row; :46 `internal/testutil/` row "Test helpers (fixed clock, failing store)".
- AGENTS.md §4 flow diagram (:51-60), §5 reference table: "a command | internal/cli/init_command.go", "tests | ... internal/cli/cli_test.go ...".
- AGENTS.md §7 commands list: build, test, test-e2e, cover, verify, hooks (no test-sidecars/test-runtime).

## .claude/rules
- go-layers.md:9-21 package table (cli…app); no adapters/sidecar/assets/cron/lintrules rows.
- go-layers.md:24 "A new domain is wired in internal/app/app.go and nowhere else." :25 "A new command is added to the list in internal/cli/root_command.go." → must say: by the wire-wave spec.
- testing.md:2-4 paths `**/*_test.go`, `tests/**`. :13 memory store + FixedClock + DiscardLogger. :14 FailingFileStore or tiny fake. :15 e2e rules. :16 never weaken a test.
- testing.md has no rule for command tests per file, TS, Python, NOT RUN.

## Glossary
- docs/glossary.md:6 table `| Term | Meaning | Not to be confused with |`; terms :8-18 Forge project, Phase, Intent Contract, Workflow Spec, Gate, Guard, Feature, Feature spec (Sxx), Stage, Reference example, Tier.
- docs/glossary.md:9 Phase lists intake→…→deploy (no monitor). 05-architecture / S03 add `monitor`? (06-context: project_state.go:16-24 "no monitor yet"). Update row, don't duplicate.

## Architecture docs
- errors-and-validation.md:28-38 exit-code table, two columns Code|Meaning, codes 0–4; :38 "add it to exit_codes.go and to this table in the same change".
- overview.md:3-24 layer diagram, side packages line :22 (no adapters). :41-51 DI by hand. :53-66 adding a domain: step 7 "registered in root_command.go", step 8 app.go, step 9 command test in cli_test.go. :68-79 future pieces table ("suggestions").
- naming.md:7-20 file table; :9 Command `<action>_command.go`; :20 E2E `tests/e2e/<area>_e2e_test.go`. No rows for command test file, config file, fakes, assets file, wave e2e file.
- docs/architecture/ has no polyglot-sidecars.md.
- docs/README.md (21 lines) is the docs index: NOT owned by S01 (05 §3.2 lists docs/features/README.md; docs/README.md unowned by any wave-0 row).

## Testing strategy
- docs/testing/testing-strategy.md:8-15 level table; :13 Command level "internal/cli/cli_test.go". :39-42 honest reporting, lint NOT RUN example. No TS/Python/sidecar rows.

## Contract sources S01 copies (binding)
- 06-contracts.md §3 exit codes 0–10 (constant, meaning, example). §4 env vars (15 rows). §5 S02 seams. §6 protocol methods + error codes -32001…-32004. §7 TS runtime layout. §8 ids.
- 05-architecture.md §2 (8 package rows), §3 rules 1–9, §4 sidecars, §5 judges, §6 concurrency, §7 data, §8 safety 1–5.
- 06-context.md: Makefile:49 verify; :45-47 lint NOT RUN pattern.
