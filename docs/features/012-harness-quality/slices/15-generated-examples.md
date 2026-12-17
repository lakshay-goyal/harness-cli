# Slice 15: generated examples for checks

Ledger: S06-019, 054 to 060, 096, 097, 105, 107, 108, 109.
Spec: S06 Part B part 4 ("Examples for checks"), tests, corrections. Depends on slice 8 (one build check), slice 14a runtime (output schema validation), slice 12 (test kit format rules).

## What was built

- Named, safe-path and empty-mutants check steps get filled case and mutant fixtures marked `"origin": "generated"`; a check with no mutants gets Go-made bad examples and never fails just because no hand-written fixture exists.
- The good example comes from the earlier step example run through intermediate bodies when the product runtime is available; otherwise it is sampled from the input schema. In a fresh build the initial test generation skips the small model call, then each check node refreshes its examples after earlier bodies exist, so the runtime good example is derived first and the model is called once against that final example.
- Go mutations derive rule-specific values (for example an `http` link for an `https` rule and the rule's concrete banned term), and fallback mutations always differ from the good example even for object-only or null-only schemas.
- Example validation checks schema types, enum, length bounds, date/date-time, email and URI formats. The sampler aligns with the node test kit, including the email length threshold and date-time bounds.
- One small no-tools model call may add extra bad examples; proposals are validated against schemas and diffed against the good example and all Go-made mutants. Model extras stay in the refreshed check plan.
- Existing person-edited fixtures are kept byte for byte and their paths are logged; legacy non-example stubs are distinguished from person edits in the log.
- Check examples from the previous step run through the TypeScript product runtime with request-scoped cancellation, and runtime runner failures are typed `ErrExampleRun` errors that fall back to the schema sampler.

## Tests

Rows T1-T7 are covered in `tests/internal/services/build/check_examples_test.go` and `tests/internal/services/build/check_test_generator_test.go`, including fresh-compile first builds, real-node correct/always-yes check bodies, schema-format refusal, bounded sampling, mismatched rule order, banned-term rules, origin preservation and typed runner error paths.
