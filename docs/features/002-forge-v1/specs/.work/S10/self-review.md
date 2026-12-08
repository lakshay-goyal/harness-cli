# S10 self-review (against .claude/agents/spec-reviewer.md, 05, 06, 08)

| id | severity | section | problem | resolution |
|---|---|---|---|---|
| F01 | major | §2 R08 | "does not divide 60/24" contradicted E08 (`every 24 hours`, `every 60 minutes` divide but are rejected) | fixed: R08 now says "not in the allowed list of R04" and that the reason lists them |
| F02 | minor | §7 | T24 was an empty e2e row ("none") | removed; §7 intro and §8 say S10 has no CLI surface, so nothing is handed to wire-wave-1 |
| F03 | minor | §3 D05 | source "stdlib After" was weak | re-sourced to 05-architecture.md:32 + cases.md window-bounds case |
| F04 | minor | §2 R16 | "tz data built into the binary" cannot be proven by a unit test on a host that has zoneinfo | accepted: the blank import is in §4/§5 and checkable in review; T19/T20 prove behaviour |
| F05 | ok | §4 | 06-contracts §5 S10 names kept exactly (Schedule, Parse, NextFireTimes, CountFireTimes, CronConformanceJSON); additions only (LoadZone, Schedule fields, errors) | — |
| F06 | ok | §5 | every file is inside Owns (`int/cron/**`, the json, conformance_assets.go) + built note; no hot spot touched | — |
| F07 | ok | rules | no goroutines, generics, reflection, init(); stdlib only; errors typed (package-local, D07 + Q04); no I/O | — |
| F08 | ok | safety §8 | fail closed: ambiguous `a/n` rejected, never-firing schedules rejected (cost projection cannot read 0 as "cheap"), untrusted text escaped with %q | — |

Expected values in §4 were computed with a scratch prototype (not repo code), so the conformance table is internally consistent.
check_spec re-run after fixes: ok.
VERDICT: pass
