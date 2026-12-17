# Slice 12: one design with the signed approval; real test dates

Ledger: S05-005, 006, 017, 018, 021 to 028, 097; S07-048 to 053. S05-001 stays TODO until template (slice 29); S05-019 moves to slice 16 (blocks/page assets); S05-007 moves to slice 25 (policy field + lint from step 2); recorded in decisions as D122. S05-020 is proven here on top of slice 5.
Spec: S05 Part B step 1 and S07 Part B step 4. Depends on slice 4 (`intent.Autonomy`, `CanaryRuns`), slice 5 (framework validator events), slice 2a (events).

## Facts (all under repo root)
- Design count: `internal/services/design/design_service.go:35-36` (min 2, max 3), `:163` guard; `internal/services/design/design_service_guards.go:13-19` ("must be 2 or 3"). `internal/services/pipeline/pipeline_service.go:29` (`pipelineDesignVariantCount = 3`), `:488`; `internal/services/agent/agent_tools.go:30-32` (default 3/min 2/max 3), `:88` schema min 2 max 3, `:425-434`; `internal/cli/designcommands/design_command.go:21` (`designDefaultVariantCount = 3`), `:78` flag text "(2 or 3)".
- Pick/output: `internal/services/design/design_service.go:43-44` (id `design.pick_variant`, slot `variant`), `:64-65`, `:1017-1040` (`buildPickQuestion`), asked at `:242`, pick guards `:256-296`; `internal/cli/designcommands/design_command.go:166-184` prints table/recommended/picked/pick hint. No "show me alternatives" or change path today; chat tool only `run_design` (`internal/services/agent/agent_tools.go:69`, `:424-435`; system prompt `internal/assets/agent/system_prompt.md:13`).
- Approval: `internal/models/intakemodels/intent_contract.go:17-20` (L0–L3), `:69-70` (`Autonomy`, `CanaryRuns`); validation `internal/services/intake/intent_service_guards.go:232-295`; L2 canary slot `internal/services/intake/intake_service.go:387-390`. Fixed style lines `internal/services/design/design_service.go:78-80`, `:696-705` (`variantStyleForLetter`), `:707-716` (`variantStyleLine`), `:719-723` (`buildVariantPrompt`), callers `:593`, `:656-657`; context prompt `:465-493` already passes intent as data (`:484`).
- Framework check: `internal/services/intake/framework_checked_phase_service.go:17-26,31-47`; wired `internal/app/app.go:580-587`; design starts `design_service.go:167`, completes `:292`. Assets `internal/assets/frameworks/` and `internal/assets/blocks/` do not exist yet (slice 16).
- Test kit: `internal/assets/typescript/tests/nodes/support/tests/nodes/support/node_test_kit.ts:268` (`sampleFromSchema`), `:295` (`sampleText`, enum/length only), `:357` (`randomText`), `:396` (`validateAgainstSchema`), `:445` (`collectTextProblems`); no `format`. Embedded `internal/assets/test_template_assets.go:7,12-13`; copied by `internal/services/build/test_generation_service.go:89-93,245-292`; guard `test_generation_service_guards.go:42-58`. No Python node test helper exists yet; only runtime tests `internal/assets/python/tests/*.py`.
- Lint registration: `internal/app/app.go:658-672` (`NewLintRules`), interface `internal/types/lintrules.go:28-36`; test helpers `tests/internal/services/lintrules/rule_test.go:22-64`.
- Existing tests to update: `tests/internal/services/design/design_service_prompts_test.go`, `design_service_pick_test.go`, `design_service_proposal_test.go`, `design_service_test.go`, `design_service_fakes_test.go`; `tests/internal/services/pipeline/pipeline_service_test.go:257,288,589,689,717,791`; `tests/internal/services/agent/agent_tools_test.go`; `tests/internal/cli/designcommands/design_command_test.go` and `design_command_data_handling_test.go`.

## Behaviour
1. Allow 1 to 3 variants; default 1 in pipeline, agent tool and `forge design`. Update flag/schema text. Guard accepts 1..3.
2. With 1 variant there is no pick question. The outcome offers the user accept, change something or show alternatives; `accept` picks the single variant, `show alternatives` runs 2 more variants (total 3) so the user can pick, `change something` asks for the change and re-runs design once. With 2–3 variants the pick question stays. Saying alternatives still gives more designs; final decision stays with the user.
3. Replace fixed per-letter approval styles. Every variant prompt gets the signed level line:
   - L0: `No external write. Save drafts only.`
   - L1: `A person approves every external write, every run. Never auto-approve.`
   - L2: `A person approves the first <canary_runs> runs. Later runs are automatic and watched.`
   - L3: `External writes are automatic, with checks and an off switch.`
   With several variants vary something else: simplest, cheapest to run, most careful with errors.
4. Output shows a short flow story (one line per step in order), the framework note ("Framework: <name> ...") and a checks line like `Checks: 17 of 17 passed. Your rule "approve every email" is kept.`; a failed lint shows the failure count. Keep the existing recommended/picked lines.
5. Framework validator runs before and after the design phase (already wired by slice 5; add/verify a test at design start and end).
6. S07 step 4: one JSON file of value rules (`date`, `date-time`, `uri`, `email` patterns/examples) is read by both the TypeScript test kit (`sampleText`, `randomText`, `validateAgainstSchema`) and a new Python test helper. Both respect `format`. `validateAgainstSchema` rejects wrong formats. A Go lint warning with suggested fix fires for a field named `*_at`, `*_date`, `url` or `email` without `format`. Tests with bad values stay only where the step promises to reject them.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Count 1..3; default 1 in pipeline, agent tool and design command; 0 and 4 refused |
| T2 | One variant: no pick question, offers accept/change/alternatives; accept picks; alternatives gives 2 more; change asks once |
| T3 | L0/L1/L2(with canary_runs)/L3 lines exact in every variant prompt; no fixed conservative/balanced/autonomous lines; multiple variants vary simplest/cheapest/careful |
| T4 | Output text shows flow story, framework note and checks line for pass and fail; final decision recorded as user gate |
| T5 | Framework check events at design start and end |
| T6 | TS and Python kit: dated/date-time/uri/email sample and random values valid; validate rejects wrong formats; one shared JSON source; lint warning location + suggested fix, no warning when format present |
| T7 | Existing bad-value fixtures only where step promises rejection |

## Out of scope
Blocks/page content (slice 16), approval `Policy`/`Shows` lint refusal (slice 25), template (slice 29), rest of S07 (slice 30).
