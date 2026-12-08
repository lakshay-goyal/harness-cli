# S42 research (read 2026-11-28)
1. https://raw.githubusercontent.com/nodejs/node/v22.x/lib/internal/test_runner/reporter/junit.js
   Takeaway: root <testsuites>; a node with children → <testsuite>, else <testcase name time classname>; failure = child
   <failure type=failureType|code message=…>; skip/todo = <skipped type="skipped|todo">; test:stdout/stderr ignored;
   diagnostics only as XML comments. adopt: junit is built in, structured, parsed with stdlib encoding/xml; TAP needs a
   hand-written YAML-ish indentation parser (reject TAP); a custom JSON reporter would need an asset file S42 does not own (reject).
2. https://nodejs.org/docs/latest-v22.x/api/test.html
   Takeaway: one reporter defaults to stdout; reporters pair with --test-reporter-destination; process isolation is the
   default (each file in a child); any failing test sets exit code 1. adopt: `--test-reporter=junit --test-reporter-destination=stdout`.
3. Local experiment (node v24.22.0, scratchpad), same reporter:
   - console.log in a test file does NOT reach the junit stdout (process isolation) → adopt: stdout is pure XML.
   - syntax error / process.exit(3) in a file → ONE testcase named after the file basename with failure message
     "test failed" (subtest results lost) → adopt: file-level failure = error_infra (crash).
   - file with zero tests → ONE PASSING testcase named after the file → adopt: treat as unknown (no evidence), never pass.
   - per-test timeout → failure type="testTimeoutFailure" → adopt: error_infra.
   - missing file → stdout "Could not find '<f>'" (not XML), exit 1 → adopt: malformed report → error_infra.
   - node 24 adds a `file` attribute on testcase; node 22 source has none → adopt: never rely on `file`.
