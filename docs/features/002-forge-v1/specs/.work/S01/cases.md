# S01 cases

## EARS (draft; final ids in the spec)
- THE SYSTEM SHALL have ADRs 0003–0007, each with Status accepted, Date 2026-11-28, Context, Decision, Options considered, Consequences, and a Sources line citing the answer/decision ids.
- THE SYSTEM SHALL list 0003–0007 in docs/decisions/README.md.
- THE SYSTEM SHALL list every 05-architecture §2 path in the AGENTS.md repo map with its "must not contain" cell.
- THE SYSTEM SHALL name ADR 0003 in the AGENTS.md dependency rule and ADR 0005 in the goroutine rule.
- THE SYSTEM SHALL describe the command-constructor shape and the wire-wave rule in AGENTS.md §4/§5 and go-layers.md.
- THE SYSTEM SHALL add go-layers rows for adapters, sidecar, assets, cron, lintrules.
- THE SYSTEM SHALL add testing.md rules for command tests, TS, Python, NOT RUN, fakes, e2e hand-off.
- THE SYSTEM SHALL define every 06-contracts term in the glossary.
- THE SYSTEM SHALL show exit codes 0–10 with constant, meaning, example error.
- THE SYSTEM SHALL have docs/architecture/polyglot-sidecars.md covering framing, directions, methods, error codes, capability routing, fail-closed gate, toolchains, conformance, how to add a capability.
- THE SYSTEM SHALL describe TS/Python suites and NOT RUN in testing-strategy.md.
- IF a doc check finds a missing item THEN it exits non-zero and names the item.

## Edge cases (checklist applied to docs)
- Exit-code table drift between 06-contracts and docs → check D1 diffs code+constant pairs.
- ADR numbering gaps or a file name not matching the index link → check D2 resolves every link.
- Glossary term defined twice / differently ("Phase" already exists, must be updated not duplicated) → check counts each term exactly once.
- "Gate" vs "Guard" vs "Effect gate" vs "Tool-call gate": confusable → "Not to be confused with" column.
- "Spec" ambiguity: Workflow Spec vs feature spec vs wire-wave spec → glossary rows cross-reference.
- "L0" means two things: lint layer L0 and autonomy level L0 → both rows say so explicitly.
- Docs mention S02 names (AppendFile, RunBounded, runCommandForTest) before S02 merges → allowed; names come from 06-contracts §5 S02, which is binding. Docs must not invent extra signature detail beyond 06-contracts.
- docs/README.md index is not owned → polyglot-sidecars.md linked from AGENTS.md and overview.md; open question.
- .claude/README.md rule table not owned → open question.
- yaml.v3 upstream archived → ADR 0003 records it; open question on module path.
- Broken relative links from AGENTS.md (root) vs docs/architecture (two levels) → link check resolves relative to each file's folder.

## Test plan (doc checks, TDD order: write check first, see it fail on today's docs, then write docs)
1. exit-code table matches 06-contracts §3.
2. ADR files exist with headings; README index links them.
3. AGENTS.md repo map has every 05 §2 path.
4. AGENTS.md rules name ADR 0003 and 0005; command row mentions constructor + wire-wave.
5. go-layers.md rows.
6. testing.md rules.
7. glossary terms, each exactly once.
8. polyglot-sidecars.md mentions every §6 method and error code.
9. testing-strategy.md mentions make test-sidecars, make test-runtime, NOT RUN (, node --test, pytest.
10. no TODO/TBD/PLACEHOLDER; every relative link resolves.
11. make verify still passes (docs-only change must not break it).

## Open questions
- docs/README.md index row for polyglot-sidecars.md → default: link from AGENTS.md + overview.md; a later spec owning docs/README.md adds it.
- .claude/README.md "Applies to" column for testing.md → default: leave; note for the closeout spec.
- switch to go.yaml.in/yaml/v3 → default: keep gopkg.in/yaml.v3 (Q01).
- Commit the doc checks as a script → default: checks live in the spec §7/§10 and the built note; not committed (not in Owns).
