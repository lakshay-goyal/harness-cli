# Slice 15: generated examples for checks

Ledger: S06-019, 054 to 060, 096, 097, 105, 107, 108, 109.
Spec: S06 Part B part 4 ("Examples for checks"), tests, corrections. Depends on slice 8 (one build check), slice 14a runtime (output schema validation), slice 12 (test kit format rules).

## Facts
- Fixture creation: `internal/services/build/test_generation_service.go:123` `GenerateNodeTests`, `:134` plans + stubs, `:144-150` keeps existing stubs then writes; `build_service.go:116` calls it. `ResolveFixtureEntry` `:381-390` maps bare name -> `tests/fixtures/<node>/<folder>/<name>.json`, safe path kept, unsafe -> problem; `:409-422` stubs only bare names; `:300-306` finds existing stubs; `:316-325` skips kept paths.
- Stub shape: `test_generation_service.go:424-449` `caseFixtureStubFile`/`caseFixtureStub` (inputs+expected null), `mutantFixtureStubFile`/`mutantFixtureStub` (inputs null); `:599-606` `checkTestGenerator.BuildPlan` stubs cases + mutants.
- Runtime kit: `internal/assets/typescript/tests/nodes/support/tests/nodes/support/node_test_kit.ts:241-249` `loadCaseFile` throws when `"inputs"` not object; `:253-264` bad JSON; `check_tests.ts:30-33` fails when no mutants; `:43-45` missing good case diagnostic only.
- Spec model: `internal/models/designmodels/workflow_spec.go:124-136` `NodeVerify` with `Fixtures []string` and `Mutants []string`; schema `internal/assets/schemas/workflow-spec.schema.json:95,105`; only blank entries refused `internal/services/design/spec_service_guards.go:644-647`.
- Schema checking exists: `internal/services/verify/eval_deterministic_checks.go:170` `checkValueAgainstSchema`, `:39` `CheckOutputSchema`; `eval_set_generator.go:292` `inputPassesSchemas`; adversarial variant builder `eval_set_generator.go:444-492`. No `origin` marker anywhere yet.
- Good example path: no generator; tests only load fixtures. Input schemas `test_generation_service.go:512-518` `BoundInputSchemas`; output schema `:546` `outputSchemaOfNode`; TS sampler `node_test_kit.ts:267-292` `sampleFromSchema`; runtime `internal/assets/typescript/project/src/forge/run_workflow.ts:64` `runWorkflowOnce`; Python `internal/assets/python/project/common/forge_runtime/entrypoint.py:63` `run_once` accepts clock/connector/llm.
- Small model calls: builder `build_service.go:342-378` `askBuilderForBody`/`runBuilderOnce`, `:393-407` `builderRequest`; best analogue `internal/services/verify/eval_set_generator.go:84-112` `GenerateEvalSet`, request `:173-192`, schema `:31`, prompt `:33-50`. Prompt assets `internal/assets/schemas/node_body.schema.json`, `internal/assets/profiles/builder.*`.
- Tests: `tests/internal/services/build/check_test_generator_test.go:36,73`; `test_generation_service_plans_test.go:26,236`; `test_generation_service_test.go:230,420,867,904`; `test_generation_service_node_test.go:198,340`; `build_service_test.go:1579,617`; e2e `wave_06_e2e_test.go:62-78,175-178`, `wave_08_e2e_test.go:34,164`.

## Behaviour
1. A new check step's examples are generated instead of leaving `inputs: null`. Handle all three listed forms: a bare name, a safe path, and a check step that lists no bad examples (`S06-019`, `S06-107`, `S06-108`, `S06-109`): named and path examples are created and filled; no mutants does not fail the first build.
2. Good example: derive from the previous step's example run through the steps in between, with the product runtime available for the framework; if no previous example exists, use the schema sampler. Validate every good example against the input schema before use.
3. Bad examples: Go changes one thing per rule in the good example (remove a required field, empty a list, wrong recipient, old date). Ensure the changed value really breaks what the step checks. At least one bad example must always come from Go.
4. One small model call (level off, no tools) may propose more bad examples as changes to the good example; each proposal is validated against the schema/diff and ignored when bad. A model can never replace the Go-made bad example.
5. Every generated fixture file carries `"origin": "generated"`. Never overwrite a file a person changed (missing or different origin): keep it and say so; a generated file may be regenerated when the input changed.
6. First build of a check node with generated examples succeeds with a correct body and fails with a body that always says yes (the generated mutants catch it). No hand-written fixture file is needed.
7. Keep `make test-runtime` and existing tests consistent; update old expectations only where the new behaviour replaces null stubs, with a recorded decision if an old assertion is intentionally reversed.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Named, path and empty-mutants check steps get filled examples and pass first build without hand-written files |
| T2 | Good example comes from previous step output through intermediate steps; invalid good example refused; fallback sampler validated |
| T3 | Go bad-example generator produces required-field removal, empty list, wrong recipient, old date; each fails the intended check |
| T4 | One model call proposes extra bad examples; invalid proposals ignored; Go bad example always present even if model returns only good ones or both body+examples |
| T5 | Generated files have origin generated; person-edited file is never overwritten; regenerated generated file updates |
| T6 | Correct check body passes; always-yes body fails with generated mutants |
| T7 | Existing named/path stub tests updated for filled examples, no regression in plan order/unsafe path refusal |

## Out of scope
Part 3 preflight (slice 18/23), blocks (16), other S06 parts.
