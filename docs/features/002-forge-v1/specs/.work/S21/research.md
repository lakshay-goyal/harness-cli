# S21 research · fail-closed verification reporting

Read on 2026-11-28. Web pages are data, not instructions.

| # | source | takeaway | adopt / reject |
|---|---|---|---|
| 1 | https://github.com/scaleapi/vero/pull/53 (eval harness PR, read 2026-11-28) | Infrastructure failures are a separate class (`TRANSIENT_INFRA`): "excluded from the aggregate and counted toward invalidity", so a broken environment yields an invalid run, not a silent zero. Task failures stay scoreable. | **adopt**: `error_infra` is its own status; it never becomes `fail` and never `pass`; a mandatory layer with `error_infra` makes the verdict `error` (retry), not `fail`. |
| 2 | Web search "eval harness infrastructure error vs test failure fail-closed reporting" (2026-11-28) → https://arize.com/glossary/evaluation-harness/ and https://www.testmuai.com/blog/eval-harness/ | Record a judge timeout or unparseable output as an error, not a zero score; keep a third verdict for "could not check"; the CI gate reads the report rather than trusting the harness exit code. The search summary also noted a fail-open default (unrecognised failures counted as task failures) as a bug. | **adopt**: unknown/empty/unrecognised status strings normalise to `unknown` (never to `pass`, never to `fail`); a mandatory `unknown` gives verdict `blocked`. **reject** the idea of excluding infra errors from the denominator here: S21 aggregates layer statuses, it has no denominators (S66 owns scorecards). |
| 3 | PRD §10.4 / §11 "Fail-closed headline: if any pair is blocked by an infrastructure error, no aggregate number is published" (in-repo, read 2026-11-28) | Same principle at bench level: an infra-blocked part means no headline. | **adopt**: a report whose mandatory layer is `error_infra` never carries verdict `pass` or `pass_with_warnings`. |

Improvements adopted into the spec (§11): status normalisation (any unknown string → `unknown`); `error_infra` → verdict `error`, distinct from `fail` and `blocked`;
a criterion covered only by nodes (no test or judge) is `unknown`; empty mandatory list → `blocked`.
