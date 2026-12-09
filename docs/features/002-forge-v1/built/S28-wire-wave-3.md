# S28 wire-wave-3: what was built

Wave 3 is wired into the App. No command is added; `root_command.go` is unchanged.

## Files
- `internal/app/app.go` (wiring): new `App` fields `CostService`, `SlotEngine`, `UsePolicyService`, `AbsoluteProjectDirectory`;
  new steps `addCostService`, `addSlotEngine`, `addUsePolicyService`, `helperModelName`.
- `Makefile` (build): `test-runtime` runs `node --test "**/*.test.ts"` in `internal/assets/typescript`.
- `docs/features/002-forge-v1/README.md`: wave 3 row and handed-on rows.

## Rules
- `newLintRules(costService, secretScanner)` lists nine rules in order: L0-01 DAG, L0-02 bindings, L0-03 external write,
  L0-04 autonomy gate, L0-05 literal secrets (App scanner), L0-06 rate-limit claim, L0-07 traceability, L0-08 cost budget, L0-09 data egress.
- A broken embedded price table or slot catalog stops start-up: `could not start forge: model prices|intent slot catalog: ...` (exit 1).
- Bad core settings still build the App; the helper model falls back to `claude-haiku-5-5`.

## Try it
`forge lint` prints `... 9 rules`. `make test-runtime` prints one `typescript-runtime:` line.
