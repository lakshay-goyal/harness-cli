---
name: e2e-test
description: Adds an end-to-end test that runs the real forge binary the way a user would — args, output, exit code, files on disk — in tests/e2e/ behind the e2e build tag. Use when a feature adds or changes a user-visible command.
argument-hint: "<command or user flow to cover>"
---

# e2e-test: test it like a user

**Copy:** `tests/e2e/forge_e2e_test.go`
**Writes:** `tests/e2e/<area>_e2e_test.go`

## Steps
1. Write the user flow as steps: what the user types → what they see → which files change → the exit code.
2. Create or extend `tests/e2e/<area>_e2e_test.go`:
   - first line `//go:build e2e`, package `e2e`
   - reuse `runForgeBinary(t, workingDirectory, args...)` and the binary built in `TestMain`. Don't build it again.
   - one `t.TempDir()` per test, with `FORGE_DIR` pointing inside it
   - assert on **stdout text, exit code and files on disk**
3. Cover at least the happy path and one failure exit code per command.
4. Run `make test-e2e` and report the result.

## Rules
- No network and no real LLM calls. If a flow needs one, use a fake and leave a note, or `t.Skip("needs <x>")`.
- E2E tests are slow, so keep them to user-visible flows. Edge cases belong in unit tests.
