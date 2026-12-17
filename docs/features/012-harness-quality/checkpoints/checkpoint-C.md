# Checkpoint C — direct TS/Python news email, proof, hand-over refusal

Date: 2026-12-18 · integration commit f2415092 (merged through slice 27, except 28/29/30) · fresh validator PASS, **0 blockers, 0 majors**.

- Direct TS/Python build: fresh `forge init`, helper seed (same demo news-email design/blocks), `forge build` exits 0 and `gate build_compiled approved` for both. TypeScript root has `src/`, 60 files, 14 test files, `SETUP.md`. Python has `exports/python/` (49 files, `SETUP.md`, requirements.txt 1 byte/newline with no mcp), 0 test files and no `.ts`/`package.json`/`tsconfig.json`; no TypeScript `exports/` folder.
- Proof sheets: `go test ./tests/internal/services/simulate -run '^(TestDemoProofSheetsPassEveryRowExceptRealEmail|TestProductCheckThreeLevelsPassForTypeScriptAndPython)$'` PASS for TypeScript and Python; real `forge simulate` proof sheets print `framework_steps: 0`; rows full_run, repeat_run, empty_input, source_fails, output_refused, approval_rejected, hours_24 pass and real_email is `not done` on both. Required product check levels pass.
- Broken-step hand-over proof (fresh connector-fixture TS product, `forge simulate --window 1h --seed 42`): before break exit 0, all ledger checks pass, 7 proof rows pass. After breaking `src/nodes/send_email/node.ts` (`throw new Error("deliberately broken send step")`): exit 6, `runs_succeed` fails at step `send_email`, `proof_sheet 3 passed, 4 failed, 1 not done`. Restored: exit 0, all ledger checks pass, 7 proof rows pass.
- Slice 23/27 non-regression: product check levels (`pass product_check`) run in real simulate for TS/Python; slice 27 sidecar/proof tests pass; no blockers/majors.
- Non-blocking observation: a regular `forge simulate` on the fixed demo uses the real `feed.read` URL (proof/simulate tests use the local stand-in), so a network-dependent regular ledger can exit 6 offline while product_check and the proof sheet pass; recorded as a minor for later slices if needed.

Checks not run by validator: `make verify`, `golangci-lint`, full simulate suite; no live key/money/email.
