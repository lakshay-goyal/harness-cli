# S11 research (1 search, 2026-11-28)
1. WebSearch "Go end-to-end test CLI binary exec.Command environment isolation TestMain build once" — sources: https://go.googlesource.com/tools/+/refs/tags/v0.9.0/cmd/getgo/main_test.go , https://bitfieldconsulting.com/golang/cli-testing
   - Build the binary once in TestMain (repo already does: tests/e2e/forge_e2e_test.go:22-38). adopt (reuse).
   - Child env = os.Environ() + test values. Risk: a developer's own FORGE_CORE/FORGE_PROJECT_DIR leaks in. adopt with change: helper drops inherited FORGE_* first, then adds the test's values.
   - testscript (rogpeppe/go-internal) DSL. reject: new dependency (ADR 0002), plain exec is enough.
2. Local check (not web): filepath.Abs(".forge") inside a removed working folder on darwin/go1.26.5 still succeeds (PWD used), so the Abs failure path cannot be forced portably in a test → Q in spec.
